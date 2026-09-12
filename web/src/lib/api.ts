import { ref } from 'vue'

/** Mirrors metrics.Battery in Go. */
export interface Battery {
  present: boolean
  percent: number // -1 when unreadable
  has_temp: boolean
  has_current: boolean
  temp_c: number
  /** Pack current in mA, negative while charging. Quantised to ~78 mA. */
  current_ma: number
  status: string
}

/** Mirrors metrics.ThermalZone in Go. */
export interface ThermalZone {
  index: number
  type: string
  readable: boolean
  /** The unscaled file content — what you compare against the phone's own display. */
  raw: number
  celsius: number
  role: '' | 'cpu_temp' | 'battery_temp' | 'battery_current' | 'battery_charge'
  plausible_charge: boolean
}

/** Mirrors config.BatteryConfig in Go. */
export interface BatterySettings {
  charge_zone_type: string
  capacity_mah: number
}

/** Mirrors metrics.Sample in Go. */
export interface Sample {
  ts: number
  cpu_percent: number
  mem_percent: number
  mem_total: number
  mem_avail: number
  disk_total: number
  disk_free: number
  rx_bps: number
  tx_bps: number
  load: [number, number, number]
  cpu_temp_c: number
  has_cpu_temp: boolean
  // Zero is a legitimate reading for all three, so the panel reports whether it
  // could measure them at all. Android denies /proc/stat and /proc/net to
  // untrusted apps, and proot substitutes static files rather than errors.
  has_cpu: boolean
  has_load: boolean
  has_net: boolean
  battery: Battery
}

/** Mirrors metrics.SourceStatus in Go. */
export interface SourceStatus {
  metric: string
  label: string
  ok: boolean
  path: string
  note: string
  /** How long this source took in the last sample. */
  took_ms: number
}

/** Mirrors metrics.SelfUsage in Go. */
export interface SelfUsage {
  rss_bytes: number
  heap_alloc_bytes: number
  heap_sys_bytes: number
  goroutines: number
  history_points: number
  history_bytes: number
  samples_total: number
  sample_last_ms: number
  sample_max_ms: number
  ticks_missed: number
  /** Wall-clock time the process demonstrably did not run for, in total. */
  suspended_ms: number
  last_suspended_ms: number
}

/** Mirrors supervisor.Status in Go. */
export interface ServiceStatus {
  name: string
  command: string
  dir: string
  state: 'stopped' | 'running' | 'backoff'
  pid: number
  started_at: number
  uptime_seconds: number
  restarts: number
  last_exit?: string
  autostart: boolean
  autorestart: boolean
  stop_signal: string
  env?: Record<string, string>
}

/** The editable half of a service, matching the create/update request body. */
export interface ServiceDraft {
  name: string
  command: string
  dir: string
  env: Record<string, string>
  autostart: boolean
  autorestart: boolean
  stop_signal: string
}

export const STOP_SIGNALS = ['TERM', 'INT', 'HUP', 'QUIT', 'KILL'] as const

/** Mirrors supervisor.LogLine in Go. */
export interface LogLine {
  seq: number
  ts: number
  stream: 'out' | 'err' | 'sys'
  text: string
}

/** Mirrors files.RootInfo in Go. */
export interface FileRoot {
  name: string
  path: string
  write: boolean
}

/** Mirrors files.Entry in Go. */
export interface FileEntry {
  name: string
  size: number
  mode: string
  is_dir: boolean
  is_symlink: boolean
  mod_time: number
}

export const authState = ref({ authenticated: false, version: '' })

/**
 * The CSRF token for the current session. Kept in module scope rather than a
 * cookie so a cross-site page cannot read it, which is the whole point.
 */
let csrfToken = ''

export class ApiError extends Error {
  // Declared as a field rather than a constructor parameter property, because
  // tsconfig sets erasableSyntaxOnly.
  readonly status: number

  constructor(message: string, status: number) {
    super(message)
    this.name = 'ApiError'
    this.status = status
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = {}
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  if (method !== 'GET' && method !== 'HEAD') headers['X-CSRF-Token'] = csrfToken

  const response = await fetch(path, {
    method,
    headers,
    credentials: 'same-origin',
    body: body === undefined ? undefined : JSON.stringify(body),
  })

  if (response.status === 401) {
    authState.value = { ...authState.value, authenticated: false }
    csrfToken = ''
    throw new ApiError('会话已过期，请重新登录', 401)
  }

  const text = await response.text()
  const payload = text ? (JSON.parse(text) as Record<string, unknown>) : {}

  if (!response.ok) {
    const message = typeof payload.error === 'string' ? payload.error : response.statusText
    throw new ApiError(message, response.status)
  }
  return payload as T
}

export const api = {
  async me() {
    const res = await request<{ authenticated: boolean; csrf: string; version: string }>('GET', '/api/me')
    csrfToken = res.csrf ?? ''
    authState.value = { authenticated: res.authenticated, version: res.version }
    return res
  },

  async login(password: string) {
    const res = await request<{ csrf: string; version: string }>('POST', '/api/login', { password })
    csrfToken = res.csrf
    authState.value = { authenticated: true, version: res.version }
  },

  async logout() {
    try {
      await request('POST', '/api/logout')
    } finally {
      csrfToken = ''
      authState.value = { ...authState.value, authenticated: false }
    }
  },

  metricsHistory: (points = 600) =>
    request<{ samples: Sample[]; points: number }>('GET', `/api/metrics/history?points=${points}`),
  self: () => request<SelfUsage>('GET', '/api/metrics/self'),
  metricSources: () => request<{ sources: SourceStatus[] }>('GET', '/api/metrics/sources'),

  settings: () => request<{ battery: BatterySettings }>('GET', '/api/settings'),
  thermalZones: () => request<{ zones: ThermalZone[] }>('GET', '/api/settings/zones'),
  saveSettings: (battery: BatterySettings) =>
    request<{ battery: BatterySettings }>('PUT', '/api/settings', { battery }),

  services: () => request<{ services: ServiceStatus[] }>('GET', '/api/services'),
  serviceAction: (name: string, action: 'start' | 'stop' | 'restart') =>
    request<ServiceStatus>('POST', `/api/services/${encodeURIComponent(name)}/${action}`),
  serviceCreate: (draft: ServiceDraft) => request<ServiceStatus>('POST', '/api/services', draft),
  serviceUpdate: (name: string, draft: ServiceDraft) =>
    request<ServiceStatus>('PUT', `/api/services/${encodeURIComponent(name)}`, draft),
  serviceDelete: (name: string) =>
    request<{ ok: boolean }>('DELETE', `/api/services/${encodeURIComponent(name)}`),
  serviceLogs: (name: string, lines = 500) =>
    request<{ lines: LogLine[] }>('GET', `/api/services/${encodeURIComponent(name)}/logs?lines=${lines}`),

  fileRoots: () => request<{ roots: FileRoot[] }>('GET', '/api/files/roots'),
  fileList: (root: string, path: string) =>
    request<{ entries: FileEntry[] }>('GET', `/api/files/list?${new URLSearchParams({ root, path })}`),
  fileRead: (root: string, path: string) =>
    request<{ content: string }>('GET', `/api/files/read?${new URLSearchParams({ root, path })}`),
  fileWrite: (root: string, path: string, content: string) =>
    request<{ ok: boolean }>('PUT', '/api/files/write', { root, path, content }),
  fileMkdir: (root: string, path: string) => request<{ ok: boolean }>('POST', '/api/files/mkdir', { root, path }),
  fileRename: (root: string, from: string, to: string) =>
    request<{ ok: boolean }>('POST', '/api/files/rename', { root, from, to }),
  fileMove: (fromRoot: string, from: string, toRoot: string, to: string) =>
    request<{ ok: boolean }>('POST', '/api/files/move', {
      from_root: fromRoot,
      from,
      to_root: toRoot,
      to,
    }),
  fileCopy: (fromRoot: string, from: string, toRoot: string, to: string) =>
    request<{ ok: boolean }>('POST', '/api/files/copy', {
      from_root: fromRoot,
      from,
      to_root: toRoot,
      to,
    }),
  fileDelete: (root: string, path: string, recursive: boolean) =>
    request<{ ok: boolean }>('POST', '/api/files/delete', { root, path, recursive }),

  fileExtract: (root: string, path: string, dest: string) =>
    request<{ ok: boolean }>('POST', '/api/files/extract', { root, path, dest }),

  downloadUrl: (root: string, path: string) => `/api/files/download?${new URLSearchParams({ root, path })}`,

  async upload(root: string, dir: string, files: FileList | File[]) {
    const form = new FormData()
    // webkitRelativePath carries the folder structure when the user picks a
    // directory; with a flat selection it is empty and file.name is used.
    for (const file of Array.from(files)) {
      form.append('file', file, (file as File & { webkitRelativePath?: string }).webkitRelativePath || file.name)
    }

    const response = await fetch(`/api/files/upload?${new URLSearchParams({ root, path: dir })}`, {
      method: 'POST',
      headers: { 'X-CSRF-Token': csrfToken },
      credentials: 'same-origin',
      body: form,
    })
    if (!response.ok) {
      const text = await response.text()
      let message = response.statusText
      try {
        message = (JSON.parse(text) as { error?: string }).error ?? message
      } catch {
        /* non-JSON error body */
      }
      throw new ApiError(message, response.status)
    }
  },
}

/** WebSocket URL for the terminal, matching the page's scheme. */
export function terminalUrl(): string {
  const scheme = location.protocol === 'https:' ? 'wss:' : 'ws:'
  return `${scheme}//${location.host}/api/term`
}
