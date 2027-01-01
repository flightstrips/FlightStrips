import { useCallback, useMemo, useRef } from "react"
import { engineToCaptureMs } from "@/audio/clock-map"
import type { TransportAudioInput } from "@/audio/TransportAudio"
import type { AudioPlayback, AudioSource } from "@/audio/use-audio-playback"
import type { AircraftState } from "@/lib/core-types"

/** True when both sets hold the same members (both absent counts as the same). */
export function sameSet<T>(a: ReadonlySet<T> | undefined, b: ReadonlySet<T> | undefined): boolean {
  if (a === b) return true
  if (!a || !b || a.size !== b.size) return false
  for (const x of a) if (!b.has(x)) return false
  return true
}

/** Returns the previous set while the contents are unchanged, so consumers keyed on identity (the map's data push) skip work. */
export function useStableSet<T>(next: ReadonlySet<T> | undefined): ReadonlySet<T> | undefined {
  const ref = useRef(next)
  if (!sameSet(ref.current, next)) ref.current = next
  return ref.current
}

/** The open recording's audio, and whether its clock is known to match the radar's. */
export type AlignedAudio = AudioSource & { aligned: boolean }

/** Audio read from the server takes a moment to arrive. */
const SERVER_SEEK_LEAD_MS = 1000

export interface CaptureAudioView {
  /** Aircraft the transmissions at the playhead name. Keeps its identity while the set of aircraft is unchanged. */
  talkingIds: ReadonlySet<string> | undefined
  /** What the transport bar needs for the radio UI; undefined without a recording that has audio. */
  transportAudio: TransportAudioInput | undefined
}

/**
 * The radio view of an open recording: which aircraft are talking now, and the props of the transport bar's audio UI.
 *
 * `liveStates` is a new array about four times a second and `time` changes just as often, so nothing the memoised
 * transport pieces (`TransmissionLanes` re-renders only when its props change) or the map receive may depend on them by
 * identity: the callbacks read the latest states through a ref, and `talkingIds` is only replaced when its members change.
 */
export function useCaptureAudioView(
  source: AlignedAudio | null,
  audio: Pick<AudioPlayback, "index" | "gains" | "setGains" | "status">,
  time: number,
  liveStates: readonly AircraftState[],
  select: (id: string | null) => void,
): CaptureAudioView {
  const statesRef = useRef(liveStates)
  statesRef.current = liveStates

  const computed = (() => {
    if (!source?.aligned || !audio.index) return undefined
    const active = audio.index.activeAt(engineToCaptureMs(time, source.mapping))
    const names = new Set<string>()
    for (const t of [...active.rx, ...active.tx]) if (t.callsign) names.add(t.callsign.toUpperCase())
    if (names.size === 0) return undefined
    const ids = new Set<string>()
    for (const s of liveStates) if (names.has(s.callsign.toUpperCase())) ids.add(s.trackId)
    return ids.size > 0 ? ids : undefined
  })()
  const talkingIds = useStableSet(computed)

  const findAircraft = useCallback((callsign: string) => {
    const want = callsign.toUpperCase()
    return statesRef.current.find((s) => s.callsign.toUpperCase() === want)?.trackId
  }, [])
  const onSelectAircraft = useCallback((id: string) => select(id), [select])

  const hasRx = !!source && source.timeline.chunks.some((c) => c.stream === "rx")
  const hasTx = !!source && source.timeline.chunks.some((c) => c.stream === "tx")
  const hasChunks = !!source && source.timeline.chunks.length > 0
  const mapping = source?.mapping
  const seekLeadMs = source?.timeline.readMedia ? SERVER_SEEK_LEAD_MS : 0
  const { index, gains, setGains, status } = audio
  const transportAudio = useMemo<TransportAudioInput | undefined>(
    () =>
      mapping && index && hasChunks
        ? { index, mapping, gains, onGainsChange: setGains, status, hasRx, hasTx, seekLeadMs, findAircraft, onSelectAircraft }
        : undefined,
    [mapping, index, hasChunks, gains, setGains, status, hasRx, hasTx, seekLeadMs, findAircraft, onSelectAircraft],
  )

  return { talkingIds, transportAudio }
}
