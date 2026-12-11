import {useContext, useEffect, useRef, useState, type CSSProperties, type KeyboardEventHandler} from "react";
import {useDndContext} from "@dnd-kit/core";
import {useSortable} from "@dnd-kit/sortable";
import {CSS} from "@dnd-kit/utilities";
import type {FrontendStrip} from "@/api/models";
import type {StripFieldEdit, StripRevision} from "@/api/strip-board";
import {paperClock} from "@/api/strip-board";
import {useWebSocketStore} from "@/store/store-hooks";
import {StripCell, SplitStripCell} from "@/components/strip/StripCell";
import {RADISDropSideContext} from "./collision";
import {radisInstruction, radisOnGround, radisTaxiLabel} from "./instructions";
import type {RADISFlightPlanMode} from "./RADISFlightPlan";
import arrivalIcon from "./assets/arrival.png";
import departureIcon from "./assets/departure.png";
import {clearedSidOrPoint} from "./clearance";
import {ctotPhase, offBlockDue, stripTaxiMinutes} from "./ctot";
import binIcon from "./assets/bin.svg";
import viewIcon from "./assets/view.svg";

export type RADISEdit = {revision?:StripRevision;callsign: string; field: keyof StripFieldEdit | "route_heading" | "point" | "approach" | "notes" | "atd" | "endurance_pob"; title: string; value: string};
const border = "#404040";

// RADIS paper notation preserves exact feet when the value is not a whole
// hundred, rather than rounding a controller's clearance for display.
function paperAltitude(feet: number, transitionAltitude: number) {
  if (!feet) return "";
  if (feet % 100) return String(feet);
  return `${feet > transitionAltitude ? "F" : "A"}${String(feet / 100).padStart(3, "0")}`;
}

// Time cells are sized for four digits. Longer values such as END/POB
// "0430/144" shrink so the whole value stays readable instead of truncating.
const FIT_CHARS = 4.7;
function fitFontSize(text: string) {
  return text.length > FIT_CHARS ? {fontSize: `${(FIT_CHARS / text.length).toFixed(3)}em`} : undefined;
}

// END/POB starts hidden. The first click shows it to this controller, the next
// click opens manual input. Kept outside the component so the reveal survives
// the remount when a strip moves between bays.
const revealedEndPob = new Set<string>();

type RADISStripProps = {
  strip: FrontendStrip;
  open: (mode?: RADISFlightPlanMode) => void;
  edit: (field: RADISEdit["field"], title: string, value: string) => void;
  taxi: () => void;
  /** How many strips share this strip's bay; drives the RUNWAY-bay mark. */
  bayCount?: number;
};

export function RADISStrip(props: RADISStripProps) {
  const readOnly = useWebSocketStore(s => s.readOnly);
  const sortable = useSortable({
    id: props.strip.callsign,
    disabled: readOnly,
    data: {radisBay: props.strip.bay},
    transition: {duration: 150, easing: "ease"},
  });
  const gap = useIncomingDropGap(sortable, props.strip.bay);
  const paper = <RADISStripPaper {...props} sortable={sortable}/>;
  if (gap === "before") return <><DropGap/>{paper}</>;
  if (gap === "after") return <>{paper}<DropGap/></>;
  return paper;
}

// As on the EKCH board, a strip dragged in from another bay opens a strip-sized
// gap where it will land: above or below the strip under it, by which half of
// that strip the pointer is over. Same-bay drags already slide
// their neighbours aside through the sortable strategy.
function useIncomingDropGap({index, items}: ReturnType<typeof useSortable>, bay: string): "before" | "after" | null {
  const {active, over} = useDndContext();
  const side = useContext(RADISDropSideContext);
  // No gap until the side is measured for this strip: a gap drawn from the last
  // strip's side would move this one before it is measured.
  if (!active || items.includes(active.id) || !over || over.data.current?.radisBay !== bay || side?.over !== over.id) return null;
  const overIndex = items.indexOf(over.id);
  if (overIndex === -1) return null;
  const insertIndex = overIndex + (side.below ? 1 : 0);
  if (index === insertIndex) return "before";
  return insertIndex >= items.length && index === items.length - 1 ? "after" : null;
}

function DropGap() {
  const {active} = useDndContext();
  const height = active?.rect.current.initial?.height ?? 0;
  return <div className="radis-drop-gap" style={{"--radis-drop-gap": `${height}px`} as CSSProperties} aria-hidden="true"/>;
}

export function RADISStripPreview({strip}: {strip: FrontendStrip}) {
  return <div className="radis-drag-preview" inert aria-hidden="true">
    <RADISStripPaper strip={strip}/>
  </div>;
}

function RADISStripPaper({strip, open, edit, taxi, sortable, bayCount = 1}: {
  strip: FrontendStrip;
  bayCount?: number;
  open?: RADISStripProps["open"];
  edit?: RADISStripProps["edit"];
  taxi?: RADISStripProps["taxi"];
  sortable?: ReturnType<typeof useSortable>;
}) {
  const readOnly = useWebSocketStore(s => s.readOnly);
  const airport = useWebSocketStore(s => s.airport);
  const annotate = useWebSocketStore(s => s.annotateStrip);
  const setOffBlock = useWebSocketStore(s => s.cdmOffBlock);
  const remove = useWebSocketStore(s => s.removeStripBoardEntry);
  // A click on the bin removes the strip, like X did; a drag that starts and ends on it does not.
  const binPress = useRef<{x: number; y: number} | null>(null);
  const metar = useWebSocketStore(s => s.metar);
  const runwaySetup = useWebSocketStore(s => s.runwaySetup);
  const transitionAltitude = useWebSocketStore(s => s.transitionAltitude);
  const {attributes, listeners, setNodeRef, setActivatorNodeRef, transform, transition, isDragging} = sortable ?? {};
  // The whole paper picks up with a pointer, as on the EKCH board; the keyboard
  // drag stays on the handle so Enter on a field still opens that field.
  const {onKeyDown: handleKeyDown, ...pointerListeners} = listeners ?? {};
  const a = strip.board_state?.annotations;
  const [, setEndPobReveals] = useState(0);
  const endPob = a?.endurance_pob ?? "";
  const endPobKey = String(strip.id ?? strip.callsign);
  // Nothing to hide when empty; read-only viewers cannot click, so they see it.
  const endPobShown = !endPob || readOnly || revealedEndPob.has(endPobKey);
  const endPobClick = endPobShown
    ? () => edit?.("endurance_pob", "Endurance / persons on board", endPob)
    : () => { revealedEndPob.add(endPobKey); setEndPobReveals(n => n + 1); };
  const dep = strip.origin === airport;
  const circuit = dep && strip.destination === airport;
  const directions = circuit ? ["arrival", "departure"] : [dep ? "departure" : "arrival"];
  const vfr = a?.vfr || strip.flight_rules?.startsWith("V");
  // A departure's SID/POINT is only written once CLD is pressed in the ATC clearance window.
  const cleared = !!a?.cld;
  // A point picked from the HDG box's POINT map is written here whatever the clearance.
  // An arrival has no SID: its SID/POINT box opens the POINT map directly.
  const sidPoint = a?.point || (dep ? clearedSidOrPoint(strip, cleared) : strip.sid);
  const routePoints = (strip.sid || strip.star || strip.route).split(/\s+/).filter(Boolean).slice(0, 2);
  const value = (label: string, content: string | number, onClick?: () => void, es = false, showLabel = false, fit = false) => <button type="button" aria-label={`${label} ${strip.callsign}`} disabled={!onClick || readOnly || (es && !strip.has_fp)} onClick={onClick} className={`radis-cell-button ${showLabel ? "radis-labelled-cell" : ""}`}><small className={showLabel ? undefined : "sr-only"}>{label}</small><strong style={fit ? fitFontSize(String(content ?? "")) : undefined}>{content || ""}</strong></button>;
  // The lateral and vertical boxes edit the clearance in the air, and on the ground
  // open the taxi map (active bays) or the flight plan (passive bays).
  const instruction = radisInstruction(strip, airport);
  const clearance = instruction === "edit";
  // On the ground the HDG box carries the taxi routing; it clears when airborne.
  const activeRunway = (dep ? runwaySetup.departure : runwaySetup.arrival)[0] || strip.runway;
  const taxiLabel = radisOnGround(strip, airport) ? radisTaxiLabel(a?.taxi ?? "", activeRunway) : "";
  const instruct = (editClearance: () => void) => instruction === "taxi" ? () => taxi?.() : instruction === "flight-plan" ? () => open?.() : editClearance;
  // RUNWAY bay only: clicking RWY marks it GREEN when the strip is alone in the
  // bay and RED when another strip is there, re-checked on every click.
  // Departure EOBT box marks START/PUSH: a click turns it into AOBT with the
  // current time (sent to vIFF, PUSH in EuroScope); clicking AOBT clears it back
  // to EOBT. EOBT itself is edited only in the flight plan window.
  const offBlock = !!strip.aobt;
  // vIFF CTOT, written in the top margin above the stand (departures only).
  const ctot = dep ? strip.ctot ?? "" : "";
  // The CTOT box turns blue in the slot (CTOT-5 to +12) and red once it is missed.
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    if (!ctot) return;
    const timer = window.setInterval(() => setNow(new Date()), 15_000);
    return () => window.clearInterval(timer);
  }, [ctot]);
  const ctotState = ctot ? ctotPhase(ctot, now) : null;
  // The EOBT box lights green from CTOT minus taxi time, until AOBT is set.
  const pushDue = !offBlock && !!ctot && offBlockDue(ctot, stripTaxiMinutes(strip), now);
  const runwayBay = strip.bay === "RUNWAY";
  const runwayMark = runwayBay ? a?.runway_mark ?? "" : "";
  const checkRunway = () => annotate(strip.callsign, "runway_mark", bayCount > 1 ? "RED" : "GREEN");
  const stampQNH = () => {const qnh = metar?.match(/\bQ\d{4}\b/)?.[0]; if (qnh) annotate(strip.callsign, "qnh", qnh);};
  return <article ref={setNodeRef} className={`radis-strip ${circuit ? "radis-circuit-strip" : ""} ${isDragging ? "is-dragging" : ""}`} style={{transform: CSS.Transform.toString(transform ?? null), transition}} {...pointerListeners} data-testid={sortable ? `radis-strip-${strip.callsign}` : undefined} data-strip-version={strip.version}>
    <div className="radis-strip-view"><button type="button" onClick={() => open?.(dep ? "clearance" : "view")} disabled={!open} aria-label={`ATC clearance ${strip.callsign}`} className="radis-clearance-button"><img src={viewIcon} alt=""/></button></div>
    <StripCell borderColor={border} className="radis-callsign">
      <button type="button" onClick={() => open?.()} className="radis-callsign-title" aria-label={`Flight plan ${strip.callsign}`}>{strip.callsign}</button>
      <div className="radis-route-airports"><span>{strip.origin}</span><small>{routePoints.map((point, index) => <span key={index}>{point}</span>)}</small><span>{strip.destination}</span></div>
      <div className="radis-aircraft-line"><span>{strip.aircraft_type}</span><span>{strip.aircraft_category}</span><button disabled={readOnly || !strip.has_fp} onClick={() => edit?.("assigned_squawk", "Squawk", strip.assigned_squawk)} aria-label={`Squawk ${strip.callsign}`}>{strip.assigned_squawk}</button></div>
    </StripCell>
    <SplitStripCell borderColor={border} topClassName={runwayMark ? `radis-runway-mark radis-runway-mark-${runwayMark.toLowerCase()}` : undefined} top={runwayBay ? value("RWY", strip.runway, checkRunway) : value("RWY", strip.runway, () => edit?.("runway", "Runway", strip.runway), true)} bottom={value("QNH", a?.qnh?.replace(/^Q/, "") ?? "", stampQNH)}/>
    <SplitStripCell borderColor={border} className="radis-clearance-cell" topClassName="radis-sid-slot" bottomClassName="radis-hdg-slot" top={value("SID/POINT", sidPoint, instruct(() => dep ? edit?.("sid", "SID", strip.sid) : edit?.("point", "Point", a?.point ?? "")), clearance)} bottom={value("HDG", taxiLabel || a?.heading_mark || (strip.heading ? String(strip.heading).padStart(3, "0") : ""), instruct(() => edit?.("route_heading", "Route / heading", strip.heading ? String(strip.heading) : strip.route)), clearance)}/>
    <StripCell borderColor={border} className="radis-altitude-cell">
      <button type="button" className="radis-altitude-button" aria-label={`ALT FT ${strip.callsign}`} disabled={readOnly || (clearance && !strip.has_fp)} onClick={instruct(() => edit?.("altitude", "Cleared altitude (feet)", String(strip.cleared_altitude)))}>
        {dep && !!strip.requested_altitude && <span className="radis-requested-altitude">{!vfr && <small>RFL</small>}<strong>{paperAltitude(strip.requested_altitude, transitionAltitude)}</strong></span>}
        {!!strip.cleared_altitude && <strong className={dep && strip.requested_altitude ? "radis-cleared-altitude" : "radis-arrival-altitude"}>{paperAltitude(strip.cleared_altitude, transitionAltitude)}</strong>}
      </button>
      <button type="button" className="radis-flight-rules" aria-label={`VFR mark ${strip.callsign}`} aria-pressed={!!a?.vfr} disabled={readOnly} onClick={() => annotate(strip.callsign, "vfr", "", !a?.vfr)}>{vfr ? "V" : dep ? strip.flight_rules?.slice(0, 1) : ""}</button>
    </StripCell>
    <div className="radis-times">
      <SplitStripCell width="33.333%" borderColor={border} topClassName={pushDue ? "radis-push-due" : undefined} top={dep ? value(offBlock ? "AOBT" : "EOBT", offBlock ? strip.aobt ?? "" : strip.eobt, () => setOffBlock(strip.callsign, !offBlock), true, true) : value("EOBT", strip.eobt, undefined, true, true)} bottom={value("ATD", a?.atd ?? "", () => edit?.("atd", "ATD (UTC HHMM)", a?.atd ?? ""), false, true)}/>
      <SplitStripCell width="33.333%" borderColor={border} top={value("EET", strip.flight_plan_eet ?? "", undefined, false, true)} bottom={value("END/POB", endPobShown ? endPob : "", endPobClick, false, true, true)}/>
      <SplitStripCell width="33.334%" borderColor={border} top={value("ETA", strip.eldt, undefined, false, true)} bottom={value("ATA", paperClock(a?.ata), () => annotate(strip.callsign, "ata", "", !a?.ata), false, true)}/>
    </div>
    <StripCell borderColor={border} className={`radis-direction ${ctot ? "radis-has-ctot" : ""}`}>
      {ctot && <span className={`radis-ctot ${ctotState ? `radis-ctot-${ctotState}` : ""}`} aria-label={`CTOT ${strip.callsign}`}><small>CTOT</small><strong>{ctot}</strong></span>}
      <button className="radis-notes" disabled={readOnly} onClick={() => edit?.("notes", "RADIS notes", a?.notes ?? "")} aria-label={`Notes ${strip.callsign}`}>{a?.deicing ? "DE-ICE " : ""}{a?.notes}</button>
      <button type="button" className="radis-stand" onClick={() => edit?.("stand", "Stand", strip.stand)} disabled={readOnly || !strip.has_fp}>Stand<br/><strong>{strip.stand || "NIL"}</strong></button>
      <button type="button" className={`radis-direction-icon ${circuit ? "radis-circuit" : ""}`} onClick={() => open?.()} aria-label={`${circuit ? "Local" : dep ? "Departure" : "Arrival"} flight ${strip.callsign}`}>
        {directions.map(direction => <span className={`radis-flight-direction radis-${direction}-icon`} key={direction}><img src={direction === "departure" ? departureIcon : arrivalIcon} alt=""/><strong>{airport.slice(-2)}</strong></span>)}
      </button>
    </StripCell>
    <div className="radis-strip-date"><button type="button" ref={setActivatorNodeRef} {...attributes} onKeyDown={handleKeyDown as KeyboardEventHandler<HTMLButtonElement> | undefined} onPointerDown={e => {binPress.current = {x: e.clientX, y: e.clientY};}} onClick={e => {const press = binPress.current; binPress.current = null; if (sortable && !readOnly && e.detail > 0 && press && Math.hypot(e.clientX - press.x, e.clientY - press.y) < 5) {e.stopPropagation(); remove(strip.callsign);}}} aria-label={`Remove ${strip.callsign}`} className="radis-drag-handle"><img src={binIcon} alt=""/></button></div>
  </article>;
}
