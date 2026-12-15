import { isLatToken, isLonToken, parseCoord } from './geo.ts'
import type { AirspaceBoundary, AirspaceStation, AirspaceVolume, NavPoint, SectorAirspace } from './types.ts'

type Coord = [lon: number, lat: number]

interface VolumeDefinition {
  floorFt: number
  ceilingFt: number
  owners: string[]
  borders: string[]
}

function coord(lat: string, lon: string): Coord | undefined {
  if (!isLatToken(lat) || !isLonToken(lon)) return
  const y = parseCoord(lat)
  const x = parseCoord(lon)
  if (Math.abs(y) <= 90 && Math.abs(x) <= 180) return [x, y]
}

const samePoint = (a: Coord, b: Coord) => a[0] === b[0] && a[1] === b[1]

/** BORDER lists the segments in order. Either endpoint of a segment may join the previous one. */
function joinBorder(lines: Coord[][], reverseFirst: boolean): Coord[] | undefined {
  const vertices = lines[0].slice()
  if (reverseFirst) vertices.reverse()
  for (const line of lines.slice(1)) {
    const end = vertices[vertices.length - 1]
    if (samePoint(end, line[0])) {
      for (let i = 1; i < line.length; i++) vertices.push(line[i])
    } else if (samePoint(end, line[line.length - 1])) {
      for (let i = line.length - 2; i >= 0; i--) vertices.push(line[i])
    } else return
  }
  if (vertices.length < 4 || !samePoint(vertices[0], vertices[vertices.length - 1])) return
  vertices.pop()
  return vertices
}

export function parseAirspace(lines: string[], navPoints: NavPoint[]): { airspace: SectorAirspace; invalid: number } {
  const labels = new Map<string, string>()
  const stations: AirspaceStation[] = []
  const segments = new Map<string, Coord[]>()
  const circles = new Map<string, AirspaceBoundary>()
  const definitions: VolumeDefinition[] = []
  let section = ''
  let segment: Coord[] | undefined
  let volume: VolumeDefinition | undefined
  for (const raw of lines) {
    const line = raw.split(';', 1)[0].trim()
    if (!line) continue
    const header = /^\[([^\]]+)\]/.exec(line)
    if (header) {
      section = header[1].trim().toUpperCase()
      segment = undefined
      volume = undefined
      continue
    }
    if (section !== 'POSITIONS' && section !== 'AIRSPACE') continue
    const [tag, ...fields] = line.split(':').map((field) => field.trim())
    if (section === 'POSITIONS') {
      const id = fields[2]?.toUpperCase()
      if (!id) continue
      if (!labels.has(id)) labels.set(id, tag)
      const frequencyKHz = Math.round(Number(fields[1]) * 1000)
      if (!Number.isFinite(frequencyKHz)) continue
      const patterns = []
      for (const [prefix, suffix] of [[fields[4], fields[5]], [fields[6], fields[7]]]) {
        if (prefix && suffix && prefix !== '-' && suffix !== '-') {
          patterns.push({ prefix: prefix.toUpperCase(), suffix: suffix.toUpperCase() })
        }
      }
      stations.push({ positionId: id, callsign: tag.toUpperCase(), frequencyKHz, patterns })
      continue
    }
    const [id = '', second = '', third = '', fourth] = fields
    switch (tag.toUpperCase()) {
      case 'SECTORLINE':
        segment = []
        segments.set(id.toUpperCase(), segment)
        volume = undefined
        break
      case 'CIRCLE_SECTORLINE': {
        segment = undefined
        volume = undefined
        const nav = fourth === undefined ? navPoints.find((p) => p.name === second.toUpperCase()) : undefined
        const center = fourth === undefined ? nav && [nav.lon, nav.lat] : coord(second, third)
        const radiusNm = Number(fourth ?? third)
        if (center && Number.isFinite(radiusNm) && radiusNm > 0) {
          circles.set(id.toUpperCase(), { kind: 'circle', lon: center[0], lat: center[1], radiusNm })
        }
        break
      }
      case 'COORD': {
        const point = coord(id, second)
        if (point) segment?.push(point)
        else if (segment) {
          // A missing vertex can move a boundary. Leave the line unusable.
          segment.length = 0
          segment = undefined
        }
        break
      }
      case 'SECTOR':
        segment = undefined
        volume = { floorFt: second ? Number(second) : NaN, ceilingFt: third ? Number(third) : NaN, owners: [], borders: [] }
        definitions.push(volume)
        break
      case 'OWNER':
        volume?.owners.push(...fields.filter(Boolean).map((field) => field.toUpperCase()))
        break
      case 'BORDER':
        volume?.borders.push(...fields.filter(Boolean).map((field) => field.toUpperCase()))
        break
      case 'MSAW':
        segment = undefined
        volume = undefined
        break
    }
  }

  const volumes: AirspaceVolume[] = []
  let invalid = 0
  for (const { floorFt, ceilingFt, owners, borders } of definitions) {
    if (!owners.length) continue
    if (!Number.isFinite(floorFt) || !Number.isFinite(ceilingFt) || floorFt >= ceilingFt || !borders.length) {
      invalid++
      continue
    }
    let boundary = borders.length === 1 ? circles.get(borders[0]) : undefined
    if (!boundary) {
      const lines = borders.map((id) => segments.get(id) ?? [])
      if (lines.every((line) => line.length >= 2)) {
        const vertices = joinBorder(lines, false) ?? joinBorder(lines, true)
        if (vertices) boundary = { kind: 'polygon', vertices }
      }
    }
    if (boundary) volumes.push({ floorFt, ceilingFt, owners, boundary })
    else invalid++
  }
  const positions = [...new Set(volumes.flatMap((v) => v.owners))]
    .map((id) => ({ id, label: labels.get(id) || id }))
    .sort((a, b) => a.label.localeCompare(b.label) || a.id.localeCompare(b.id))
  return { airspace: { positions, volumes, stations }, invalid }
}
