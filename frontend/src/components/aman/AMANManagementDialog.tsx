import type {ReactNode} from "react";
import {X} from "lucide-react";
import {Dialog, DialogContent, DialogTitle} from "@/components/ui/dialog";
import type {AMANCommandIntent, AMANCommandRejection, AMANMutationBlockReason, AMANPendingCommand, AMANState} from "@/api/aman";
import "./aman-management.css";

export interface ManagementProps {
  state: AMANState;
  block: AMANMutationBlockReason | null;
  pending: Record<string, AMANPendingCommand>;
  rejections: Record<string, AMANCommandRejection>;
  onCommand: (intent: AMANCommandIntent) => string | null;
  onClose: () => void;
}

export function AMANManagementDialog({
  state,
  title,
  icon,
  children,
  onClose,
}: {
  state: AMANState;
  title: string;
  icon: ReactNode;
  children: ReactNode;
  onClose: () => void;
}) {
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <DialogContent
        onOpenAutoFocus={(event) => {
          const input = (event.target as HTMLElement).querySelector<HTMLElement>("input[type=search],select");
          if (input) {
            event.preventDefault();
            input.focus();
          }
        }}
        className="aman-management max-h-[94dvh] w-[min(48rem,96vw)] gap-0 overflow-y-auto rounded-md border-slate-400 bg-slate-50 p-0 font-display text-sm text-slate-900 tabular-nums [&>button]:hidden"
      >
        <header className="flex items-center gap-2 bg-[#4568a8] px-4 py-2 text-white">
          {icon}
          <DialogTitle className="grow text-left text-base font-semibold">{title}</DialogTitle>
          <span className="hidden text-xs sm:inline">
            {state.airport} · {state.generated_at.slice(11, 19)} UTC
          </span>
          <button type="button" aria-label="Close" onClick={onClose} className="p-1 hover:bg-white/20">
            <X size={18} />
          </button>
        </header>
        {children}
      </DialogContent>
    </Dialog>
  );
}
