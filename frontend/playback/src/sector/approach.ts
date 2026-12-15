/**
 * Approach paths from the Ground Radar plugin's settings file (`GRpluginSettings.txt`, shipped in full sector packages).
 * EuroScope's Approach Path Window is drawn from these lines; the sector files themselves carry no ILS data.
 *
 *   AppPath=Icao:Name:EndLat:EndLon:InbdCrsT:Direction:EndAlt:VertAngle[:XTElimitL:XTElimitR]
 *
 * (Ground Radar plugin Developer Guide, "Approach path definitions".) The approach is a straight line at a constant
 * vertical angle leading to the end point. Lines may be anywhere in the file; `AppPath_APM*` lines are alert settings and
 * are not read. Pure, Node-runnable.
 */
import type { ApproachPath } from './types'

/** `GRpluginSettings.txt` or `GRpluginSettingsLocal.txt`, in any folder, any case. */
export function isApproachSettingsFile(name: string): boolean {
  return /(^|[\\/])GRpluginSettings(Local)?\.txt$/i.test(name)
}

const HEMI = '[NSEW]'

/**
 * One latitude or longitude in the formats the plugin accepts: decimal degrees (`55.622764`, `-22.6`, `N55.6`, `55.6N`),
 * the sector file format (`N063.57.52.120`), degree signs (`63°57'52.1"N`) and the zero-padded compact forms
 * (`N6357`, `0223619W`). Returns NaN when the token is none of these or out of range.
 */
export function parsePluginCoord(token: string, isLat: boolean): number {
  const t = token.trim().toUpperCase().replace(/\s+/g, '')
  const m = new RegExp(`^(${HEMI})?(.*?)(${HEMI})?$`).exec(t)
  if (!m) return NaN
  const letter = m[1] ?? m[3]
  if (m[1] && m[3]) return NaN
  if (letter && (isLat ? !/[NS]/.test(letter) : !/[EW]/.test(letter))) return NaN
  const body = m[2]
  let value: number | undefined
  let x: RegExpExecArray | null
  if ((x = /^(\d{1,3})\.(\d{1,2})\.(\d{1,2}(?:\.\d+)?)$/.exec(body))) {
    // d.m.s (sector file format)
    value = Number(x[1]) + Number(x[2]) / 60 + Number(x[3]) / 3600
  } else if ((x = /^(\d{1,3}(?:\.\d+)?)°(?:(\d{1,2}(?:\.\d+)?)'(?:(\d{1,2}(?:\.\d+)?)")?)?$/.exec(body))) {
    value = Number(x[1]) + Number(x[2] ?? 0) / 60 + Number(x[3] ?? 0) / 3600
  } else if ((x = /^([+-]?)(\d+)(\.\d+)?$/.exec(body))) {
    const digits = x[2].length
    const degDigits = isLat ? 2 : 3
    const frac = x[3] ?? ''
    if (letter && !x[1] && digits === degDigits + 2) {
      // ddmm / dddmm
      value = Number(x[2].slice(0, degDigits)) + Number(x[2].slice(degDigits) + frac) / 60
    } else if (letter && !x[1] && digits === degDigits + 4) {
      // ddmmss / dddmmss
      value = Number(x[2].slice(0, degDigits)) + Number(x[2].slice(degDigits, degDigits + 2)) / 60 + Number(x[2].slice(degDigits + 2) + frac) / 3600
    } else if (digits <= 3) {
      if (x[1] && letter) return NaN
      value = Number(x[2] + frac) * (x[1] === '-' ? -1 : 1)
    }
  }
  if (value === undefined || !Number.isFinite(value)) return NaN
  if (letter === 'S' || letter === 'W') value = -value
  return Math.abs(value) <= (isLat ? 90 : 180) ? value : NaN
}

const num = (s: string | undefined, min: number, max: number): number | undefined => {
  if (s === undefined || !/^[+-]?\d+(\.\d+)?$/.test(s)) return undefined
  const v = Number(s)
  return v >= min && v <= max ? v : undefined
}

/** The runway designator an approach name ends with: "22L" -> "22L", "ILS 19R" -> "19R", "RNP 10" -> "10", "ILS01-Z" -> "01". */
export function runwayOfApproachName(name: string): string | undefined {
  const all = [...name.toUpperCase().matchAll(/(?<![0-9])(0[1-9]|[12][0-9]|3[0-6])([LRC]?)(?![0-9A-Z])/g)]
  const last = all[all.length - 1]
  return last ? last[1] + last[2] : undefined
}

export interface ApproachParseResult {
  approaches: ApproachPath[]
  /** `AppPath=` lines that could not be read. */
  malformed: number
}

/**
 * Every readable `AppPath=` line of the given settings files, in order. A later line with the same airport and name
 * replaces an earlier one (so `GRpluginSettingsLocal.txt`, passed last, overrides the shipped file).
 */
export function parseApproachPaths(texts: readonly string[]): ApproachParseResult {
  const byKey = new Map<string, ApproachPath>()
  let malformed = 0
  for (const text of texts) {
    for (const raw of text.split(/\r?\n/)) {
      const line = raw.replace(/\/\/.*$/, '').trim()
      const eq = line.indexOf('=')
      if (eq < 0 || line.slice(0, eq).trim().toLowerCase() !== 'apppath') continue
      const f = line.slice(eq + 1).split(':').map((s) => s.trim())
      const airport = (f[0] ?? '').toUpperCase()
      const name = f[1] ?? ''
      const lat = parsePluginCoord(f[2] ?? '', true)
      const lon = parsePluginCoord(f[3] ?? '', false)
      const courseTrue = num(f[4], 0, 360)
      const direction = (f[5] ?? '').toUpperCase()
      const endAltFt = num(f[6], -999, 99999)
      const angleDeg = num(f[7], 0.1, 89.9)
      const hasLimits = f.length >= 10
      const xteLeftNm = hasLimits ? num(f[8], 0.1, 99.9) : undefined
      const xteRightNm = hasLimits ? num(f[9], 0.1, 99.9) : undefined
      if (
        (f.length !== 8 && f.length !== 10) ||
        !/^[A-Z0-9]{3,4}$/.test(airport) ||
        name === '' ||
        Number.isNaN(lat) ||
        Number.isNaN(lon) ||
        courseTrue === undefined ||
        (direction !== 'L' && direction !== 'R') ||
        endAltFt === undefined ||
        angleDeg === undefined ||
        (hasLimits && (xteLeftNm === undefined || xteRightNm === undefined))
      ) {
        malformed++
        continue
      }
      const a: ApproachPath = { airport, name, lat, lon, courseTrue: courseTrue % 360, direction, endAltFt, angleDeg }
      const runway = runwayOfApproachName(name)
      if (runway) a.runway = runway
      if (xteLeftNm !== undefined && xteRightNm !== undefined) {
        a.xteLeftNm = xteLeftNm
        a.xteRightNm = xteRightNm
      }
      const key = `${airport}|${name.toUpperCase()}`
      // Re-inserting keeps file order for new entries and the original position for overridden ones.
      byKey.set(key, a)
    }
  }
  return { approaches: [...byKey.values()], malformed }
}
