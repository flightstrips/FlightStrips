/**
 * IndexedDB persistence for imported sectors and per-session prefs (stores added in DB version 2).
 * Shares the connection and StorageError semantics of src/core/storage.ts.
 */
import { SECTORS_STORE, SESSION_PREFS_STORE, StorageError, openDb, run } from '../core/storage'
import type { SectorPackage, SectorSummary, SessionPrefs } from './types'

type PrefsRecord = SessionPrefs & { sessionId: string }

export function summarizeSector(p: SectorPackage): SectorSummary {
  const { navPoints: _n, runways: _r, airspace: _a, procedures, ...rest } = p
  const airports = [...new Set(procedures.map((x) => x.airport))].sort()
  return { ...rest, procedureCount: procedures.length, airports }
}

export async function listSectors(): Promise<SectorSummary[]> {
  const db = await openDb()
  const recs = await run<SectorPackage[]>(
    db,
    [SECTORS_STORE],
    'readonly',
    (tx, set) => {
      const r = tx.objectStore(SECTORS_STORE).getAll()
      r.onsuccess = () => set(r.result as SectorPackage[])
    },
    'Could not list saved sectors',
  )
  return recs.map(summarizeSector).sort((a, b) => b.importedAt - a.importedAt || a.id.localeCompare(b.id))
}

export async function saveSector(p: SectorPackage): Promise<void> {
  if (!p.id) throw new StorageError('unknown', 'Cannot save a sector without an id.')
  const db = await openDb()
  await run<void>(
    db,
    [SECTORS_STORE],
    'readwrite',
    (tx) => {
      tx.objectStore(SECTORS_STORE).put(p)
    },
    'Could not save the sector',
  )
}

export async function loadSector(id: string): Promise<SectorPackage | undefined> {
  const db = await openDb()
  return run<SectorPackage | undefined>(
    db,
    [SECTORS_STORE],
    'readonly',
    (tx, set) => {
      const r = tx.objectStore(SECTORS_STORE).get(id)
      r.onsuccess = () => set(r.result as SectorPackage | undefined)
    },
    'Could not load the sector',
  )
}

/** Removes the sector. Session prefs that point at it are left alone (the UI treats a missing sector as "none"). */
export async function deleteSector(id: string): Promise<void> {
  const db = await openDb()
  await run<void>(
    db,
    [SECTORS_STORE],
    'readwrite',
    (tx) => {
      tx.objectStore(SECTORS_STORE).delete(id)
    },
    'Could not delete the sector',
  )
}

export async function loadSessionPrefs(sessionId: string): Promise<SessionPrefs | undefined> {
  const db = await openDb()
  const rec = await run<PrefsRecord | undefined>(
    db,
    [SESSION_PREFS_STORE],
    'readonly',
    (tx, set) => {
      const r = tx.objectStore(SESSION_PREFS_STORE).get(sessionId)
      r.onsuccess = () => set(r.result as PrefsRecord | undefined)
    },
    'Could not load session preferences',
  )
  if (!rec) return undefined
  const { sessionId: _id, ...prefs } = rec
  return prefs
}

export async function saveSessionPrefs(sessionId: string, prefs: SessionPrefs): Promise<void> {
  const db = await openDb()
  const rec: PrefsRecord = { ...prefs, sessionId }
  await run<void>(
    db,
    [SESSION_PREFS_STORE],
    'readwrite',
    (tx) => {
      tx.objectStore(SESSION_PREFS_STORE).put(rec)
    },
    'Could not save session preferences',
  )
}
