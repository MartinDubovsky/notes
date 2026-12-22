export interface Item {
  id: string
  text: string
  checked: boolean
  indent: number
}

export type FileKind = 'image' | 'audio' | 'video' | 'file'

export interface FileInfo {
  id: string
  noteId: string
  name: string
  mime: string
  kind: FileKind
  size: number
  width: number
  height: number
  thumb: boolean
  createdAt: number
}

export const COLORS = ['default', 'red', 'orange', 'yellow', 'green', 'teal', 'blue', 'purple', 'pink', 'brown', 'gray'] as const
export type Color = (typeof COLORS)[number]

export interface Note {
  id: string
  title: string
  body: string
  kind: 'text' | 'list'
  items: Item[]
  color: Color
  labels: string[]
  pinned: boolean
  archived: boolean
  trashedAt: number
  position: number
  createdAt: number
  updatedAt: number
  rev: number
  seq: number
  deleted?: boolean
  files: FileInfo[]
}

/** The fields a person edits, as the server last confirmed them. */
export type Basis = Pick<Note, 'title' | 'body' | 'kind' | 'items' | 'color' | 'labels' | 'pinned' | 'archived' | 'trashedAt' | 'position'>

export const CLEAN = 0
export const CHANGED = 1
export const REMOVED = 2
export type Dirty = typeof CLEAN | typeof CHANGED | typeof REMOVED

export interface LocalNote extends Note {
  dirty: Dirty
  /** Grows with each local edit, which shows whether something changed while a request was on its way. */
  ver: number
  basis: Basis | null
  /** The server refused this note, for example because it is too long. */
  failed?: string
}

export interface Label {
  id: string
  name: string
  seq: number
  deleted?: boolean
}

export interface LocalLabel extends Label {
  dirty: Dirty
}

/** An attachment that waits for its upload. */
export interface Upload {
  id: string
  noteId: string
  name: string
  mime: string
  kind: FileKind
  size: number
  createdAt: number
  blob: Blob
  error?: string
}

export interface Changes {
  epoch: string
  seq: number
  more: boolean
  notes: Note[]
  labels: Label[]
}

export interface User {
  id: string
  username: string
  admin: boolean
  disabled: boolean
  totp: boolean
  createdAt: number
  usage: number
}
