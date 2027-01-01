import { useEffect, useMemo, useRef, useState } from "react"
import { toast } from "sonner"
import type { ClockMapping } from "@/audio/clock-map"
import { UnreadableChunkError, type AudioTimeline } from "@/audio/types"
import type { Session } from "@/core/types"
import { fetchRecordingJson, fetchRecordingResponse, RecordingApiError } from "./api"
import { decodeAudio, timelineOfRecording } from "./audio"
import { useRecordingAuth } from "./auth"
import { SignInExpiredError } from "./errors"

/** How often new audio is looked for while a session is being recorded. Its clips arrive once they are complete. */
export const AUDIO_POLL_MS = 15_000
/** Reads after a followed session ended: its last clips are uploaded after the radar. */
export const AUDIO_SETTLE_READS = 8
/** Failed reads in a row before the controller is told. */
export const AUDIO_TRIES = 3
/** A read that has not finished in this long (a connection that stalled) fails and is tried again. */
export const AUDIO_TIMEOUT_MS = 60_000
const TOAST = "recording-audio"

async function inTime<T>(signal: AbortSignal, work: (signal: AbortSignal) => Promise<T>): Promise<T> {
  const request = new AbortController()
  const stop = () => request.abort()
  signal.throwIfAborted()
  signal.addEventListener("abort", stop)
  const timer = setTimeout(stop, AUDIO_TIMEOUT_MS)
  try {
    return await work(request.signal)
  } finally {
    clearTimeout(timer)
    signal.removeEventListener("abort", stop)
  }
}

export interface RecordingAudio {
  timeline: AudioTimeline
  mapping: ClockMapping
}

/**
 * The radio audio of the server recording on screen, or null without any. `open` counts opened sessions, so the same
 * recording opened again starts over. Only the list is read here: sound is read as it is played and never stored.
 */
export function useRecordingAudio(session: Session | null, open: number): RecordingAudio | null {
  const { accountKey, apiUrl, getToken } = useRecordingAuth()
  const recording = session?.serverRecording
  // Only the controller who recorded the audio can hear it, and uploaded logs have none.
  const wanted = !!recording && recording.accountKey === accountKey && recording.ownerCid === undefined && recording.source !== "upload" && recording.startedAt !== undefined
  const id = wanted ? recording.id : null
  const startedAt = recording?.startedAt ?? 0
  const startTime = session?.startTime ?? 0
  const live = recording?.live ?? false
  const controller = session?.recorderCallsigns?.[0] ?? null
  const key = id && `${accountKey}:${id}:${open}`
  const [loaded, setLoaded] = useState<{ key: string; timeline: AudioTimeline; raw: string } | null>(null)
  // Callsigns and times go with their session.
  if (loaded && loaded.key !== key) setLoaded(null)
  const [followed, setFollowed] = useState<string | null>(null)
  if (live && key && followed !== key) setFollowed(key)
  const settling = !live && !!key && followed === key
  // Read by clips too, whose timeline can be older than the session's end.
  const liveNow = useRef(live)
  liveNow.current = live
  /** The controller is being asked to renew their sign-in. */
  const asking = useRef(false)

  useEffect(() => {
    if (!id || !key) return
    const abort = new AbortController()
    let timer: ReturnType<typeof setTimeout> | undefined
    let failures = 0
    let reads = 0
    // Audio is read by itself, so it only uses a token already held: see `getToken`. Renewing it is the controller's choice,
    // because it closes the session on screen when they turn out to be signed out. A live session renews its own.
    const heldToken = async (signal: AbortSignal) => {
      try {
        const token = await getToken({ background: true })
        if (asking.current) toast.dismiss(TOAST)
        asking.current = false
        return token
      } catch (error) {
        if (error instanceof SignInExpiredError && !liveNow.current && !signal.aborted && !asking.current) ask()
        throw error
      }
    }
    const ask = () => {
      asking.current = true
      toast.warning("The radio audio needs your sign-in to be renewed.", { id: TOAST, duration: Infinity, action: { label: "Renew sign-in", onClick: renew } })
    }
    const renew = () => void getToken().then(() => {
      asking.current = false
      if (abort.signal.aborted) return
      failures = 0
      clearTimeout(timer)
      void read()
    }, (error: unknown) => {
      asking.current = false
      // Signed out, which closes the session; anything else may work the next time.
      if (!(error instanceof SignInExpiredError) && !abort.signal.aborted) ask()
    })
    const readMedia = async (clip: string, signal: AbortSignal) => {
      const token = await heldToken(signal)
      try {
        return await inTime(signal, async (request) =>
          (await fetchRecordingResponse(apiUrl, `/${encodeURIComponent(id)}/audio/${encodeURIComponent(clip)}`, token, request)).arrayBuffer())
      } catch (error) {
        if (error instanceof RecordingApiError && error.status === 404) throw new UnreadableChunkError(error.message)
        throw error
      }
    }
    const read = async () => {
      // A hidden tab plays nothing; look again when the time comes round.
      if (reads > 0 && document.visibilityState === "hidden") return next()
      try {
        const token = await heldToken(abort.signal)
        const audio = decodeAudio(await inTime(abort.signal, (request) => fetchRecordingJson(apiUrl, `/${encodeURIComponent(id)}/audio`, token, request)))
        if (abort.signal.aborted) return
        failures = 0
        reads++
        const raw = JSON.stringify([audio, controller])
        // The same list keeps its identity, so nothing that plays or draws it runs again.
        setLoaded((old) => old?.key === key && old.raw === raw ? old : { key, raw, timeline: timelineOfRecording(audio, key, startedAt, controller, readMedia) })
      } catch (error) {
        if (abort.signal.aborted) return
        // A server from before audio, or a session deleted meanwhile, which the player finds out by itself.
        if (error instanceof RecordingApiError && error.status === 404) return
        reads++
        failures++
        if (failures === AUDIO_TRIES && !(error instanceof SignInExpiredError)) {
          toast.warning(`The radio audio of this session, if it has any, could not be loaded. ${live ? "Trying again." : "Open the session again to retry."}`, { id: TOAST })
        }
      }
      next()
    }
    const next = () => {
      clearTimeout(timer)
      if (live || (settling && reads < AUDIO_SETTLE_READS && failures < AUDIO_TRIES) || (failures > 0 && failures < AUDIO_TRIES)) timer = setTimeout(() => void read(), AUDIO_POLL_MS)
    }
    void read()
    return () => {
      abort.abort()
      clearTimeout(timer)
      asking.current = false
      toast.dismiss(TOAST)
    }
  }, [id, key, live, settling, startedAt, controller, apiUrl, getToken])

  const mapping = useMemo<ClockMapping>(() => ({ anchorSeconds: startTime, anchorCaptureMs: 0 }), [startTime])
  const timeline = key && loaded?.key === key ? loaded.timeline : null
  return useMemo(() => timeline && timeline.chunks.length > 0 ? { timeline, mapping } : null, [timeline, mapping])
}
