import { useEffect, useRef, useState } from "react"
import { ArrowLeft, ChevronRight, Loader2, LogIn, RefreshCw, Trash2 } from "lucide-react"
import { Button } from "@/components/ui/button"
import { useEscapeGuard } from "@/components/escape-guard"
import { formatClock, formatCount, formatDuration } from "@/lib/format"
import { useRecordingAuth } from "./auth"
import { SIGN_IN_EXPIRED } from "./errors"
import type { ServerLibraryApi } from "./use-server-library"
import { ServerUpload } from "./ServerUpload"
import { AccessPanel, AccessRequests, useAccessFocus } from "./AccessPanel"
import { useRecordingAccess } from "./use-recording-access"

export function ServerLibraryEntry({ onOpenLibrary }: { onOpenLibrary: () => void }) {
  const auth = useRecordingAuth()
  if (!auth.configured) return null
  return (
    <div className="space-y-2 border-t pt-4">
      <h3 className="text-[13.5px] font-medium">FlightStrips sessions</h3>
      <p className="text-xs text-muted-foreground">Radar traffic and strip activity saved automatically by your plugin.</p>
      <Button size="sm" variant="outline" disabled={auth.loading} onClick={auth.accountKey ? onOpenLibrary : () => void auth.login()}>
        {auth.loading ? <Loader2 className="animate-spin" /> : <LogIn />}
        {auth.loading ? "Checking sign-in…" : auth.accountKey ? "View my server sessions" : "Sign in with VATSIM"}
      </Button>
      {auth.error && <p role="alert" className="text-xs text-destructive">{auth.error}</p>}
    </div>
  )
}

export function ServerLibraryPanel({ library, onOpen, onDeleted }: { library: ServerLibraryApi; onOpen: (id: string) => void; onDeleted?: (id: string) => void }) {
  const auth = useRecordingAuth()
  // A failed open or delete and a failed list load are shown together (each once), so an expired sign-in behind either
  // always offers "Sign in again".
  const errors = [...new Set([auth.error, library.error, library.actionError].filter((message): message is string => !!message))]
  const access = useRecordingAccess(auth.configured)
  // Another controller's sessions, shared with this reviewer: read-only.
  const shared = library.owner
  const [confirmingId, setConfirmingId] = useState<string | null>(null)
  const trashButtons = useRef(new Map<string, HTMLButtonElement>())
  const keepButton = useRef<HTMLButtonElement>(null)
  const title = useRef<HTMLHeadingElement>(null)
  const panel = useRef<HTMLElement>(null)
  const [uploading, setUploading] = useState(false)
  const focusAfterChange = useAccessFocus(access, panel, title)
  // Switching views re-renders the heading; focus it afterwards so its new text is announced.
  const focusTitle = useRef(false)
  useEffect(() => {
    if (!focusTitle.current) return
    focusTitle.current = false
    title.current?.focus()
  }, [shared])
  useEffect(() => {
    if (confirmingId) keepButton.current?.focus()
  }, [confirmingId])
  // Return focus to the trash button, or to the heading once the row is gone.
  const closeConfirm = (id: string, removed: boolean) => {
    setConfirmingId(null)
    if (removed) title.current?.focus()
    else trashButtons.current.get(id)?.focus()
  }
  // Inside the Library dialog, Escape cancels the confirm instead of closing the dialog, and never closes it mid-delete.
  useEscapeGuard(() => {
    if (library.deletingId !== null) return true
    if (!confirmingId) return false
    closeConfirm(confirmingId, false)
    return true
  })
  const confirmDelete = async (id: string) => {
    const removed = await library.remove(id)
    if (removed) onDeleted?.(id)
    closeConfirm(id, removed)
  }
  const busy = library.openingId !== null || library.deletingId !== null
  const view = (owner: string | null) => {
    if (owner === shared || uploading || !library.view(owner)) return
    setConfirmingId(null)
    focusTitle.current = true
    // Back on their own sessions, the controller sees whether access changed meanwhile.
    if (owner === null) void access.refresh()
  }
  if (!auth.configured) return null
  return (
    <section ref={panel} aria-labelledby="server-recordings-title" className="space-y-3">
      <div className="flex items-center justify-between gap-2">
        <h2 id="server-recordings-title" ref={title} tabIndex={-1} className="tabular text-[13.5px] font-medium outline-none">
          {shared ? `Sessions of CID ${shared}` : "FlightStrips sessions"}
        </h2>
        {auth.accountKey && (
          <Button size="xs" variant="ghost" onClick={() => { void library.refresh(); if (!shared) void access.refresh() }} disabled={library.loading}>
            <RefreshCw className={library.loading ? "motion-safe:animate-spin" : undefined} /> Refresh
          </Button>
        )}
      </div>
      {auth.loading ? (
        <p role="status" className="text-sm text-muted-foreground">Checking VATSIM sign-in…</p>
      ) : !auth.accountKey ? (
        <>
          <p className="text-sm text-muted-foreground">Sign in to replay the radar traffic and strip activity your FlightStrips plugin saved to the server.</p>
          <Button size="sm" onClick={() => void auth.login()}><LogIn /> Sign in with VATSIM</Button>
        </>
      ) : (
        <>
          <div className="flex items-center justify-between gap-3 text-xs">
            <p className="min-w-0 truncate text-muted-foreground" title={auth.name ?? undefined}>Signed in as {auth.name}</p>
            <Button size="xs" variant="ghost" onClick={() => void auth.logout()}>Sign out</Button>
          </div>
          {shared ? (
            <Button size="xs" variant="outline" onClick={() => view(null)}><ArrowLeft /> My sessions</Button>
          ) : (
            <p className="text-xs text-muted-foreground">
              {access.overview?.enabled ? "Only you and reviewers you approve can access these sessions." : "Only you can access these sessions."}
            </p>
          )}
          {!shared && <AccessRequests access={access} onChange={focusAfterChange} />}
          {library.recordings === null && library.loading && <p role="status" className="text-sm text-muted-foreground">{shared ? "Loading sessions…" : "Loading your sessions…"}</p>}
          {library.recordings?.length === 0 && (
            <div className="rounded-xl border border-dashed border-line-strong px-4 py-6 text-sm text-muted-foreground">
              {shared ? `CID ${shared} has no saved sessions.` : "No sessions saved yet. Your updated FlightStrips plugin saves them while you control."}
            </div>
          )}
          {!!library.recordings?.length && (
            <ul aria-label="Server sessions" className="space-y-1">
              {library.recordings.map((recording) => (
                <li key={recording.id} className="space-y-2">
                  <div className="flex items-stretch gap-1">
                  <button
                    type="button"
                    onClick={() => onOpen(recording.id)}
                    disabled={busy}
                    aria-label={recording.status === "recording" ? `Follow ${recording.name} live` : recording.status === "interrupted" ? `Open ${recording.name}, interrupted` : `Replay ${recording.name}`}
                    className="flex w-full items-center gap-2 rounded-xl border px-3.5 py-3 text-left transition-colors duration-150 hover:bg-accent disabled:text-ink-off"
                  >
                    <span className="min-w-0 flex-1 space-y-0.5">
                      <span className="flex items-center gap-2">
                        <span className="block min-w-0 truncate text-[13.5px] font-medium">{recording.name}</span>
                        {recording.status === "recording" && (
                          <span className="inline-flex shrink-0 items-center gap-1 rounded-full bg-live px-1.5 py-px text-[10.5px] font-semibold uppercase tracking-wide text-live-foreground" data-testid="live-badge">
                            <span className="size-1.5 rounded-full bg-current motion-safe:animate-pulse" aria-hidden="true" />Live
                          </span>
                        )}
                      </span>
                      <span className="tabular block text-xs text-muted-foreground">
                        {new Date(recording.startedAt).toLocaleDateString(undefined, { dateStyle: "medium", timeZone: "UTC" })}
                        {" · "}{formatClock(recording.startedAt / 1000)} UTC
                      </span>
                      <span className="block text-xs text-muted-foreground">
                        {recording.status === "recording" ? "Recording now" : recording.status === "interrupted" ? "Interrupted" : formatDuration(((recording.endedAt ?? recording.startedAt) - recording.startedAt) / 1000)}
                        {" · "}{formatCount(recording.aircraftCount)} aircraft
                      </span>
                    </span>
                    {library.openingId === recording.id ? <Loader2 className="size-4 shrink-0 animate-spin" aria-label="Opening recording" /> : <ChevronRight className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />}
                  </button>
                  {!shared && <Button
                    type="button" size="icon" variant="ghost" className="h-auto shrink-0"
                    ref={(button) => { if (button) trashButtons.current.set(recording.id, button); else trashButtons.current.delete(recording.id) }}
                    aria-label={`Delete ${recording.name}`}
                    aria-expanded={confirmingId === recording.id}
                    aria-controls={confirmingId === recording.id ? `delete-confirm-${recording.id}` : undefined}
                    disabled={library.deletingId !== null || library.openingId === recording.id}
                    onClick={() => setConfirmingId(recording.id)}
                  >
                    <Trash2 />
                  </Button>}
                  </div>
                  {confirmingId === recording.id && (
                    <div
                      id={`delete-confirm-${recording.id}`} role="group" aria-label={`Confirm deleting ${recording.name}`}
                      onKeyDown={(event) => {
                        // Already handled by the dialog's escape guard when the panel is inside one.
                        if (event.key !== "Escape" || event.nativeEvent.defaultPrevented || library.deletingId !== null) return
                        event.stopPropagation()
                        closeConfirm(recording.id, false)
                      }}
                      className="space-y-2 rounded-xl border border-destructive/40 px-3.5 py-3 text-sm">
                      <p>Delete <span className="font-medium">{recording.name}</span>? This can't be undone.</p>
                      <div className="flex gap-2">
                        <Button type="button" size="xs" variant="destructive" disabled={busy} onClick={() => void confirmDelete(recording.id)}>
                          {library.deletingId === recording.id ? <Loader2 className="animate-spin" /> : <Trash2 />} Delete
                        </Button>
                        <Button ref={keepButton} type="button" size="xs" variant="ghost" disabled={library.deletingId !== null} onClick={() => closeConfirm(recording.id, false)}>Keep</Button>
                      </div>
                    </div>
                  )}
                </li>
              ))}
            </ul>
          )}
          {library.openingId && <Button size="sm" variant="outline" onClick={library.cancel}>Cancel opening</Button>}
          {library.hasMore && <Button size="sm" variant="ghost" disabled={library.loading} onClick={library.loadMore}>Load older sessions</Button>}
          {!shared && <ServerUpload onUploaded={(id) => void library.uploaded(id)} onBusyChange={setUploading} />}
          {!shared && (
            <AccessPanel
              access={access} onView={view} onChange={focusAfterChange}
              viewDisabled={uploading || library.deletingId !== null}
              shownErrors={[auth.error, library.error, library.actionError]}
            />
          )}
          {!shared && <p role="status" className="text-xs text-muted-foreground empty:hidden">{access.notice ?? ""}</p>}
        </>
      )}
      {errors.length > 0 && (
        <div role="alert" className="space-y-2 text-sm text-destructive">
          {errors.map((message) => <p key={message}>{message}</p>)}
          {errors.includes(SIGN_IN_EXPIRED) && <Button size="xs" variant="outline" onClick={() => void auth.login()}>Sign in again</Button>}
        </div>
      )}
    </section>
  )
}
