// @vitest-environment node
import { describe, expect, it } from 'vitest'
import {
  DEFAULT_MAX_GAP_SECONDS,
  RecordingParser,
  aircraftTypeCode,
  codeToSquawk,
  decodeHeading,
  parseByteChunks,
  parseRecordingText,
  squawkToCode,
} from './parser'
import { expandSession } from './trackCodec'

const H = (t: string) => `[${t} >>>> EKDK_CTR]`
const hdgWord = (deg: number) => Math.round((deg * 1024) / 360) << 2
const std = (cs: string, lat: number, lon: number, alt = 5000, gs = 250, hdg = 90, sq = '7000', mode = 'N') =>
  `@${mode}:${cs}:${sq}:1:${lat}:${lon}:${alt}:${gs}:${hdgWord(hdg)}:-401`
const fast = (cs: string, lat: number, lon: number, alt = 18.58, hdg = 90) =>
  `#ST${cs}:${lat.toFixed(7)}:${lon.toFixed(7)}:${alt}:0.18:${hdgWord(hdg)}:0.00`

/** entries: [clock, ...payload lines] */
function log(...entries: [string, ...string[]][]): string {
  return entries.map(([t, ...lines]) => [H(t), ...lines, ''].join('\n')).join('\n')
}
const parse = (text: string) => parseRecordingText(text, { id: 't', name: 't', importedAt: 1 })
const sessionOf = (text: string) => expandSession(parse(text))

describe('field decoding', () => {
  it('decodes the packed pitch/bank/heading word (heading = bits 2..11, 1024 = 360 deg)', () => {
    expect(decodeHeading(1024)).toBe(90)
    expect(decodeHeading(3072)).toBe(270)
    expect(decodeHeading(0)).toBe(0)
    expect(decodeHeading(4198280)).toBeCloseTo(349.453125, 9) // real EKCH parked aircraft (RYR9TK)
    // pitch/bank/on-ground bits must not leak into the heading
    expect(decodeHeading((5 << 22) | (7 << 12) | (256 << 2) | 3)).toBe(90)
    expect(decodeHeading(4294967295)).toBeLessThan(360)
  })

  it('maps squawks to compact codes and back, keeping leading zeros and rejecting junk', () => {
    expect(codeToSquawk(squawkToCode('0033'))).toBe('0033')
    expect(codeToSquawk(squawkToCode('7700'))).toBe('7700')
    expect(codeToSquawk(squawkToCode('1289'))).toBeUndefined() // 8/9 are not octal digits
    expect(codeToSquawk(squawkToCode(''))).toBeUndefined()
    expect(codeToSquawk(squawkToCode(undefined))).toBeUndefined()
  })

  it('extracts the ICAO aircraft type from the filed aircraft field', () => {
    expect(aircraftTypeCode('B738/M-SDE2E3FGHIRWXY/LB1')).toBe('B738')
    expect(aircraftTypeCode('H/B744/L')).toBe('B744')
    expect(aircraftTypeCode('C172')).toBe('C172')
  })
})

describe('position reports', () => {
  it('parses @N reports in feet/knots with unwrapped log time', () => {
    const s = sessionOf(log(['18:01:49', '@N:NOZ941:7431:1:55.60739:12.63697:23:5:12586436:-401']))
    expect(s.tracks).toHaveLength(1)
    const t = s.tracks[0]
    expect(t.id).toBe('NOZ941#1')
    expect(t.callsign).toBe('NOZ941')
    expect(t.points[0]).toEqual({
      time: 64909,
      lat: 55.60739,
      lon: 12.63697,
      altitude: 23,
      pressureAltitude: 23 - 401,
      speed: 5,
      heading: decodeHeading(12586436),
      squawk: '7431',
      source: 'standard',
    })
    expect(s.startTime).toBe(64909)
    expect(s.diagnostics.positionReports).toBe(1)
    expect(s.reportCount).toBe(1)
  })

  it('accepts @S (standby) and @Y (ident) as standard reports', () => {
    const s = sessionOf(log(['10:00:00', std('AAA1', 55, 12, 20, 0, 90, '2000', 'S'), std('AAA1', 55.1, 12, 20, 0, 90, '2000', 'Y')]))
    expect(s.diagnostics.positionReports).toBe(2)
    expect(s.diagnostics.unsupported).toBe(0)
    expect(s.tracks[0].points.every((p) => p.source === 'standard')).toBe(true)
  })

  it('parses #ST fast reports: altitude is true feet, heading from pbh, squawk carried, source fast', () => {
    const s = sessionOf(
      log(
        ['10:00:00', std('RYR9TK', 55.6250700, 12.65934, 18, 0, 349.453125, '2000', 'S')],
        ['10:00:01', '#STRYR9TK:55.6250700:12.6593500:18.58:0.18:4198280:0.00'],
      ),
    )
    const p = s.tracks[0].points
    expect(p).toHaveLength(2)
    expect(p[1]).toMatchObject({ altitude: 18.58, source: 'fast', squawk: '2000', speed: 0, lon: 12.65935 })
    expect(p[1].heading).toBeCloseTo(349.453125, 9)
    expect(s.diagnostics.fastReports).toBe(1)
  })

  it('derives #ST speed from displacement when the previous point is 2-15 s old, else carries it', () => {
    const oneNm = 1 / 60 // degrees of latitude
    const s = sessionOf(
      log(
        ['10:00:00', std('MOV1', 55, 12, 1000, 100)],
        ['10:00:05', fast('MOV1', 55 + oneNm, 12, 1000)], // 1852 m in 5 s = 720 kt
        ['10:00:06', fast('MOV1', 55 + oneNm + 0.0001, 12, 1000)], // 1 s later: carried
      ),
    )
    const p = s.tracks[0].points
    expect(p[1].speed).toBeCloseTo(720, 0)
    expect(p[2].speed).toBeCloseTo(p[1].speed, 9)
  })

  it('keeps a report whose ground speed is a client glitch, replacing the speed and warning', () => {
    const s = sessionOf(log(['10:00:00', std('BAD1', 55, 12, 1000, 100)], ['10:00:05', std('BAD1', 55.001, 12, 1000, 13001)]))
    expect(s.diagnostics.positionReports).toBe(2)
    expect(s.diagnostics.malformed).toBe(0)
    expect(s.diagnostics.sanitizedSpeeds).toBe(1)
    expect(s.tracks[0].points[1].speed).toBeLessThan(3000)
    expect(s.diagnostics.warnings.join('\n')).toMatch(/implausible ground speed/)
  })
})

it('records working controller frequencies through changes, disconnects, and report gaps', () => {
  const parsed = parse(log(
    ['10:00:00', '%EKXX_CTR:99998:6', '%EKXX_OBS:23000:0'],
    ['10:00:05', '%EKXX_CTR:36555:6'],
    ['10:00:25', '%EKXX_CTR:36555:6', '%EKZZ_APP:22225:5'],
    ['10:00:30', '%EKXX_CTR:34300:6'],
    ['10:00:40', '#DAEKXX_CTR:1000001'],
    ['10:02:05', '%EKZZ_APP:22225:5'],
    ['10:02:10', '%EKXX_CTR:34300:6'],
  ))
  expect(parsed.summary.controllerPresence).toEqual([
    { callsign: 'EKXX_CTR', frequencyKHz: 136555, from: 36005, to: 36030 },
    { callsign: 'EKZZ_APP', frequencyKHz: 122225, from: 36025, to: 36115 },
    { callsign: 'EKXX_CTR', frequencyKHz: 134300, from: 36030, to: 36040 },
    { callsign: 'EKZZ_APP', frequencyKHz: 122225, from: 36125, to: 36131 },
    { callsign: 'EKXX_CTR', frequencyKHz: 134300, from: 36130, to: 36131 },
  ])
})

describe('recording login', () => {
  it('reads the local callsign from every message direction, independently of message senders', () => {
    const parsed = parse([
      '[10:00:00 <<<2 EKDK_CTR]', '%EKDK_CTR:36555:6',
      '[10:00:05 >>>> EKDK_CTR]', '%EKCH_APP:19805:5',
      '[10:00:10 2>>1 EKDK_CTR]', '$CQOTHER_CTR:SERVER:CAPS',
      '[10:00:15 <<<S EKDK_CTR]', '$CQEKDK_CTR:SERVER:CAPS',
    ].join('\n'))
    expect(parsed.summary.recorderCallsigns).toEqual(['EKDK_CTR'])
  })

  it('retains multiple local logins so a combined recording cannot silently select one', async () => {
    const text = '[23:59:59 >>>> EKDK_CTR]\r\n[00:00:01 <<<2 EKCH_APP]\r\n[00:00:05 >>>> EKDK_CTR]'
    expect(parse(text).summary.recorderCallsigns).toEqual(['EKDK_CTR', 'EKCH_APP'])
    const bytes = new TextEncoder().encode('\ufeff' + text)
    const chunks = Array.from(bytes, (_, i) => bytes.subarray(i, i + 1))
    expect((await parseByteChunks(chunks)).summary.recorderCallsigns).toEqual(['EKDK_CTR', 'EKCH_APP'])
  })

  it('does not infer a login from message bodies, timestamp-only headers or malformed headers', () => {
    const text = [
      '[10:00:00]', '%EKDK_CTR:36555:6',
      '[99:00:00 >>>> EKCH_APP]',
      '[10:00:05 junk EKCH_APP]',
      '[10:00:10 >>>> BAD:CALL]',
    ].join('\n')
    expect(parse(text).summary.recorderCallsigns).toEqual([])
  })
})

describe('time handling', () => {
  it('preserves file order for reports sharing the same second', () => {
    const s = sessionOf(
      log(['10:00:00', std('A1', 55.0, 12, 100, 100), std('A1', 55.1, 12, 100, 100), std('A1', 55.2, 12, 100, 100)]),
    )
    const p = s.tracks[0].points
    expect(p.map((x) => x.lat)).toEqual([55.0, 55.1, 55.2])
    expect(new Set(p.map((x) => x.time)).size).toBe(1)
  })

  it('unwraps midnight rollover into a continuous clock (and handles a 2nd rollover)', () => {
    const r = parse(
      log(
        ['23:59:58', std('N1', 55, 12)],
        ['00:00:02', std('N1', 55.001, 12)],
        ['00:00:07', std('N1', 55.002, 12)],
        ['23:59:59', std('N1', 55.003, 12)], // later the same day (+1), then wraps again
        ['00:00:01', std('N1', 55.004, 12)],
      ),
    )
    const t = expandSession(r).tracks[0]
    expect(t.points.map((p) => p.time)).toEqual([86398, 86402, 86407, 172799, 172801])
    expect(r.summary.startTime).toBe(86398)
    expect(r.summary.endTime).toBe(172801)
    expect(r.summary.diagnostics.rollovers).toBe(2)
  })

  it('clamps small backwards clock steps so time never decreases, and warns', () => {
    const r = parse(
      log(['10:00:10', std('C1', 55, 12)], ['10:00:05', std('C1', 55.001, 12)], ['10:00:20', std('C1', 55.002, 12)]),
    )
    const t = expandSession(r).tracks[0]
    expect(t.points.map((p) => p.time)).toEqual([36010, 36010, 36020])
    expect(r.summary.diagnostics.clockRegressions).toBe(1)
    expect(r.summary.diagnostics.rollovers).toBe(0)
    expect(r.summary.diagnostics.warnings.join('\n')).toMatch(/backwards/)
  })

  it('uses first/last header as session start/end even when the tail has no positions', () => {
    const r = parse(log(['18:01:49', std('A1', 55, 12)], ['20:58:01', '$CQEKDK_CTR:SERVER:CAPS']))
    expect(r.summary.startTime).toBe(64909)
    expect(r.summary.endTime).toBe(75481)
  })
})

describe('track lifecycle', () => {
  it('ends a track on #DP and starts a distinct track when the callsign reappears', () => {
    const s = sessionOf(
      log(
        ['10:00:00', '#APDLH1:SERVER:1001::1:101:6:Pilot', std('DLH1', 55, 12)],
        ['10:00:05', std('DLH1', 55.001, 12, 5000, 250)],
        ['10:00:10', '#DPDLH1:1001'],
        ['10:00:15', std('DLH1', 56, 13)], // stale straggler after disconnect, no #AP: new track (CID unknown)
        ['10:05:00', '#APDLH1:SERVER:1002::1:101:6:Pilot'],
        ['10:05:05', std('DLH1', 57, 14)],
      ),
    )
    // the straggler opened a connection without a CID; the later #AP adopts it rather than splitting the track
    expect(s.tracks.map((t) => t.id)).toEqual(['DLH1#1', 'DLH1#2'])
    expect(s.tracks[0].endTime).toBe(36010)
    expect(s.tracks[0].points).toHaveLength(2)
    expect(s.tracks[1].points.map((p) => p.lat)).toEqual([56, 57])
    expect(s.tracks[1].points[1].breakBefore).toBe(true)
    expect(s.tracks[1].endTime).toBeUndefined()
    expect(s.diagnostics.disconnects).toBe(1)
    expect(s.aircraftCount).toBe(2)
  })

  it('a #DP for another CID does not end the current connection', () => {
    const s = sessionOf(
      log(
        ['10:00:00', '#APAAA1:SERVER:1001::1:101:6:Pilot', std('AAA1', 55, 12)],
        ['10:00:05', '#DPAAA1:9999', std('AAA1', 55.1, 12)],
      ),
    )
    expect(s.tracks).toHaveLength(1)
    expect(s.tracks[0].endTime).toBeUndefined()
    expect(s.diagnostics.warnings.join('\n')).toMatch(/different CID/)
  })

  it('a new #AP with another CID while connected is an implicit disconnect; the same CID is a duplicate', () => {
    const s = sessionOf(
      log(
        ['10:00:00', '#APAAA1:SERVER:1001::1:101:6:Pilot', std('AAA1', 55, 12)],
        ['10:00:05', '#APAAA1:SERVER:1001::1:101:6:Pilot', std('AAA1', 55.1, 12)], // duplicate announcement
        ['10:00:10', '#APAAA1:SERVER:2002::1:101:6:Other', std('AAA1', 40, 5)],
      ),
    )
    expect(s.tracks).toHaveLength(2)
    expect(s.tracks[0].points).toHaveLength(2)
    expect(s.tracks[0].endTime).toBe(36010)
    expect(s.diagnostics.reconnects).toBe(1)
  })

  it('ignores #DP for callsigns that never had a track', () => {
    const s = sessionOf(log(['10:00:00', '#DPNOBODY:1', std('AAA1', 55, 12)]))
    expect(s.tracks).toHaveLength(1)
    expect(s.diagnostics.disconnects).toBe(0)
  })

  it('keeps the same track across a gap but marks the next point breakBefore (no false trail)', () => {
    const s = sessionOf(
      log(
        ['10:00:00', std('G1', 55, 12)],
        ['10:00:05', std('G1', 55.001, 12)],
        ['10:00:35', std('G1', 55.002, 12)], // exactly 30 s: not a gap
        ['10:01:40', std('G1', 56, 13)], // 65 s: gap
      ),
    )
    const p = s.tracks[0].points
    expect(DEFAULT_MAX_GAP_SECONDS).toBe(30)
    expect(p.map((x) => x.breakBefore)).toEqual([undefined, undefined, undefined, true])
    expect(s.tracks).toHaveLength(1)
    expect(s.diagnostics.gapBreaks).toBe(1)
  })

  it('run-length merges indistinguishable reports but keeps first and last time and the full report count', () => {
    const lines: [string, ...string[]][] = []
    for (let i = 0; i < 10; i++) lines.push([`10:00:0${i}`, std('P1', 55, 12, 20, 0, 90), fast('P1', 55, 12, 20.4, 90)])
    lines.push(['10:00:10', std('P1', 55.0001, 12, 20, 3, 90)])
    const r = parse(log(...lines))
    const t = expandSession(r).tracks[0]
    expect(t.points.map((p) => p.time)).toEqual([36000, 36009, 36010])
    expect(r.summary.reportCount).toBe(21)
    expect(r.summary.diagnostics.mergedReports).toBe(18)
    expect(t.points[2].lat).toBe(55.0001)
  })

  it('never merges across a gap break, even if the state is identical', () => {
    const t = sessionOf(
      log(['10:00:00', std('P1', 55, 12, 20, 0)], ['10:00:01', std('P1', 55, 12, 20, 0)], ['10:00:02', std('P1', 55, 12, 20, 0)], ['10:10:00', std('P1', 55, 12, 20, 0)], ['10:10:01', std('P1', 55, 12, 20, 0)]),
    ).tracks[0]
    expect(t.points.map((p) => [p.time, p.breakBefore ?? false])).toEqual([
      [36000, false],
      [36002, false],
      [36600, true],
      [36601, false],
    ])
  })
})

describe('diagnostics: malformed / unsupported / noise', () => {
  it('counts malformed and unsupported messages and keeps parsing', () => {
    const r = parse(
      [
        std('EARLY1', 55, 12), // before any header
        H('10:00:00'),
        '@N:SHORT:7000:1:55.1', // too few fields
        '@N:ABC1:7000:1:95.0:12:100:0:0:0', // latitude out of range
        '@N:ABC2:7000:1:55:12:100:fast:0:0', // non-numeric ground speed
        '@N:ABC3:7000:1:55:12:100:0:-5:0', // bad pbh
        '@N:AB C4:7000:1:55:12:100:0:0:0', // bad callsign
        '#STX1:55:12', // too few
        '@X:ABC5:7000:1:55:12:100:0:0:0', // unknown @ mode -> unsupported
        '#SLABC6:55:12:100:0:0:0:0:0:0:0', // slow fast-position format -> unsupported
        '^ABC7:55:12:100:0:0:0:0:0:0:0:0',
        '[xx:yy:zz >>>> EKDK_CTR]', // unreadable header
        std('OK1', 55, 12),
        '$CQEKDK_CTR:SERVER:CAPS',
        '%EKCH_TWR:18000:4:50:4:55:12:0',
        '',
      ].join('\n'),
    )
    const d = r.summary.diagnostics
    expect(d.positionReports).toBe(1)
    expect(d.malformed).toBe(8) // 1 pre-header + 6 bad reports + 1 bad header
    expect(d.unsupported).toBe(3)
    expect(d.totalMessages).toBe(13)
    expect(r.tracks).toHaveLength(1)
    expect(r.headerCount).toBe(1)
    expect(d.warnings.length).toBeGreaterThan(0)
  })

  it('reports an empty/foreign input as headerCount 0 and no tracks', () => {
    const r = parseRecordingText('hello\nthis is not a log\n')
    expect(r.headerCount).toBe(0)
    expect(r.tracks).toHaveLength(0)
    expect(r.summary.startTime).toBe(0)
  })
})

describe('flight plans ($FP / $AM)', () => {
  const FP1 =
    '$FPNOZ941:EKDK_CTR:I:B738/M-SDE2E3FGHIRWXY/LB1:441:ENGM:1717:1700:33000:EKCH:0:57:2:48:ESSA:PBN/A1B1 DOF/261130 /V/:OKSAT L99 NOR'
  const AM1 =
    '$AMEKDK_CTR:SERVER:NOZ941:I:B738/M-SDE2E3FGHIRWXY/LB1:441:ENGM:1717:1700:35000:EKAH:0:57:2:48:ESSA:PBN/A1B1 DOF/261130 /V/:OKSAT L99 NOR DCT'

  it('parses $FP fields and attaches them to the callsign connection even when sent before the first position', () => {
    const s = sessionOf(log(['10:00:00', FP1], ['10:00:05', std('NOZ941', 55, 12)]))
    const t = s.tracks[0]
    expect(t.flightPlan).toMatchObject({
      aircraft: 'B738',
      aircraftRaw: 'B738/M-SDE2E3FGHIRWXY/LB1',
      departure: 'ENGM',
      destination: 'EKCH',
      route: 'OKSAT L99 NOR',
      cruiseAltitude: '33000',
      cruiseSpeed: '441',
      alternate: 'ESSA',
      rules: 'I',
    })
    expect(t.flightPlans).toHaveLength(1)
    expect(t.flightPlans?.[0]).toMatchObject({ time: 36000, message: 'FP' })
  })

  it('keeps $AM amendments as time-varying revisions, dropping exact duplicates', () => {
    const s = sessionOf(
      log(
        ['10:00:00', std('NOZ941', 55, 12), FP1],
        ['10:00:30', FP1], // duplicate: ignored
        ['10:10:00', AM1],
        ['10:10:05', AM1],
      ),
    )
    const t = s.tracks[0]
    expect(t.flightPlans?.map((r) => [r.time, r.message, r.destination, r.cruiseAltitude])).toEqual([
      [36000, 'FP', 'EKCH', '33000'],
      [36600, 'AM', 'EKAH', '35000'],
    ])
    expect(t.flightPlan?.destination).toBe('EKAH')
    expect(s.diagnostics.flightPlanRevisions).toBe(2)
  })

  it('does not attach a flight plan sent after a disconnect to the old track', () => {
    const s = sessionOf(
      log(
        ['10:00:00', std('NOZ941', 55, 12), FP1],
        ['10:01:00', '#DPNOZ941:1'],
        ['10:02:00', AM1],
        ['10:03:00', '#APNOZ941:SERVER:5::1:101:6:x'],
        ['10:03:05', std('NOZ941', 55, 12)],
      ),
    )
    expect(s.tracks[0].flightPlans).toHaveLength(1)
    expect(s.tracks[0].flightPlan?.destination).toBe('EKCH')
    // the stray $AM opened a connection without a CID; the #AP adopts it, so the next track inherits it
    // (plans announced just before the #AP belong to the new connection) but the old track does not
    expect(s.tracks[1].flightPlans).toHaveLength(1)
  })

  it('ignores flight plans for callsigns without positions and malformed short plans', () => {
    const r = parse(log(['10:00:00', FP1, '$FPSHORT1:EKDK_CTR:I:B738']))
    expect(r.tracks).toHaveLength(0)
  })
})

describe('review fixes: early $FP, squawk and speed across breaks', () => {
  const FP =
    '$FPDLH44T:EKDK_CTR:I:A320/M-S/L:440:EKCH:1000:1000:35000:ENGM:1:0:2:0:ESSA:RMK/X:BETUD DCT'
  const FP2 = FP.replace('BETUD DCT', 'OTHER DCT')

  it('a $FP before the #AP is kept: the #AP adopts its CID instead of starting a new connection', () => {
    const s = sessionOf(
      log(
        ['10:00:00', FP],
        ['10:00:10', FP2],
        ['10:01:00', '#APDLH44T:SERVER:1001::1:101:6:Pilot'],
        ['10:01:05', std('DLH44T', 55, 12)],
      ),
    )
    expect(s.tracks).toHaveLength(1)
    expect(s.tracks[0].flightPlans).toHaveLength(2)
    expect(s.diagnostics.reconnects).toBe(0)
  })

  it('a track opened by positions without a CID is not split by the first #AP; a different known CID still splits', () => {
    const s = sessionOf(
      log(
        ['10:00:00', std('AAA1', 55, 12)],
        ['10:00:05', '#APAAA1:SERVER:1001::1:101:6:Pilot', std('AAA1', 55.1, 12)],
        ['10:00:10', '#APAAA1:SERVER:1001::1:101:6:Pilot', std('AAA1', 55.2, 12)],
        ['10:00:15', '#APAAA1:SERVER:2002::1:101:6:Other', std('AAA1', 40, 5)],
      ),
    )
    expect(s.tracks).toHaveLength(2)
    expect(s.tracks[0].points).toHaveLength(3)
    expect(s.tracks[0].endTime).toBe(36015)
  })

  it('carries squawk and (for #ST) speed across a gap break instead of dropping to 0', () => {
    const s = sessionOf(
      log(
        ['10:00:00', std('G1', 55, 12, 5000, 200, 90, '1234')],
        ['10:00:05', std('G1', 55.001, 12, 5000, 200, 90, '1234')],
        ['10:05:00', fast('G1', 56, 13, 5000)],
      ),
    )
    const p = s.tracks[0].points
    const last = p[p.length - 1]
    expect(last.breakBefore).toBe(true)
    expect(last.squawk).toBe('1234')
    expect(last.speed).toBe(200)
  })
})

describe('byte streaming', () => {
  const text =
    '﻿' +
    [
      H('10:00:00'),
      '#TMserver:EKDK_CTR:Andrés æøå welcome', // latin1 text that we never decode into data
      std('S1', 55, 12, 100, 100, 45),
      H('10:00:01'),
      fast('S1', 55.0005, 12.0001, 100.5, 46),
      H('10:00:02'),
      '$FPS1:EKDK_CTR:I:A320/M-S/L:440:EKCH:1000:1000:35000:ENGM:1:0:2:0:ESSA:RMK/X:BETUD DCT',
      std('S2', 56, 13),
      H('10:00:03'),
      '#DPS1:77',
    ].join('\r\n') // CRLF

  const encode = (s: string): Uint8Array => {
    const out = new Uint8Array(s.length)
    for (let i = 0; i < s.length; i++) out[i] = s.charCodeAt(i) & 0xff // latin1
    // BOM must be real UTF-8 bytes
    return s.charCodeAt(0) === 0xfeff ? new Uint8Array([0xef, 0xbb, 0xbf, ...encode(s.slice(1))]) : out
  }

  it('gives identical results for any chunking, CRLF line ends and a BOM', async () => {
    const bytes = encode(text)
    const reference = JSON.stringify(expandSession(parseRecordingText(text, { id: 'x', name: 'x', importedAt: 1 })))
    let seed = 12345
    const rnd = () => (seed = (seed * 1103515245 + 12345) & 0x7fffffff) / 0x7fffffff
    for (let round = 0; round < 40; round++) {
      const chunks: Uint8Array[] = []
      for (let i = 0; i < bytes.length; ) {
        const n = 1 + Math.floor(rnd() * (round % 2 ? 7 : 120))
        chunks.push(bytes.subarray(i, i + n))
        i += n
      }
      const r = await parseByteChunks(chunks, { id: 'x', name: 'x', importedAt: 1 })
      expect(JSON.stringify(expandSession(r))).toBe(reference)
    }
    const s = expandSession(parseRecordingText(text, { id: 'x', name: 'x', importedAt: 1 }))
    expect(s.tracks.map((t) => t.id)).toEqual(['S1#1', 'S2#1'])
    expect(s.tracks[0].endTime).toBe(36003)
    expect(s.tracks[0].points).toHaveLength(2)
    expect(s.recorderCallsigns).toEqual(['EKDK_CTR'])
  })

  it('parses a final line that has no trailing newline', async () => {
    const r = await parseByteChunks([encode(`${H('10:00:00')}\n${std('E1', 55, 12)}`)], { id: 'x' })
    expect(r.tracks).toHaveLength(1)
  })

  it('discards absurdly long lines without exhausting memory or breaking later lines', async () => {
    const junk = new Uint8Array(3 * 1024 * 1024).fill(97)
    const head = encode(`${H('10:00:00')}\n`)
    const tail = encode(`\n${std('OK1', 55, 12)}\n`)
    const parser = new RecordingParser({ id: 'x' })
    parser.pushChunk(head)
    for (let i = 0; i < junk.length; i += 65536) parser.pushChunk(junk.subarray(i, i + 65536))
    parser.pushChunk(tail)
    const r = parser.finish()
    expect(r.tracks).toHaveLength(1)
    expect(r.summary.diagnostics.warnings.join('\n')).toMatch(/over-long/)
  })

  it('reports monotonic progress ending at 1', async () => {
    const bytes = encode(text)
    const chunks = Array.from({ length: 20 }, (_, i) => bytes.subarray(Math.floor((i * bytes.length) / 20), Math.floor(((i + 1) * bytes.length) / 20)))
    const seen: number[] = []
    await parseByteChunks(chunks, { totalBytes: bytes.length, onProgress: (p) => seen.push(p) })
    expect(seen[0]).toBe(0)
    expect(seen[seen.length - 1]).toBe(1)
    expect([...seen].sort((a, b) => a - b)).toEqual(seen)
  })

  it('rejects with AbortError when the signal aborts mid-stream, or is already aborted', async () => {
    const bytes = encode(text)
    const ac = new AbortController()
    async function* gen() {
      yield bytes.subarray(0, 40)
      ac.abort()
      yield bytes.subarray(40)
    }
    await expect(parseByteChunks(gen(), { signal: ac.signal })).rejects.toMatchObject({ name: 'AbortError' })
    await expect(parseByteChunks([bytes], { signal: ac.signal })).rejects.toMatchObject({ name: 'AbortError' })
  })
})

describe('pressure altitude', () => {
  const stdD = (cs: string, alt: number, delta: string | number, lat = 55.1) =>
    `@N:${cs}:7000:1:${lat}:12.5:${alt}:250:${hdgWord(90)}:${delta}`
  const fastAt = (cs: string, alt: number, lat = 55.1) => `#ST${cs}:${lat}:12.5:${alt}:0.18:${hdgWord(90)}:0.00`

  it('adds the reported delta to the true altitude on @ reports', () => {
    const r = parse(log(['10:00:00', stdD('DLH2HL', 36326, -328)]))
    const p = expandSession(r).tracks[0].points[0]
    expect(p.altitude).toBe(36326)
    expect(p.pressureAltitude).toBe(35998)
    expect(r.summary.diagnostics.pressureAltitude).toEqual({ known: 1, unknown: 0 })
    expect(r.summary.diagnostics.pressureDeltaRejected).toBe(0)
  })

  it('ignores a delta beyond +-3000 ft (unknown) and counts it; exactly 3000 is accepted', () => {
    const r = parse(log(['10:00:00', stdD('A1', 5000, 3001)], ['10:00:05', stdD('A1', 5000, -4000, 55.2)], ['10:00:10', stdD('A1', 5000, 3000, 55.3)]))
    const pts = expandSession(r).tracks[0].points
    expect(pts[0].pressureAltitude).toBeUndefined()
    expect(pts[1].pressureAltitude).toBeUndefined()
    expect(pts[2].pressureAltitude).toBe(8000)
    expect(r.summary.diagnostics.pressureDeltaRejected).toBe(2)
    expect(r.summary.diagnostics.pressureAltitude).toEqual({ known: 1, unknown: 2 })
    expect(r.summary.diagnostics.positionReports).toBe(3) // the position itself is still accepted
  })

  it('carries the latest accepted delta of the connection onto #ST reports', () => {
    const s = sessionOf(
      log(
        ['10:00:00', stdD('A1', 4000, -100)],
        ['10:00:05', fastAt('A1', 4100, 55.2)],
        ['10:00:10', stdD('A1', 4200, 50, 55.3)],
        ['10:00:15', fastAt('A1', 4300, 55.4)],
        ['10:00:20', stdD('A1', 4300, 9999, 55.5)], // rejected: does not replace the carried delta
        ['10:00:25', fastAt('A1', 4400, 55.6)],
      ),
    )
    const pa = s.tracks[0].points.map((p) => p.pressureAltitude)
    expect(pa).toEqual([3900, 4000, 4250, 4350, undefined, 4450])
  })

  it('is unknown on #ST reports before the first accepted @ report of the connection', () => {
    const s = sessionOf(
      log(
        ['10:00:00', fastAt('A1', 17)],
        ['10:00:01', stdD('B2', 3000, 9999)], // rejected first delta
        ['10:00:02', fastAt('B2', 3010, 55.2)],
        ['10:00:05', stdD('A1', 20, 10, 55.3)],
      ),
    )
    const a = s.tracks.find((t) => t.callsign === 'A1')!
    const b = s.tracks.find((t) => t.callsign === 'B2')!
    expect(a.points[0].pressureAltitude).toBeUndefined()
    expect(a.points[1].pressureAltitude).toBe(30)
    expect(b.points.every((p) => p.pressureAltitude === undefined)).toBe(true)
  })

  it('does not reset the carried delta at a gap break, but does at a new connection', () => {
    const s = sessionOf(
      log(
        ['10:00:00', '#APA1:SERVER:111:1:1:1:0'],
        ['10:00:01', stdD('A1', 4000, -200)],
        ['10:05:00', fastAt('A1', 4100, 55.2)], // > 30 s later: gap break
        ['10:05:05', '#DPA1:111'],
        ['10:06:00', '#APA1:SERVER:222:1:1:1:0'],
        ['10:06:01', fastAt('A1', 17)],
      ),
    )
    expect(s.tracks).toHaveLength(2)
    expect(s.tracks[0].points[1].breakBefore).toBe(true)
    expect(s.tracks[0].points[1].pressureAltitude).toBe(3900)
    expect(s.tracks[1].points[0].pressureAltitude).toBeUndefined()
  })

  it('merges identical reports only when the pressure altitude is equal too', () => {
    const same = [0, 1, 2, 3, 4].map((i): [string, string] => [`10:00:0${i}`, stdD('A1', 5000, -300)])
    expect(parse(log(...same)).tracks[0].count).toBe(2)
    // same true altitude and position, but the delta changes by more than 1 ft: not merged
    const diff = [-300, -300, -300, -250, -250].map((d, i): [string, string] => [`10:00:0${i}`, stdD('A1', 5000, d)])
    const t = expandSession(parse(log(...diff))).tracks[0]
    expect(t.points.map((p) => p.pressureAltitude)).toEqual([4700, 4700, 4750, 4750])
    // a delta change within 1 ft still merges
    const tiny = [0, 1, 2, 3].map((i): [string, string] => [`10:00:0${i}`, stdD('A1', 5000, i === 3 ? -299.5 : -300)])
    expect(parse(log(...tiny)).tracks[0].count).toBe(2)
  })
})
