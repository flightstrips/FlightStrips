// @vitest-environment node
import 'fake-indexeddb/auto'
import { IDBFactory } from 'fake-indexeddb'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { DB_NAME, closeStorage, deleteSession, listSessions, loadSession, saveSession } from '../core/storage'
import { compactTrack } from '../core/trackCodec'
import { deleteSector, listSectors, loadSector, loadSessionPrefs, saveSector, saveSessionPrefs } from './storage'
import { makeSector, makeSession, makeTrack, plainPoints } from './testFixtures'
import { emptyFilter } from './filter'

beforeEach(async () => {
  await closeStorage()
  ;(globalThis as { indexedDB: IDBFactory }).indexedDB = new IDBFactory()
})
afterEach(async () => {
  await closeStorage()
})

/** Writes a database exactly as the v1 app did (two stores, version 1) so the upgrade path is real. */
async function seedV1(): Promise<void> {
  const session = makeSession([
    makeTrack('A#1', 'A', plainPoints(100), { departure: 'EKCH', destination: 'ESSA', route: 'X Y' }),
    makeTrack('B#1', 'B', plainPoints(200)),
  ])
  const { tracks, ...summary } = { ...session, id: 'old', name: 'Old session' }
  const compact = tracks.map(compactTrack)
  await new Promise<void>((resolve, reject) => {
    const req = indexedDB.open(DB_NAME, 1)
    req.onupgradeneeded = () => {
      req.result.createObjectStore('sessions', { keyPath: 'id' })
      req.result.createObjectStore('tracks', { keyPath: ['sessionId', 'seq'] })
    }
    req.onerror = () => reject(req.error)
    req.onsuccess = () => {
      const db = req.result
      const tx = db.transaction(['sessions', 'tracks'], 'readwrite')
      tx.objectStore('sessions').put({ ...summary, schema: 1, trackCount: compact.length })
      compact.forEach((c, seq) => tx.objectStore('tracks').put({ ...c, sessionId: 'old', seq }))
      tx.oncomplete = () => {
        db.close()
        resolve()
      }
      tx.onerror = () => reject(tx.error)
    }
  })
}

describe('database v1 -> v2 upgrade', () => {
  it('keeps existing sessions and adds the sector stores', async () => {
    await seedV1()
    const list = await listSessions()
    expect(list.map((s) => s.id)).toEqual(['old'])
    const loaded = await loadSession('old')
    expect(loaded?.tracks).toHaveLength(2)
    expect(loaded?.tracks[0].flightPlan).toMatchObject({ route: 'X Y' })

    expect(await listSectors()).toEqual([])
    await saveSector(makeSector())
    expect((await listSectors())).toHaveLength(1)

    const db = await new Promise<IDBDatabase>((res) => {
      const r = indexedDB.open(DB_NAME)
      r.onsuccess = () => res(r.result)
    })
    expect(db.version).toBe(2)
    expect([...db.objectStoreNames].sort()).toEqual(['sectors', 'sessionPrefs', 'sessions', 'tracks'])
    db.close()
  })
})

describe('sectors', () => {
  it('round-trips the full package and lists summaries without the heavy arrays', async () => {
    const pkg = makeSector()
    await saveSector(pkg)
    expect(await loadSector(pkg.id)).toEqual(pkg)
    const [s] = await listSectors()
    expect(s).toMatchObject({ id: pkg.id, name: pkg.name, procedureCount: pkg.procedures.length, airports: ['EKXX'] })
    expect('procedures' in s).toBe(false)
    expect('navPoints' in s).toBe(false)
    expect(await loadSector('nope')).toBeUndefined()
  })

  it('overwrites on re-save and deletes', async () => {
    const pkg = makeSector()
    await saveSector(pkg)
    await saveSector({ ...pkg, importedAt: 99 })
    expect(await listSectors()).toHaveLength(1)
    expect((await listSectors())[0].importedAt).toBe(99)
    await deleteSector(pkg.id)
    expect(await listSectors()).toEqual([])
    await deleteSector(pkg.id) // idempotent
  })
})

describe('session prefs', () => {
  it('saves, loads and is removed together with the session', async () => {
    const session = makeSession([makeTrack('A#1', 'A', plainPoints(100))])
    await saveSession(session)
    expect(await loadSessionPrefs(session.id)).toBeUndefined()
    const prefs = {
      sectorId: 'sector-1',
      filter: { ...emptyFilter(), departures: ['EKCH'], mode: 'dim' as const },
      runwayOverrides: [{ airport: 'EKCH', runway: '22R', departure: true }],
      sort: { key: 'sid' as const, dir: 'desc' as const },
    }
    await saveSessionPrefs(session.id, prefs)
    expect(await loadSessionPrefs(session.id)).toEqual(prefs)
    await saveSessionPrefs(session.id, { sectorId: '' })
    expect(await loadSessionPrefs(session.id)).toEqual({ sectorId: '' })
    await deleteSession(session.id)
    expect(await loadSessionPrefs(session.id)).toBeUndefined()
  })

  it('works for a session id that has no saved session (prefs are independent records)', async () => {
    await saveSessionPrefs('ghost', { sectorId: 'x' })
    expect(await loadSessionPrefs('ghost')).toEqual({ sectorId: 'x' })
  })

  it.each([null, undefined])('preserves an explicit Whole session override (%s)', async (separationScope) => {
    await saveSessionPrefs('scope', { sectorId: 'x', separationScope })
    const loaded = await loadSessionPrefs('scope')
    expect(loaded).toEqual({ sectorId: 'x', separationScope })
    expect(Object.hasOwn(loaded!, 'separationScope')).toBe(true)
  })
})
