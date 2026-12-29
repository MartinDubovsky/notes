import { ApiError, type SyncApi } from './api'
import { Database, type StoreName } from './db'
import { newId } from './id'
import { basisOf, merge, same, sameText } from './merge'
import { CHANGED, CLEAN, REMOVED, type Basis, type Color, type FileKind, type LocalLabel, type LocalNote, type Note, type Upload } from './types'

export type SyncState = 'idle' | 'syncing' | 'offline' | 'expired' | 'error'

export interface EngineEvents {
  /** Something in the maps changed. */
  changed(): void
  state(s: SyncState): void
  progress(uploadId: string, part: number): void
  /** The text a person was editing now lives in another note, because both versions were kept. */
  moved(from: string, to: string): void
  uploaded(up: Upload): void
}

export interface EngineOptions {
  /** Makes the title of the copy that keeps the local text after a conflict. */
  conflictTitle(title: string): string
}

export const blank = (): Omit<Note, 'id'> => ({
  title: '', body: '', kind: 'text', items: [], color: 'default' as Color, labels: [], pinned: false, archived: false,
  trashedAt: 0, position: Date.now(), createdAt: Date.now(), updatedAt: Date.now(), rev: 0, seq: 0, files: [],
})

export const kindOf = (mime: string): FileKind => {
  if (/^image\/(png|jpeg|gif|webp|avif)$/.test(mime)) return 'image'
  if (mime.startsWith('audio/')) return 'audio'
  if (/^video\/(mp4|webm)/.test(mime)) return 'video'
  return 'file'
}

/**
 * Holds every note of one account in memory and in IndexedDB, and brings it into line with the server.
 * Edits are applied here first and marked dirty; sync() sends them when it can.
 */
export class Engine {
  readonly notes = new Map<string, LocalNote>()
  readonly labels = new Map<string, LocalLabel>()
  readonly uploads = new Map<string, Upload>()
  readonly drops = new Set<string>()

  private touched = new Map<string, { store: StoreName; key: string }>()
  private timer: ReturnType<typeof setTimeout> | undefined
  private writing: Promise<void> = Promise.resolve()
  private running: Promise<void> | undefined
  private again = false
  private closed = false
  private channel: BroadcastChannel | undefined

  private constructor(
    private readonly db: Database,
    private readonly api: SyncApi,
    private readonly events: EngineEvents,
    private readonly options: EngineOptions,
    private readonly userId: string,
  ) {}

  static async open(userId: string, api: SyncApi, events: EngineEvents, options: EngineOptions): Promise<Engine> {
    const e = new Engine(await Database.open(userId), api, events, options, userId)
    const [notes, labels, uploads, drops] = await Promise.all([
      e.db.all<LocalNote>('notes'), e.db.all<LocalLabel>('labels'), e.db.all<Upload>('uploads'), e.db.all<{ id: string }>('drops'),
    ])
    for (const n of notes) e.notes.set(n.id, n)
    for (const l of labels) e.labels.set(l.id, l)
    for (const u of uploads) e.uploads.set(u.id, u)
    for (const d of drops) e.drops.add(d.id)
    if (typeof BroadcastChannel !== 'undefined') {
      e.channel = new BroadcastChannel(`notes-${userId}`)
      e.channel.onmessage = (m) => void e.reload(m.data as { store: StoreName; key: string }[])
    }
    return e
  }

  get pending(): number {
    let n = this.uploads.size + this.drops.size
    for (const x of this.notes.values()) if (x.dirty) n++
    for (const x of this.labels.values()) if (x.dirty) n++
    return n
  }

  // --- storage ---

  private touch(store: StoreName, key: string) {
    this.touched.set(`${store}/${key}`, { store, key })
    this.timer ??= setTimeout(() => void this.flush().catch(() => this.events.state('error')), 150)
  }

  private value(store: StoreName, key: string): unknown {
    switch (store) {
      case 'notes': return this.notes.get(key)
      case 'labels': return this.labels.get(key)
      case 'uploads': return this.uploads.get(key)
      case 'drops': return this.drops.has(key) ? { id: key } : undefined
      case 'meta': return undefined
    }
  }

  /** Writes waiting changes to IndexedDB. */
  flush(): Promise<void> {
    clearTimeout(this.timer)
    this.timer = undefined
    const batch = [...this.touched.values()]
    if (batch.length === 0 || this.closed) return this.writing
    this.touched.clear()
    const ops = batch.map((t) => ({ ...t, value: this.value(t.store, t.key) }))
    this.writing = this.writing.catch(() => {}).then(async () => {
      try {
        await this.db.write(ops)
        this.channel?.postMessage(batch)
      } catch (err) {
        for (const t of batch) this.touched.set(`${t.store}/${t.key}`, t) // try again with the next flush
        throw err
      }
    })
    return this.writing
  }

  /** Takes over what another tab wrote. */
  private async reload(keys: { store: StoreName; key: string }[]) {
    for (const { store, key } of keys) {
      if (this.touched.has(`${store}/${key}`) || store === 'meta') continue
      const v = await this.db.get<never>(store, key)
      if (this.touched.has(`${store}/${key}`)) continue
      if (store === 'drops') v ? this.drops.add(key) : this.drops.delete(key)
      else {
        const map = this[store] as Map<string, never>
        v ? map.set(key, v) : map.delete(key)
      }
    }
    this.events.changed()
  }

  async close() {
    await this.flush().catch(() => {})
    this.closed = true
    this.channel?.close()
    this.db.close()
  }

  /** Ends the engine and removes everything this device holds for the account. */
  async wipe() {
    this.touched.clear()
    clearTimeout(this.timer)
    this.closed = true
    await this.running?.catch(() => {})
    await this.writing.catch(() => {})
    this.channel?.close()
    this.db.close()
    await Database.delete(this.userId)
  }

  // --- local changes ---

  private set(n: LocalNote) {
    this.notes.set(n.id, n)
    this.touch('notes', n.id)
  }

  private forget(id: string) {
    this.notes.delete(id)
    this.touch('notes', id)
    for (const u of this.uploads.values()) if (u.noteId === id) this.dropUpload(u.id)
  }

  private dropUpload(id: string) {
    this.uploads.delete(id)
    this.touch('uploads', id)
  }

  create(init: Partial<Note> = {}): LocalNote {
    const n: LocalNote = { ...blank(), ...init, id: init.id ?? newId(), rev: 0, seq: 0, files: [], dirty: CHANGED, ver: 1, basis: null }
    this.set(n)
    this.events.changed()
    return n
  }

  edit(id: string, patch: Partial<Basis>, options: { stamp?: boolean } = {}): LocalNote | undefined {
    const cur = this.notes.get(id)
    if (!cur || cur.dirty === REMOVED) return undefined
    const next: LocalNote = { ...cur, ...patch, ver: cur.ver + 1, failed: undefined }
    if (same(cur, next)) return cur
    if (options.stamp ?? !sameText(cur, next)) next.updatedAt = Date.now()
    if (cur.dirty === CLEAN) next.basis = basisOf(cur)
    next.dirty = CHANGED
    this.set(next)
    this.events.changed()
    return next
  }

  /** Deletes for good. A note the server never saw simply disappears. */
  remove(id: string) {
    const cur = this.notes.get(id)
    if (!cur) return
    if (cur.rev === 0) this.forget(id)
    else {
      for (const u of this.uploads.values()) if (u.noteId === id) this.dropUpload(u.id)
      this.set({ ...cur, dirty: REMOVED, ver: cur.ver + 1 })
    }
    this.events.changed()
  }

  putLabel(name: string, id = newId()): LocalLabel {
    const l: LocalLabel = { id, name, seq: this.labels.get(id)?.seq ?? 0, dirty: CHANGED }
    this.labels.set(id, l)
    this.touch('labels', id)
    this.events.changed()
    return l
  }

  removeLabel(id: string) {
    const l = this.labels.get(id)
    if (!l) return
    this.labels.set(id, { ...l, dirty: REMOVED })
    this.touch('labels', id)
    this.events.changed()
  }

  attach(noteId: string, blob: Blob, name: string, mime = blob.type): Upload {
    const up: Upload = { id: newId(), noteId, name, mime, kind: kindOf(mime), size: blob.size, createdAt: Date.now(), blob }
    this.uploads.set(up.id, up)
    this.touch('uploads', up.id)
    this.events.changed()
    return up
  }

  detach(id: string) {
    if (this.uploads.has(id)) this.dropUpload(id)
    else {
      this.drops.add(id)
      this.touch('drops', id)
    }
    this.events.changed()
  }

  retryUploads() {
    for (const u of this.uploads.values()) if (u.error) this.uploads.set(u.id, { ...u, error: undefined })
    this.events.changed()
  }

  // --- sync ---

  /** Runs one sync. A call during a run makes that run go around once more. */
  sync(): Promise<void> {
    if (this.closed) return Promise.resolve()
    if (this.running) {
      this.again = true
      return this.running
    }
    this.running = this.run().finally(() => (this.running = undefined))
    return this.running
  }

  private async run() {
    this.events.state('syncing')
    try {
      do {
        this.again = false
        await this.flush()
        await this.locked(async () => {
          for (let round = 0; round < 4 && !this.closed; round++) {
            await this.push()
            await this.pull()
            await this.flush()
            if (!this.sendable()) break
          }
        })
      } while (this.again && !this.closed)
      this.events.state('idle')
    } catch (err) {
      await this.flush().catch(() => {})
      if (err instanceof ApiError) this.events.state(err.offline ? 'offline' : err.status === 401 ? 'expired' : 'error')
      else if (!this.closed) {
        this.events.state('error')
        console.error(err)
      }
    } finally {
      this.events.changed()
    }
  }

  /** Lets only one tab talk to the server at a time. */
  private locked(f: () => Promise<void>): Promise<void> {
    const locks = typeof navigator === 'undefined' ? undefined : navigator.locks
    return locks ? (locks.request(`notes-${this.userId}`, f) as Promise<void>) : f()
  }

  private sendable(): boolean {
    for (const n of this.notes.values()) if (n.dirty && !n.failed) return true
    for (const l of this.labels.values()) if (l.dirty) return true
    for (const u of this.uploads.values()) if (!u.error && (this.notes.get(u.noteId)?.rev ?? 0) > 0) return true
    return this.drops.size > 0
  }

  private async push() {
    for (const l of [...this.labels.values()]) {
      if (l.dirty === CHANGED) {
        const s = await this.api.putLabel(l.id, l.name)
        if (this.labels.get(l.id) === l) this.setLabel({ ...s, dirty: CLEAN })
      } else if (l.dirty === REMOVED) {
        await this.api.deleteLabel(l.id)
        this.labels.delete(l.id)
        this.touch('labels', l.id)
      }
    }
    for (const n of [...this.notes.values()]) {
      if (this.closed) return
      if (n.dirty && !n.failed) await this.pushNote(n)
    }
    for (const id of [...this.drops]) {
      try {
        this.takeFiles(await this.api.deleteFile(id))
      } catch (err) {
        if (!(err instanceof ApiError && err.status === 404)) throw err
      }
      this.drops.delete(id)
      this.touch('drops', id)
    }
    for (const u of [...this.uploads.values()]) {
      if (this.closed) return
      if (!u.error && this.uploads.has(u.id) && (this.notes.get(u.noteId)?.rev ?? 0) > 0) await this.pushUpload(u)
    }
  }

  private setLabel(l: LocalLabel) {
    this.labels.set(l.id, l)
    this.touch('labels', l.id)
  }

  private async pushNote(sent: LocalNote) {
    try {
      if (sent.dirty === REMOVED) {
        await this.api.deleteNote(sent.id, sent.rev)
        this.forget(sent.id)
        return
      }
      const s = await this.api.putNote(sent, sent.rev)
      const cur = this.notes.get(sent.id)
      if (!cur) {
        // Deleted here while the first version was on its way: the server must forget it as well.
        this.set({ ...s, dirty: REMOVED, ver: 0, basis: null })
      } else if (cur.ver === sent.ver) this.set({ ...s, dirty: CLEAN, ver: cur.ver, basis: null })
      else this.set({ ...cur, rev: s.rev, seq: s.seq, files: s.files, basis: basisOf(s) })
    } catch (err) {
      if (!(err instanceof ApiError)) throw err
      if (err.status === 409 && err.body.note) this.receive(err.body.note as Note)
      else if (err.status === 404 && sent.dirty === REMOVED) this.forget(sent.id)
      else if (err.status === 400 || err.status === 413 || err.status === 507) {
        const cur = this.notes.get(sent.id)
        if (cur?.ver === sent.ver) this.set({ ...cur, failed: err.code })
      } else throw err
    }
    this.events.changed()
  }

  private async pushUpload(u: Upload) {
    try {
      const n = await this.api.upload(u, (part) => this.events.progress(u.id, part))
      this.events.uploaded(u)
      // Removed here while it was on its way.
      if (!this.uploads.has(u.id)) {
        this.drops.add(u.id)
        this.touch('drops', u.id)
      }
      this.takeFiles(n)
      this.dropUpload(u.id)
    } catch (err) {
      if (!(err instanceof ApiError) || err.offline || err.status === 401 || err.status === 429) throw err
      if (err.code === 'interrupted' || err.code === 'busy') throw err
      const cur = this.uploads.get(u.id)
      if (cur) {
        this.uploads.set(u.id, { ...cur, error: err.code })
        this.touch('uploads', u.id)
      }
    }
    this.events.changed()
  }

  private takeFiles(s: Note) {
    const cur = this.notes.get(s.id)
    if (cur && !s.deleted) this.set({ ...cur, files: s.files })
  }

  private async pull() {
    const known = await this.db.get<{ epoch: string; seq: number }>('meta', 'cursor')
    let since = known?.seq ?? 0
    let res = await this.api.changes(since)
    // The server was restored from a backup: its history starts anew, so compare everything.
    const rewound = known !== undefined && known.epoch !== res.epoch
    const seen = new Set<string>()
    if (rewound) res = await this.api.changes(0)
    for (;;) {
      for (const s of res.notes) {
        seen.add(s.id)
        if (rewound) this.reconcile(s)
        else this.receive(s)
      }
      for (const l of res.labels) {
        seen.add(l.id)
        const cur = this.labels.get(l.id)
        if (cur?.dirty) continue
        if (l.deleted) {
          this.labels.delete(l.id)
          this.touch('labels', l.id)
        } else this.setLabel({ ...l, dirty: CLEAN })
      }
      since = res.seq
      if (!res.more) break
      res = await this.api.changes(since)
    }
    if (rewound) {
      // What only this device still has goes back to the server.
      for (const n of [...this.notes.values()])
        if (!seen.has(n.id)) n.dirty === REMOVED ? this.forget(n.id) : this.set({ ...n, rev: 0, files: [], dirty: CHANGED, basis: null })
      for (const l of [...this.labels.values()]) if (!seen.has(l.id) && l.dirty === CLEAN) this.setLabel({ ...l, dirty: CHANGED })
    }
    if (this.closed) return
    await this.flush()
    await this.db.write([{ store: 'meta', key: 'cursor', value: { epoch: res.epoch, seq: since } }])
    this.events.changed()
  }

  private reconcile(s: Note) {
    const cur = this.notes.get(s.id)
    if (cur && !s.deleted && cur.dirty !== REMOVED && !same(cur, s) && cur.updatedAt > s.updatedAt)
      this.set({ ...cur, rev: s.rev, seq: s.seq, files: s.files, dirty: CHANGED, basis: basisOf(s) })
    else if (s.deleted) this.forget(s.id)
    else this.set({ ...s, dirty: CLEAN, ver: (cur?.ver ?? 0) + 1, basis: null })
  }

  /** Takes a note from the server and keeps local changes to it. */
  private receive(s: Note) {
    const cur = this.notes.get(s.id)
    if (!cur || cur.dirty === CLEAN) {
      if (s.deleted) {
        if (cur) this.forget(s.id)
      } else if (!cur || s.rev >= cur.rev) this.set({ ...s, dirty: CLEAN, ver: (cur?.ver ?? 0) + 1, basis: null })
      return
    }
    if (s.rev < cur.rev) return
    if (s.rev === cur.rev && !s.deleted) {
      this.set({ ...cur, seq: s.seq, files: s.files })
      return
    }
    if (cur.dirty === REMOVED) {
      // Someone changed the note after this device decided to delete it: the change wins.
      if (s.deleted) this.forget(s.id)
      else this.set({ ...s, dirty: CLEAN, ver: cur.ver + 1, basis: null })
      return
    }
    const basis = cur.basis ?? basisOf(blank() as Note)
    if (s.deleted) {
      if (sameText(cur, basis)) this.forget(s.id)
      else this.fork(cur, cur.title)
      return
    }
    const { merged, clash } = merge(basis, cur, s)
    if (clash) {
      this.fork(cur, this.options.conflictTitle(cur.title))
      this.set({ ...s, dirty: CLEAN, ver: cur.ver + 1, basis: null })
    } else {
      const next = { ...s, ...merged, updatedAt: Math.max(s.updatedAt, cur.updatedAt) }
      const clean = same(next, s)
      this.set({ ...next, dirty: clean ? CLEAN : CHANGED, ver: cur.ver + 1, basis: clean ? null : basisOf(s) })
    }
  }

  /** Moves the local version and its waiting uploads to a new note. */
  private fork(cur: LocalNote, title: string) {
    const id = newId()
    this.set({ ...cur, id, title: title.slice(0, 1000), rev: 0, seq: 0, files: [], position: cur.position + 0.5, dirty: CHANGED, ver: 1, basis: null, failed: undefined })
    for (const u of [...this.uploads.values()]) {
      if (u.noteId !== cur.id) continue
      this.uploads.set(u.id, { ...u, noteId: id })
      this.touch('uploads', u.id)
    }
    this.notes.delete(cur.id)
    this.touch('notes', cur.id)
    this.events.moved(cur.id, id)
  }
}
