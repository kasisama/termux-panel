<script setup lang="ts">
import { nextTick, onMounted, ref, useTemplateRef } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { IconLoader2, IconLock } from '@tabler/icons-vue'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { api } from '@/lib/api'

const route = useRoute()
const router = useRouter()

const password = ref('')
const error = ref('')
const busy = ref(false)
const field = useTemplateRef<InstanceType<typeof Input>>('field')

onMounted(async () => {
  await nextTick()
  // Focus the only thing on the page.
  field.value?.$el?.focus?.()
})

async function submit() {
  if (busy.value || password.value === '') return
  busy.value = true
  error.value = ''
  try {
    await api.login(password.value)
    const redirect = route.query.redirect
    await router.replace(typeof redirect === 'string' ? redirect : { name: 'overview' })
  } catch (err) {
    error.value = err instanceof Error ? err.message : String(err)
    password.value = ''
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="flex h-full items-center justify-center p-4">
    <Card class="w-full max-w-sm">
      <CardHeader>
        <CardTitle class="flex items-center gap-2">
          <IconLock class="size-4" />
          Termux Panel
        </CardTitle>
        <CardDescription>输入面板密码以继续</CardDescription>
      </CardHeader>

      <CardContent>
        <form class="flex flex-col gap-4" @submit.prevent="submit">
          <div class="flex flex-col gap-2">
            <Label for="password">密码</Label>
            <Input
              id="password"
              ref="field"
              v-model="password"
              type="password"
              autocomplete="current-password"
              :disabled="busy"
            />
          </div>

          <p v-if="error" class="text-destructive text-sm" role="alert">{{ error }}</p>

          <Button type="submit" :disabled="busy || password === ''">
            <IconLoader2 v-if="busy" class="animate-spin" />
            登录
          </Button>
        </form>
      </CardContent>
    </Card>
  </div>
</template>
