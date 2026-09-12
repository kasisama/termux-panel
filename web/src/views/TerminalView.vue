<script setup lang="ts">
import { onMounted, onUnmounted, ref, useTemplateRef, watch } from 'vue'
import { FitAddon } from '@xterm/addon-fit'
import { Terminal } from '@xterm/xterm'
import '@xterm/xterm/css/xterm.css'
import { useDark } from '@vueuse/core'
import { IconPlugConnected, IconPlugConnectedX } from '@tabler/icons-vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { terminalUrl } from '@/lib/api'

const host = useTemplateRef<HTMLDivElement>('host')
const connected = ref(false)
const closedReason = ref('')

const isDark = useDark()

let term: Terminal | null = null
let fit: FitAddon | null = null
let socket: WebSocket | null = null
let observer: ResizeObserver | null = null
const encoder = new TextEncoder()

const themes = {
  dark: { background: '#0a0a0a', foreground: '#e5e5e5', cursor: '#e5e5e5' },
  light: { background: '#ffffff', foreground: '#171717', cursor: '#171717' },
}

function sendResize() {
  if (!term || socket?.readyState !== WebSocket.OPEN) return
  socket.send(JSON.stringify({ type: 'resize', rows: term.rows, cols: term.cols }))
}

function connect() {
  if (!term) return
  closedReason.value = ''

  socket = new WebSocket(terminalUrl())
  // Terminal output is raw bytes, not UTF-16 strings.
  socket.binaryType = 'arraybuffer'

  socket.onopen = () => {
    connected.value = true
    sendResize()
    term?.focus()
  }

  socket.onmessage = (event) => {
    if (event.data instanceof ArrayBuffer) {
      term?.write(new Uint8Array(event.data))
    } else if (typeof event.data === 'string') {
      term?.write(event.data)
    }
  }

  socket.onclose = (event) => {
    connected.value = false
    closedReason.value =
      event.code === 1006 ? '连接中断' : `会话结束${event.reason ? `：${event.reason}` : ''}`
    term?.writeln('\r\n\x1b[2m—— 会话已断开 ——\x1b[0m')
  }

  socket.onerror = () => {
    connected.value = false
  }
}

function reconnect() {
  socket?.close()
  socket = null
  term?.clear()
  connect()
}

onMounted(() => {
  if (!host.value) return

  term = new Terminal({
    fontFamily: 'ui-monospace, "Cascadia Mono", Menlo, Consolas, monospace',
    fontSize: 13,
    cursorBlink: true,
    scrollback: 5000,
    theme: isDark.value ? themes.dark : themes.light,
    // A phone-hosted shell is usually driven from a phone; make selection work.
    macOptionIsMeta: true,
  })
  fit = new FitAddon()
  term.loadAddon(fit)
  term.open(host.value)
  fit.fit()

  term.onData((data) => {
    if (socket?.readyState === WebSocket.OPEN) {
      socket.send(encoder.encode(data))
    }
  })

  observer = new ResizeObserver(() => {
    try {
      fit?.fit()
      sendResize()
    } catch {
      /* the container can be zero-sized mid-transition */
    }
  })
  observer.observe(host.value)

  connect()
})

watch(isDark, (dark) => {
  if (term) term.options.theme = dark ? themes.dark : themes.light
})

onUnmounted(() => {
  observer?.disconnect()
  socket?.close()
  socket = null
  term?.dispose()
  term = null
})
</script>

<template>
  <div class="flex h-full flex-col gap-3 p-4">
    <header class="flex shrink-0 items-center justify-between">
      <h1 class="text-lg font-semibold">终端</h1>
      <div class="flex items-center gap-2">
        <Badge :variant="connected ? 'ok' : 'warn'">
          <IconPlugConnected v-if="connected" />
          <IconPlugConnectedX v-else />
          {{ connected ? '已连接' : closedReason || '未连接' }}
        </Badge>
        <Button v-if="!connected" variant="outline" size="sm" @click="reconnect">重新连接</Button>
      </div>
    </header>

    <div class="min-h-0 flex-1 overflow-hidden rounded-lg border p-2">
      <div ref="host" class="h-full w-full" />
    </div>
  </div>
</template>
