// Headless checks for the two file-manager flows that have no server-side test:
// a confirm-gated delete, and the feedback shown while an upload is in flight.
//
// The bug this guards: AlertDialogAction is a DialogClose, whose own click
// handler closes the dialog before an inherited @click can run, so the confirm
// promise resolved false and the delete silently did nothing — no request, no
// error. Reasoning about Vue's handler merge order is what missed it, so this
// drives the real built frontend in a real browser instead.
//
// Serves web/dist with a stub API, then asserts: the confirm button issues
// POST /api/files/delete; a file handed to the upload input issues
// POST /api/files/upload; the in-flight indicator appears and then clears; and
// the listing is re-fetched afterwards.
//
// Usage: pnpm build && pnpm check:ui   (skips cleanly if no Chromium is found)
import { createServer } from 'node:http'
import { spawn } from 'node:child_process'
import { readFile } from 'node:fs/promises'
import { extname, join } from 'node:path'
import { existsSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'

const DIST = process.argv[2] ?? 'dist'

// Any Chromium works; PANEL_BROWSER overrides for a machine that has a different
// one. Missing browser is a skip, not a failure — this check is a convenience,
// not a gate the build depends on.
const CANDIDATES = [
  process.env.PANEL_BROWSER,
  'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe',
  'C:/Program Files/Microsoft/Edge/Application/msedge.exe',
  'C:/Program Files/Google/Chrome/Application/chrome.exe',
  '/usr/bin/chromium',
  '/usr/bin/google-chrome',
].filter(Boolean)

const EDGE = CANDIDATES.find((p) => existsSync(p))
if (!EDGE) {
  console.log('SKIP: no Chromium found; set PANEL_BROWSER to run this check')
  process.exit(0)
}
if (!existsSync(join(DIST, 'index.html'))) {
  console.log(`SKIP: ${DIST}/index.html is missing — run pnpm build first`)
  process.exit(0)
}

const TYPES = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'text/javascript',
  '.css': 'text/css',
  '.svg': 'image/svg+xml',
  '.woff2': 'font/woff2',
}

/** Every API call the page made, in order. */
const calls = []

function json(res, body) {
  res.writeHead(200, { 'Content-Type': 'application/json' })
  res.end(JSON.stringify(body))
}

function readBody(req) {
  return new Promise((resolve) => {
    let b = ''
    req.on('data', (c) => (b += c))
    req.on('end', () => resolve(b))
  })
}

const server = createServer(async (req, res) => {
  const url = new URL(req.url, 'http://x')
  const p = url.pathname

  if (p === '/api/me') return json(res, { authenticated: true, csrf: 'test-csrf', version: 'test' })
  if (p === '/api/files/roots') return json(res, { roots: [{ name: 'data', path: '/data', write: true }] })
  if (p === '/api/files/list') {
    calls.push({ path: p })
    return json(res, {
      entries: [
        { name: 'note.txt', size: 5, mode: '-rw-r--r--', is_dir: false, is_symlink: false, mod_time: Date.now() },
      ],
    })
  }
  if (p === '/api/files/upload') {
    const body = await readBody(req)
    // Held open so the in-flight indicator can be observed before it clears.
    await new Promise((r) => setTimeout(r, 1200))
    calls.push({ path: p, filenames: [...body.matchAll(/filename="([^"]*)"/g)].map((m) => m[1]) })
    return json(res, { uploaded: ['probe.txt'] })
  }
  if (p === '/api/files/delete') {
    calls.push({ path: p, body: await readBody(req) })
    return json(res, { ok: true })
  }
  if (p.startsWith('/api/')) return json(res, {})

  // Static, with the SPA fallback the Go server also does.
  const name = p === '/' ? 'index.html' : p.slice(1)
  try {
    const data = await readFile(join(DIST, name))
    res.writeHead(200, { 'Content-Type': TYPES[extname(name)] ?? 'application/octet-stream' })
    res.end(data)
  } catch {
    const data = await readFile(join(DIST, 'index.html'))
    res.writeHead(200, { 'Content-Type': TYPES['.html'] })
    res.end(data)
  }
})

await new Promise((r) => server.listen(0, '127.0.0.1', r))
const port = server.address().port
const profile = mkdtempSync(join(tmpdir(), 'edge-check-'))

const edge = spawn(EDGE, [
  '--headless=new',
  `--remote-debugging-port=${process.env.PANEL_CDP_PORT ?? 9333}`,
  `--user-data-dir=${profile}`,
  '--no-first-run',
  '--disable-gpu',
  'about:blank',
], { stdio: 'ignore' })
const CDP = `http://127.0.0.1:${process.env.PANEL_CDP_PORT ?? 9333}`

let ws
let failure = null
let indicator = ''
let cleared = ''
try {
  // Wait for the debugger endpoint, then attach to the page target.
  let target
  for (let i = 0; i < 60 && !target; i++) {
    await new Promise((r) => setTimeout(r, 500))
    try {
      const list = await (await fetch(`${CDP}/json/list`)).json()
      target = list.find((t) => t.type === 'page')
    } catch {
      /* not up yet */
    }
  }
  if (!target) throw new Error('the browser never exposed a page target')

  ws = new WebSocket(target.webSocketDebuggerUrl)
  await new Promise((resolve, reject) => {
    ws.onopen = resolve
    ws.onerror = () => reject(new Error('CDP socket failed'))
  })

  let nextId = 1
  const pending = new Map()
  ws.onmessage = (e) => {
    const msg = JSON.parse(e.data)
    if (msg.id && pending.has(msg.id)) {
      pending.get(msg.id)(msg)
      pending.delete(msg.id)
    }
  }
  const send = (method, params = {}) =>
    new Promise((resolve) => {
      const id = nextId++
      pending.set(id, resolve)
      ws.send(JSON.stringify({ id, method, params }))
    })

  const evaluate = async (expression) => {
    const res = await send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true })
    if (res.error) throw new Error('CDP error: ' + JSON.stringify(res.error))
    if (res.result?.exceptionDetails) {
      throw new Error('page threw: ' + JSON.stringify(res.result.exceptionDetails))
    }
    return res.result?.result?.value
  }

  await send('Runtime.enable')
  await send('Page.enable')

  // Navigate from here rather than trusting the command-line URL: the target
  // that exists at attach time may still be the blank start page, and its
  // execution context is torn down by the navigation.
  const pageUrl = `http://127.0.0.1:${port}/files`
  await send('Page.navigate', { url: pageUrl })

  const settled = await (async () => {
    for (let i = 0; i < 60; i++) {
      await new Promise((r) => setTimeout(r, 500))
      const res = await send('Runtime.evaluate', {
        expression: 'location.href + " " + document.readyState',
        returnByValue: true,
      })
      const value = res.result?.result?.value
      if (typeof value === 'string' && value.startsWith(pageUrl) && value.endsWith('complete')) return value
    }
    return null
  })()
  if (!settled) throw new Error('the page never finished loading ' + pageUrl)
  console.log('  loaded:', settled)

  // The listing is behind a dynamic import plus two API calls.
  const rowReady = await evaluate(`
    new Promise((resolve) => {
      const started = Date.now()
      const tick = () => {
        if (document.querySelector('button[title="删除"]')) return resolve('ready')
        if (Date.now() - started > 15000) return resolve('timeout: ' + document.body.innerText.slice(0, 200))
        setTimeout(tick, 100)
      }
      tick()
    })
  `)
  if (rowReady !== 'ready') throw new Error('file listing never rendered — ' + rowReady)

  await evaluate(`document.querySelector('button[title="删除"]').click(); 'clicked'`)

  const dialogText = await evaluate(`
    new Promise((resolve) => {
      const started = Date.now()
      const tick = () => {
        const el = document.querySelector('[role="alertdialog"]')
        if (el) return resolve(el.innerText.replace(/\\s+/g, ' ').trim())
        if (Date.now() - started > 5000) return resolve('')
        setTimeout(tick, 100)
      }
      tick()
    })
  `)
  if (!dialogText) throw new Error('the confirm dialog never opened')
  console.log('  dialog:', dialogText)

  // Click the dialog's own confirm button, the one the bug made inert.
  const clicked = await evaluate(`
    (() => {
      const dialog = document.querySelector('[role="alertdialog"]')
      const btn = [...dialog.querySelectorAll('button')].find((b) => b.innerText.trim() === '删除')
      if (!btn) return 'no confirm button in: ' + [...dialog.querySelectorAll('button')].map((b) => b.innerText).join('|')
      btn.click()
      return 'ok'
    })()
  `)
  if (clicked !== 'ok') throw new Error(clicked)

  // Give the fetch a moment to reach the stub server.
  await new Promise((r) => setTimeout(r, 1500))

  // --- Upload feedback ---------------------------------------------------
  // A hidden file input cannot be filled from page script, so hand it a real
  // file over CDP; that fires the change event the view listens for.
  const probe = join(profile, 'probe.txt')
  writeFileSync(probe, 'probe')
  await send('DOM.enable')
  const doc = await send('DOM.getDocument', { depth: 1 })
  const found = await send('DOM.querySelector', {
    nodeId: doc.result.root.nodeId,
    selector: 'input[type=file]:not([webkitdirectory])',
  })
  if (!found.result?.nodeId) throw new Error('the upload input is not in the DOM')
  await send('DOM.setFileInputFiles', { nodeId: found.result.nodeId, files: [probe] })

  // The stub holds the response open, so the indicator must be visible now.
  indicator = await evaluate(`
    new Promise((resolve) => {
      const started = Date.now()
      const tick = () => {
        const spinning = document.querySelector('.animate-spin') !== null
        const text = document.body.innerText.includes('上传中')
        if (spinning || text) return resolve((spinning ? 'spinner' : '') + (text ? ' 上传中' : ''))
        if (Date.now() - started > 4000) return resolve('')
        setTimeout(tick, 50)
      }
      tick()
    })
  `)

  // Then the upload lands and the listing is re-fetched.
  await new Promise((r) => setTimeout(r, 2500))
  cleared = await evaluate(`document.body.innerText.includes('上传中') ? 'still-shown' : 'cleared'`)
} catch (err) {
  failure = err
} finally {
  ws?.close()
  edge.kill()
  server.close()
  try {
    rmSync(profile, { recursive: true, force: true })
  } catch {
    /* the browser may still hold a handle */
  }
}

if (failure) {
  console.error('ERROR:', failure.message)
  process.exit(2)
}

const problems = []

const deletes = calls.filter((c) => c.path === '/api/files/delete')
if (deletes.length === 1) {
  console.log('PASS: confirm issued the delete —', deletes[0].body)
} else {
  problems.push(`confirm produced ${deletes.length} delete requests, want 1`)
}

const uploads = calls.filter((c) => c.path === '/api/files/upload')
if (uploads.length === 1 && uploads[0].filenames.join() === 'probe.txt') {
  console.log('PASS: upload issued —', JSON.stringify(uploads[0].filenames))
} else {
  problems.push(`upload requests = ${JSON.stringify(uploads)}, want one carrying probe.txt`)
}

if (indicator) {
  console.log('PASS: in-flight indicator shown —', indicator.trim())
} else {
  problems.push('no spinner or 上传中 text appeared while the upload was open')
}

if (cleared === 'cleared') {
  console.log('PASS: indicator cleared after the upload finished')
} else {
  problems.push(`indicator after upload = ${cleared}, want cleared`)
}

// The view refreshes the listing after an upload, so a list call must follow it.
const uploadAt = calls.findIndex((c) => c.path === '/api/files/upload')
if (uploadAt >= 0 && calls.slice(uploadAt + 1).some((c) => c.path === '/api/files/list')) {
  console.log('PASS: listing refreshed after the upload')
} else {
  problems.push('no /api/files/list after the upload — the view would show stale contents')
}

if (problems.length === 0) process.exit(0)
for (const p of problems) console.log('FAIL:', p)
console.log('calls =', JSON.stringify(calls))
process.exit(1)
