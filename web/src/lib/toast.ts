import { toast as sonner } from 'vue-sonner'

/**
 * Adapter over vue-sonner (the `sonner` component from the shadcn-vue registry).
 * Every caller in the panel reports a failure by handing over whatever `catch`
 * gave it, which is `unknown`; sonner wants a string, so normalize here rather
 * than at ~30 call sites.
 */
function messageOf(value: unknown): string {
  return value instanceof Error ? value.message : String(value)
}

export const toast = {
  info: (message: string) => sonner.info(message),
  success: (message: string) => sonner.success(message),
  error: (value: unknown) => sonner.error(messageOf(value)),
}
