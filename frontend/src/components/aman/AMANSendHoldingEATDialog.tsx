import {useId, useState} from "react";

import {Dialog, DialogContent, DialogDescription, DialogTitle} from "@/components/ui/dialog";
import {useWebSocketStore} from "@/store/store-hooks";

const CONTROLLER_CALLSIGN = /^[A-Z0-9]+(?:_+[A-Z0-9]+)+$/;

export function AMANSendHoldingEATDialog({callsign, message, blockReason, onClose}: {
  callsign: string;
  message: string | null;
  blockReason: string | null;
  onClose: () => void;
}) {
  const controllers = useWebSocketStore(state => state.controllers);
  const submitPrivateMessage = useWebSocketStore(state => state.submitPrivateMessage);
  const [recipient, setRecipient] = useState("");
  const [submission, setSubmission] = useState<{message: string; queued: boolean} | null>(null);
  const [sendError, setSendError] = useState<string | null>(null);
  const controllerListId = useId();
  const descriptionId = useId();
  const controllerCallsigns = [...new Set(controllers.map(controller => controller.callsign))].filter(callsign => CONTROLLER_CALLSIGN.test(callsign)).sort();
  const recipientCallsign = recipient.trim().toUpperCase();
  const validRecipient = CONTROLLER_CALLSIGN.test(recipientCallsign);
  const queued = submission?.queued === true;
  const sending = submission !== null && !queued;
  const preview = submission?.message ?? message;

  return <Dialog open onOpenChange={open => { if (!open && !sending) onClose(); }}>
    <DialogContent aria-describedby={descriptionId} className="w-[min(28rem,calc(100vw-1rem))] border-2 border-[#dcdcdc] bg-[#5174b8] font-display text-sm text-white [&>button:last-child]:hidden">
      <DialogTitle>Send holding EAT · {callsign}</DialogTitle>
      <DialogDescription className="text-white" id={descriptionId}>Send a EuroScope private message to a controller.</DialogDescription>
      <form className="grid gap-3" onSubmit={async event => {
        event.preventDefault();
        if (submission !== null || blockReason !== null || message === null || !validRecipient) return;
        setSubmission({message, queued: false});
        setSendError(null);
        const result = await submitPrivateMessage(recipientCallsign, message);
        if (!result.queued) {
          setSubmission(null);
          setSendError(result.error || "EuroScope could not queue the message.");
          return;
        }
        setSubmission({message, queued: true});
      }}>
        <label className="grid gap-1">
          Controller callsign
          <input autoComplete="off" autoFocus className="rounded border border-[#dcdcdc] bg-[#244477] p-2 text-white placeholder:text-slate-300 disabled:opacity-60" disabled={submission !== null} list={controllerListId} onChange={event => {
            setRecipient(event.target.value);
            setSendError(null);
          }} placeholder="EKCH_APP" spellCheck={false} value={recipient} />
        </label>
        <datalist id={controllerListId}>
          {controllerCallsigns.map(callsign => <option key={callsign} value={callsign} />)}
        </datalist>
        {preview !== null && <p aria-label="Message preview" className="rounded border border-[#dcdcdc] bg-[#244477] p-2 font-mono ph-no-capture">{preview}</p>}
        {queued && <p role="status">Queued for EuroScope. Delivery is unconfirmed.</p>}
        {!queued && blockReason && <p role="status">{blockReason}</p>}
        {recipientCallsign && !validRecipient && <p role="status">Enter a controller callsign such as EKCH_APP.</p>}
        {sendError && <p role="alert">{sendError}</p>}
        <div className="flex justify-end gap-2">
          <button className="rounded border border-[#dcdcdc] px-3 py-1 disabled:opacity-40" disabled={sending} onClick={onClose} type="button">{queued ? "Done" : "Cancel"}</button>
          {!queued && <button className="rounded border border-[#dcdcdc] bg-[#a3d5e8] px-3 py-1 font-bold text-[#10265c] disabled:opacity-40" disabled={sending || blockReason !== null || message === null || !validRecipient} type="submit">{sending ? "Waiting for EuroScope…" : "Send message"}</button>}
        </div>
      </form>
    </DialogContent>
  </Dialog>;
}
