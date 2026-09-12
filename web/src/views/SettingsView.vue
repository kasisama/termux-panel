<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { IconBattery2, IconDeviceFloppy, IconRefresh } from '@tabler/icons-vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect, NativeSelectOptGroup, NativeSelectOption } from '@/components/ui/native-select'
import { useMetricsStream } from '@/composables/useMetricsStream'
import { api, type BatterySettings, type ThermalZone } from '@/lib/api'
import { toast } from '@/lib/toast'
import { cn, formatDuration } from '@/lib/utils'

// The live sample is the feedback loop for this page: pick a zone, save, and the
// battery line below changes within one sampling interval. That is the only way
// to confirm the choice, since the panel cannot tell a percentage from a
// temperature on its own.
const { latest } = useMetricsStream()

const zones = ref<ThermalZone[]>([])
const form = ref<BatterySettings>({ charge_zone_type: '', capacity_mah: 0 })
const original = ref<BatterySettings>({ charge_zone_type: '', capacity_mah: 0 })
const loading = ref(true)
const refreshing = ref(false)
const saving = ref(false)

async function loadZones() {
  refreshing.value = true
  try {
    zones.value = (await api.thermalZones()).zones
  } catch (err) {
    toast.error(err)
  } finally {
    refreshing.value = false
  }
}

onMounted(async () => {
  try {
    const { battery } = await api.settings()
    form.value = { ...battery }
    original.value = { ...battery }
  } catch (err) {
    toast.error(err)
  } finally {
    loading.value = false
  }
  await loadZones()
})

const roleLabel: Record<string, string> = {
  cpu_temp: 'CPU 温度',
  battery_temp: '电池温度',
  battery_current: '电池电流',
  battery_charge: '电池电量',
}

/**
 * One option per distinct type string, because that is what gets saved: two
 * zones with the same type would be indistinguishable in the config file.
 */
function dedupe(list: ThermalZone[]): ThermalZone[] {
  const seen = new Set<string>()
  return list.filter((zone) => {
    if (zone.type === '' || seen.has(zone.type)) return false
    seen.add(zone.type)
    return true
  })
}

// Values in 0–100 are the plausible charge levels; everything else is offered
// too, in case this device numbers things differently.
const candidates = computed(() => dedupe(zones.value.filter((z) => z.readable && z.plausible_charge)))
const others = computed(() => dedupe(zones.value.filter((z) => !(z.readable && z.plausible_charge))))

function zoneLabel(zone: ThermalZone): string {
  const reading = zone.readable ? `读数 ${zone.raw}` : '不可读'
  const role = roleLabel[zone.role]
  return `${zone.type} — ${reading}${role ? ` — 已用作${role}` : ''}`
}

const dirty = computed(
  () =>
    form.value.charge_zone_type !== original.value.charge_zone_type ||
    form.value.capacity_mah !== original.value.capacity_mah,
)

const battery = computed(() => latest.value?.battery ?? null)

/**
 * Time to empty while discharging, or to full while charging. Both need the pack
 * capacity, which is why this page asks for it: charge_full lives in the
 * power_supply directory Android denies.
 */
const runtime = computed(() => {
  const b = battery.value
  const capacity = form.value.capacity_mah
  if (!b || !b.has_current || b.percent < 0 || capacity <= 0) return null
  const mA = Math.abs(b.current_ma)
  if (mA < 78) return null // inside the ADC's own resolution; the estimate would be fiction

  const charging = b.current_ma < 0
  const mAh = ((charging ? 100 - b.percent : b.percent) / 100) * capacity
  return { charging, seconds: (mAh / mA) * 3600 }
})

async function save() {
  saving.value = true
  try {
    const { battery: saved } = await api.saveSettings({
      charge_zone_type: form.value.charge_zone_type,
      capacity_mah: Number(form.value.capacity_mah) || 0,
    })
    form.value = { ...saved }
    original.value = { ...saved }
    toast.success('已保存到 panel.yaml，下一次采样生效')
    await loadZones()
  } catch (err) {
    toast.error(err)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div class="h-full overflow-y-auto p-4">
    <div class="mx-auto flex max-w-3xl flex-col gap-4">
      <header>
        <h1 class="text-lg font-semibold">设置</h1>
        <p class="text-muted-foreground text-sm">
          这里配置面板无法自己发现的东西。改动写回 panel.yaml。
        </p>
      </header>

      <Card class="gap-4 py-4">
        <CardHeader class="px-4">
          <CardTitle class="flex items-center gap-2 text-sm">
            <IconBattery2 class="size-4" />
            电池
          </CardTitle>
          <CardDescription>
            Android 拒绝了 /sys/class/power_supply，所以电量只能从某个 thermal zone 读。
            高通设备上通常是 type 为 <code class="font-mono">soc</code> 的那个 ——
            State Of Charge（电量），不是 System on Chip（温度）。
          </CardDescription>
        </CardHeader>

        <CardContent class="grid gap-4 px-4">
          <!-- NativeSelect's wrapper is w-fit upstream; the zone labels are long
               enough that it has to be held to the column width instead. -->
          <div class="grid gap-1.5 *:data-[slot=native-select-wrapper]:w-full">
            <div class="flex items-center justify-between gap-2">
              <Label for="charge-zone">电量数据来源</Label>
              <Button variant="ghost" size="sm" :disabled="refreshing" @click="loadZones">
                <IconRefresh :class="cn(refreshing && 'animate-spin')" />
                刷新读数
              </Button>
            </div>
            <NativeSelect id="charge-zone" v-model="form.charge_zone_type" :disabled="loading">
              <NativeSelectOption value="">不启用（电量显示为不可读）</NativeSelectOption>
              <NativeSelectOptGroup v-if="candidates.length > 0" label="可能是电量（读数在 0–100）">
                <NativeSelectOption v-for="zone in candidates" :key="zone.type" :value="zone.type">
                  {{ zoneLabel(zone) }}
                </NativeSelectOption>
              </NativeSelectOptGroup>
              <NativeSelectOptGroup v-if="others.length > 0" label="其它 zone（读数不像百分比）">
                <NativeSelectOption v-for="zone in others" :key="zone.type" :value="zone.type">
                  {{ zoneLabel(zone) }}
                </NativeSelectOption>
              </NativeSelectOptGroup>
            </NativeSelect>
            <p class="text-muted-foreground text-xs">
              把读数和手机自己显示的电量对一下，对上了就是它。点「刷新读数」可以重新采一次；
              真正的温度传感器会在 30–40 这一带，和电量撞车时用充放电让电量变一下再对。
            </p>
          </div>

          <div class="grid gap-1.5">
            <Label for="capacity">电池容量（mAh）</Label>
            <Input
              id="capacity"
              v-model="form.capacity_mah"
              type="number"
              min="0"
              max="100000"
              placeholder="4000"
            />
            <p class="text-muted-foreground text-xs">
              只用来估算剩余续航。填 0 表示不估算。内核里的 charge_full 也在被拒的
              power_supply 目录下，所以只能手填 —— 看电池上的标称值或者机型参数。
            </p>
          </div>

          <div class="flex items-center gap-2">
            <Button :disabled="!dirty || saving || loading" @click="save">
              <IconDeviceFloppy />
              保存
            </Button>
            <span v-if="dirty" class="text-muted-foreground text-xs">有未保存的改动</span>
          </div>
        </CardContent>
      </Card>

      <Card class="gap-3 py-4">
        <CardHeader class="px-4">
          <CardTitle class="text-sm">面板现在读到的电池</CardTitle>
          <CardDescription>实时采样，保存后最多一个采样间隔就会变。</CardDescription>
        </CardHeader>
        <CardContent class="px-4">
          <div v-if="!battery" class="text-muted-foreground text-sm">等待第一个采样点…</div>
          <div v-else class="grid grid-cols-2 gap-3 text-sm sm:grid-cols-4">
            <div>
              <div class="text-muted-foreground text-xs">电量</div>
              <div class="font-medium tabular-nums">
                {{ battery.percent >= 0 ? `${battery.percent}%` : '不可读' }}
              </div>
            </div>
            <div>
              <div class="text-muted-foreground text-xs">温度</div>
              <div class="font-medium tabular-nums">
                {{ battery.has_temp ? `${battery.temp_c.toFixed(1)}°C` : '不可读' }}
              </div>
            </div>
            <div>
              <div class="text-muted-foreground text-xs">电流</div>
              <div class="font-medium tabular-nums">
                {{ battery.has_current ? `${battery.current_ma} mA` : '不可读' }}
              </div>
            </div>
            <div>
              <div class="text-muted-foreground text-xs">状态</div>
              <div class="font-medium">
                <Badge v-if="battery.status === 'Charging'" variant="ok">充电中</Badge>
                <Badge v-else-if="battery.status === 'Discharging'" variant="secondary">放电中</Badge>
                <Badge v-else variant="outline">未知</Badge>
              </div>
            </div>
          </div>

          <p v-if="runtime" class="text-muted-foreground mt-3 text-xs">
            按当前电流估算：{{ runtime.charging ? '约' : '还能撑约' }}
            {{ formatDuration(runtime.seconds) }}{{ runtime.charging ? ' 充满' : '' }}。
            电流是 78 mA 一档的量化值，负载一变这个数就跟着变，只能当量级看。
          </p>
        </CardContent>
      </Card>
    </div>
  </div>
</template>
