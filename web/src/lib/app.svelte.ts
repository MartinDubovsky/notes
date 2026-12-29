import { tick } from 'svelte'
import { ApiError, call, syncApi, type Status } from './api'
import { Engine, type SyncState } from './engine'
import { errorText, lang, t } from './i18n.svelte'
import { newId } from './id'
import { MEDIA_CACHE } from './media'
import { REMOVED, type Basis, type FileKind, type LocalLabel, type LocalNote, type Note, type Upload, type User } from './types'
import { between, emptyFilter, filtering, formatRoute, isEmpty, matches, parseRoute, size, toBody, toItems, type Route } from './util'

export type Phase = 'loading' | 'unreachable' | 'storage' | 'setup' | 'login' | 'link' | 'ready'

export interface Toast { id: number; text: string; action?: { label: string; run: () => void } }

export interface Attachment {
  id: string
  name: string
  mime: string
  kind: FileKind
  size: number
  width: number
  height: number
  createdAt: number
  src: string
  thumb: string
  pending: boolean
  error?: string
}

interface Question { text: string; action: string; danger: boolean; password: boolean; resolve: (v: string | boolean) => void }

const LAST = 'user'

const lastUser = (): User | undefined => {
  try {
    return JSON.parse(localStorage.getItem(LAST) ?? '') as User
  } catch {
    return undefined
  }
}

const reduced = () => matchMedia('(prefers-reduced-motion: reduce)').matches

class App {
  phase = $state<Phase>('loading')
  user = $state.raw<User>()
  limits = $state({ maxUpload: 100 * 2 ** 20, maxImport: 2 ** 31, quota: 0 })
  expired = $state(false)

  notes = $state.raw<ReadonlyMap<string, LocalNote>>(new Map())
  allLabels = $state.raw<readonly LocalLabel[]>([])
  uploads = $state.raw<readonly Upload[]>([])
  private drops = $state.raw<ReadonlySet<string>>(new Set())
  sync = $state<SyncState>('idle')
  pending = $state(0)
  progress = $state<Record<string, number>>({})

  route = $state.raw<Route>({ view: 'notes' })
  filter = $state(emptyFilter())
  /** What the open or closing editor grows out of: a note id, "composer" or "fab". */
  morph = $state('')
  /** The editor starts a recording for this note as soon as it opens. */
  recordFor = $state('')
  toasts = $state<Toast[]>([])
  question = $state.raw<Question>()
  updateReady = $state(false)

  labels = $derived(this.allLabels.filter((l) => l.dirty !== REMOVED).sort((a, b) => a.name.localeCompare(b.name, undefined, { sensitivity: 'base' })))
  labelNames = $derived(new Map(this.labels.map((l) => [l.id, l.name])))
  private byNote = $derived(Map.groupBy(this.uploads, (u) => u.noteId))
  searching = $derived(filtering(this.filter))

  visible = $derived.by(() => {
    const { view, label } = this.route
    const list: LocalNote[] = []
    for (const n of this.notes.values()) {
      if (n.dirty === REMOVED) continue
      if (view === 'trash' ? !n.trashedAt : n.trashedAt) continue
      if (this.searching) {
        if (!matches(n, this.filter, this.noteLabels(n), this.byNote.get(n.id) ?? [])) continue
      } else if (view === 'archive' ? !n.archived : view === 'notes' && n.archived) continue
      if (view === 'label' && !n.labels.includes(label!)) continue
      list.push(n)
    }
    const key = view === 'trash' ? (n: LocalNote) => n.trashedAt : (n: LocalNote) => n.position
    return list.sort((a, b) => key(b) - key(a) || (a.id < b.id ? -1 : 1))
  })

  open = $derived(this.route.note ? this.notes.get(this.route.note) : undefined)

  private engine: Engine | undefined
  private publishing = false
  private syncTimer: ReturnType<typeof setTimeout> | undefined
  private urls = new Map<string, string>()
  private toastId = 0

  // --- start and accounts ---

  async start() {
    this.route = parseRoute(location.hash)
    addEventListener('popstate', (e) => void this.arrive((e as PopStateEvent & { hasUAVisualTransition?: boolean }).hasUAVisualTransition ?? false))
    addEventListener('online', () => void this.syncNow())
    addEventListener('focus', () => void this.syncNow())
    document.addEventListener('visibilitychange', () => {
      if (document.visibilityState === 'visible') void this.syncNow()
      else void this.engine?.flush().catch(() => {})
    })
    addEventListener('pagehide', () => void this.engine?.flush().catch(() => {}))
    setInterval(() => document.visibilityState === 'visible' && void this.syncNow(), 20_000)
    if (this.route.link) {
      this.phase = 'link'
      return
    }
    const last = lastUser()
    if (last) await this.enter(last) // what is on this device shows at once, even offline
    await this.connect()
  }

  async connect() {
    let s: Status
    try {
      s = await call<Status>('GET', '/api/status')
    } catch {
      if (!this.engine && this.phase !== 'storage') this.phase = 'unreachable'
      return
    }
    this.limits = { maxUpload: s.maxUpload, maxImport: s.maxImport, quota: s.quota ?? this.limits.quota }
    if (s.user) return this.enter(s.user)
    if (this.engine) {
      // Signed out from elsewhere. The copy on this device goes away unless it holds something unsent.
      if (this.engine.pending === 0) await this.clearDevice()
      else this.expired = true
    }
    this.phase = s.setup ? 'setup' : 'login'
  }

  async enter(user: User) {
    if (this.engine && this.user?.id !== user.id) {
      await this.engine.close()
      this.engine = undefined
      if ('caches' in globalThis) await caches.delete(MEDIA_CACHE)
    }
    this.user = user
    localStorage.setItem(LAST, JSON.stringify(user))
    if (!this.engine) {
      try {
        this.engine = await Engine.open(user.id, syncApi, {
          changed: () => this.publish(),
          state: (s) => this.syncState(s),
          progress: (id, part) => (this.progress[id] = part),
          moved: (from, to) => {
            if (this.route.note === from) this.go({ ...this.route, note: to }, true)
            this.toast(t('conflictToast'))
          },
          uploaded: (u) => void this.keepMedia(u),
        }, { conflictTitle: (title) => (title.trim() ? t('conflict', { title }) : t('conflictUntitled')) })
      } catch {
        this.phase = 'storage'
        return
      }
      this.publishNow()
      void navigator.storage?.persist?.()
    }
    this.expired = false
    if (this.route.link) this.go({ view: 'notes' }, true)
    this.phase = 'ready'
    void this.syncNow()
    const { make } = this.route
    if (make) {
      this.go({ view: 'notes' }, true)
      this.compose(make, 'composer')
    }
  }

  /** Called after setup, sign-in and an accepted link. */
  async signedIn(user: User) {
    await this.enter(user)
    await this.connect()
  }

  async signOut() {
    await this.syncNow()
    if (this.engine && this.engine.pending > 0 && !(await this.ask(t('signOutUnsynced'), t('signOutAnyway')))) return
    try {
      await call('POST', '/api/logout')
    } catch (err) {
      if (!(err instanceof ApiError && err.status === 401)) return this.fail(err) // offline the session would stay alive
    }
    await this.clearDevice()
    location.replace('/')
  }

  private async clearDevice() {
    await this.engine?.wipe()
    this.engine = undefined
    localStorage.removeItem(LAST)
    if ('caches' in globalThis) await caches.delete(MEDIA_CACHE)
    this.publishNow()
  }

  // --- data ---

  private publish() {
    if (this.publishing) return
    this.publishing = true
    queueMicrotask(() => {
      this.publishing = false
      this.publishNow()
    })
  }

  private publishNow() {
    const e = this.engine
    this.notes = new Map(e?.notes)
    this.allLabels = [...(e?.labels.values() ?? [])]
    this.uploads = [...(e?.uploads.values() ?? [])]
    this.drops = new Set(e?.drops)
    this.pending = e?.pending ?? 0
    if (this.pending > 0 && this.sync === 'idle') this.syncSoon()
  }

  private syncState(s: SyncState) {
    if (s === 'expired') {
      this.expired = true
      this.sync = 'idle'
      this.phase = 'login'
      void this.connect() // removes the copy on this device, for example when a lost phone was signed out
      return
    }
    this.sync = s
  }

  private syncSoon() {
    clearTimeout(this.syncTimer)
    this.syncTimer = setTimeout(() => void this.syncNow(), 900)
  }

  async syncNow() {
    clearTimeout(this.syncTimer)
    if (this.phase === 'ready') await this.engine?.sync()
  }

  /** Changes a note at once and sends the change soon. */
  edit(id: string, patch: Partial<Basis>) {
    this.engine?.edit(id, patch)
    this.syncSoon()
  }

  noteLabels(n: Note): string[] {
    return n.labels.map((l) => this.labelNames.get(l)).filter((x) => x !== undefined)
  }

  files(n: Note): Attachment[] {
    const stored = n.files.filter((f) => !this.drops.has(f.id)).map((f): Attachment => ({
      ...f, src: `/api/files/${f.id}`, thumb: `/api/files/${f.id}${f.thumb ? '?thumb' : ''}`, pending: false,
    }))
    const known = new Set(stored.map((f) => f.id))
    const waiting = (this.byNote.get(n.id) ?? []).filter((u) => !known.has(u.id)).map((u): Attachment => {
      const src = this.url(u)
      return { ...u, width: 0, height: 0, src, thumb: src, pending: true }
    })
    return [...stored, ...waiting]
  }

  private url(u: Upload): string {
    let s = this.urls.get(u.id)
    if (!s) this.urls.set(u.id, (s = URL.createObjectURL(u.blob)))
    return s
  }

  /** Puts a file we just sent into the media cache, so that it shows without a download. */
  private async keepMedia(u: Upload) {
    delete this.progress[u.id]
    const url = this.urls.get(u.id)
    this.urls.delete(u.id)
    if (url) setTimeout(() => URL.revokeObjectURL(url), 60_000)
    if (u.kind === 'audio' && 'caches' in globalThis && navigator.serviceWorker?.controller)
      await (await caches.open(MEDIA_CACHE)).put(`/api/files/${u.id}`, new Response(u.blob, { headers: { 'Content-Type': u.mime } })).catch(() => {})
  }

  attach(noteId: string, files: Iterable<File>) {
    for (const f of files) {
      if (f.size > this.limits.maxUpload) this.toast(t('tooBig', { name: f.name, max: size(this.limits.maxUpload, lang()) }))
      else this.engine?.attach(noteId, f, f.name || 'file')
    }
    this.syncSoon()
  }

  detach(id: string) {
    this.engine?.detach(id)
    this.syncSoon()
  }

  retryUploads() {
    this.engine?.retryUploads()
    void this.syncNow()
  }

  putLabel(name: string, id?: string): LocalLabel | undefined {
    name = name.trim().replace(/\s+/g, ' ')
    const clash = this.labels.find((l) => l.id !== id && l.name.localeCompare(name, undefined, { sensitivity: 'accent' }) === 0)
    if (!name) return undefined
    if (clash) {
      if (id) this.toast(t('labelExists'))
      return clash
    }
    const l = this.engine?.putLabel(name, id)
    this.syncSoon()
    return l
  }

  removeLabel(id: string) {
    this.engine?.removeLabel(id)
    this.syncSoon()
  }

  // --- actions on notes ---

  compose(kind: 'text' | 'list' | 'audio', from: 'composer' | 'fab', files?: File[]) {
    if (!this.engine) return
    const n = this.engine.create({
      kind: kind === 'list' ? 'list' : 'text',
      items: kind === 'list' ? [{ id: newId(), text: '', checked: false, indent: 0 }] : [],
      labels: this.route.view === 'label' ? [this.route.label!] : [],
    })
    if (files) this.attach(n.id, files)
    if (kind === 'audio') this.recordFor = n.id
    this.publishNow()
    this.filter = emptyFilter()
    const view = this.route.view === 'label' ? this.route : ({ view: 'notes' } as Route)
    void this.openNote(n.id, from, view)
  }

  openNote(id: string, from: string = id, base: Route = this.route) {
    this.morph = from
    return this.go({ view: base.view, label: base.label, note: id })
  }

  closeNote() {
    this.morph = this.route.note ?? ''
    this.leave({ view: this.route.view, label: this.route.label })
  }

  /** An empty note goes away without a trace, however the editor was closed. */
  private discardEmpty(n: LocalNote | undefined) {
    this.recordFor = ''
    if (n && isEmpty(n, this.files(n).length)) this.engine?.remove(n.id)
  }

  pin(n: LocalNote) {
    this.edit(n.id, { pinned: !n.pinned, ...(n.archived ? { archived: false } : {}) })
  }

  archive(n: LocalNote) {
    const before = { archived: n.archived, pinned: n.pinned }
    this.edit(n.id, { archived: !n.archived, pinned: false })
    this.toast(t(n.archived ? 'unarchived' : 'archived'), { label: t('undo'), run: () => this.edit(n.id, before) })
  }

  trash(n: LocalNote) {
    const before = { trashedAt: n.trashedAt, pinned: n.pinned }
    this.edit(n.id, { trashedAt: n.trashedAt ? 0 : Date.now(), pinned: false })
    this.toast(t(n.trashedAt ? 'restored' : 'trashed'), { label: t('undo'), run: () => this.edit(n.id, before) })
  }

  async deleteForever(n: LocalNote) {
    if (!(await this.ask(t('deleteForeverAsk'), t('deleteForever')))) return false
    this.engine?.remove(n.id)
    this.syncSoon()
    return true
  }

  async emptyTrash() {
    if (!(await this.ask(t('emptyTrashAsk'), t('emptyTrashAction')))) return
    for (const n of this.notes.values()) if (n.trashedAt) this.engine?.remove(n.id)
    this.syncSoon()
  }

  duplicate(n: LocalNote) {
    if (!this.engine) return
    const { title, body, kind, color, labels } = n
    const items = n.items.map((i) => ({ ...i, id: newId() }))
    const c = this.engine.create({ title, body, kind, color, labels, items, position: n.position - 0.5 })
    this.syncSoon()
    return c
  }

  convert(n: LocalNote) {
    if (n.kind === 'list') this.edit(n.id, { kind: 'text', body: [n.body, toBody(n.items)].filter(Boolean).join('\n'), items: [] })
    else this.edit(n.id, { kind: 'list', items: toItems(n.body, newId), body: '' })
  }

  /** Puts a note between two others and spreads the group out when there is no room. */
  place(id: string, order: string[]) {
    const at = order.indexOf(id)
    const pos = (i: number) => (order[i] ? this.notes.get(order[i])?.position : undefined)
    const p = between(pos(at - 1), pos(at + 1))
    if (p !== undefined) this.edit(id, { position: p })
    else {
      const top = Math.max(...order.map((_, i) => pos(i) ?? 0))
      order.forEach((x, i) => this.edit(x, { position: top + (order.length - i) }))
    }
  }

  // --- navigation ---

  go(r: Route, replace = false) {
    const depth = (history.state?.depth ?? 0) as number
    if (replace) history.replaceState({ depth }, '', formatRoute(r))
    else history.pushState({ depth: depth + 1 }, '', formatRoute(r))
    return this.show(r)
  }

  /** Goes back when we came from inside the application, so that the back button never repeats a closed note. */
  leave(fallback: Route) {
    if ((history.state?.depth ?? 0) > 0) history.back()
    else void this.go(fallback, true)
  }

  private arrive(plain: boolean) {
    const r = parseRoute(location.hash)
    if (r.link) return location.reload()
    if (this.route.note && !r.note && !this.morph) this.morph = this.route.note
    return this.show(r, plain)
  }

  private async show(r: Route, plain = false) {
    const left = this.route.note !== r.note ? this.open : undefined
    const set = () => {
      this.route = r
      if (left) this.discardEmpty(left)
    }
    if (r.note === this.route.note || plain || reduced() || !document.startViewTransition || document.visibilityState !== 'visible') {
      set()
      this.morph = ''
      return
    }
    await tick() // the starting element needs its transition name first
    const vt = document.startViewTransition(async () => {
      set()
      await tick()
    })
    await vt.finished.catch(() => {})
    this.morph = ''
  }

  // --- messages ---

  toast(text: string, action?: Toast['action']) {
    const id = ++this.toastId
    this.toasts = [...this.toasts.slice(-1), { id, text, action }]
    setTimeout(() => this.dismiss(id), action ? 7000 : 4500)
  }

  dismiss(id: number) {
    this.toasts = this.toasts.filter((x) => x.id !== id)
  }

  fail(err: unknown) {
    this.toast(errorText(err))
  }

  ask(text: string, action: string, danger = true): Promise<boolean> {
    return new Promise((resolve) => (this.question = { text, action, danger, password: false, resolve: (v) => resolve(v !== false) }))
  }

  /** Asks for the password again. The answer is false when the person changes their mind. */
  askPassword(text: string, action: string, danger = false): Promise<string | false> {
    return new Promise((resolve) => (this.question = { text, action, danger, password: true, resolve: (v) => resolve(typeof v === 'string' ? v : false) }))
  }
}

export const app = new App()
