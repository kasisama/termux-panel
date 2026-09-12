import { ref } from 'vue'

export interface ConfirmOptions {
  title: string
  description?: string
  confirmLabel?: string
  cancelLabel?: string
  /** Styles the confirm button as destructive, for deletes. */
  destructive?: boolean
}

interface PendingConfirm extends ConfirmOptions {
  resolve: (confirmed: boolean) => void
}

/**
 * The dialog currently being asked, or null. ConfirmDialog renders this; it is
 * mounted once in App.vue so any view can ask without owning dialog state.
 */
export const pendingConfirm = ref<PendingConfirm | null>(null)

/**
 * Replaces window.confirm with an AlertDialog, keeping the same shape: await it,
 * get a boolean. The promise settles exactly once — including when the dialog is
 * dismissed with Escape, which resolves false rather than leaving the caller
 * waiting forever.
 */
export function confirm(options: ConfirmOptions): Promise<boolean> {
  // One at a time. A second ask supersedes the first, which is declined so its
  // caller unblocks.
  pendingConfirm.value?.resolve(false)

  return new Promise<boolean>((resolve) => {
    pendingConfirm.value = { ...options, resolve }
  })
}

export function settleConfirm(confirmed: boolean) {
  const current = pendingConfirm.value
  pendingConfirm.value = null
  current?.resolve(confirmed)
}
