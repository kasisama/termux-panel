import { ref } from 'vue'

export interface PromptOptions {
  title: string
  description?: string
  label: string
  /** Prefilled value, e.g. the current name when renaming. */
  initial?: string
  placeholder?: string
  confirmLabel?: string
  /**
   * Accept an empty answer. Off by default because most callers need a name;
   * the extract dialog uses it, where blank means "the current directory".
   */
  allowEmpty?: boolean
}

interface PendingPrompt extends PromptOptions {
  resolve: (value: string | null) => void
}

/** The prompt currently being asked. Rendered by PromptDialog in App.vue. */
export const pendingPrompt = ref<PendingPrompt | null>(null)

/**
 * Replaces window.prompt: await it and get the trimmed string, or null if the
 * dialog was dismissed. Like confirm(), the promise settles exactly once even
 * when the user presses Escape.
 */
export function prompt(options: PromptOptions): Promise<string | null> {
  pendingPrompt.value?.resolve(null)

  return new Promise<string | null>((resolve) => {
    pendingPrompt.value = { ...options, resolve }
  })
}

export function settlePrompt(value: string | null) {
  const current = pendingPrompt.value
  pendingPrompt.value = null
  current?.resolve(value)
}
