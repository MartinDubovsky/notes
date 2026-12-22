import type { Changes, Label, Note, Upload, User } from './types'

export class ApiError extends Error {
  constructor(
    /** 0 means that the server could not be reached. */
    readonly status: number,
    readonly code: string,
    readonly body: Record<string, unknown> = {},
  ) {
    super(code)
  }
  get offline() {
    return this.status === 0
  }
}

async function failure(status: number, text: string): Promise<ApiError> {
  try {
    const body = JSON.parse(text)
    return new ApiError(status, String(body.error ?? 'internal'), body)
  } catch {
    // A proxy in front of a stopped server answers in its own words.
    return new ApiError(status === 502 || status === 503 || status === 504 ? 0 : status, 'internal')
  }
}

export async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response
  try {
    res = await fetch(path, {
      method,
      credentials: 'same-origin',
      ...(body === undefined ? {} : { body: JSON.stringify(body), headers: { 'Content-Type': 'application/json' } }),
    })
  } catch {
    throw new ApiError(0, 'offline')
  }
  if (!res.ok) throw await failure(res.status, await res.text())
  return (await res.json()) as T
}

/** Sends one file as the request body and reports progress from 0 to 1. */
export function send<T>(path: string, blob: Blob, mime: string, progress?: (part: number) => void): Promise<T> {
  return new Promise((resolve, reject) => {
    const x = new XMLHttpRequest()
    x.open('POST', path)
    if (mime) x.setRequestHeader('Content-Type', mime)
    x.upload.onprogress = (e) => e.lengthComputable && progress?.(e.loaded / e.total)
    x.onerror = x.onabort = () => reject(new ApiError(0, 'offline'))
    x.onload = async () => {
      if (x.status >= 200 && x.status < 300) resolve(JSON.parse(x.responseText) as T)
      else reject(await failure(x.status, x.responseText))
    }
    x.send(blob)
  })
}

export interface Status {
  setup: boolean
  maxUpload: number
  maxImport: number
  quota?: number
  user?: User
}

/** What the sync engine needs from the server. Tests put a fake one here. */
export interface SyncApi {
  changes(since: number): Promise<Changes>
  putNote(note: Note, base: number): Promise<Note>
  deleteNote(id: string, base: number): Promise<Note>
  putLabel(id: string, name: string): Promise<Label>
  deleteLabel(id: string): Promise<Label>
  upload(up: Upload, progress: (part: number) => void): Promise<Note>
  deleteFile(id: string): Promise<Note>
}

export const syncApi: SyncApi = {
  changes: (since) => call('GET', `/api/sync?since=${since}`),
  putNote: (n, base) =>
    call('PUT', `/api/notes/${n.id}`, {
      base,
      note: {
        title: n.title, body: n.body, kind: n.kind, items: n.items, color: n.color, labels: n.labels, pinned: n.pinned,
        archived: n.archived, trashedAt: n.trashedAt, position: n.position, createdAt: n.createdAt, updatedAt: n.updatedAt,
      },
    }),
  deleteNote: (id, base) => call('DELETE', `/api/notes/${id}?base=${base}`),
  putLabel: (id, name) => call('PUT', `/api/labels/${id}`, { name }),
  deleteLabel: (id) => call('DELETE', `/api/labels/${id}`),
  upload: (up, progress) => send(`/api/notes/${up.noteId}/files/${up.id}?name=${encodeURIComponent(up.name)}`, up.blob, up.mime, progress),
  deleteFile: (id) => call('DELETE', `/api/files/${id}`),
}
