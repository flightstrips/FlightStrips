import { useCallback, useState } from "react"
import { render, renderHook, screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { beforeEach, describe, expect, it, vi } from "vitest"
import { ProceduresPanel } from "@/components/ProceduresPanel"
import { TrafficFilterBar } from "@/components/TrafficFilterBar"
import { TooltipProvider } from "@/components/ui/tooltip"
import { useProcedureDisplay } from "@/hooks/use-procedure-display"
import { useSessionPrefs } from "@/hooks/use-session-prefs"
import { selectShownProcedures, buildProcedureOverlay } from "@/lib/procedure-geo"
import { listProcedures as listPerAirport, resolveProcedurePrefs } from "@/lib/procedure-panel"
import type { SessionPrefs } from "@/lib/sector-api"
import { DEFAULT_SORT, buildVisibility } from "@/lib/traffic-view"
import type { Procedure, RunwayUsePeriod, SectorPackage, TrackAssignment } from "@/sector/types"
import { emptyFilterFn, makeSector, resetSectorApi, sectorApiMock } from "@/test/sector-mock"

vi.mock("@/lib/sector-api", async () => (await import("@/test/sector-mock")).sectorApiMock)

// Synthetic data only: the airport EKXX and all procedures are invented.
const proc = (kind: "SID" | "STAR", runway: string, name: string): Procedure => ({
  id: `${kind}:EKXX:${runway}:${name}`,
  kind,
  airport: "EKXX",
  runway,
  name,
  fixes: ["AAAAA", "BBBBB"],
  path: [
    [12.1, 55.1],
    [12.2, 55.2],
  ],
  unresolvedFixes: [],
})
const SID_L = proc("SID", "22L", "AAAAA1A")
const SID_R = proc("SID", "22R", "ODON1C") // ESE name is truncated; the filed name is ODDON1C
const STAR_L = proc("STAR", "22L", "DDDDD1D")
const STAR_R = proc("STAR", "22R", "BBBBB2B")
const sector: SectorPackage = makeSector({ procedures: [SID_L, SID_R, STAR_L, STAR_R] })

const asg = (trackId: string, kind: "sid" | "star", p: Procedure, filedName?: string): TrackAssignment => ({
  trackId,
  departure: kind === "sid" ? "EKXX" : "EKCH",
  destination: kind === "sid" ? "EKCH" : "EKXX",
  [kind]: { kind: p.kind, airport: "EKXX", procedureId: p.id, name: filedName ?? p.name, runway: p.runway, source: "filed" },
})
const assignments = new Map<string, TrackAssignment>([
  ["t1", asg("t1", "sid", SID_L)],
  ["t2", asg("t2", "sid", SID_R, "ODDON1C")],
  ["t3", asg("t3", "sid", SID_R, "ODDON1C")],
  ["t4", asg("t4", "star", STAR_R)],
  ["t5", { trackId: "t5" }],
])

const det = (runway: string, departure: boolean): RunwayUsePeriod => ({ airport: "EKXX", runway, departure, from: 0, to: 1000, source: "detected", movements: 3 })
const ALL_ACTIVE = [det("22L", true), det("22R", true), det("22L", false), det("22R", false)]
const ACTIVE = { departure: ["22L", "22R"], arrival: ["22L", "22R"] }

function Harness({
  initial = {},
  periods = ALL_ACTIVE,
  sec = sector,
  asgs = assignments,
  onPrefs,
}: {
  initial?: SessionPrefs
  periods?: RunwayUsePeriod[]
  sec?: SectorPackage
  asgs?: ReadonlyMap<string, TrackAssignment>
  onPrefs?: (p: SessionPrefs) => void
}) {
  const [prefs, setPrefs] = useState<SessionPrefs>(initial)
  const patch = useCallback((p: Partial<SessionPrefs>) => setPrefs((s) => ({ ...s, ...p })), [])
  onPrefs?.(prefs)
  const filter = prefs.filter ?? emptyFilterFn()
  const d = useProcedureDisplay({
    sector: sec,
    assignments: asgs,
    prefs,
    prefsLoaded: true,
    patchPrefs: patch,
    time: 100,
    periods,
    overrides: [],
    filter,
    selectedAssignment: undefined,
  })
  const vis = buildVisibility(filter, asgs, null)
  const visible = [...asgs.keys()].filter((id) => !vis || vis(id) === "show")
  return (
    <TooltipProvider>
      <ProceduresPanel model={d.panel} />
      <TrafficFilterBar
        facets={{ departures: [], destinations: [], sids: [], stars: [], sources: [] }}
        filter={filter}
        onFilterChange={(f) => patch({ filter: f })}
        sort={DEFAULT_SORT}
        onSortChange={() => {}}
      />
      <output data-testid="drawn">{d.overlay.lines.features.map((f) => `${f.properties.kind}:${f.properties.name}`).sort().join(",")}</output>
      <output data-testid="visible">{visible.join(",")}</output>
    </TooltipProvider>
  )
}

const drawn = () => screen.getByTestId("drawn").textContent
const visible = () => screen.getByTestId("visible").textContent

// Runway 22L is used for departures and 22R for arrivals.
const useSplitRunways = () =>
  sectorApiMock.runwayAt.mockImplementation(((_p: unknown, _a: string, departure: boolean) => (departure ? "22L" : "22R")) as never)

beforeEach(() => {
  resetSectorApi() // runway in use unknown at the playback time unless a test says otherwise
})

describe("procedure selection (pure)", () => {
  it("lists only enabled kinds and the in-use runway per direction; falls back to all when unknown", () => {
    const base = resolveProcedurePrefs({ enabled: true }, ["EKXX"])
    expect(base).toMatchObject({ sids: true, stars: true, enabled: true })
    expect(base.runways.get("EKXX")).toBe("in-use")
    const names = (l: Procedure[]) => l.map((p) => p.name)
    const listProcedures = (sec: typeof sector, pr: typeof base, inUse: Parameters<typeof listPerAirport>[2], act: typeof ACTIVE) =>
      listPerAirport(sec, { airport: "EKXX", runway: pr.runways.get("EKXX")!, sids: pr.sids, stars: pr.stars }, inUse, act)
    expect(names(listProcedures(sector, base, { departure: "22L", arrival: "22R" }, ACTIVE))).toEqual(["AAAAA1A", "BBBBB2B"])
    expect(names(listProcedures(sector, base, {}, ACTIVE))).toHaveLength(4)
    expect(names(listProcedures(sector, { ...base, stars: false }, { departure: "22R" }, ACTIVE))).toEqual(["ODON1C"])
    expect(names(listProcedures(sector, { ...base, sids: false }, {}, ACTIVE))).toEqual(["BBBBB2B", "DDDDD1D"])
    expect(listProcedures(sector, { ...base, sids: false, stars: false }, {}, ACTIVE)).toEqual([])
  })

  it("the selected aircraft own procedure is drawn even when its kind is off", () => {
    const own = asg("x", "sid", SID_R)
    const lines = buildProcedureOverlay(sector, selectShownProcedures(sector, own, [STAR_R])).lines.features
    expect(lines.map((f) => `${f.properties.name}:${f.properties.sel}`).sort()).toEqual(["BBBBB2B:0", "ODON1C:1"])
  })
})

describe("active runways only", () => {
  const only22R = [det("22R", true), det("22R", false)]

  it("lists only active procedures and runway choices; no All runways entry", async () => {
    const user = userEvent.setup()
    render(<Harness initial={{ procedures: { enabled: true } }} periods={only22R} />)
    expect(within(screen.getByRole("region", { name: "EKXX SIDs" })).queryByText("AAAAA1A")).not.toBeInTheDocument()
    expect(within(screen.getByRole("region", { name: "EKXX SIDs" })).getByText("ODON1C")).toBeInTheDocument()
    expect(within(screen.getByRole("region", { name: "EKXX STARs" })).queryByText("DDDDD1D")).not.toBeInTheDocument()
    await user.click(screen.getByRole("combobox", { name: "EKXX runway" }))
    expect(screen.getAllByRole("option").map((o) => o.textContent)).toEqual(["In use", "22R"])
  })

  it("stale stored airport and runway fall back to the first active airport and In use", () => {
    render(<Harness initial={{ procedures: { enabled: true, airport: "EKZZ", runway: "22L" } }} periods={only22R} />)
    expect(screen.getByRole("switch", { name: "EKXX procedures on map" })).toBeChecked()
    expect(screen.getByRole("combobox", { name: "EKXX runway" })).toHaveTextContent("In use")
    const rw = (p: Parameters<typeof resolveProcedurePrefs>[0]) => resolveProcedurePrefs(p, ["EKXX"], () => ["22R"]).runways.get("EKXX")
    expect(rw({ runway: "all", airport: "EKXX" })).toBe("in-use")
    expect(rw({ runway: "22R", airport: "EKXX" })).toBe("22R")
    expect(rw({ runways: { EKXX: "22L" } })).toBe("in-use")
  })

  it("shows an empty state when nothing is active", () => {
    render(<Harness initial={{ procedures: { enabled: true } }} periods={[]} />)
    expect(screen.getByText("No active runways detected in this recording")).toBeInTheDocument()
    expect(screen.queryByRole("switch", { name: "EKXX procedures on map" })).toBeNull()
  })
})

describe("ProceduresPanel", () => {
  it("is on by default; kinds toggle independently (either, both, neither); an explicit master off persists", async () => {
    const user = userEvent.setup()
    useSplitRunways()
    render(<Harness />)
    // both kinds on by default, runway "in use": departures 22L, arrivals 22R
    expect(drawn()).toBe("SID:AAAAA1A,STAR:BBBBB2B")
    await user.click(screen.getByRole("switch", { name: "STARs" }))
    expect(drawn()).toBe("SID:AAAAA1A")
    expect(screen.queryByRole("region", { name: "EKXX STARs" })).not.toBeInTheDocument()
    await user.click(screen.getByRole("switch", { name: "STARs" }))
    await user.click(screen.getByRole("switch", { name: "SIDs" }))
    expect(drawn()).toBe("STAR:BBBBB2B")
    await user.click(screen.getByRole("switch", { name: "STARs" }))
    expect(drawn()).toBe("")
    await user.click(screen.getByRole("switch", { name: "STARs" }))
    await user.click(screen.getByRole("switch", { name: "SIDs" }))
    await user.click(screen.getByRole("switch", { name: "Show on map" }))
    expect(drawn()).toBe("")
    expect(screen.queryByRole("switch", { name: "SIDs" })).toBeNull()
    // the airport card stays, so runways can still be set with procedures hidden
    expect(screen.getByRole("region", { name: "EKXX procedures" })).toBeInTheDocument()
    expect(screen.queryByRole("region", { name: "EKXX SIDs" })).toBeNull()
  })

  it("the collapsed card header shows the runways in use; an airport switched off can still be expanded", async () => {
    const user = userEvent.setup()
    useSplitRunways()
    render(<Harness />)
    expect(screen.getByTestId("in-use-summary-EKXX")).toHaveTextContent("Dep 22LArr 22R")
    await user.click(screen.getByRole("switch", { name: "EKXX procedures on map" }))
    await user.click(screen.getByRole("button", { name: "Collapse EKXX" }))
    await user.click(screen.getByRole("button", { name: "Expand EKXX" }))
    expect(screen.getByText(/Switch EKXX on to list/)).toBeInTheDocument()
  })

  it("shows name, runway and aircraft count; unchecking hides a procedure; Hide all / Show all work per group", async () => {
    const user = userEvent.setup()
    render(<Harness initial={{ procedures: { enabled: true } }} />)
    const sids = screen.getByRole("region", { name: "EKXX SIDs" })
    const row = within(sids).getByText("ODON1C").closest("li")!
    expect(within(row).getByText("22R")).toBeInTheDocument()
    expect(within(row).getByText("2")).toBeInTheDocument() // t2 and t3
    expect(drawn()).toBe("SID:AAAAA1A,SID:ODON1C,STAR:BBBBB2B,STAR:DDDDD1D")
    await user.click(screen.getByRole("checkbox", { name: "Show SID ODON1C 22R on map" }))
    expect(drawn()).toBe("SID:AAAAA1A,STAR:BBBBB2B,STAR:DDDDD1D")
    await user.click(within(sids).getByRole("button", { name: "Hide all" }))
    expect(drawn()).toBe("STAR:BBBBB2B,STAR:DDDDD1D")
    await user.click(within(sids).getByRole("button", { name: "Show all" }))
    expect(drawn()).toBe("SID:AAAAA1A,SID:ODON1C,STAR:BBBBB2B,STAR:DDDDD1D")
  })

  it("per-procedure filter toggles add/remove the id filter and drive the visibility predicate", async () => {
    const user = userEvent.setup()
    render(<Harness initial={{ procedures: { enabled: true } }} />)
    expect(visible()).toBe("t1,t2,t3,t4,t5")
    const btn = screen.getByRole("button", { name: /Filter traffic to this procedure: SID AAAAA1A 22L/ })
    expect(btn).toHaveAttribute("aria-pressed", "false")
    await user.click(btn)
    expect(btn).toHaveAttribute("aria-pressed", "true")
    expect(visible()).toBe("t1")
    expect(within(screen.getByRole("list", { name: "Active filters" })).getByText("SID AAAAA1A · 22L")).toBeInTheDocument()
    // a STAR ORs with the SID
    await user.click(screen.getByRole("button", { name: /Filter traffic to this procedure: STAR BBBBB2B 22R/ }))
    expect(visible()).toBe("t1,t4")
    await user.click(btn)
    expect(btn).toHaveAttribute("aria-pressed", "false")
    expect(visible()).toBe("t4")
  })

  it("matches a truncated ESE name by procedure id (filed ODDON1C vs ESE ODON1C)", async () => {
    const user = userEvent.setup()
    render(<Harness initial={{ procedures: { enabled: true } }} />)
    await user.click(screen.getByRole("button", { name: /Filter traffic to this procedure: SID ODON1C 22R/ }))
    expect(visible()).toBe("t2,t3")
    expect(screen.getByRole("list", { name: "Active filters" })).toHaveTextContent("SID ODON1C · 22R")
  })

  it("group action filters to the shown procedures of a kind and toggles off again", async () => {
    const user = userEvent.setup()
    render(<Harness initial={{ procedures: { enabled: true, hiddenIds: [SID_L.id] } }} />)
    const b = screen.getByRole("button", { name: "Filter to shown SIDs" })
    await user.click(b)
    expect(b).toHaveAttribute("aria-pressed", "true")
    expect(visible()).toBe("t2,t3")
    await user.click(b)
    expect(visible()).toBe("t1,t2,t3,t4,t5")
  })

  it("link switch makes the filter follow the checked, enabled procedures", async () => {
    const user = userEvent.setup()
    render(<Harness initial={{ procedures: { enabled: true } }} />)
    await user.click(screen.getByRole("switch", { name: "Only show traffic on visible procedures" }))
    await waitFor(() => expect(visible()).toBe("t1,t2,t3,t4"))
    await user.click(screen.getByRole("switch", { name: "STARs" }))
    await waitFor(() => expect(visible()).toBe("t1,t2,t3"))
    await user.click(screen.getByRole("checkbox", { name: "Show SID ODON1C 22R on map" }))
    await waitFor(() => expect(visible()).toBe("t1"))
    await user.click(within(screen.getByRole("region", { name: "EKXX SIDs" })).getByRole("button", { name: "Hide all" }))
    await waitFor(() => expect(visible()).toBe(""))
    expect(screen.getByRole("button", { name: /Filter traffic to this procedure: SID AAAAA1A/ })).toBeDisabled()
  })

  it("defaults the runway to the one in use per direction and says so", () => {
    useSplitRunways()
    render(<Harness initial={{ procedures: { enabled: true } }} />)
    expect(screen.getByTestId("in-use-note-EKXX")).toHaveTextContent("dep 22L, arr 22R")
    expect(within(screen.getByRole("region", { name: "EKXX SIDs" })).queryByText("ODON1C")).not.toBeInTheDocument()
    expect(within(screen.getByRole("region", { name: "EKXX STARs" })).getByText("BBBBB2B")).toBeInTheDocument()
  })
})

describe("persistence", () => {
  it("round-trips the panel state through session prefs", async () => {
    const saved: SessionPrefs[] = []
    sectorApiMock.saveSessionPrefs.mockImplementation((async (_id: string, p: SessionPrefs) => void saved.push(p)) as never)
    const first = renderHook(() => useSessionPrefs("s1"))
    await waitFor(() => expect(first.result.current.loaded).toBe(true))
    const state = { enabled: true, airport: "EKXX", runway: "22R", sids: true, stars: false, hiddenIds: [SID_L.id], linkFilter: true }
    first.result.current.patch({ procedures: state, filter: { ...emptyFilterFn(), sidIds: [SID_R.id] } })
    await waitFor(() => expect(saved.length).toBeGreaterThan(0))
    first.unmount()

    sectorApiMock.loadSessionPrefs.mockResolvedValue(saved.at(-1))
    const second = renderHook(() => useSessionPrefs("s1"))
    await waitFor(() => expect(second.result.current.loaded).toBe(true))
    expect(second.result.current.prefs.procedures).toEqual(state)
    expect(second.result.current.prefs.filter?.sidIds).toEqual([SID_R.id])
    const r = resolveProcedurePrefs(second.result.current.prefs.procedures, ["EKXX"], () => ["22L", "22R"])
    expect(r).toMatchObject({ enabled: true, sids: true, stars: false, linkFilter: true })
    expect(r.runways.get("EKXX")).toBe("22R")
    expect(r.hidden.has(SID_L.id)).toBe(true)
  })
})

describe("multiple airports", () => {
  // Invented second airport EKYY: SID and STAR on 09, SID on 27.
  const py = (kind: "SID" | "STAR", runway: string, name: string): Procedure => ({ ...proc(kind, runway, name), id: `${kind}:EKYY:${runway}:${name}`, airport: "EKYY" })
  const SID_Y9 = py("SID", "09", "YYYYY1A")
  const SID_Y27 = py("SID", "27", "YYYYY2B")
  const STAR_Y9 = py("STAR", "09", "ZZZZZ1A")
  const two = makeSector({ procedures: [SID_L, SID_R, STAR_L, STAR_R, SID_Y9, SID_Y27, STAR_Y9] })
  const detY = (runway: string, departure: boolean): RunwayUsePeriod => ({ ...det(runway, departure), airport: "EKYY" })
  const both = [...ALL_ACTIVE, detY("09", true), detY("27", true), detY("09", false)]
  const ALL_DRAWN = "SID:AAAAA1A,SID:ODON1C,SID:YYYYY1A,SID:YYYYY2B,STAR:BBBBB2B,STAR:DDDDD1D,STAR:ZZZZZ1A"
  const sectionNames = () => screen.getAllByRole("region").map((r) => r.getAttribute("aria-label")).filter((n) => n?.endsWith(" procedures"))
  const yAsg = (id: string, p?: Procedure): TrackAssignment => ({
    trackId: id,
    departure: "EKYY",
    destination: "EKCH",
    ...(p ? { sid: { kind: "SID" as const, airport: "EKYY", procedureId: p.id, name: p.name, runway: p.runway, source: "filed" as const } } : {}),
  })

  it("enables every active airport by default and draws all their procedures; busiest airport first", () => {
    const busy = new Map(assignments)
    for (const id of ["y1", "y2", "y3", "y4", "y5"]) busy.set(id, yAsg(id))
    render(<Harness sec={two} periods={both} asgs={busy} />)
    expect(drawn()).toBe(ALL_DRAWN)
    expect(sectionNames()).toEqual(["EKYY procedures", "EKXX procedures"])
    expect(screen.getByRole("switch", { name: "EKXX procedures on map" })).toBeChecked()
    expect(screen.getByRole("switch", { name: "EKYY procedures on map" })).toBeChecked()
  })

  it("lists only airports that have procedures and active runways, alphabetical on equal traffic", () => {
    const other = { ...detY("09", true), airport: "EKWW" } // active but no procedures in the sector
    render(<Harness sec={two} periods={[...both, other]} />)
    expect(sectionNames()).toEqual(["EKXX procedures", "EKYY procedures"])
  })

  it("switching one airport off removes only its procedures; on again restores them", async () => {
    const user = userEvent.setup()
    let prefs: SessionPrefs = {}
    render(<Harness sec={two} periods={both} onPrefs={(p) => (prefs = p)} />)
    await user.click(screen.getByRole("switch", { name: "EKYY procedures on map" }))
    expect(drawn()).toBe("SID:AAAAA1A,SID:ODON1C,STAR:BBBBB2B,STAR:DDDDD1D")
    expect(prefs.procedures?.disabledAirports).toEqual(["EKYY"])
    await user.click(screen.getByRole("button", { name: "Expand EKYY" }))
    expect(screen.getByRole("combobox", { name: "EKYY runway" })).toBeDisabled()
    await user.click(screen.getByRole("switch", { name: "EKYY procedures on map" }))
    expect(drawn()).toBe(ALL_DRAWN)
  })

  it("each airport has its own runway select", async () => {
    const user = userEvent.setup()
    render(<Harness sec={two} periods={both} />)
    await user.click(screen.getByRole("button", { name: "Expand EKYY" }))
    await user.click(screen.getByRole("combobox", { name: "EKYY runway" }))
    expect(screen.getAllByRole("option").map((o) => o.textContent)).toEqual(["In use", "09", "27"])
    await user.click(screen.getByRole("option", { name: "27" }))
    expect(drawn()).toBe("SID:AAAAA1A,SID:ODON1C,SID:YYYYY2B,STAR:BBBBB2B,STAR:DDDDD1D")
    expect(screen.getByRole("combobox", { name: "EKXX runway" })).toHaveTextContent("In use")
    await user.click(screen.getByRole("combobox", { name: "EKXX runway" }))
    expect(screen.getAllByRole("option").map((o) => o.textContent)).toEqual(["In use", "22L", "22R"])
  })

  it("airport sections collapse and expand", async () => {
    const user = userEvent.setup()
    render(<Harness sec={two} periods={both} />)
    expect(screen.queryByRole("region", { name: "EKYY SIDs" })).toBeNull() // only the first airport starts open
    await user.click(screen.getByRole("button", { name: "Expand EKYY" }))
    expect(within(screen.getByRole("region", { name: "EKYY SIDs" })).getByText("YYYYY1A")).toBeInTheDocument()
    await user.click(screen.getByRole("button", { name: "Collapse EKXX" }))
    expect(screen.queryByRole("region", { name: "EKXX SIDs" })).toBeNull()
  })

  it("the link covers the checked procedures of every enabled airport", async () => {
    const user = userEvent.setup()
    const asgs = new Map(assignments).set("t6", yAsg("t6", SID_Y9))
    render(<Harness sec={two} periods={both} asgs={asgs} />)
    await user.click(screen.getByRole("switch", { name: "Only show traffic on visible procedures" }))
    await waitFor(() => expect(visible()).toBe("t1,t2,t3,t4,t6")) // t6 is on an EKYY SID; t5 has none
    await user.click(screen.getByRole("switch", { name: "EKYY procedures on map" }))
    await waitFor(() => expect(visible()).toBe("t1,t2,t3,t4"))
  })

  it("migrates old single-airport prefs: that runway kept, other airports stay on, old enabled false is ignored", async () => {
    const r = resolveProcedurePrefs({ enabled: false, airport: "EKXX", runway: "22R" }, ["EKXX", "EKYY"], () => ["22R", "22L"])
    expect(r.enabled).toBe(true)
    expect(r.runways.get("EKXX")).toBe("22R")
    expect(r.runways.get("EKYY")).toBe("in-use")
    expect(r.disabled.size).toBe(0)
    render(<Harness sec={two} periods={both} initial={{ procedures: { enabled: true, airport: "EKXX", runway: "22R" } }} />)
    expect(screen.getByRole("combobox", { name: "EKXX runway" })).toHaveTextContent("22R")
    await userEvent.setup().click(screen.getByRole("button", { name: "Expand EKYY" }))
    expect(screen.getByRole("combobox", { name: "EKYY runway" })).toHaveTextContent("In use")
    expect(drawn()).toBe("SID:ODON1C,SID:YYYYY1A,SID:YYYYY2B,STAR:BBBBB2B,STAR:ZZZZZ1A")
  })

  it("an explicit master off persists; stale airports are ignored", () => {
    const off = { enabled: false, enabledSet: true, disabledAirports: ["EKGONE"], runways: { EKGONE: "09" } }
    const r = resolveProcedurePrefs(off, ["EKXX"])
    expect(r.enabled).toBe(false)
    expect(r.disabled.size).toBe(0)
    render(<Harness sec={two} periods={both} initial={{ procedures: off }} />)
    expect(screen.getByRole("switch", { name: "Show on map" })).not.toBeChecked()
    expect(drawn()).toBe("")
  })
})
