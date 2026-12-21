import {useEffect, useState} from "react";
import {AMAN_SEQUENCE_ORDER_COMMANDS, getActiveAMANRunwayGroups, getAMANMutationBlockReason, type AMANCommandRejection, type AMANConnectionState, type AMANFlight, type AMANRelativeMove, type AMANState} from "@/api/aman";
import {Dialog, DialogContent, DialogTitle} from "@/components/ui/dialog";
import {useWebSocketStore} from "@/store/store-hooks";
import type {AMANAircraftTargetProps} from "./AMANAircraftTarget";
import {AMANSequenceDraft} from "./AMANSequenceDraft";
import {participatesInTimeline} from "./presentation";

interface Move {
  source: HTMLElement;
  timeline: HTMLElement | null;
  board: string;
  runway: string;
  order: string[];
  from: number;
  edits?: AMANRelativeMove[];
  commandID?: string;
  error?: string;
}

function relativeMove(order: string[], from: number, to: number): AMANRelativeMove {
  return from < to
    ? {callsign: order[from], after_callsign: order[to]}
    : {callsign: order[from], before_callsign: order[to]};
}

function anchor(edit: AMANRelativeMove) {
  return "after_callsign" in edit ? edit.after_callsign : edit.before_callsign;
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
  const flights = new Map(current.map(f => [f.callsign, f]));
  const valid = move && move.board === board && !blocked
    && (move.edits ? move.edits.every(edit => movable(flights.get(edit.callsign)) && eligible(flights.get(anchor(edit)))) : movable(current[move.from]))
    && current.length === move.order.length && current.every((f, i) => f.callsign === move.order[i]);
  useEffect(() => {
    if (!move) return;
    if (move.board !== board || (!valid && !move.edits)) {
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
    const drop = move && valid && !move.edits && move.runway === runway && move.order[move.from] !== flight.callsign;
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
        if (eligible(sequence(runway)[to])) setMove({...draft, edits: [relativeMove(draft.order, draft.from, to)]});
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
        setMove(previous => previous?.edits ? previous : null);
      },
      onDrop(event) {
        if (!drop || event.dataTransfer.getData("application/x-aman-move") !== move.order[move.from]) return;
        event.preventDefault();
        setHover(null);
        setMove({...move, edits: [relativeMove(move.order, move.from, move.order.indexOf(flight.callsign))]});
      },
    };
  }

  if (!move?.edits || move.board !== board) {
    const late = Object.values(rejections).find(r => r.command_type === "aman.move_flight");
    return {targetProps, preview: late && <div role="alert" className="absolute left-1/2 top-1/4 z-40 flex max-w-md -translate-x-1/2 items-center gap-3 rounded border bg-red-950 p-3 text-sm">
      {moveFeedback(late)}
      <button className="rounded border px-2 py-1" type="button" onClick={() => dismiss(late.command_id)}>Dismiss</button>
    </div>};
  }
  const {order, edits, commandID} = move;
  const proposed = order.slice();
  for (const edit of edits) {
    proposed.splice(proposed.indexOf(edit.callsign), 1);
    proposed.splice(proposed.indexOf(anchor(edit)) + ("after_callsign" in edit ? 1 : 0), 0, edit.callsign);
  }
  const changed = proposed.some((id, i) => order[i] !== id);
  const latest = edits.at(-1);
  const rejection = commandID && rejections[commandID];
  const waiting = commandID && pending[commandID];
  const error = move.error || (rejection && moveFeedback(rejection));
  const publish = () => {
    if (!valid || !state || commandID || error || !changed) return;
    const [first, ...rest] = edits;
    const id = send({type: "aman.move_flight", runway_group_id: move.runway, ...first, ...(rest.length ? {additional_moves: rest} : {})}, state);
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
    }} className="w-[min(30rem,calc(100vw-1rem))] gap-3 rounded border-2 border-[#dcdcdc] bg-[#5174b8] p-4 font-display text-sm text-white [&>button]:hidden">
      <DialogTitle>Sequence preview · {move.runway}</DialogTitle>
      <p aria-live="polite" className="text-center font-bold">{latest
        ? `${edits.length} ${edits.length === 1 ? "move" : "moves"} · ${latest.callsign} ${"after_callsign" in latest ? "after" : "before"} ${anchor(latest)}`
        : "Original sequence"}</p>
      <AMANSequenceDraft original={order} proposed={proposed} latest={latest?.callsign}
        canMove={id => Boolean(valid && !error && !commandID && movable(flights.get(id)))}
        canAnchor={id => Boolean(eligible(flights.get(id)))}
        onMove={(from, to) => setMove({...move, edits: [...edits, relativeMove(proposed, from, to)]})}
      />
      {error ? <p role="alert" className="rounded bg-red-950 p-2">{error}</p>
        : commandID ? <p role="status">{waiting ? "Publishing move…" : current.length === proposed.length && current.every((f, i) => f.callsign === proposed[i])
          ? "Live sequence matches the proposed order." : "Live sequence differs from the preview. Check the timeline."}</p>
        : <p>Drag more aircraft in Proposed or use the arrows. Only you see this draft. AMAN checks spacing and calculates times on publish.</p>}
      <div className="flex justify-end gap-2">
        {!commandID && !error && <button type="button" className="mr-auto rounded border px-3 py-1 disabled:opacity-40" disabled={!edits.length} onClick={() => setMove({...move, edits: edits.slice(0, -1)})}>Undo</button>}
        <button type="button" className="rounded border px-3 py-1" onClick={close}>{commandID || error ? "Close" : "Cancel"}</button>
        {!commandID && !error && <button type="button" className="rounded border bg-[#a3d5e8] px-3 py-1 font-bold text-[#10265c] disabled:opacity-40" disabled={!valid || !changed} onClick={publish}>Publish</button>}
      </div>
    </DialogContent>
  </Dialog>};
}
