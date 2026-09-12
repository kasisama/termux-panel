<script setup lang="ts">
import { computed } from 'vue'
import { RouterLink, RouterView, useRoute, useRouter } from 'vue-router'
import { useDark, useToggle } from '@vueuse/core'
import {
  IconFolder,
  IconGauge,
  IconLogout,
  IconMoon,
  IconServer2,
  IconSettings,
  IconSun,
  IconTerminal2,
} from '@tabler/icons-vue'
import { Button, buttonVariants } from '@/components/ui/button'
import { Toaster } from '@/components/ui/sonner'
import ConfirmDialog from '@/components/ConfirmDialog.vue'
import PromptDialog from '@/components/PromptDialog.vue'
import { api, authState } from '@/lib/api'
import { cn } from '@/lib/utils'

const route = useRoute()
const router = useRouter()

// useDark toggles `.dark` on <html>, which is what the @custom-variant in
// style.css keys off.
const isDark = useDark()
const toggleDark = useToggle(isDark)

const bare = computed(() => route.meta.public === true)

const nav = [
  { name: 'overview', label: '概览', icon: IconGauge },
  { name: 'services', label: '服务', icon: IconServer2 },
  { name: 'files', label: '文件', icon: IconFolder },
  { name: 'terminal', label: '终端', icon: IconTerminal2 },
  { name: 'settings', label: '设置', icon: IconSettings },
]

async function logout() {
  await api.logout()
  void router.push({ name: 'login' })
}
</script>

<template>
  <!-- top-center with a close affordance, matching where the panel has always
       put its toasts; sonner's own defaults are bottom-right and 4s. -->
  <Toaster position="top-center" :duration="4500" close-button />
  <!-- Mounted once, so every view can await confirm() without owning a dialog. -->
  <ConfirmDialog />
  <PromptDialog />

  <RouterView v-if="bare" />

  <div v-else class="flex h-full flex-col md:flex-row">
    <!-- Sidebar on desktop, bottom bar on a phone-sized screen. -->
    <aside
      class="bg-card order-last flex shrink-0 items-center gap-1 border-t px-2 py-1.5 md:order-first md:w-52 md:flex-col md:items-stretch md:border-t-0 md:border-r md:px-3 md:py-4"
    >
      <div class="hidden px-2 pb-4 md:block">
        <div class="text-sm font-semibold">Termux Panel</div>
        <div class="text-muted-foreground text-xs tabular-nums">
          {{ authState.version || '—' }}
        </div>
      </div>

      <nav class="flex flex-1 justify-around gap-1 md:flex-col md:justify-start">
        <RouterLink
          v-for="item in nav"
          :key="item.name"
          :to="{ name: item.name }"
          :class="
            cn(
              buttonVariants({ variant: 'ghost' }),
              'h-auto flex-col gap-0.5 px-3 py-1.5 md:h-9 md:flex-row md:justify-start md:gap-2 md:py-2',
              route.name === item.name && 'bg-secondary text-secondary-foreground',
            )
          "
        >
          <component :is="item.icon" />
          <span class="text-[11px] md:text-sm">{{ item.label }}</span>
        </RouterLink>
      </nav>

      <div class="flex gap-1 md:mt-auto md:pt-4">
        <Button variant="ghost" size="icon" :title="isDark ? '切换到浅色' : '切换到深色'" @click="toggleDark()">
          <IconSun v-if="isDark" />
          <IconMoon v-else />
        </Button>
        <Button variant="ghost" size="icon" title="退出登录" @click="logout">
          <IconLogout />
        </Button>
      </div>
    </aside>

    <main class="min-w-0 flex-1 overflow-hidden">
      <RouterView />
    </main>
  </div>
</template>
