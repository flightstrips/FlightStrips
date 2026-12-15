import type { PlaybackEngine } from "@/lib/playback-engine"
import type { AudioScheduler } from "./scheduler"

/** The part of `document` the binding needs; tests pass a stand-in. */
export interface VisibilitySource {
  readonly visibilityState: DocumentVisibilityState | string
  addEventListener(type: "visibilitychange", listener: () => void): void
  removeEventListener(type: "visibilitychange", listener: () => void): void
}

/**
 * Connect the scheduler to the engine: every tick and every play/pause/speed/scrub/range change is pushed to
 * `scheduler.update`. The engine remains the single authoritative clock; nothing here re-renders React.
 *
 * A hidden window stops `requestAnimationFrame` (the engine's clock) and throttles timers to about a second, so the scheduler's
 * stall watchdog alone would let audio run on for up to a second. The page visibility event stops it at once and the first
 * tick after the window returns resyncs it.
 * Returns the unsubscribe function.
 */
export function bindEngineToScheduler(
  engine: PlaybackEngine,
  scheduler: AudioScheduler,
  visibility: VisibilitySource | null = typeof document === "undefined" ? null : document,
): () => void {
  const push = () => {
    const s = engine.getSnapshot()
    scheduler.update({ engineSeconds: engine.time, playing: s.playing, scrubbing: s.scrubbing, speed: s.speed })
  }
  const onVisibility = () => scheduler.setHidden(visibility?.visibilityState === "hidden")
  const offTick = engine.onTick(push)
  const offState = engine.subscribe(push)
  visibility?.addEventListener("visibilitychange", onVisibility)
  push()
  if (visibility?.visibilityState === "hidden") scheduler.setHidden(true)
  return () => {
    offTick()
    offState()
    visibility?.removeEventListener("visibilitychange", onVisibility)
  }
}
