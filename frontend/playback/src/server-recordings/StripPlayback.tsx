import { useLayoutEffect, useRef, useState } from "react"
import { X } from "lucide-react"
import { Button } from "@/components/ui/button"
import type { Session } from "@/lib/core-types"
import type { PlaybackEngine } from "@/lib/playback-engine"
import { throttle } from "@/lib/throttle"

/** A passive rendering of the real FlightStrips board, driven exclusively by this player's clock. */
export function StripPlayback({ session, engine, onClose, onSelect }: {
  session: Session
  engine: PlaybackEngine
  onClose: () => void
  onSelect: (callsign: string) => void
}) {
  const frame = useRef<HTMLIFrameElement | null>(null)
  const readyFrame = useRef<HTMLIFrameElement | null>(null)
  const [ready, setReady] = useState(false)
  const hasSnapshot = session.stripEvents?.some((event) => event.data.type === "board_snapshot") ?? false
  // A recording in progress grows: the same session id arrives again with more events. The board is loaded once per
  // id and then sent only the events it does not have yet.
  const current = useRef(session)
  current.current = session
  // The parent's handler changes with every live update; the board must not reload for it.
  const select = useRef(onSelect)
  select.current = onSelect
  const sent = useRef<{ events: WeakSet<object>; endTime: number; reload: () => void } | null>(null)
  const sessionId = session.id
  const send = (message: unknown) => frame.current?.contentWindow?.postMessage(message, window.location.origin)

  useLayoutEffect(() => {
    if (!hasSnapshot) return
    let active = true
    let childReady = frame.current !== null && readyFrame.current === frame.current
    setReady(childReady)
    const post = (message: unknown) => frame.current?.contentWindow?.postMessage(message, window.location.origin)
    const publishTime = () => post({ type: "flightstrips-playback/time", sessionId, time: engine.time })
    const publishRecording = () => {
      const recording = current.current
      const events = recording.stripEvents ?? []
      sent.current = { events: new WeakSet(events), endTime: recording.endTime, reload: publishRecording }
      post({ type: "flightstrips-playback/load", sessionId, startTime: recording.startTime, endTime: recording.endTime, events })
      publishTime()
    }
    const tick = throttle(publishTime, 250)
    const receive = (event: MessageEvent) => {
      if (!active || event.origin !== window.location.origin || event.source !== frame.current?.contentWindow || !event.data || typeof event.data !== "object") return
      if (event.data.type === "flightstrips-playback/ready") {
        childReady = true
        readyFrame.current = frame.current
        setReady(true)
        publishRecording()
      } else if (event.data.type === "flightstrips-playback/select" && event.data.sessionId === sessionId && typeof event.data.callsign === "string") {
        select.current(event.data.callsign)
      }
    }
    window.addEventListener("message", receive)
    if (childReady) publishRecording()
    const offTick = engine.onTick(() => {
      if (!childReady) return
      if (!engine.getSnapshot().playing || engine.getSnapshot().scrubbing) { tick.cancel(); publishTime() }
      else tick()
    })
    const offState = engine.subscribe(() => { if (childReady) publishTime() })
    return () => {
      active = false
      sent.current = null
      tick.cancel()
      offTick()
      offState()
      window.removeEventListener("message", receive)
      post({ type: "flightstrips-playback/clear" })
    }
  }, [sessionId, engine, hasSnapshot])

  useLayoutEffect(() => {
    const loaded = sent.current
    if (!loaded || !hasSnapshot) return
    const all = session.stripEvents ?? []
    const events = all.filter((event) => !loaded.events.has(event))
    if (!events.length && session.endTime === loaded.endTime) return
    // A recording opened again is a new decode sharing no events with the board: load it whole.
    if (events.length === all.length) {
      loaded.reload()
      return
    }
    for (const event of events) loaded.events.add(event)
    loaded.endTime = session.endTime
    send({ type: "flightstrips-playback/append", sessionId: session.id, endTime: session.endTime, events })
    send({ type: "flightstrips-playback/time", sessionId: session.id, time: engine.time })
    // eslint-disable-next-line react-hooks/exhaustive-deps -- send only posts to the frame
  }, [session, hasSnapshot, engine])

  return (
    <section aria-label="Historical FlightStrips board" className="flex h-full min-h-0 flex-col bg-card">
      <header className="flex h-11 shrink-0 items-center justify-between gap-2 border-b px-3">
        <h2 className="text-[13.5px] font-medium">FlightStrips board <span className="ml-1 text-xs font-normal text-muted-foreground">Recorded</span></h2>
        <Button size="icon-sm" variant="ghost" onClick={onClose} aria-label="Hide strip board"><X /></Button>
      </header>
      {hasSnapshot ? (
        <div className="relative min-h-0 flex-1 overflow-x-auto" tabIndex={0} role="region" aria-label="Strip board viewport; scroll horizontally to see all bays">
          {!ready && <p role="status" className="absolute inset-x-0 top-4 text-center text-sm text-muted-foreground">Loading recorded strip board…</p>}
          <iframe key={sessionId} ref={frame} title="Recorded FlightStrips board" src="/_strip-board/index.html" className="h-full min-w-[1280px] w-full border-0" referrerPolicy="no-referrer" />
        </div>
      ) : (
        <div className="flex flex-1 items-center justify-center p-6 text-center text-sm text-muted-foreground">
          This recording has no complete FlightStrips board history. Radar replay remains available.
        </div>
      )}
    </section>
  )
}
