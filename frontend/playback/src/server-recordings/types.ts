export interface ServerRecordingSummary {
  id: string
  name: string
  /** Epoch milliseconds, in UTC. */
  startedAt: number
  endedAt: number | null
  status: "recording" | "complete" | "interrupted"
  aircraftCount: number
  eventCount: number
  source?: "plugin" | "upload"
}

export interface RecordingEvent {
  time: number
  type: "position" | "disconnect" | "activity"
  callsign?: string
  data: Record<string, unknown>
}

export interface ServerRecording {
  version: 1
  id: string
  name: string
  startedAt: number
  endedAt: number | null
  controllerCallsign?: string
  events: RecordingEvent[]
}

export type AccessStatus = "pending" | "approved" | "declined" | "revoked"

export interface AccessEntry {
  /** The other controller: the one asking for incoming entries, the owner for outgoing ones. */
  cid: string
  status: AccessStatus
  requestedAt: number
  decidedAt: number | null
  /** When approved access ends, or ended; null without an end or from an older server. */
  expiresAt: number | null
  /** True when approved access ran out, as opposed to being revoked by the owner. */
  expired: boolean
}

export interface AccessOverview {
  /** Requests and grants for the signed-in controller's own sessions. */
  incoming: AccessEntry[]
  /** The signed-in controller's requests to other controllers. */
  outgoing: AccessEntry[]
}
