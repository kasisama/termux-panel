<script setup lang="ts">
import { onMounted, onUnmounted, shallowRef, useTemplateRef, watch } from 'vue'
import uPlot, { type AlignedData, type Options } from 'uplot'

const props = withDefaults(
  defineProps<{
    /** uPlot aligned data: [timestamps, ...series]. Timestamps in seconds. */
    data: AlignedData
    series: { label: string; color: string; fill?: string }[]
    height?: number
    yMin?: number
    yMax?: number
    /** Formats a y value for the tooltip/legend. */
    format?: (value: number | null) => string
  }>(),
  { height: 140 },
)

const host = useTemplateRef<HTMLDivElement>('host')
const chart = shallowRef<uPlot | null>(null)
let observer: ResizeObserver | null = null

// Grid and axis colours are given as translucent grey rather than read from the
// theme's oklch tokens: canvas colour parsing varies, and a chart that silently
// fails to draw is worse than one that is a shade off.
const axisStroke = 'rgba(128,128,128,0.85)'
const gridStroke = 'rgba(128,128,128,0.18)'

function buildOptions(width: number): Options {
  return {
    width,
    height: props.height,
    padding: [8, 8, 0, 0],
    cursor: { y: false, points: { size: 5 } },
    legend: { show: props.series.length > 1 },
    scales: { y: { range: [props.yMin ?? null, props.yMax ?? null] as never } },
    axes: [
      {
        stroke: axisStroke,
        grid: { stroke: gridStroke, width: 1 },
        ticks: { stroke: gridStroke, width: 1 },
        font: '11px ui-sans-serif, system-ui, sans-serif',
      },
      {
        stroke: axisStroke,
        grid: { stroke: gridStroke, width: 1 },
        ticks: { stroke: gridStroke, width: 1 },
        font: '11px ui-sans-serif, system-ui, sans-serif',
        size: 44,
        values: props.format
          ? (_u, splits) => splits.map((v) => props.format!(v))
          : undefined,
      },
    ],
    series: [
      {},
      ...props.series.map((s) => ({
        label: s.label,
        stroke: s.color,
        fill: s.fill,
        width: 1.5,
        points: { show: false },
        value: props.format ? (_u: uPlot, v: number | null) => props.format!(v) : undefined,
      })),
    ],
  }
}

function mount() {
  if (!host.value) return
  const width = host.value.clientWidth || 320
  chart.value = new uPlot(buildOptions(width), props.data, host.value)
}

onMounted(() => {
  mount()
  if (host.value) {
    observer = new ResizeObserver((entries) => {
      const width = entries[0]?.contentRect.width ?? 0
      if (width > 0) chart.value?.setSize({ width, height: props.height })
    })
    observer.observe(host.value)
  }
})

onUnmounted(() => {
  observer?.disconnect()
  chart.value?.destroy()
  chart.value = null
})

watch(
  () => props.data,
  (data) => chart.value?.setData(data),
)
</script>

<template>
  <div ref="host" class="w-full" />
</template>
