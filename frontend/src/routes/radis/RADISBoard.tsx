import {toast} from "sonner";
import {useLayoutEffect, useRef, useState, type CSSProperties, type ReactNode} from "react";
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
import CommandBarSettings from "@/components/commandbar/CommandBarSettings";
import VACSBTN from "@/components/commandbar/VACSBTN";
import Time from "@/components/Time";
import {RADISEditDialog} from "./RADISEditDialog";
import {RADIS_POINTS} from "./radisPoints";
import {radisInstruction} from "./instructions";
import {RADISStrip, RADISStripPreview, type RADISEdit} from "./RADISStrip";
import {RADISFlightPlan, type RADISFlightPlanMode} from "./RADISFlightPlan";
import {RADISSidRnavDialog} from "./RADISSidRnav";
import {RADISNewFlightPlan} from "./RADISNewFlightPlan";
import {RADISFlightList, type RADISFlightListTarget} from "./RADISFlightList";
import {RADISStandDialog} from "./RADISServices";
import {ArrStandDialog} from "@/components/strip/ArrStandDialog";
import {RADIS_DRAWN_STAND_AIRPORTS} from "@/components/strip/standAssignmentLayouts";
import {RADISTaxiMap} from "./RADISTaxiMap";
import {contentHeight, passiveSplit} from "./passiveSplit";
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
  const [taxiDraft, setTaxiDraft] = useState<{callsign: string; revision: StripRevision} | null>(null);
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
  // PASSIVE_BOTTOM starts level with the ACTIVE/RUNWAY split and gives or takes
  // space by how many strips each passive section holds. The split stays still
  // while a strip is dragged, so the bays do not move under the pointer.
  const leftColumn = useRef<HTMLDivElement>(null);
  const rightColumn = useRef<HTMLDivElement>(null);
  const [passiveBottom, setPassiveBottom] = useState<number | null>(null);
  // ACTIVE_BOTTOM splits the ACTIVE area in the middle and follows the strips
  // the same way.
  const [activeBottom, setActiveBottom] = useState<number | null>(null);
  const splitStrips = ["ACTIVE", "ACTIVE_BOTTOM", "PASSIVE_TOP", "PASSIVE_BOTTOM"].map(bay => byBay(bay).map(s => s.callsign).join()).join("|");
  const dragging = drag !== null;
  useLayoutEffect(() => {
    if (dragging) return;
    const measurePassive = () => {
      const heading = rightColumn.current?.querySelector<HTMLElement>(".radis-bay-title");
      const top = rightColumn.current?.querySelector<HTMLElement>(".radis-passive_top");
      const bottom = rightColumn.current?.querySelector<HTMLElement>(".radis-passive_bottom");
      const runwayTitle = leftColumn.current?.querySelector<HTMLElement>(".radis-runway-title");
      const runwayBay = leftColumn.current?.querySelector<HTMLElement>(".radis-runway");
      if (!heading || !top || !bottom || !runwayTitle || !runwayBay) return;
      // The column, not the bays: after a shrink PASSIVE_BOTTOM can still hold
      // its old height and overflow the column.
      const total = rightColumn.current!.clientHeight - heading.offsetHeight;
      if (total <= 0) return;
      const paper = rightColumn.current!.querySelector<HTMLElement>(".radis-strip");
      const slack = paper ? paper.getBoundingClientRect().height + (parseFloat(getComputedStyle(paper).marginBottom) || 0) : 0;
      const height = passiveSplit({total, top: contentHeight(top), bottom: contentHeight(bottom), base: runwayTitle.offsetHeight + runwayBay.offsetHeight, min: Math.max(48, total * .1), slack});
      setPassiveBottom(current => current !== null && Math.abs(current - height) < 1 ? current : height);
    };
    // The same rule for ACTIVE, with the default split in the middle of the
    // ACTIVE area.
    const measureActive = () => {
      const column = leftColumn.current;
      const heading = column?.querySelector<HTMLElement>(".radis-bay-title");
      const top = column?.querySelector<HTMLElement>(".radis-active");
      const bottom = column?.querySelector<HTMLElement>(".radis-active_bottom");
      const runwayTitle = column?.querySelector<HTMLElement>(".radis-runway-title");
      const runwayBay = column?.querySelector<HTMLElement>(".radis-runway");
      if (!column || !heading || !top || !bottom || !runwayTitle || !runwayBay) return;
      // The column, not the bays: after a shrink ACTIVE_BOTTOM can still hold
      // its old height and overflow the column.
      const total = column.clientHeight - heading.offsetHeight - runwayTitle.offsetHeight - runwayBay.offsetHeight;
      if (total <= 0) return;
      const paper = column.querySelector<HTMLElement>(".radis-strip");
      const slack = paper ? paper.getBoundingClientRect().height + (parseFloat(getComputedStyle(paper).marginBottom) || 0) : 0;
      const height = passiveSplit({total, top: contentHeight(top), bottom: contentHeight(bottom), base: total / 2, min: Math.max(48, total * .1), slack});
      setActiveBottom(current => current !== null && Math.abs(current - height) < 1 ? current : height);
    };
    const measure = () => {
      measurePassive();
      measureActive();
    };
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(measure);
    for (const column of [leftColumn.current, rightColumn.current]) if (column) observer.observe(column);
    return () => observer.disconnect();
  }, [splitStrips, runwayHeight, dragging]);
  const restore = useWebSocketStore(s => s.restoreStripBoardEntry);
  const admit = useWebSocketStore(s => s.admitConnectedFlight);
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
    return restore(callsign, target === "ACTIVE" ? "ACTIVE" : "PASSIVE_TOP");
  };
  const admitToBoard = (flight: ConnectedFlightCandidate, target: RADISFlightListTarget) =>
    !readOnly && admit(target === "ACTIVE" ? {...flight, target_bay: "ACTIVE"} : flight);
  const edit = (strip: FrontendStrip, field: RADISEdit["field"], title: string, value: string) => {if (field === "stand" && RADIS_DRAWN_STAND_AIRPORTS.has(airport)) {setFpl(null); setDrawnStand({callsign: strip.callsign, revision: stripRevision(strip, definition) ?? undefined});} else if (field === "stand" && definition?.capabilities.stands) {setFpl(null); setStandCallsign(strip.callsign);} else if (field === "sid") setSidPicker({callsign: strip.callsign, revision: stripRevision(strip, definition) ?? undefined}); else setMenu({callsign: strip.callsign, field, title, value,revision:stripRevision(strip,definition)??undefined});};
  const selected = strips.find(s => s.callsign === fpl?.callsign && !s.board_state?.removed_at);
  const taxiStrip = strips.find(s => s.callsign === taxiDraft?.callsign && radisInstruction(s, airport) === "taxi" && !s.board_state?.removed_at);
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
  const finishEdit = (queued: boolean) => {
    if (queued) setMenu(null);
    else toast.error("Edit could not be sent. Please try again.");
  };
  const submit = (selectedValue?: string) => {
    if (!menu || readOnly) return;
    const {callsign, field} = menu;
    const value = selectedValue ?? menu.value;
    if ((field === "heading" || field === "route_heading") && (value === "VA" || value === "CA")) finishEdit(annotate(callsign, "heading_mark", value, false, menu.revision));
    else if (["notes", "atd", "endurance_pob", "approach"].includes(field)) finishEdit(annotate(callsign, field as keyof StripAnnotations, value,false,menu.revision));
    else if (field === "route_heading") finishEdit(update(callsign, /^\d{1,3}$/.test(value) ? {heading: Number(value)} : {route: value.toUpperCase()},menu.revision));
    else finishEdit(update(callsign, {[field]: ["altitude", "heading"].includes(field) ? Number(value) : value},menu.revision));
  };
  const submitPoint = (point: string) => {
    if (!menu || readOnly) return;
    finishEdit(annotate(menu.callsign, "point", point, false, menu.revision));
  };
  const renderBay = (bay: RADISBay) => {const list = byBay(bay); return <RADISBayPanel bay={bay} strips={list}>{list.map(strip => <RADISStrip key={strip.id ?? strip.callsign} strip={strip} open={(mode = "view") => setFpl({callsign: strip.callsign, mode})} edit={(field, title, value) => edit(strip, field, title, value)} taxi={() => {const revision = stripRevision(strip, definition); if (revision) setTaxiDraft({callsign: strip.callsign, revision});}}/>)}</RADISBayPanel>;};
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
        <div className="radis-left" ref={leftColumn} style={activeBottom === null ? undefined : {"--radis-active-bottom-height": `${activeBottom}px`} as CSSProperties}><h1 className="radis-bay-title">ACTIVE{headingIcons("ACTIVE")}</h1>{renderBay("ACTIVE")}{renderBay("ACTIVE_BOTTOM")}<h2 className="radis-runway-title"><span role="separator" tabIndex={0} aria-label="Runway area height" aria-orientation="horizontal" aria-valuemin={15} aria-valuemax={60} aria-valuenow={Math.round(runwayHeight)} onKeyDown={e => {if (["ArrowUp", "ArrowDown", "Home", "End"].includes(e.key)) {e.preventDefault(); setRunwayHeight(h => e.key === "Home" ? 15 : e.key === "End" ? 60 : Math.max(15, Math.min(60, h + (e.key === "ArrowUp" ? 1 : -1))));}}} onPointerDown={e => {runwayDrag.current = {y: e.clientY, height: runwayHeight}; e.currentTarget.setPointerCapture(e.pointerId);}} onPointerMove={e => {if (e.currentTarget.hasPointerCapture(e.pointerId)) setRunwayHeight(Math.max(15, Math.min(60, runwayDrag.current.height + (runwayDrag.current.y - e.clientY) / window.innerHeight * 100)));}}>RUNWAY</span></h2>{renderBay("RUNWAY")}</div>
        <div className="radis-right" ref={rightColumn} style={passiveBottom === null ? undefined : {"--radis-passive-bottom-height": `${passiveBottom}px`} as CSSProperties}><h2 className="radis-bay-title">PASSIVE{headingIcons("PASSIVE")}</h2>{renderBay("PASSIVE_TOP")}{renderBay("PASSIVE_BOTTOM")}</div>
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
      <div className="radis-shared-controls"><VACSBTN/><CommandBarSettings/></div>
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
    {taxiDraft && taxiStrip && <RADISTaxiMap key={taxiStrip.callsign} airport={airport} callsign={taxiStrip.callsign} value={taxiStrip.board_state?.annotations.taxi ?? ""} disabled={readOnly} choose={point => {annotate(taxiStrip.callsign, "taxi", point, false, taxiDraft.revision); setTaxiDraft(null);}} close={() => setTaxiDraft(null)}/>}
    {flightList && <RADISFlightList target={flightList} close={() => setFlightList(null)} place={callsign => placeOnBoard(callsign, flightList)} admit={flight => admitToBoard(flight, flightList)}/>}
    <RADISNewFlightPlan open={newPlan && canCreate} close={() => setNewPlan(false)}/>
    <RADISFlightPlan strip={selected} mode={fpl?.mode} onClose={() => setFpl(null)} edit={edit}/>
    {sidPickerStrip && <RADISSidRnavDialog key={sidPickerStrip.callsign} strip={sidPickerStrip} revision={sidPicker?.revision} close={() => setSidPicker(null)}/>}
  </div>;
}
