// @vitest-environment node
import 'fake-indexeddb/auto'
import { IDBFactory, IDBObjectStore } from 'fake-indexeddb'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  DB_NAME,
  StorageError,
  closeStorage,
  deleteSession,
  listSessions,
  loadSession,
  saveSession,
  toStorageError,
} from './storage'
import type { AircraftTrack, Session } from './types'

function makeSession(id: string, tracks = 3, importedAt = 1000): Session {
  const list: AircraftTrack[] = Array.from({ length: tracks }, (_, i) => ({
    id: `CS${i}#1`,
    callsign: `CS${i}`,
    points: [
      { time: 100 + i, lat: 55 + i * 0.1, lon: 12.123456789, altitude: 18.58, speed: 0, heading: 349.453125, squawk: '0033', source: 'fast' as const },
      { time: 200 + i, lat: 56, lon: 13, altitude: 5000, speed: 250.5, heading: 90, source: 'standard' as const, breakBefore: true },
    ],
    flightPlan: { destination: 'EKCH', route: 'A B C' },
    flightPlans: [{ time: 100, message: 'FP' as const, destination: 'EKCH', route: 'A B C' }],
    ...(i % 2 ? { endTime: 250 } : {}),
  }))
  return {
    id,
    name: `Session ${id}`,
    importedAt,
    startTime: 64909,
    endTime: 75481,
    aircraftCount: list.length,
    reportCount: 123,
    tracks: list,
    diagnostics: { totalMessages: 10, positionReports: 5, fastReports: 4, malformed: 1, unsupported: 0, warnings: ['w'] },
  }
}

const rawCount = (store: 'sessions' | 'tracks'): Promise<number> =>
  new Promise((resolve, reject) => {
    const open = indexedDB.open(DB_NAME)
    open.onerror = () => reject(open.error)
    open.onsuccess = () => {
      const db = open.result
      const r = db.transaction(store).objectStore(store).count()
      r.onsuccess = () => {
        db.close()
        resolve(r.result)
      }
    }
  })

beforeEach(async () => {
  await closeStorage()
  ;(globalThis as { indexedDB: IDBFactory }).indexedDB = new IDBFactory()
})
afterEach(async () => {
  vi.restoreAllMocks()
  await closeStorage()
})

describe('sessions in IndexedDB', () => {
  it('round-trips a session exactly (compact per-track records)', async () => {
    const s = makeSession('a')
    s.recorderCallsigns = ['EKDK_CTR']
    s.controllerPresence = [{ callsign: 'EKDK_CTR', frequencyKHz: 136555, from: s.startTime, to: s.endTime }]
    await saveSession(s)
    expect(await loadSession('a')).toEqual(s)
    expect(await rawCount('sessions')).toBe(1)
    expect(await rawCount('tracks')).toBe(3) // one record per track, not one blob
  })

  it('lists summaries without tracks, newest import first', async () => {
    await saveSession(makeSession('old', 1, 1000))
    await saveSession(makeSession('new', 2, 5000))
    const list = await listSessions()
    expect(list.map((x) => x.id)).toEqual(['new', 'old'])
    expect(list[0]).not.toHaveProperty('tracks')
    expect(list[0]).not.toHaveProperty('schema')
    expect(list[0]).toMatchObject({ name: 'Session new', aircraftCount: 2, reportCount: 123, startTime: 64909 })
  })

  it('returns undefined for unknown ids and an empty list on a fresh database', async () => {
    expect(await listSessions()).toEqual([])
    expect(await loadSession('nope')).toBeUndefined()
  })

  it('overwrites a session atomically without leaving stale tracks', async () => {
    await saveSession(makeSession('a', 5))
    await saveSession(makeSession('b', 2))
    await saveSession(makeSession('a', 2))
    expect((await loadSession('a'))?.tracks).toHaveLength(2)
    expect(await rawCount('tracks')).toBe(4)
  })

  it('does not confuse sessions whose ids share a prefix', async () => {
    await saveSession(makeSession('s1', 2))
    await saveSession(makeSession('s10', 3))
    await deleteSession('s1')
    expect(await loadSession('s1')).toBeUndefined()
    expect((await loadSession('s10'))?.tracks).toHaveLength(3)
  })

  it('deletes the session and every track in one transaction; deleting a missing id is a no-op', async () => {
    await saveSession(makeSession('a', 4))
    await saveSession(makeSession('b', 2))
    await deleteSession('a')
    await deleteSession('missing')
    expect(await loadSession('a')).toBeUndefined()
    expect((await listSessions()).map((x) => x.id)).toEqual(['b'])
    expect(await rawCount('tracks')).toBe(2)
  })
})

describe('failure handling', () => {
  it('rolls back the whole save when a write fails midway (previous version intact)', async () => {
    const v1 = makeSession('a', 3)
    await saveSession(v1)
    const poisoned = makeSession('a', 4)
    ;(poisoned.tracks[3].flightPlan as unknown as Record<string, unknown>).bad = () => 1 // not structured-cloneable
    await expect(saveSession(poisoned)).rejects.toBeInstanceOf(StorageError)
    expect(await loadSession('a')).toEqual(v1)
    expect(await rawCount('tracks')).toBe(3)
  })

  it('maps quota failures during a write to a QuotaExceededError-named StorageError and leaves nothing behind', async () => {
    let calls = 0
    const real = IDBObjectStore.prototype.put
    vi.spyOn(IDBObjectStore.prototype, 'put').mockImplementation(function (this: unknown, ...args: Parameters<typeof real>) {
      if (++calls === 3) throw new DOMException('The quota has been exceeded.', 'QuotaExceededError')
      return real.apply(this as IDBObjectStore, args)
    })
    const err = await saveSession(makeSession('q', 5)).catch((e) => e)
    expect(err).toBeInstanceOf(StorageError)
    expect(err.code).toBe('quota')
    expect(err.name).toBe('QuotaExceededError')
    expect(err.message).toMatch(/quota/i)
    vi.restoreAllMocks()
    expect(await listSessions()).toEqual([])
    expect(await rawCount('tracks')).toBe(0)
  })

  it('normalises error kinds', () => {
    expect(toStorageError(new DOMException('x', 'QuotaExceededError')).code).toBe('quota')
    expect(toStorageError({ name: 'NS_ERROR_DOM_QUOTA_REACHED' }).code).toBe('quota')
    expect(toStorageError({ code: 22 }).code).toBe('quota')
    expect(toStorageError(new DOMException('x', 'VersionError')).code).toBe('version')
    expect(toStorageError(new DOMException('x', 'InvalidStateError')).code).toBe('unavailable')
    expect(toStorageError(new DOMException('x', 'SecurityError')).code).toBe('unavailable')
    expect(toStorageError(new DOMException('x', 'AbortError')).code).toBe('aborted')
    expect(toStorageError(new Error('boom')).code).toBe('unknown')
    const already = new StorageError('corrupt', 'c')
    expect(toStorageError(already)).toBe(already)
  })

  it('reports a database created by a newer app version as a version error, and recovers when it is gone', async () => {
    await new Promise<void>((resolve, reject) => {
      const r = indexedDB.open(DB_NAME, 99)
      r.onupgradeneeded = () => r.result.createObjectStore('whatever')
      r.onsuccess = () => {
        r.result.close()
        resolve()
      }
      r.onerror = () => reject(r.error)
    })
    const err = await listSessions().catch((e) => e)
    expect(err).toBeInstanceOf(StorageError)
    expect(err.code).toBe('version')
    // a failed open must not be cached forever
    await new Promise<void>((resolve) => {
      const d = indexedDB.deleteDatabase(DB_NAME)
      d.onsuccess = () => resolve()
    })
    expect(await listSessions()).toEqual([])
  })

  it('reports unavailable storage cleanly', async () => {
    delete (globalThis as { indexedDB?: unknown }).indexedDB
    await expect(listSessions()).rejects.toMatchObject({ code: 'unavailable' })
    await expect(saveSession(makeSession('a'))).rejects.toMatchObject({ code: 'unavailable' })
  })

  it('detects an incomplete or damaged saved session instead of returning partial data', async () => {
    await saveSession(makeSession('a', 3))
    // remove one track record behind the app's back
    await new Promise<void>((resolve, reject) => {
      const open = indexedDB.open(DB_NAME)
      open.onsuccess = () => {
        const db = open.result
        const tx = db.transaction('tracks', 'readwrite')
        tx.objectStore('tracks').delete(['a', 1])
        tx.oncomplete = () => {
          db.close()
          resolve()
        }
        tx.onerror = () => reject(tx.error)
      }
    })
    await closeStorage()
    await expect(loadSession('a')).rejects.toMatchObject({ code: 'corrupt' })
  })

  it('rejects saving a session without an id', async () => {
    await expect(saveSession({ ...makeSession('a'), id: '' })).rejects.toBeInstanceOf(StorageError)
  })
})

describe('pressure altitude storage', () => {
  it('round-trips pressure altitude and unknown points', async () => {
    const s = makeSession('p', 1)
    s.tracks[0].points[0].pressureAltitude = 35998.5
    s.diagnostics.pressureAltitude = { known: 1, unknown: 1 }
    await saveSession(s)
    const back = (await loadSession('p'))!
    expect(back).toEqual(s)
    expect(back.tracks[0].points[1].pressureAltitude).toBeUndefined()
  })

  it('still loads a schema-1 record that has no pressureAltitude array', async () => {
    await saveSession(makeSession('old', 1))
    await new Promise<void>((resolve, reject) => {
      const open = indexedDB.open(DB_NAME)
      open.onerror = () => reject(open.error)
      open.onsuccess = () => {
        const db = open.result
        const tx = db.transaction(['sessions', 'tracks'], 'readwrite')
        const sessions = tx.objectStore('sessions')
        const g = sessions.get('old')
        g.onsuccess = () => sessions.put({ ...g.result, schema: 1 })
        const tracks = tx.objectStore('tracks')
        const all = tracks.getAll()
        all.onsuccess = () => {
          for (const rec of all.result) {
            delete rec.pressureAltitude
            tracks.put(rec)
          }
        }
        tx.oncomplete = () => {
          db.close()
          resolve()
        }
        tx.onerror = () => reject(tx.error)
      }
    })
    const loaded = (await loadSession('old'))!
    expect(loaded.tracks[0].points).toHaveLength(2)
    expect(loaded.tracks[0].points.every((p) => !('pressureAltitude' in p))).toBe(true)
    expect(loaded.diagnostics.pressureAltitude).toBeUndefined() // UI: "Re-import for flight levels"
    expect((await listSessions()).map((x) => x.id)).toEqual(['old'])
  })
})
