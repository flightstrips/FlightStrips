import type { AircraftTrack, Session } from "@/core/types"

function span(track: AircraftTrack): [number, number] {
  const first = track.points[0]?.time ?? Infinity
  return [first, Math.max(track.points.at(-1)?.time ?? -Infinity, track.endTime ?? -Infinity)]
}

/**
 * A late radar report can rebuild a live session's tracks with other ids (a late disconnect splits a connection, a late
 * report starts one earlier and renumbers that callsign's later connections). Maps a track id of `previous` to the same
 * aircraft's track in `next`: the track of that callsign that holds the old track's newest point (where the aircraft
 * was last seen), then the one sharing the most time with it, then the nearest in time; the same id wins a tie, so an
 * ordinary update keeps every id. Null when the aircraft is gone.
 */
export function carryTrackIds(previous: Session, next: Session): (id: string) => string | null {
  const before = new Map(previous.tracks.map((track) => [track.id, track]))
  const byCallsign = new Map<string, AircraftTrack[]>()
  for (const track of next.tracks) {
    const list = byCallsign.get(track.callsign)
    if (list) list.push(track)
    else byCallsign.set(track.callsign, [track])
  }
  return (id) => {
    const old = before.get(id)
    if (!old) return next.tracks.some((track) => track.id === id) ? id : null
    const [from, to] = span(old)
    let best: AircraftTrack | null = null
    let bestScore = -Infinity
    for (const track of byCallsign.get(old.callsign) ?? []) {
      const [start, end] = span(track)
      const overlap = Math.min(to, end) - Math.max(from, start)
      // Holding the newest point ranks first, then shared time, then closeness (a negative gap).
      const score = (start <= to && to <= end ? 1e12 : 0) + (overlap >= 0 ? overlap : overlap - 1e9)
      if (score > bestScore || (score === bestScore && track.id === id)) {
        best = track
        bestScore = score
      }
    }
    return best?.id ?? null
  }
}
