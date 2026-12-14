/// <reference types="node" />
// @vitest-environment node
/**
 * Opt-in integration test against a real recording (skipped unless VTC_REAL_LOG is set):
 *   VTC_REAL_LOG=vtc_30_11_2026_ekdk.txt npx vitest run src/core/realLog.test.ts
 * The expected numbers are specific to that file (EKDK_CTR, 2026-11-30 18:01:49-20:58:01).
 */
import 'fake-indexeddb/auto'
import fs from 'node:fs'
import { IDBFactory } from 'fake-indexeddb'
import { describe, expect, it } from 'vitest'
import { parseByteChunks } from './parser'
import { getAircraftAtTime } from './playback'
import { closeStorage, deleteSession, listSessions, loadSession, saveSession } from './storage'
import { expandSession } from './trackCodec'

const file = process.env.VTC_REAL_LOG
const d = file ? describe : describe.skip

d('real recording', () => {
  it(
    'parses, plays back deterministically and persists the full session',
    async () => {
      let t0 = performance.now()
      const result = await parseByteChunks(fs.createReadStream(file!, { highWaterMark: 1 << 20 }), { id: 'real', name: 'real', importedAt: 1 })
      const parseMs = performance.now() - t0
      const dg = result.summary.diagnostics
      expect(dg.totalMessages).toBe(2_405_307)
      expect(dg.positionReports).toBe(666_437)
      expect(dg.fastReports).toBe(624_489)
      expect(dg.malformed).toBe(0)
      // pressure altitude: known for essentially every point, nothing rejected
      expect(dg.pressureAltitude!.known / (dg.pressureAltitude!.known + dg.pressureAltitude!.unknown)).toBeGreaterThan(0.99)
      expect(dg.pressureDeltaRejected).toBe(0)
      expect(result.summary.startTime).toBe(18 * 3600 + 1 * 60 + 49)
      expect(result.summary.endTime).toBe(20 * 3600 + 58 * 60 + 1)
      expect(new Set(result.tracks.map((t) => t.callsign)).size).toBe(1020)

      t0 = performance.now()
      const session = expandSession(result)
      const expandMs = performance.now() - t0
      expect(new Set(session.tracks.map((t) => t.id)).size).toBe(session.tracks.length)
      let points = 0
      for (const t of session.tracks) {
        points += t.points.length
        for (let i = 1; i < t.points.length; i++) expect(t.points[i].time).toBeGreaterThanOrEqual(t.points[i - 1].time)
      }

      // playback sweep: forward, then the same instants backwards -> identical
      const times: number[] = []
      for (let t = session.startTime; t <= session.endTime; t += 97) times.push(t + (times.length % 2 ? 0.5 : 0))
      t0 = performance.now()
      const fwd = times.map((t) => JSON.stringify(getAircraftAtTime(session, t, true, 120)))
      const playMs = performance.now() - t0
      const back = [...times].reverse().map((t) => JSON.stringify(getAircraftAtTime(session, t, true, 120)))
      expect(back.reverse()).toEqual(fwd)
      const counts = times.map((t) => getAircraftAtTime(session, t, true, 0).length)
      expect(Math.max(...counts)).toBeGreaterThan(100)
      // no trail may jump across a gap break: consecutive trail points must stay within 5 NM*gap-ish
      for (const t of times.filter((_, i) => i % 20 === 0)) {
        for (const a of getAircraftAtTime(session, t, true, 600)) {
          for (let i = 1; i < a.trail.length; i++) {
            const dLat = Math.abs(a.trail[i][0] - a.trail[i - 1][0])
            const dLon = Math.abs(a.trail[i][1] - a.trail[i - 1][1])
            expect(Math.max(dLat, dLon)).toBeLessThan(1.5) // ~90 NM; a false gap line would be far larger than 30 s of flight
          }
        }
      }

      // persistence round trip
      ;(globalThis as { indexedDB: IDBFactory }).indexedDB = new IDBFactory()
      await closeStorage()
      t0 = performance.now()
      await saveSession(session)
      const saveMs = performance.now() - t0
      t0 = performance.now()
      const loaded = await loadSession('real')
      const loadMs = performance.now() - t0
      expect(loaded).toEqual(session)
      expect((await listSessions())[0]).toMatchObject({ id: 'real', aircraftCount: session.tracks.length })
      await deleteSession('real')
      expect(await loadSession('real')).toBeUndefined()
      expect(await listSessions()).toEqual([])
      console.info(
        `[real log] tracks=${session.tracks.length} points=${points} parse=${parseMs.toFixed(0)}ms expand=${expandMs.toFixed(0)}ms ` +
          `playback(${times.length} frames, 120s trails)=${playMs.toFixed(0)}ms (${(playMs / times.length).toFixed(2)}ms/frame) ` +
          `save=${saveMs.toFixed(0)}ms load=${loadMs.toFixed(0)}ms rss=${Math.round(process.memoryUsage().rss / 1048576)}MB`,
      )
    },
    600_000,
  )
})
