import {useState} from "react";

import type {AMANCommandIntent, AMANCommandRejection, AMANFlight, AMANPendingCommand, AMANRunwayGroup} from "@/api/aman";
import {Dialog, DialogContent, DialogTitle} from "@/components/ui/dialog";
import {participatesInTimeline} from "./presentation";
import {quickGapIntent, type GapIntent, type GapPlacement} from "./quickGapIntent";
import {previewInterval} from "./runwayManagement";
import {cn} from "@/lib/utils";

const utc = (ms: number) => new Date(ms).toISOString().slice(11, 23).replace(/\.000$/, "");
const activeSlot = (flight: AMANFlight | null) => flight && !flight.expedited && participatesInTimeline(flight) ? flight.slot : null;
const choice = (active: boolean) => cn("rounded border border-white/80 px-2 py-2 hover:border-white", active ? "bg-[#a3d5e8] text-[#10265c]" : "bg-[#385c99]");

function GapPreview({intent, runway, flights}: {intent: GapIntent; runway: AMANRunwayGroup; flights: AMANFlight[]}) {
  const requestedStart = Date.parse(intent.start);
  // Only an estimate for display. The server converts the slot count at acceptance.
  const requestedEnd = intent.end ? Date.parse(intent.end) : requestedStart + 3_600_000 / runway.active_rate_per_hour!;
  const {start, end = requestedEnd, merged} = previewInterval({intent, start: requestedStart, end: requestedEnd}, runway);
  const inside = flights.filter(flight => {
    const slot = activeSlot(flight);
    return slot && slot.runway_group_id === runway.id && Date.parse(slot.time) >= start && Date.parse(slot.time) < end;
  })
    .sort((a, b) => a.slot!.sequence - b.slot!.sequence);
  return <div aria-live="polite" className="grid gap-1 rounded bg-[#203e70] p-3">
    <strong>{runway.id} · {utc(start)}–{utc(end)} UTC{intent.slot_count && ` · ${runway.active_rate_per_hour}/h`}</strong>
    {inside.length === 0 ? <p>No landing in this interval. Current slots may stay unchanged.</p> : <>
      <p>Moves later · {inside.slice(0, 4).map(f => f.callsign).join(", ")}{inside.length > 4 && ` +${inside.length - 4} more`}</p>
      <p>Following traffic and protected flights may also move.</p>
    </>}
    {merged && <p className="text-amber-200">This joins an existing gap. Removing it will reopen the whole combined interval.</p>}
  </div>;
}

export function AMANQuickGapDialog({flight, flights, groups, disabled, pendingCommands, commandRejections, onClose, onCommand}: {
  flight: AMANFlight | null;
  flights: AMANFlight[];
  groups: AMANRunwayGroup[];
  disabled: boolean;
  pendingCommands: Record<string, AMANPendingCommand>;
  commandRejections: Record<string, AMANCommandRejection>;
  onClose: () => void;
  onCommand: (intent: AMANCommandIntent) => string | null;
}) {
  const [placement, setPlacement] = useState<GapPlacement | "slot">("after");
  const [minutes, setMinutes] = useState("5");
  const [runway, setRunway] = useState("");
  const [submission, setSubmission] = useState<{id: string | null; intent: GapIntent} | null>(null);
  const slot = activeSlot(flight);
  const anchor = slot?.runway_group_id ?? flight?.runway_group_id;
  const oneSlot = placement === "slot";
  const selected = groups.find(group => group.id === (oneSlot ? anchor : runway || anchor));
  const rateUnavailable = selected?.active_rate_per_hour === 0 || (oneSlot && !selected?.active_rate_per_hour);
  const intent = flight && slot && selected && !rateUnavailable ? quickGapIntent(flight, selected.id, placement, Number(minutes)) : null;
  const busy = Object.values(pendingCommands).some(command => command.type === "aman.create_gap" || command.type === "aman.remove_gap");
  const rejection = submission?.id ? commandRejections[submission.id] : null;
  const submitted = submission?.id && !rejection ? {id: submission.id, intent: submission.intent} : null;
  const confirmed = submitted && groups.find(group => group.id === submitted.intent.runway_group_id)?.gaps?.find(gap => gap.id === submitted.id);
  return <Dialog onOpenChange={open => { if (!open) onClose(); }} open>
    <DialogContent className="max-h-[95dvh] w-[min(27rem,calc(100vw-1rem))] max-w-none gap-3 overflow-y-auto rounded-md border-2 border-[#dcdcdc] bg-[#5174b8] p-4 font-display text-sm text-white [&>button]:hidden">
      <DialogTitle>Insert GAP {flight?.callsign ?? ""}</DialogTitle>
      {submitted ? <div className="grid gap-2 rounded bg-[#203e70] p-3" role="status">
        <strong>{submitted.intent.runway_group_id} · {submitted.intent.label}</strong>
        {confirmed ? <>
          <p>Gap confirmed · {utc(Date.parse(confirmed.start))}–{utc(Date.parse(confirmed.end))} UTC</p>
          {submitted.intent.slot_count && flight && slot && <>
            <p>{flight.callsign} landing · {utc(Date.parse(slot.time))} UTC</p>
            <p>Planned approach release · {flight.approach_release_time ? `${utc(Date.parse(flight.approach_release_time))} UTC` : "Unavailable"}</p>
          </>}
          <p>To reopen capacity, select the red gap on the timeline.</p>
        </> : pendingCommands[submitted.id] ? "Waiting for AMAN…" : "Gap not confirmed. Check the runway timeline before trying again."}
      </div> : <>
        <div className="grid grid-cols-3 gap-1 font-bold">
          {(["before", "after", "slot"] as const).map(value => <button aria-pressed={placement === value} className={choice(placement === value)} key={value} onClick={() => setPlacement(value)} type="button">{value === "slot" ? "One slot" : <span className="capitalize">{value}</span>}</button>)}
        </div>
        {oneSlot ? <p>Leave {flight?.callsign}’s landing slot empty at the current runway rate.</p> : <div className="flex flex-wrap items-center gap-2">
          <label htmlFor="quick-gap-minutes">Minutes</label>
          <input aria-label="GAP minutes" className="w-16 rounded border border-white bg-white p-2 text-center font-bold text-black" id="quick-gap-minutes" min="1" onChange={event => setMinutes(event.target.value)} type="number" value={minutes} />
          <div aria-label="GAP runway group" className="ml-auto flex flex-wrap gap-1" role="group">
            {groups.map(group => <button aria-pressed={selected?.id === group.id} className={choice(selected?.id === group.id)} key={group.id} onClick={() => setRunway(group.id)} type="button">{group.id.replace(/^ARRIVAL-/, "")}</button>)}
          </div>
        </div>}
        {intent && selected ? <GapPreview flights={flights} intent={intent} runway={selected} /> :
          <p role="status">{!slot || !selected ? "Select an aircraft with a current runway slot." : rateUnavailable ? "An active runway rate is required." : "Enter a positive whole number of minutes."}</p>}
        <p>A gap reserves runway time. Use Insert behind to let another aircraft go first. Holding clearances stay unchanged.</p>
        {disabled && <p role="status">A live AMAN connection with FMP authority is required.</p>}
        {busy && <p role="status">GAP change pending</p>}
        {submission?.id === null && <p role="alert">Could not send the gap request. Check your connection.</p>}
        {rejection && <p className="rounded bg-red-950 p-2" role="alert">Gap rejected. {rejection.message}</p>}
      </>}
      <div className="flex justify-end gap-2 font-bold">
        <button className="rounded border px-4 py-2" onClick={onClose} type="button">{submitted ? "Close" : "Cancel"}</button>
        {!submitted && <button className="rounded border bg-[#a3d5e8] px-4 py-2 text-[#10265c] disabled:opacity-40" disabled={disabled || busy || !intent} onClick={() => {
          if (intent) setSubmission({id: onCommand(intent), intent});
        }} type="button">Insert gap</button>}
      </div>
    </DialogContent>
  </Dialog>;
}
