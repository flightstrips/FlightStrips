import { afterEach, describe, expect, it, vi } from 'vitest'
import { webcrypto } from 'node:crypto'
import { makeSession, point, track } from '@/test/fixtures'
import { radarUploadId, recordingUpload } from './upload'
import { decodeRecording } from './decode'
import { getAircraftAtTime } from '@/core/playback'

afterEach(() => vi.unstubAllGlobals())

describe('external radar upload conversion', () => {
  it('uses the same private id after a page reload while isolating accounts and changed dates', async () => {
    vi.stubGlobal('crypto', webcrypto)
    const body = JSON.stringify(recordingUpload(makeSession(), '2018-07-05'))
    const id = await radarUploadId(body, 'owner-a')
    expect(await radarUploadId(body, 'owner-a')).toBe(id)
    expect(await radarUploadId(body, 'owner-b')).not.toBe(id)
    expect(await radarUploadId(JSON.stringify(recordingUpload(makeSession(), '2018-07-06')), 'owner-a')).not.toBe(id)
    expect(id).toMatch(/^[\da-f]{8}-[\da-f]{4}-8[\da-f]{3}-[89ab][\da-f]{3}-[\da-f]{12}$/)
  })
  it('uses the controller-chosen UTC date across midnight and sends only the supported radar and plan fields', () => {
    const session = makeSession({startTime: 86390, endTime: 86420, name: 'A'.repeat(200), tracks: [track('one', 'SAS123', 86390, 1, {
      points: [point(86390, 55, 12), point(86410, 55.1, 12)], endTime: 86420,
      flightPlan: {aircraft: 'A320', aircraftRaw: 'A320/M', destination: 'EKCH', route: 'DCT', cruiseAltitude: 'F350', rules: 'IFR'},
    })], activityEvents: [{time: 86400, type: 'private', description: 'Never upload this'}]})
    const upload = recordingUpload(session, '2018-07-05')
    expect(upload.startedAt).toBe(Date.UTC(2018, 6, 5, 23, 59, 50))
    expect(upload.endedAt).toBe(Date.UTC(2018, 6, 6, 0, 0, 20))
    expect(upload.name).toHaveLength(160)
    expect(upload.events.map((event) => event.type)).toEqual(['position', 'position', 'disconnect'])
    expect(upload.events[1].data.flightPlan).toEqual({aircraft: 'A320', destination: 'EKCH', route: 'DCT', cruiseAltitude: 'F350'})
    expect(JSON.stringify(upload)).not.toContain('Never upload this')
    expect(JSON.stringify(upload)).not.toContain('aircraftRaw')
  })

  it('orders a disconnect before a same-time reconnection without losing the new track', () => {
    const session = makeSession({startTime: 100, endTime: 120, tracks: [track('b', 'SAS123', 110, 1), track('a', 'SAS123', 100, 1, {endTime: 110})]})
    const upload = recordingUpload(session, '2018-07-05')
    expect(upload.events.map((event) => event.type)).toEqual(['position', 'disconnect', 'position'])
  })

  it('preserves a final position followed by disconnect at the same timestamp through server replay', () => {
    const session = makeSession({startTime: 100, endTime: 120, tracks: [track('a', 'SAS123', 100, 1, {
      points: [point(100, 55, 12), point(105, 55.1, 12)], endTime: 105,
    })]})
    const upload = recordingUpload(session, '2018-07-05')
    expect(upload.events.map((event) => event.type)).toEqual(['position', 'position', 'disconnect'])
    const replay = decodeRecording({...upload, id: 'uploaded'}, 'uploaded', 'owner')
    expect(replay.tracks).toHaveLength(1)
    expect(replay.tracks[0].endTime).toBe(105)
    expect(getAircraftAtTime(replay, 106, true, 30)).toEqual(getAircraftAtTime(session, 106, true, 30))
    expect(getAircraftAtTime(replay, 106, true, 30)).toEqual([])
  })

  it('rejects missing dates, impossible dates, excessive duration, future dates and recordings without radar', () => {
    for (const date of ['', '2018-02-31', '1999-12-31', '2999-01-01']) expect(() => recordingUpload(makeSession(), date)).toThrow()
    expect(() => recordingUpload(makeSession({endTime: 180000}), '2018-07-05')).toThrow('48 hours')
    expect(() => recordingUpload(makeSession({tracks: []}), '2018-07-05')).toThrow('no radar reports')
  })
})
