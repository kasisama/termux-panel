<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { api, STOP_SIGNALS, type ServiceDraft, type ServiceStatus } from '@/lib/api'
import { toast } from '@/lib/toast'

const props = defineProps<{
  /** The service being edited, or null to create a new one. */
  service: ServiceStatus | null
}>()
const emit = defineEmits<{ saved: [name: string] }>()

const open = defineModel<boolean>('open', { default: false })
const saving = ref(false)

const form = ref<ServiceDraft>(blank())
const envText = ref('')

function blank(): ServiceDraft {
  return {
    name: '',
    command: '',
    dir: '',
    env: {},
    autostart: true,
    autorestart: true,
    stop_signal: 'TERM',
  }
}

// The form is filled on open rather than on prop change, so reopening after a
// cancelled edit does not show what was half-typed last time.
watch(open, (isOpen) => {
  if (!isOpen) return
  const svc = props.service
  form.value = svc
    ? {
        name: svc.name,
        command: svc.command,
        dir: svc.dir,
        env: { ...(svc.env ?? {}) },
        autostart: svc.autostart,
        autorestart: svc.autorestart,
        stop_signal: svc.stop_signal || 'TERM',
      }
    : blank()
  envText.value = Object.entries(form.value.env)
    .map(([key, value]) => `${key}=${value}`)
    .join('\n')
})

const editing = computed(() => props.service !== null)

/** Parses KEY=VALUE lines, ignoring blanks and # comments. */
function parseEnv(text: string): Record<string, string> {
  const out: Record<string, string> = {}
  for (const raw of text.split('\n')) {
    const line = raw.trim()
    if (line === '' || line.startsWith('#')) continue
    const eq = line.indexOf('=')
    if (eq <= 0) throw new Error(`环境变量这一行缺少等号：${line}`)
    out[line.slice(0, eq).trim()] = line.slice(eq + 1)
  }
  return out
}

async function save() {
  saving.value = true
  try {
    const draft: ServiceDraft = { ...form.value, env: parseEnv(envText.value) }
    if (editing.value && props.service) {
      await api.serviceUpdate(props.service.name, draft)
      toast.success(`${draft.name} 已保存`)
    } else {
      await api.serviceCreate(draft)
      toast.success(`${draft.name} 已创建${draft.autostart ? '并启动' : ''}`)
    }
    open.value = false
    emit('saved', draft.name)
  } catch (err) {
    toast.error(err)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <Dialog v-model:open="open">
    <!-- A long form on a phone has to scroll rather than run off the screen. -->
    <DialogContent class="max-h-[calc(100dvh-2rem)] overflow-y-auto">
      <DialogHeader>
        <DialogTitle>{{ editing ? '编辑服务' : '新建服务' }}</DialogTitle>
        <DialogDescription>
          {{
            editing
              ? '改动会写回 panel.yaml。运行中的服务不能修改，请先停止。'
              : '命令通过 /bin/sh -c 执行，所以管道和重定向都可以直接写。'
          }}
        </DialogDescription>
      </DialogHeader>

      <div class="grid gap-3">
        <div class="grid gap-1.5">
          <Label for="svc-name">名称</Label>
          <Input id="svc-name" v-model="form.name" placeholder="my-api" autocomplete="off" />
          <p class="text-muted-foreground text-xs">中文可以用。不能有空格和斜杠，也不能以点开头。</p>
        </div>

        <div class="grid gap-1.5">
          <Label for="svc-command">启动命令</Label>
          <Textarea
            id="svc-command"
            v-model="form.command"
            spellcheck="false"
            class="font-mono text-xs"
            placeholder="node server.js 2>&amp;1"
          />
        </div>

        <div class="grid gap-1.5">
          <Label for="svc-dir">工作目录</Label>
          <Input id="svc-dir" v-model="form.dir" class="font-mono text-xs" placeholder="/root/app（可留空）" />
          <p class="text-muted-foreground text-xs">留空则继承面板自己的工作目录；填写时必须是绝对路径。</p>
        </div>

        <div class="grid gap-1.5">
          <Label for="svc-env">环境变量</Label>
          <Textarea id="svc-env" v-model="envText" spellcheck="false" class="font-mono text-xs" placeholder="PORT=3000" />
          <p class="text-muted-foreground text-xs">每行一个 KEY=VALUE，叠加在面板自身的环境之上。</p>
        </div>

        <div class="grid gap-1.5 *:data-[slot=native-select-wrapper]:w-full">
          <Label for="svc-signal">停止信号</Label>
          <NativeSelect id="svc-signal" v-model="form.stop_signal">
            <NativeSelectOption v-for="signal in STOP_SIGNALS" :key="signal" :value="signal">SIG{{ signal }}</NativeSelectOption>
          </NativeSelect>
        </div>

        <div class="flex items-center justify-between gap-4 rounded-md border p-3">
          <div class="grid gap-0.5">
            <Label for="svc-autostart" class="font-normal">随面板启动</Label>
            <p class="text-muted-foreground text-xs">新建时会立刻启动一次</p>
          </div>
          <Switch id="svc-autostart" v-model="form.autostart" />
        </div>

        <div class="flex items-center justify-between gap-4 rounded-md border p-3">
          <div class="grid gap-0.5">
            <Label for="svc-autorestart" class="font-normal">崩溃后自动重启</Label>
            <p class="text-muted-foreground text-xs">指数退避，最长等 1 分钟</p>
          </div>
          <Switch id="svc-autorestart" v-model="form.autorestart" />
        </div>
      </div>

      <DialogFooter>
        <Button variant="outline" :disabled="saving" @click="open = false">取消</Button>
        <Button :disabled="saving || form.name === '' || form.command === ''" @click="save">
          {{ editing ? '保存' : '创建' }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
