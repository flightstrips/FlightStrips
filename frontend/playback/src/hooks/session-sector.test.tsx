import { act, renderHook, waitFor } from "@testing-library/react"
import { beforeEach, describe, expect, it, vi } from "vitest"
import { useSessionPrefs } from "@/hooks/use-session-prefs"
import { bestSectorFor, useSessionSector } from "@/hooks/use-session-sector"
import type { TrackAssignment } from "@/sector/types"
import { makeSession } from "@/test/fixtures"
import { makeSector, resetSectorApi, sectorApiMock, summaryOfSector } from "@/test/sector-mock"

vi.mock("@/lib/sector-api", async () => (await import("@/test/sector-mock")).sectorApiMock)

const session = makeSession()
const older = { ...summaryOfSector(makeSector({ id: "old", importedAt: 1 })) }
const newer = { ...summaryOfSector(makeSector({ id: "sec-1", importedAt: 5 })) }

function useBoth(sectors: typeof newer[] | null = [newer, older], listError: string | null = null) {
  const prefsApi = useSessionPrefs(session.id)
  const s = useSessionSector({ session, prefs: prefsApi.prefs, prefsLoaded: prefsApi.loaded, patchPrefs: prefsApi.patch, sectors, listError })
  return { prefsApi, s }
}

beforeEach(() => {
  resetSectorApi()
  sectorApiMock.loadSector.mockImplementation((async (id: string) => makeSector({ id })) as never)
})

describe("useSessionSector", () => {
  it("keeps private session preferences in memory without reading or writing IndexedDB", async () => {
    const { result, rerender, unmount } = renderHook(({ id }) => useSessionPrefs(id, false), { initialProps: { id: "private-a" } })
    expect(result.current.loaded).toBe(true)
    act(() => result.current.patch({ sectorId: "sec-1", sort: { key: "altitude", dir: "desc" } }))
    expect(result.current.prefs.sectorId).toBe("sec-1")
    rerender({ id: "private-b" })
    expect(result.current.prefs).toEqual({})
    unmount()
    expect(sectorApiMock.loadSessionPrefs).not.toHaveBeenCalled()
    expect(sectorApiMock.saveSessionPrefs).not.toHaveBeenCalled()
  })

  it("auto-attaches the most recent package when the session has none, and persists it", async () => {
    const { result } = renderHook(() => useBoth())
    await waitFor(() => expect(result.current.s.sector?.id).toBe("sec-1"))
    expect(sectorApiMock.saveSessionPrefs).toHaveBeenCalledWith(session.id, expect.objectContaining({ sectorId: "sec-1" }))
  })

  it("respects an explicit 'no sector' choice and a stored attachment", async () => {
    sectorApiMock.loadSessionPrefs.mockResolvedValue({ sectorId: "" })
    const none = renderHook(() => useBoth())
    await waitFor(() => expect(none.result.current.prefsApi.loaded).toBe(true))
    expect(none.result.current.s.sector).toBeUndefined()
    expect(sectorApiMock.loadSector).not.toHaveBeenCalled()

    sectorApiMock.loadSessionPrefs.mockResolvedValue({ sectorId: "old" })
    const stored = renderHook(() => useBoth())
    await waitFor(() => expect(stored.result.current.s.sector?.id).toBe("old"))
  })

  it("reloads an attached package after the same files are reimported", async () => {
    const { result, rerender } = renderHook(({ sectors }) => useBoth(sectors), { initialProps: { sectors: [newer, older] } })
    await waitFor(() => expect(result.current.s.sector?.id).toBe(newer.id))
    const reimported = makeSector({ id: newer.id, importedAt: newer.importedAt + 1, airspace: { volumes: [], positions: [] } })
    sectorApiMock.loadSector.mockResolvedValueOnce(reimported)
    rerender({ sectors: [summaryOfSector(reimported), older] })
    await waitFor(() => expect(result.current.s.sector).toBe(reimported))
  })

  it("a runway override persists and triggers reassignment immediately; reset restores", async () => {
    const assigned = new Map<string, TrackAssignment>([["a", { trackId: "a", departure: "EKXX" }]])
    sectorApiMock.assignProcedures.mockReturnValue(assigned)
    const { result } = renderHook(() => useBoth())
    await waitFor(() => expect(result.current.s.sector).toBeDefined())
    const callsBefore = sectorApiMock.assignProcedures.mock.calls.length
    expect(sectorApiMock.assignProcedures.mock.calls.at(-1)![3]).toEqual([])

    act(() => result.current.s.setOverride("EKXX", true, "22R"))
    await waitFor(() => expect(sectorApiMock.assignProcedures.mock.calls.length).toBeGreaterThan(callsBefore))
    const overrides = [{ airport: "EKXX", departure: true, runway: "22R" }]
    expect(sectorApiMock.assignProcedures.mock.calls.at(-1)![3]).toEqual(overrides)
    expect(sectorApiMock.saveSessionPrefs).toHaveBeenLastCalledWith(session.id, expect.objectContaining({ runwayOverrides: overrides }))

    act(() => result.current.s.setOverride("EKXX", true, "22L")) // replaces, never duplicates
    await waitFor(() => expect(result.current.s.overrides).toEqual([{ airport: "EKXX", departure: true, runway: "22L" }]))

    act(() => result.current.s.resetOverride("EKXX", true))
    await waitFor(() => expect(result.current.s.overrides).toEqual([]))
    expect(sectorApiMock.assignProcedures.mock.calls.at(-1)![3]).toEqual([])
  })

  it("falls back to filed-route baseline when no sector is attached and fills missing departure/destination", async () => {
    sectorApiMock.loadSessionPrefs.mockResolvedValue({ sectorId: "" })
    const { result } = renderHook(() => useBoth())
    await waitFor(() => expect(result.current.prefsApi.loaded).toBe(true))
    expect(sectorApiMock.assignProcedures).not.toHaveBeenCalled()
    expect(result.current.s.assignments.get("a")).toMatchObject({ departure: "EKCH", destination: "ESSA" })
    expect(result.current.s.assignments.size).toBe(session.tracks.length)
  })

  it("keeps changes made before stored prefs finish loading", async () => {
    let resolve!: (v: unknown) => void
    sectorApiMock.loadSessionPrefs.mockReturnValue(new Promise((r) => (resolve = r)) as never)
    const { result } = renderHook(() => useSessionPrefs("s"))
    act(() => result.current.patch({ sort: { key: "altitude", dir: "desc" } }))
    expect(sectorApiMock.saveSessionPrefs).not.toHaveBeenCalled()
    await act(async () => resolve({ sectorId: "x" }))
    expect(result.current.prefs).toEqual({ sectorId: "x", sort: { key: "altitude", dir: "desc" } })
    expect(sectorApiMock.saveSessionPrefs).toHaveBeenCalledWith("s", { sectorId: "x", sort: { key: "altitude", dir: "desc" } })
  })

  it("repairs a dangling sectorId to explicit none, not to another package", async () => {
    sectorApiMock.loadSessionPrefs.mockResolvedValue({ sectorId: "gone" })
    const { result } = renderHook(() => useBoth())
    await waitFor(() => expect(result.current.prefsApi.prefs.sectorId).toBe(""))
    expect(sectorApiMock.loadSector).not.toHaveBeenCalledWith("sec-1")
    expect(result.current.s.sector).toBeUndefined()
    expect(sectorApiMock.saveSessionPrefs).toHaveBeenCalledWith(session.id, expect.objectContaining({ sectorId: "" }))
  })

  it("does not repair or auto-attach while the sector list is unknown or failed", async () => {
    sectorApiMock.loadSessionPrefs.mockResolvedValue({ sectorId: "old" })
    const { result } = renderHook(() => useBoth([], "storage down"))
    await waitFor(() => expect(result.current.prefsApi.loaded).toBe(true))
    expect(result.current.prefsApi.prefs.sectorId).toBe("old")
    const unknown = renderHook(() => useBoth(null))
    await waitFor(() => expect(unknown.result.current.prefsApi.loaded).toBe(true))
    expect(unknown.result.current.prefsApi.prefs.sectorId).toBe("old")
    expect(sectorApiMock.saveSessionPrefs).not.toHaveBeenCalled()
  })

  it("prunes runway overrides that the attached package does not have", async () => {
    sectorApiMock.loadSessionPrefs.mockResolvedValue({
      sectorId: "sec-1",
      runwayOverrides: [
        { airport: "EKXX", departure: true, runway: "22L" },
        { airport: "EKXX", departure: false, runway: "09" },
        { airport: "ZZZZ", departure: true, runway: "22L" },
      ],
    })
    const { result } = renderHook(() => useBoth())
    await waitFor(() => expect(result.current.s.overrides).toEqual([{ airport: "EKXX", departure: true, runway: "22L" }]))
  })

  it("edits made before prefs loaded are written to the old session when switching away", async () => {
    let resolve!: (v: unknown) => void
    sectorApiMock.loadSessionPrefs.mockImplementation(((id: string) =>
      id === "a" ? new Promise((r) => (resolve = r)) : Promise.resolve(undefined)) as never)
    const { result, rerender } = renderHook(({ id }) => useSessionPrefs(id), { initialProps: { id: "a" } })
    act(() => result.current.patch({ sectorId: "mine" }))
    rerender({ id: "b" })
    expect(result.current).toMatchObject({ prefs: {}, loaded: false })
    await act(async () => resolve({ sort: { key: "altitude", dir: "asc" } }))
    await waitFor(() =>
      expect(sectorApiMock.saveSessionPrefs).toHaveBeenCalledWith("a", { sort: { key: "altitude", dir: "asc" }, sectorId: "mine" }),
    )
    expect(sectorApiMock.saveSessionPrefs).not.toHaveBeenCalledWith("b", expect.objectContaining({ sectorId: "mine" }))
  })
})

describe("bestSectorFor", () => {
  const s = (id: string, airports: string[]) => ({ id, airports })
  it("picks the package covering the session's filed airports, not just the newest", () => {
    // makeSession files EKCH -> ESSA on one track.
    expect(bestSectorFor(session, [s("lfff", ["LFPG"]), s("esmm", ["ESSA"]), s("ekdk", ["EKCH", "ESSA"]), s("esaa", ["ESSA"])])).toBe("ekdk")
  })
  it("falls back to the newest when nothing matches, and returns undefined for an empty list", () => {
    expect(bestSectorFor(session, [s("new", ["LFPG"]), s("old", ["EDDF"])])).toBe("new")
    expect(bestSectorFor(session, [])).toBeUndefined()
  })
})
