<script setup lang="ts">
import type { Component } from 'vue'
import { cn } from '@/lib/utils'

const props = defineProps<{
  label: string
  value: string
  icon?: Component
  /** Optional secondary line, e.g. "3.2 GiB / 7.6 GiB". */
  detail?: string
  /** 0–100; renders a meter under the value when provided. */
  percent?: number
  tone?: 'default' | 'ok' | 'warn' | 'danger'
}>()

const barTone = {
  default: 'bg-chart-1',
  ok: 'bg-ok',
  warn: 'bg-warn',
  danger: 'bg-destructive',
}
</script>

<template>
  <div class="bg-card flex flex-col gap-1 rounded-xl border p-3">
    <div class="text-muted-foreground flex items-center gap-1.5 text-xs">
      <component :is="props.icon" v-if="props.icon" class="size-3.5" />
      <span>{{ props.label }}</span>
    </div>

    <div class="text-xl font-semibold tabular-nums">{{ props.value }}</div>

    <div v-if="props.percent !== undefined" class="bg-muted h-1 overflow-hidden rounded-full">
      <div
        :class="cn('h-full rounded-full transition-[width] duration-500', barTone[props.tone ?? 'default'])"
        :style="{ width: `${Math.min(100, Math.max(0, props.percent))}%` }"
      />
    </div>

    <div v-if="props.detail" class="text-muted-foreground text-xs tabular-nums">
      {{ props.detail }}
    </div>
  </div>
</template>
