import { useEffect, useId, useRef, useState } from "react"
import { ArrowLeft, ChevronRight, History, Loader2, RefreshCw, Trash2, UserRoundCheck, Users } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { useEscapeGuard } from "@/components/escape-guard"
import { PANEL_LABEL_CLASS } from "@/hooks/use-toolbar-fit"
import { cn } from "@/lib/utils"
import { formatClock, formatCount, formatDuration } from "@/lib/format"
import { useRecordingAuth } from "./auth"
import { SignInButton } from "./SignInButton"
import { SIGN_IN_EXPIRED } from "./errors"
import type { ServerLibraryApi } from "./use-server-library"
import { ServerUpload } from "./ServerUpload"
import { AccessGrants, AccessOutgoing, AccessRequests, useAccessFocus } from "./AccessPanel"
import type { ServerRecordingSummary } from "./types"
import type { RecordingAccessApi } from "./use-recording-access"

/** The parts of the sessions dialog. */
export type ServerSection = "mine" | "shared" | "sharing"

export const SERVER_SHORTCUTS = [
  { section: "mine", label: "My sessions", icon: History },
  { section: "shared", label: "Other controllers", icon: Users },
] as const satisfies readonly { section: ServerSection; label: string; icon: unknown }[]

/** The way to the server sessions from a start panel or the Library; signed out, what signing in gives. */
export function ServerLibraryEntry({ onOpenServer, className }: { onOpenServer: (section: ServerSection) => void; className?: string }) {
  const auth = useRecordingAuth()
  const titleId = useId()
  if (!auth.configured) return null
  return (
    <section aria-labelledby={titleId} className={cn("space-y-2 border-t pt-4", className)}>
      <h3 id={titleId} className="text-[13.5px] font-medium">Server sessions</h3>
      <p className="text-xs text-muted-foreground">
        {auth.accountKey ? "Radar traffic and strip activity your plugin saved, your uploads, and sessions other controllers share with you."
          : "Sign in to replay the radar traffic and strip activity your FlightStrips plugin saved, upload your own logs, and ask to see other controllers' sessions."}
      </p>
      {auth.accountKey ? (
        <div className="flex flex-wrap gap-2">
          {SERVER_SHORTCUTS.map(({ section, label, icon: Icon }) => (
            <Button key={section} size="sm" variant="outline" onClick={() => onOpenServer(section)}><Icon /> {label}</Button>
          ))}
        </div>
      ) : (
        <SignInButton size="sm" variant="outline" />
      )}
      {auth.error && <p role="alert" className="text-xs text-destructive">{auth.error}</p>}
    </section>
  )
}

/** Direct ways into the sessions dialog for a signed-in controller: labelled in the sidebar, in the map toolbar while the sidebar is hidden. */
export function ServerSessionButtons({ placement, onOpenServer }: { placement: "sidebar" | "toolbar"; onOpenServer: (section: ServerSection) => void }) {
  const auth = useRecordingAuth()
  if (!auth.accountKey) return null
  const sidebar = placement === "sidebar"
  const buttons = SERVER_SHORTCUTS.map(({ section, label, icon: Icon }) => (
    <Button key={section} variant="outline" size={sidebar ? "sm" : "default"} className={sidebar ? "flex-1" : undefined} aria-label={label} title={sidebar ? undefined : label} onClick={() => onOpenServer(section)}>
      <Icon /> <span className={sidebar ? undefined : PANEL_LABEL_CLASS}>{label}</span>
    </Button>
  ))
  return sidebar ? <div role="group" aria-label="Server sessions" className="flex gap-1.5">{buttons}</div> : <>{buttons}</>
}

/** Shown on the main screen while other controllers wait for this one's answer. */
export function WaitingRequestsButton({ access, onOpenServer }: { access: RecordingAccessApi; onOpenServer: (section: ServerSection) => void }) {
  const waiting = access.overview?.incoming.filter((entry) => entry.status === "pending").length ?? 0
  if (waiting === 0) return null
  return (
    <Button variant="soft" onClick={() => onOpenServer("sharing")} aria-label={`${waiting} access ${waiting === 1 ? "request" : "requests"} waiting for your answer`}>
      <UserRoundCheck /> {waiting} {waiting === 1 ? "request" : "requests"}
    </Button>
  )
}

/** Whether a session was running at any time on a UTC day, given as YYYY-MM-DD. */
function runsOn(recording: ServerRecordingSummary, day: string): boolean {
  const from = Date.parse(`${day}T00:00:00Z`)
  if (!Number.isFinite(from)) return true
  const end = recording.endedAt ?? (recording.status === "recording" ? Math.max(Date.now(), recording.startedAt) : recording.startedAt)
  return recording.startedAt < from + 86_400_000 && end >= from
}

interface ServerLibraryPanelProps {
  library: ServerLibraryApi
  access: RecordingAccessApi
  section: ServerSection
  onSectionChange: (section: ServerSection) => void
  onOpen: (id: string) => void
  onDeleted?: (id: string) => void
}

/** The controller's own sessions, the ones shared with them, and who can see theirs. */
export function ServerLibraryPanel({ library, access, section, onSectionChange, onOpen, onDeleted }: ServerLibraryPanelProps) {
  const auth = useRecordingAuth()
  // A failed open or delete and a failed list load are shown together (each once), so an expired sign-in behind either
  // always offers "Sign in again".
  const errors = [...new Set([auth.error, ...(section === "mine" || library.owner ? [library.error, library.actionError] : [])].filter((message): message is string => !!message))]
  // Another controller's sessions, shared with this one: read-only.
  const shared = section === "shared" ? library.owner : null
  /** A session list is on screen: the controller's own, or one shared with them. */
  const listing = section === "mine" || shared !== null
  const [name, setName] = useState("")
  const [day, setDay] = useState("")
  useEffect(() => { setName(""); setDay("") }, [shared, section])
  const [confirmingId, setConfirmingId] = useState<string | null>(null)
  const trashButtons = useRef(new Map<string, HTMLButtonElement>())
  const keepButton = useRef<HTMLButtonElement>(null)
  const title = useRef<HTMLHeadingElement>(null)
  const search = useRef<HTMLInputElement>(null)
  const panel = useRef<HTMLElement>(null)
  const [uploading, setUploading] = useState(false)
  const focusAfterChange = useAccessFocus(access, panel, title)
  // Switching views re-renders the heading; focus it afterwards so its new text is announced.
  const focusTitle = useRef(false)
  useEffect(() => {
    if (!focusTitle.current) return
    focusTitle.current = false
    title.current?.focus()
  }, [shared, section])
  useEffect(() => {
    if (confirmingId) keepButton.current?.focus()
  }, [confirmingId])
  // Return focus to the trash button, or to the heading once the row is gone.
  const closeConfirm = (id: string, removed: boolean) => {
    setConfirmingId(null)
    // Someone who went on to search meanwhile keeps the field.
    if (document.activeElement?.closest('[role="search"]')) return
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
  /** Leaving would cancel an upload or a delete in progress. */
  const locked = uploading || library.deletingId !== null
  const view = (owner: string | null) => {
    if (owner === shared || locked || !library.view(owner)) return
    setConfirmingId(null)
    focusTitle.current = true
    // Back on the requests, the controller sees whether access changed meanwhile.
    if (owner === null) void access.refresh()
  }
  const changeSection = (next: ServerSection) => {
    if (next === section || locked || (library.owner !== null && !library.view(null))) return
    // A session still opening would close the dialog from under the next part.
    if (library.openingId !== null) library.cancel()
    setConfirmingId(null)
    onSectionChange(next)
    if (next !== "mine") void access.refresh()
  }
  /** The search can hide the row being confirmed, so a confirmation not under way ends. */
  const filter = (nextName: string, nextDay: string) => {
    setName(nextName)
    setDay(nextDay)
    if (library.deletingId === null) setConfirmingId(null)
  }
  const filtering = name.trim() !== "" || day !== ""
  const recordings = library.recordings
  const matches = recordings?.filter((recording) => recording.name.toLowerCase().includes(name.trim().toLowerCase()) && (!day || runsOn(recording, day))) ?? []
  const waiting = access.overview?.incoming.filter((entry) => entry.status === "pending").length ?? 0
  const heading = section === "mine" ? "My sessions" : section === "sharing" ? "Who can see my sessions" : shared ? `Sessions of CID ${shared}` : "Other controllers' sessions"
  if (!auth.configured) return null
  if (auth.loading) return <p role="status" className="text-sm text-muted-foreground">Checking VATSIM sign-in…</p>
  if (!auth.accountKey) return <ServerLibraryEntry className="border-t-0 pt-0" onOpenServer={onSectionChange} />
  return (
    <Tabs value={section} onValueChange={(next) => changeSection(next as ServerSection)}>
      <TabsList aria-label="Server sessions" className="w-full">
        <TabsTrigger value="mine" disabled={locked && section !== "mine"}>My sessions</TabsTrigger>
        <TabsTrigger value="shared" disabled={locked && section !== "shared"}>Other controllers</TabsTrigger>
        <TabsTrigger value="sharing" disabled={locked && section !== "sharing"}>
          Sharing{" "}
          {waiting > 0 && <span className="tabular rounded-full bg-brand-soft px-1.5 text-xs text-brand-ink">{waiting}{" "}<span className="sr-only">waiting</span></span>}
        </TabsTrigger>
      </TabsList>
      <TabsContent value={section}>
      <section ref={panel} aria-labelledby="server-recordings-title" className="space-y-3 pt-2">
        {shared && <Button size="xs" variant="outline" onClick={() => view(null)}><ArrowLeft /> All controllers</Button>}
        <div className="flex items-center justify-between gap-2">
          <h2 id="server-recordings-title" ref={title} tabIndex={-1} className="tabular text-[15px] font-medium outline-none">{heading}</h2>
          <Button size="xs" variant="ghost" onClick={() => void (listing ? library.refresh() : access.refresh())} disabled={listing ? library.loading : access.loading}>
            <RefreshCw className={(listing ? library.loading : access.loading) ? "motion-safe:animate-spin" : undefined} /> Refresh
          </Button>
        </div>
        {section === "mine" && <p className="text-xs text-muted-foreground">Only you and controllers you approve can access these sessions.</p>}
        {section === "sharing" && (
          <>
            <p className="text-xs text-muted-foreground">Controllers you approve can replay all your server sessions until their access ends. They cannot change or delete anything.</p>
            <AccessRequests access={access} onChange={focusAfterChange} />
            <AccessGrants access={access} onChange={focusAfterChange} shownErrors={errors} />
          </>
        )}
        {section === "shared" && !shared && <AccessOutgoing access={access} onView={view} viewDisabled={locked} onChange={focusAfterChange} shownErrors={errors} />}
        {listing && (
          <>
          {(!!recordings?.length || filtering) && (
            <div role="search" aria-label="Find a session" className="flex flex-wrap items-center gap-2">
              <Input ref={search} type="search" className="h-8 min-w-40 flex-1" placeholder="Search by name" aria-label="Search by name" value={name} onChange={(event) => filter(event.target.value, day)} />
              <Input type="date" className="h-8 w-40" aria-label="UTC date" title="UTC date" value={day} onChange={(event) => filter(name, event.target.value)} />
              {filtering && <Button size="xs" variant="ghost" onClick={() => { filter("", ""); search.current?.focus() }}>Clear</Button>}
            </div>
          )}
          <p role="status" className="text-xs text-muted-foreground empty:hidden">
            {filtering && recordings?.length ? `${matches.length} of ${recordings.length} loaded sessions match.${library.hasMore ? " Load older sessions to search further back." : ""}` : ""}
          </p>
          {recordings === null && library.loading && <p role="status" className="text-sm text-muted-foreground">{shared ? "Loading sessions…" : "Loading your sessions…"}</p>}
          {recordings?.length === 0 && (
            <div className="rounded-xl border border-dashed border-line-strong px-4 py-6 text-sm text-muted-foreground">
              {shared ? `CID ${shared} has no saved sessions.` : "No sessions saved yet. Your FlightStrips plugin saves them while you control, or you can upload a log below."}
            </div>
          )}
          {matches.length > 0 && (
            <ul aria-label="Server sessions" className="space-y-1">
              {matches.map((recording) => (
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
          </>
        )}
        {!listing && <p role="status" className="text-xs text-muted-foreground empty:hidden">{access.notice ?? ""}</p>}
      {errors.length > 0 && (
        <div role="alert" className="space-y-2 text-sm text-destructive">
          {errors.map((message) => <p key={message}>{message}</p>)}
          {errors.includes(SIGN_IN_EXPIRED) && <Button size="xs" variant="outline" onClick={() => void auth.login()}>Sign in again</Button>}
        </div>
      )}
      </section>
      </TabsContent>
    </Tabs>
  )
}
