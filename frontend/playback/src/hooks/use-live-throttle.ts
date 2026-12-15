import { useEffect, useRef, useState } from "react"
import type { Session } from "@/lib/core-types"

/**
 * A recording followed live grows every few seconds, and each update is a new session. Whole-session analyses (runway
 * use, movements, the separation scan) would start over on every update; they get the growing session at most every
 * `intervalMs` instead. Anything else passes straight through: another session, the same recording opened again, and
 * the final update when the recording ends.
 */
export function useLiveThrottle(session: Session | null, intervalMs: number): Session | null {
  const [held, setHeld] = useState(session)
  const accepted = useRef(0)
  // Another session, or the same recording opened again (a new open number), is never held back.
  const passThrough = !session?.serverRecording?.live || held?.id !== session.id
    || held?.serverRecording?.open !== session.serverRecording.open

  useEffect(() => {
    if (passThrough) {
      accepted.current = Date.now()
      setHeld(session)
      return
    }
    if (held === session) {
      // Opened live: the interval starts now.
      if (!accepted.current) accepted.current = Date.now()
      return
    }
    const timer = setTimeout(() => {
      accepted.current = Date.now()
      setHeld(session)
    }, Math.max(0, accepted.current + intervalMs - Date.now()))
    return () => clearTimeout(timer)
  }, [session, held, passThrough, intervalMs])

  return passThrough ? session : held
}
