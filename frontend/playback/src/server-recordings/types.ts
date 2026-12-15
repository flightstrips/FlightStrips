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
