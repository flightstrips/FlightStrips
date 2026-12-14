import type { AircraftTrack, Session, SessionSummary, TrackPoint } from "@/lib/core-types"

export function point(time: number, lat: number, lon: number, over: Partial<TrackPoint> = {}): TrackPoint {
  return { time, lat, lon, altitude: 12000, speed: 250, heading: 90, source: "standard", ...over }
}

export function track(id: string, callsign: string, start: number, count = 6, over: Partial<AircraftTrack> = {}): AircraftTrack {
  return {
    id,
    callsign,
    points: Array.from({ length: count }, (_, i) => point(start + i * 10, 55 + i * 0.01, 12 + i * 0.02)),
    ...over,
  }
}

export function makeSession(over: Partial<Session> = {}): Session {
  const tracks = over.tracks ?? [
    track("a", "SAS123", 1000, 6, { flightPlan: { aircraft: "A320", departure: "EKCH", destination: "ESSA", route: "DCT" } }),
    track("b", "DLH9AB", 1000, 6),
    track("c", "KLM1X", 2000, 6),
  ]
  return {
    id: "sess-1",
    name: "vtc_test",
    importedAt: Date.UTC(2026, 10, 30, 12),
    startTime: 1000,
    endTime: 2050,
    aircraftCount: tracks.length,
    reportCount: tracks.reduce((n, t) => n + t.points.length, 0),
    tracks,
    diagnostics: { totalMessages: 100, positionReports: 18, fastReports: 0, malformed: 1, unsupported: 2, warnings: ["Example warning"] },
    ...over,
  }
}

export function summaryOf(s: Session): SessionSummary {
  const { tracks: _tracks, ...rest } = s
  return rest
}
