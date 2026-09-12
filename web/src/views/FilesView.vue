<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import {
  IconArchive,
  IconArrowUp,
  IconClipboard,
  IconCopy,
  IconCut,
  IconDeviceFloppy,
  IconDownload,
  IconEdit,
  IconFile,
  IconFolder,
  IconFolderPlus,
  IconFolderUp,
  IconLoader2,
  IconPencil,
  IconPlus,
  IconRefresh,
  IconTrash,
  IconUpload,
  IconX,
} from '@tabler/icons-vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogTitle,
} from '@/components/ui/dialog'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Textarea } from '@/components/ui/textarea'
import { confirm } from '@/composables/useConfirm'
import { prompt } from '@/composables/usePrompt'
import { api, type FileEntry, type FileRoot } from '@/lib/api'
import { toast } from '@/lib/toast'
import { cn, formatBytes, formatTime } from '@/lib/utils'

/**
 * One browser tab in the file manager. Each tab remembers its own root and the
 * directory it was last in, so switching back lands exactly where the user left
 * off — like the tab bar in the Baota panel. The whole list is persisted in
 * localStorage so it survives a refresh or a reopen.
 */
interface FileTab {
  id: string
  root: string
  path: string
}

const STORAGE_KEY = 'termux-panel.file-tabs.v1'
// Termux's own home inside the proot container. proot-distro bind-mounts it at the
// same absolute path, so it is reachable as a root once configured on the server.
const TERMUX_HOME = '/data/data/com.termux/files/home'

function uid(): string {
  try {
    return crypto.randomUUID()
  } catch {
    return Math.random().toString(36).slice(2) + Date.now().toString(36)
  }
}

function normalizePath(p: string): string {
  return p.replace(/\/+$/, '') || '/'
}

function newTab(root: string, path = ''): FileTab {
  return { id: uid(), root, path }
}

const roots = ref<FileRoot[]>([])
const tabs = ref<FileTab[]>([])
const activeId = ref('')
const entries = ref<FileEntry[]>([])
const loading = ref(false)

const editing = ref<{ path: string; content: string; original: string } | null>(null)
const saving = ref(false)
const uploadInput = ref<HTMLInputElement | null>(null)
const folderInput = ref<HTMLInputElement | null>(null)
/** How many files the in-flight upload carries; 0 when idle. */
const uploading = ref(0)
/** Name of the archive currently being extracted, so its button can spin. */
const extracting = ref('')

/** Names ticked in the current directory. Reset whenever the listing changes. */
const picked = ref<string[]>([])

/**
 * The cut/copy buffer. Holding the source root and directory rather than
 * absolute paths is what lets a paste land in a different root: on a phone the
 * proot rootfs and /sdcard are separate mounts, and the server falls back from
 * rename to copy-then-delete when they are.
 */
const clipboard = ref<{ mode: 'cut' | 'copy'; root: string; dir: string; names: string[] } | null>(null)
const pasting = ref(false)

const activeTab = computed(() => tabs.value.find((t) => t.id === activeId.value) ?? null)

// The active root and path are projections of the active tab, so navigation in
// one tab never leaks into another.
const activeRoot = computed<string>({
  get: () => activeTab.value?.root ?? '',
  set: (v) => {
    if (activeTab.value) {
      activeTab.value.root = v
      activeTab.value.path = ''
    }
  },
})
const path = computed<string>({
  get: () => activeTab.value?.path ?? '',
  set: (v) => {
    if (activeTab.value) activeTab.value.path = v
  },
})

const currentRoot = computed(() => roots.value.find((r) => r.name === activeRoot.value) ?? null)
const canWrite = computed(() => currentRoot.value?.write === true)

const archivePattern = /\.(zip|tar|tar\.gz|tgz|tar\.bz2|tbz2?|gz|bz2)$/i

function isArchive(name: string): boolean {
  return archivePattern.test(name)
}

function isUnsupportedArchiveError(err: unknown): boolean {
  return err instanceof Error && /unsupported archive type/i.test(err.message)
}

const crumbs = computed(() => {
  const parts = path.value.split('/').filter(Boolean)
  return parts.map((name, index) => ({ name, path: parts.slice(0, index + 1).join('/') }))
})

const allPicked = computed(() => entries.value.length > 0 && picked.value.length === entries.value.length)
const editDirty = computed(() => editing.value?.content !== editing.value?.original)

const editingOpen = computed<boolean>({
  get: () => editing.value !== null,
  set: (open) => {
    if (!open) editing.value = null
  },
})

function join(...parts: string[]) {
  return parts.filter(Boolean).join('/')
}

function isPicked(name: string) {
  return picked.value.includes(name)
}

function togglePick(name: string, on: boolean) {
  picked.value = on ? [...picked.value, name] : picked.value.filter((n) => n !== name)
}

function togglePickAll(on: boolean) {
  picked.value = on ? entries.value.map((e) => e.name) : []
}

async function list() {
  if (!activeRoot.value) return
  loading.value = true
  try {
    entries.value = (await api.fileList(activeRoot.value, path.value)).entries
  } catch (err) {
    toast.error(err)
    entries.value = []
  } finally {
    picked.value = []
    loading.value = false
  }
}

// --- Tab bar -------------------------------------------------------------

function defaultRootName(): string {
  const hit = roots.value.find((r) => normalizePath(r.path) === TERMUX_HOME)
  return hit?.name ?? roots.value[0]?.name ?? ''
}

function rootNameOf(tab: FileTab): string {
  return roots.value.find((r) => r.name === tab.root)?.name ?? tab.root
}

function rootPathOf(tab: FileTab): string {
  return roots.value.find((r) => r.name === tab.root)?.path ?? '/'
}

/** The directory a tab is sitting in, for its title — the last segment, or the
 *  root's real path when sitting at the top. */
function dirOf(tab: FileTab): string {
  const seg = tab.path.split('/').filter(Boolean).pop()
  return seg ?? rootPathOf(tab)
}

function addTab() {
  const src = activeTab.value
  const tab = newTab(src?.root ?? defaultRootName(), src?.path ?? '')
  tabs.value.push(tab)
  activeId.value = tab.id
}

function closeTab(id: string) {
  const idx = tabs.value.findIndex((t) => t.id === id)
  if (idx < 0) return
  tabs.value.splice(idx, 1)
  if (activeId.value === id) {
    const next = tabs.value[idx] ?? tabs.value[idx - 1] ?? tabs.value[0]
    activeId.value = next?.id ?? ''
  }
}

function loadStored(): { tabs: FileTab[]; activeId: string } | null {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (!raw) return null
    const parsed = JSON.parse(raw) as { tabs?: unknown; activeId?: unknown }
    if (!parsed || !Array.isArray(parsed.tabs)) return null
    return parsed as { tabs: FileTab[]; activeId: string }
  } catch {
    return null
  }
}

// Persist on any change to the tabs or the active selection. Deep, so editing a
// tab's path through the computed setters above is caught too.
watch(
  [tabs, activeId],
  () => {
    if (tabs.value.length === 0) return
    try {
      localStorage.setItem(STORAGE_KEY, JSON.stringify({ tabs: tabs.value, activeId: activeId.value }))
    } catch {
      /* storage may be unavailable; tabs simply won't persist */
    }
  },
  { deep: true },
)

onMounted(async () => {
  try {
    roots.value = (await api.fileRoots()).roots
  } catch (err) {
    toast.error(err)
  }

  const def = defaultRootName()
  const stored = loadStored()
  if (stored && stored.tabs.length > 0) {
    const valid = stored.tabs
      .filter((t) => roots.value.some((r) => r.name === t.root))
      .map((t) => ({ id: t.id || uid(), root: t.root, path: typeof t.path === 'string' ? t.path : '' }))
    if (valid.length > 0) {
      tabs.value = valid
      activeId.value = valid.some((t) => t.id === stored.activeId) ? stored.activeId : valid[0].id
    } else {
      tabs.value = [newTab(def)]
      activeId.value = tabs.value[0].id
    }
  } else {
    tabs.value = [newTab(def)]
    activeId.value = tabs.value[0].id
  }

  await list()
})

watch([activeRoot, path], list)
// Closing the editor and resetting the path when the root changes is the same
// behaviour as before; path reset now lives in the activeRoot setter.
watch(activeRoot, () => {
  editing.value = null
})

function open(entry: FileEntry) {
  if (entry.is_dir) {
    path.value = join(path.value, entry.name)
  } else {
    void edit(entry)
  }
}

function goUp() {
  path.value = path.value.split('/').filter(Boolean).slice(0, -1).join('/')
}

async function edit(entry: FileEntry) {
  const target = join(path.value, entry.name)
  try {
    const { content } = await api.fileRead(activeRoot.value, target)
    editing.value = { path: target, content, original: content }
  } catch (err) {
    toast.error(err)
  }
}

async function save() {
  if (!editing.value) return
  saving.value = true
  try {
    await api.fileWrite(activeRoot.value, editing.value.path, editing.value.content)
    editing.value = { ...editing.value, original: editing.value.content }
    toast.success('已保存')
  } catch (err) {
    toast.error(err)
  } finally {
    saving.value = false
  }
}

async function mkdir() {
  const name = await prompt({
    title: '新建目录',
    label: '目录名称',
    placeholder: 'logs',
    confirmLabel: '创建',
  })
  if (!name) return
  try {
    await api.fileMkdir(activeRoot.value, join(path.value, name))
    await list()
  } catch (err) {
    toast.error(err)
  }
}

async function rename(entry: FileEntry) {
  const next = await prompt({
    title: '重命名',
    description: `当前名称：${entry.name}`,
    label: '新名称',
    initial: entry.name,
    confirmLabel: '重命名',
  })
  if (!next || next === entry.name) return
  try {
    await api.fileRename(activeRoot.value, join(path.value, entry.name), join(path.value, next))
    await list()
  } catch (err) {
    toast.error(err)
  }
}

async function remove(entry: FileEntry) {
  const ok = await confirm({
    title: entry.is_dir ? `删除目录 ${entry.name}？` : `删除文件 ${entry.name}？`,
    description: entry.is_dir
      ? '目录及其中的全部内容都会被删除，此操作不可撤销。'
      : '此操作不可撤销。',
    confirmLabel: '删除',
    destructive: true,
  })
  if (!ok) return

  try {
    await api.fileDelete(activeRoot.value, join(path.value, entry.name), entry.is_dir)
    if (editing.value?.path === join(path.value, entry.name)) editing.value = null
    await list()
  } catch (err) {
    toast.error(err)
  }
}

async function removePicked() {
  const names = picked.value
  const ok = await confirm({
    title: `删除选中的 ${names.length} 项？`,
    description: '目录会连同其中的内容一起删除，此操作不可撤销。',
    confirmLabel: '删除',
    destructive: true,
  })
  if (!ok) return

  let failed = 0
  for (const name of names) {
    const entry = entries.value.find((e) => e.name === name)
    try {
      await api.fileDelete(activeRoot.value, join(path.value, name), entry?.is_dir ?? false)
    } catch (err) {
      failed++
      toast.error(err)
    }
  }
  if (failed < names.length) toast.success(`已删除 ${names.length - failed} 项`)
  await list()
}

function stash(mode: 'cut' | 'copy') {
  clipboard.value = { mode, root: activeRoot.value, dir: path.value, names: [...picked.value] }
  picked.value = []
  toast.info(`已${mode === 'cut' ? '剪切' : '复制'} ${clipboard.value.names.length} 项，切到目标目录后点粘贴`)
}

const clipboardLabel = computed(() => {
  const c = clipboard.value
  if (!c) return ''
  return `${c.mode === 'cut' ? '剪切' : '复制'} ${c.names.length} 项`
})

async function paste() {
  const c = clipboard.value
  if (!c) return

  // Pasting a cut back where it came from would be a no-op that the server
  // rejects as "source and destination are the same".
  if (c.mode === 'cut' && c.root === activeRoot.value && c.dir === path.value) {
    toast.info('源目录和目标目录相同')
    return
  }

  pasting.value = true
  let failed = 0
  try {
    for (const name of c.names) {
      const transfer = c.mode === 'cut' ? api.fileMove : api.fileCopy
      try {
        await transfer(c.root, join(c.dir, name), activeRoot.value, join(path.value, name))
      } catch (err) {
        failed++
        toast.error(err)
      }
    }
    const moved = c.names.length - failed
    if (moved > 0) toast.success(`已${c.mode === 'cut' ? '移动' : '复制'} ${moved} 项`)
    // A cut is consumed by its paste; a copy stays available for another target.
    if (c.mode === 'cut' && failed === 0) clipboard.value = null
    await list()
  } finally {
    pasting.value = false
  }
}

// Both the file and the folder input land here. fetch cannot report upload
// progress without dropping to XHR, so the feedback is a count and a spinner
// while the request is open, then the refreshed listing and a toast.
async function upload(event: Event) {
  const input = event.target as HTMLInputElement
  if (!input.files?.length) return
  const count = input.files.length
  uploading.value = count
  try {
    await api.upload(activeRoot.value, path.value, input.files)
    toast.success(`已上传 ${count} 个文件`)
    await list()
  } catch (err) {
    toast.error(err)
  } finally {
    uploading.value = 0
    input.value = ''
  }
}

function download(entry: FileEntry) {
  window.location.href = api.downloadUrl(activeRoot.value, join(path.value, entry.name))
}

async function extract(entry: FileEntry) {
  // The path is relative to the file root, which is what every other file API
  // here takes; it is prefilled with the current directory so the common case is
  // one click, and clearing it means the same thing.
  const dest = await prompt({
    title: `解压 ${entry.name}`,
    description: `目标路径相对根目录 ${currentRoot.value?.path ?? '/'}，留空则解压到当前目录。`,
    label: '解压到',
    placeholder: '留空 = 当前目录',
    initial: path.value,
    confirmLabel: '解压',
    allowEmpty: true,
  })
  if (dest === null) return

  extracting.value = entry.name
  try {
    await api.fileExtract(activeRoot.value, join(path.value, entry.name), dest)
    toast.success(`已解压 ${entry.name}`)
    await list()
  } catch (err) {
    if (isUnsupportedArchiveError(err)) {
      toast.error('该压缩格式暂不支持，目前支持 zip / tar / tar.gz / tar.bz2 / gz / bz2')
    } else {
      toast.error(err)
    }
  } finally {
    extracting.value = ''
  }
}
</script>

<template>
  <div class="h-full overflow-y-auto p-4">
    <div class="mx-auto flex max-w-5xl flex-col gap-4">
      <header class="flex flex-wrap items-center justify-between gap-2">
        <h1 class="text-lg font-semibold">文件</h1>
        <div class="flex flex-wrap items-center gap-1">
          <Button
            v-for="root in roots"
            :key="root.name"
            :variant="root.name === activeRoot ? 'secondary' : 'ghost'"
            size="sm"
            @click="activeRoot = root.name"
          >
            {{ root.name }}
            <Badge v-if="!root.write" variant="outline">只读</Badge>
          </Button>
        </div>
      </header>

      <!-- Tab bar: each tab is an independent file browser, remembered across
           reloads. The title is the directory it last sat in. -->
      <div class="flex items-center gap-1 overflow-x-auto pb-1">
        <Button
          v-for="tab in tabs"
          :key="tab.id"
          :variant="tab.id === activeId ? 'secondary' : 'ghost'"
          size="sm"
          class="group max-w-[15rem] shrink-0 gap-1.5"
          :title="rootPathOf(tab) + (tab.path ? '/' + tab.path : '')"
          @click="activeId = tab.id"
        >
          <Badge variant="outline" class="shrink-0 px-1.5 py-0 text-[10px]">{{ rootNameOf(tab) }}</Badge>
          <span class="truncate">{{ dirOf(tab) }}</span>
          <span
            v-if="tabs.length > 1"
            class="ml-1 shrink-0 rounded-sm p-0.5 opacity-50 hover:bg-background/60 hover:opacity-100"
            title="关闭标签"
            @click.stop="closeTab(tab.id)"
          >
            <IconX class="size-3.5" />
          </span>
        </Button>
        <Button variant="outline" size="icon" class="shrink-0" title="新增标签" @click="addTab">
          <IconPlus />
        </Button>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <Button variant="outline" size="icon" title="上一级" :disabled="path === ''" @click="goUp">
          <IconArrowUp />
        </Button>
        <Button variant="outline" size="icon" title="刷新" :disabled="loading" @click="list">
          <IconRefresh :class="cn(loading && 'animate-spin')" />
        </Button>
        <Button variant="outline" size="sm" :disabled="!canWrite" @click="mkdir">
          <IconFolderPlus />
          新建目录
        </Button>
        <Button
          variant="outline"
          size="sm"
          :disabled="!canWrite || uploading > 0"
          @click="uploadInput?.click()"
        >
          <IconLoader2 v-if="uploading > 0" class="animate-spin" />
          <IconUpload v-else />
          上传
        </Button>
        <input ref="uploadInput" type="file" multiple class="hidden" @change="upload" />
        <Button
          variant="outline"
          size="sm"
          :disabled="!canWrite || uploading > 0"
          @click="folderInput?.click()"
        >
          <IconLoader2 v-if="uploading > 0" class="animate-spin" />
          <IconFolderUp v-else />
          上传文件夹
        </Button>
        <input
          ref="folderInput"
          type="file"
          multiple
          webkitdirectory
          class="hidden"
          @change="upload"
        />
        <span v-if="uploading > 0" class="text-muted-foreground text-xs tabular-nums">
          上传中 {{ uploading }} 个文件…
        </span>

        <div class="text-muted-foreground min-w-0 flex-1 truncate font-mono text-xs">
          <button class="hover:text-foreground" @click="path = ''">{{ currentRoot?.path ?? '/' }}</button>
          <template v-for="crumb in crumbs" :key="crumb.path">
            <span class="mx-0.5">/</span>
            <button class="hover:text-foreground" @click="path = crumb.path">{{ crumb.name }}</button>
          </template>
        </div>
      </div>

      <!-- Selection and clipboard bar. Only present when there is something to
           act on, so the toolbar above stays uncluttered on a phone. -->
      <div
        v-if="picked.length > 0 || clipboard"
        class="bg-muted/40 flex flex-wrap items-center gap-2 rounded-md border px-3 py-2 text-sm"
      >
        <template v-if="picked.length > 0">
          <span class="text-muted-foreground tabular-nums">已选 {{ picked.length }} 项</span>
          <Button variant="outline" size="sm" :disabled="!canWrite" @click="stash('cut')">
            <IconCut />
            剪切
          </Button>
          <Button variant="outline" size="sm" @click="stash('copy')">
            <IconCopy />
            复制
          </Button>
          <Button variant="outline" size="sm" :disabled="!canWrite" @click="removePicked">
            <IconTrash class="text-destructive" />
            删除
          </Button>
          <Button variant="ghost" size="sm" @click="picked = []">取消选择</Button>
        </template>

        <template v-if="clipboard">
          <span v-if="picked.length > 0" class="text-muted-foreground">·</span>
          <span class="text-muted-foreground">剪贴板：{{ clipboardLabel }}</span>
          <Button size="sm" :disabled="!canWrite || pasting" @click="paste">
            <IconClipboard />
            粘贴到此处
          </Button>
          <Button variant="ghost" size="sm" @click="clipboard = null">清空</Button>
        </template>
      </div>

      <Card class="gap-0 py-0">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead class="w-8">
                <Checkbox
                  :model-value="allPicked"
                  aria-label="全选"
                  :disabled="entries.length === 0"
                  @update:model-value="togglePickAll(Boolean($event))"
                />
              </TableHead>
              <TableHead>名称</TableHead>
              <TableHead class="hidden sm:table-cell">大小</TableHead>
              <TableHead class="hidden md:table-cell">权限</TableHead>
              <TableHead class="hidden md:table-cell">修改时间</TableHead>
              <TableHead class="text-right">操作</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-if="entries.length === 0">
              <TableCell colspan="6" class="text-muted-foreground py-8 text-center text-sm">
                {{ loading ? '加载中…' : '空目录' }}
              </TableCell>
            </TableRow>

            <TableRow
              v-for="entry in entries"
              :key="entry.name"
              :class="cn('cursor-pointer', isPicked(entry.name) && 'bg-muted/60')"
              @click="open(entry)"
            >
              <TableCell @click.stop>
                <Checkbox
                  :model-value="isPicked(entry.name)"
                  :aria-label="`选择 ${entry.name}`"
                  @update:model-value="togglePick(entry.name, Boolean($event))"
                />
              </TableCell>
              <TableCell>
                <div class="flex items-center gap-2">
                  <IconFolder v-if="entry.is_dir" class="text-muted-foreground size-4 shrink-0" />
                  <IconArchive
                    v-else-if="isArchive(entry.name)"
                    class="text-muted-foreground size-4 shrink-0"
                  />
                  <IconFile v-else class="text-muted-foreground size-4 shrink-0" />
                  <span class="truncate">{{ entry.name }}</span>
                  <Badge v-if="entry.is_symlink" variant="outline">链接</Badge>
                </div>
              </TableCell>
              <TableCell class="hidden tabular-nums sm:table-cell">
                {{ entry.is_dir ? '—' : formatBytes(entry.size) }}
              </TableCell>
              <TableCell class="hidden font-mono text-xs md:table-cell">{{ entry.mode }}</TableCell>
              <TableCell class="hidden tabular-nums md:table-cell">{{ formatTime(entry.mod_time) }}</TableCell>
              <TableCell class="text-right whitespace-nowrap">
                <div class="inline-flex gap-0.5" @click.stop>
                  <Button v-if="!entry.is_dir" variant="ghost" size="icon" title="编辑" @click="edit(entry)">
                    <IconPencil />
                  </Button>
                  <Button v-if="!entry.is_dir" variant="ghost" size="icon" title="下载" @click="download(entry)">
                    <IconDownload />
                  </Button>
                  <Button
                    v-if="!entry.is_dir && isArchive(entry.name)"
                    variant="ghost"
                    size="icon"
                    title="解压"
                    :disabled="!canWrite || extracting !== ''"
                    @click="extract(entry)"
                  >
                    <IconArchive :class="cn(extracting === entry.name && 'animate-pulse')" />
                  </Button>
                  <Button variant="ghost" size="icon" title="重命名" :disabled="!canWrite" @click="rename(entry)">
                    <IconEdit />
                  </Button>
                  <Button
                    variant="ghost"
                    size="icon"
                    title="删除"
                    :disabled="!canWrite"
                    @click="remove(entry)"
                  >
                    <IconTrash class="text-destructive" />
                  </Button>
                </div>
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
      </Card>

      <!-- Editing moved into a dialog: a file can be long, and an inline card
           pushed the whole page around. The dialog scrolls on its own. -->
      <Dialog v-model:open="editingOpen">
        <DialogContent class="gap-3 p-4 sm:max-w-4xl">
          <div class="flex items-center justify-between gap-2 pr-6">
            <DialogTitle class="truncate font-mono text-sm">{{ editing?.path }}</DialogTitle>
            <Badge v-if="editDirty" variant="warn">未保存</Badge>
          </div>
          <Textarea
            v-if="editing"
            v-model="editing.content"
            spellcheck="false"
            class="h-[60vh] resize-none font-mono text-xs"
          />
          <DialogFooter class="gap-2">
            <Button variant="outline" @click="editing = null">取消</Button>
            <Button :disabled="!canWrite || saving || !editDirty" @click="save">
              <IconDeviceFloppy />
              保存
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  </div>
</template>
