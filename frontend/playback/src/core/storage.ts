/**
 * IndexedDB persistence.
 *
 * Layout (database "euroscope-session-viewer", version 2):
 *   sessions     keyPath "id"                    one small record per session (SessionSummary + schema info)
 *   tracks       keyPath ["sessionId","seq"]     one compact struct-of-arrays record per aircraft track
 *   sectors      keyPath "id"                    (v2) full SectorPackage per imported sector (see src/sector/storage.ts)
 *   sessionPrefs keyPath "sessionId"             (v2) per-session sector/filter/runway-override prefs
 *   v1 -> v2 only adds the two new stores; existing sessions/tracks are untouched.
 *
 * - save/overwrite/delete each run in ONE readwrite transaction over both stores, so they are atomic:
 *   a failure (quota, abort, crash, tab closed) rolls everything back and never leaves half a session.
 * - Tracks are stored as typed arrays (float64/uint16/uint8) per track rather than one giant object
 *   graph, so structured cloning is cheap and records stay small.
 * - Errors are normalised to StorageError with a stable `code`. Quota errors keep the DOM name
 *   "QuotaExceededError" so generic detectors (UI `isQuotaError`) recognise them.
 */
import type { CompactTrack, Session, SessionSummary } from './types'
import { compactTrack, expandTrack } from './trackCodec'

export const DB_NAME = 'euroscope-session-viewer'
export const DB_VERSION = 2
/** Layout version of the records themselves (independent of the IDB version number). */
export const RECORD_SCHEMA = 2
const SESSIONS = 'sessions'
const TRACKS = 'tracks'
export const SECTORS_STORE = 'sectors'
export const SESSION_PREFS_STORE = 'sessionPrefs'

export type StorageErrorCode = 'unavailable' | 'quota' | 'version' | 'blocked' | 'corrupt' | 'aborted' | 'unknown'

export class StorageError extends Error {
  readonly code: StorageErrorCode
  constructor(code: StorageErrorCode, message: string, cause?: unknown) {
    super(message, cause === undefined ? undefined : { cause })
    this.code = code
    // Let name-based detectors (isQuotaError) recognise quota failures.
    this.name = code === 'quota' ? 'QuotaExceededError' : 'StorageError'
  }
}

interface SessionRecord extends SessionSummary {
  schema: number
  trackCount: number
}

type TrackRecord = CompactTrack & { sessionId: string; seq: number }

export function toStorageError(err: unknown, context = 'Browser storage failed'): StorageError {
  if (err instanceof StorageError) return err
  const e = (err ?? {}) as { name?: string; code?: number; message?: string }
  const msg = typeof e.message === 'string' ? e.message : ''
  if (e.name === 'QuotaExceededError' || e.name === 'NS_ERROR_DOM_QUOTA_REACHED' || e.code === 22 || e.code === 1014 || /quota/i.test(msg)) {
    return new StorageError('quota', `${context}: the browser storage quota is full. Delete some saved sessions and try again.`, err)
  }
  if (e.name === 'VersionError') {
    return new StorageError(
      'version',
      `${context}: the saved database was created by a newer version of this app. Update the app or clear site data.`,
      err,
    )
  }
  if (e.name === 'InvalidStateError' || e.name === 'SecurityError' || e.name === 'UnknownError') {
    return new StorageError('unavailable', `${context}: browser storage is unavailable (private mode or blocked site data?).`, err)
  }
  if (e.name === 'AbortError') {
    return new StorageError('aborted', `${context}: the storage operation was aborted.`, err)
  }
  return new StorageError('unknown', `${context}${msg ? `: ${msg}` : '.'}`, err)
}

// ---------------------------------------------------------------------------------------------
// connection
// ---------------------------------------------------------------------------------------------

let dbPromise: Promise<IDBDatabase> | null = null

export function isStorageSupported(): boolean {
  return typeof indexedDB !== 'undefined' && indexedDB !== null
}

/** Shared connection (also used by src/sector/storage.ts). */
export function openDb(): Promise<IDBDatabase> {
  if (dbPromise) return dbPromise
  if (!isStorageSupported()) {
    return Promise.reject(new StorageError('unavailable', 'IndexedDB is not available in this browser.'))
  }
  const p = new Promise<IDBDatabase>((resolve, reject) => {
    let settled = false
    let req: IDBOpenDBRequest
    try {
      req = indexedDB.open(DB_NAME, DB_VERSION)
    } catch (err) {
      reject(toStorageError(err, 'Could not open the session database'))
      return
    }
    req.onupgradeneeded = () => {
      const db = req.result
      if (!db.objectStoreNames.contains(SESSIONS)) db.createObjectStore(SESSIONS, { keyPath: 'id' })
      if (!db.objectStoreNames.contains(TRACKS)) db.createObjectStore(TRACKS, { keyPath: ['sessionId', 'seq'] })
      if (!db.objectStoreNames.contains(SECTORS_STORE)) db.createObjectStore(SECTORS_STORE, { keyPath: 'id' })
      if (!db.objectStoreNames.contains(SESSION_PREFS_STORE)) db.createObjectStore(SESSION_PREFS_STORE, { keyPath: 'sessionId' })
    }
    req.onsuccess = () => {
      const db = req.result
      if (settled) {
        db.close() // we already gave up (blocked); do not leak the connection
        return
      }
      settled = true
      db.onversionchange = () => {
        db.close()
        if (dbPromise === p) dbPromise = null
      }
      db.onclose = () => {
        if (dbPromise === p) dbPromise = null
      }
      resolve(db)
    }
    req.onerror = () => {
      if (settled) return
      settled = true
      reject(toStorageError(req.error, 'Could not open the session database'))
    }
    req.onblocked = () => {
      if (settled) return
      settled = true
      reject(new StorageError('blocked', 'The session database is blocked by another open tab. Close other tabs of this app and retry.'))
    }
  })
  dbPromise = p
  p.catch(() => {
    if (dbPromise === p) dbPromise = null // allow retry after failure
  })
  return p
}

/** Close the cached connection (tests, or before deleting the database). */
export async function closeStorage(): Promise<void> {
  const p = dbPromise
  dbPromise = null
  if (!p) return
  try {
    ;(await p).close()
  } catch {
    /* never opened */
  }
}

/** Promise wrapper around one IndexedDB transaction (also used by src/sector/storage.ts). */
export function run<T>(
  db: IDBDatabase,
  stores: string[],
  mode: IDBTransactionMode,
  body: (tx: IDBTransaction, setResult: (v: T) => void) => void,
  context: string,
): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    let result: T
    let tx: IDBTransaction
    try {
      tx = db.transaction(stores, mode)
    } catch (err) {
      reject(toStorageError(err, context))
      return
    }
    tx.oncomplete = () => resolve(result)
    tx.onabort = () => reject(toStorageError(tx.error ?? { name: 'AbortError' }, context))
    try {
      body(tx, (v) => {
        result = v
      })
    } catch (err) {
      try {
        tx.abort()
      } catch {
        /* already finished */
      }
      reject(toStorageError(err, context))
    }
  })
}

function trackRange(id: string): IDBKeyRange {
  return IDBKeyRange.bound([id, -Infinity], [id, Infinity])
}

function summaryOf(rec: SessionRecord): SessionSummary {
  const { schema: _schema, trackCount: _trackCount, ...summary } = rec
  return summary
}

// ---------------------------------------------------------------------------------------------
// public API
// ---------------------------------------------------------------------------------------------

export async function listSessions(): Promise<SessionSummary[]> {
  const db = await openDb()
  const recs = await run<SessionRecord[]>(
    db,
    [SESSIONS],
    'readonly',
    (tx, set) => {
      const r = tx.objectStore(SESSIONS).getAll()
      r.onsuccess = () => set(r.result as SessionRecord[])
    },
    'Could not list saved sessions',
  )
  return recs
    .filter((r) => r.schema <= RECORD_SCHEMA)
    .map((r) => {
      // Hold/cleared-level events stay on the record (loadSession returns them) but are not part of the listing payload.
      const { holdEvents: _h, clearedLevels: _c, controllerPresence: _a, trackingEvents: _t, assignments: _s, ...summary } = summaryOf(r)
      return summary
    })
    .sort((a, b) => b.importedAt - a.importedAt || a.id.localeCompare(b.id))
}

/** Atomically (re)writes the session and all its tracks. On any failure nothing changes. */
export async function saveSession(session: Session): Promise<void> {
  if (!session.id) throw new StorageError('unknown', 'Cannot save a session without an id.')
  const compact = session.tracks.map(compactTrack)
  const { tracks: _tracks, ...summary } = session
  const record: SessionRecord = { ...summary, schema: RECORD_SCHEMA, trackCount: compact.length }
  const db = await openDb()
  await run<void>(
    db,
    [SESSIONS, TRACKS],
    'readwrite',
    (tx) => {
      const sessions = tx.objectStore(SESSIONS)
      const tracks = tx.objectStore(TRACKS)
      tracks.delete(trackRange(session.id)) // overwrite: drop stale tracks in the same transaction
      sessions.put(record)
      for (let seq = 0; seq < compact.length; seq++) {
        const rec: TrackRecord = { ...compact[seq], sessionId: session.id, seq }
        tracks.put(rec)
      }
    },
    'Could not save the session',
  )
}

export async function loadSession(id: string): Promise<Session | undefined> {
  const db = await openDb()
  const loaded = await run<{ rec: SessionRecord | undefined; tracks: TrackRecord[] }>(
    db,
    [SESSIONS, TRACKS],
    'readonly',
    (tx, set) => {
      const out: { rec: SessionRecord | undefined; tracks: TrackRecord[] } = { rec: undefined, tracks: [] }
      const r1 = tx.objectStore(SESSIONS).get(id)
      r1.onsuccess = () => {
        out.rec = r1.result as SessionRecord | undefined
        if (!out.rec) {
          set(out)
          return
        }
        const r2 = tx.objectStore(TRACKS).getAll(trackRange(id))
        r2.onsuccess = () => {
          out.tracks = r2.result as TrackRecord[]
          set(out)
        }
      }
    },
    'Could not load the session',
  )
  const { rec, tracks } = loaded
  if (!rec) return undefined
  if (rec.schema > RECORD_SCHEMA) {
    throw new StorageError('version', 'This session was saved by a newer version of the app and cannot be opened.')
  }
  if (tracks.length !== rec.trackCount) {
    throw new StorageError('corrupt', `Saved session is incomplete (${tracks.length} of ${rec.trackCount} tracks). Delete it and re-import.`)
  }
  const expanded = tracks.map((t, i) => {
    if (t.seq !== i || !validCompact(t)) {
      throw new StorageError('corrupt', `Saved session track ${i} is damaged. Delete it and re-import.`)
    }
    return expandTrack(t)
  })
  return { ...summaryOf(rec), tracks: expanded }
}

function validCompact(t: CompactTrack): boolean {
  const n = t.count
  return (
    Number.isInteger(n) &&
    n >= 0 &&
    t.time?.length === n &&
    t.lat?.length === n &&
    t.lon?.length === n &&
    t.altitude?.length === n &&
    (t.pressureAltitude === undefined || t.pressureAltitude.length === n) &&
    t.speed?.length === n &&
    t.heading?.length === n &&
    t.squawk?.length === n &&
    t.flags?.length === n
  )
}

/** Atomically removes the session and all its tracks. Resolves even if it did not exist. */
export async function deleteSession(id: string): Promise<void> {
  const db = await openDb()
  await run<void>(
    db,
    [SESSIONS, TRACKS, SESSION_PREFS_STORE],
    'readwrite',
    (tx) => {
      tx.objectStore(TRACKS).delete(trackRange(id))
      tx.objectStore(SESSIONS).delete(id)
      tx.objectStore(SESSION_PREFS_STORE).delete(id)
    },
    'Could not delete the session',
  )
}
