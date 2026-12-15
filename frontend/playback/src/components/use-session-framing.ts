import { useEffect, useRef } from "react"

/**
 * Frames the map when a session opens: back to where the user left it (`camera`), or the whole session (`bounds`).
 * A recording followed live grows on every update: `applyMaxBounds` runs then so the new traffic stays reachable, but
 * the view stays where the user put it. A session opened before any traffic arrived is fitted once the first traffic
 * does. `openKey` must change on each open; callers without one pass the bounds, so every new set of bounds is an open.
 */
export function useSessionFraming<B, C>(
  openKey: unknown,
  bounds: B | null,
  camera: C | null,
  frame: { applyMaxBounds(): void; fit(bounds: B): void; restore(camera: C): void },
) {
  const framed = useRef<unknown>(undefined)
  const latest = useRef(frame)
  latest.current = frame
  useEffect(() => {
    latest.current.applyMaxBounds()
    if (framed.current === openKey) return
    if (camera) latest.current.restore(camera)
    else if (bounds) latest.current.fit(bounds)
    else return
    framed.current = openKey
    // The camera is read when the session opens only.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [openKey, bounds])
}
