// @vitest-environment node
import 'fake-indexeddb/auto'
import { IDBFactory } from 'fake-indexeddb'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { parseRecordingText } from './parser'
import { expandSession } from './trackCodec'
import { closeStorage, listSessions, loadSession, saveSession } from './storage'
import type { Session } from './types'

const H = (t: string) => `[${t} >>>> EKXX_CTR]`
const hdgWord = (deg: number) => Math.round((deg * 1024) / 360) << 2
const std = (cs: string, lat = 55, lon = 12, alt = 8000) => `@N:${cs}:7000:1:${lat}:${lon}:${alt}:250:${hdgWord(90)}:-401`
const sc = (by: string, cs: string, text: string) => `$CQ${by}:@94835:SC:${cs}:${text}`
const taCq = (by: string, cs: string, v: number | string) => `$CQ${by}:@94835:TA:${cs}:${v}`
const taPc = (from: string, cs: string, v: number | string) => `#PC${from}:EKXX_CTR:CCP:TA:${cs}:${v}`
function log(...entries: [string, ...string[]][]): string {
  return entries.map(([t, ...lines]) => [H(t), ...lines, ''].join('\n')).join('\n')
}
const sessionOf = (text: string): Session => expandSession(parseRecordingText(text, { id: 't', name: 't', importedAt: 1 }))
const BASE = 18 * 3600

describe('hold scratchpad parsing', () => {
  it('parses HOLD / HOLD_EAT / XHOLD, dedupes consecutive relays and ignores other scratchpads', () => {
    const s = sessionOf(
      log(
        ['18:00:00', std('SAS1')],
        ['18:00:10', sc('ENGM_APP', 'SAS1', '/HOLD/ROSBI/')],
        ['18:00:11', sc('EKDK_CTR', 'SAS1', '/HOLD/ROSBI/')], // relay: dropped
        ['18:00:12', sc('EKDK_CTR', 'SAS1', '/HOLD_EAT/1827/')],
        ['18:00:12', sc('ENGM_APP', 'SAS1', '/HOLD_EAT/1827/')], // relay: dropped
        ['18:00:13', sc('ENGM_APP', 'SAS1', 'GRP/S/H101')], // not a hold
        ['18:00:13', sc('ENGM_APP', 'SAS1', '/H1')], // not a hold
        ['18:00:13', sc('ENGM_APP', 'SAS1', '.HOLD LEGSA, LOW, LAND')], // free text, not a hold
        ['18:00:13', sc('ENGM_APP', 'SAS1', '')],
        ['18:00:20', sc('EKDK_CTR', 'SAS1', '/XHOLD/ROSBI/')],
        ['18:00:21', sc('ENGM_APP', 'SAS1', '/XHOLD/ROSBI/')], // relay: dropped
        ['18:00:30', sc('EKDK_CTR', 'SAS1', '/HOLD/ROSBI/')], // a genuine second assignment after the cancel
        ['18:00:31', sc('EKDK_CTR', 'SAS1', '/HOLD_EAT/1827/')], // same EAT again after a new hold: kept
        ['18:00:40', sc('EKDK_CTR', 'SAS1', 'GRP/S/9/HOLD/LUGAS/')], // embedded token: a hold at LUGAS
      ),
    )
    expect(s.diagnostics.holdMessages).toBe(9)
    const ev = s.holdEvents!
    expect(ev.map((e) => [e.time - BASE, e.type, e.fix ?? e.eat])).toEqual([
      [10, 'hold', 'ROSBI'],
      [12, 'eat', '1827'],
      [20, 'cancel', 'ROSBI'],
      [30, 'hold', 'ROSBI'],
      [31, 'eat', '1827'],
      [40, 'hold', 'LUGAS'],
    ])
    expect(ev[0]).toMatchObject({ callsign: 'SAS1', by: 'ENGM_APP', trackId: 'SAS1#1' })
  })

  it('parses cleared levels in both message forms, 0 as none and small codes as approach clearances', () => {
    const s = sessionOf(
      log(
        ['18:00:00', std('SAS1')],
        ['18:00:01', taCq('ENGM_APP', 'SAS1', 7000), taPc('ENGM_CTR', 'SAS1', 7000)], // same value twice: dropped
        ['18:00:02', taPc('ENGM_CTR', 'SAS1', 5000)],
        ['18:00:03', taCq('ENGM_APP', 'SAS1', 0)],
        ['18:00:04', taCq('ENGM_APP', 'SAS1', 1)],
        ['18:00:05', taPc('ENGM_APP', 'SAS1', 2)],
        ['18:00:06', taCq('ENGM_APP', 'SAS1', 'abc')], // junk
      ),
    )
    expect(s.diagnostics.clearedLevelMessages).toBe(6)
    expect(s.clearedLevels!.map((e) => [e.altitude, e.approach ?? false, e.raw])).toEqual([
      [7000, false, 7000],
      [5000, false, 5000],
      [null, false, 0],
      [null, true, 1],
      [null, true, 2],
    ])
    expect(s.clearedLevels![1].by).toBe('ENGM_CTR')
  })

  it('binds events to the connection current at that time, the next track within 120 s, else leaves trackId unset', () => {
    const s = sessionOf(
      log(
        ['18:00:00', '#APSAS1:SERVER:111:::', std('SAS1')],
        ['18:00:10', sc('A', 'SAS1', '/HOLD/ROSBI/')], // track 1
        ['18:00:20', '#DPSAS1:111'],
        ['18:00:30', sc('A', 'SAS1', '/XHOLD/ROSBI/')], // between connections, next track 60 s later: binds to #2
        ['18:01:30', '#APSAS1:SERVER:222:::', std('SAS1')],
        ['18:01:40', sc('A', 'SAS1', '/HOLD/LUGAS/')], // track 2
        ['18:01:45', sc('A', 'GHOST', '/HOLD/ROSBI/')], // never has a track
        ['18:01:50', '#DPSAS1:222'],
        ['18:05:00', sc('A', 'SAS1', '/XHOLD/LUGAS/')], // after the last track, no next one
      ),
    )
    expect(s.tracks.map((t) => t.id)).toEqual(['SAS1#1', 'SAS1#2'])
    expect(s.holdEvents!.map((e) => [e.callsign, e.type, e.trackId])).toEqual([
      ['SAS1', 'hold', 'SAS1#1'],
      ['SAS1', 'cancel', 'SAS1#2'],
      ['SAS1', 'hold', 'SAS1#2'],
      ['GHOST', 'hold', undefined],
      ['SAS1', 'cancel', undefined],
    ])
  })

  it('drops cleared levels of aircraft without a track but still counts the messages', () => {
    const s = sessionOf(log(['18:00:00', std('SAS1'), taCq('A', 'SAS1', 5000), taCq('A', 'GHOST', 5000)]))
    expect(s.diagnostics.clearedLevelMessages).toBe(2)
    expect(s.clearedLevels).toHaveLength(1)
  })

  it('reports zero counters (not undefined) when a recording has no hold data', () => {
    const s = sessionOf(log(['18:00:00', std('SAS1')]))
    expect(s.diagnostics.holdMessages).toBe(0)
    expect(s.holdEvents).toEqual([])
    expect(s.clearedLevels).toEqual([])
  })
})

describe('storage of hold data', () => {
  beforeEach(async () => {
    await closeStorage()
    ;(globalThis as { indexedDB: IDBFactory }).indexedDB = new IDBFactory()
  })
  afterEach(async () => {
    await closeStorage()
  })

  const base = (): Session =>
    sessionOf(log(['18:00:00', std('SAS1')], ['18:00:10', sc('A', 'SAS1', '/HOLD/ROSBI/'), taCq('A', 'SAS1', 7000)]))

  it('round-trips holdEvents, clearedLevels and the counters', async () => {
    const s = base()
    await saveSession(s)
    const back = (await loadSession(s.id))!
    expect(back.holdEvents).toEqual(s.holdEvents)
    expect(back.clearedLevels).toEqual(s.clearedLevels)
    expect(back.diagnostics.holdMessages).toBe(1)
    expect(back.diagnostics.clearedLevelMessages).toBe(1)
  })

  it('keeps the events out of the listing payload but leaves the counters', async () => {
    await saveSession(base())
    const [summary] = await listSessions()
    expect('holdEvents' in summary).toBe(false)
    expect('clearedLevels' in summary).toBe(false)
    expect(summary.diagnostics.holdMessages).toBe(1)
  })

  it('loads sessions saved before hold data existed (fields absent, counter undefined = "re-import")', async () => {
    const s = base()
    delete s.holdEvents
    delete s.clearedLevels
    delete s.diagnostics.holdMessages
    delete s.diagnostics.clearedLevelMessages
    await saveSession(s)
    const back = (await loadSession(s.id))!
    expect(back.holdEvents).toBeUndefined()
    expect(back.diagnostics.holdMessages).toBeUndefined()
    expect(back.tracks).toHaveLength(1)
  })
})
