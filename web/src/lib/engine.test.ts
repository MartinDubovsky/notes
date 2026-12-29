import 'fake-indexeddb/auto'
import { beforeEach, describe, expect, it } from 'vitest'
import { ApiError, type SyncApi } from './api'
import { Engine, type SyncState } from './engine'
import { newId } from './id'
import { same } from './merge'
import type { Label, Note } from './types'

/** Follows the rules of the Go store: revisions, tombstones, one sequence for all changes. */
class FakeServer {
  notes = new Map<string, Note>()
  labels = new Map<string, Label>()
  seq = 0
  epoch = 'e1'
  offline = false
  expired = false
  loseAnswer = false
  during: (() => void) | undefined
  puts = 0

  private gate() {
    if (this.offline) throw new ApiError(0, 'offline')
    if (this.expired) throw new ApiError(401, 'auth')
  }

  api: SyncApi = {
    changes: async (since) => {
      this.gate()
      const later = [...this.notes.values()].filter((n) => n.seq > since).sort((a, b) => a.seq - b.seq)
      const notes = later.slice(0, 2)
      const more = later.length > 2
      return structuredClone({ epoch: this.epoch, seq: more ? notes[1]!.seq : this.seq, more, notes, labels: [...this.labels.values()].filter((l) => l.seq > since) })
    },
    putNote: async (n, base) => {
      this.gate()
      this.puts++
      const cur = this.notes.get(n.id)
      if (n.body === 'too long') throw new ApiError(413, 'too_large')
      if (cur && !same(cur, n) && (cur.rev !== base || cur.deleted)) throw new ApiError(409, 'conflict', { note: structuredClone(cur) })
      if (!cur || !same(cur, n)) {
        const { dirty: _d, ver: _v, basis: _b, ...plain } = structuredClone(n) as Note & { dirty?: unknown; ver?: unknown; basis?: unknown }
        this.notes.set(n.id, { ...plain, files: cur?.files ?? [], rev: (cur?.rev ?? 0) + 1, seq: ++this.seq })
      }
      this.during?.()
      this.during = undefined
      if (this.loseAnswer) {
        this.loseAnswer = false
        throw new ApiError(0, 'offline')
      }
      return structuredClone(this.notes.get(n.id)!)
    },
    deleteNote: async (id, base) => {
      this.gate()
      const cur = this.notes.get(id)
      if (!cur) throw new ApiError(404, 'not_found')
      if (cur.rev !== base) throw new ApiError(409, 'conflict', { note: structuredClone(cur) })
      const t = { ...cur, title: '', body: '', files: [], deleted: true, rev: cur.rev + 1, seq: ++this.seq }
      this.notes.set(id, t)
      return t
    },
    putLabel: async (id, name) => {
      this.gate()
      const l = { id, name, seq: ++this.seq }
      this.labels.set(id, l)
      return l
    },
    deleteLabel: async (id) => {
      this.gate()
      const l = { id, name: '', seq: ++this.seq, deleted: true }
      this.labels.set(id, l)
      return l
    },
    upload: async (u) => {
      this.gate()
      const n = this.notes.get(u.noteId)
      if (!n || n.deleted) throw new ApiError(404, 'not_found')
      if (u.size > 100) throw new ApiError(413, 'too_large')
      n.files = [...n.files, { id: u.id, noteId: n.id, name: u.name, mime: u.mime, kind: u.kind, size: u.size, width: 0, height: 0, thumb: false, createdAt: 1 }]
      n.seq = ++this.seq
      return structuredClone(n)
    },
    deleteFile: async (id) => {
      this.gate()
      for (const n of this.notes.values())
        if (n.files.some((f) => f.id === id)) {
          n.files = n.files.filter((f) => f.id !== id)
          n.seq = ++this.seq
          return structuredClone(n)
        }
      throw new ApiError(404, 'not_found')
    },
  }

  /** Changes a note the way another device would. */
  edit(id: string, patch: Partial<Note>) {
    const n = this.notes.get(id)!
    this.notes.set(id, { ...n, ...patch, rev: n.rev + 1, seq: ++this.seq })
  }

  titles() {
    return [...this.notes.values()].filter((n) => !n.deleted).map((n) => n.title).sort()
  }
}

let server: FakeServer
let user: string
let states: SyncState[]
let moves: [string, string][]

const open = (as = user) =>
  Engine.open(as, server.api, {
    changed() {}, progress() {}, uploaded() {},
    state: (s) => states.push(s),
    moved: (a, b) => moves.push([a, b]),
  }, { conflictTitle: (t) => `${t} (conflict)` })

beforeEach(() => {
  server = new FakeServer()
  user = newId()
  states = []
  moves = []
})

describe('sync', () => {
  it('sends a note once and reads it on another device, page by page', async () => {
    const a = await open()
    for (const t of ['1', '2', '3', '4', '5']) a.create({ title: t })
    await a.sync()
    expect(a.pending).toBe(0)
    expect(server.puts).toBe(5)
    const b = await open(newId())
    await b.sync()
    expect([...b.notes.values()].map((n) => n.title).sort()).toEqual(['1', '2', '3', '4', '5'])
  })

  it('keeps edits over a restart while offline and sends only the last state', async () => {
    server.offline = true
    const a = await open()
    const { id } = a.create({ title: 'x' })
    for (const t of ['xy', 'xyz']) a.edit(id, { title: t })
    await a.sync()
    expect(states.at(-1)).toBe('offline')
    await a.close()
    server.offline = false
    const b = await open()
    expect(b.pending).toBe(1)
    await b.sync()
    expect(server.titles()).toEqual(['xyz'])
    expect(server.puts).toBe(1)
  })

  it('keeps edits when the session expires, and another account does not see them', async () => {
    const a = await open()
    server.expired = true
    a.create({ title: 'mine' })
    await a.sync()
    expect(states.at(-1)).toBe('expired')
    await a.close()
    expect((await open(newId())).notes.size).toBe(0)
    server.expired = false
    const again = await open()
    await again.sync()
    expect(server.titles()).toEqual(['mine'])
  })

  it('does not lose an edit made while a request is on its way', async () => {
    const a = await open()
    const { id } = a.create({ title: 'a' })
    server.during = () => a.edit(id, { title: 'ab' })
    await a.sync()
    expect(server.titles()).toEqual(['ab'])
    expect(a.pending).toBe(0)
  })

  it('deletes on the server what was discarded during its first upload', async () => {
    const a = await open()
    const { id } = a.create({ title: 'a' })
    server.during = () => a.remove(id)
    await a.sync()
    expect(server.titles()).toEqual([])
    expect(a.notes.size).toBe(0)
  })

  it('repeats a request whose answer was lost without a conflict', async () => {
    const a = await open()
    a.create({ title: 'a' })
    server.loseAnswer = true
    await a.sync()
    await a.sync()
    expect(server.titles()).toEqual(['a'])
    expect(a.pending).toBe(0)
  })

  it('skips a refused note and sends the others', async () => {
    const a = await open()
    const bad = a.create({ body: 'too long' })
    a.create({ title: 'good' })
    await a.sync()
    expect(server.titles()).toEqual(['good'])
    expect(a.notes.get(bad.id)!.failed).toBe('too_large')
    a.edit(bad.id, { body: 'short' })
    await a.sync()
    expect(server.notes.size).toBe(2)
  })
})

describe('conflicts', () => {
  const pair = async () => {
    const a = await open()
    const { id } = a.create({ title: 't', body: 'base' })
    await a.sync()
    return { a, id }
  }

  it('keeps both texts', async () => {
    const { a, id } = await pair()
    server.edit(id, { body: 'other device' })
    a.edit(id, { body: 'this device' })
    a.attach(id, new Blob(['x']), 'a.txt', 'text/plain')
    await a.sync()
    const all = [...server.notes.values()]
    expect(all.map((n) => `${n.title}: ${n.body}`).sort()).toEqual(['t (conflict): this device', 't: other device'])
    expect(moves).toEqual([[id, all.find((n) => n.id !== id)!.id]])
    expect(all.find((n) => n.id !== id)!.files).toHaveLength(1)
    expect(a.pending).toBe(0)
  })

  it('merges changes that do not overlap', async () => {
    const { a, id } = await pair()
    server.edit(id, { body: 'other device', color: 'red' })
    a.edit(id, { title: 'renamed', pinned: true })
    await a.sync()
    expect(server.notes.size).toBe(1)
    expect(server.notes.get(id)).toMatchObject({ title: 'renamed', body: 'other device', color: 'red', pinned: true })
  })

  it('saves an edit of a note that was deleted elsewhere', async () => {
    const { a, id } = await pair()
    await server.api.deleteNote(id, 1)
    a.edit(id, { body: 'still needed' })
    await a.sync()
    expect([...server.notes.values()].filter((n) => !n.deleted).map((n) => n.body)).toEqual(['still needed'])
  })

  it('gives up a deletion when the note changed elsewhere', async () => {
    const { a, id } = await pair()
    server.edit(id, { body: 'news' })
    a.remove(id)
    await a.sync()
    expect(a.notes.get(id)).toMatchObject({ body: 'news', dirty: 0 })
  })

  it('brings back newer local notes after the server was restored', async () => {
    const { a, id } = await pair()
    const old = structuredClone(server.notes)
    a.edit(id, { body: 'newer' })
    a.create({ title: 'after the backup' })
    await new Promise((r) => setTimeout(r, 3))
    await a.sync()
    server.notes = new Map([...old].map(([k, n]) => [k, { ...n, updatedAt: 1 }]))
    server.epoch = 'e2'
    server.seq = 1
    await a.sync()
    expect(server.titles()).toEqual(['after the backup', 't'])
    expect(server.notes.get(id)!.body).toBe('newer')
    expect(a.pending).toBe(0)
  })
})

describe('attachments and labels', () => {
  it('uploads after the note, and marks a refused file without blocking', async () => {
    const a = await open()
    const { id } = a.create({ title: 'a' })
    a.attach(id, new Blob(['ok']), 'ok.txt', 'text/plain')
    const big = a.attach(id, new Blob(['x'.repeat(200)]), 'big.txt', 'text/plain')
    await a.sync()
    expect(server.notes.get(id)!.files.map((f) => f.name)).toEqual(['ok.txt'])
    expect(a.uploads.get(big.id)!.error).toBe('too_large')
    a.detach(big.id)
    a.detach(a.notes.get(id)!.files[0]!.id)
    await a.sync()
    expect(server.notes.get(id)!.files).toEqual([])
    expect(a.pending).toBe(0)
  })

  it('syncs labels both ways', async () => {
    const a = await open()
    const l = a.putLabel('práca')
    await a.sync()
    a.putLabel('robota', l.id)
    await a.sync()
    expect([...server.labels.values()].map((x) => x.name)).toEqual(['robota'])
    const b = await open(newId())
    await b.sync()
    b.removeLabel(l.id)
    await b.sync()
    await a.sync()
    expect(a.labels.size).toBe(0)
  })

  it('wipes everything on sign-out', async () => {
    const a = await open()
    a.create({ title: 'a' })
    await a.flush()
    await a.wipe()
    expect((await open()).notes.size).toBe(0)
  })
})
