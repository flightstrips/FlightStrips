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
    expect(upload.events[0].data.flightPlan).toEqual({aircraft: 'A320', destination: 'EKCH', route: 'DCT', cruiseAltitude: 'F350'})
    expect(upload.events[1].data).not.toHaveProperty('flightPlan')
    expect(JSON.stringify(upload)).not.toContain('Never upload this')
    expect(JSON.stringify(upload)).not.toContain('aircraftRaw')
  })

  it('skips reports the server would drop, so the plan rides on the first kept report', () => {
    const session = makeSession({startTime: 100, endTime: 140, tracks: [track('one', 'SAS123', 100, 1, {
      points: [point(100, 55, 12, {altitude: 150_000}), point(110, 55, 12, {speed: 2600}), point(120, 95, 12), point(130, 55.1, 12), point(140, 55.2, 12)],
      flightPlan: {aircraft: 'A320', destination: 'EKCH', route: 'DCT'},
    })]})
    const upload = recordingUpload(session, '2018-07-05')
    expect(upload.events.map((event) => event.time)).toEqual([Date.UTC(2018, 6, 5, 0, 2, 10), Date.UTC(2018, 6, 5, 0, 2, 20)])
    expect(upload.events[0].data.flightPlan).toEqual({aircraft: 'A320', destination: 'EKCH', route: 'DCT'})
    expect(upload.events[1].data).not.toHaveProperty('flightPlan')
    const glitches = makeSession({startTime: 100, endTime: 110, tracks: [track('one', 'SAS123', 100, 1, {points: [point(100, 55, 12, {heading: 400})]})]})
    expect(() => recordingUpload(glitches, '2018-07-05')).toThrow('no radar reports')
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

  it('sends a flight plan once per connection and again only when it changes, with the same replay', () => {
    const filed = {aircraft: 'A320', departure: 'EKCH', destination: 'ESSA', route: 'DCT', cruiseAltitude: 'F350'}
    const amended = {...filed, route: 'LANGO DCT', cruiseAltitude: 'F360'}
    const session = makeSession({startTime: 1000, endTime: 1500, tracks: [
      track('a', 'SAS123', 1000, 40, {flightPlan: amended, flightPlans: [
        {...filed, time: 1000, message: 'FP'}, {...amended, time: 1200, message: 'AM'},
      ]}),
      track('b', 'DLH9AB', 1000, 40),
    ]})
    const upload = recordingUpload(session, '2018-07-05')
    const plans = upload.events.filter((event) => event.callsign === 'SAS123' && event.data.flightPlan)
    expect(plans.map((event) => [event.time, event.data.flightPlan])).toEqual([
      [Date.UTC(2018, 6, 5) + 1000_000, filed],
      [Date.UTC(2018, 6, 5) + 1200_000, amended],
    ])
    expect(upload.events.filter((event) => event.callsign === 'SAS123')).toHaveLength(40)
    expect(upload.events.some((event) => event.callsign === 'DLH9AB' && event.data.flightPlan)).toBe(false)
    const replay = decodeRecording({...upload, id: 'uploaded'}, 'uploaded', 'owner')
    for (const time of [1000, 1150, 1200, 1390]) {
      expect(getAircraftAtTime(replay, time, true, 30).find((a) => a.callsign === 'SAS123')?.flightPlan).toMatchObject(time < 1200 ? filed : amended)
    }
  })

  it('sends the plan again on the first report of a reconnection', () => {
    const plan = {aircraft: 'A320', departure: 'EKCH', destination: 'ESSA', route: 'DCT'}
    const session = makeSession({startTime: 100, endTime: 200, tracks: [
      track('a', 'SAS123', 100, 3, {flightPlan: plan, endTime: 125}),
      track('b', 'SAS123', 150, 3, {flightPlan: plan}),
    ]})
    const upload = recordingUpload(session, '2018-07-05')
    expect(upload.events.filter((event) => event.data.flightPlan).map((event) => event.time - Date.UTC(2018, 6, 5))).toEqual([100_000, 150_000])
    const replay = decodeRecording({...upload, id: 'uploaded'}, 'uploaded', 'owner')
    expect(replay.tracks.map((t) => t.flightPlan?.route)).toEqual(['DCT', 'DCT'])
  })

  it('rejects missing dates, impossible dates, excessive duration, future dates and recordings without radar', () => {
    for (const date of ['', '2018-02-31', '1999-12-31', '2999-01-01']) expect(() => recordingUpload(makeSession(), date)).toThrow()
    expect(() => recordingUpload(makeSession({endTime: 180000}), '2018-07-05')).toThrow('48 hours')
    expect(() => recordingUpload(makeSession({tracks: []}), '2018-07-05')).toThrow('no radar reports')
  })
})
