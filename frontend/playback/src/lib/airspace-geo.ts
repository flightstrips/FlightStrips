import type { FC } from "@/lib/geo"
import type { AirspaceBoundary } from "@/sector/types"
import type { ScopedAirspaceVolume } from "@/separation/airspace"

type Lonlat = [number, number]

export interface AirspaceLineFeature {
  type: "Feature"
  properties: Record<string, never>
  geometry: { type: "LineString"; coordinates: Lonlat[] }
}

export type AirspaceOverlay = FC<AirspaceLineFeature>

export const EMPTY_AIRSPACE_OVERLAY: AirspaceOverlay = { type: "FeatureCollection", features: [] }

/** Pale blue-grey, like radar sector lines: apart from the SID/STAR, hold and separation colours. */
export const AIRSPACE_COLORS = {
  dark: { line: "#9fb7d6" },
  light: { line: "#334e74" },
} as const

const CIRCLE_STEPS = 72
const OFFSET = 1e-6
const EPS = 1e-12

/** Volumes not handed to a higher-priority staffed owner at `time`, as a stable key of their indices. */
export function activeVolumeKey(volumes: readonly ScopedAirspaceVolume[] | undefined, time: number): string {
  if (!volumes?.length) return ""
  const active: number[] = []
  volumes.forEach((v, i) => {
    if (!v.blocked?.some(({ from, to }) => from <= time && time < to)) active.push(i)
  })
  return active.join(",")
}

export function volumesForKey(volumes: readonly ScopedAirspaceVolume[] | undefined, key: string): ScopedAirspaceVolume[] {
  if (!volumes || !key) return []
  return key.split(",").map((i) => volumes[Number(i)]).filter(Boolean)
}

/** Ring vertices in a local plane: longitude scaled by cos(latitude), so offsets are roughly isotropic. */
function ringOf(boundary: AirspaceBoundary, scale: number): [number, number][] {
  let lonlat: Lonlat[]
  if (boundary.kind === "polygon") lonlat = boundary.vertices
  else {
    const dLat = boundary.radiusNm / 60
    const dLon = dLat / Math.max(Math.cos((boundary.lat * Math.PI) / 180), 1e-6)
    lonlat = []
    for (let i = 0; i < CIRCLE_STEPS; i++) {
      const a = (2 * Math.PI * i) / CIRCLE_STEPS
      lonlat.push([boundary.lon + dLon * Math.sin(a), boundary.lat + dLat * Math.cos(a)])
    }
  }
  return lonlat.map(([lon, lat]) => [lon * scale, lat])
}

/** Parameters along a->b (strictly inside 0..1) where c->d crosses or overlaps it. */
function splits(ax: number, ay: number, bx: number, by: number, cx: number, cy: number, dx: number, dy: number, out: number[]) {
  const rx = bx - ax, ry = by - ay
  const sx = dx - cx, sy = dy - cy
  const denom = rx * sy - ry * sx
  const qx = cx - ax, qy = cy - ay
  const len2 = rx * rx + ry * ry
  if (len2 === 0) return
  const scale = Math.sqrt(len2) * Math.sqrt(sx * sx + sy * sy)
  if (Math.abs(denom) <= EPS * scale) {
    // Parallel: only collinear overlaps split, at the other segment's endpoints.
    if (Math.abs(qx * ry - qy * rx) > EPS * len2 * 1e3) return
    for (const t of [(qx * rx + qy * ry) / len2, ((dx - ax) * rx + (dy - ay) * ry) / len2]) {
      if (t > 1e-9 && t < 1 - 1e-9) out.push(t)
    }
    return
  }
  const t = (qx * sy - qy * sx) / denom
  const u = (qx * ry - qy * rx) / denom
  if (t > 1e-9 && t < 1 - 1e-9 && u >= -1e-9 && u <= 1 + 1e-9) out.push(t)
}

const keyOf = (x: number, y: number) => `${x.toFixed(9)},${y.toFixed(9)}`

/**
 * Lateral outline of the union of the volumes: edges shared by two volumes, or inside another volume, are dropped, so
 * stacked and adjacent volumes read as one area.
 */
export function buildAirspaceOutline(volumes: readonly { boundary: AirspaceBoundary }[]): AirspaceOverlay {
  if (!volumes.length) return EMPTY_AIRSPACE_OVERLAY
  let latSum = 0, latCount = 0
  for (const { boundary: b } of volumes) {
    if (b.kind === "circle") {
      latSum += b.lat
      latCount++
    } else for (const [, lat] of b.vertices) {
      latSum += lat
      latCount++
    }
  }
  const scale = Math.cos(((latSum / Math.max(latCount, 1)) * Math.PI) / 180) || 1
  const rings = volumes.map((v) => ringOf(v.boundary, scale)).filter((r) => r.length >= 3)

  // Every ring edge, flat, with a uniform grid over them for intersection candidates and point-in-union ray casts.
  const edgeCount = rings.reduce((n, r) => n + r.length, 0)
  const ax = new Float64Array(edgeCount), ay = new Float64Array(edgeCount)
  const bx = new Float64Array(edgeCount), by = new Float64Array(edgeCount)
  const ringOfEdge = new Int32Array(edgeCount)
  let minX = Infinity, maxX = -Infinity, minY = Infinity, maxY = -Infinity
  let e = 0
  rings.forEach((r, ri) => {
    for (let i = 0; i < r.length; i++, e++) {
      ;[ax[e], ay[e]] = r[i]
      ;[bx[e], by[e]] = r[(i + 1) % r.length]
      ringOfEdge[e] = ri
      minX = Math.min(minX, ax[e])
      maxX = Math.max(maxX, ax[e])
      minY = Math.min(minY, ay[e])
      maxY = Math.max(maxY, ay[e])
    }
  })
  const size = Math.max(1, Math.ceil(Math.sqrt(edgeCount)))
  const cellW = (maxX - minX) / size || 1, cellH = (maxY - minY) / size || 1
  const col = (x: number) => Math.min(size - 1, Math.max(0, Math.floor((x - minX) / cellW)))
  const row = (y: number) => Math.min(size - 1, Math.max(0, Math.floor((y - minY) / cellH)))
  const cells: number[][] = Array.from({ length: size * size }, () => [])
  const rows: number[][] = Array.from({ length: size }, () => [])
  for (let k = 0; k < edgeCount; k++) {
    const c0 = col(Math.min(ax[k], bx[k])), c1 = col(Math.max(ax[k], bx[k]))
    const r0 = row(Math.min(ay[k], by[k])), r1 = row(Math.max(ay[k], by[k]))
    for (let r = r0; r <= r1; r++) {
      rows[r].push(k)
      for (let c = c0; c <= c1; c++) cells[r * size + c].push(k)
    }
  }

  const parity = new Uint8Array(rings.length)
  const touched: number[] = []
  const inUnion = (x: number, y: number) => {
    if (y < minY || y > maxY || x > maxX) return false
    for (const k of rows[row(y)]) {
      const y1 = ay[k], y2 = by[k]
      if ((y1 > y) !== (y2 > y) && x < ax[k] + ((bx[k] - ax[k]) * (y - y1)) / (y2 - y1)) {
        const ri = ringOfEdge[k]
        if (!parity[ri]) touched.push(ri)
        parity[ri] ^= 1
      }
    }
    let inside = false
    for (const ri of touched) {
      inside ||= parity[ri] === 1
      parity[ri] = 0
    }
    touched.length = 0
    return inside
  }

  const seen = new Int32Array(edgeCount).fill(-1)
  const pieces = new Map<string, [number, number, number, number]>()
  for (let k = 0; k < edgeCount; k++) {
    const x0 = ax[k], y0 = ay[k], x9 = bx[k], y9 = by[k]
    if (x0 === x9 && y0 === y9) continue
    const west = Math.min(x0, x9), east = Math.max(x0, x9), south = Math.min(y0, y9), north = Math.max(y0, y9)
    const ts = [0, 1]
    for (let r = row(south); r <= row(north); r++) {
      for (let c = col(west); c <= col(east); c++) {
        for (const j of cells[r * size + c]) {
          if (j === k || seen[j] === k) continue
          seen[j] = k
          const cx = ax[j], cy = ay[j], dx = bx[j], dy = by[j]
          if (Math.max(cx, dx) < west || Math.min(cx, dx) > east || Math.max(cy, dy) < south || Math.min(cy, dy) > north) continue
          splits(x0, y0, x9, y9, cx, cy, dx, dy, ts)
        }
      }
    }
    ts.sort((a, b) => a - b)
    const len = Math.hypot(x9 - x0, y9 - y0)
    const nx = (-(y9 - y0) / len) * OFFSET, ny = ((x9 - x0) / len) * OFFSET
    for (let s = 0; s + 1 < ts.length; s++) {
      if (ts[s + 1] - ts[s] < 1e-9) continue
      const x1 = x0 + (x9 - x0) * ts[s], y1 = y0 + (y9 - y0) * ts[s]
      const x2 = x0 + (x9 - x0) * ts[s + 1], y2 = y0 + (y9 - y0) * ts[s + 1]
      const k1 = keyOf(x1, y1), k2 = keyOf(x2, y2)
      const key = k1 < k2 ? `${k1}|${k2}` : `${k2}|${k1}`
      if (pieces.has(key)) continue
      const mx = (x1 + x2) / 2, my = (y1 + y2) / 2
      const left = inUnion(mx + nx, my + ny)
      const right = inUnion(mx - nx, my - ny)
      pieces.set(key, left !== right ? [x1, y1, x2, y2] : [NaN, NaN, NaN, NaN])
    }
  }

  // Chain the boundary pieces into lines (round joins instead of overlapping caps at every vertex).
  const edges = [...pieces.values()].filter((e) => !Number.isNaN(e[0]))
  const at = new Map<string, number[]>()
  edges.forEach(([x1, y1, x2, y2], i) => {
    for (const k of [keyOf(x1, y1), keyOf(x2, y2)]) {
      const list = at.get(k)
      if (list) list.push(i)
      else at.set(k, [i])
    }
  })
  const used = new Uint8Array(edges.length)
  const toLonlat = (x: number, y: number): Lonlat => [x / scale, y]
  const features: AirspaceLineFeature[] = []
  const extend = (line: [number, number][]) => {
    for (;;) {
      const [x, y] = line[line.length - 1]
      const next = at.get(keyOf(x, y))?.find((i) => !used[i])
      if (next === undefined) return
      used[next] = 1
      const [x1, y1, x2, y2] = edges[next]
      line.push(keyOf(x1, y1) === keyOf(x, y) ? [x2, y2] : [x1, y1])
    }
  }
  for (let i = 0; i < edges.length; i++) {
    if (used[i]) continue
    used[i] = 1
    const [x1, y1, x2, y2] = edges[i]
    const fwd: [number, number][] = [[x1, y1], [x2, y2]]
    extend(fwd)
    const back: [number, number][] = [[x1, y1]]
    extend(back)
    const coords = [...back.slice(1).reverse(), ...fwd]
    features.push({ type: "Feature", properties: {}, geometry: { type: "LineString", coordinates: coords.map(([x, y]) => toLonlat(x, y)) } })
  }
  return { type: "FeatureCollection", features }
}
