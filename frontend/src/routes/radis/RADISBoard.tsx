import {useEffect, useEffectEvent, useRef, useState, type CSSProperties, type ReactNode} from "react";
import {DndContext, DragOverlay, KeyboardSensor, useSensor, useSensors, useDroppable, type DragEndEvent, type DragMoveEvent} from "@dnd-kit/core";
import {SortableContext, verticalListSortingStrategy, sortableKeyboardCoordinates} from "@dnd-kit/sortable";
import type {FrontendStrip} from "@/api/models";
import {stripRevision, type StripRevision, type StripAnnotations, type ConnectedFlightCandidate} from "@/api/strip-board";
import {RADIS_BAYS,type RADISBay} from "./bays";
import {RADISDropSideContext, radisCollisionDetection, type RADISDropSide} from "./collision";
import {useStripSensors} from "@/components/bays/useStripSensors";
import {useWebSocketStore} from "@/store/store-hooks";
import {AirportSwitcher} from "@/components/AirportSwitcher";
import ATIS from "@/components/commandbar/ATIS";
import Time from "@/components/Time";
import {RADISEditDialog} from "./RADISEditDialog";
import {RADIS_POINTS} from "./radisPoints";
import {RADISStrip, RADISStripPreview, type RADISEdit} from "./RADISStrip";
import {RADISFlightPlan, type RADISFlightPlanMode} from "./RADISFlightPlan";
import {RADISSidRnavDialog} from "./RADISSidRnav";
import {RADISNewFlightPlan} from "./RADISNewFlightPlan";
import {RADISFlightList, type RADISFlightListTarget} from "./RADISFlightList";
import {RADISStandDialog} from "./RADISServices";
import {ArrStandDialog} from "@/components/strip/ArrStandDialog";
import {RADIS_DRAWN_STAND_AIRPORTS} from "@/components/strip/standAssignmentLayouts";
import {RADISTaxiMap} from "./RADISTaxiMap";
import "./radis.css";
import aircraftIcon from "./assets/aircraft.svg";
import trayIcon from "./assets/tray.svg";

// The tray opens the flight list (all flights, removed ones too) and the
// aircraft opens NEW, in place of the command bar's FIND, NEW and RESTORE.
function RADISHeadingIcons({list, create}: {list: () => void; create?: () => void}) {
  return <span className="radis-heading-icons"><button type="button" className="radis-heading-icon" aria-label="Flight list" onClick={list}><img src={trayIcon} alt=""/></button><button type="button" className="radis-heading-icon" aria-label="New flight plan" disabled={!create} onClick={create}><img src={aircraftIcon} alt=""/></button></span>;
}

function RADISBayPanel({bay, strips, children}: {bay: RADISBay; strips: FrontendStrip[]; children: ReactNode}) {
  const {setNodeRef, isOver: overBay, over} = useDroppable({id: bay});
  // Outline the bay while the drag is over it or any of its strips, as on EKCH.
  const isOver = overBay || over?.data.current?.radisBay === bay;
  return <section ref={setNodeRef} aria-label={bay.replaceAll("_", " ")} className={`radis-bay radis-${bay.toLowerCase()} ${isOver ? "is-over" : ""}`} data-strip-scroll-container="true">
    <SortableContext items={strips.map(s => s.callsign)} strategy={verticalListSortingStrategy}>{children}</SortableContext>
  </section>;
}

export default function RADISBoard() {
  const strips = useWebSocketStore(s => s.strips);
  const readOnly = useWebSocketStore(s => s.readOnly);
  const definition = useWebSocketStore(s => s.boardDefinition);
  // The flight list opened from a heading places its flight in that column.
  const [flightList,setFlightList]=useState<RADISFlightListTarget | null>(null);
  const [drag, setDrag] = useState<{callsign: string; revision: StripRevision | null} | null>(null);
  const move = useWebSocketStore(s => s.moveBoardStrip);
  const update = useWebSocketStore(s => s.updateBoardStrip);
  const annotate = useWebSocketStore(s => s.annotateStrip);
  const runway = useWebSocketStore(s => s.runwaySetup);
  const metar = useWebSocketStore(s => s.metar);
  const atis = useWebSocketStore(s => s.depAtisCode);
  const [newPlan,setNewPlan] = useState(false);
  const canCreate = !readOnly && !!definition?.actions.includes("strip.create-local");
  const headingIcons = (target: RADISFlightListTarget) => <RADISHeadingIcons list={() => setFlightList(target)} create={canCreate ? () => setNewPlan(true) : undefined}/>;
  const [standCallsign, setStandCallsign] = useState<string | null>(null);
  const [drawnStand, setDrawnStand] = useState<{callsign: string; revision?: StripRevision} | null>(null);
  const [taxiCallsign, setTaxiCallsign] = useState<string | null>(null);
  const airport = useWebSocketStore(s => s.airport);
  const [menu, setMenu] = useState<RADISEdit | null>(null);
  const [sidPicker, setSidPicker] = useState<Pick<RADISEdit, "callsign" | "revision"> | null>(null);
  const [fpl, setFpl] = useState<{callsign: string; mode: RADISFlightPlanMode} | null>(null);
  const [runwayHeight, setRunwayHeight] = useState(26);
  const runwayDrag = useRef({y: 0, height: 26});
  const wind = metar?.match(/\b(\d{3}|VRB)(\d{2})(?:G(\d{2}))?KT\b/);
  const windLabel = wind ? `${wind[1]} / ${wind[2]}${wind[3] ? ` G${wind[3]}` : ""}` : "—";
  // The EKCH strip sensors: a 5px mouse move starts a drag, and touch holds briefly
  // in a scrollable bay so a swipe still scrolls it.
  const [mouseSensor, touchSensor] = useStripSensors();
  const sensors = useSensors(mouseSensor, touchSensor, useSensor(KeyboardSensor, {coordinateGetter: sortableKeyboardCoordinates}));
  const byBay = (bay: string) => strips.filter(s => s.bay === bay && !s.board_state?.removed_at).sort((a, b) => a.sequence - b.sequence || (a.id ?? 0) - (b.id ?? 0));
  const restore = useWebSocketStore(s => s.restoreStripBoardEntry);
  const admit = useWebSocketStore(s => s.admitConnectedFlight);
  // A restored or admitted strip that still has to be placed.
  const [pending, setPending] = useState<{callsign: string; target: RADISFlightListTarget} | null>(null);
  // PASSIVE: the placement of a new strip, arrivals at the very top of
  // PASSIVE_TOP and departures as its lowest strip (PASSIVE_BOTTOM is for push
  // approval). ACTIVE: arrivals at the very top of ACTIVE.
  const place = (strip: FrontendStrip, target: RADISFlightListTarget) => {
    const bay = target === "ACTIVE" ? "ACTIVE" : "PASSIVE_TOP";
    if (strip.bay === bay) return true;
    if (strip.origin !== airport) return move(strip.callsign, bay, null);
    const last = byBay(bay).at(-1);
    return move(strip.callsign, bay, last?.callsign ?? null);
  };
  const placeOnBoard = (callsign: string, target: RADISFlightListTarget) => {
    const strip = strips.find(s => s.callsign === callsign);
    if (!strip || readOnly) return false;
    if (!strip.board_state?.removed_at) return place(strip, target);
    if (!restore(callsign)) return false;
    setPending({callsign, target});
    return true;
  };
  // An admitted flight enters PASSIVE where the backend places new strips; one
  // picked for ACTIVE moves there once its strip arrives.
  const admitToBoard = (flight: ConnectedFlightCandidate, target: RADISFlightListTarget) => {
    if (readOnly || !admit(flight)) return false;
    if (target === "ACTIVE") setPending({callsign: flight.callsign, target});
    return true;
  };
  // A restored or admitted strip needs its new revision before it can move.
  const finishPending = useEffectEvent((strip: FrontendStrip, target: RADISFlightListTarget) => {setPending(null); place(strip, target);});
  useEffect(() => {
    const strip = pending ? strips.find(s => s.callsign === pending.callsign) : undefined;
    if (pending && strip && !strip.board_state?.removed_at) finishPending(strip, pending.target);
  }, [pending, strips]);
  const edit = (strip: FrontendStrip, field: RADISEdit["field"], title: string, value: string) => {if (field === "stand" && RADIS_DRAWN_STAND_AIRPORTS.has(airport)) {setFpl(null); setDrawnStand({callsign: strip.callsign, revision: stripRevision(strip, definition) ?? undefined});} else if (field === "stand" && definition?.capabilities.stands) {setFpl(null); setStandCallsign(strip.callsign);} else if (field === "sid") setSidPicker({callsign: strip.callsign, revision: stripRevision(strip, definition) ?? undefined}); else setMenu({callsign: strip.callsign, field, title, value,revision:stripRevision(strip,definition)??undefined});};
  const selected = strips.find(s => s.callsign === fpl?.callsign && !s.board_state?.removed_at);
  const taxiStrip = strips.find(s => s.callsign === taxiCallsign && !s.board_state?.removed_at);
  const sidPickerStrip = strips.find(s => s.callsign === sidPicker?.callsign && !s.board_state?.removed_at);
  const draggedStrip = drag && strips.find(s => s.callsign === drag.callsign && !s.board_state?.removed_at);
  // Which half of the strip under the pointer it is over, kept for every
  // move: moving within one strip changes no collision.
  const [dropSide, setDropSide] = useState<RADISDropSide>(null);
  const followDrag = ({collisions}: DragMoveEvent) => {
    const hit = collisions?.[0];
    // Only a strip hit carries a side; a bay or the delete target, or a keyboard
    // drag, leaves the last one.
    if (typeof hit?.data?.radisBelow !== "boolean") return;
    const below: boolean = hit.data.radisBelow;
    setDropSide(side => side?.over === hit.id && side.below === below ? side : {over: hit.id, below});
  };
  const dragEnd = ({active, over}: DragEndEvent) => {
    setDrag(null);
    setDropSide(null);
    if (readOnly || !over || active.id === over.id) return;
    const targetStrip = strips.find(s => s.callsign === over.id);
    const bay = targetStrip?.bay ?? String(over.id);
    if (!RADIS_BAYS.includes(bay as RADISBay)) return;
    const ordered = byBay(bay).filter(s => s.callsign !== active.id);
    let index = targetStrip ? ordered.findIndex(s => s.callsign === targetStrip.callsign) : ordered.length;
    const original = byBay(bay);
    const fromIndex = original.findIndex(s => s.callsign === active.id);
    if (targetStrip && fromIndex >= 0 && fromIndex < original.findIndex(s => s.callsign === targetStrip.callsign)) index++;
    // From another bay, land above or below the strip under it, matching the gap shown while dragging.
    else if (targetStrip && fromIndex < 0 && dropSide?.over === over.id && dropSide.below) index++;
    move(String(active.id), bay as RADISBay, index > 0 ? ordered[index - 1].callsign : null, drag?.revision ?? undefined);
  };
  const submit = (selectedValue?: string) => {
    if (!menu || readOnly) return;
    const {callsign, field} = menu;
    const value = selectedValue ?? menu.value;
    if ((field === "heading" || field === "route_heading") && (value === "VA" || value === "CA")) annotate(callsign, "heading_mark", value, false, menu.revision);
    else if (["notes", "atd", "endurance_pob", "approach"].includes(field)) annotate(callsign, field as keyof StripAnnotations, value,false,menu.revision);
    else if (field === "route_heading") update(callsign, /^\d{1,3}$/.test(value) ? {heading: Number(value)} : {route: value.toUpperCase()},menu.revision);
    else update(callsign, {[field]: ["altitude", "heading"].includes(field) ? Number(value) : value},menu.revision);
    setMenu(null);
  };
  const submitPoint = (point: string) => {
    if (!menu || readOnly) return;
    annotate(menu.callsign, "point", point, false, menu.revision);
    setMenu(null);
  };
  const renderBay = (bay: RADISBay) => {const list = byBay(bay); return <RADISBayPanel bay={bay} strips={list}>{list.map(strip => <RADISStrip key={strip.id ?? strip.callsign} strip={strip} open={(mode = "view") => setFpl({callsign: strip.callsign, mode})} edit={(field, title, value) => edit(strip, field, title, value)} taxi={() => setTaxiCallsign(strip.callsign)} bayCount={list.length}/>)}</RADISBayPanel>;};
  return <div className="radis-view" style={{"--radis-runway-height": `${runwayHeight}dvh`} as CSSProperties}>
    <DndContext
      sensors={sensors}
      collisionDetection={radisCollisionDetection}
      onDragStart={({active}) => {
        // A move event can land after the last drop; start each drag without a side.
        setDropSide(null);
        const strip = strips.find(s => s.callsign === active.id);
        if (strip) setDrag({callsign: strip.callsign, revision: stripRevision(strip, definition)});
      }}
      onDragMove={followDrag}
      onDragOver={followDrag}
      onDragCancel={() => {setDrag(null); setDropSide(null);}}
      onDragEnd={dragEnd}
    >
      <RADISDropSideContext.Provider value={dropSide}><main className="radis-board" aria-label="RADIS board">
        <div className="radis-left"><h1 className="radis-bay-title">ACTIVE{headingIcons("ACTIVE")}</h1>{renderBay("ACTIVE")}{renderBay("ACTIVE_BOTTOM")}<h2 className="radis-runway-title"><span role="separator" tabIndex={0} aria-label="Runway area height" aria-orientation="horizontal" aria-valuemin={15} aria-valuemax={60} aria-valuenow={Math.round(runwayHeight)} onKeyDown={e => {if (["ArrowUp", "ArrowDown", "Home", "End"].includes(e.key)) {e.preventDefault(); setRunwayHeight(h => e.key === "Home" ? 15 : e.key === "End" ? 60 : Math.max(15, Math.min(60, h + (e.key === "ArrowUp" ? 1 : -1))));}}} onPointerDown={e => {runwayDrag.current = {y: e.clientY, height: runwayHeight}; e.currentTarget.setPointerCapture(e.pointerId);}} onPointerMove={e => {if (e.currentTarget.hasPointerCapture(e.pointerId)) setRunwayHeight(Math.max(15, Math.min(60, runwayDrag.current.height + (runwayDrag.current.y - e.clientY) / window.innerHeight * 100)));}}>RUNWAY</span></h2>{renderBay("RUNWAY")}</div>
        <div className="radis-right"><h2 className="radis-bay-title">PASSIVE{headingIcons("PASSIVE")}</h2>{renderBay("PASSIVE_TOP")}{renderBay("PASSIVE_BOTTOM")}</div>
      </main></RADISDropSideContext.Provider>
    <footer className="radis-commandbar" aria-label="RADIS command bar">
      <AirportSwitcher compact/>
      <div className="radis-toolbar-field" role="group" aria-label="Departure runways">
        <span>DEP</span><span className="radis-toolbar-runway">{runway.departure.join("/") || "—"}</span>
      </div>
      <div className="radis-toolbar-field" role="group" aria-label="Arrival runways">
        <span>ARR</span><span className="radis-toolbar-runway">{runway.arrival.join("/") || "—"}</span>
      </div>
      <div className="radis-toolbar-field"><span>QNH</span><b>{metar?.match(/\bQ(\d{4})\b/)?.[1] ?? "—"}</b></div>
      <ATIS label={metar?.match(/\bQ(\d{4})\b/)?.[1] ?? "—"} className="my-0"/>
      <b className="radis-toolbar-atis" aria-label="ATIS">{atis || "—"}</b>
      <b className="radis-toolbar-wind" aria-label="Wind">{windLabel}</b>
      <span className="radis-toolbar-space"/>
      {readOnly && <span role="status">READ ONLY</span>}
      <div className="radis-clock"><Time/></div>
    </footer>
      <DragOverlay dropAnimation={{duration: 100}} style={{opacity: 0.5, pointerEvents: "none", touchAction: "none"}}>
        {draggedStrip && <RADISStripPreview strip={draggedStrip}/>}
      </DragOverlay>
    </DndContext>
    <RADISEditDialog key={menu ? `${menu.callsign}:${menu.field}` : "closed"} menu={menu} setMenu={setMenu} submit={submit} point={submitPoint} points={RADIS_POINTS[airport?.toUpperCase() ?? ""]}/>
    {standCallsign && strips.find(s => s.callsign === standCallsign && !s.board_state?.removed_at) && <RADISStandDialog strip={strips.find(s => s.callsign === standCallsign)!} close={() => setStandCallsign(null)}/>}
    {drawnStand && (() => {
      const strip = strips.find(s => s.callsign === drawnStand.callsign && !s.board_state?.removed_at);
      return strip && <ArrStandDialog
        open
        callsign={strip.callsign}
        currentStand={strip.stand}
        satAllowed={!!definition?.capabilities.stands && !!strip.has_fp}
        textPilotAllowed={!!definition?.capabilities.text_pilot}
        onLegacyAssign={stand => !readOnly && update(strip.callsign, {stand}, drawnStand.revision)}
        onOpenChange={open => { if (!open) setDrawnStand(null); }}
      />;
    })()}
    {taxiStrip && <RADISTaxiMap key={taxiStrip.callsign} airport={airport} callsign={taxiStrip.callsign} value={taxiStrip.board_state?.annotations.taxi ?? ""} disabled={readOnly} choose={point => {annotate(taxiStrip.callsign, "taxi", point, false, stripRevision(taxiStrip, definition) ?? undefined); setTaxiCallsign(null);}} close={() => setTaxiCallsign(null)}/>}
    {flightList && <RADISFlightList target={flightList} close={() => setFlightList(null)} place={callsign => placeOnBoard(callsign, flightList)} admit={flight => admitToBoard(flight, flightList)}/>}
    <RADISNewFlightPlan open={newPlan && canCreate} close={() => setNewPlan(false)}/>
    <RADISFlightPlan strip={selected} mode={fpl?.mode} onClose={() => setFpl(null)} edit={edit}/>
    {sidPickerStrip && <RADISSidRnavDialog key={sidPickerStrip.callsign} strip={sidPickerStrip} revision={sidPicker?.revision} close={() => setSidPicker(null)}/>}
  </div>;
}
