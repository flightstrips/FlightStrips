import {useState} from "react";
import type {FrontendStrip} from "@/api/models";
import {paperClock} from "@/api/strip-board";
import {useWebSocketStore} from "@/store/store-hooks";
import {Dialog, DialogContent, DialogTitle} from "@/components/ui/dialog";
import {Button} from "@/components/ui/button";
import {RADISServices} from "./RADISServices";
import {RADIS_APPROACHES, radisApproach} from "./radisApproaches";
import {deriveRnavCapability} from "@/lib/rnav";
import type {RADISEdit} from "./RADISStrip";
import {formatAltitude} from "@/lib/utils";

export type RADISFlightPlanMode = "clearance" | "view";

// The EKCH flight-plan dialogue in RADIS boxes. In "clearance" mode it is the ATC
// clearance window: CDM times beside EOBT, no arrival section, and ESC/CLD in
// place of OK. CLD requests the clearance and initial altitude together.
export function RADISFlightPlan({strip, onClose, edit, mode = "view"}: {strip: FrontendStrip | undefined; onClose: () => void; edit: (strip: FrontendStrip, field: RADISEdit["field"], title: string, value: string) => void; mode?: RADISFlightPlanMode}) {

  const airport = useWebSocketStore(s => s.airport);
  const departure = strip?.origin === airport;
  const approaches = RADIS_APPROACHES[airport.toUpperCase()] ?? [];
  const clearance = mode === "clearance" && departure;
  const readOnly = useWebSocketStore(s => s.readOnly);
  const draftContext = useWebSocketStore(s => `${s.boardContext?.subscription_id ?? ""}:${s.boardContext?.transport_generation ?? ""}:${s.boardContext?.generation ?? ""}:${s.readOnly}`);
  const annotate = useWebSocketStore(s => s.annotateStrip);
  const generateSquawk = useWebSocketStore(s => s.generateSquawk);
  // As at EKCH, the SSR field stays dimmed after a request until the backend
  // assigns a squawk (or another strip is shown).
  const squawkKey = `${strip?.callsign ?? ""}:${strip?.assigned_squawk ?? ""}`;
  const [pendingSquawk, setPendingSquawk] = useState<string | null>(null);
  const ssrPending = pendingSquawk === squawkKey;
  const capabilities = useWebSocketStore(s => s.boardDefinition?.capabilities);
  const transitionAltitude = useWebSocketStore(s => s.transitionAltitude);
  const showRequestedFlightLevel = !strip?.requested_altitude || strip.requested_altitude > transitionAltitude;
  const clearedAltitude = strip?.cleared_altitude;
  const clearedAltitudeDisplay = !clearedAltitude ? "" : clearedAltitude % 100 ? String(clearedAltitude) : formatAltitude(clearedAltitude, transitionAltitude).replace(/^FL(\d+)$/, (_, level: string) => `FL${level.padStart(3, "0")}`);
  const field = (label: string, content: string | number | undefined, action?: RADISEdit["field"], display = content) => <label className="radis-fpl-field"><span>{label}</span><button type="button" disabled={!action || readOnly || (action !== "notes" && action !== "approach" && !strip?.has_fp)} onClick={() => strip && action && edit(strip, action, label, String(content ?? ""))}>{display || ""}</button></label>;
  return <Dialog open={!!strip} onOpenChange={open => !open && onClose()}><DialogContent className={`radis-dialog radis-fpl ${clearance ? "radis-fpl-clearance-window" : ""}`}><DialogTitle className="sr-only">{clearance ? "ATC clearance" : "Flight plan"} · {strip?.callsign}</DialogTitle>{strip && <>
    <div className="radis-fpl-sheet">
      <fieldset className="radis-fpl-departure"><legend>{clearance ? "FLIGHT PLAN" : "DEPARTURE"}</legend>
        <div className="radis-fpl-grid radis-fpl-identity">
          {field("C/S", strip.callsign)}{field("ADES", strip.destination)}
          {field("RNAV", strip.sid, "sid", deriveRnavCapability(strip.aircraft_type ?? "", strip.remarks ?? "") === "1" ? "" : "NON")}
          {field("SID", strip.sid, "sid")}<label className="radis-fpl-field"><span>SSR</span><button type="button" className={ssrPending ? "radis-fpl-pending" : undefined} aria-busy={ssrPending || undefined} disabled={readOnly || !strip.has_fp || ssrPending} onClick={() => {if (generateSquawk(strip.callsign)) setPendingSquawk(squawkKey);}}>{strip.assigned_squawk || ""}</button></label>
          <div className="radis-fpl-field"><span>CTOT</span><div className="radis-fpl-slot"><button type="button" aria-label="CTOT source" disabled>{strip.ctot_source || ""}</button><button type="button" aria-label="CTOT UTC" disabled>{strip.ctot}</button></div></div>
        </div>
        <div className="radis-fpl-timing">{field("EOBT", strip.eobt, "eobt")}{field("RWY", strip.runway, "runway")}<label className="radis-fpl-field"><span>REA</span><button disabled={readOnly} onClick={() => annotate(strip.callsign, "rea", "", !strip.board_state?.annotations.rea)}>{paperClock(strip.board_state?.annotations.rea)}</button></label></div>
        <div className="radis-fpl-performance">{field("TYPE", strip.aircraft_type, "aircraft_type")}{field(showRequestedFlightLevel ? "FL" : "ALT", strip.requested_altitude ? showRequestedFlightLevel ? strip.requested_altitude / 100 : strip.requested_altitude : "")}{field("SPEED", undefined)}{field("STS", strip.status)}</div>
        <div className="radis-fpl-route">{field("ROUTE", strip.route, "route")}</div>
        <div className="radis-fpl-remarks">{field("EXTERNAL REMARKS", strip.remarks, "remarks")}</div>
        <div className="radis-fpl-notes">{field("INTERNAL REMARKS", strip.board_state?.annotations.notes, "notes")}{field("IATA TYPE", undefined)}</div>
        <div className="radis-fpl-grid radis-fpl-clearance">
          {field("CLIMB GR.", undefined)}{field("HDG", strip.board_state?.annotations.heading_mark || strip.heading, "heading", strip.board_state?.annotations.heading_mark || strip.heading)}{field("ALT", strip.cleared_altitude, "altitude", clearedAltitudeDisplay)}
          <label className="radis-fpl-field"><span>DE-ICE</span><input type="checkbox" checked={strip.board_state?.annotations.deicing ?? false} disabled={readOnly} onChange={e => annotate(strip.callsign, "deicing", "", e.target.checked)}/></label>
          {field("REG", strip.registration)}{field("STAND", strip.stand, "stand")}
        </div>
      </fieldset>
      {clearance ? <div className="radis-fpl-actions">
        <Button variant="darkaction" onClick={onClose}>ESC</Button>
        <Button variant="darkaction" disabled={readOnly || !strip.has_fp || strip.origin !== airport} onClick={() => {if (annotate(strip.callsign, "cld", "", true)) onClose();}}>CLD</Button>
      </div> : <>
      <fieldset className="radis-fpl-arrival"><legend>ARRIVAL</legend><div className="radis-fpl-grid">{field("ADEP", strip.origin)}{departure ? field("STAR", strip.star) : field("STAR", strip.board_state?.annotations.approach ?? "", approaches.length ? "approach" : undefined, radisApproach(airport, strip.board_state?.annotations.approach))}{field("RWY", strip.runway, "runway")}{field("ETA", strip.eldt)}{field("AOBT", strip.aobt)}</div></fieldset>
      <Button variant="darkaction" className="radis-fpl-dismiss" onClick={onClose}>OK</Button>
      </>}
    </div>
    {!clearance && departure && capabilities?.text_pilot && <RADISServices key={`${strip.id}:${strip.version}:${strip.tobt ?? ""}:${draftContext}`} strip={strip} close={onClose}/>}
  </>}</DialogContent></Dialog>;
}
