<script setup lang="ts">
import { computed } from 'vue'
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Button } from '@/components/ui/button'
import { pendingConfirm, settleConfirm } from '@/composables/useConfirm'

/**
 * The two buttons are plain Buttons, not AlertDialogAction / AlertDialogCancel.
 * Those are both DialogClose underneath, which carries its own click handler that
 * closes the dialog — and Vue runs a component's own handler before a listener
 * inherited from the parent. So `@click="settleConfirm(true)"` on an
 * AlertDialogAction fires *after* the close has already driven the open setter
 * below and resolved the promise false: every confirm silently answered "no" and
 * the caller returned without doing anything. Owning the buttons keeps the answer
 * and the close in one place, the same way PromptDialog does it.
 */
const open = computed({
  get: () => pendingConfirm.value !== null,
  // Escape or a click outside counts as declining, so the awaiting caller always
  // gets an answer.
  set: (value) => {
    if (!value) settleConfirm(false)
  },
})
</script>

<template>
  <AlertDialog v-model:open="open">
    <AlertDialogContent v-if="pendingConfirm">
      <AlertDialogHeader>
        <AlertDialogTitle>{{ pendingConfirm.title }}</AlertDialogTitle>
        <AlertDialogDescription v-if="pendingConfirm.description">
          {{ pendingConfirm.description }}
        </AlertDialogDescription>
      </AlertDialogHeader>
      <AlertDialogFooter>
        <Button variant="outline" @click="settleConfirm(false)">
          {{ pendingConfirm.cancelLabel ?? '取消' }}
        </Button>
        <Button
          :variant="pendingConfirm.destructive ? 'destructive' : 'default'"
          @click="settleConfirm(true)"
        >
          {{ pendingConfirm.confirmLabel ?? '确定' }}
        </Button>
      </AlertDialogFooter>
    </AlertDialogContent>
  </AlertDialog>
</template>
