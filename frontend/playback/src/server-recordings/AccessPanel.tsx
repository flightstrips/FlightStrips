import { useCallback, useEffect, useId, useRef, useState, type FormEvent, type ReactNode, type RefObject } from "react"
import { Check, ChevronRight, Loader2, Send, X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { formatDateTime } from "@/lib/format"
import { MAX_ACCESS, parseAccessDuration, type AccessDuration, type AccessUnit } from "./access-duration"
import { isCid } from "./decode"
import { SIGN_IN_EXPIRED } from "./errors"
import { useRecordingAuth } from "./auth"
import type { AccessEntry } from "./types"
import type { AccessAction, AccessList, RecordingAccessApi } from "./use-recording-access"

const outgoingStatus: Record<AccessEntry["status"], string> = {
  pending: "Waiting for approval",
  approved: "Approved",
  declined: "Declined",
  revoked: "Access removed",
}

function outgoingLabel(entry: AccessEntry): string {
  return entry.expired ? `Expired${entry.expiresAt === null ? "" : ` ${formatDateTime(entry.expiresAt)}`}` : outgoingStatus[entry.status]
}

const row = "flex items-center gap-2 rounded-xl border px-3.5 py-2.5 text-sm"
const heading = "text-[13.5px] font-medium outline-none"
const empty = "rounded-xl border border-dashed border-line-strong px-4 py-4 text-sm text-muted-foreground"

/** Called just before a change starts, with the list and row it was made from. */
export type FocusAfterChange = (list: AccessList, index: number) => void

/**
 * A changed row usually disappears once the server's result is reloaded.
 * Focus then moves to the row that took its place, the list's heading, or
 * the fallback, instead of being lost to the dialog.
 */
export function useAccessFocus(access: RecordingAccessApi, root: RefObject<HTMLElement | null>, fallback: RefObject<HTMLElement | null>): FocusAfterChange {
  const target = useRef<{ list: AccessList; index: number } | null>(null)
  const busy = access.busyCid !== null
  useEffect(() => {
    const next = target.current
    if (!next || busy) return
    target.current = null
    const container = root.current
    // Only move focus that the change took away; never steal it from a
    // control that is still there, even outside this section of the dialog.
    // A dialog moves focus to its own container when the focused row is
    // removed, so focus on anything that wraps this section counts as lost.
    const active = document.activeElement
    const lost = !active || active === document.body || !active.isConnected || active.matches(":disabled") || (container !== null && active.contains(container))
    if (!lost) return
    const rows = container ? [...container.querySelectorAll<HTMLElement>(`[data-access-list="${next.list}"] > li`)] : []
    const candidate = rows[Math.min(next.index, rows.length - 1)]
    const button = candidate?.querySelector<HTMLElement>("[data-access-action]:not(:disabled)") ?? candidate?.querySelector<HTMLElement>("button:not(:disabled)")
    const title = container?.querySelector<HTMLElement>(`[data-access-heading="${next.list}"]`)
    ;(button ?? title ?? fallback.current)?.focus()
  })
  return useCallback((list, index) => { target.current = { list, index } }, [])
}

function Spinner({ access, cid, action, icon }: { access: RecordingAccessApi; cid: string; action: AccessAction | AccessAction[]; icon: ReactNode }) {
  const actions = Array.isArray(action) ? action : [action]
  return access.busyCid === cid && access.busyAction !== null && actions.includes(access.busyAction) ? <Loader2 className="animate-spin" /> : <>{icon}</>
}

/** One waiting request. The controller sets how long access lasts before approving it. */
function AccessRequestRow({ access, entry, onDecide }: { access: RecordingAccessApi; entry: AccessEntry; onDecide: (status: "approved" | "declined", duration: AccessDuration | null) => void }) {
  const [value, setValue] = useState("1")
  const [unit, setUnit] = useState<AccessUnit>("days")
  const [invalid, setInvalid] = useState(false)
  const input = useRef<HTMLInputElement>(null)
  const errorId = useId()
  const busy = access.busyCid !== null
  const approve = (event: FormEvent) => {
    event.preventDefault()
    const duration = parseAccessDuration(value, unit)
    setInvalid(duration === null)
    if (duration) onDecide("approved", duration)
    else input.current?.focus()
  }
  return (
    <li className="space-y-2 rounded-xl border px-3.5 py-2.5 text-sm">
      <p className="tabular break-words">CID {entry.cid} <span className="text-muted-foreground">wants to see your sessions</span></p>
      <form className="flex flex-wrap items-center gap-2" onSubmit={approve} noValidate>
        <div role="group" aria-label={`Access length for CID ${entry.cid}`} className="flex items-center gap-2">
          <span className="text-xs text-muted-foreground" aria-hidden="true">For</span>
          <Input
            ref={input} className="h-8 w-16" inputMode="numeric" autoComplete="off" aria-label={`Number of ${unit}`} value={value} disabled={busy}
            aria-invalid={invalid} aria-describedby={invalid ? errorId : undefined}
            onChange={(event) => { setValue(event.target.value); setInvalid(false) }}
          />
          <Select value={unit} onValueChange={(next) => { setUnit(next as AccessUnit); setInvalid(false) }} disabled={busy}>
            <SelectTrigger size="sm" aria-label="Hours or days"><SelectValue /></SelectTrigger>
            <SelectContent position="popper">
              <SelectItem value="hours">hours</SelectItem>
              <SelectItem value="days">days</SelectItem>
            </SelectContent>
          </Select>
        </div>
        <div className="ml-auto flex gap-2">
          <Button type="submit" size="xs" disabled={busy} data-access-action aria-label={`Approve CID ${entry.cid}`}>
            <Spinner access={access} cid={entry.cid} action="approved" icon={<Check />} /> Approve
          </Button>
          <Button type="button" size="xs" variant="ghost" disabled={busy} onClick={() => onDecide("declined", null)} aria-label={`Decline CID ${entry.cid}`}>
            <Spinner access={access} cid={entry.cid} action="declined" icon={<X />} /> Decline
          </Button>
        </div>
      </form>
      {invalid && <p id={errorId} className="text-xs text-destructive">Enter a whole number from 1 to {MAX_ACCESS[unit]} {unit}.</p>}
    </li>
  )
}

/** Requests waiting for the controller's decision, shown first under sharing. */
export function AccessRequests({ access, onChange }: { access: RecordingAccessApi; onChange?: FocusAfterChange }) {
  // Oldest first: a request that arrives while the list is open is added below, not under the pointer.
  const pending = access.overview?.incoming.filter((entry) => entry.status === "pending").sort((a, b) => a.requestedAt - b.requestedAt) ?? []
  const error = access.actionList === "requests" ? access.actionError : null
  if (pending.length === 0 && !error) return null
  const decide = (cid: string, index: number, status: "approved" | "declined", duration: AccessDuration | null) => {
    onChange?.("requests", index)
    if (duration) void access.decide(cid, status, duration)
    else void access.decide(cid, status)
  }
  return (
    <section aria-labelledby="access-requests-title" className="space-y-2">
      <h3 id="access-requests-title" data-access-heading="requests" tabIndex={-1} className={heading}>Waiting for your answer</h3>
      {pending.length > 0 && (
        <ul className="space-y-1" aria-label="Access requests" data-access-list="requests">
          {pending.map((entry, index) => (
            <AccessRequestRow key={entry.cid} access={access} entry={entry} onDecide={(status, duration) => decide(entry.cid, index, status, duration)} />
          ))}
        </ul>
      )}
      {error && <AccessError message={error} />}
    </section>
  )
}

interface AccessSectionProps {
  access: RecordingAccessApi
  /** Messages already shown elsewhere in the dialog, such as an expired sign-in. */
  shownErrors?: (string | null)[]
  onChange?: FocusAfterChange
}

function AccessErrors({ access, list, shownErrors }: { access: RecordingAccessApi; list: AccessList; shownErrors: (string | null)[] }) {
  const errors = [access.actionList === list ? access.actionError : null, access.loadError && !shownErrors.includes(access.loadError) ? access.loadError : null]
  return <>{errors.map((message, index) => message && <AccessError key={index} message={message} />)}</>
}

/** While there is nothing to show yet: loading, or a server without session sharing. */
function AccessPending({ access, shownErrors }: { access: RecordingAccessApi; shownErrors: (string | null)[] }) {
  if (access.loadError) return shownErrors.includes(access.loadError) ? null : <AccessError message={access.loadError} />
  return <p role="status" className="text-sm text-muted-foreground">{access.loaded ? "This server does not support shared sessions." : "Loading shared sessions…"}</p>
}

/** Who can see the controller's sessions, until when. */
export function AccessGrants({ access, shownErrors = [], onChange }: AccessSectionProps) {
  if (!access.overview) return <AccessPending access={access} shownErrors={shownErrors} />
  const approved = access.overview.incoming.filter((entry) => entry.status === "approved")
  const pending = access.overview.incoming.length - approved.length
  const busy = access.busyCid !== null
  return (
    <section aria-labelledby="access-grants-title" className="space-y-2">
      <h3 id="access-grants-title" data-access-heading="grants" tabIndex={-1} className={heading}>Have access now</h3>
      {approved.length === 0 ? (
        <p className={empty}>{pending > 0 ? "Nobody else can see your sessions yet." : "Nobody else can see your sessions. When a controller asks, their request shows here."}</p>
      ) : (
        <ul className="space-y-1" aria-label="Who can see my sessions" data-access-list="grants">
          {approved.map((entry, index) => (
            <li key={entry.cid} className={row}>
              <span className="tabular min-w-0 flex-1 break-words">
                CID {entry.cid}
                {entry.expiresAt !== null && <span className="block text-xs text-muted-foreground">Until {formatDateTime(entry.expiresAt)}</span>}
              </span>
              <Button size="xs" variant="ghost" disabled={busy} onClick={() => { onChange?.("grants", index); void access.decide(entry.cid, "revoked") }} aria-label={`Revoke access for CID ${entry.cid}`}>
                <Spinner access={access} cid={entry.cid} action="revoked" icon={<X />} /> Revoke
              </Button>
            </li>
          ))}
        </ul>
      )}
      <AccessErrors access={access} list="grants" shownErrors={shownErrors} />
    </section>
  )
}

/** Ask for another controller's sessions, and open the ones already shared. */
export function AccessOutgoing({ access, onView, viewDisabled, shownErrors = [], onChange }: AccessSectionProps & { onView: (owner: string) => void; viewDisabled?: boolean }) {
  const [cid, setCid] = useState("")
  /** The field's latest value, so a finished request never clears a CID typed since. */
  const draft = useRef(cid)
  draft.current = cid
  const [invalid, setInvalid] = useState(false)
  const input = useRef<HTMLInputElement>(null)
  const inputId = useId()
  const errorId = useId()
  const hintId = useId()
  if (!access.overview) return <AccessPending access={access} shownErrors={shownErrors} />
  const outgoing = access.overview.outgoing
  const busy = access.busyCid !== null
  const submit = async (event: FormEvent) => {
    event.preventDefault()
    const value = cid.trim()
    if (!isCid(value)) {
      setInvalid(true)
      input.current?.focus()
      return
    }
    setInvalid(false)
    if (await access.request(value) && draft.current.trim() === value) setCid("")
  }
  const change = (index: number, start: () => void) => {
    onChange?.("outgoing", index)
    start()
  }
  return (
    <div className="space-y-5">
      <form className="space-y-1.5" onSubmit={(event) => void submit(event)} noValidate>
        <label htmlFor={inputId} className={heading}>Controller VATSIM CID</label>
        <div className="flex items-start gap-2">
          {/* No maxLength: a pasted 11-digit value must be refused, not cut into another CID. */}
          <Input
            ref={input} id={inputId} className="h-8 min-w-0 flex-1" inputMode="numeric" autoComplete="off" placeholder="For example 1234567" value={cid}
            aria-invalid={invalid} aria-describedby={invalid ? errorId : hintId}
            onChange={(event) => { setCid(event.target.value); setInvalid(false) }}
          />
          <Button type="submit" size="sm" disabled={busy}>
            {busy && access.busyAction === "request" && access.busyCid === cid.trim() ? <Loader2 className="animate-spin" /> : <Send />} Request access
          </Button>
        </div>
        {invalid ? <p id={errorId} className="text-xs text-destructive">Enter a VATSIM CID.</p>
          : <p id={hintId} className="text-xs text-muted-foreground">They decide whether you can see their sessions, and for how long.</p>}
      </form>
      <section aria-labelledby="review-title" className="space-y-2">
        <h3 id="review-title" data-access-heading="outgoing" tabIndex={-1} className={heading}>Controllers you asked</h3>
        {outgoing.length === 0 ? <p className={empty}>No requests yet. Enter a controller's CID above to ask for their sessions.</p> : (
          <ul className="space-y-1" aria-label="Your access requests" data-access-list="outgoing">
            {outgoing.map((entry, index) => (
              <li key={entry.cid} className={row}>
                {entry.status === "approved" ? (
                  <button type="button" className="flex min-w-0 flex-1 items-center gap-2 text-left hover:underline disabled:no-underline disabled:opacity-60" disabled={viewDisabled} onClick={() => onView(entry.cid)} aria-label={`Open sessions of CID ${entry.cid}`}
                    aria-describedby={entry.expiresAt !== null ? `${inputId}-until-${entry.cid}` : undefined}>
                    <span className="tabular min-w-0 flex-1 truncate">
                      CID {entry.cid}
                      {entry.expiresAt !== null && <span id={`${inputId}-until-${entry.cid}`} className="block text-xs text-muted-foreground">Until {formatDateTime(entry.expiresAt)}</span>}
                    </span>
                    <ChevronRight className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
                  </button>
                ) : (
                  <span className="tabular min-w-0 flex-1 break-words">
                    CID {entry.cid} <span className="text-muted-foreground">· {outgoingLabel(entry)}</span>
                  </span>
                )}
                {(entry.status === "declined" || entry.status === "revoked") && (
                  <Button size="xs" variant="ghost" disabled={busy} onClick={() => change(index, () => void access.request(entry.cid))} aria-label={`Ask again: CID ${entry.cid}`}>
                    <Spinner access={access} cid={entry.cid} action="request" icon={null} />Ask again
                  </Button>
                )}
                <Button size="xs" variant="ghost" disabled={busy} onClick={() => change(index, () => void access.withdraw(entry.cid))}
                  aria-label={entry.status === "pending" ? `Withdraw request to CID ${entry.cid}` : `Remove CID ${entry.cid}`}>
                  <Spinner access={access} cid={entry.cid} action="withdraw" icon={<X />} /> {entry.status === "pending" ? "Withdraw" : "Remove"}
                </Button>
              </li>
            ))}
          </ul>
        )}
      </section>
      <AccessErrors access={access} list="outgoing" shownErrors={shownErrors} />
    </div>
  )
}

function AccessError({ message }: { message: string }) {
  const auth = useRecordingAuth()
  return (
    <div role="alert" className="space-y-2 text-sm text-destructive">
      <p>{message}</p>
      {message === SIGN_IN_EXPIRED && <Button size="xs" variant="outline" onClick={() => void auth.login()}>Sign in again</Button>}
    </div>
  )
}
