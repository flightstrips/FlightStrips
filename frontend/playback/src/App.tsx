import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import { Circle, Menu, PanelLeftOpen } from "lucide-react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet"
import { AircraftDetails } from "@/components/AircraftDetails"
import { MapControls } from "@/components/MapControls"
import { MapNotice } from "@/components/MapNotice"
import { FinalApproachEmpty, FinalApproachView } from "@/components/FinalApproachView"
import { LazyMap } from "@/components/LazyMap"
import { MapContextMenu } from "@/components/MapContextMenu"
import { RulerPanel } from "@/components/RulerPanel"
import type { DistanceRuler } from "@/lib/distance-ruler"
import type { MapHandle, MapIssue } from "@/components/MapView"
import { SessionInfoDialog } from "@/components/SessionInfoDialog"
import { SessionSidebar, type SidebarTab } from "@/components/SessionSidebar"
import { ShortcutsDialog } from "@/components/ShortcutsDialog"
import { SettingsDialog, type SettingsSection } from "@/components/SettingsDialog"
import { DropOverlay } from "@/components/DropOverlay"
import { LibraryDialog } from "@/components/LibraryDialog"
import { MapEmptyState } from "@/components/MapEmptyState"
import { Kbd } from "@/components/ui/kbd"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { HoldWindowsLayer } from "@/components/HoldWindowsLayer"
import { SeparationWindow } from "@/components/SeparationWindow"
import { TransportBar, type TimelineMarker } from "@/components/TransportBar"
import { WelcomeTour, type WelcomePhase } from "@/components/WelcomeTour"
import { useEngineState, useThrottledTime, useTrafficStates } from "@/hooks/use-engine"
import { useFileDrop, classifyDrop } from "@/hooks/use-file-drop"
import { useHotkeys } from "@/hooks/use-hotkeys"
import { useImporter } from "@/hooks/use-importer"
import { useLibrary, type SaveState } from "@/hooks/use-library"
import { useSectors } from "@/hooks/use-sectors"
import { heldTrackIds, useHolds } from "@/hooks/use-holds"
import { useHoldWindows } from "@/hooks/use-hold-windows"
import { useLiveSeparation } from "@/hooks/use-live-separation"
import { useSeparationContext } from "@/hooks/use-separation-context"
import { useSeparationScan } from "@/hooks/use-separation-scan"
import { useSessionPrefs } from "@/hooks/use-session-prefs"
import { useSessionSector } from "@/hooks/use-session-sector"
import { useIsDesktop } from "@/hooks/use-media-query"
import type { Session } from "@/lib/core-types"
import { mapConfig } from "@/lib/config"
import { boundsOfSession } from "@/lib/geo"
import { PlaybackEngine } from "@/lib/playback-engine"
import { carryTrackIds } from "@/lib/track-identity"
import { withManualOffset } from "@/audio/clock-map"
import { useAudioPlayback } from "@/audio/use-audio-playback"
import { AlignmentDialog } from "@/desktop/AlignmentDialog"
import { AlignmentSaver } from "@/desktop/alignment-saver"
import { CaptureLibrary } from "@/desktop/CaptureLibrary"
import { CaptureNotice } from "@/desktop/CaptureNotice"
import { DesktopStart } from "@/desktop/DesktopStart"
import { desktopAvailable } from "@/desktop/bridge"
import { QuitDialog } from "@/desktop/QuitDialog"
import { RecordPanel } from "@/desktop/RecordPanel"
import { RecordingIndicator } from "@/desktop/RecordingIndicator"
import { captureCacheId, withAlignment, type CapturePlayback } from "@/desktop/capture-playback"
import type { RadarAlignment } from "@/desktop/types"
import { useCaptureAudioView } from "@/desktop/use-capture-audio-view"
import { useCoverage, useOnlineSectors } from "@/hooks/use-online-sectors"
import { useAirportMovements, useOccupancy } from "@/hooks/use-statistics"
import { DEFAULT_STATS_PREFS, StatisticsView, type StatsPrefs } from "@/components/stats/StatisticsView"
import { OccupancyWindow } from "@/components/stats/OccupancyWindow"
import { useCaptureLibrary } from "@/desktop/use-capture-library"
import { useDesktopBridge } from "@/desktop/use-desktop-bridge"
import { useRecorder } from "@/desktop/use-recorder"
import { procedureSummary } from "@/lib/procedure-geo"
import { resolveRoute } from "@/lib/route-geo"
import { useProcedureDisplay } from "@/hooks/use-procedure-display"
import { detectMovements, emptyFilter, facets as computeFacets, runwayAt, type Facets } from "@/lib/sector-api"
import { approachAirportOptions, geometryForOption, optionForRunway } from "@/lib/final-approach"
import { nextView, type ViewMode } from "@/lib/views"
import type { RunwayChoice } from "@/components/ViewMenu"
import { cn } from "@/lib/utils"
import { createAirspaceFilter, recordedPositionFor, scopeAirspace } from "@/separation/airspace"
import type { AircraftExtras } from "@/components/AircraftDetails"
import { DEFAULT_SORT, EMPTY_HOLD_FILTER, buildVisibility, composeHoldVisibility, type HoldFilter } from "@/lib/traffic-view"
import { EMPTY_HOLD_OVERLAY, buildHoldOverlay } from "@/lib/hold-geo"
import { EMPTY_AIRSPACE_OVERLAY, activeVolumeKey, buildAirspaceOutline, volumesForKey } from "@/lib/airspace-geo"
import type { SectorPackage, TrafficFilter } from "@/sector/types"
import type { TrafficViewProps } from "@/components/TrafficPanel"
import { readStorageStatus, requestPersistence } from "@/lib/storage-status"
import { LevelSettingsProvider } from "@/hooks/use-level-settings"
import { stepSpeed, loadSettings, saveSettings, type SeparationSettings, type ViewerSettings } from "@/lib/settings"
import { SeparationLiveStore } from "@/lib/separation-live"
import { eventSeekTime } from "@/lib/separation-format"
import { toggleInSelection } from "@/lib/separation-selection"
import { formatClock } from "@/lib/format"
import { createAerodromeFilter, createClassifier, extendAerodromeRefs } from "@/separation/aerodrome"
import { createAirborneClassifier } from "@/separation/airborne"
import { buildFinalApproaches, createFinalResolver, finalAirportOptions } from "@/separation/finals"
import type { SepEvent } from "@/separation/types"
import type { SeparationUiProps } from "@/components/SeparationMenuButton"
import { buildTrackIndex, firstReportTime } from "@/lib/track-index"
import { TrafficController } from "@/lib/traffic-controller"
import { hasSeenWelcome, markWelcomeSeen } from "@/lib/welcome"
import { loadLastSessionId, saveLastSessionId } from "@/lib/last-session"
import { loadResume, loadResumeSpeed, removeResume, type MapCamera } from "@/lib/resume"
import { useResumeSaver } from "@/hooks/use-resume-saver"
import { useRecordingAuth } from "@/server-recordings/auth"
import { useRecordingAudio } from "@/server-recordings/use-recording-audio"
import { useServerLibrary } from "@/server-recordings/use-server-library"
import { AccountControl, AccountError } from "@/server-recordings/AccountControl"
import { ServerLibraryEntry, ServerSessionButtons, WaitingRequestsButton, type ServerSection } from "@/server-recordings/ServerLibraryPanel"
import { ServerSessionsDialog } from "@/server-recordings/ServerSessionsDialog"
import { useRecordingAccess } from "@/server-recordings/use-recording-access"
import { StripPlayback } from "@/server-recordings/StripPlayback"
import type { LiveRecordingFeed } from "@/server-recordings/live"
import { useLiveThrottle } from "@/hooks/use-live-throttle"
import { loadSidebarCollapsed, saveSidebarCollapsed } from "@/lib/layout-prefs"
import { trafficDensity } from "@/lib/traffic-density"

const LIVE_TOAST = "live-recording"
/** A session followed live grows every few seconds; whole-session analyses take it at most this often. */
const LIVE_ANALYSIS_MS = 20_000
/** The separation scan reads every track: at most once a minute while live, keeping the last result meanwhile. */
const LIVE_SCAN_MS = 60_000

export default function App() {
  // The clock and the traffic computation live outside React state on purpose: playing a session
  // updates the map and a few throttled readouts, never the whole component tree at frame rate.
  const [engine] = useState(() => {
    const e = new PlaybackEngine()
    // Continue at the speed that was in use last time.
    const speed = loadResumeSpeed()
    if (speed !== null) e.setSpeed(speed)
    return e
  })
  const [controller] = useState(() => new TrafficController(engine))
  if (import.meta.env.DEV || import.meta.env.VITE_E2E) {
    // Test/diagnostic hook only; stripped from normal production builds.
    ;(window as unknown as Record<string, unknown>).__viewer = { engine, controller }
  }
  const [sepStore] = useState(() => new SeparationLiveStore())
  const mapRef = useRef<MapHandle>(null)
  const sessionIdRef = useRef<string | null>(null)
  const searchRef = useRef<HTMLInputElement>(null)
  const isDesktop = useIsDesktop()

  const [session, setSession] = useState<Session | null>(null)
  const [stripBoardVisible, setStripBoardVisible] = useState(false)
  /** Follows the open server recording while it is still being written. */
  const liveFeed = useRef<LiveRecordingFeed | null>(null)
  /** The followed recording's plugin stopped uploading without ending it. */
  const [livePaused, setLivePaused] = useState(false)
  const stopLiveFeed = useCallback(() => {
    setLivePaused(false)
    if (!liveFeed.current) return
    liveFeed.current.stop()
    liveFeed.current = null
    toast.dismiss(LIVE_TOAST)
  }, [])
  // Whole-session analyses of a session followed live: see LIVE_ANALYSIS_MS.
  const analysisSession = useLiveThrottle(session, LIVE_ANALYSIS_MS)
  // Throttled from the analysis session, so every scanned snapshot is one the separation context was already built from
  // (two independent timers let the scan run ahead of its context, and new aircraft missed the aerodrome exclusion).
  const scanSession = useLiveThrottle(analysisSession, LIVE_SCAN_MS)
  useEffect(() => stopLiveFeed, [stopLiveFeed])
  useEffect(() => {
    sessionIdRef.current = session?.id ?? null
  }, [session])
  /** Id under which the open session exists in the library, if it is saved. */
  const [savedId, setSavedId] = useState<string | null>(null)
  const savedIdRef = useRef<string | null>(null)
  savedIdRef.current = savedId
  /** Where the map was left in the session being opened (null = fit the session's traffic). Read by the map on open only. */
  const [resumeCamera, setResumeCamera] = useState<MapCamera | null>(null)
  /** Counts opens, so the map fits a session when it opens but not when a recording followed live grows. */
  const [sessionOpen, setSessionOpen] = useState(0)
  const [toolbarHeight, setToolbarHeight] = useState(0)
  const [saveState, setSaveState] = useState<SaveState>({ status: "none" })
  // Signing in or out leaves the page, which would drop a recording that is not in the library.
  const unsaved = saveState.status === "failed" || saveState.status === "saving"
  useEffect(() => {
    if (!unsaved) return
    const warn = (event: BeforeUnloadEvent) => event.preventDefault()
    window.addEventListener("beforeunload", warn)
    return () => window.removeEventListener("beforeunload", warn)
  }, [unsaved])
  const [storageKey, setStorageKey] = useState(0)
  /** Outcome of the automatic persistent-storage request made after the first successful save (null = not asked). */
  const [autoPersist, setAutoPersist] = useState<boolean | null>(null)
  /** Bumped whenever a different session becomes the open one; async work compares against it before applying results. */
  const epochRef = useRef(0)
  /** Value of epochRef when the running import started. */
  const importEpochRef = useRef(0)
  const persistAsked = useRef(false)
  const importerStatusRef = useRef<string>("idle")

  const [settings, setSettings] = useState<ViewerSettings>(() => loadSettings())
  /** Where the map menu was opened, and whether any aircraft label had been moved by then. */
  const [mapMenuAt, setMapMenuAt] = useState<{ x: number; y: number; movedLabels: boolean } | null>(null)
  /** What fills the main area. Not remembered between visits: the map is the view people come back to. */
  const [viewMode, setViewMode] = useState<ViewMode>("map")
  const [ruler, setRuler] = useState<DistanceRuler | null>(null)
  /** Runway picked for the final approach view; null = follow the arrival runway in use. Reset with each session. */
  const [finalChoice, setFinalChoice] = useState<RunwayChoice | null>(null)
  const levelSettings = useMemo(() => ({ transitionAltitude: settings.transitionAltitude }), [settings.transitionAltitude])
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [followId, setFollowId] = useState<string | null>(null)
  /** Manual separation selection (ordered) and whether its window is shown. */
  const [sepSet, setSepSet] = useState<string[]>([])
  const [sepWindowOpen, setSepWindowOpen] = useState(false)
  /** Floating occupancy window over the map, and a counter that moves focus into it when opened from the toolbar. */
  const [occupancyOpen, setOccupancyOpen] = useState(false)
  const [occupancyFocus, setOccupancyFocus] = useState(0)
  /** Bumped when the occupancy window opens the statistics view: focus moves into the view. */
  const [statsFocus, setStatsFocus] = useState(0)
  /** Statistics view choices; they belong to the recording that is open. */
  const [statsState, setStatsState] = useState<{ id?: string; prefs: StatsPrefs }>({ prefs: DEFAULT_STATS_PREFS })
  const sepSetRef = useRef<string[]>([])
  sepSetRef.current = sepSet
  const selectedIdRef = useRef<string | null>(null)
  const [query, setQuery] = useState("")
  const [tab, setTab] = useState<SidebarTab>("traffic")
  const [sheetOpen, setSheetOpen] = useState(false)
  /** Library dialog: recordings, import, sector files, storage. */
  const [libraryOpen, setLibraryOpen] = useState(false)
  /** Desktop only: hide the sidebar for a full-width map. */
  const [sidebarCollapsed, setSidebarCollapsed] = useState(loadSidebarCollapsed)
  const toggleSidebar = useCallback(() => {
    setSidebarCollapsed((c) => {
      saveSidebarCollapsed(!c)
      return !c
    })
  }, [])
  const [infoOpen, setInfoOpen] = useState(false)
  const [helpOpen, setHelpOpen] = useState(false)
  const [settingsOpen, setSettingsOpen] = useState(false)
  const [layersOpen, setLayersOpen] = useState(false)
  const [settingsSection, setSettingsSection] = useState<SettingsSection>("playback")
  const openSettings = useCallback((section?: SettingsSection) => {
    if (section) setSettingsSection(section)
    setSettingsOpen(true)
  }, [])
  const [mapIssue, setMapIssue] = useState<MapIssue | null>(null)
  const [welcome, setWelcome] = useState<WelcomePhase>("closed")
  /** The welcome splash asked ImportPanel to open the recording picker once it is mounted. */
  const [pickerRequested, setPickerRequested] = useState(false)
  const welcomeChecked = useRef(false)
  /** The last-opened saved session is reopened once per page load, as soon as the library listing is known. */
  const resumeChecked = useRef(false)

  const library = useLibrary(() => setStorageKey((k) => k + 1))
  const recordingAuth = useRecordingAuth()
  /** The part of the server sessions dialog on screen; null while it is closed. */
  const [serverSection, setServerSection] = useState<ServerSection | null>(null)
  const serverLibrary = useServerLibrary(serverSection !== null || !session)
  const recordingAccess = useRecordingAccess(recordingAuth.configured)

  // --- desktop edition (Tauri only; every value below is inert in the browser) ----------
  /** null in the browser: nothing below calls native code, renders recording UI, or loads the Tauri API. */
  const bridge = useDesktopBridge()
  const bridgeRef = useRef(bridge)
  bridgeRef.current = bridge
  /** Every set_radar_alignment of the open recording: ordered, with the debounced fine-offset writes superseded by a confirmed one. */
  const [alignmentSaver] = useState(() => new AlignmentSaver(() => bridgeRef.current, () => toast.error("The offset could not be saved. It applies until you close the recording.")))
  // The recorder's status (5 Hz while a session exists) lives in an external store: App holds only the stable handle, and the
  // components that show the status subscribe to the part they need.
  const recorder = useRecorder(bridge)
  const captureLibrary = useCaptureLibrary(bridge)
  const recoverableCount = useMemo(() => captureLibrary.entries?.filter((e) => e.status === "recoverable").length, [captureLibrary.entries])
  const [recordOpen, setRecordOpen] = useState(false)
  /** The desktop recording that is open for playback, if any. Its radar log (if any) is the open `session`. */
  const [capture, setCapture] = useState<CapturePlayback | null>(null)
  const captureRef = useRef<CapturePlayback | null>(null)
  captureRef.current = capture
  const [alignOpen, setAlignOpen] = useState(false)
  const recordingAudio = useRecordingAudio(session, sessionOpen)
  const audioSource = useMemo(
    () => capture ? { timeline: capture.timeline, mapping: capture.mapping, aligned: capture.radarStatus === "aligned" } : recordingAudio && { ...recordingAudio, aligned: true },
    [capture, recordingAudio],
  )
  const engineState = useEngineState(engine)
  // "started" is reported once per open. A live recording hands over a new session object on every update, so this
  // keys on the open (the count of sessions opened), not on the session.
  const reportedOpen = useRef(0)
  const { reportStart } = serverLibrary
  useEffect(() => {
    if (!session?.serverRecording || !engineState.playing || engineState.end <= engineState.start || reportedOpen.current === sessionOpen) return
    reportedOpen.current = sessionOpen
    reportStart(session.serverRecording)
  }, [session, sessionOpen, engineState, reportStart])
  const time = useThrottledTime(engine, 250)
  const states = useTrafficStates(controller, 1000)
  const liveStates = useTrafficStates(controller, 250)
  const audio = useAudioPlayback(engine, audioSource)
  // Playhead, map view and speed are remembered so a refresh or the next visit continues there (lib/resume.ts).
  const resumeSaver = useResumeSaver(engine, () => {
    const id = sessionIdRef.current
    // Only what can be opened again is worth remembering: a saved session or a desktop recording.
    const resumable = !!id && (savedIdRef.current === id || !!captureRef.current)
    return { sessionId: resumable ? id : null, camera: mapRef.current?.getCamera() ?? null }
  })

  // --- welcome ------------------------------------------------------------------------
  // Decided once per page load, as soon as the library listing is known: only brand-new, idle visitors see it.
  // The flag is written when the splash is shown, so a reload never repeats it; if storage throws, the ref
  // above still limits it to once per page load.
  useEffect(() => {
    if (welcomeChecked.current || library.sessions === null) return
    welcomeChecked.current = true
    // The desktop edition has its own start screen (Record or Play back); the browser welcome does not apply to it.
    if (desktopAvailable() || library.listError || library.sessions.length > 0 || session || importerStatusRef.current !== "idle" || hasSeenWelcome()) return
    markWelcomeSeen()
    setWelcome("intro")
  }, [library.sessions, library.listError, session])

  // --- sector, per-session prefs, assignments ----------------------------------------
  const prefsApi = useSessionPrefs(session?.id ?? null, !session?.serverRecording)
  const { prefs, patch: patchPrefs } = prefsApi
  const sectorsApi = useSectors(
    useCallback(
      (pkg: SectorPackage) => {
        // Importing a package while a session is open attaches it to that session.
        if (sessionIdRef.current) patchPrefs({ sectorId: pkg.id })
      },
      [patchPrefs],
    ),
  )
  const sectorState = useSessionSector({
    session: analysisSession,
    prefs,
    prefsLoaded: prefsApi.loaded,
    patchPrefs,
    sectors: sectorsApi.sectors,
    listError: sectorsApi.listError,
  })
  const { sector, assignments } = sectorState
  const filter: TrafficFilter = useMemo(() => prefs.filter ?? emptyFilter(), [prefs.filter])
  const sort = prefs.sort ?? DEFAULT_SORT
  const facetData: Facets = useMemo(() => {
    const f = (computeFacets(Array.from(assignments.values())) ?? {}) as Partial<Facets>
    return { departures: f.departures ?? [], destinations: f.destinations ?? [], sids: f.sids ?? [], stars: f.stars ?? [], sources: f.sources ?? [] }
  }, [assignments])
  // --- holds -------------------------------------------------------------------------
  const holds = useHolds(session, time, sector)
  const holdWindows = useHoldWindows()
  /** Server data the account no longer owns (signed out, switched or deleted) must stop playing. */
  const closeServerSession = useCallback(() => {
    stopLiveFeed()
    epochRef.current++
    controller.setSession(null)
    engine.setRange(0, 0)
    setSession(null)
    sessionIdRef.current = null
    setSelectedId(null)
    setFollowId(null)
    setSepSet([])
    setSepWindowOpen(false)
    setOccupancyOpen(false)
    setSavedId(null)
    setSaveState({ status: "none" })
    setRuler(null)
    setTab("traffic")
    holdWindows.closeAll()
  }, [controller, engine, holdWindows, stopLiveFeed])
  useEffect(() => {
    if (session?.serverRecording && session.serverRecording.accountKey !== recordingAuth.accountKey) closeServerSession()
  }, [session, recordingAuth.accountKey, closeServerSession])
  // The delete may finish after another session was opened, so read the
  // session on screen now rather than the one at click time.
  const currentSession = useRef(session)
  currentSession.current = session
  const onDeletedServerRecording = useCallback((id: string) => {
    toast.success("Session deleted")
    if (currentSession.current?.serverRecording?.id === id) closeServerSession()
  }, [closeServerSession])
  // Hold filter is persisted per session in prefs, alongside the traffic filter.
  const holdFilter: HoldFilter = prefs.holdFilter ?? EMPTY_HOLD_FILTER
  const setHoldFilter = useCallback((f: HoldFilter) => patchPrefs({ holdFilter: f }), [patchPrefs])
  const holdFixOptions = useMemo(() => holds.summaries.map((s) => ({ value: s.fix, count: s.aircraftCount })), [holds.summaries])
  const holdOverlay = useMemo(() => (settings.showHolds ? buildHoldOverlay(holds.definitions) : EMPTY_HOLD_OVERLAY), [settings.showHolds, holds.definitions])
  const heldIds = useMemo(() => (settings.showHolds ? heldTrackIds(holds.snapshots) : undefined), [settings.showHolds, holds.snapshots])
  const holdsMenu = useMemo(
    () => (holds.definitions.some((d) => d.diagram?.length || d.lat !== undefined) ? { enabled: settings.showHolds, onEnabledChange: (on: boolean) => setSettings((s) => ({ ...s, showHolds: on })) } : undefined),
    [holds.definitions, settings.showHolds],
  )
  const sectorVisibility = useMemo(() => buildVisibility(filter, assignments, selectedId), [filter, assignments, selectedId])
  const visibility = useMemo(
    () => composeHoldVisibility(sectorVisibility, holdFilter, holds.snapshots, selectedId, filter.mode === "dim" ? "dim" : "hide"),
    [sectorVisibility, holdFilter, holds.snapshots, selectedId, filter.mode],
  )
  const selectedAssignment = selectedId ? assignments.get(selectedId) : undefined
  const procDisplay = useProcedureDisplay({
    sector,
    assignments,
    prefs,
    prefsLoaded: prefsApi.loaded,
    patchPrefs,
    time,
    periods: sectorState.periods,
    overrides: sectorState.overrides,
    filter,
    selectedAssignment,
  })
  const procedureOverlay = procDisplay.overlay
  const procedureMenu = useMemo(
    () => (procDisplay.panel ? { enabled: procDisplay.enabled, onEnabledChange: procDisplay.setEnabled } : undefined),
    [procDisplay.panel, procDisplay.enabled, procDisplay.setEnabled],
  )
  const trafficView: TrafficViewProps = useMemo(
    () => ({
      assignments,
      facets: facetData,
      filter,
      onFilterChange: (f) => patchPrefs({ filter: f }),
      sort,
      onSortChange: (x) => patchPrefs({ sort: x }),
      visibility,
      selectedAssignment,
      holds: holds.status === "ready" ? { filter: holdFilter, onChange: setHoldFilter, fixes: holdFixOptions } : undefined,
    }),
    [assignments, facetData, filter, sort, visibility, selectedAssignment, patchPrefs, holds.status, holdFilter, setHoldFilter, holdFixOptions],
  )
  const { periods, overrides, attach, setOverride, resetOverride } = sectorState
  const sectorUi = useMemo(
    () => ({
      sectors: sectorsApi,
      attachedId: prefs.sectorId,
      onAttach: attach,
      sectorLoading: sectorState.sectorLoading,
      sector,
      periods,
      assignments,
      overrides,
      onOverride: setOverride,
      onResetOverride: resetOverride,
      procedures: procDisplay.panel,
    }),
    [sectorsApi, prefs.sectorId, attach, sectorState.sectorLoading, sector, periods, assignments, overrides, setOverride, resetOverride, procDisplay.panel],
  )

  const index = useMemo(() => buildTrackIndex(session), [session])
  const sessionBounds = useMemo(() => (session ? boundsOfSession(session) : null), [session])
  const density = useMemo(() => (session ? trafficDensity(index.entries, session.startTime, session.endTime) : null), [session, index])
  selectedIdRef.current = selectedId
  const selectedTrack = selectedId ? (index.byId.get(selectedId) ?? null) : null
  const selectedState = selectedId ? (liveStates.find((s) => s.trackId === selectedId) ?? null) : null
  // The selected aircraft's flight plan as positions (needs the sector's fixes); the map draws it from the present position.
  const selectedPlan = selectedState?.flightPlan ?? selectedTrack?.flightPlan
  const planRoute = selectedPlan?.route
  const planDeparture = selectedPlan?.departure
  const planDestination = selectedPlan?.destination
  const selectedRoute = useMemo(() => {
    const points = resolveRoute({ route: planRoute, departure: planDeparture, destination: planDestination }, sector, selectedAssignment)
    return points.length ? { points, sector } : undefined
  }, [planRoute, planDeparture, planDestination, sector, selectedAssignment])
  // Computed once per (session, sector) and shared by the aircraft card and the separation context.
  const detectedMovements = useMemo(() => {
    if (!analysisSession || !sector) return undefined
    try {
      return detectMovements(analysisSession, sector)
    } catch (err) {
      console.error("Movement detection failed", err)
      return undefined
    }
  }, [analysisSession, sector])
  const selectedMovements = useMemo(() => (selectedId ? detectedMovements?.byTrack.get(selectedId) : undefined), [selectedId, detectedMovements])
  const selectedHold = useMemo(() => {
    if (!selectedId) return undefined
    let found: AircraftExtras["hold"]
    for (const snap of holds.snapshots) {
      const a = snap.aircraft.find((x) => x.trackId === selectedId)
      if (a && (!found || a.column === "holding")) found = { fix: snap.fix, column: a.column, eat: a.eat, clearedLevel: a.clearedLevel }
    }
    return found
  }, [selectedId, holds.snapshots])
  const aircraftExtras: AircraftExtras = useMemo(
    () => ({ movements: selectedMovements, loadMedia: settings.loadMedia, hold: selectedHold }),
    [selectedMovements, settings.loadMedia, selectedHold],
  )

  // --- separation ---------------------------------------------------------------------
  const sepSettings = settings.separation
  const sepMargins = useMemo(() => ({ horizontalNm: sepSettings.marginNm, verticalFt: sepSettings.marginFt }), [sepSettings.marginNm, sepSettings.marginFt])
  const sepAerodrome = useMemo(
    () => ({ enabled: sepSettings.excludeAerodrome, aglFt: sepSettings.aerodromeAglFt, radiusNm: sepSettings.aerodromeRadiusNm }),
    [sepSettings.excludeAerodrome, sepSettings.aerodromeAglFt, sepSettings.aerodromeRadiusNm],
  )
  // The attached sector is settled once the prefs are read, the sector list is known (or failed) and an auto-attach / load is not pending.
  const sepInputsReady =
    prefsApi.loaded &&
    !sectorState.sectorLoading &&
    !(prefs.sectorId === undefined && !sectorsApi.listError && (sectorsApi.sectors === null || sectorsApi.sectors.length > 0))
  const sepContext = useSeparationContext(analysisSession, sector, detectedMovements, sepInputsReady)
  const airspace = sector?.airspace
  const controllerPresence = session?.controllerPresence
  const sessionKey = session?.id
  const statsPrefs = statsState.id === sessionKey ? statsState.prefs : DEFAULT_STATS_PREFS
  const patchStats = useCallback((patch: Partial<StatsPrefs>) => {
    setStatsState((current) => ({ id: sessionKey, prefs: { ...(current.id === sessionKey ? current.prefs : DEFAULT_STATS_PREFS), ...patch } }))
  }, [sessionKey])
  const statisticsWanted = !!session && (viewMode === "stats" || occupancyOpen)
  // The window unmounts in the statistics view; coming back must not pull focus into it again.
  // Likewise a later visit to the statistics view (V, the view menu) leaves focus where it is.
  useEffect(() => {
    if (viewMode === "stats") setOccupancyFocus(0)
    else setStatsFocus(0)
  }, [viewMode])
  const coverage = useCoverage(controllerPresence, settings.onlineSectors || statisticsWanted)
  const onlineSectors = useOnlineSectors(coverage, settings.onlineSectors, time, settings.sectorLevel, sectorState)
  const occupancy = useOccupancy(analysisSession, coverage, sectorState, statisticsWanted)
  const airportMovements = useAirportMovements(analysisSession, detectedMovements, coverage.coverage)
  const detectedPosition = useMemo(() => recordedPositionFor(airspace, session), [airspace, session])
  // Older versions saved an explicit undefined for Whole session; preserve that choice too.
  const positionId = !Object.hasOwn(prefs, "separationScope") ? detectedPosition
    : prefs.separationScope?.sectorId === sector?.id ? prefs.separationScope?.positionId : undefined
  const sepAirspace = useMemo(() => {
    if (!positionId || !airspace) return undefined
    const volumes = scopeAirspace(airspace, positionId, controllerPresence)
    return volumes.length ? { positionId, volumes } : undefined
  }, [airspace, positionId, controllerPresence])
  const inSepAirspace = useMemo(() => createAirspaceFilter(sepAirspace?.volumes), [sepAirspace])
  const setSepPosition = useCallback((positionId: string | undefined) => {
    if (sector) patchPrefs({ separationScope: positionId ? { sectorId: sector.id, positionId } : null })
  }, [sector, patchPrefs])
  // Only the volumes this position holds at the playback time: a staffed higher-priority owner takes the rest.
  const showAirspace = settings.showAirspace
  const airspaceKey = showAirspace ? activeVolumeKey(sepAirspace?.volumes, time) : ""
  const airspaceOverlay = useMemo(
    () => (airspaceKey ? buildAirspaceOutline(volumesForKey(sepAirspace?.volumes, airspaceKey)) : EMPTY_AIRSPACE_OVERLAY),
    [sepAirspace, airspaceKey],
  )
  const setShowAirspace = useCallback((on: boolean) => setSettings((s) => ({ ...s, showAirspace: on })), [])
  const airspaceMenu = useMemo(
    () => (sepAirspace ? { enabled: showAirspace, onEnabledChange: setShowAirspace, label: airspace?.positions.find((p) => p.id === sepAirspace.positionId)?.label } : undefined),
    [sepAirspace, showAirspace, setShowAirspace, airspace],
  )
  // Reduced separation on final: needs the sector's runways (thresholds) and aerodrome elevations.
  const sepFinalRunways = sector?.runways
  const sepFinals = useMemo(
    () => (sepFinalRunways && sepFinalRunways.length > 0 ? { runways: sepFinalRunways, config: sepSettings.final } : undefined),
    [sepFinalRunways, sepSettings.final],
  )
  const sepFinalResolver = useMemo(
    () => (sepFinals ? createFinalResolver(buildFinalApproaches(sepFinals.runways, sepContext?.data.elevations, sepFinals.config), sepFinals.config) : undefined),
    [sepFinals, sepContext],
  )
  const sepFinalAirports = useMemo(() => (sepFinalRunways ? finalAirportOptions(sepFinalRunways, sepContext?.data.elevations) : []), [sepFinalRunways, sepContext])
  const sepFinalApproach = useMemo(
    () => ({ available: !!sepFinalRunways && sepFinalRunways.length > 0, airports: sepFinalAirports }),
    [sepFinalRunways, sepFinalAirports],
  )
  // The context follows a live session only every LIVE_ANALYSIS_MS; aircraft added since get references to the
  // aerodromes it already knows, so the live check excludes them as aerodrome traffic straight away.
  const sepRefs = useMemo(() => extendAerodromeRefs(sepContext?.data.refs ?? {}, session?.tracks ?? []), [sepContext, session])
  const sepScan = useSeparationScan({ session: scanSession, enabled: sepSettings.auto, context: sepContext, aerodrome: sepAerodrome, margins: sepMargins, airspace: sepAirspace, finals: sepFinals, openKey: sessionOpen, current: session })
  const sepLive = useLiveSeparation(sepStore, 250)
  useEffect(() => controller.subscribe((s) => sepStore.update(s)), [controller, sepStore])
  useEffect(() => {
    if (!session) {
      sepStore.configure(null, [])
      return
    }
    sepStore.configure(
      {
        time: () => engine.time,
        tracks: index.byId,
        isAirborne: sepContext ? createClassifier(sepContext.data) : createAirborneClassifier(),
        excluded: createAerodromeFilter(sepRefs, sepAerodrome),
        auto: sepSettings.auto,
        inAirspace: inSepAirspace,
        final: sepFinalResolver,
        margins: sepMargins,
        visibility,
        selectedId,
        manualIds: sepSet,
      },
      controller.states,
    )
  }, [session, sepStore, engine, controller, index, sepContext, sepRefs, sepAerodrome, inSepAirspace, sepFinalResolver, sepSettings.auto, sepMargins, visibility, selectedId, sepSet])
  const patchSeparation = useCallback(
    (patch: Partial<SeparationSettings>) => setSettings((s) => ({ ...s, separation: { ...s.separation, ...patch } })),
    [],
  )
  /** Set before an event click replaced the manual set (one-step undo); null when there is nothing to restore. */
  const [sepPrevious, setSepPrevious] = useState<string[] | null>(null)
  const sepFromEvent = useRef(false)
  const [sepFocusToken, setSepFocusToken] = useState(0)
  /** Any manual edit of the set: the event-click undo no longer applies. */
  const manualEdit = useCallback(() => {
    sepFromEvent.current = false
    setSepPrevious(null)
  }, [])
  const toggleSeparation = useCallback(
    (id: string) => {
      manualEdit()
      setSepSet((cur) => toggleInSelection(cur, id, selectedIdRef.current))
    },
    [manualEdit],
  )
  const addSelectedToSeparation = useCallback(() => {
    const id = selectedIdRef.current
    if (!id) return
    manualEdit()
    setSepSet((cur) => (cur.includes(id) ? cur : [...cur, id]))
  }, [manualEdit])
  // Members that are not tracks of this session cannot come back: drop them (e.g. after opening another recording).
  useEffect(() => {
    setSepSet((cur) => (cur.every((id) => index.byId.has(id)) ? cur : cur.filter((id) => index.byId.has(id))))
  }, [index])
  const prevSepLen = useRef(0)
  useEffect(() => {
    if (sepSet.length === 0) setSepWindowOpen(false)
    else if (sepSet.length >= 2 && prevSepLen.current < 2) setSepWindowOpen(true)
    prevSepLen.current = sepSet.length
  }, [sepSet])
  const clearSeparation = useCallback(() => {
    manualEdit()
    setSepSet([])
    setSepWindowOpen(false)
  }, [manualEdit])
  const removeFromSeparation = useCallback(
    (id: string) => {
      manualEdit()
      setSepSet((cur) => cur.filter((x) => x !== id))
    },
    [manualEdit],
  )
  const restoreSeparation = useCallback(() => {
    if (!sepPrevious) return
    sepFromEvent.current = false
    setSepSet(sepPrevious)
    setSepPrevious(null)
  }, [sepPrevious])
  const sepAbsent = useMemo(() => {
    const present = new Set(sepLive.members.map((m) => m.id))
    return sepSet.filter((id) => !present.has(id)).map((id) => ({ id, callsign: index.byId.get(id)?.callsign ?? id }))
  }, [sepSet, sepLive.members, index])
  const sepEvents = sepSettings.auto && sepScan.status === "done" ? sepScan.result.events : undefined
  /** The event last jumped to: highlighted in the list and the anchor for [ / ] stepping. */
  const [activeEventId, setActiveEventId] = useState<string | null>(null)
  const showSepEvent = useCallback(
    (e: SepEvent) => {
      setActiveEventId(e.id)
      engine.pause()
      engine.seek(eventSeekTime(e, engine.getSnapshot().start))
      // Keep the user's manual set so one click can bring it back (only the set from before the first event click).
      if (!sepFromEvent.current) setSepPrevious(sepSetRef.current.length > 0 ? sepSetRef.current : null)
      sepFromEvent.current = true
      setSepSet([e.a, e.b])
      setSepWindowOpen(true)
    },
    [engine],
  )
  const sepMarkers: TimelineMarker[] | undefined = useMemo(
    () => sepEvents?.map((e) => ({ id: e.id, time: e.start, label: `${e.callsignA} / ${e.callsignB} ${formatClock(e.start)}` })),
    [sepEvents],
  )
  const onMarkerClick = useCallback(
    (m: TimelineMarker) => {
      const e = sepEvents?.find((x) => x.id === m.id)
      if (e) showSepEvent(e)
    },
    [sepEvents, showSepEvent],
  )
  const showEventsTab = useCallback(() => {
    setTab("events")
    if (!isDesktop) setSheetOpen(true)
    else
      setSidebarCollapsed((c) => {
        if (c) saveSidebarCollapsed(false)
        return false
      })
  }, [isDesktop])
  // A tick standing for several events jumps to the first and opens the list, where the rest are one click away.
  const onClusterClick = useCallback(
    (ms: TimelineMarker[]) => {
      onMarkerClick(ms[0])
      showEventsTab()
    },
    [onMarkerClick, showEventsTab],
  )
  const sepEventsByTime = useMemo(() => (sepEvents ? sepEvents.slice().sort((a, b) => a.closestAt - b.closestAt || a.start - b.start) : []), [sepEvents])
  /** [ / ]: from the event last jumped to while the clock is still there, otherwise from the current time. */
  const stepEvent = useCallback(
    (dir: 1 | -1) => {
      const list = sepEventsByTime
      if (list.length === 0) return
      const start = engine.getSnapshot().start
      const now = engine.time
      const at = activeEventId ? list.findIndex((e) => e.id === activeEventId) : -1
      let next: SepEvent | undefined
      if (at >= 0 && Math.abs(eventSeekTime(list[at], start) - now) <= 2) next = list[at + dir]
      else if (dir === 1) next = list.find((e) => eventSeekTime(e, start) > now + 1)
      else next = list.findLast((e) => eventSeekTime(e, start) < now - 1)
      if (next) showSepEvent(next)
      else toast.info(dir === 1 ? "No later separation event" : "No earlier separation event")
    },
    [sepEventsByTime, engine, activeEventId, showSepEvent],
  )
  const separationUi: SeparationUiProps = useMemo(
    () => ({
      settings: sepSettings,
      onSettings: patchSeparation,
      infringements: sepLive.infringements,
      scan: sepScan,
      airspace: {
        positions: airspace?.positions,
        positionId: sepAirspace?.positionId,
        onChange: setSepPosition,
        unavailable: !sepInputsReady ? undefined : !sector
          ? "Attach a sector package to filter by controller position."
          : !airspace ? "Reimport the sector files to load airspace boundaries."
          : !airspace.positions.length ? "This package has no usable airspace boundaries."
          : sepAirspace && controllerPresence === undefined ? "Reimport the recording to account for staffed positions."
          : sepAirspace && !controllerPresence?.length ? "No controller positions were recorded."
          : sepAirspace && !airspace.stations ? "Reimport the sector files to match controllers by frequency." : undefined,
      },
      onEventClick: showSepEvent,
      manualCount: sepSet.length,
      windowOpen: sepWindowOpen,
      onOpenWindow: () => {
        setSepFocusToken((n) => n + 1)
        setSepWindowOpen(true)
      },
      onClearSet: clearSeparation,
      onShowEvents: showEventsTab,
      activeEventId,
      onOpenSettings: () => openSettings("separation"),
    }),
    [sepSettings, patchSeparation, sepLive.infringements, openSettings, sepScan, airspace, sepAirspace, setSepPosition, sector, sepInputsReady, controllerPresence, showSepEvent, sepSet.length, sepWindowOpen, clearSeparation, showEventsTab, activeEventId],
  )

  // --- views ---------------------------------------------------------------------------
  // Without a session there is nothing to look at another way: the map and its start panel show.
  const view: ViewMode = session ? viewMode : "map"
  const finalAirports = useMemo(() => (sector ? approachAirportOptions(sector, sectorState.periods, sectorState.overrides) : []), [sector, sectorState.periods, sectorState.overrides])
  // In use = the busiest airport's arrival runway at the playback time. Only the runway designator is derived on each clock
  // tick (a string); everything below depends on it by value.
  const finalAirport = finalAirports[0]
  const finalInUseRunway =
    view === "final" && sector && finalAirport ? runwayAt(sectorState.periods, finalAirport.airport, false, time, sectorState.overrides, sector.activeRunways) : undefined
  const finalInUse = useMemo(() => optionForRunway(finalAirport, finalInUseRunway) ?? finalAirport?.options[0], [finalAirport, finalInUseRunway])
  const finalPickedAirport = finalChoice ? finalAirports.find((a) => a.airport === finalChoice.airport) : undefined
  const finalPicked = finalChoice ? finalPickedAirport?.options.find((o) => o.id === finalChoice.id) : undefined
  const finalOption = finalPicked ?? finalInUse
  const finalAirportCode = finalPicked ? finalPickedAirport?.airport : finalAirport?.airport
  const finalElevation = finalAirportCode ? (detectedMovements?.elevations.get(finalAirportCode) ?? sepContext?.data.elevations?.[finalAirportCode]) : undefined
  const finalGeometry = useMemo(
    () => (sector && finalAirportCode && finalOption ? geometryForOption(sector, finalAirportCode, finalOption, settings.glidePathDeg, finalElevation) : undefined),
    [sector, finalAirportCode, finalOption, settings.glidePathDeg, finalElevation],
  )
  const finalLanding = useMemo(() => (detectedMovements ? (id: string) => detectedMovements.byTrack.get(id)?.landing : undefined), [detectedMovements])
  const finalRunwayMenu = useMemo(
    () => ({
      airports: finalAirports,
      current: finalAirportCode && finalOption ? { airport: finalAirportCode, id: finalOption.id, label: finalOption.label } : undefined,
      inUse: finalAirport && finalInUse ? { airport: finalAirport.airport, label: finalInUse.label } : undefined,
      following: !finalPicked,
      onChange: setFinalChoice,
    }),
    [finalAirports, finalAirportCode, finalOption, finalAirport, finalInUse, finalPicked],
  )

  // --- settings -> controller -----------------------------------------------------
  useEffect(() => {
    controller.setOptions({ interpolate: settings.interpolate, trailSeconds: settings.trailSeconds })
    saveSettings(settings)
  }, [controller, settings])
  const setCustomSpeed = useCallback((customSpeed: number) => setSettings((s) => ({ ...s, customSpeed })), [])
  const patchSettings = useCallback((patch: Partial<ViewerSettings>) => setSettings((s) => ({ ...s, ...patch })), [])

  // --- session lifecycle ----------------------------------------------------------
  const openSession = useCallback(
    (next: Session, saved: boolean, desktopCapture: CapturePlayback | null = null) => {
      // The open recording coming back (a log was attached to it, or it was realigned) starts over, as it always has.
      // Anything else continues where it was left, and the session being left is written first.
      const reopening = sessionIdRef.current === next.id
      if (!reopening) resumeSaver.flush()
      stopLiveFeed()
      epochRef.current++
      const start = desktopCapture ? desktopCapture.range.start : next.startTime
      const end = Math.max(start, desktopCapture ? desktopCapture.range.end : next.endTime)
      const initial = desktopCapture ? desktopCapture.initialTime : (firstReportTime(next) ?? next.startTime)
      const resume = reopening ? null : loadResume(next.id, { start, end })
      engine.setRange(start, end, resume?.time ?? initial)
      setResumeCamera(resume?.camera ?? null)
      setSessionOpen((count) => count + 1)
      controller.setSession(next)
      setSession(next)
      setStripBoardVisible(!!next.stripEvents?.length)
      setRuler(null)
      setCapture(desktopCapture)
      setAlignOpen(desktopCapture?.radarStatus === "needs-alignment")
      setSavedId(saved ? next.id : null)
      setSaveState(saved ? { status: "saved" } : { status: "none" })
      setSelectedId(null)
      setFollowId(null)
      setSepSet([])
      setSepWindowOpen(false)
      setOccupancyOpen(false)
      setActiveEventId(null)
      setFinalChoice(null)
      setQuery("")
      holdWindows.closeAll()
      if (saved) saveLastSessionId(next.id)
      setTab("traffic")
      setSheetOpen(false)
      setLibraryOpen(false)
      setServerSection(null)
    },
    [controller, engine, holdWindows, resumeSaver, stopLiveFeed],
  )

  /** Once per page load, after the first successful save, ask the browser not to evict the library. */
  const requestPersistOnce = useCallback(async () => {
    if (persistAsked.current) return
    persistAsked.current = true
    const before = await readStorageStatus()
    if (before.persisted === true) return
    const granted = await requestPersistence()
    if (granted !== null) setAutoPersist(granted)
    setStorageKey((k) => k + 1)
  }, [])

  /** A newer snapshot of the live recording on screen: the playhead, selection and view stay where they are. */
  const updateLiveSession = useCallback((feed: LiveRecordingFeed, next: Session, ended: boolean, status: string) => {
    if (liveFeed.current !== feed || sessionIdRef.current !== next.id) return
    setLivePaused(!ended && status === "interrupted")
    // The strip board opens by itself when the first board history arrives, as it would have on open.
    if (!currentSession.current?.stripEvents?.length && next.stripEvents?.length) setStripBoardVisible(true)
    // A late report can rebuild the tracks with other ids: keep the same aircraft selected, followed and paired, and its
    // dragged label where it was.
    const previous = currentSession.current
    if (previous) {
      const carry = carryTrackIds(previous, next)
      mapRef.current?.carryLabelPositions(carry)
      setSelectedId((id) => (id ? carry(id) : id))
      setFollowId((id) => (id ? carry(id) : id))
      setSepSet((ids) => {
        const carried = [...new Set(ids.map(carry).filter((id): id is string => id !== null))]
        return carried.length === ids.length && carried.every((id, i) => id === ids[i]) ? ids : carried
      })
    }
    controller.setSession(next)
    setSession(next)
    engine.resizeRange(next.startTime, next.endTime)
    if (ended) {
      liveFeed.current = null
      setLivePaused(false)
      engine.setLive(false)
      toast.dismiss(LIVE_TOAST)
      toast.info(status === "interrupted"
        ? "The recording stopped without the plugin ending it. The session plays as saved."
        : feed.endedWhenOpened ? "This session has ended. It plays as a normal replay now." : "The controller ended this session. It is complete now.")
    }
  }, [controller, engine])

  /** Always starts at the controller's own list or requests, not at another controller's sessions left open. */
  const { view: viewServerSessions, cancel: cancelServerOpen, openingId: serverOpeningId } = serverLibrary
  const { refresh: refreshAccess } = recordingAccess
  const openServer = useCallback((section: ServerSection) => {
    // A session still opening would close the dialog again once it arrives.
    if (serverOpeningId !== null) cancelServerOpen()
    viewServerSessions(null)
    if (section !== "mine") void refreshAccess()
    setLibraryOpen(false)
    setServerSection(section)
  }, [viewServerSessions, refreshAccess, serverOpeningId, cancelServerOpen])
  const openServerRecording = useCallback(async (id: string) => {
    const epoch = epochRef.current
    // An interrupted recording may resume (the plugin reconnects), so it is followed too, less often. One that saved
    // nothing for a long time opens as a normal replay (the feed reports it as ended).
    const listed = serverLibrary.recordings?.find((recording) => recording.id === id)?.status
    const live = listed === "recording" || listed === "interrupted"
    const isCurrent = () => epochRef.current === epoch
    if (!live) {
      await serverLibrary.open(id, { isCurrent, install: (loaded) => openSession(loaded, false) })
      return
    }
    await serverLibrary.openLive(id, {
      isCurrent,
      install: (opened) => {
        openSession(opened.session, false)
        if (opened.ended || !opened.feed) {
          opened.feed?.stop()
          return
        }
        // Open at the newest data and follow it.
        const feed = opened.feed
        liveFeed.current = feed
        setLivePaused(feed.currentStatus === "interrupted")
        engine.setLive(true)
        engine.goLive()
        feed.start({
          onUpdate: (next, ended, status) => updateLiveSession(feed, next, ended, status),
          onGone: (message) => {
            if (liveFeed.current !== feed) return
            toast.error(message)
            closeServerSession()
          },
          onError: (message) => {
            if (liveFeed.current !== feed) return
            if (message) toast.warning(`Live updates paused. ${message}`, { id: LIVE_TOAST, duration: Infinity })
            else toast.dismiss(LIVE_TOAST)
          },
        })
      },
    })
  }, [serverLibrary.recordings, serverLibrary.open, serverLibrary.openLive, openSession, engine, updateLiveSession, closeServerSession])

  const persist = useCallback(
    async (target: Session) => {
      const epoch = epochRef.current
      setSaveState({ status: "saving" })
      const result = await library.save(target)
      // The user may have opened another session while this was writing; its state must not be overwritten.
      if (epochRef.current === epoch) {
        setSaveState(result)
        if (result.status === "saved") {
          setSavedId(target.id)
          saveLastSessionId(target.id)
        }
      }
      if (result.status === "saved") {
        toast.success(`Saved “${target.name}” to this browser`)
        void requestPersistOnce()
      }
    },
    [library, requestPersistOnce],
  )

  const importerBase = useImporter(
    useCallback(
      (imported: Session) => {
        if (epochRef.current === importEpochRef.current) {
          openSession(imported, false)
          void persist(imported)
          return
        }
        // The user opened another session while this one was importing: keep theirs, save this, offer to open it.
        void (async () => {
          const result = await library.save(imported)
          if (result.status === "saved") {
            toast.success(`Imported and saved “${imported.name}”`, {
              action: { label: "Open", onClick: () => openSession(imported, true) },
            })
            void requestPersistOnce()
          } else {
            toast.error(`Imported “${imported.name}” but it could not be saved: ${result.status === "failed" ? result.message : "unknown error"}`, {
              action: { label: "Open", onClick: () => { openSession(imported, false); setSaveState(result) } },
            })
          }
        })()
      },
      [library, openSession, persist, requestPersistOnce],
    ),
  )
  importerStatusRef.current = importerBase.state.status
  const importer = {
    ...importerBase,
    start: (file: File) => {
      const epoch = epochRef.current
      const started = importerBase.start(file)
      if (started) importEpochRef.current = epoch
      return started
    },
  }

  // Dropping a recording anywhere imports it; the browser's default (navigating away) is always prevented.
  // Sector files (.sct/.ese/.rwy/.zip) go to sector import, .txt/.log to recording import.
  const { dragging } = useFileDrop((files) => {
    const { recording, extraRecordings, sector: sectorFiles, other } = classifyDrop(files)
    if (!recording && sectorFiles.length === 0) {
      const first = other[0] ?? files[0]
      toast.error(`“${first.name}” is not supported. Drop an EuroScope session .txt recording, or sector files (.sct, .ese, .rwy, .zip).`)
      return
    }
    setWelcome("closed")
    const names = (list: File[]) => (list.length <= 3 ? list.map((f) => `“${f.name}”`).join(", ") : `${list.length} files`)
    if (sectorFiles.length > 0) {
      // Sector files win: nothing else in the drop is imported. Their progress and result show in the library.
      setLibraryOpen(true)
      void sectorsApi.importFiles(sectorFiles)
      const ignored = [...(recording ? [recording] : []), ...extraRecordings, ...other]
      if (ignored.length > 0) toast.info(`Importing sector files only. Ignored ${names(ignored)}.`)
      return
    }
    // Without a session the map panel shows the import; with one, the library does.
    if (sessionIdRef.current) setLibraryOpen(true)
    if (!importer.start(recording!)) {
      toast.info("An import is already running. Cancel it first to open another file.")
      return
    }
    const ignored = [...extraRecordings, ...other]
    if (ignored.length > 0) toast.info(`Importing “${recording!.name}”. Ignored ${names(ignored)}; open one recording at a time.`)
  })

  const openSaved = useCallback(
    async (id: string) => {
      if (id === savedId && session) {
        setLibraryOpen(false)
        return
      }
      const loaded = await library.open(id)
      if (loaded) openSession(loaded, true)
    },
    [library, openSession, savedId, session],
  )

  // Reopen the session that was open last time, once, if it is still saved and nothing else has started meanwhile.
  useEffect(() => {
    if (resumeChecked.current || library.sessions === null) return
    resumeChecked.current = true
    const id = loadLastSessionId()
    if (!id || session || importerStatusRef.current !== "idle") return
    if (library.sessions.some((s) => s.id === id)) void openSaved(id)
    else saveLastSessionId(null)
  }, [library.sessions, session, openSaved])

  // --- desktop recordings --------------------------------------------------------------
  const openCapture = useCallback((playback: CapturePlayback) => openSession(playback.session, false, playback), [openSession])

  const attachCaptureLog = useCallback(
    async (sessionId: string) => {
      const playback = await captureLibrary.attachLog(sessionId)
      if (playback) openCapture(playback)
    },
    [captureLibrary, openCapture],
  )

  const onDeletedCapture = useCallback(
    (sessionId: string) => {
      toast.success("Recording deleted")
      alignmentSaver.discard(sessionId)
      removeResume(captureCacheId(sessionId))
      if (captureRef.current?.sessionId !== sessionId) return
      // The open recording's audio and radar cache are gone: show an empty session instead of playing deleted data.
      setCapture(null)
      setAlignOpen(false)
      controller.setSession(null)
      engine.setRange(0, 0)
      setSession(null)
      setRuler(null)
      setSavedId(null)
    },
    [controller, engine, alignmentSaver],
  )

  /** Persist the confirmed alignment natively, then show the radar under it (the log has not been on the map until now). */
  const confirmAlignment = useCallback(
    async (alignment: RadarAlignment) => {
      const current = captureRef.current
      if (!current || !bridge) return
      try {
        // Supersedes a fine-offset nudge still waiting to be saved: it was computed from the previous alignment.
        await alignmentSaver.saveNow(current.sessionId, alignment)
      } catch (err) {
        toast.error(err instanceof Error ? err.message : "The alignment could not be saved.")
        throw err
      }
      const next = withAlignment(current, alignment)
      openSession(next.session, false, next)
    },
    [bridge, openSession, alignmentSaver],
  )

  /** Fine offset adjustment during playback: moves the audio against the radar immediately, saves natively after a pause. */
  const adjustOffset = useCallback(
    (manualOffsetMs: number) => {
      const current = captureRef.current
      if (!current?.alignment) return
      const alignment = withManualOffset(current.alignment, manualOffsetMs)
      // The open session and the playhead stay as they are, but the offset moves where the audio lies on the radar clock: the
      // engine range must follow it, or part of the recording ends up outside what can be played (resizeRange keeps playing).
      const next = withAlignment(current, alignment)
      captureRef.current = next
      setCapture(next)
      engine.resizeRange(next.range.start, next.range.end)
      alignmentSaver.schedule(current.sessionId, alignment)
    },
    [alignmentSaver, engine],
  )
  useEffect(() => () => void alignmentSaver.flush(), [alignmentSaver])

  const onDeletedSaved = useCallback(
    (id: string) => {
      toast.success("Saved session deleted")
      if (loadLastSessionId() === id) saveLastSessionId(null)
      removeResume(id)
      if (id === savedId) {
        setSavedId(null)
        setSaveState({ status: "none" })
      }
    },
    [savedId],
  )

  // --- selection ---------------------------------------------------------------------
  const select = useCallback(
    (id: string | null, jumpTo?: number) => {
      if (id && jumpTo !== undefined) engine.seek(jumpTo)
      setSelectedId(id)
      if (!id) setFollowId(null)
      else setFollowId((f) => (f === id ? f : null))
      if (id && !isDesktop) setSheetOpen(false)
    },
    [engine, isDesktop],
  )
  const selectRecordedCallsign = useCallback((callsign: string) => {
    const track = index.entries.find((entry) => entry.callsign === callsign)
    if (track) select(track.id)
  }, [index, select])

  /**
   * Aircraft the transmissions at the playhead name (RX is mixed audio: highlighted, never attributed), and the transport
   * bar's audio props. Both keep their identity while their content is unchanged, so the memoised lanes and the map's data
   * push do not run on every 250 ms traffic update.
   */
  const { talkingIds, transportAudio } = useCaptureAudioView(audioSource, audio, time, liveStates, select)

  const toggleFollow = useCallback(() => {
    setFollowId((f) => (f ? null : selectedId))
  }, [selectedId])

  const fitTraffic = useCallback(() => {
    if (!mapRef.current?.fitTraffic()) toast.info("No traffic to fit at this time")
  }, [])

  // --- keyboard ------------------------------------------------------------------------
  useHotkeys({
    togglePlay: () => session && engine.toggle(),
    skip: (s) => session && engine.skip(s),
    speedStep: (dir) => {
      engine.setSpeed(stepSpeed(engine.getSnapshot().speed, dir, settings.customSpeed))
    },
    // Follow and fit move the map: they do nothing while another view covers it.
    toggleFollow: () => view === "map" && selectedId && toggleFollow(),
    fitTraffic: () => view === "map" && fitTraffic(),
    focusSearch: () => {
      if (!session) return
      setTab("traffic")
      if (!isDesktop) setSheetOpen(true)
      else if (sidebarCollapsed) toggleSidebar()
      setTimeout(() => searchRef.current?.focus(), 50)
    },
    clearSelection: () => {
      if (view === "map" && ruler) setRuler(null)
      else if (sepSetRef.current.length > 0) clearSeparation()
      else select(null)
    },
    showHelp: () => setHelpOpen(true),
    stepEvent: (dir) => session && stepEvent(dir),
    toggleSidebar: () => (isDesktop ? toggleSidebar() : setSheetOpen((o) => !o)),
    cycleView: () => session && setViewMode(nextView),
  }, welcome === "closed", { characterKeys: settings.characterShortcuts })

  const holdsUi = useMemo(
    () => ({
      holds,
      openFixes: holdWindows.order,
      onOpen: (fix: string) => {
        holdWindows.open(fix)
        if (!isDesktop) setSheetOpen(false)
      },
    }),
    [holds, holdWindows, isDesktop],
  )

  const handlePickerHandled = useCallback(() => setPickerRequested(false), [])
  /** Recording file picker: from the map panel without a session, else from the library (it opens once ImportPanel is mounted). */
  const openRecordingPicker = useCallback(() => {
    if (sessionIdRef.current) setLibraryOpen(true)
    setPickerRequested(true)
  }, [])
  const openWelcomeRecording = useCallback(() => {
    setWelcome("closed")
    openRecordingPicker()
  }, [openRecordingPicker])
  const reopenWelcome = useCallback(() => {
    setHelpOpen(false)
    setSheetOpen(false)
    // Let the shortcuts dialog finish closing (and return its focus) before the splash takes over.
    window.setTimeout(() => setWelcome("intro"), 200)
  }, [])

  // Selected-aircraft card: floats top-left over the map on desktop (the sidebar stays static), above the transport on small screens.
  const detailsCard = (className: string, compact: boolean) =>
    selectedTrack && (
      <AircraftDetails
        className={className}
        track={selectedTrack}
        state={selectedState}
        following={!!followId}
        onToggleFollow={toggleFollow}
        onJumpToTrack={() => {
          const e = index.entries.find((x) => x.id === selectedTrack.id)
          if (e) engine.seek(e.start)
        }}
        onClose={() => select(null)}
        inSeparation={sepSet.includes(selectedTrack.id)}
        onToggleSeparation={() => toggleSeparation(selectedTrack.id)}
        assignment={selectedAssignment}
        hasSector={!!sector}
        sector={sector}
        time={time}
        extras={aircraftExtras}
        compact={compact}
      />
    )

  const sidebar = (
    <SessionSidebar
      session={session}
      saveState={saveState}
      onRetrySave={() => session && void persist(session)}
      onShowInfo={() => setInfoOpen(true)}
      onShowShortcuts={() => setHelpOpen(true)}
      onOpenLibrary={() => {
        setSheetOpen(false)
        setLibraryOpen(true)
      }}
      serverSessions={<ServerSessionButtons placement="sidebar" onOpenServer={(section) => { setSheetOpen(false); openServer(section) }} />}
      onCollapse={isDesktop ? toggleSidebar : undefined}
      tab={tab}
      onTabChange={setTab}
      index={index}
      states={states}
      time={time}
      selectedId={selectedId}
      query={query}
      onQueryChange={setQuery}
      onSelect={select}
      onToggleSeparation={toggleSeparation}
      separationIds={sepSet}
      searchRef={searchRef}
      trafficView={trafficView}
      sectorUi={sectorUi}
      separationUi={session ? separationUi : undefined}
      onSeekActivity={(at) => { engine.pause(); engine.seek(at) }}
    />
  )

  return (
    <LevelSettingsProvider value={levelSettings}>
    <div className="flex h-dvh flex-col bg-background text-foreground">
      <div className="flex min-h-0 flex-1 flex-col lg:flex-row">
        {isDesktop && !sidebarCollapsed && <aside className="w-[22rem] shrink-0 border-r xl:w-[24rem]">{sidebar}</aside>}

        <main className="relative min-h-0 min-w-0 flex-1">
          {/* The map stays mounted under the other views, so its position and zoom are there when you come back. */}
          <div className={cn("absolute inset-0 isolate", view !== "map" && "invisible")} inert={view !== "map"} data-testid="map-layer">
          <LazyMap
            ruler={ruler}
            onRulerChange={setRuler}
            ref={mapRef}
            paused={view !== "map"}
            config={mapConfig}
            controller={controller}
            selectedId={selectedId}
            followId={followId}
            labels={settings.labels}
            loadMedia={settings.loadMedia}
            transitionAltitude={settings.transitionAltitude}
            leader={settings.leader}
            levelOffArc={settings.levelOffArc}
            basemap={settings.basemap}
            placeNames={settings.placeNames}
            visibility={visibility}
            selectedExtra={procedureSummary(selectedAssignment)}
            procedures={procedureOverlay}
            route={selectedRoute}
            airspace={airspaceOverlay}
            onlineSectors={onlineSectors.overlay}
            holds={holdOverlay}
            heldIds={heldIds}
            talkingIds={talkingIds}
            separation={sepStore}
            separationSet={sepSet}
            onToggleSeparation={toggleSeparation}
            sessionBounds={sessionBounds}
            sessionOpen={sessionOpen}
            sessionCamera={resumeCamera}
            onCameraChange={resumeSaver.touch}
            onSelect={select}
            onFollowBroken={() => setFollowId(null)}
            onIssue={setMapIssue}
            onContextMenu={(point) => setMapMenuAt({ ...point, movedLabels: !!mapRef.current?.hasMovedLabels() })}
          />
          </div>
          {view === "stats" && session && (
            <StatisticsView
              toolbarHeight={toolbarHeight}
              key={session.id}
              engine={engine}
              session={analysisSession ?? session}
              occupancy={occupancy}
              coverage={coverage}
              movements={airportMovements}
              sectorLoading={sectorState.sectorLoading || !sepInputsReady}
              prefs={statsPrefs}
              onPrefs={patchStats}
              onOpenLibrary={() => setLibraryOpen(true)}
              focusToken={statsFocus}
            />
          )}
          {view === "final" &&
            (finalGeometry ? (
              <FinalApproachView
                toolbarHeight={toolbarHeight}
                // The selected aircraft's card floats top-left on wide screens: the plot makes room for it instead of sitting under it.
                className={isDesktop && selectedTrack ? "left-[23.5rem]" : undefined}
                controller={controller}
                engine={engine}
                tracks={index.byId}
                geometry={finalGeometry}
                trailSeconds={settings.trailSeconds}
                selectedId={selectedId}
                separationSet={sepSet}
                visibility={visibility}
                landing={finalLanding}
                finalOf={sepFinalResolver}
                margins={sepMargins}
                onSelect={select}
                onToggleSeparation={toggleSeparation}
              />
            ) : (
              <FinalApproachEmpty
                reason={sectorState.sectorLoading || !sepInputsReady ? "loading" : sector ? "no-runway" : "no-sector"}
                onOpenLibrary={() => setLibraryOpen(true)}
              />
            ))}
          <MapContextMenu
            key={mapMenuAt ? `${mapMenuAt.x},${mapMenuAt.y}` : "closed"}
            point={mapMenuAt}
            onClose={() => setMapMenuAt(null)}
            settings={settings}
            onChange={patchSettings}
            movedLabels={!!mapMenuAt?.movedLabels}
            onResetLabels={() => mapRef.current?.resetLabelPositions()}
            onOpenLayers={() => setLayersOpen(true)}
          />

          <div className="pointer-events-none absolute inset-0 flex flex-col justify-between p-3">
            <div className="flex items-start justify-between gap-3">
              <div className="flex min-w-0 flex-col items-start gap-2">
                {!isDesktop && session && (
                  <Button className="pointer-events-auto border-line-strong" variant="outline" onClick={() => setSheetOpen(true)}>
                    <Menu /> Traffic &amp; events
                  </Button>
                )}
                {isDesktop && sidebarCollapsed && (
                  <Tooltip>
                    <TooltipTrigger asChild>
                      <Button className="pointer-events-auto border-line-strong" variant="outline" onClick={toggleSidebar}>
                        <PanelLeftOpen /> Show sidebar
                      </Button>
                    </TooltipTrigger>
                    <TooltipContent side="right">
                      Show sidebar <Kbd className="ml-2">B</Kbd>
                    </TooltipContent>
                  </Tooltip>
                )}
                {isDesktop && view !== "stats" &&
                  detailsCard("pointer-events-auto w-[22rem] max-h-[calc(100dvh-9rem)] overflow-y-auto", false)}
                {bridge && session && (
                  <Button className="pointer-events-auto border-line-strong" variant="outline" onClick={() => setRecordOpen(true)} data-testid="record-button">
                    <Circle className="text-destructive" /> Record
                  </Button>
                )}
                {capture && (
                  <CaptureNotice
                    playback={capture}
                    onAttach={() => void attachCaptureLog(capture.sessionId)}
                    onAlign={() => setAlignOpen(true)}
                    onAdjustOffset={adjustOffset}
                    attaching={captureLibrary.busy?.action === "attach"}
                  />
                )}
                {view === "map" && <MapNotice config={mapConfig} issue={mapIssue} onDismissIssue={() => setMapIssue(null)} />}
              </div>
              <MapControls
                measuring={!!ruler}
                onToggleRuler={() => setRuler(ruler ? null : {})}
                map={mapRef}
                settings={settings}
                onSettings={patchSettings}
                onlineSectors={session ? onlineSectors : undefined}
                canFollow={!!selectedState}
                following={!!followId}
                onToggleFollow={toggleFollow}
                onFit={fitTraffic}
                procedureMenu={procedureMenu}
                holdsMenu={holdsMenu}
                airspaceMenu={airspaceMenu}
                layersOpen={layersOpen}
                onLayersOpenChange={setLayersOpen}
                holdsUi={session ? holdsUi : undefined}
                separationUi={session ? separationUi : undefined}
                view={view}
                onViewChange={session ? setViewMode : undefined}
                finalRunway={finalRunwayMenu}
                glidePathAssumed={finalGeometry?.source === "thresholds"}
                stripBoard={session ? { visible: stripBoardVisible, toggle: () => setStripBoardVisible((value) => !value) } : undefined}
                occupancy={session && view !== "stats" ? {
                  open: occupancyOpen,
                  toggle: () => {
                    if (!occupancyOpen) setOccupancyFocus((n) => n + 1)
                    setOccupancyOpen(!occupancyOpen)
                  },
                } : undefined}
                onOpenSettings={openSettings}
                onToolbarHeight={setToolbarHeight}
                account={recordingAuth.configured ? (
                  <>
                    {isDesktop && sidebarCollapsed && <ServerSessionButtons placement="toolbar" onOpenServer={openServer} />}
                    <WaitingRequestsButton access={recordingAccess} onOpenServer={openServer} />
                    <AccountControl onOpenServer={openServer} />
                  </>
                ) : undefined}
                // While the start panel is up, it shows this itself.
                accountNotice={session || ruler ? <AccountError /> : undefined}
              />
            </div>

            <div className="flex flex-col items-center gap-2">
              {view === "map" && ruler && <RulerPanel ruler={ruler} states={liveStates} navPoints={sector?.navPoints} onChange={setRuler} />}
              {!isDesktop && view !== "stats" && detailsCard("pointer-events-auto w-full max-w-md", true)}
            </div>
          </div>

          {/* Empty state: one panel in the middle of the map. */}
          {!session && !ruler && (
            <div className="pointer-events-none absolute inset-0 flex items-center justify-center p-4 pt-16">
              {bridge ? (
                <DesktopStart
                  library={library}
                  importer={importer}
                  captures={captureLibrary}
                  recorderStore={recorder.store}
                  recoverableCount={recoverableCount}
                  onRecord={() => setRecordOpen(true)}
                  onOpenSaved={(id) => void openSaved(id)}
                  onOpenCapture={openCapture}
                  onOpenLibrary={() => setLibraryOpen(true)}
                  pickerRequested={!libraryOpen && pickerRequested}
                  onPickerHandled={handlePickerHandled}
                />
              ) : (
                // In the desktop shell nothing shows until the bridge has loaded, so the browser panel never flashes first.
                !desktopAvailable() && <MapEmptyState
                  library={library}
                  importer={importer}
                  onOpenSaved={(id) => void openSaved(id)}
                  onOpenLibrary={() => setLibraryOpen(true)}
                  onOpenServer={openServer}
                  pickerRequested={!libraryOpen && pickerRequested}
                  onPickerHandled={handlePickerHandled}
                />
              )}
            </div>
          )}
        </main>
        {session && stripBoardVisible && (
          <aside className="h-[45%] shrink-0 border-t lg:h-auto lg:w-[45%] lg:border-t-0 lg:border-l">
            <StripPlayback session={session} engine={engine} onClose={() => setStripBoardVisible(false)} onSelect={selectRecordedCallsign} />
          </aside>
        )}
      </div>

      <TransportBar
        engine={engine}
        enabled={!!session && engineState.end > engineState.start}
        markers={sepMarkers}
        onMarkerClick={onMarkerClick}
        onClusterClick={onClusterClick}
        density={density}
        audio={transportAudio}
        customSpeed={settings.customSpeed}
        onCustomSpeedChange={setCustomSpeed}
        livePaused={livePaused}
      />

      {!isDesktop && (
        <Sheet open={sheetOpen} onOpenChange={setSheetOpen}>
          <SheetContent side="left" className="w-[min(24rem,92vw)] gap-0 p-0 sm:max-w-none [&_header>div:first-child]:pr-9" showCloseButton>
            <SheetHeader className="sr-only">
              <SheetTitle>Session</SheetTitle>
              <SheetDescription>Traffic, separation events and configuration for the open recording.</SheetDescription>
            </SheetHeader>
            {sidebar}
          </SheetContent>
        </Sheet>
      )}

      <HoldWindowsLayer windows={holdWindows} snapshots={holds.snapshots} definitions={holds.definitions} selectedId={selectedId} onSelect={select} />
      {sepWindowOpen && sepSet.length > 0 && (
        <SeparationWindow
          live={sepLive}
          onRemove={removeFromSeparation}
          onClear={clearSeparation}
          onClose={() => setSepWindowOpen(false)}
          onSelect={(id) => select(id)}
          focusToken={sepFocusToken}
          onAddSelected={selectedId && !sepSet.includes(selectedId) ? addSelectedToSeparation : undefined}
          onRestorePrevious={sepPrevious ? restoreSeparation : undefined}
          absent={sepAbsent}
        />
      )}
      {occupancyOpen && session && view !== "stats" && (
        <OccupancyWindow
          engine={engine}
          session={analysisSession ?? session}
          occupancy={occupancy}
          position={statsPrefs.position}
          onPositionChange={(position) => patchStats({ position })}
          onClose={() => setOccupancyOpen(false)}
          onOpenStatistics={() => {
            // The window and its toolbar button go away: the view takes focus when it mounts.
            setOccupancyOpen(false)
            setStatsFocus((n) => n + 1)
            setViewMode("stats")
          }}
          focusToken={occupancyFocus}
        />
      )}
      <LibraryDialog
        open={libraryOpen}
        onOpenChange={setLibraryOpen}
        library={library}
        importer={importer}
        sectors={sectorsApi}
        attachedSectorId={session ? prefs.sectorId : undefined}
        activeSavedId={savedId}
        onOpenSaved={(id) => void openSaved(id)}
        onDeletedSaved={onDeletedSaved}
        storageRefreshKey={storageKey}
        autoPersist={autoPersist}
        pickerRequested={libraryOpen && pickerRequested}
        onPickerHandled={handlePickerHandled}
        serverRecordings={<ServerLibraryEntry className="border-t-0 pt-0" onOpenServer={openServer} />}
        desktopRecordings={
          bridge ? (
            <CaptureLibrary
              library={captureLibrary}
              activeSessionId={capture?.sessionId ?? null}
              onOpen={openCapture}
              onDeleted={onDeletedCapture}
              onOpenFolder={() => void bridge.openRecordingsDir()}
            />
          ) : undefined
        }
      />
      <ServerSessionsDialog
        section={serverSection}
        onSectionChange={setServerSection}
        library={serverLibrary}
        access={recordingAccess}
        onOpen={(id) => void openServerRecording(id)}
        onDeleted={onDeletedServerRecording}
      />
      {bridge && (
        <>
          <RecordPanel
            bridge={bridge}
            recorder={recorder}
            open={recordOpen}
            onOpenChange={setRecordOpen}
            onOpenLibrary={() => {
              setRecordOpen(false)
              setLibraryOpen(true)
            }}
            recoverableCount={recoverableCount}
          />
          <RecordingIndicator store={recorder.store} onClick={() => setRecordOpen(true)} />
          <QuitDialog bridge={bridge} />
          <AlignmentDialog playback={capture} open={alignOpen && !!capture} onOpenChange={setAlignOpen} onConfirm={confirmAlignment} />
        </>
      )}
      <SessionInfoDialog session={session} open={infoOpen} onOpenChange={setInfoOpen} />
      <ShortcutsDialog
        open={helpOpen}
        onOpenChange={setHelpOpen}
        onWelcome={reopenWelcome}
        characterKeys={settings.characterShortcuts}
        onOpenSettings={() => {
          setHelpOpen(false)
          openSettings("keyboard")
        }}
      />
      <SettingsDialog
        open={settingsOpen}
        onOpenChange={setSettingsOpen}
        section={settingsSection}
        onSectionChange={setSettingsSection}
        settings={settings}
        onChange={patchSettings}
        onSeparationChange={patchSeparation}
        finalApproach={session ? sepFinalApproach : undefined}
        glidePathAssumed={view === "final" && finalGeometry?.source === "thresholds"}
        onShowShortcuts={() => {
          setSettingsOpen(false)
          setHelpOpen(true)
        }}
      />
      <WelcomeTour
        phase={welcome}
        onPhaseChange={setWelcome}
        isDesktop={isDesktop}
        tab={tab}
        onTabChange={setTab}
        onOpenRecording={openWelcomeRecording}
        onOpenServer={(section) => { setWelcome("closed"); openServer(section) }}
        onTourStart={() => setSheetOpen(false)}
      />
      <DropOverlay active={dragging} />
    </div>
    </LevelSettingsProvider>
  )
}
