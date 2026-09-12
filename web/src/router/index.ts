import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'
import { api, authState } from '@/lib/api'

const routes: RouteRecordRaw[] = [
  {
    path: '/login',
    name: 'login',
    component: () => import('@/views/LoginView.vue'),
    meta: { public: true, title: '登录' },
  },
  {
    path: '/',
    name: 'overview',
    component: () => import('@/views/OverviewView.vue'),
    meta: { title: '概览' },
  },
  {
    path: '/services',
    name: 'services',
    component: () => import('@/views/ServicesView.vue'),
    meta: { title: '服务' },
  },
  {
    path: '/files',
    name: 'files',
    component: () => import('@/views/FilesView.vue'),
    meta: { title: '文件' },
  },
  {
    path: '/terminal',
    name: 'terminal',
    component: () => import('@/views/TerminalView.vue'),
    meta: { title: '终端' },
  },
  {
    path: '/settings',
    name: 'settings',
    component: () => import('@/views/SettingsView.vue'),
    meta: { title: '设置' },
  },
  { path: '/:pathMatch(.*)*', redirect: '/' },
]

// History mode works because the Go server falls back to index.html for any
// unknown path, so a refresh on /services still loads the app.
const router = createRouter({
  history: createWebHistory(),
  routes,
})

let sessionChecked = false

router.beforeEach(async (to) => {
  // One /api/me call on first navigation tells us whether the cookie from a
  // previous visit is still valid, and recovers the CSRF token.
  if (!sessionChecked) {
    sessionChecked = true
    try {
      await api.me()
    } catch {
      /* treated as unauthenticated below */
    }
  }

  const authed = authState.value.authenticated
  if (!to.meta.public && !authed) {
    return { name: 'login', query: to.fullPath === '/' ? {} : { redirect: to.fullPath } }
  }
  if (to.meta.public && authed) {
    return { name: 'overview' }
  }
  return true
})

router.afterEach((to) => {
  const title = to.meta.title as string | undefined
  document.title = title ? `${title} · Termux Panel` : 'Termux Panel'
})

export default router
