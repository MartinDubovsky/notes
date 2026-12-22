import type { Item, LocalNote, Note, Upload } from './types'

export interface Box { x: number; y: number }

/** Places cards into the shortest column, in order. */
export function masonry(heights: number[], columns: number, width: number, gap: number): { boxes: Box[]; height: number } {
  const cols = new Array<number>(Math.max(1, columns)).fill(0)
  const boxes = heights.map((h) => {
    let c = 0
    // A half pixel of tolerance keeps rounding from moving cards between columns.
    for (let i = 1; i < cols.length; i++) if (cols[i]! < cols[c]! - 0.5) c = i
    const box = { x: c * (width + gap), y: cols[c]! }
    cols[c]! += h + gap
    return box
  })
  return { boxes, height: Math.max(0, Math.max(...cols) - gap) }
}

/** The position between two neighbours in a descending order, or undefined when there is no room left. */
export function between(above: number | undefined, below: number | undefined, now = Date.now()): number | undefined {
  if (above === undefined && below === undefined) return now
  if (above === undefined) return Math.max(now, below! + 1)
  if (below === undefined) return above - 1000
  const mid = (above + below) / 2
  return above - mid > 0.01 && mid - below > 0.01 ? mid : undefined
}

export const fold = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()

export interface Filter {
  text: string
  kind: '' | 'list' | 'image' | 'audio' | 'file'
  color: string
}

export const emptyFilter = (): Filter => ({ text: '', kind: '', color: '' })
export const filtering = (f: Filter) => f.text.trim() !== '' || f.kind !== '' || f.color !== ''

/** Notes are replaced, never changed in place, so the prepared text stays right. */
const prepared = new WeakMap<Note, string>()
function haystack(n: Note): string {
  let s = prepared.get(n)
  if (s === undefined) prepared.set(n, (s = fold([n.title, n.body, ...n.items.map((i) => i.text), ...n.files.map((x) => x.name)].join('\n'))))
  return s
}

/** Every word must occur somewhere in the note. Case and accents do not matter. */
export function matches(n: Note, f: Filter, labels: string[], uploads: Pick<Upload, 'name' | 'kind'>[]): boolean {
  const files = [...n.files, ...uploads]
  if (f.color && n.color !== f.color) return false
  if (f.kind === 'list' && n.kind !== 'list') return false
  if (f.kind === 'image' && !files.some((x) => x.kind === 'image')) return false
  if (f.kind === 'audio' && !files.some((x) => x.kind === 'audio')) return false
  if (f.kind === 'file' && !files.some((x) => x.kind === 'file' || x.kind === 'video')) return false
  const words = fold(f.text).split(/\s+/).filter(Boolean)
  if (words.length === 0) return true
  const more = fold([...labels, ...uploads.map((x) => x.name)].join('\n'))
  return words.every((w) => haystack(n).includes(w) || more.includes(w))
}

export type Piece = { text: string; href?: string }

/** Splits text into plain parts and http(s) links. Nothing here ever becomes HTML. */
export function linkify(text: string): Piece[] {
  const out: Piece[] = []
  let at = 0
  for (const m of text.matchAll(/\bhttps?:\/\/[^\s<>"]+/gi)) {
    let url = m[0].replace(/[.,;:!?'*]+$/, '')
    while (url.endsWith(')') && url.split(')').length > url.split('(').length) url = url.slice(0, -1).replace(/[.,;:!?]+$/, '')
    if (!URL.canParse(url)) continue
    if (m.index > at) out.push({ text: text.slice(at, m.index) })
    out.push({ text: url, href: url })
    at = m.index + url.length
  }
  if (at < text.length) out.push({ text: text.slice(at) })
  return out
}

export const toItems = (body: string, id: () => string): Item[] => {
  const lines = body.split('\n').filter((l) => l.trim() !== '')
  return (lines.length ? lines : ['']).slice(0, 2000).map((l) => {
    const m = /^(\s*)(?:[-*•]\s+)?(?:\[([ xX])\]\s*)?(.*)$/.exec(l)!
    return { id: id(), text: m[3]!, checked: m[2]?.toLowerCase() === 'x', indent: m[1]!.length >= 2 ? 1 : 0 }
  })
}

export const toBody = (items: Item[]): string => items.map((i) => i.text).join('\n')

export const isEmpty = (n: LocalNote, files: number) =>
  !n.title.trim() && !n.body.trim() && !n.items.some((i) => i.text.trim()) && files === 0

/** An item together with the indented items under it. */
export function family(items: Item[], index: number): [start: number, end: number] {
  let end = index + 1
  if (items[index]?.indent === 0) while (items[end]?.indent === 1) end++
  return [index, end]
}

export function toggleItem(items: Item[], id: string): Item[] {
  const at = items.findIndex((i) => i.id === id)
  if (at < 0) return items
  const checked = !items[at]!.checked
  const [from, to] = family(items, at)
  return items.map((it, i) => (i >= from && i < to ? { ...it, checked } : it))
}

export function moveItem(items: Item[], id: string, before: string | null): Item[] {
  const at = items.findIndex((i) => i.id === id)
  if (at < 0) return items
  const [from, to] = family(items, at)
  const block = items.slice(from, to)
  if (before !== null && block.some((b) => b.id === before)) return items
  const rest = [...items.slice(0, from), ...items.slice(to)]
  const target = before === null ? rest.length : rest.findIndex((i) => i.id === before)
  rest.splice(target < 0 ? rest.length : target, 0, ...block)
  if (rest[0]) rest[0] = { ...rest[0], indent: 0 }
  return rest
}

export function size(bytes: number, lang: string): string {
  const units = ['B', 'kB', 'MB', 'GB', 'TB']
  let i = 0
  while (bytes >= 1000 && i < units.length - 1) {
    bytes /= 1000
    i++
  }
  return `${new Intl.NumberFormat(lang, { maximumFractionDigits: bytes < 10 && i > 0 ? 1 : 0 }).format(bytes)} ${units[i]}`
}

export function clock(seconds: number): string {
  const s = Number.isFinite(seconds) ? Math.max(0, Math.floor(seconds)) : 0
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  const two = (n: number) => String(n).padStart(2, '0')
  return h ? `${h}:${two(m)}:${two(s % 60)}` : `${m}:${two(s % 60)}`
}

export interface Route {
  view: 'notes' | 'archive' | 'trash' | 'label'
  label?: string
  note?: string
  panel?: 'settings'
  /** What a home-screen shortcut asks for. */
  make?: 'text' | 'list' | 'audio'
  link?: { reset: boolean; token: string }
}

export function parseRoute(hash: string): Route {
  const p = hash.replace(/^#\/?/, '').split('/').filter(Boolean)
  if ((p[0] === 'invite' || p[0] === 'reset') && p[1]) return { view: 'notes', link: { reset: p[0] === 'reset', token: p[1] } }
  if (p[0] === 'new') return { view: 'notes', make: p[1] === 'list' || p[1] === 'audio' ? p[1] : 'text' }
  const r: Route = { view: 'notes' }
  if (p[0] === 'archive' || p[0] === 'trash') r.view = p.shift() as 'archive' | 'trash'
  else if (p[0] === 'label' && p[1]) {
    r.view = 'label'
    r.label = p[1]
    p.splice(0, 2)
  }
  if (p[0] === 'n' && p[1]) r.note = p[1]
  if (p[0] === 'settings') r.panel = 'settings'
  return r
}

export function formatRoute(r: Route): string {
  let h = '#/'
  if (r.view === 'label') h += `label/${r.label}/`
  else if (r.view !== 'notes') h += `${r.view}/`
  if (r.note) h += `n/${r.note}`
  else if (r.panel) h += r.panel
  return h
}
