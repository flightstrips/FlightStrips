import {useEffect, useState} from "react";
import {AMAN_SEQUENCE_ORDER_COMMANDS, getActiveAMANRunwayGroups, getAMANMutationBlockReason, type AMANCommandRejection, type AMANConnectionState, type AMANFlight, type AMANState} from "@/api/aman";
import {Dialog, DialogContent, DialogTitle} from "@/components/ui/dialog";
import {useWebSocketStore} from "@/store/store-hooks";
import type {AMANAircraftTargetProps} from "./AMANAircraftTarget";
import {moveIntentFor} from "./AMANHoldingSequenceList";
import {participatesInTimeline} from "./presentation";

interface Move {
  source: HTMLElement;
  timeline: HTMLElement | null;
  board: string;
  runway: string;
  order: string[];
  from: number;
  to?: number;
  commandID?: string;
  error?: string;
}

function moveFeedback(result: AMANCommandRejection) {
  // The server can report a dependency failure after saving the move.
  return result.code === "dependency_unavailable"
    ? "Move outcome uncertain. Refresh the timeline and check the order before trying again."
    : `Move rejected · ${result.message}`;
}

export function useTimelineMove(state: AMANState | null, connection: AMANConnectionState, acc: boolean, unreliable: Set<string>) {
  const context = useWebSocketStore(s => s.boardContext);
  const readOnly = useWebSocketStore(s => s.readOnly);
  const fmp = useWebSocketStore(s => s.amanFMPAuthority);
  const families = useWebSocketStore(s => s.amanForcedFMP?.controller_sequencing_families);
  const syncing = useWebSocketStore(s => s.amanAwaitingSnapshot || s.reconciling);
  const pending = useWebSocketStore(s => s.amanPendingCommands);
  const rejections = useWebSocketStore(s => s.amanCommandRejections);
  const dismiss = useWebSocketStore(s => s.dismissAMANCommandRejection);
  const send = useWebSocketStore(s => s.sendAMANCommand);
  const [move, setMove] = useState<Move | null>(null);
  const [hover, setHover] = useState<string | null>(null);
  const board = JSON.stringify([context, state?.session_id, state?.airport]);
  const blocked = syncing || getAMANMutationBlockReason({state, connection_state: connection, read_only: readOnly,
    has_fmp_authority: fmp || (acc && Boolean(families?.length))}) !== null
    || Object.values(pending).some(c => AMAN_SEQUENCE_ORDER_COMMANDS.has(c.type) || c.type === "aman.rebuild_arrival_sequence");
  const active = new Set(state ? getActiveAMANRunwayGroups(state).map(g => g.id) : []);
  const eligible = (f: AMANFlight | undefined) => !blocked && f?.slot && f.slot.runway_group_id === f.runway_group_id
    && active.has(f.runway_group_id) && participatesInTimeline(f) && !f.expedited
    && f.data_status === "fresh" && !unreliable.has(f.callsign)
    && (fmp || (acc && f.star_family && families?.includes(f.star_family)));
  const movable = (f: AMANFlight | undefined) => eligible(f) && (f?.freeze_reason === "none" || f?.freeze_reason === "superstable");
  const sequence = (runway: string) => (state?.flights ?? []).filter(f => f.slot?.runway_group_id === runway && participatesInTimeline(f))
    .sort((a, b) => a.slot!.sequence - b.slot!.sequence);

  // Timing-only updates can advance the revision during a drag. Preserve the
  // reviewed order, including aircraft outside the visible time window.
  const current = move ? sequence(move.runway) : [];
  const valid = move && move.board === board && movable(current[move.from])
    && (move.to === undefined || eligible(current[move.to]))
    && current.length === move.order.length && current.every((f, i) => f.callsign === move.order[i]);
  useEffect(() => {
    if (!move) return;
    if (move.board !== board || (!valid && move.to === undefined)) {
      setMove(null);
      setHover(null);
    } else if (!valid && !move.commandID && !move.error) {
      setMove({...move, error: "Sequence or access changed. Start a new move from the live timeline."});
    }
  }, [board, move, valid]);

  function targetProps(flight: AMANFlight): AMANAircraftTargetProps["moveProps"] {
    if (!eligible(flight) || !flight.runway_group_id) return;
    const runway = flight.runway_group_id;
    const draggable = Boolean(movable(flight));
    const drop = move && valid && move.to === undefined && move.runway === runway && move.order[move.from] !== flight.callsign;
    const start = (source: HTMLElement) => {
      const order = sequence(runway).map(f => f.callsign);
      const timeline = source.closest<HTMLElement>('[role="region"]');
      return {source, timeline, order, board, runway, from: order.indexOf(flight.callsign)};
    };
    return {
      draggable,
      title: draggable ? "Drag onto another arrival to preview a move. Alt+↑ moves later, Alt+↓ earlier." : undefined,
      "aria-keyshortcuts": draggable ? "Alt+ArrowUp Alt+ArrowDown" : undefined,
      onKeyDown(event) {
        if (!draggable || !event.altKey || !["ArrowUp", "ArrowDown"].includes(event.key)) return;
        event.preventDefault();
        const draft = start(event.currentTarget);
        const to = draft.from + (event.key === "ArrowUp" ? 1 : -1);
        if (eligible(sequence(runway)[to])) setMove({...draft, to});
      },
      onDragStart(event) {
        if (!draggable) return event.preventDefault();
        event.dataTransfer.effectAllowed = "move";
        event.dataTransfer.setData("application/x-aman-move", flight.callsign);
        setMove(start(event.currentTarget));
      },
      onDragOver(event) {
        if (!drop) return;
        event.preventDefault();
        event.dataTransfer.dropEffect = "move";
        setHover(flight.callsign);
      },
      dropTarget: Boolean(drop && hover === flight.callsign),
      onDragLeave() { setHover(null); },
      onDragEnd() {
        setHover(null);
        setMove(previous => previous?.to === undefined ? null : previous);
      },
      onDrop(event) {
        if (!drop || event.dataTransfer.getData("application/x-aman-move") !== move.order[move.from]) return;
        event.preventDefault();
        setHover(null);
        setMove({...move, to: move.order.indexOf(flight.callsign)});
      },
    };
  }

  if (!move || move.to === undefined || move.board !== board) {
    const late = Object.values(rejections).find(r => r.command_type === "aman.move_flight");
    return {targetProps, preview: late && <div role="alert" className="absolute left-1/2 top-1/4 z-40 flex max-w-md -translate-x-1/2 items-center gap-3 rounded border bg-red-950 p-3 text-sm">
      {moveFeedback(late)}
      <button className="rounded border px-2 py-1" type="button" onClick={() => dismiss(late.command_id)}>Dismiss</button>
    </div>};
  }
  const {order, from, to, commandID} = move;
  const proposed = order.slice();
  proposed.splice(to, 0, ...proposed.splice(from, 1));
  const first = Math.min(from, to);
  const last = Math.max(from, to);
  const rejection = commandID && rejections[commandID];
  const waiting = commandID && pending[commandID];
  const error = move.error || (rejection && moveFeedback(rejection));
  const publish = () => {
    if (!valid || !state || commandID || error) return;
    const intent = moveIntentFor(current, from, to);
    const id = intent && send(intent, state);
    setMove(id ? {...move, commandID: id} : {...move, error: "Move not sent. Check the live sequence and try again."});
  };
  function close() {
    if (rejection && commandID) dismiss(commandID);
    setMove(null);
  }
  return {targetProps, preview: <Dialog open onOpenChange={open => { if (!open) close(); }}>
    <DialogContent onCloseAutoFocus={event => {
      event.preventDefault();
      const target = move.source.isConnected ? move.source : move.timeline;
      target?.focus({preventScroll: true});
    }} className="w-[min(26rem,calc(100vw-1rem))] gap-3 rounded border-2 border-[#dcdcdc] bg-[#5174b8] p-4 font-display text-sm text-white [&>button]:hidden">
      <DialogTitle>Sequence preview · {move.runway}</DialogTitle>
      <p className="text-center font-bold">{order[from]} {from < to ? "after" : "before"} {order[to]}</p>
      <div className="grid max-h-[45vh] grid-cols-[auto_1fr_1fr] overflow-auto rounded bg-[#203b68] text-center font-mono">
        <div className="col-span-3 grid grid-cols-subgrid bg-[#122a51] py-1"><span className="px-3">#</span><span>Original</span><span>Proposed</span></div>
        {proposed.slice(first, last + 1).map((callsign, index) => {
          const i = first + index;
          return <div key={callsign} className="col-span-3 grid grid-cols-subgrid border-t border-white/15 py-1">
            <span className="text-slate-300">{i + 1}</span>
            <span className={i === from ? "text-amber-200" : ""}>{order[i]}</span>
            <span className={i === to ? "bg-amber-200 font-bold text-slate-900" : ""}>{callsign}</span>
          </div>;
        })}
      </div>
      {error ? <p role="alert" className="rounded bg-red-950 p-2">{error}</p>
        : commandID ? <p role="status">{waiting ? "Publishing move…" : current.length === proposed.length && current.every((f, i) => f.callsign === proposed[i])
          ? "Live sequence matches the proposed order." : "Live sequence differs from the preview. Check the timeline."}</p>
        : <p>Only you can see this preview. AMAN checks spacing and recalculates times on publish. Other traffic may move.</p>}
      <div className="flex justify-end gap-2">
        <button type="button" className="rounded border px-3 py-1" onClick={close}>{commandID || error ? "Close" : "Cancel"}</button>
        {!commandID && !error && <button type="button" className="rounded border bg-[#a3d5e8] px-3 py-1 font-bold text-[#10265c] disabled:opacity-40" disabled={!valid} onClick={publish}>Publish</button>}
      </div>
    </DialogContent>
  </Dialog>};
}
