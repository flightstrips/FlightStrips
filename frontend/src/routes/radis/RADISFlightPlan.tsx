import type {FrontendStrip} from "@/api/models";
import {paperClock} from "@/api/strip-board";
import {useWebSocketStore} from "@/store/store-hooks";
import {Dialog, DialogContent, DialogTitle} from "@/components/ui/dialog";
import {Button} from "@/components/ui/button";
import {RADIS_APPROACHES, radisApproach} from "./radisApproaches";
import {RADISServices} from "./RADISServices";
import {effectiveRnavCapability} from "@/lib/rnav";
import type {RADISEdit} from "./RADISStrip";
import {formatAltitude} from "@/lib/utils";

export type RADISFlightPlanMode = "clearance" | "view";

// The EKCH flight-plan dialogue in RADIS boxes. In "clearance" mode it is the ATC
// clearance window: CDM times beside EOBT, no arrival section, and ESC/CLD in
// place of OK. CLD issues the clearance (the strip's CLD mark, which writes its
// SID/POINT, plus the airport's initial CFL) and closes the window; ESC closes it unchanged.
export function RADISFlightPlan({strip, onClose, edit, mode = "view"}: {strip: FrontendStrip | undefined; onClose: () => void; edit: (strip: FrontendStrip, field: RADISEdit["field"], title: string, value: string) => void; mode?: RADISFlightPlanMode}) {
  const airport = useWebSocketStore(s => s.airport);
  // Only a departure (or local circuit) opens as the ATC clearance window. An
  // arrival always gets the plain flight plan: departure and arrival, then OK.
  const departure = strip?.origin === airport;
  // The STAR box shows the approach type, picked from this airport's list.
  const approaches = RADIS_APPROACHES[airport.toUpperCase()] ?? [];
  const clearance = mode === "clearance" && departure;
  const readOnly = useWebSocketStore(s => s.readOnly);
  const draftContext = useWebSocketStore(s => `${s.boardContext?.subscription_id ?? ""}:${s.boardContext?.transport_generation ?? ""}:${s.boardContext?.generation ?? ""}:${s.readOnly}`);
  const annotate = useWebSocketStore(s => s.annotateStrip);
  const giveClearance = useWebSocketStore(s => s.giveRadisClearance);
  const capabilities = useWebSocketStore(s => s.boardDefinition?.capabilities);
  const transitionAltitude = useWebSocketStore(s => s.transitionAltitude);
  const showRequestedFlightLevel = !strip?.requested_altitude || strip.requested_altitude > transitionAltitude;
  const clearedAltitude = strip?.cleared_altitude;
  const clearedAltitudeDisplay = !clearedAltitude ? "" : clearedAltitude % 100 ? String(clearedAltitude) : formatAltitude(clearedAltitude, transitionAltitude).replace(/^FL(\d+)$/, (_, level: string) => `FL${level.padStart(3, "0")}`);
  const field = (label: string, content: string | number | undefined, action?: RADISEdit["field"], display = content) => <label className="radis-fpl-field"><span>{label}</span><button type="button" disabled={!action || readOnly || (action !== "notes" && !strip?.has_fp)} onClick={() => strip && action && edit(strip, action, label, String(content ?? ""))}>{display || ""}</button></label>;
  return <Dialog open={!!strip} onOpenChange={open => !open && onClose()}><DialogContent className={`radis-dialog radis-fpl ${clearance ? "radis-fpl-clearance-window" : ""}`}><DialogTitle className="sr-only">{clearance ? "ATC clearance" : "Flight plan"} · {strip?.callsign}</DialogTitle>{strip && <>
    <div className="radis-fpl-sheet">
      <fieldset className="radis-fpl-departure"><legend>{clearance ? "FLIGHT PLAN" : "DEPARTURE"}</legend>
        <div className="radis-fpl-grid radis-fpl-identity">
          {field("C/S", strip.callsign)}{field("ADES", strip.destination)}
          {field("RNAV", strip.sid, "sid", effectiveRnavCapability(strip.aircraft_type ?? "", strip.remarks ?? "") === "1" ? "" : "NON")}
          {field("SID", strip.sid, "sid")}{field("SSR", strip.assigned_squawk, "assigned_squawk")}
          <div className="radis-fpl-field"><span>CTOT</span><div className="radis-fpl-slot"><button type="button" aria-label="CTOT source" disabled>{strip.ctot_source || ""}</button><button type="button" aria-label="CTOT UTC" disabled>{strip.ctot}</button></div></div>
        </div>
        <div className="radis-fpl-timing">{field("EOBT", strip.eobt, "eobt")}{field("RWY", strip.runway, "runway")}<label className="radis-fpl-field"><span>REA</span><button disabled={readOnly} onClick={() => annotate(strip.callsign, "rea", "", !strip.board_state?.annotations.rea)}>{paperClock(strip.board_state?.annotations.rea)}</button></label></div>
        <div className="radis-fpl-performance">{field("TYPE", strip.aircraft_type, "aircraft_type")}{field(showRequestedFlightLevel ? "FL" : "ALT", strip.requested_altitude ? showRequestedFlightLevel ? strip.requested_altitude / 100 : strip.requested_altitude : "")}{field("SPEED", undefined)}{field("STS", strip.status)}</div>
        <div className="radis-fpl-route">{field("ROUTE", strip.route, "route")}</div>
        <div className="radis-fpl-remarks">{field("EXTERNAL REMARKS", strip.remarks, "remarks")}</div>
        <div className="radis-fpl-notes">{field("INTERNAL REMARKS", strip.board_state?.annotations.notes, "notes")}{field("IATA TYPE", undefined)}</div>
        <div className="radis-fpl-grid radis-fpl-clearance">
          {field("CLIMB GR.", undefined)}{field("HDG", strip.heading, "heading", strip.board_state?.annotations.heading_mark || strip.heading)}{field("ALT", strip.cleared_altitude, "altitude", clearedAltitudeDisplay)}
          <label className="radis-fpl-field"><span>DE-ICE</span><input type="checkbox" checked={strip.board_state?.annotations.deicing ?? false} disabled={readOnly} onChange={e => annotate(strip.callsign, "deicing", "", e.target.checked)}/></label>
          {field("REG", strip.registration)}{field("STAND", strip.stand, "stand")}
        </div>
      </fieldset>
      {clearance ? <div className="radis-fpl-actions">
        <Button variant="darkaction" onClick={onClose}>ESC</Button>
        <Button variant="darkaction" disabled={readOnly} onClick={() => {giveClearance(strip.callsign); onClose();}}>CLD</Button>
      </div> : <>
      <fieldset className="radis-fpl-arrival"><legend>ARRIVAL</legend><div className="radis-fpl-grid">{field("ADEP", strip.origin)}{field("STAR", strip.board_state?.annotations.approach ?? "", approaches.length ? "approach" : undefined, radisApproach(airport, strip.board_state?.annotations.approach))}{field("RWY", strip.runway, "runway")}{field("ETA", strip.eldt)}{field("AOBT", strip.aobt)}</div></fieldset>
      <Button variant="darkaction" className="radis-fpl-dismiss" onClick={onClose}>OK</Button>
      </>}
    </div>
    {/* RADIS runs CDM only as the vIFF AOBT/CTOT link: its times and controls stay off the board. */}
    {!clearance && departure && capabilities?.text_pilot && <RADISServices key={`${strip.id}:${strip.version}:${strip.tobt ?? ""}:${draftContext}`} strip={strip} close={onClose}/>}
  </>}</DialogContent></Dialog>;
}
