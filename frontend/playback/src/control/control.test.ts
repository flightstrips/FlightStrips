// @vitest-environment node
import { describe, expect, it } from 'vitest'
import { getAircraftAtTime } from '../core/playback'
import { parseByteChunks, parseRecordingText } from '../core/parser'
import { expandSession } from '../core/trackCodec'
import type { Session } from '../core/types'
import { CONCERNED_LOOKAHEAD_SECONDS, TRANSFERRED_HOLD_SECONDS, controlAt, hasOwnControl } from './control'

const US = 'EKXX_CTR'
const H = (t: string, dir = '>>>>') => `[${t} ${dir} ${US}]`
const hdgWord = (deg: number) => Math.round((deg * 1024) / 360) << 2
const std = (cs: string, alt = 30000) => `@N:${cs}:7000:1:55:12:${alt}:450:${hdgWord(90)}:0`
const cq = (by: string, type: string, cs: string, value?: string | number) => `$CQ${by}:@94835:${type}:${cs}${value === undefined ? '' : `:${value}`}`
const pc = (from: string, type: string, cs: string, value?: string | number) => `#PC${from}:${US}:CCP:${type}:${cs}${value === undefined ? '' : `:${value}`}`
const ho = (from: string, to: string, cs: string) => `$HO${from}:${to}:${cs}`
const ha = (by: string, previous: string, cs: string) => `$HA${by}:${previous}:${cs}`
function log(...entries: [string, ...string[]][]): string {
  return entries.map(([t, ...lines]) => [H(t), ...lines, ''].join('\n')).join('\n')
}
const sessionOf = (text: string): Session => expandSession(parseRecordingText(text, { id: 't', name: 't', importedAt: 1 }))
const T = (clock: string) => {
  const [h, m, s] = clock.split(':').map(Number)
  return h * 3600 + m * 60 + s
}

/** A normal flight through our sector: offered to us, assumed, worked, offered on, accepted by the next sector. */
const THROUGH = log(
  ['18:00:00', std('SAS1')],
  ['18:20:00', pc('EKXX_D_CTR', 'IH', 'SAS1')],
  ['18:30:00', ho('EKXX_D_CTR', US, 'SAS1')],
  ['18:30:40', cq(US, 'HT', 'SAS1', 'EKXX_D_CTR'), ha(US, 'EKXX_D_CTR', 'SAS1')],
  ['18:32:00', cq(US, 'TA', 'SAS1', 38000), cq(US, 'SC', 'SAS1', 'H270'), cq(US, 'SC', 'SAS1', '')],
  ['18:40:00', ho(US, 'ESXX_CTR', 'SAS1')],
  ['18:41:00', cq('ESXX_CTR', 'HT', 'SAS1', US), ha('ESXX_CTR', US, 'SAS1')],
  ['19:00:00', std('SAS1')],
)

describe('tracking and assignment parsing', () => {
  it('reads assume, free, transfer and "I have", and drops repeats that change nothing', () => {
    const s = sessionOf(
      log(
        ['18:00:00', std('SAS1')],
        ['18:00:10', cq(US, 'IT', 'SAS1'), cq(US, 'IT', 'SAS1')],
        ['18:00:20', pc(US, 'IH', 'SAS1'), pc(US, 'IH', 'SAS1')], // state sync of what we already know
        ['18:00:30', ho(US, 'ESXX_CTR', 'SAS1')],
        ['18:00:31', cq(US, 'IT', 'SAS1')], // assuming again cancels the transfer: a change
        ['18:00:40', cq('ESXX_CTR', 'DR', 'SAS1')], // not the tracking controller: ignored
        ['18:00:50', cq(US, 'DR', 'SAS1')],
        ['18:01:00', cq('ESXX_CTR', 'HT', 'SAS1', US), ha('ESXX_CTR', US, 'SAS1')], // broadcast + directed twin
      ),
    )
    expect(s.trackingEvents!.map((e) => [e.time - T('18:00:00'), e.type, e.by, e.peer])).toEqual([
      [10, 'assume', US, undefined],
      [30, 'handoff', US, 'ESXX_CTR'],
      [31, 'assume', US, undefined],
      [50, 'drop', US, undefined],
      [60, 'accept', 'ESXX_CTR', US],
    ])
    expect(s.diagnostics.trackingMessages).toBe(10)
    expect(hasOwnControl(s)).toBe(true)
  })

  it('reads heading, direct, speed, Mach, rate and final level from the scratchpad transport', () => {
    const s = sessionOf(
      log(
        ['18:00:00', std('SAS1')],
        ['18:00:01', cq(US, 'IT', 'SAS1')],
        ['18:00:10', cq(US, 'SC', 'SAS1', 'H310'), cq(US, 'SC', 'SAS1', ''), pc(US, 'SC', 'SAS1', 'H310')],
        ['18:00:20', cq(US, 'SC', 'SAS1', 'TESPI')], // a direct replaces the heading
        ['18:00:30', cq(US, 'SC', 'SAS1', 'M80'), cq(US, 'SC', 'SAS1', '/ASP+/')],
        ['18:00:40', cq(US, 'SC', 'SAS1', 'S250'), cq(US, 'SC', 'SAS1', 'R2000')],
        ['18:00:50', cq(US, 'SC', 'SAS1', 'CH631'), cq(US, 'SC', 'SAS1', 'AAL')],
        ['18:01:00', cq(US, 'SC', 'SAS1', 'H0'), cq(US, 'SC', 'SAS1', 'S0'), cq(US, 'SC', 'SAS1', 'H0')],
        // ground states, plugin keywords and free text are not assignments
        ['18:01:10', ...['CLEA', 'TAXI', 'ARR', 'EXP', 'LINEUP', 'GRP/S/H101', '.C12', 'H400', '/HOLD/ROSBI/'].map((v) => cq(US, 'SC', 'SAS1', v))],
        ['18:01:20', cq('ESXX_CTR', 'SC', 'SAS1', 'H090')], // relayed by a controller who does not track it
        ['18:01:30', cq(US, 'FA', 'SAS1', 36000), pc(US, 'FA', 'SAS1', 36000)],
      ),
    )
    expect(s.assignments!.map((e) => [e.time - T('18:00:00'), e.kind, e.kind === 'direct' ? e.fix : e.value])).toEqual([
      [10, 'heading', 310],
      [20, 'direct', 'TESPI'],
      [30, 'mach', 80],
      [40, 'speed', 250],
      [40, 'rate', 2000],
      [50, 'direct', 'CH631'],
      [50, 'direct', 'AAL'],
      [60, 'speed', null],
      [90, 'finalLevel', 36000],
    ])
    expect(s.assignments!.every((e) => e.by === US)).toBe(true)
    // The hold scratchpad still reaches the hold parser.
    expect(s.holdEvents!.map((e) => e.fix)).toEqual(['ROSBI'])
    const at = (t: number) => controlAt(s, 'SAS1', T('18:00:00') + t)
    expect(at(15)).toMatchObject({ heading: 310 })
    expect(at(25)).toEqual({ state: 'assumed', owner: US, direct: 'TESPI' })
    expect(at(45)).toMatchObject({ direct: 'TESPI', speed: 250, rate: 2000 })
    expect(at(45)).not.toHaveProperty('mach')
    expect(at(100)).toEqual({ state: 'assumed', owner: US, direct: 'AAL', rate: 2000, finalLevel: 36000 })
  })

  it('gives the same result through the byte pre-filter as line by line', async () => {
    const text = THROUGH + '\n' + log(['19:00:01', cq(US, 'ACC', 'SAS1', '{"config":{}}'), cq(US, 'WH', 'SAS1'), pc(US, 'ST', 'SAS1', '1:::')])
    const bytes = await parseByteChunks([new TextEncoder().encode(text.replace(/\n/g, '\r\n'))], { id: 't', name: 't', importedAt: 1 })
    const lines = parseRecordingText(text, { id: 't', name: 't', importedAt: 1 })
    expect(bytes.summary.trackingEvents).toEqual(lines.summary.trackingEvents)
    expect(bytes.summary.assignments).toEqual(lines.summary.assignments)
    expect(bytes.summary.clearedLevels).toEqual(lines.summary.clearedLevels)
    expect(bytes.summary.trackingEvents).toHaveLength(5)
  })
})

describe('sector state timeline', () => {
  const s = sessionOf(THROUGH)
  const at = (clock: string) => controlAt(s, 'SAS1', T(clock))

  it('follows an aircraft through our sector', () => {
    expect(at('18:00:00')).toBeUndefined()
    expect(at('18:14:59')).toBeUndefined()
    // Hindsight: concerned for the lookahead before we take it over.
    expect(T('18:30:40') - CONCERNED_LOOKAHEAD_SECONDS).toBe(T('18:15:40'))
    expect(at('18:15:40')).toEqual({ state: 'concerned' })
    expect(at('18:20:00')).toEqual({ state: 'concerned', owner: 'EKXX_D_CTR' })
    expect(at('18:30:00')).toEqual({ state: 'concerned', owner: 'EKXX_D_CTR', transfer: 'in', peer: 'EKXX_D_CTR' })
    expect(at('18:30:40')).toEqual({ state: 'assumed', owner: US })
    expect(at('18:32:00')).toEqual({ state: 'assumed', owner: US, heading: 270, clearedLevel: 38000 })
    expect(at('18:40:00')).toMatchObject({ state: 'assumed', owner: US, transfer: 'out', peer: 'ESXX_CTR' })
    expect(at('18:41:00')).toMatchObject({ state: 'transferred', owner: 'ESXX_CTR', peer: 'ESXX_CTR', heading: 270 })
    expect(at('18:41:00')).not.toHaveProperty('transfer')
    const expiry = T('18:41:00') + TRANSFERRED_HOLD_SECONDS
    expect(controlAt(s, 'SAS1', expiry - 1)).toMatchObject({ state: 'transferred' })
    expect(controlAt(s, 'SAS1', expiry)).toMatchObject({ state: 'unconcerned', owner: 'ESXX_CTR' })
    expect(controlAt(s, 'OTHER', T('18:35:00'))).toBeUndefined()
  })

  it('is a pure function of time: the same object for an unchanged period, in any order', () => {
    const late = at('18:35:00')
    const early = at('18:16:00')
    expect(at('18:36:00')).toBe(late)
    expect(at('18:17:00')).toBe(early)
  })

  it('attaches the state to playback and treats unknown traffic as unconcerned while we control', () => {
    const two = sessionOf(THROUGH + '\n' + log(['19:00:00', std('DLH2')]))
    const states = getAircraftAtTime(two, T('19:00:00'), false, 0)
    expect(states.map((a) => [a.callsign, a.control?.state])).toEqual([['SAS1', 'unconcerned'], ['DLH2', 'unconcerned']])
  })

  it('frees a track on drop and forgets everything when the pilot disconnects', () => {
    const d = sessionOf(
      log(
        ['18:00:00', std('SAS1')],
        ['18:00:10', cq(US, 'IT', 'SAS1'), cq(US, 'SC', 'SAS1', 'H180'), cq(US, 'TA', 'SAS1', 9000)],
        ['18:05:00', cq(US, 'DR', 'SAS1')],
        ['18:06:00', cq(US, 'IT', 'SAS1')],
        ['18:10:00', '#DPSAS1:1234567'],
        ['18:20:00', '#APSAS1:SERVER:1234567::1:101:2:Pilot', std('SAS1')],
        ['18:40:00', cq(US, 'IT', 'SAS1')],
      ),
    )
    const c = (clock: string) => controlAt(d, 'SAS1', T(clock))
    expect(c('18:00:10')).toEqual({ state: 'assumed', owner: US, heading: 180, clearedLevel: 9000 })
    expect(c('17:59:59')).toEqual({ state: 'concerned' })
    // Freed, then assumed again a minute later: concerned in between.
    expect(c('18:05:00')).toEqual({ state: 'concerned', heading: 180, clearedLevel: 9000 })
    expect(c('18:06:00')).toMatchObject({ state: 'assumed' })
    expect(c('18:10:00')).toEqual({ state: 'unconcerned' })
    // The lookahead of the second connection starts 15 minutes before 18:40, not at the disconnect.
    expect(c('18:24:59')).toEqual({ state: 'unconcerned' })
    expect(c('18:25:00')).toEqual({ state: 'concerned' })
    expect(c('18:40:00')).toEqual({ state: 'assumed', owner: US })
  })

  it('ends a direct when another controller takes the track, and keeps headings and speeds', () => {
    const d = sessionOf(
      log(
        ['18:00:00', std('SAS1')],
        ['18:00:10', cq(US, 'IT', 'SAS1'), cq(US, 'SC', 'SAS1', 'TESPI'), cq(US, 'SC', 'SAS1', 'S250')],
        ['18:05:00', ho(US, 'ESXX_CTR', 'SAS1')],
        ['18:05:30', cq('ESXX_CTR', 'HT', 'SAS1', US)],
        ['18:06:00', cq('ESXX_CTR', 'SC', 'SAS1', 'TESPI')], // the same direct given again by the new controller
      ),
    )
    expect(controlAt(d, 'SAS1', T('18:05:00'))).toMatchObject({ direct: 'TESPI', speed: 250, transfer: 'out' })
    expect(controlAt(d, 'SAS1', T('18:05:30'))).toEqual({ state: 'transferred', owner: 'ESXX_CTR', peer: 'ESXX_CTR', speed: 250 })
    expect(controlAt(d, 'SAS1', T('18:06:00'))).toMatchObject({ direct: 'TESPI' })
  })

  it('keeps a direct across a transfer to us and ends it when our state sync no longer has it', () => {
    const sync = (to: string, ...values: string[]) => [`#PC${US}:${to}:CCP:IH:SAS1`, ...values.map((v) => `#PC${US}:${to}:CCP:SC:SAS1:${v}`)]
    const d = sessionOf(
      log(
        ['18:00:00', std('SAS1')],
        // The previous sector tells us what it has: tracked, direct TUDLO.
        ['18:00:05', pc('EDXX_CTR', 'IH', 'SAS1'), pc('EDXX_CTR', 'SC', 'SAS1', 'TUDLO')],
        ['18:02:00', ho('EDXX_CTR', US, 'SAS1')],
        ['18:02:30', cq(US, 'HT', 'SAS1', 'EDXX_CTR')],
        // We replay our state to two controllers coming into range: the direct is still in force.
        ['18:04:00', ...sync('ESXX_CTR', 'CLEA', 'TUDLO'), ...sync('EKXX_APP', 'CLEA', 'TUDLO')],
        ['18:06:00', cq(US, 'SC', 'SAS1', 'H270'), cq(US, 'SC', 'SAS1', '')],
        ['18:07:00', cq(US, 'SC', 'SAS1', 'KOR'), cq(US, 'SC', 'SAS1', '')],
        ['18:08:00', ...sync('ESXX_CTR', 'CLEA', 'KOR')],
        // KOR passed: EuroScope dropped the direct, so the next sync has none.
        ['18:12:00', ...sync('EKXX_APP', 'CLEA')],
        ['18:13:00', std('SAS1')],
      ),
    )
    expect(d.assignments!.map((e) => [e.time - T('18:00:00'), e.kind, e.fix ?? e.value, e.by, e.sync])).toEqual([
      [5, 'direct', 'TUDLO', 'EDXX_CTR', true],
      [360, 'heading', 270, US, undefined],
      [420, 'direct', 'KOR', US, undefined],
      [720, 'direct', null, US, true],
    ])
    const c = (clock: string) => controlAt(d, 'SAS1', T(clock))
    expect(c('18:01:00')).toEqual({ state: 'concerned', owner: 'EDXX_CTR', direct: 'TUDLO' })
    expect(c('18:05:00')).toEqual({ state: 'assumed', owner: US, direct: 'TUDLO' })
    expect(c('18:06:30')).toEqual({ state: 'assumed', owner: US, heading: 270 })
    expect(c('18:11:59')).toEqual({ state: 'assumed', owner: US, direct: 'KOR' })
    expect(c('18:12:00')).toEqual({ state: 'assumed', owner: US })
  })

  it('does not invent sector states for a recording that never controlled', () => {
    const o = sessionOf(
      log(
        ['18:00:00', std('SAS1'), std('DLH2')],
        ['18:00:10', cq('ESXX_CTR', 'IT', 'SAS1'), cq('ESXX_CTR', 'SC', 'SAS1', 'H090')],
      ),
    )
    expect(hasOwnControl(o)).toBe(false)
    expect(controlAt(o, 'SAS1', T('18:00:10'))).toEqual({ owner: 'ESXX_CTR', heading: 90 })
    const states = getAircraftAtTime(o, T('18:00:10'), false, 0)
    expect(states.map((a) => a.control?.state)).toEqual([undefined, undefined])
    expect(states[1].control).toBeUndefined()
    // Sessions imported before control data existed are untouched.
    const { trackingEvents: _t, assignments: _a, ...old } = o
    expect(getAircraftAtTime(old as Session, T('18:00:10'), false, 0)[0]).not.toHaveProperty('control')
  })

  it('reports vertical speed from the surrounding reports', () => {
    const v = sessionOf(log(['18:00:00', std('SAS1', 10000)], ['18:00:10', std('SAS1', 10500)], ['18:00:20', std('SAS1', 10500)]))
    const vs = (clock: string) => getAircraftAtTime(v, T(clock), false, 0)[0].verticalSpeed
    expect(vs('18:00:05')).toBe(3000)
    expect(vs('18:00:10')).toBe(0)
    expect(vs('18:00:25')).toBe(0)
  })
})
