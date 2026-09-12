<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import {
  IconEdit,
  IconLoader2,
  IconPlayerPlay,
  IconPlayerStop,
  IconPlus,
  IconRefresh,
  IconTerminal,
  IconTrash,
} from '@tabler/icons-vue'
import { Badge, type BadgeVariants } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import ServiceFormDialog from '@/components/ServiceFormDialog.vue'
import { confirm } from '@/composables/useConfirm'
import { useLogStream } from '@/composables/useLogStream'
import { api, type ServiceStatus } from '@/lib/api'
import { toast } from '@/lib/toast'
import { cn, formatDuration, formatTime } from '@/lib/utils'

const services = ref<ServiceStatus[]>([])
const loading = ref(true)
const pending = ref<Record<string, boolean>>({})
const selected = ref<string | null>(null)

const formOpen = ref(false)
const editTarget = ref<ServiceStatus | null>(null)

const { lines, connected } = useLogStream(selected)

let poll: number | undefined

async function refresh() {
  try {
    services.value = (await api.services()).services
  } catch (err) {
    toast.error(err)
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  void refresh()
  // Service state changes are infrequent and cheap to poll; a third stream
  // would not earn its complexity.
  poll = window.setInterval(refresh, 5000)
})
onUnmounted(() => window.clearInterval(poll))

async function act(name: string, action: 'start' | 'stop' | 'restart') {
  pending.value = { ...pending.value, [name]: true }
  try {
    await api.serviceAction(name, action)
    toast.success(`${name}: ${action} 已执行`)
    await refresh()
  } catch (err) {
    toast.error(err)
  } finally {
    const next = { ...pending.value }
    delete next[name]
    pending.value = next
  }
}

function create() {
  editTarget.value = null
  formOpen.value = true
}

function edit(svc: ServiceStatus) {
  editTarget.value = svc
  formOpen.value = true
}

async function remove(svc: ServiceStatus) {
  const ok = await confirm({
    title: `删除服务 ${svc.name}？`,
    description: '会从 panel.yaml 里移除这条配置。已经产生的日志也会一起丢弃，磁盘上的文件不受影响。',
    confirmLabel: '删除',
    destructive: true,
  })
  if (!ok) return

  try {
    await api.serviceDelete(svc.name)
    if (selected.value === svc.name) selected.value = null
    toast.success(`${svc.name} 已删除`)
    await refresh()
  } catch (err) {
    toast.error(err)
  }
}

const stateLabel: Record<ServiceStatus['state'], string> = {
  running: '运行中',
  stopped: '已停止',
  backoff: '重启等待',
}

function stateVariant(state: ServiceStatus['state']): BadgeVariants['variant'] {
  if (state === 'running') return 'ok'
  if (state === 'backoff') return 'warn'
  return 'secondary'
}

const streamColor: Record<string, string> = {
  err: 'text-destructive',
  sys: 'text-muted-foreground',
  out: '',
}

const selectedService = computed(() => services.value.find((s) => s.name === selected.value) ?? null)
</script>

<template>
  <div class="flex h-full flex-col gap-4 overflow-y-auto p-4">
    <div class="mx-auto flex w-full max-w-5xl flex-col gap-4">
      <header class="flex items-center justify-between">
        <h1 class="text-lg font-semibold">服务</h1>
        <div class="flex items-center gap-2">
          <Button variant="outline" size="sm" :disabled="loading" @click="refresh">
            <IconRefresh :class="cn(loading && 'animate-spin')" />
            刷新
          </Button>
          <Button size="sm" @click="create">
            <IconPlus />
            新建服务
          </Button>
        </div>
      </header>

      <Card class="gap-0 py-0">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>名称</TableHead>
              <TableHead>状态</TableHead>
              <TableHead class="hidden sm:table-cell">PID</TableHead>
              <TableHead class="hidden sm:table-cell">运行时长</TableHead>
              <TableHead class="hidden md:table-cell">重启</TableHead>
              <TableHead class="text-right">操作</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-if="services.length === 0">
              <TableCell colspan="6" class="text-muted-foreground py-8 text-center text-sm">
                {{ loading ? '加载中…' : '还没有服务，点右上角「新建服务」添加一个' }}
              </TableCell>
            </TableRow>

            <TableRow
              v-for="svc in services"
              :key="svc.name"
              :class="cn('cursor-pointer', selected === svc.name && 'bg-muted/60')"
              @click="selected = svc.name"
            >
              <TableCell>
                <div class="flex items-center gap-1.5">
                  <span class="font-medium">{{ svc.name }}</span>
                  <Badge v-if="svc.autostart" variant="outline">自启</Badge>
                </div>
                <div class="text-muted-foreground max-w-[16rem] truncate font-mono text-xs">
                  {{ svc.command }}
                </div>
              </TableCell>
              <TableCell>
                <Badge :variant="stateVariant(svc.state)">{{ stateLabel[svc.state] }}</Badge>
              </TableCell>
              <TableCell class="hidden tabular-nums sm:table-cell">
                {{ svc.pid || '—' }}
              </TableCell>
              <TableCell class="hidden tabular-nums sm:table-cell">
                {{ svc.state === 'running' ? formatDuration(svc.uptime_seconds) : '—' }}
              </TableCell>
              <TableCell class="hidden tabular-nums md:table-cell">{{ svc.restarts }}</TableCell>
              <TableCell class="text-right whitespace-nowrap">
                <div class="inline-flex gap-1" @click.stop>
                  <Button
                    v-if="svc.state !== 'running'"
                    variant="ghost"
                    size="icon"
                    title="启动"
                    :disabled="pending[svc.name]"
                    @click="act(svc.name, 'start')"
                  >
                    <IconLoader2 v-if="pending[svc.name]" class="animate-spin" />
                    <IconPlayerPlay v-else />
                  </Button>
                  <Button
                    v-else
                    variant="ghost"
                    size="icon"
                    title="停止"
                    :disabled="pending[svc.name]"
                    @click="act(svc.name, 'stop')"
                  >
                    <IconLoader2 v-if="pending[svc.name]" class="animate-spin" />
                    <IconPlayerStop v-else />
                  </Button>
                  <Button
                    variant="ghost"
                    size="icon"
                    title="重启"
                    :disabled="pending[svc.name]"
                    @click="act(svc.name, 'restart')"
                  >
                    <IconRefresh />
                  </Button>
                  <Button
                    variant="ghost"
                    size="icon"
                    title="编辑"
                    :disabled="svc.state !== 'stopped'"
                    @click="edit(svc)"
                  >
                    <IconEdit />
                  </Button>
                  <Button
                    variant="ghost"
                    size="icon"
                    title="删除"
                    :disabled="svc.state !== 'stopped'"
                    @click="remove(svc)"
                  >
                    <IconTrash class="text-destructive" />
                  </Button>
                </div>
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
      </Card>

      <Card v-if="selected" class="gap-3 py-4">
        <CardHeader class="flex-row items-center justify-between px-4">
          <CardTitle class="flex items-center gap-2 text-sm">
            <IconTerminal class="size-4" />
            {{ selected }} 日志
          </CardTitle>
          <div class="flex items-center gap-2">
            <Badge :variant="connected ? 'ok' : 'warn'">{{ connected ? '实时' : '重连中' }}</Badge>
            <Button variant="ghost" size="sm" @click="selected = null">关闭</Button>
          </div>
        </CardHeader>
        <CardContent class="px-4">
          <p v-if="selectedService?.last_exit" class="text-muted-foreground mb-2 text-xs">
            上次退出：{{ selectedService.last_exit }}
          </p>
          <!-- column-reverse keeps the newest line pinned to the bottom without
               any scroll bookkeeping. -->
          <div class="bg-muted/40 flex h-72 flex-col-reverse overflow-y-auto rounded-md p-2 font-mono text-xs">
            <div>
              <div v-for="line in lines" :key="line.seq" class="flex gap-2 py-px">
                <span class="text-muted-foreground shrink-0 tabular-nums">{{ formatTime(line.ts) }}</span>
                <span :class="cn('break-all whitespace-pre-wrap', streamColor[line.stream])">{{ line.text }}</span>
              </div>
              <p v-if="lines.length === 0" class="text-muted-foreground">暂无输出</p>
            </div>
          </div>
        </CardContent>
      </Card>
    </div>

    <ServiceFormDialog v-model:open="formOpen" :service="editTarget" @saved="refresh" />
  </div>
</template>
