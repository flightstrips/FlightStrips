import type { FeatureCollection, Polygon } from "geojson"
import type { ControllerPresence } from "@/core/types"
import index from "@/data/vatglasses.json"

interface Position {
  pre?: string[] | string
  type: string
  frequency?: string
}

interface RunwayCondition {
  icao: string
  runway: string | string[]
}

interface Area {
  id: string
  owner: string[]
  fua?: unknown[]
  sectors: {
    min?: number
    max?: number
    points: [string, string][]
    runways?: RunwayCondition[]
  }[]
}

interface Region {
  positions: Record<string, Position>
  airspace: Area[]
  airports?: Record<string, { runways?: string[] }>
}

export interface Volume {
  name: string
  owners: string[]
  min: number
  max?: number
  runways: RunwayCondition[]
  ring: [number, number][]
  area: number
}

export interface Coverage {
  volumes: Volume[]
  staffing: (ControllerPresence & { positions: string[] })[]
  defaults: Map<string, string>
  incomplete: boolean
}

export const MAX_SECTOR_LEVEL = 660
export const levelLabel = (level: number) => level === 0 ? "SFC" : `FL${String(level).padStart(3, "0")}`
export type OnlineSectors = FeatureCollection<Polygon, { callsign: string; label: string; detail: string; color: string; showLabel: boolean }>
export const EMPTY_ONLINE_SECTORS: OnlineSectors = { type: "FeatureCollection", features: [] }

const base = `https://raw.githubusercontent.com/vatglasses-project/vatglasses-data/${index.revision}/data/`

async function readFile<Data>(path: string, signal: AbortSignal): Promise<Data> {
  const url = base + path
  const cache = await globalThis.caches?.open("vatglasses").catch(() => undefined)
  const cached = await cache?.match(url).catch(() => undefined)
  if (cached) return cached.json()
  const response = await fetch(url, { signal, credentials: "omit", referrerPolicy: "no-referrer" })
  if (!response.ok) throw new Error(`VATGlasses: HTTP ${response.status}`)
  const data = await response.clone().json()
  await cache?.put(url, response).catch(() => undefined)
  return data
}

async function readRegion(path: string, signal: AbortSignal): Promise<Region> {
  if (!path.endsWith("/")) return readFile<Region>(`${path}.json`, signal)
  const [shapes, positions, owners] = await Promise.all([
    readFile<{ airspace: Record<string, Area>; airports?: Region["airports"] }>(path + "airspace.json", signal),
    readFile<Pick<Region, "positions">>(path + "positions.json", signal),
    readFile<{ airspace: Record<string, string[] | string> }>(path + "ownership/default.json", signal),
  ])
  const airspace = Object.entries(shapes.airspace).map(([id, area]) => ({ ...area, owner: [owners.airspace[id] ?? []].flat() }))
  return { ...positions, airports: shapes.airports, airspace }
}

function degrees(value: string) {
  const digits = Math.abs(Number(value))
  const angle = Math.floor(digits / 10000) + Math.floor(digits / 100) % 100 / 60 + digits % 100 / 3600
  return value.startsWith("-") ? -angle : angle
}

function polygon(points: Area["sectors"][number]["points"]) {
  const ring: [number, number][] = []
  for (const [lat, lon] of points) {
    const latitude = degrees(lat)
    let longitude = degrees(lon)
    if (!(Math.abs(latitude) <= 90 && Math.abs(longitude) <= 180)) return []
    const previous = ring.at(-1)
    if (previous) longitude += 360 * Math.round((previous[0] - longitude) / 360)
    ring.push([longitude, latitude])
  }
  if (ring.length < 3) return []
  if (ring[0][0] !== ring.at(-1)![0] || ring[0][1] !== ring.at(-1)![1]) ring.push(ring[0])
  return ring
}

export async function loadCoverage(presence: ControllerPresence[], signal: AbortSignal): Promise<Coverage> {
  const staffing = presence.map(controller => ({ ...controller, positions: [] as string[] }))
  const byPrefix = new Map<string, typeof staffing>()
  for (const station of staffing) {
    const prefix = station.callsign.split("_")[0]
    if (!byPrefix.has(prefix)) byPrefix.set(prefix, [])
    byPrefix.get(prefix)!.push(station)
  }
  const paths = Object.entries(index.regions).filter(([, prefixes]) => prefixes.split(" ").some(prefix => byPrefix.has(prefix)))
  const regions = await Promise.allSettled(paths.map(([path]) => readRegion(path, signal)))
  signal.throwIfAborted()
  const volumes: Volume[] = []
  const defaults = new Map<string, string>()
  const matched = new Set<string>()
  const areas: Area[] = []
  regions.forEach((result, number) => {
    if (result.status === "rejected") return
    const country = paths[number][0].replace(/\/$/, "")
    const qualify = (id: string) => id.includes("/") ? id : `${country}/${id}`
    const region = result.value
    for (const [id, position] of Object.entries(region.positions)) {
      for (const prefix of [position.pre ?? []].flat()) {
        for (const station of byPrefix.get(prefix) ?? []) {
          if (!station.callsign.endsWith(`_${position.type}`)) continue
          if (position.frequency && Math.round(Number(position.frequency) * 1000) !== station.frequencyKHz) continue
          station.positions.push(qualify(id))
          matched.add(qualify(id))
        }
      }
    }
    for (const area of region.airspace) {
      if (!area.fua?.length) areas.push({ ...area, owner: area.owner.map(qualify) })
    }
    for (const [airport, info] of Object.entries(region.airports ?? {})) {
      if (info.runways?.length) defaults.set(airport, info.runways[0])
    }
  })
  for (const area of areas) {
    const owners = area.owner.filter(id => matched.has(id))
    if (!owners.length) continue
    for (const block of area.sectors) {
      const ring = polygon(block.points)
      if (ring.length < 4) continue
      const size = ring.slice(1).reduce((sum, [lon, lat], index) => sum + ring[index][0] * lat - ring[index][1] * lon, 0)
      volumes.push({ name: area.id, owners, min: block.min ?? 0, max: block.max, runways: block.runways ?? [], ring, area: Math.abs(size) })
    }
  }
  return { volumes, staffing: staffing.filter(station => station.positions.length), defaults, incomplete: regions.some(result => result.status === "rejected") }
}

/**
 * True when every runway condition of `volume` matches the runway in use (`runways`, else the region's default runway).
 * Each default that had to be assumed is added to `assumptions` as "ICAO runway".
 */
export function runwayConditionsHold(volume: Volume, runways: ReadonlyMap<string, string>, defaults: ReadonlyMap<string, string>, assumptions?: Set<string>): boolean {
  return volume.runways.every(({ icao, runway }) => {
    const selected = runways.get(icao) ?? defaults.get(icao)
    if (!runways.has(icao)) assumptions?.add(`${icao} ${selected ?? "unknown"}`)
    return !!selected && [runway].flat().some(choice => selected === choice || selected.replace(/[LCR]$/, "") === choice)
  })
}

/** Airports whose runway in use decides which volumes apply. */
export function coverageAirports(coverage: Coverage): string[] {
  return [...new Set(coverage.volumes.flatMap(volume => volume.runways.map(rule => rule.icao)))]
}

const colors = ["#4696df", "#37af98", "#b383dc", "#d8a044", "#db829d", "#54afcb", "#89b657"]

export function sectorsAt(coverage: Coverage, level: number, active: number[], runways: Map<string, string>) {
  const online = new Map<string, ControllerPresence>()
  for (const number of active) {
    const station = coverage.staffing[number]
    for (const id of station.positions) online.set(id, station)
  }
  const overlay: OnlineSectors = { type: "FeatureCollection", features: [] }
  const assumptions = new Set<string>()
  const largest = new Map<string, { area: number; index: number }>()
  for (const volume of coverage.volumes) {
    if (level < volume.min || level > (volume.max ?? Infinity)) continue
    const owner = volume.owners.find(id => online.has(id))
    if (!owner) continue
    if (!runwayConditionsHold(volume, runways, coverage.defaults, assumptions)) continue
    const { callsign, frequencyKHz } = online.get(owner)!
    const hash = [...callsign].reduce((value, char) => (value * 31 + char.charCodeAt(0)) >>> 0, 0)
    const label = `${callsign}  ${(frequencyKHz / 1000).toFixed(3)}`
    const limits = `${levelLabel(volume.min)}–${volume.max == null || volume.max >= 999 ? "UNL" : levelLabel(volume.max)}`
    if (volume.area > (largest.get(callsign)?.area ?? 0)) largest.set(callsign, { area: volume.area, index: overlay.features.length })
    overlay.features.push({
      type: "Feature", id: hash,
      properties: { callsign, label, detail: `${volume.name} · ${limits}`, color: colors[hash % colors.length], showLabel: false },
      geometry: { type: "Polygon", coordinates: [volume.ring] },
    })
  }
  for (const { index } of largest.values()) overlay.features[index].properties.showLabel = true
  return { overlay, assumptions: [...assumptions] }
}
