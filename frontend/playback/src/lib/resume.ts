/**
 * Where the user left off, so a refresh or the next visit continues there: the playhead and the map view per session, and
 * the playback speed (which belongs to the viewer, not to one session).
 *
 * In localStorage on purpose: the write must land while the page is being torn down (`pagehide`), and the value must be
 * known the moment a session opens, before the playhead and the map are placed. IndexedDB can promise neither. Storage can
 * throw; every failure just means the session opens at its start.
 */
export const RESUME_KEY = "session-viewer:resume:v1"

/** Sessions remembered at once; the ones saved longest ago are dropped first. */
export const MAX_RESUME_SESSIONS = 20

export interface MapCamera {
  /** [lon, lat] */
  center: [number, number]
  zoom: number
  bearing: number
}

/** The timeline a position was saved on (the engine's range, seconds). */
export interface ResumeRange {
  start: number
  end: number
}

export interface ResumePoint {
  /** Playhead on the session clock, seconds, inside the range it was saved on. */
  time: number
  /** Absent when the map never showed this session (it is then fitted to the traffic as usual). */
  camera?: MapCamera
}

interface StoredPoint extends ResumePoint {
  /** [start, end] of the timeline `time` belongs to. */
  range: [number, number]
  /** Wall clock (ms) of the last save: the order in which sessions are forgotten. */
  at: number
}

interface ResumeStore {
  speed?: number
  sessions: Record<string, StoredPoint>
}

export interface ResumeSnapshot {
  speed: number
  /** The open session, or null when none is open (only the speed is written). */
  session: { id: string; time: number; range: ResumeRange; camera: MapCamera | null } | null
}

const MIN_SPEED = 1
const MAX_SPEED = 1000
const MAX_ZOOM = 24
/** Two ranges this close (seconds) are the same timeline. */
const RANGE_TOLERANCE = 0.001

const finite = (v: unknown): v is number => typeof v === "number" && Number.isFinite(v)

function safeLocal(): Storage | undefined {
  try {
    return typeof localStorage !== "undefined" ? localStorage : undefined
  } catch {
    return undefined
  }
}

function sanitizeCamera(v: unknown): MapCamera | undefined {
  const c = (v && typeof v === "object" ? v : {}) as Partial<MapCamera>
  const center = c.center as unknown
  if (!Array.isArray(center) || center.length !== 2) return undefined
  const [lon, lat] = center as unknown[]
  if (!finite(lon) || !finite(lat) || Math.abs(lon) > 180 || Math.abs(lat) > 90) return undefined
  if (!finite(c.zoom) || c.zoom < 0 || c.zoom > MAX_ZOOM) return undefined
  return { center: [lon, lat], zoom: c.zoom, bearing: finite(c.bearing) ? c.bearing : 0 }
}

function sanitizePoint(v: unknown): StoredPoint | undefined {
  const p = (v && typeof v === "object" ? v : {}) as Partial<StoredPoint>
  const range = p.range as unknown
  if (!finite(p.time) || !Array.isArray(range) || range.length !== 2) return undefined
  const [start, end] = range as unknown[]
  if (!finite(start) || !finite(end)) return undefined
  const camera = sanitizeCamera(p.camera)
  return { time: p.time, range: [start, end], ...(camera ? { camera } : {}), at: finite(p.at) ? p.at : 0 }
}

function sanitizeSpeed(v: unknown): number | undefined {
  return finite(v) && v >= MIN_SPEED && v <= MAX_SPEED ? v : undefined
}

function read(storage: Pick<Storage, "getItem"> | undefined): ResumeStore {
  const store: ResumeStore = { sessions: {} }
  try {
    const raw = storage?.getItem(RESUME_KEY)
    if (!raw) return store
    const p = JSON.parse(raw) as Partial<ResumeStore> | null
    if (!p || typeof p !== "object") return store
    const speed = sanitizeSpeed(p.speed)
    if (speed !== undefined) store.speed = speed
    if (p.sessions && typeof p.sessions === "object") {
      for (const [id, v] of Object.entries(p.sessions)) {
        const point = sanitizePoint(v)
        if (point) store.sessions[id] = point
      }
    }
  } catch {
    /* unreadable: start from nothing */
  }
  return store
}

function write(store: ResumeStore, storage: Pick<Storage, "setItem"> | undefined) {
  try {
    storage?.setItem(RESUME_KEY, JSON.stringify(store))
  } catch {
    /* storage unavailable or full: the position simply is not remembered */
  }
}

/**
 * Where `sessionId` was left, or null when it was never saved. A position saved on another timeline is not returned: the
 * same id can come back with different content (a desktop recording whose log was attached, replaced or realigned), and
 * the old playhead and map view say nothing about it.
 */
export function loadResume(sessionId: string, range: ResumeRange, storage: Pick<Storage, "getItem"> | undefined = safeLocal()): ResumePoint | null {
  const sessions = read(storage).sessions
  if (!Object.hasOwn(sessions, sessionId)) return null
  const { time, camera, range: saved } = sessions[sessionId]
  if (Math.abs(saved[0] - range.start) > RANGE_TOLERANCE || Math.abs(saved[1] - range.end) > RANGE_TOLERANCE) return null
  return camera ? { time, camera } : { time }
}

/** The playback speed that was last in use, or null when none was saved. */
export function loadResumeSpeed(storage: Pick<Storage, "getItem"> | undefined = safeLocal()): number | null {
  return read(storage).speed ?? null
}

/**
 * Write the speed and, when a session is open, its position. A null camera (the map is not showing this session yet) keeps
 * the camera stored earlier instead of erasing it.
 */
export function saveResume(snapshot: ResumeSnapshot, storage: Pick<Storage, "getItem" | "setItem"> | undefined = safeLocal(), now = Date.now()) {
  const store = read(storage)
  const speed = sanitizeSpeed(snapshot.speed)
  if (speed !== undefined) store.speed = speed
  const s = snapshot.session
  if (s && finite(s.time) && finite(s.range.start) && finite(s.range.end)) {
    const previous = Object.hasOwn(store.sessions, s.id) ? store.sessions[s.id] : undefined
    const sameTimeline = !!previous && Math.abs(previous.range[0] - s.range.start) <= RANGE_TOLERANCE && Math.abs(previous.range[1] - s.range.end) <= RANGE_TOLERANCE
    const camera = sanitizeCamera(s.camera) ?? (sameTimeline ? previous?.camera : undefined)
    store.sessions[s.id] = { time: s.time, range: [s.range.start, s.range.end], ...(camera ? { camera } : {}), at: now }
    const ids = Object.keys(store.sessions)
    if (ids.length > MAX_RESUME_SESSIONS) {
      ids.sort((a, b) => store.sessions[b].at - store.sessions[a].at)
      for (const id of ids.slice(MAX_RESUME_SESSIONS)) delete store.sessions[id]
    }
  }
  write(store, storage)
}

/** Forget a session's position (the session was deleted). */
export function removeResume(sessionId: string, storage: Pick<Storage, "getItem" | "setItem"> | undefined = safeLocal()) {
  const store = read(storage)
  if (!Object.hasOwn(store.sessions, sessionId)) return
  delete store.sessions[sessionId]
  write(store, storage)
}
