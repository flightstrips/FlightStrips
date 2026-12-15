import { describe, expect, it } from 'vitest'
import { isApproachSettingsFile, parseApproachPaths, parsePluginCoord, runwayOfApproachName } from './approach'

// Synthetic lines in the shapes real packages use (never real package data).
describe('Ground Radar plugin approach paths', () => {
  it('recognises the settings files by name, in any folder', () => {
    expect(['GRpluginSettings.txt', 'EKXX/Plugins/GRplugin/GRpluginSettings.txt', String.raw`C:\EuroScope\grpluginsettingslocal.TXT`].every(isApproachSettingsFile)).toBe(true)
    expect(['GRpluginStands.txt', 'TopSkySettings.txt', 'MyGRpluginSettings.txt', 'GRpluginSettings.txt.bak', 'session.txt'].some(isApproachSettingsFile)).toBe(false)
  })

  it('reads the ten-field and the eight-field form', () => {
    const { approaches, malformed } = parseApproachPaths(['[EKXX]\nAirportElevation=17\nAppPath=EKXX:22L:55.622764:12.663489:221.7:L:008:3.0:1.5:0.8\nAppPath=ekxx:ILS 04R:55.605538:12.636819:041.7:R:12:3\n'])
    expect(malformed).toBe(0)
    expect(approaches).toEqual([
      { airport: 'EKXX', name: '22L', runway: '22L', lat: 55.622764, lon: 12.663489, courseTrue: 221.7, direction: 'L', endAltFt: 8, angleDeg: 3, xteLeftNm: 1.5, xteRightNm: 0.8 },
      { airport: 'EKXX', name: 'ILS 04R', runway: '04R', lat: 55.605538, lon: 12.636819, courseTrue: 41.7, direction: 'R', endAltFt: 12, angleDeg: 3 },
    ])
  })

  it('reads sector-format coordinates, trailing comments and lines anywhere in the file', () => {
    const text = ['AppPath=BIXX:ILS 19:N063.59.30.760:W022.36.19.558:194:L:161:3   // based on the old ILS', 'Window_APP=1,1,10,10,400,300', '  apppath = BIXX : LOC 01 : N065.37.53.200 : W018.00.40.300 : 035 : r : -7 : 3.45  '].join('\r\n')
    const { approaches, malformed } = parseApproachPaths([text])
    expect(malformed).toBe(0)
    expect(approaches.map((a) => [a.name, a.runway, a.direction, a.endAltFt, a.angleDeg])).toEqual([
      ['ILS 19', '19', 'L', 161, 3],
      ['LOC 01', '01', 'R', -7, 3.45],
    ])
    expect(approaches[0].lat).toBeCloseTo(63 + 59 / 60 + 30.76 / 3600, 9)
    expect(approaches[0].lon).toBeCloseTo(-(22 + 36 / 60 + 19.558 / 3600), 9)
  })

  it('does not read alert settings, and counts lines it cannot read', () => {
    const text = [
      'AppPath_APM=AB:1.0:10.0',
      'AppPath_APM_Vert=20:2.5:3.5',
      'Color_AppPath_Background=30,30,40',
      'AppPath=EKXX:22L:55.6:12.6:221.7:L:8', // too few fields
      'AppPath=EKXX:22L:95.0:12.6:221.7:L:8:3.0', // latitude out of range
      'AppPath=EKXX:22L:55.6:12.6:361:L:8:3.0', // course
      'AppPath=EKXX:22L:55.6:12.6:221.7:X:8:3.0', // direction
      'AppPath=EKXX:22L:55.6:12.6:221.7:L:8:0', // angle
      'AppPath=EKXX:22L:55.6:12.6:221.7:L:8:3.0:1.0', // one limit only
      'AppPath=EKXX::55.6:12.6:221.7:L:8:3.0', // no name
    ].join('\n')
    expect(parseApproachPaths([text])).toEqual({ approaches: [], malformed: 7 })
  })

  it('lets a later file override an approach of the same airport and name', () => {
    const shipped = 'AppPath=EKXX:22L:55.6:12.6:221.7:L:8:3.0\nAppPath=EKXX:04R:55.5:12.5:041.7:R:12:3.0'
    const local = 'AppPath=EKXX:22l:55.6:12.6:221.7:L:8:3.5\nAppPath=EKYY:09:57.0:9.8:083.7:R:6:3.0'
    const { approaches } = parseApproachPaths([shipped, local])
    expect(approaches.map((a) => `${a.airport} ${a.name} ${a.angleDeg}`)).toEqual(['EKXX 22l 3.5', 'EKXX 04R 3', 'EKYY 09 3'])
  })

  it('reads every coordinate format the plugin documents for a latitude or longitude', () => {
    const lat = 55 + 37 / 60 + 21.95 / 3600
    for (const t of ['55.622764', '+55.622764', 'N55.622764', '55.622764N', '55.622764°N']) expect(parsePluginCoord(t, true)).toBeCloseTo(55.622764, 9)
    for (const t of ['N055.37.21.950', '55.37.21.950N', 'N55°37\'21.95"', '55°37\'21.95"N', 'N553721.95', '553721.95N']) expect(parsePluginCoord(t, true)).toBeCloseTo(lat, 9)
    expect(parsePluginCoord('N5537.5', true)).toBeCloseTo(55.625, 9)
    expect(parsePluginCoord("55°37.5'N", true)).toBeCloseTo(55.625, 9)
    expect(parsePluginCoord('-22.605', false)).toBe(-22.605)
    expect(parsePluginCoord('W022.36.19.558', false)).toBeCloseTo(-(22 + 36 / 60 + 19.558 / 3600), 9)
    expect(parsePluginCoord('0223619W', false)).toBeCloseTo(-(22 + 36 / 60 + 19 / 3600), 9)
    expect(parsePluginCoord('E01240', false)).toBeCloseTo(12 + 40 / 60, 9)
    for (const [t, isLat] of [['E55.6', true], ['N12.6', false], ['91', true], ['181', false], ['', true], ['N55.6S', true], ['abc', true], ['-N55', true], ['N-55', true]] as const) {
      expect(parsePluginCoord(t, isLat)).toBeNaN()
    }
  })

  it('finds the runway designator in an approach name', () => {
    expect(['22L', 'ILS 19R', 'RNP 10', 'LOC 01', 'ILS01-Z', 'ILS Y 08C', 'VOR 36'].map(runwayOfApproachName)).toEqual(['22L', '19R', '10', '01', '01', '08C', '36'])
    expect(['CIRCLING', 'ILS 37', 'RNAV 00', 'A380'].map(runwayOfApproachName)).toEqual([undefined, undefined, undefined, undefined])
  })
})
