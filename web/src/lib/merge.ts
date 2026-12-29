import type { Basis, Item, Note } from './types'

const sameItems = (a: Item[], b: Item[]) =>
  a.length === b.length &&
  a.every((x, i) => {
    const y = b[i]!
    return x.id === y.id && x.text === y.text && x.checked === y.checked && x.indent === y.indent
  })

const sameList = (a: string[], b: string[]) => a.length === b.length && a.every((x, i) => x === b[i])

const sameBody = (a: Basis, b: Basis) => a.body === b.body && a.kind === b.kind && sameItems(a.items, b.items)

export const sameText = (a: Basis, b: Basis) => a.title === b.title && sameBody(a, b)

export const same = (a: Basis, b: Basis) =>
  sameText(a, b) && a.color === b.color && sameList(a.labels, b.labels) && a.pinned === b.pinned && a.archived === b.archived &&
  a.trashedAt === b.trashedAt && a.position === b.position

export const basisOf = (n: Basis): Basis => ({
  title: n.title, body: n.body, kind: n.kind, items: n.items, color: n.color, labels: n.labels,
  pinned: n.pinned, archived: n.archived, trashedAt: n.trashedAt, position: n.position,
})

/**
 * Three-way merge of a note that changed here and on the server since `basis`.
 * Settings such as colour never conflict: the local change wins. When both sides changed the same text,
 * `clash` is true and the caller keeps both versions.
 */
export function merge(basis: Basis, local: Basis, server: Note): { merged: Basis; clash: boolean } {
  const pick = <K extends keyof Basis>(k: K, equal: (a: Basis[K], b: Basis[K]) => boolean = Object.is) =>
    equal(local[k], basis[k]) ? server[k] : local[k]
  const titleClash = local.title !== basis.title && server.title !== basis.title && local.title !== server.title
  const bodyLocal = !sameBody(local, basis)
  const bodyClash = bodyLocal && !sameBody(server, basis) && !sameBody(local, server)
  const text = bodyLocal ? local : server
  return {
    clash: titleClash || bodyClash,
    merged: {
      title: pick('title'), body: text.body, kind: text.kind, items: text.items,
      color: pick('color'), labels: pick('labels', sameList), pinned: pick('pinned'), archived: pick('archived'),
      trashedAt: pick('trashedAt'), position: pick('position'),
    },
  }
}
