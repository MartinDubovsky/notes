import { describe, expect, it } from 'vitest'
import { en, sk } from './dict'
import type { Item, Note } from './types'
import { between, clock, emptyFilter, formatRoute, linkify, masonry, matches, moveItem, parseRoute, toggleItem, toItems } from './util'

const note = (p: Partial<Note>): Note => ({
  id: 'x', title: '', body: '', kind: 'text', items: [], color: 'default', labels: [], pinned: false, archived: false,
  trashedAt: 0, position: 0, createdAt: 0, updatedAt: 0, rev: 1, seq: 1, files: [], ...p,
})
const items = (...s: string[]): Item[] => s.map((x) => ({ id: x.trim(), text: x.trim(), checked: false, indent: x.startsWith(' ') ? 1 : 0 }))
const ids = (l: Item[]) => l.map((i) => (i.indent ? ' ' : '') + i.id).join()

it('fills the shortest column', () => {
  const { boxes, height } = masonry([100, 50, 30, 20], 2, 200, 10)
  expect(boxes).toEqual([{ x: 0, y: 0 }, { x: 210, y: 0 }, { x: 210, y: 60 }, { x: 210, y: 100 }])
  expect(height).toBe(120)
  expect(masonry([], 3, 1, 1).height).toBe(0)
})

it('finds a position between neighbours or reports that there is none', () => {
  expect(between(20, 10)).toBe(15)
  expect(between(undefined, 5, 100)).toBe(100)
  expect(between(10, 10)).toBeUndefined()
  expect(between(5, undefined)).toBeLessThan(5)
})

it('searches without accents and case, all words', () => {
  const n = note({ title: 'Nákup na víkend', items: items('mlieko'), kind: 'list' })
  const f = (text: string) => matches(n, { ...emptyFilter(), text }, ['Domácnosť'], [{ name: 'účet.pdf', kind: 'file' }])
  expect(f('NAKUP mlie')).toBe(true)
  expect(f('domacnost')).toBe(true)
  expect(f('ucet')).toBe(true)
  expect(f('nakup chlieb')).toBe(false)
  expect(matches(n, { ...emptyFilter(), kind: 'image' }, [], [])).toBe(false)
})

describe('linkify', () => {
  it('finds links and leaves punctuation out', () => {
    expect(linkify('pozri https://a.sk/x?y=1, a (https://en.wikipedia.org/wiki/A_(b)).').filter((p) => p.href).map((p) => p.href)).toEqual([
      'https://a.sk/x?y=1', 'https://en.wikipedia.org/wiki/A_(b)',
    ])
  })
  it('ignores other schemes and keeps the text intact', () => {
    const s = 'javascript:alert(1) data:text/html,x <b>http</b> http://'
    expect(linkify(s)).toEqual([{ text: s }])
  })
})

it('turns text into items', () => {
  expect(toItems('- [x] mlieko\n\n  - [ ] plnotučné\n* chlieb', () => 'i').map((i) => [i.text, i.checked, i.indent])).toEqual([
    ['mlieko', true, 0], ['plnotučné', false, 1], ['chlieb', false, 0],
  ])
})

it('checks and moves an item with its children', () => {
  const l = items('a', ' a1', ' a2', 'b')
  expect(toggleItem(l, 'a').map((i) => i.checked)).toEqual([true, true, true, false])
  expect(ids(moveItem(l, 'a', null))).toBe('b,a, a1, a2')
  expect(ids(moveItem(l, 'b', 'a'))).toBe('b,a, a1, a2')
  expect(ids(moveItem(l, 'a2', 'a'))).toBe('a2,a, a1,b')
  expect(moveItem(l, 'a', 'a1')).toBe(l)
})

it('reads the routes it writes', () => {
  for (const h of ['#/', '#/archive/', '#/trash/n/abc', '#/label/l1/', '#/label/l1/n/abc', '#/settings', '#/n/abc']) expect(formatRoute(parseRoute(h))).toBe(h)
  expect(parseRoute('#/invite/tok').link).toEqual({ reset: false, token: 'tok' })
  expect(parseRoute('#/new/list').make).toBe('list')
})

it('formats time', () => {
  expect([clock(5), clock(65), clock(3700), clock(Infinity)]).toEqual(['0:05', '1:05', '1:01:40', '0:00'])
})

it('has the same placeholders in both languages', () => {
  const holes = (e: unknown) => [...new Set(JSON.stringify(e).match(/\{\w+\}/g) ?? [])].sort()
  for (const k of Object.keys(sk) as (keyof typeof sk)[]) expect([k, holes(en[k])]).toEqual([k, holes(sk[k])])
})
