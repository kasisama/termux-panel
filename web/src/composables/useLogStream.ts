import { onUnmounted, ref, shallowRef, watch, type Ref } from 'vue'
import type { LogLine } from '@/lib/api'

/** Lines kept in the browser. The server retains its own bounded backlog. */
const MAX_LINES = 2000

const RETRY_MS = 3000

/**
 * Tails a service's log over SSE, re-subscribing whenever the selected service
 * changes.
 */
export function useLogStream(serviceName: Ref<string | null>) {
  const lines = shallowRef<LogLine[]>([])
  const connected = ref(false)

  let source: EventSource | null = null
  let retryTimer: number | undefined
  let disposed = false

  function close() {
    window.clearTimeout(retryTimer)
    source?.close()
    source = null
    connected.value = false
  }

  function open(name: string) {
    if (disposed) return
    close()
    lines.value = []

    source = new EventSource(`/api/services/${encodeURIComponent(name)}/logs/stream`)

    source.onopen = () => {
      connected.value = true
    }

    source.addEventListener('line', (event) => {
      try {
        const line = JSON.parse((event as MessageEvent).data) as LogLine
        const next = lines.value.concat(line)
        lines.value = next.length > MAX_LINES ? next.slice(next.length - MAX_LINES) : next
      } catch {
        /* skip a malformed frame */
      }
    })

    source.onerror = () => {
      connected.value = false
      if (source?.readyState === EventSource.CLOSED) {
        source.close()
        source = null
        retryTimer = window.setTimeout(() => open(name), RETRY_MS)
      }
    }
  }

  watch(
    serviceName,
    (name) => {
      if (name) open(name)
      else close()
    },
    { immediate: true },
  )

  onUnmounted(() => {
    disposed = true
    close()
  })

  return { lines, connected }
}
