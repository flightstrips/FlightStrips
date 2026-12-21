import {useLayoutEffect, useRef, useState} from "react";
import {ArrowDown, ArrowUp, GripVertical} from "lucide-react";
import {cn} from "@/lib/utils";

export function AMANSequenceDraft({original, proposed, latest, canMove, canAnchor, onMove}: {
  original: string[];
  proposed: string[];
  latest?: string;
  canMove: (callsign: string) => boolean;
  canAnchor: (callsign: string) => boolean;
  onMove: (from: number, to: number) => void;
}) {
  const [drag, setDrag] = useState<number | null>(null);
  const [over, setOver] = useState<number | null>(null);
  const latestRow = useRef<HTMLDivElement>(null);
  const position = latest ? proposed.indexOf(latest) : -1;
  useLayoutEffect(() => {
    latestRow.current?.scrollIntoView?.({block: "nearest"});
  }, [latest, position]);
  const reset = () => {
    setDrag(null);
    setOver(null);
  };
  return <div className="max-h-[45vh] overflow-y-auto rounded bg-[#203b68] text-center font-mono">
    <div className="sticky top-0 grid grid-cols-[2rem_1fr_1.2fr_4.5rem] bg-[#122a51] py-1 text-xs">
      <span>#</span><span>Original</span><span>Proposed</span><span>Move</span>
    </div>
    {proposed.map((id, i) => {
      const movable = canMove(id);
      const drop = drag !== null && drag !== i && canMove(proposed[drag]) && canAnchor(id);
      return <div key={id} ref={i === position ? latestRow : null}
        className={cn("grid scroll-mt-6 grid-cols-[2rem_1fr_1.2fr_4.5rem] items-center border-t border-white/15 py-0.5",
          drop && over === i && "bg-[#5174b8] outline-2 -outline-offset-2 outline-amber-200")}
        onDragOver={event => {
          if (!drop) return;
          event.preventDefault();
          setOver(i);
        }}
        onDragLeave={() => setOver(null)}
        onDrop={event => {
          event.preventDefault();
          if (drop && event.dataTransfer.getData("application/x-aman-draft") === proposed[drag]) onMove(drag, i);
          reset();
        }}>
        <span className="text-slate-300">{i + 1}</span>
        <span className="text-slate-200">{original[i]}</span>
        <div draggable={movable} data-draft-aircraft={id}
          className={cn("flex items-center justify-center gap-1 rounded py-1 font-bold", movable && "cursor-grab",
            original[i] !== id && "bg-[#a3d5e8] text-[#10265c]", latest === id && "bg-amber-200 text-slate-900")}
          onDragStart={event => {
            if (!movable) return event.preventDefault();
            event.dataTransfer.effectAllowed = "move";
            event.dataTransfer.setData("application/x-aman-draft", id);
            setDrag(i);
          }}
          onDragEnd={reset}>
          {movable && <GripVertical size={14} aria-hidden />}{id}
        </div>
        <div className="flex justify-center gap-1">
          {[-1, 1].map(step => {
            const to = i + step;
            const Icon = step < 0 ? ArrowUp : ArrowDown;
            return <button key={step} type="button" aria-label={`Move ${id} ${step < 0 ? "earlier" : "later"}`}
              className="rounded border border-white/40 p-1 hover:bg-[#5174b8] disabled:opacity-25"
              disabled={!movable || to < 0 || to >= proposed.length || !canAnchor(proposed[to])}
              onClick={() => onMove(i, to)}><Icon size={16} aria-hidden /></button>;
          })}
        </div>
      </div>;
    })}
  </div>;
}
