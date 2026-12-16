<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import type { AlignedData } from 'uplot'
import {
  IconActivity,
  IconBattery2,
  IconCpu,
  IconDatabase,
  IconDeviceSdCard,
  IconInfoCircle,
  IconNetwork,
  IconTemperature,
  IconWifi,
  IconWifiOff,
} from '@tabler/icons-vue'
import MetricChart from '@/components/MetricChart.vue'
import StatTile from '@/components/StatTile.vue'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { useMetricsStream } from '@/composables/useMetricsStream'
import { api, type SelfUsage, type SourceStatus } from '@/lib/api'
import { cn, formatBytes, formatDuration, formatRate, formatTime } from '@/lib/utils'

const { latest, samples, connected, silent } = useMetricsStream()

const self = ref<SelfUsage | null>(null)
const sources = ref<SourceStatus[]>([])
const capacityMAh = ref(0)
let selfTimer: number | undefined

async function refreshSelf() {
  try {
    self.value = await api.self()
  } catch {
    /* transient; the next tick will retry */
  }
  try {
    sources.value = (await api.metricSources()).sources
  } catch {
    /* same */
  }
}

onMounted(() => {
  void refreshSelf()
  selfTimer = window.setInterval(refreshSelf, 15_000)
  // Only needed for the runtime estimate, and it only changes when someone edits
  // the settings page, so once per visit is enough.
  api
    .settings()
    .then(({ battery }) => (capacityMAh.value = battery.capacity_mah))
    .catch(() => {})
})
onUnmounted(() => window.clearInterval(selfTimer))

/** The counters this device cannot expose, with the reason for each. */
const unavailable = computed(() => sources.value.filter((s) => !s.ok && s.note !== ''))

/**
 * A stalled sampler is a live fault rather than a permanent limitation of the
 * device, so it is called out separately — the rest of the page would otherwise
 * keep showing the last sample and look merely idle.
 */
const stalled = computed(() => unavailable.value.some((s) => s.metric === 'sampler'))
const deviceLimits = computed(() => unavailable.value.filter((s) => s.metric !== 'sampler'))

/** Sources worth naming when a sample was slow, most expensive first. */
const slowSources = computed(() =>
  sources.value
    .filter((s) => s.took_ms >= 20 && s.metric !== 'sampler')
    .sort((a, b) => b.took_ms - a.took_ms)
    .slice(0, 4),
)

const seconds = computed(() => samples.value.map((s) => s.ts / 1000))

// A metric that could not be measured is charted as a gap rather than as zero:
// an idle phone and a denied counter are both "0" otherwise.
const cpuChart = computed<AlignedData>(() => [
  seconds.value,
  samples.value.map((s) => (s.has_cpu ? s.cpu_percent : null)),
])
const memChart = computed<AlignedData>(() => [seconds.value, samples.value.map((s) => s.mem_percent)])
const netChart = computed<AlignedData>(() => [
  seconds.value,
  samples.value.map((s) => (s.has_net ? s.rx_bps : null)),
  samples.value.map((s) => (s.has_net ? s.tx_bps : null)),
])
const tempChart = computed<AlignedData>(() => [
  seconds.value,
  samples.value.map((s) => (s.has_cpu_temp ? s.cpu_temp_c : null)),
  samples.value.map((s) => (s.battery.has_temp ? s.battery.temp_c : null)),
])

const hasTemps = computed(() =>
  samples.value.some((s) => s.has_cpu_temp || s.battery.has_temp),
)

const memUsed = computed(() => {
  const s = latest.value
  return s ? s.mem_total - s.mem_avail : 0
})
const diskUsedPct = computed(() => {
  const s = latest.value
  if (!s || s.disk_total === 0) return 0
  return ((s.disk_total - s.disk_free) / s.disk_total) * 100
})

/** Battery above 45 °C or held at 100 % is what eventually swells the pack. */
const batteryTone = computed(() => {
  const b = latest.value?.battery
  if (!b?.present) return 'default'
  if (b.has_temp && b.temp_c >= 45) return 'danger'
  if (b.has_temp && b.temp_c >= 40) return 'warn'
  return 'ok'
})

const pct = (v: number | null) => (v === null ? '—' : `${v.toFixed(0)}%`)
const degrees = (v: number | null) => (v === null ? '—' : `${v.toFixed(1)}°`)
const rate = (v: number | null) => (v === null ? '—' : formatRate(v))

/**
 * Charge level when it is readable, otherwise the pack temperature: Android
 * denies /sys/class/power_supply on this kind of device, but the thermal
 * subsystem usually still exposes a battery zone, and on a phone that lives on
 * the charger the temperature is the number worth watching anyway.
 */
const batteryValue = computed(() => {
  const b = latest.value?.battery
  if (!b?.present) return '不可读'
  if (b.percent >= 0) return `${b.percent}%`
  return b.has_temp ? degrees(b.temp_c) : '不可读'
})

const batteryDetail = computed(() => {
  const b = latest.value?.battery
  if (!b?.present) return undefined

  const parts: string[] = []
  if (b.status === 'Charging') parts.push('充电中')
  else if (b.status === 'Discharging') parts.push('放电中')
  else if (b.status === 'Not charging') parts.push('未充电')
  else if (b.status === 'Full') parts.push('已充满')
  else if (b.status !== 'Unknown') parts.push(b.status)

  if (b.has_current) parts.push(`${Math.abs(b.current_ma)} mA`)
  // Only when the tile itself is showing the charge level, or the temperature
  // would appear twice.
  if (b.percent >= 0 && b.has_temp) parts.push(degrees(b.temp_c) + 'C')
  if (b.percent < 0) parts.push('电量不可读')

  const remaining = runtimeSeconds.value
  if (remaining !== null) {
    parts.push(b.current_ma < 0 ? `${formatDuration(remaining)} 充满` : `剩余 ${formatDuration(remaining)}`)
  }
  return parts.length > 0 ? parts.join(' · ') : undefined
})

/**
 * Remaining runtime from charge level, current and the configured pack capacity.
 * Null unless all three are available and the current is above the ADC's own
 * resolution, below which the estimate would be fiction.
 */
const runtimeSeconds = computed(() => {
  const b = latest.value?.battery
  if (!b?.has_current || b.percent < 0 || capacityMAh.value <= 0) return null
  const mA = Math.abs(b.current_ma)
  if (mA < 78) return null
  const mAh = ((b.current_ma < 0 ? 100 - b.percent : b.percent) / 100) * capacityMAh.value
  return (mAh / mA) * 3600
})

/** The detail line under the CPU tile: load average, or why there isn't one. */
const loadDetail = computed(() => {
  const s = latest.value
  if (!s) return undefined
  if (!s.has_load) return '负载不可读'
  return `负载 ${s.load.map((l) => l.toFixed(2)).join(' / ')}`
})
</script>

<template>
  <div class="h-full overflow-y-auto p-4">
    <div class="mx-auto flex max-w-5xl flex-col gap-4">
      <header class="flex items-center justify-between">
        <h1 class="text-lg font-semibold">概览</h1>
        <!-- silent takes precedence: the connection can be open and healthy while
             the server is not sending anything, which is the fault mode that
             every server-reported status is unreachable during. -->
        <Badge v-if="silent" variant="warn">
          <IconWifiOff />
          连接静默
        </Badge>
        <Badge v-else :variant="connected ? 'ok' : 'warn'">
          <IconWifi v-if="connected" />
          <IconWifiOff v-else />
          {{ connected ? '实时' : '重连中' }}
        </Badge>
      </header>

      <div class="grid grid-cols-2 gap-3 lg:grid-cols-3">
        <StatTile
          label="CPU"
          :icon="IconCpu"
          :value="latest?.has_cpu ? pct(latest.cpu_percent) : '不可读'"
          :percent="latest?.has_cpu ? latest.cpu_percent : undefined"
          :detail="loadDetail"
        />
        <StatTile
          label="内存"
          :icon="IconDatabase"
          :value="pct(latest?.mem_percent ?? null)"
          :percent="latest?.mem_percent"
          :detail="latest ? `${formatBytes(memUsed)} / ${formatBytes(latest.mem_total)}（含 Android）` : undefined"
          :tone="(latest?.mem_percent ?? 0) > 85 ? 'warn' : 'default'"
        />
        <StatTile
          label="磁盘"
          :icon="IconDeviceSdCard"
          :value="pct(diskUsedPct)"
          :percent="diskUsedPct"
          :detail="latest ? `可用 ${formatBytes(latest.disk_free)}` : undefined"
          :tone="diskUsedPct > 90 ? 'warn' : 'default'"
        />
        <StatTile
          label="网络"
          :icon="IconNetwork"
          :value="latest?.has_net ? formatRate(latest.rx_bps) : '不可读'"
          :detail="latest?.has_net ? `上行 ${formatRate(latest.tx_bps)}` : undefined"
        />
        <StatTile
          label="CPU 温度"
          :icon="IconTemperature"
          :value="latest?.has_cpu_temp ? degrees(latest.cpu_temp_c) : '不可读'"
          :detail="latest?.has_cpu_temp ? '各核传感器最高值' : undefined"
          :tone="(latest?.cpu_temp_c ?? 0) >= 65 ? 'warn' : 'default'"
        />
        <StatTile
          label="电池"
          :icon="IconBattery2"
          :value="batteryValue"
          :percent="latest && latest.battery.percent >= 0 ? latest.battery.percent : undefined"
          :tone="batteryTone"
          :detail="batteryDetail"
        />
      </div>

      <div class="grid gap-4 lg:grid-cols-2">
        <Card class="gap-3 py-4">
          <CardHeader class="px-4">
            <CardTitle class="text-sm">CPU 使用率</CardTitle>
          </CardHeader>
          <CardContent class="px-2">
            <MetricChart
              :data="cpuChart"
              :series="[{ label: 'CPU', color: '#3b82f6', fill: 'rgba(59,130,246,0.12)' }]"
              :y-min="0"
              :y-max="100"
              :format="pct"
            />
          </CardContent>
        </Card>

        <Card class="gap-3 py-4">
          <CardHeader class="px-4">
            <CardTitle class="text-sm">内存使用率</CardTitle>
          </CardHeader>
          <CardContent class="px-2">
            <MetricChart
              :data="memChart"
              :series="[{ label: '内存', color: '#22c55e', fill: 'rgba(34,197,94,0.12)' }]"
              :y-min="0"
              :y-max="100"
              :format="pct"
            />
          </CardContent>
        </Card>

        <Card class="gap-3 py-4">
          <CardHeader class="px-4">
            <CardTitle class="text-sm">网络吞吐</CardTitle>
          </CardHeader>
          <CardContent class="px-2">
            <MetricChart
              :data="netChart"
              :series="[
                { label: '下行', color: '#3b82f6' },
                { label: '上行', color: '#f59e0b' },
              ]"
              :y-min="0"
              :format="rate"
            />
          </CardContent>
        </Card>

        <Card v-if="hasTemps" class="gap-3 py-4">
          <CardHeader class="px-4">
            <CardTitle class="text-sm">温度</CardTitle>
          </CardHeader>
          <CardContent class="px-2">
            <MetricChart
              :data="tempChart"
              :series="[
                { label: 'SoC', color: '#ef4444' },
                { label: '电池', color: '#f59e0b' },
              ]"
              :format="degrees"
            />
          </CardContent>
        </Card>
      </div>

      <Card v-if="unavailable.length > 0" class="gap-3 py-4">
        <CardHeader class="px-4">
          <CardTitle class="flex items-center gap-2 text-sm">
            <IconInfoCircle class="size-4" />
            指标状态
          </CardTitle>
        </CardHeader>
        <CardContent class="grid gap-2 px-4">
          <div v-for="source in unavailable" :key="source.metric" class="text-sm">
            <Badge v-if="source.metric === 'sampler'" variant="warn">采样停止</Badge>
            <span :class="source.metric === 'sampler' ? 'ml-1.5 font-medium' : 'font-medium'">
              {{ source.label }}
            </span>
            <span class="text-muted-foreground"> —— {{ source.note }}</span>
          </div>
          <p v-if="deviceLimits.length > 0" class="text-muted-foreground text-xs">
            部分传感器可能未挂载或没有读取权限。运行
            <code class="font-mono">./panel -diag</code> 可检查各项数据来源。
          </p>
          <p v-if="stalled" class="text-muted-foreground text-xs">
            采集卡在某个内核读取上。Go 无法中断已经进入内核的读操作，所以面板只能等它返回 ——
            返回后会自己恢复。用 <code class="font-mono">-log</code> 指定的日志文件里有
            goroutine 堆栈，能看出卡在哪个数据源。
          </p>
        </CardContent>
      </Card>

      <Card v-if="self" class="gap-3 py-4">
        <CardHeader class="px-4">
          <CardTitle class="flex items-center gap-2 text-sm">
            <IconActivity class="size-4" />
            面板自身开销
          </CardTitle>
        </CardHeader>
        <CardContent class="grid grid-cols-2 gap-3 px-4 text-sm sm:grid-cols-4">
          <div>
            <div class="text-muted-foreground text-xs">常驻内存 (RSS)</div>
            <div class="font-medium tabular-nums">{{ formatBytes(self.rss_bytes) }}</div>
          </div>
          <div>
            <div class="text-muted-foreground text-xs">Go 堆</div>
            <div class="font-medium tabular-nums">{{ formatBytes(self.heap_alloc_bytes) }}</div>
          </div>
          <div>
            <div class="text-muted-foreground text-xs">协程</div>
            <div class="font-medium tabular-nums">{{ self.goroutines }}</div>
          </div>
          <div>
            <div class="text-muted-foreground text-xs">历史缓冲</div>
            <div class="font-medium tabular-nums">
              {{ formatBytes(self.history_bytes) }}
              <span class="text-muted-foreground text-xs">/ {{ self.history_points }} 点</span>
            </div>
          </div>
          <!-- Collection cost: a source that has to time out shows up here as a
               slow sample, and one that hangs shows up as missed ticks. -->
          <div>
            <div class="text-muted-foreground text-xs">采集耗时</div>
            <div class="font-medium tabular-nums">
              {{ self.sample_last_ms }} ms
              <span class="text-muted-foreground text-xs">/ 峰值 {{ self.sample_max_ms }} ms</span>
            </div>
          </div>
          <div>
            <div class="text-muted-foreground text-xs">采样数</div>
            <div class="font-medium tabular-nums">{{ self.samples_total }}</div>
          </div>
          <div>
            <div class="text-muted-foreground text-xs">超时丢弃的 tick</div>
            <div :class="cn('font-medium tabular-nums', self.ticks_missed > 0 && 'text-warn')">
              {{ self.ticks_missed }}
            </div>
          </div>
          <div v-if="self.suspended_ms > 0">
            <div class="text-muted-foreground text-xs">进程被挂起</div>
            <div class="text-warn font-medium tabular-nums">
              {{ formatDuration(self.suspended_ms / 1000) }}
            </div>
          </div>
        </CardContent>

        <!-- Attribution for the number above. A 350 ms total says nothing about
             which read to go and look at; this does. -->
        <CardContent v-if="slowSources.length > 0" class="px-4">
          <div class="text-muted-foreground mb-1 text-xs">上次采集里最花时间的数据源</div>
          <div class="flex flex-wrap gap-x-4 gap-y-1 text-xs tabular-nums">
            <span v-for="source in slowSources" :key="source.metric">
              {{ source.label }}
              <span class="text-muted-foreground">{{ source.took_ms }} ms</span>
            </span>
          </div>
        </CardContent>
      </Card>

      <p v-if="latest" class="text-muted-foreground text-center text-xs tabular-nums">
        最近采样 {{ formatTime(latest.ts) }}
      </p>
    </div>
  </div>
</template>
