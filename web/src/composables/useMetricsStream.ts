import { onUnmounted, ref, shallowRef } from 'vue'
import { api, type Sample } from '@/lib/api'

/** How many points the charts keep client-side. */
const MAX_POINTS = 900

/** Reconnect delay after the stream is dropped by the server. */
const RETRY_MS = 3000

/**
 * How long without an event before the stream is called silent.
 *
 * This is the only fault indicator that survives the server not running: when
 * the phone suspends the process, or a read stalls the collector, the connection
 * stays open and simply goes quiet — every server-reported status is unreachable
 * at exactly the moment it would be useful. The server sends a keepalive comment
 * every 20 s, so this only has to be longer than that.
 */
const SILENT_MS = 30_000

/**
 * Subscribes to the metrics SSE stream, seeded with the downsampled history so
 * the charts have shape immediately instead of drawing themselves in over the
 * first few minutes.
 */
export function useMetricsStream() {
  const latest = shallowRef<Sample | null>(null)
  const samples = shallowRef<Sample[]>([])
  const connected = ref(false)
  const silent = ref(false)
  const error = ref('')

  let source: EventSource | null = null
  let retryTimer: number | undefined
  let silenceTimer: number | undefined
  let disposed = false

  function noteActivity() {
    silent.value = false
    window.clearTimeout(silenceTimer)
    silenceTimer = window.setTimeout(() => (silent.value = true), SILENT_MS)
  }

  function push(sample: Sample) {
    latest.value = sample
    // Replace rather than mutate: shallowRef only tracks identity, and a new
    // array is what tells uPlot to redraw.
    const next = samples.value.concat(sample)
    samples.value = next.length > MAX_POINTS ? next.slice(next.length - MAX_POINTS) : next
  }

  async function loadHistory() {
    try {
      const res = await api.metricsHistory(MAX_POINTS)
      samples.value = res.samples
      if (res.samples.length > 0) latest.value = res.samples[res.samples.length - 1]
    } catch (err) {
      error.value = err instanceof Error ? err.message : String(err)
    }
  }

  function open() {
    if (disposed) return

    source = new EventSource('/api/metrics/stream')

    source.onopen = () => {
      connected.value = true
      error.value = ''
      noteActivity()
    }

    source.addEventListener('sample', (event) => {
      noteActivity()
      try {
        push(JSON.parse((event as MessageEvent).data) as Sample)
      } catch {
        /* ignore a malformed frame rather than tearing down the stream */
      }
    })

    // Keepalive comments arrive as generic messages; they carry no data but they
    // do prove the server is still running, which is the point.
    source.onmessage = noteActivity

    source.onerror = () => {
      connected.value = false
      // EventSource retries network drops on its own but gives up on an HTTP
      // error status, which is how an expired session shows up here.
      if (source?.readyState === EventSource.CLOSED) {
        source.close()
        source = null
        retryTimer = window.setTimeout(open, RETRY_MS)
      }
    }
  }

  function stop() {
    disposed = true
    window.clearTimeout(retryTimer)
    window.clearTimeout(silenceTimer)
    source?.close()
    source = null
    connected.value = false
  }

  void loadHistory().then(open)
  onUnmounted(stop)

  return { latest, samples, connected, silent, error, stop }
}
