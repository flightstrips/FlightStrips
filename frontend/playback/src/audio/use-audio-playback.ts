import { useCallback, useEffect, useMemo, useState, useSyncExternalStore } from "react"
import type { PlaybackEngine } from "@/lib/playback-engine"
import { bindEngineToScheduler } from "./engine-binding"
import { loadAudioGains, saveAudioGains } from "./audio-settings"
import type { ClockMapping } from "./clock-map"
import { AudioScheduler, type SchedulerClock, type SchedulerStatus } from "./scheduler"
import { TransmissionIndex } from "./transmission-index"
import type { AudioGains, AudioTimeline } from "./types"
import { WebAudioBackend } from "./web-audio-backend"

const realClock: SchedulerClock = {
  now: () => performance.now(),
  setInterval: (fn, ms) => setInterval(fn, ms),
  clearInterval: (h) => clearInterval(h as ReturnType<typeof setInterval>),
}

export const IDLE_AUDIO_STATUS: SchedulerStatus = { reason: "no-session", audible: false, rate: 1, pitchShifted: false, buffering: false, loadErrors: 0, lastLoadError: null }
const NO_SUBSCRIBE = () => () => {}
const IDLE = () => IDLE_AUDIO_STATUS

export interface AudioSource {
  timeline: AudioTimeline
  mapping: ClockMapping
}

export interface AudioPlayback {
  status: SchedulerStatus
  gains: AudioGains
  setGains: (g: AudioGains) => void
  /** Transmission lookup for the open session; null when no audio session is open. */
  index: TransmissionIndex | null
}

/**
 * Wires the audio scheduler to the playback engine for the open desktop recording. Nothing is created (no timers, no
 * AudioContext) until a recording with audio is open, so the browser edition pays nothing for it. React only sees the
 * low-frequency status; the per-frame work happens in the scheduler.
 */
export function useAudioPlayback(engine: PlaybackEngine, source: AudioSource | null): AudioPlayback {
  const [scheduler, setScheduler] = useState<AudioScheduler | null>(null)
  const [gains, setGainsState] = useState<AudioGains>(loadAudioGains)
  const timeline = source?.timeline ?? null
  const mapping = source?.mapping ?? null

  useEffect(() => {
    if (!timeline || scheduler) return
    const s = new AudioScheduler({ backend: new WebAudioBackend(), clock: realClock })
    setScheduler(s)
  }, [timeline, scheduler])

  useEffect(() => {
    if (!scheduler) return
    const unbind = bindEngineToScheduler(engine, scheduler)
    return () => {
      unbind()
      scheduler.dispose()
    }
  }, [engine, scheduler])

  // Mapping first: a session switch changes both, and the timeline must start under its own mapping. An offset nudge changes
  // only the mapping, which re-anchors playback without dropping the decoded chunks.
  useEffect(() => {
    if (scheduler && mapping) scheduler.setMapping(mapping)
  }, [scheduler, mapping])

  useEffect(() => {
    scheduler?.setTimeline(timeline)
  }, [scheduler, timeline])

  useEffect(() => {
    scheduler?.setGains(gains)
  }, [scheduler, gains])

  const setGains = useCallback((g: AudioGains) => {
    setGainsState(g)
    saveAudioGains(g)
  }, [])

  const status = useSyncExternalStore(scheduler?.subscribe ?? NO_SUBSCRIBE, scheduler?.getStatus ?? IDLE)
  const index = useMemo(() => (timeline ? new TransmissionIndex(timeline.transmissions, timeline.gaps, timeline.durationMs) : null), [timeline])
  return { status, gains, setGains, index }
}
