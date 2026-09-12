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
import { pendingPrompt, settlePrompt } from '@/composables/usePrompt'

const value = ref('')
// Input renders a single <input> as its root, so the component instance's $el is
// that element — enough to select its text without Input having to expose a ref.
const field = ref<{ $el: HTMLInputElement } | null>(null)

const open = computed({
  get: () => pendingPrompt.value !== null,
  set: (isOpen) => {
    if (!isOpen) settlePrompt(null)
  },
})

// Refill on each ask, and select the text so a rename can be typed over
// immediately — the same behaviour window.prompt had.
watch(pendingPrompt, (asking) => {
  if (!asking) return
  value.value = asking.initial ?? ''
  window.setTimeout(() => field.value?.$el.select(), 0)
})

const trimmed = computed(() => value.value.trim())
const submittable = computed(() => pendingPrompt.value?.allowEmpty === true || trimmed.value !== '')

function submit() {
  if (!submittable.value) return
  settlePrompt(trimmed.value)
}
</script>

<template>
  <Dialog v-model:open="open">
    <DialogContent v-if="pendingPrompt" class="sm:max-w-sm">
      <DialogHeader>
        <DialogTitle>{{ pendingPrompt.title }}</DialogTitle>
        <DialogDescription v-if="pendingPrompt.description">
          {{ pendingPrompt.description }}
        </DialogDescription>
      </DialogHeader>

      <div class="grid gap-1.5">
        <Label for="prompt-value">{{ pendingPrompt.label }}</Label>
        <Input
          id="prompt-value"
          ref="field"
          v-model="value"
          :placeholder="pendingPrompt.placeholder"
          autocomplete="off"
          spellcheck="false"
          @keydown.enter.prevent="submit"
        />
      </div>

      <DialogFooter>
        <Button variant="outline" @click="settlePrompt(null)">取消</Button>
        <Button :disabled="!submittable" @click="submit">
          {{ pendingPrompt.confirmLabel ?? '确定' }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
