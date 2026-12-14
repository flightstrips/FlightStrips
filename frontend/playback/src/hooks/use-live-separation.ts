import { useEffect, useState } from "react"
import type { LiveSeparation, SeparationLiveStore } from "@/lib/separation-live"
import { throttle } from "@/lib/throttle"

/** Latest live separation result for React (badge, manual window), re-rendered at most every `ms`. */
export function useLiveSeparation(store: SeparationLiveStore, ms = 250): LiveSeparation {
  const [data, setData] = useState<LiveSeparation>(store.data)
  useEffect(() => {
    const throttled = throttle((d: LiveSeparation) => setData(d), ms)
    setData(store.data)
    let shown = store.data
    const off = store.subscribe((d) => {
      // Changes of the selection or the pair counts show at once; steady updates are throttled.
      const edge = d.members.length !== shown.members.length || d.manual.length !== shown.manual.length || d.infringements !== shown.infringements
      shown = d
      if (edge) {
        throttled.cancel()
        setData(d)
      } else throttled(d)
    })
    return () => {
      off()
      throttled.cancel()
    }
  }, [store, ms])
  return data
}
