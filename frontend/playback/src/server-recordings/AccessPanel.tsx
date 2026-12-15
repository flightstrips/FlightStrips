import { useId, useState, type FormEvent } from "react"
import { Check, ChevronRight, Loader2, Send, X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { isCid } from "./decode"
import { SIGN_IN_EXPIRED } from "./errors"
import { useRecordingAuth } from "./auth"
import type { AccessEntry } from "./types"
import type { RecordingAccessApi } from "./use-recording-access"

const outgoingStatus: Record<AccessEntry["status"], string> = {
  pending: "Waiting for approval",
  approved: "Approved",
  declined: "Declined",
  revoked: "Access removed",
}

const row = "flex items-center gap-2 rounded-xl border px-3.5 py-2.5 text-sm"

/** Requests waiting for the controller's decision, shown above their sessions. */
export function AccessRequests({ access }: { access: RecordingAccessApi }) {
  const pending = access.overview?.incoming.filter((entry) => entry.status === "pending") ?? []
  const busy = access.busyCid !== null
  if (pending.length === 0) return null
  return (
    <section aria-labelledby="access-requests-title" className="space-y-2">
      <h3 id="access-requests-title" className="text-[13.5px] font-medium">Access requests</h3>
      <ul className="space-y-1" aria-label="Access requests">
        {pending.map((entry) => (
          <li key={entry.cid} className={row}>
            <span className="tabular min-w-0 flex-1 break-words">CID {entry.cid}</span>
            <Button size="xs" disabled={busy} onClick={() => void access.decide(entry.cid, "approved")} aria-label={`Approve CID ${entry.cid}`}>
              {access.busyCid === entry.cid ? <Loader2 className="animate-spin" /> : <Check />} Approve
            </Button>
            <Button size="xs" variant="ghost" disabled={busy} onClick={() => void access.decide(entry.cid, "declined")} aria-label={`Decline CID ${entry.cid}`}>
              <X /> Decline
            </Button>
          </li>
        ))}
      </ul>
    </section>
  )
}

/** Who can see the controller's sessions, and a reviewer's requests to other controllers. */
export function AccessPanel({ access, onView }: { access: RecordingAccessApi; onView: (owner: string) => void }) {
  const auth = useRecordingAuth()
  const [cid, setCid] = useState("")
  const [invalid, setInvalid] = useState(false)
  const inputId = useId()
  const errorId = useId()
  const overview = access.overview
  if (!overview) return access.error ? <AccessError message={access.error} onSignIn={() => void auth.login()} /> : null
  const approved = overview.incoming.filter((entry) => entry.status === "approved")
  const busy = access.busyCid !== null
  const submit = async (event: FormEvent) => {
    event.preventDefault()
    const value = cid.trim()
    if (!isCid(value)) {
      setInvalid(true)
      return
    }
    setInvalid(false)
    if (await access.request(value)) setCid("")
  }

  if (approved.length === 0 && !overview.isReviewer && !access.error) return null
  return (
    <div className="space-y-4 border-t pt-4">
      {approved.length > 0 && (
        <section aria-labelledby="access-grants-title" className="space-y-2">
          <h3 id="access-grants-title" className="text-[13.5px] font-medium">Who can see my sessions</h3>
          <ul className="space-y-1" aria-label="Who can see my sessions">
            {approved.map((entry) => (
              <li key={entry.cid} className={row}>
                <span className="tabular min-w-0 flex-1 break-words">
                  CID {entry.cid}
                  {!entry.active && <span className="text-muted-foreground"> · no longer a reviewer</span>}
                </span>
                <Button size="xs" variant="ghost" disabled={busy} onClick={() => void access.decide(entry.cid, "revoked")} aria-label={`Revoke access for CID ${entry.cid}`}>
                  {access.busyCid === entry.cid ? <Loader2 className="animate-spin" /> : <X />} Revoke
                </Button>
              </li>
            ))}
          </ul>
        </section>
      )}
      {overview.isReviewer && (
        <section aria-labelledby="review-title" className="space-y-2">
          <h3 id="review-title" className="text-[13.5px] font-medium">Other controllers' sessions</h3>
          <form className="flex items-start gap-2" onSubmit={(event) => void submit(event)} noValidate>
            <div className="min-w-0 flex-1 space-y-1">
              <label htmlFor={inputId} className="sr-only">Controller VATSIM CID</label>
              <Input
                id={inputId} className="h-8" inputMode="numeric" autoComplete="off" placeholder="Controller CID" value={cid}
                maxLength={10} aria-invalid={invalid} aria-describedby={invalid ? errorId : undefined}
                onChange={(event) => { setCid(event.target.value); setInvalid(false) }}
              />
              {invalid && <p id={errorId} className="text-xs text-destructive">Enter a VATSIM CID.</p>}
            </div>
            <Button type="submit" size="sm" variant="outline" disabled={busy}>
              {busy && access.busyCid === cid.trim() ? <Loader2 className="animate-spin" /> : <Send />} Request access
            </Button>
          </form>
          {overview.outgoing.length > 0 && (
            <ul className="space-y-1" aria-label="Your access requests">
              {overview.outgoing.map((entry) => (
                <li key={entry.cid} className={row}>
                  {entry.status === "approved" ? (
                    <button type="button" className="flex min-w-0 flex-1 items-center gap-2 text-left hover:underline" onClick={() => onView(entry.cid)} aria-label={`Open sessions of CID ${entry.cid}`}>
                      <span className="tabular min-w-0 flex-1 truncate">CID {entry.cid}</span>
                      <ChevronRight className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
                    </button>
                  ) : (
                    <span className="tabular min-w-0 flex-1 break-words">
                      CID {entry.cid} <span className="text-muted-foreground">· {outgoingStatus[entry.status]}</span>
                    </span>
                  )}
                  {(entry.status === "declined" || entry.status === "revoked") && (
                    <Button size="xs" variant="ghost" disabled={busy} onClick={() => void access.request(entry.cid)} aria-label={`Ask CID ${entry.cid} again`}>Ask again</Button>
                  )}
                  <Button size="xs" variant="ghost" disabled={busy} onClick={() => void access.withdraw(entry.cid)}
                    aria-label={entry.status === "pending" ? `Withdraw request to CID ${entry.cid}` : `Remove CID ${entry.cid}`}>
                    {access.busyCid === entry.cid ? <Loader2 className="animate-spin" /> : <X />} {entry.status === "pending" ? "Withdraw" : "Remove"}
                  </Button>
                </li>
              ))}
            </ul>
          )}
        </section>
      )}
      {access.error && <AccessError message={access.error} onSignIn={() => void auth.login()} />}
    </div>
  )
}

function AccessError({ message, onSignIn }: { message: string; onSignIn: () => void }) {
  return (
    <div role="alert" className="space-y-2 text-sm text-destructive">
      <p>{message}</p>
      {message === SIGN_IN_EXPIRED && <Button size="xs" variant="outline" onClick={onSignIn}>Sign in again</Button>}
    </div>
  )
}
