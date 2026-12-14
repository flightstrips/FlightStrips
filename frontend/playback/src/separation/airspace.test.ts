import { describe, expect, it } from 'vitest'
import type { ControllerPresence, Session } from '../core/types'
import type { SectorAirspace } from '../sector/types'
import { recordedPositionFor } from './airspace'

const presence = (frequencyKHz = 136555, callsign = 'EKDK_CTR'): ControllerPresence =>
  ({ callsign, frequencyKHz, from: 100, to: 200 })
const recording = (controllerPresence = [presence()]): Pick<Session, 'recorderCallsigns' | 'controllerPresence'> =>
  ({ recorderCallsigns: ['EKDK_CTR'], controllerPresence })
const airspace = (): SectorAirspace => ({
  positions: [{ id: 'UN', label: 'EKDK_UN_CTR' }, { id: 'N', label: 'EKDK_N_CTR' }],
  stations: [
    { positionId: 'UN', callsign: 'EKDK_UN_CTR', frequencyKHz: 136555, patterns: [{ prefix: 'EKDK', suffix: 'CTR' }] },
    { positionId: 'N', callsign: 'EKDK_N_CTR', frequencyKHz: 134680, patterns: [{ prefix: 'EKDK', suffix: 'CTR' }] },
  ],
  volumes: [{ floorFt: 0, ceilingFt: 66000, owners: ['UN', 'N'], boundary: { kind: 'circle', lat: 55, lon: 12, radiusNm: 50 } }],
})

describe('recordedPositionFor', () => {
  it('matches the local login by callsign pattern and frequency, ignoring other controllers', () => {
    expect(recordedPositionFor(airspace(), recording([presence(), presence(134680, 'EKDK_N_CTR')]))).toBe('UN')
  })

  it('matches exact callsigns even when the station has no callsign patterns', () => {
    const sector = airspace()
    sector.stations![0].callsign = 'EKDK_CTR'
    sector.stations![0].patterns = []
    expect(recordedPositionFor(sector, recording())).toBe('UN')
    // An exact callsign alone cannot override a mismatched working frequency.
    expect(recordedPositionFor(sector, recording([presence(123450)]))).toBeUndefined()
  })

  it('accepts reconnects and frequency changes that still identify the same position', () => {
    const sector = airspace()
    sector.stations!.push({ ...sector.stations![0], frequencyKHz: 136560 })
    expect(recordedPositionFor(sector, recording([presence(), presence(), presence(136560)]))).toBe('UN')
  })

  it.each([134680, 123450])('leaves scope open when a later frequency (%i) changes position or is unknown', (frequency) => {
    expect(recordedPositionFor(airspace(), recording([presence(), presence(frequency)]))).toBeUndefined()
  })

  it('rejects ambiguous positions sharing a frequency and unrelated callsigns sharing a frequency', () => {
    const sector = airspace()
    sector.stations![1].frequencyKHz = 136555
    expect(recordedPositionFor(sector, recording())).toBeUndefined()
    expect(recordedPositionFor(airspace(), { ...recording([presence(136555, 'OTHER_CTR')]), recorderCallsigns: ['OTHER_CTR'] })).toBeUndefined()
  })

  it.each([
    null,
    {}, // Older import.
    { ...recording(), recorderCallsigns: [] },
    { ...recording(), recorderCallsigns: ['EKDK_CTR', 'EKCH_APP'] },
    { recorderCallsigns: ['EKDK_CTR'] },
    recording([]),
    recording([presence(134680, 'EKDK_N_CTR')]),
  ])('does not guess when the recording lacks one identifiable working login (%j)', (session) => {
    expect(recordedPositionFor(airspace(), session)).toBeUndefined()
  })

  it('requires sector station metadata and usable coverage for the matched position', () => {
    expect(recordedPositionFor(undefined, recording())).toBeUndefined()
    expect(recordedPositionFor({ ...airspace(), stations: undefined }, recording())).toBeUndefined()
    expect(recordedPositionFor({ ...airspace(), volumes: [] }, recording())).toBeUndefined()
    expect(recordedPositionFor({ ...airspace(), positions: [] }, recording())).toBeUndefined()
  })
})
