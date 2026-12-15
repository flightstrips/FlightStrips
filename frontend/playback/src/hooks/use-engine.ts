import { useEffect, useState, useSyncExternalStore } from "react"
import type { AircraftState } from "@/lib/core-types"
import type { EngineState, PlaybackEngine } from "@/lib/playback-engine"
import type { TrafficController } from "@/lib/traffic-controller"
import { throttle } from "@/lib/throttle"

/** Low-frequency control state (play/pause/speed/range). Never changes on a time tick. */
export function useEngineState(engine: PlaybackEngine): EngineState {
  return useSyncExternalStore(engine.subscribe, engine.getSnapshot, engine.getSnapshot)
}

/** Throttle playback ticks to `ms`. Transport controls can opt in to immediate scrubbing. */
export function useThrottledTime(engine: PlaybackEngine, ms = 100, { immediateScrub = false } = {}): number {
  const [time, setTime] = useState(engine.time)
  useEffect(() => {
    const update = throttle((t: number) => setTime(t), ms)
    setTime(engine.time)
    const publishScrub = (t: number) => {
      update.cancel()
      setTime(t)
    }
    const off = engine.onTick((t) => {
      if (immediateScrub && engine.getSnapshot().scrubbing) publishScrub(t)
      else update(t)
    })
    // Entering a scrub may leave engine time unchanged if a throttled seek already reached that value.
    const offState = immediateScrub ? engine.subscribe(() => {
      if (engine.getSnapshot().scrubbing) publishScrub(engine.time)
    }) : undefined
    return () => {
      off()
      offState?.()
      update.cancel()
    }
  }, [engine, immediateScrub, ms])
  return time
}

/** Latest aircraft snapshot, re-rendered at most every `ms` (default 1 s). */
export function useTrafficStates(controller: TrafficController, ms = 1000): AircraftState[] {
  const [states, setStates] = useState<AircraftState[]>(controller.states)
  useEffect(() => {
    const throttled = throttle((s: AircraftState[]) => setStates(s), ms)
    let lastLen = controller.states.length
    setStates(controller.states)
    const off = controller.subscribe((s) => {
      // Going to/from "no traffic" (session opened, closed, or seeked into a gap) is shown at once; only
      // steady-state updates are throttled.
      const edge = s.length === 0 || lastLen === 0
      lastLen = s.length
      if (edge) {
        throttled.cancel()
        setStates(s)
      } else throttled(s)
    })
    return () => {
      off()
      throttled.cancel()
    }
  }, [controller, ms])
  return states
}
