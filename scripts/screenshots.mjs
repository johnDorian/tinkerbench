#!/usr/bin/env node
// Screenshots of the workbench UIs with headless Chromium, over the DevTools protocol (Node 22+,
// no packages needed).
//
//   node scripts/screenshots.mjs <out.png>@<url>[@<button text>,<button text>...] ...
//
// Each shot loads the URL in a 1600x1000 window, waits for it to settle, clicks the buttons
// named (matched by their text, in order) and saves a PNG. CHROMIUM picks the browser binary
// (default: chromium); WAIT_MS the settle time after loading and after each click (default 5000).
import { spawn } from 'node:child_process'
import { mkdtempSync, writeFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

const shots = process.argv.slice(2).map(a => {
  const [file, url, clicks] = a.split('@')
  if (!file || !url) throw new Error(`bad shot "${a}": want <out.png>@<url>[@<button>,...]`)
  return { file, url, clicks: clicks ? clicks.split(',') : [] }
})
if (!shots.length) { console.error('usage: screenshots.mjs <out.png>@<url>[@<button>,...] ...'); process.exit(2) }
const WAIT = Number(process.env.WAIT_MS || 5000)
const sleep = ms => new Promise(r => setTimeout(r, ms))

const profile = mkdtempSync(join(tmpdir(), 'tb-shots-'))
const browser = spawn(process.env.CHROMIUM || 'chromium', [
  '--headless=new', '--remote-debugging-port=0', `--user-data-dir=${profile}`,
  '--use-angle=swiftshader', '--enable-unsafe-swiftshader', '--hide-scrollbars',
  '--no-first-run', '--no-default-browser-check', 'about:blank',
], { stdio: ['ignore', 'ignore', 'pipe'] })

const wsUrl = await new Promise((resolve, reject) => {
  let buf = ''
  const t = setTimeout(() => reject(new Error('Chromium did not start:\n' + buf)), 30000)
  browser.stderr.on('data', d => {
    buf += d
    const m = buf.match(/DevTools listening on (ws:\/\/\S+)/)
    if (m) { clearTimeout(t); resolve(m[1]) }
  })
  browser.on('exit', c => reject(new Error(`Chromium exited (${c}):\n` + buf)))
})

const ws = new WebSocket(wsUrl)
await new Promise((res, rej) => { ws.onopen = res; ws.onerror = rej })
let nextId = 1
const pending = new Map()
ws.onmessage = ev => {
  const m = JSON.parse(ev.data)
  if (m.id && pending.has(m.id)) {
    const { resolve, reject } = pending.get(m.id)
    pending.delete(m.id)
    m.error ? reject(new Error(m.error.message)) : resolve(m.result)
  }
}
const send = (method, params = {}, sessionId) => new Promise((resolve, reject) => {
  const id = nextId++
  pending.set(id, { resolve, reject })
  ws.send(JSON.stringify({ id, method, params, sessionId }))
})

let failed = 0
try {
  for (const s of shots) {
    const { targetId } = await send('Target.createTarget', { url: 'about:blank' })
    const { sessionId } = await send('Target.attachToTarget', { targetId, flatten: true })
    const cmd = (m, p) => send(m, p, sessionId)
    await cmd('Emulation.setDeviceMetricsOverride', { width: 1600, height: 1000, deviceScaleFactor: 1, mobile: false })
    await cmd('Page.enable')
    await cmd('Page.navigate', { url: s.url })
    await sleep(WAIT)
    for (const text of s.clicks) {
      const { result } = await cmd('Runtime.evaluate', {
        expression: `(() => { const b = [...document.querySelectorAll('button, [role=tab], a')]
          .find(e => e.textContent.trim() === ${JSON.stringify(text)}); if (b) b.click(); return !!b })()`,
        returnByValue: true,
      })
      if (!result.value) { console.error(`${s.file}: no button "${text}"`); failed++ }
      await sleep(WAIT)
    }
    const { data } = await cmd('Page.captureScreenshot', { format: 'png' })
    writeFileSync(s.file, Buffer.from(data, 'base64'))
    console.log(`${s.file}  ${s.url}${s.clicks.length ? '  (' + s.clicks.join(', ') + ')' : ''}`)
    await send('Target.closeTarget', { targetId })
  }
} finally {
  ws.close()
  browser.kill()
  try { rmSync(profile, { recursive: true, force: true }) } catch {}
}
process.exit(failed ? 1 : 0)
