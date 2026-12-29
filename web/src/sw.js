// Service worker: the application shell works offline, attachments seen once stay available.
// The build fills in the two constants.
const VERSION = '__VERSION__'
const SHELL = '__SHELL__'.split(',')
const CACHE = 'notes-shell-' + VERSION
const MEDIA = 'notes-media'
const MAX_MEDIA = 600

self.addEventListener('install', (e) => {
  e.waitUntil(caches.open(CACHE).then((c) => c.addAll(SHELL.map((u) => new Request(u, { cache: 'reload' })))))
})

self.addEventListener('activate', (e) => {
  e.waitUntil(
    caches
      .keys()
      .then((keys) => Promise.all(keys.filter((k) => k.startsWith('notes-shell-') && k !== CACHE).map((k) => caches.delete(k))))
      .then(() => self.clients.claim()),
  )
})

self.addEventListener('message', (e) => {
  if (e.data === 'update') self.skipWaiting()
})

self.addEventListener('fetch', (e) => {
  const url = new URL(e.request.url)
  if (e.request.method !== 'GET' || url.origin !== location.origin) return
  if (url.pathname.startsWith('/api/files/') && !url.searchParams.has('download')) e.respondWith(media(e.request, url))
  else if (url.pathname === '/' || SHELL.includes(url.pathname)) e.respondWith(shell(url.pathname))
})

async function shell(path) {
  return (await (await caches.open(CACHE)).match(path)) ?? fetch(path)
}

async function media(request, url) {
  const cache = await caches.open(MEDIA)
  const key = url.pathname + url.search
  const hit = await cache.match(key)
  const range = request.headers.get('Range')
  if (hit) return range ? slice(hit, range) : hit
  const res = await fetch(request)
  const type = res.headers.get('Content-Type') ?? ''
  const length = Number(res.headers.get('Content-Length') ?? Infinity)
  if (res.status === 200 && type.startsWith('image/') && length < 8e6) {
    await cache.put(key, res.clone()).catch(() => {})
    trim(cache)
  }
  return res
}

// Media elements ask for byte ranges, and Safari refuses to play without a partial answer.
async function slice(res, range) {
  const blob = await res.blob()
  const m = /^bytes=(\d+)-(\d*)$/.exec(range)
  if (!m) return new Response(blob, { headers: { 'Content-Type': blob.type } })
  const from = Number(m[1])
  const to = Math.min(m[2] ? Number(m[2]) : Infinity, blob.size - 1)
  if (from > to) return new Response(null, { status: 416, headers: { 'Content-Range': `bytes */${blob.size}` } })
  return new Response(blob.slice(from, to + 1, blob.type), {
    status: 206,
    headers: { 'Content-Type': blob.type, 'Content-Range': `bytes ${from}-${to}/${blob.size}`, 'Accept-Ranges': 'bytes', 'Content-Length': String(to - from + 1) },
  })
}

async function trim(cache) {
  const keys = await cache.keys()
  for (const k of keys.slice(0, Math.max(0, keys.length - MAX_MEDIA))) await cache.delete(k)
}
