import {useEffect, useRef, useState} from "react";
import type {FrontendStrip} from "@/api/models";
import type {ConnectedFlightCandidate} from "@/api/strip-board";
import {useWebSocketStore} from "@/store/store-hooks";
import {Dialog, DialogContent, DialogTitle} from "@/components/ui/dialog";
import {ListScrollbar} from "@/components/StripListPopup";
import {CLS_CMD_BEVEL} from "@/components/strip/shared";
import arrivalIcon from "./assets/arrival.png";
import departureIcon from "./assets/departure.png";
import "./radis-menus.css";

// The EKCH strip-list popup (title, count, SORT, DISMISS, scrollbar and scroll
// buttons), listing every flight at the airport: strips on the board, removed
// strips, and connected flights not yet on it. Only the row is RADIS's own: a
// small paper with the callsign, the direction marker and the strip's date.
type Row =
  | {kind: "board"; callsign: string; origin: string; destination: string; date?: string; strip: FrontendStrip}
  | {kind: "removed"; callsign: string; origin: string; destination: string; date?: string; strip: FrontendStrip}
  | {kind: "connected"; callsign: string; origin: string; destination: string; date?: undefined; flight: ConnectedFlightCandidate};

const SORT_MODES = [
  {key: "time", label: "TIME", compare: (a: Row, b: Row) => (b.date ?? "").localeCompare(a.date ?? "") || a.callsign.localeCompare(b.callsign)},
  {key: "callsign", label: "C/S", compare: (a: Row, b: Row) => a.callsign.localeCompare(b.callsign)},
] as const;
type SortKey = typeof SORT_MODES[number]["key"];

const FONT = {fontFamily: "var(--font-bay)", color: "black"} as const;

function paperDate(stamp: string | undefined) {
  return stamp ? `${stamp.slice(8, 10)}/${stamp.slice(5, 7)}/${stamp.slice(0, 4)}` : "";
}

function FlightListRow({row, airport, target, readOnly, onClick}: {row: Row; airport: string; target: RADISFlightListTarget; readOnly: boolean; onClick: () => void}) {
  const dep = row.origin === airport;
  const circuit = dep && row.destination === airport;
  const directions = circuit ? ["arrival", "departure"] : [dep ? "departure" : "arrival"];
  const disabled = readOnly;
  const status = row.kind === "removed" ? "REMOVED" : row.kind === "connected" ? "NOT ON BOARD" : "";
  const label = row.kind === "board" ? `Move ${row.callsign} to ${target.toLowerCase()}` : row.kind === "removed" ? `Restore ${row.callsign}` : `Add ${row.callsign}`;
  return <button type="button" className={`radis-list-strip radis-list-${row.kind}`} aria-label={label} disabled={disabled} onClick={onClick}>
    <span className="radis-list-callsign"><strong>{row.callsign}</strong>{status && <small>{status}</small>}</span>
    <span className={`radis-list-direction ${circuit ? "radis-list-circuit" : ""}`}>
      {directions.map(direction => <span key={direction}><img src={direction === "departure" ? departureIcon : arrivalIcon} alt=""/><strong>{airport.slice(-2)}</strong></span>)}
    </span>
    <span className="radis-list-date">{paperDate(row.date)}</span>
  </button>;
}

// Which column's heading opened the list: ACTIVE lists arrivals only and puts
// the flight in ACTIVE; PASSIVE lists every flight and puts it in passive.
export type RADISFlightListTarget = "ACTIVE" | "PASSIVE";

// A click puts the flight in the target column: a strip on the board is moved
// there, a removed one restored and then moved, a connected one admitted.
export function RADISFlightList({target, close, place, admit}: {target: RADISFlightListTarget; close: () => void; place: (callsign: string) => boolean; admit: (flight: ConnectedFlightCandidate) => boolean}) {
  const strips = useWebSocketStore(s => s.strips);
  const airport = useWebSocketStore(s => s.airport);
  const readOnly = useWebSocketStore(s => s.readOnly);
  const ready = useWebSocketStore(s => s.ownPluginReady);
  const live = useWebSocketStore(s => s.boardContext?.environment === "LIVE");
  const candidates = useWebSocketStore(s => s.connectedFlightCandidates);
  const find = useWebSocketStore(s => s.findConnectedFlights);
  const listRef = useRef<HTMLDivElement>(null);
  const [sortKey, setSortKey] = useState<SortKey>("time");
  const [sortOpen, setSortOpen] = useState(false);
  const [pendingSort, setPendingSort] = useState<SortKey>(sortKey);
  // FIND lived beside RESTORE; the list asks for the connected flights itself.
  useEffect(() => {if (live && ready && !readOnly) find("");}, [find, ready, readOnly, live]);

  const onBoard = new Set(strips.map(s => s.callsign));
  const rows: Row[] = [
    ...strips.map((strip): Row => {
      const base = {callsign: strip.callsign, origin: strip.origin, destination: strip.destination, date: strip.board_state?.created_at, strip};
      // A removed strip can be restored at any time; recovery_seconds only
      // limits automatic reappearance.
      return strip.board_state?.removed_at ? {kind: "removed", ...base} : {kind: "board", ...base};
    }),
    ...candidates.filter(f => !onBoard.has(f.callsign)).map((flight): Row => ({kind: "connected", callsign: flight.callsign, origin: flight.origin, destination: flight.destination, flight})),
  ].filter(row => target === "PASSIVE" || row.origin !== airport).sort(SORT_MODES.find(m => m.key === sortKey)!.compare);

  const activate = (row: Row) => {
    if (row.kind !== "connected") {if (place(row.callsign)) close();}
    else if (admit(row.flight)) close();
  };
  const scrollList = (step: 1 | -1) => {const el = listRef.current; if (el) el.scrollBy({top: step * el.clientHeight * 0.8, behavior: "smooth"});};
  const bevelButton = `flex items-center justify-center bg-[#B5B5B5] outline-none active:brightness-90 ${CLS_CMD_BEVEL}`;

  return <>
    <Dialog open onOpenChange={open => {if (!open) close();}}>
      <DialogContent className="radis-flight-list flex flex-col gap-0 p-0" style={{width: 494, height: "calc(100dvh - 80px)", background: "#D5D5D5"}}>
        <DialogTitle className="sr-only">Flight list</DialogTitle>
        <div className="flex shrink-0 items-center justify-center" style={{height: 71}}>
          <span style={{...FONT, fontWeight: 700, fontSize: 28}}>FLIGHT LIST</span>
        </div>
        <div className="flex shrink-0 items-stretch" style={{height: 55, padding: "0 10px", gap: 6}}>
          <div className="flex items-center justify-center border-2 border-t-[#393939] border-l-[#393939] border-b-[#CECECE] border-r-[#CECECE] shadow-[inset_2px_2px_2px_-1px_rgba(57,57,57,0.55),inset_-2px_-2px_2px_-1px_rgba(206,206,206,0.55)]" style={{width: 122, background: "#C3C3C3"}}>
            <span style={{...FONT, fontWeight: 700, fontSize: 24}}>{rows.length}</span>
          </div>
          <button type="button" className={bevelButton} style={{width: 136}} onClick={() => {setPendingSort(sortKey); setSortOpen(true);}}><span style={{...FONT, fontSize: 24}}>SORT</span></button>
          <button type="button" className={`${bevelButton} flex-1`} onClick={close}><span style={{...FONT, fontSize: 24}}>DISMISS</span></button>
        </div>
        <div className="flex flex-1 overflow-hidden" style={{padding: "8px 10px 0"}}>
          <ListScrollbar listRef={listRef} itemCount={rows.length}/>
          <div ref={listRef} className="radis-list-rows flex flex-1 flex-col overflow-y-auto [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
            {rows.map(row => <FlightListRow key={`${row.kind}:${row.kind === "connected" ? `${row.flight.cid}:${row.flight.logon_time}` : row.strip.id}:${row.callsign}`} row={row} airport={airport} target={target} readOnly={readOnly || !ready} onClick={() => activate(row)}/>)}
          </div>
        </div>
        <div className="flex shrink-0 items-stretch" style={{padding: "8px 10px 10px", gap: 6}}>
          {([["down", 1], ["up", -1]] as const).map(([dir, step]) => <button key={dir} type="button" aria-label={dir === "down" ? "Scroll down" : "Scroll up"} className={`${bevelButton} flex-1`} style={{height: "calc((100dvh - 80px) * 0.09)"}} onClick={() => scrollList(step)}>
            <span style={{display: "block", height: "25%", aspectRatio: "1.2 / 1", background: "black", clipPath: dir === "down" ? "polygon(0 0, 100% 0, 50% 100%)" : "polygon(50% 0, 100% 100%, 0 100%)"}}/>
          </button>)}
        </div>
      </DialogContent>
    </Dialog>
    <Dialog open={sortOpen} onOpenChange={o => !o && setSortOpen(false)}>
      <DialogContent className="overflow-hidden p-0" style={{width: 299, background: "#B3B3B3", border: "1px solid black", borderRadius: 0}}>
        <DialogTitle className="sr-only">Sort Options</DialogTitle>
        <div className="radis-list-sort" style={{margin: 13, border: "1px solid black", padding: 13, display: "flex", flexDirection: "column", gap: 12}}>
          {SORT_MODES.map(mode => <button key={mode.key} type="button" aria-pressed={pendingSort === mode.key} style={{background: pendingSort === mode.key ? "#1BFF16" : "#D6D6D6"}} onClick={() => setPendingSort(mode.key)}>{mode.label}</button>)}
          <div style={{display: "flex", gap: 8, marginTop: 8}}>
            <button type="button" className="radis-list-sort-dark" onClick={() => {setSortKey(pendingSort); setSortOpen(false);}}>OK</button>
            <button type="button" className="radis-list-sort-dark" onClick={() => setSortOpen(false)}>ESC</button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  </>;
}
