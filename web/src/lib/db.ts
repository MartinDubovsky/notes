/** A thin promise layer over IndexedDB. Each account has its own database, so data never mixes. */
const STORES = ['notes', 'labels', 'uploads', 'drops', 'meta'] as const
export type StoreName = (typeof STORES)[number]

const done = (tx: IDBTransaction) =>
  new Promise<void>((resolve, reject) => {
    tx.oncomplete = () => resolve()
    tx.onabort = tx.onerror = () => reject(tx.error ?? new Error('storage'))
  })

const result = <T>(req: IDBRequest<T>) =>
  new Promise<T>((resolve, reject) => {
    req.onsuccess = () => resolve(req.result)
    req.onerror = () => reject(req.error)
  })

export const dbName = (userId: string) => `notes-${userId}`

export class Database {
  private constructor(private readonly db: IDBDatabase) {}

  static async open(userId: string): Promise<Database> {
    const req = indexedDB.open(dbName(userId), 1)
    req.onupgradeneeded = () => {
      for (const s of STORES) req.result.createObjectStore(s, s === 'meta' ? undefined : { keyPath: 'id' })
    }
    const db = await result(req)
    db.onversionchange = () => db.close() // another tab deletes the database on sign-out
    return new Database(db)
  }

  static delete(userId: string): Promise<unknown> {
    return result(indexedDB.deleteDatabase(dbName(userId)))
  }

  all<T>(store: StoreName): Promise<T[]> {
    return result(this.db.transaction(store).objectStore(store).getAll()) as Promise<T[]>
  }

  get<T>(store: StoreName, key: string): Promise<T | undefined> {
    return result(this.db.transaction(store).objectStore(store).get(key)) as Promise<T | undefined>
  }

  /** Applies all writes or none of them. */
  write(ops: { store: StoreName; key: string; value?: unknown }[]): Promise<void> {
    if (ops.length === 0) return Promise.resolve()
    const tx = this.db.transaction([...new Set(ops.map((o) => o.store))], 'readwrite', { durability: 'strict' })
    for (const { store, key, value } of ops) {
      const s = tx.objectStore(store)
      if (value === undefined) s.delete(key)
      else if (store === 'meta') s.put(value, key)
      else s.put(value)
    }
    return done(tx)
  }

  close() {
    this.db.close()
  }
}
