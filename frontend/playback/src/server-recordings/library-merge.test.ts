import { describe, expect, it } from "vitest"
import { mergeListing, serverOrder, type ListingRead } from "./library-merge"
import type { ServerRecordingSummary } from "./types"

const start = Date.UTC(2026, 11, 14, 18)
const row = (n: number, status: ServerRecordingSummary["status"] = "complete"): ServerRecordingSummary =>
  ({ id: `r${String(n).padStart(4, "0")}`, name: "EKDK_CTR", startedAt: start - n * 1000, endedAt: start, status, aircraftCount: 1, eventCount: 1 })
const range = (from: number, to: number, without: number[] = []) =>
  Array.from({ length: to - from }, (_, i) => from + i).filter((n) => !without.includes(n)).map((n) => row(n))
const ids = (rows: readonly ServerRecordingSummary[]) => rows.map((recording) => recording.id)
const view = (unverified: string[] = [], hasMore = true) => ({ unverified: new Set(unverified), hasMore })
const read = (fields: Partial<ListingRead> & Pick<ListingRead, "listed">): ListingRead =>
  ({ offset: 0, gaps: [], exhausted: false, capped: false, background: true, shown: 0, ...fields })
const keep = () => false

describe("merging a list read", () => {
  it("keeps loaded rows that new sessions at the top pushed past the re-read rows, and cuts only the probe row", () => {
    const fresh = [row(-3), row(-2), row(-1), ...range(0, 198)]
    const merged = mergeListing(range(0, 200), view(), read({ listed: fresh, shown: 200 }), keep)
    expect(ids(merged.recordings)).toEqual(ids([row(-3), row(-2), row(-1), ...range(0, 200)]))
    // The loaded rows the refresh did not reach stay, unconfirmed; the rows it read are confirmed.
    expect([...merged.unverified]).toEqual(ids(range(198, 200)))
    expect(merged.hasMore).toBe(true)
  })

  it("cuts the row read past the loaded ones when nothing new arrived above them", () => {
    const merged = mergeListing(range(0, 200), view(), read({ listed: range(0, 201), shown: 200 }), keep)
    expect(ids(merged.recordings)).toEqual(ids(range(0, 200)))
    expect(merged.unverified.size).toBe(0)
  })

  it("returns the merged rows in the server's order when an older page overlaps rows already shown", () => {
    // An import with an older start than the shown rows' last ones arrives inside the overlap.
    const imported = { ...row(150), id: "imported" }
    const merged = mergeListing(range(0, 160), view(ids(range(140, 160))), read({ offset: 140, background: false, listed: [...range(140, 160), imported, ...range(160, 180)].sort(serverOrder) }), keep)
    expect(ids(merged.recordings)).toEqual(ids([...range(0, 160), imported, ...range(160, 180)].sort(serverOrder)))
    expect(merged.recordings.indexOf(merged.recordings.find((recording) => recording.id === "imported")!)).toBeLessThan(merged.recordings.length - 20)
  })

  it("drops unconfirmed rows inside an older page's range that the server no longer lists", () => {
    // Rows 140–159 were kept unconfirmed; another device deleted r0145 and r0150 meanwhile.
    const merged = mergeListing(range(0, 160), view(ids(range(140, 160))), read({ offset: 140, background: false, listed: range(140, 200, [145, 150]) }), keep)
    expect(ids(merged.recordings)).toEqual(ids(range(0, 200, [145, 150])))
    expect(merged.unverified.size).toBe(0)
  })

  it("keeps a row beside a page boundary a deletion shifted, unconfirmed", () => {
    const merged = mergeListing(range(0, 150), view(), read({ listed: [...range(0, 100), ...range(101, 150)], gaps: [[row(99), row(101)]], exhausted: true, shown: 150 }), keep)
    expect(ids(merged.recordings)).toEqual(ids(range(0, 150)))
    expect([...merged.unverified]).toEqual([row(100).id])
  })

  it("leaves rows in the same millisecond as a page's first row alone", () => {
    const twin = { ...row(140), id: "a-twin" }
    const merged = mergeListing([...range(0, 140), twin, row(140)], view([twin.id]), read({ offset: 140, background: false, listed: range(140, 160) }), keep)
    expect(ids(merged.recordings)).toContain("a-twin")
    expect(merged.unverified.has("a-twin")).toBe(true)
  })

  it("starts over from the newest page on a refresh the controller asked for", () => {
    const merged = mergeListing(range(0, 300), view(), read({ background: false, listed: range(0, 100) }), keep)
    expect(ids(merged.recordings)).toEqual(ids(range(0, 100)))
    expect(merged.hasMore).toBe(true)
  })

  it("does not change what is known about older sessions when a refresh stops at its page limit", () => {
    const merged = mergeListing(range(0, 1200), view([], false), read({ listed: range(0, 991), capped: true, shown: 1200 }), keep)
    expect(merged.recordings).toHaveLength(1200)
    expect(merged.hasMore).toBe(false)
    expect(merged.unverified.size).toBe(209)
  })
})
