// Starts the real server with empty data and a browser that reports every policy violation.
// NOTES_IMAGE=notes runs it in the container, with the same limits as compose.yaml. Otherwise NOTES_BIN or ./notes runs here.
import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { mkdtemp, rm } from 'node:fs/promises'
import { createRequire } from 'node:module'
import { createServer } from 'node:net'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { crc32 } from 'node:zlib'

const { chromium } = createRequire(import.meta.url)('playwright')
export const PASSWORD = 'zelený traktor na lúke'

const freePort = () =>
  new Promise((resolve) => {
    const s = createServer().listen(0, () => {
      const { port } = s.address()
      s.close(() => resolve(port))
    })
  })

export async function startServer(env = {}) {
  const dir = await mkdtemp(join(tmpdir(), 'notes-e2e-'))
  const port = await freePort()
  const url = `http://localhost:${port}`
  const server = { url, dir, code: '', process: undefined }
  const name = `notes-e2e-${port}`
  const settings = { NOTES_PUBLIC_URL: url, ...env }
  server.command = (args, stdio) => {
    if (!process.env.NOTES_IMAGE) {
      const own = { NOTES_ADDR: `:${port}`, NOTES_DATA: join(dir, 'data'), NOTES_BACKUP: join(dir, 'backup') }
      return spawn(process.env.NOTES_BIN ?? './notes', args, { env: { ...process.env, ...own, ...settings }, stdio })
    }
    const flags = ['--read-only', '--cap-drop=ALL', '--security-opt=no-new-privileges', '--pids-limit=256', '--memory=1g', '-v', `${name}-data:/data`, '-v', `${name}-backup:/backup`]
    if (args[0] === 'serve') flags.push('--name', name, '-p', `127.0.0.1:${port}:8080`)
    return spawn('docker', ['run', '--rm', '-i', ...flags, ...Object.entries(settings).flatMap(([k, v]) => ['-e', `${k}=${v}`]), process.env.NOTES_IMAGE, ...args], { stdio })
  }
  /** Runs a command of the application, returns what it wrote. */
  server.cli = async (args, input = '') => {
    const p = server.command(args, 'pipe')
    let out = ''
    p.stdout.on('data', (d) => (out += d))
    p.stderr.on('data', (d) => (out += d))
    p.stdin.end(input)
    const [code] = await once(p, 'close')
    return { code, out }
  }
  server.run = async () => {
    const p = server.command(['serve'], ['ignore', 'pipe', 'inherit'])
    server.process = p
    await new Promise((resolve, reject) => {
      p.once('exit', () => reject(new Error('server stopped')))
      p.stdout.on('data', (d) => {
        for (const line of String(d).split('\n').filter(Boolean)) {
          const e = JSON.parse(line)
          if (e.setup_code) server.code = e.setup_code
          if (e.level === 'ERROR') console.error(line)
          if (e.msg === 'listening') resolve()
        }
      })
    })
  }
  server.pause = () => new Promise((resolve) => (server.process.removeAllListeners('exit').once('exit', resolve), server.process.kill('SIGTERM')))
  server.stop = async () => {
    await server.pause()
    await rm(dir, { recursive: true, force: true })
    if (process.env.NOTES_IMAGE) await once(spawn('docker', ['volume', 'rm', `${name}-data`, `${name}-backup`], { stdio: 'ignore' }), 'close')
  }
  await server.run()
  return server
}

export const launch = () => chromium.launch({ args: ['--use-fake-device-for-media-stream', '--use-fake-ui-for-media-stream'] })

/** A separate device: its own storage and session. Problems collects console errors and policy violations. */
export async function device(browser, options = {}) {
  const context = await browser.newContext({ locale: 'sk-SK', permissions: ['microphone', 'clipboard-read', 'clipboard-write'], viewport: { width: 1280, height: 860 }, ...options })
  context.setDefaultTimeout(6000)
  const page = await context.newPage()
  page.problems = []
  page.on('pageerror', (e) => page.problems.push(`page: ${e.message}`))
  page.on('console', (m) => {
    // A failed request logs an error by itself. Tests that expect one look at the page instead.
    if (m.type() === 'error' && !/Failed to load resource|net::ERR/.test(m.text())) page.problems.push(`console: ${m.text()}`)
  })
  return page
}

export async function setup(page, server, name = 'martin') {
  await page.goto(server.url)
  await page.getByLabel('Inštalačný kód').fill(server.code)
  await page.getByLabel('Používateľské meno').fill(name)
  await page.getByLabel('Heslo', { exact: true }).fill(PASSWORD)
  await page.getByRole('button', { name: 'Vytvoriť účet' }).click()
  await page.getByText('Zatiaľ prázdny stôl').waitFor()
}

export async function signIn(page, server, name = 'martin') {
  await page.goto(server.url)
  await page.getByLabel('Používateľské meno').fill(name)
  await page.getByLabel('Heslo', { exact: true }).fill(PASSWORD)
  await page.getByRole('button', { name: 'Prihlásiť sa' }).click()
}

/** Steps build on each other, so the first failure ends the file. */
export async function step(name, f) {
  const start = Date.now()
  try {
    await f()
  } catch (e) {
    e.message = `${name}: ${e.message}`
    throw e
  }
  console.log(`  ok ${name} (${Date.now() - start} ms)`)
}

/** One server and browser for a file of tests. */
export async function stage(t, env) {
  const [server, browser] = await Promise.all([startServer(env), launch()])
  t.after(async () => {
    await browser.close()
    await server.stop()
  })
  return { server, browser }
}

export const card = (page, name) => page.locator('article').filter({ has: page.getByRole('button', { name, exact: true }) })
export const openCard = (page, name) => card(page, name).locator('.cover').click()
export const done = async (page) => {
  await page.getByRole('button', { name: 'Hotovo' }).click()
  await page.locator('dialog').waitFor({ state: 'detached' })
}
export const synced = (page) => page.getByRole('button', { name: 'Všetko uložené' }).waitFor()

export async function write(page, title, body) {
  await page.getByRole('button', { name: 'Napíš poznámku…' }).click()
  await page.getByLabel('Názov').fill(title)
  await page.getByLabel('Poznámka', { exact: true }).fill(body)
  await done(page)
}

/** A ZIP without compression. */
export function zip(files) {
  const parts = []
  const index = []
  let at = 0
  for (const [name, content] of Object.entries(files)) {
    const [n, data] = [Buffer.from(name), Buffer.from(content)]
    const h = Buffer.alloc(26)
    h.writeUInt16LE(20, 0)
    h.writeUInt16LE(0x800, 2)
    h.writeUInt32LE(crc32(data), 10)
    h.writeUInt32LE(data.length, 14)
    h.writeUInt32LE(data.length, 18)
    h.writeUInt16LE(n.length, 22)
    const tail = Buffer.alloc(14)
    tail.writeUInt32LE(at, 10)
    parts.push(Buffer.from('PK\x03\x04'), h, n, data)
    index.push(Buffer.from('PK\x01\x02'), Buffer.from([20, 0]), h, tail, n)
    at += 30 + n.length + data.length
  }
  const dir = Buffer.concat(index)
  const end = Buffer.alloc(18)
  end.writeUInt16LE(Object.keys(files).length, 4)
  end.writeUInt16LE(Object.keys(files).length, 6)
  end.writeUInt32LE(dir.length, 8)
  end.writeUInt32LE(at, 12)
  return Buffer.concat([...parts, dir, Buffer.from('PK\x05\x06'), end])
}

/** A picture with a visible shape, made by the browser. */
export async function picture(page, w = 640, h = 400) {
  const url = await page.evaluate(([w, h]) => {
    const c = Object.assign(document.createElement('canvas'), { width: w, height: h })
    const g = c.getContext('2d')
    g.fillStyle = '#e88b6a'
    g.fillRect(0, 0, w, h)
    g.fillStyle = '#27406a'
    g.fillRect(w / 4, h / 4, w / 2, h / 2)
    return c.toDataURL('image/jpeg', 0.9)
  }, [w, h])
  return Buffer.from(url.split(',')[1], 'base64')
}
