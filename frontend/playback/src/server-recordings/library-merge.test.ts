import { describe, expect, it } from "vitest"
import { confirmedEnd, mergeListing, OutdatedListServerError, readListing, serverOrder, type ListingMode, type ListingRange, type ListingRead, type ListKey } from "./library-merge"
import type { ServerRecordingSummary } from "./types"

const start = Date.UTC(2026, 11, 14, 18)
const summary = (id: string, startedAt: number, status: ServerRecordingSummary["status"] = "complete"): ServerRecordingSummary =>
  ({ id, name: "EKDK_CTR", startedAt, endedAt: start, status, aircraftCount: 1, eventCount: 1 })
/** Row n starts n seconds before `start`; ids sort like the server's lowercase uuids. */
const row = (n: number, status: ServerRecordingSummary["status"] = "complete") => summary(`00000000-0000-4000-8000-${String(n + 500000).padStart(12, "0")}`, start - n * 1000, status)
const range = (from: number, to: number) => Array.from({ length: to - from }, (_, i) => row(from + i))
const ids = (rows: readonly ServerRecordingSummary[]) => rows.map((recording) => recording.id)

/** A server that lists its rows in its order and continues after a row, like `before=` does. */
class ListServer {
  rows: ServerRecordingSummary[]
  requests = 0
  /** Runs before each page is served: a change made by another device between two pages of one request. */
  beforePage: (() => void) | null = null
  constructor(rows: ServerRecordingSummary[]) { this.rows = [...rows] }
  sorted() { return [...this.rows].sort(serverOrder) }
  page = async (limit: number, after: ListKey | null) => {
    this.beforePage?.()
    this.requests++
    return this.sorted().filter((recording) => !after || serverOrder(after, recording) < 0).slice(0, limit)
  }
  remove(id: string) { this.rows = this.rows.filter((recording) => recording.id !== id) }
}

/** The library's list state, driven the way the hook drives it. */
class Client {
  recordings: ServerRecordingSummary[] = []
  unverified: ReadonlySet<string> = new Set()
  hasMore = false
  last: ListingRead | null = null
  constructor(readonly server: ListServer, readonly pageSize = 100, readonly pages = 10) {}
  async run(mode: ListingMode, deletedDuring = new Set<string>()) {
    if (mode === "more" && !this.hasMore) return
    const read = await readListing(mode, this.recordings, this.unverified, this.server.page, this.pageSize, this.pages)
    this.last = read!
    Object.assign(this, mergeListing(this.recordings, this, read!, (id) => deletedDuring.has(id)))
  }
  /** Deleted in this tab: gone from the server and the list at once, as the hook's remove() does. */
  deleteHere(id: string, during?: Set<string>) {
    this.server.remove(id)
    during?.add(id)
    this.recordings = this.recordings.filter((recording) => recording.id !== id)
  }
  async loadAll() {
    await this.run("restart")
    for (let i = 0; i < 1000 && this.hasMore; i++) await this.run("more")
  }
}

describe("merging a list read", () => {
  const read = (fields: Partial<ListingRead> & Pick<ListingRead, "mode" | "listed">): ListingRead =>
    ({ after: null, last: fields.listed.length ? fields.listed[fields.listed.length - 1] : null, exhausted: false, boundary: null, capped: false, ...fields })
  const view = (unverified: string[] = [], hasMore = true) => ({ unverified: new Set(unverified), hasMore })

  it("shows only the newest page on a refresh the controller asked for", () => {
    const merged = mergeListing(range(0, 300), view(), read({ mode: "restart", listed: range(0, 100) }), () => false)
    expect(ids(merged.recordings)).toEqual(ids(range(0, 100)))
    expect(merged.hasMore).toBe(true)
  })

  it("keeps the loaded rows when new sessions arrive at the top, and does not add rows past them", () => {
    const fresh = [row(-2), row(-1), ...range(0, 201)]
    const merged = mergeListing(range(0, 200), view(), read({ mode: "refresh", listed: fresh, boundary: row(199) }), () => false)
    expect(ids(merged.recordings)).toEqual(ids([row(-2), row(-1), ...range(0, 200)]))
    expect(merged.unverified.size).toBe(0)
    expect(merged.hasMore).toBe(true)
  })

  it("removes rows missing inside the range a refresh read and shows rows imported there", () => {
    const imported = summary("00000000-0000-4000-8000-imported0000", start - 50_500)
    const listed = [...range(0, 51), imported, ...range(52, 100)]
    const merged = mergeListing(range(0, 100), view(), read({ mode: "refresh", listed, boundary: row(99), exhausted: true }), () => false)
    expect(ids(merged.recordings)).toEqual(ids(listed))
    expect(merged.hasMore).toBe(false)
  })

  it("keeps rows below a capped refresh unconfirmed and offers to load past them", () => {
    const merged = mergeListing(range(0, 1050), view([], false), read({ mode: "refresh", listed: range(0, 1000), boundary: row(1049), capped: true }), () => false)
    expect(merged.recordings).toHaveLength(1050)
    expect([...merged.unverified]).toEqual(ids(range(1000, 1050)))
    expect(merged.hasMore).toBe(true)
    expect(confirmedEnd(merged.recordings, merged.unverified)).toEqual({ startedAt: row(999).startedAt, id: row(999).id })
  })

  it("confirms or removes unconfirmed rows that a later page covers", () => {
    const shown = range(0, 20)
    const merged = mergeListing(shown, view(ids(range(10, 20))), read({ mode: "more", after: row(9), listed: [...range(10, 15), ...range(16, 25)], exhausted: true }), () => false)
    expect(ids(merged.recordings)).toEqual(ids([...range(0, 15), ...range(16, 25)]))
    expect(merged.unverified.size).toBe(0)
    expect(merged.hasMore).toBe(false)
  })

  it("never shows one id twice, even when a read repeats rows", () => {
    const merged = mergeListing(range(0, 3), view(), read({ mode: "more", after: row(2), listed: [row(3), row(3), row(4)], exhausted: true }), () => false)
    expect(ids(merged.recordings)).toEqual(ids(range(0, 5)))
    const restarted = mergeListing([], view(), read({ mode: "restart", listed: [row(0), row(0), row(1)] }), () => false)
    expect(ids(restarted.recordings)).toEqual(ids(range(0, 2)))
  })

  it("takes the server's row, not the one shown, for a row the read covered", () => {
    const merged = mergeListing([row(0), row(1)], view(), read({ mode: "refresh", listed: [row(0, "recording"), row(1)], boundary: row(1), exhausted: true }), () => false)
    expect(merged.recordings[0].status).toBe("recording")
  })

  it("does not bring back a row deleted in this tab while the read ran", () => {
    const merged = mergeListing(range(0, 5), view(), read({ mode: "refresh", listed: range(0, 6), boundary: row(4) }), (id) => id === row(2).id)
    expect(ids(merged.recordings)).toEqual(ids([row(0), row(1), row(3), row(4)]))
  })
})

describe("paging the library", () => {
  it("refuses a server that ignores the list cursor instead of repeating rows (older backend)", async () => {
    const server = new ListServer(range(0, 250))
    const page = server.page
    server.page = async (limit) => page(limit, null)
    const client = new Client(server)
    await client.run("restart")
    const shown = client.recordings
    server.requests = 0
    await expect(client.run("more")).rejects.toBeInstanceOf(OutdatedListServerError)
    expect(server.requests).toBe(1)
    await expect(client.run("refresh")).rejects.toThrow("The recording server is out of date; refresh later.")
    expect(server.requests).toBe(3)
    expect(client.recordings).toBe(shown)
    expect(new Set(ids(client.recordings)).size).toBe(100)
  })

  it("adds older sessions on every click past a capped refresh of a long list", async () => {
    const server = new ListServer(range(0, 3000))
    const client = new Client(server)
    await client.run("restart")
    for (let i = 0; i < 24; i++) await client.run("more")
    expect(client.recordings).toHaveLength(2500)
    await client.run("refresh")
    expect(client.last?.capped).toBe(true)
    expect(client.unverified.size).toBe(1500)
    for (let click = 0; click < 5; click++) {
      const before = client.recordings.length
      server.requests = 0
      await client.run("more")
      expect(client.recordings.length, `click ${click}`).toBeGreaterThan(before)
      expect(server.requests, `click ${click}`).toBeLessThanOrEqual(10)
    }
    expect(ids(client.recordings)).toEqual(ids(server.sorted().slice(0, 3000)))
    // Rows a click skipped stay unconfirmed; later clicks confirm them, then nothing is left to load.
    for (let i = 0; i < 100 && client.hasMore; i++) await client.run("more")
    expect(client.unverified.size).toBe(0)
    expect(client.hasMore).toBe(false)
    expect(client.recordings).toEqual(server.sorted())
  })

  it("does not offer older sessions when a new one arrives at the top of a fully loaded list (A)", async () => {
    const server = new ListServer(range(0, 150))
    const client = new Client(server)
    await client.loadAll()
    expect(client.hasMore).toBe(false)
    server.rows.push(row(-1))
    await client.run("refresh")
    expect(ids(client.recordings)).toEqual(ids(server.sorted()))
    expect(client.hasMore).toBe(false)
  })

  it("finds an older import and drops a row deleted elsewhere below a capped refresh (B)", async () => {
    const server = new ListServer(range(0, 1050))
    const client = new Client(server)
    await client.loadAll()
    expect(client.hasMore).toBe(false)
    const imported = row(5000)
    server.rows.push(imported)
    server.remove(row(1040).id)
    await client.run("refresh")
    expect(client.last?.capped).toBe(true)
    expect(client.hasMore).toBe(true)
    await client.run("more")
    expect(ids(client.recordings)).toEqual(ids(server.sorted()))
    expect(client.hasMore).toBe(false)
  })

  it("does not skip a row when one above the confirmed rows was deleted elsewhere (C)", async () => {
    const server = new ListServer(range(0, 300))
    const client = new Client(server)
    await client.run("restart")
    server.remove(row(50).id)
    await client.run("more")
    expect(client.recordings.some((recording) => recording.id === row(100).id)).toBe(true)
    await client.run("refresh")
    expect(ids(client.recordings)).toEqual(ids(server.sorted().slice(0, 199)))
  })

  it("removes a row deleted elsewhere that shared its start time with a page boundary (D)", async () => {
    const tied = [summary("00000000-0000-4000-8000-00000000000a", start - 99_000), summary("00000000-0000-4000-8000-00000000000b", start - 99_000), summary("00000000-0000-4000-8000-00000000000c", start - 99_000)]
    const server = new ListServer([...range(0, 98), ...tied, ...range(101, 140)])
    const client = new Client(server)
    await client.loadAll()
    expect(ids(client.recordings)).toEqual(ids(server.sorted()))
    server.remove(tied[1].id)
    server.remove(tied[2].id)
    await client.run("refresh")
    expect(ids(client.recordings)).toEqual(ids(server.sorted()))
  })

  it("asks for a single row when a refresh page ends exactly on the oldest loaded row", async () => {
    const server = new ListServer(range(0, 250))
    const limits: Array<number> = []
    const page = server.page
    server.page = async (limit, after) => { limits.push(limit); return page(limit, after) }
    const client = new Client(server)
    await client.run("restart")
    await client.run("more")
    limits.length = 0
    await client.run("refresh")
    expect(limits).toEqual([100, 100, 1])
    expect(client.hasMore).toBe(true)
  })

  it("reads that single row even when the refresh used its last page, so it knows whether older sessions exist", async () => {
    const server = new ListServer(range(0, 200))
    const client = new Client(server, 100, 2)
    await client.loadAll()
    server.rows.push(row(500))
    await client.run("refresh")
    expect(client.last?.capped).toBe(false)
    expect(client.hasMore).toBe(true)
    await client.run("more")
    expect(ids(client.recordings)).toEqual(ids(server.sorted()))
  })
})

/** Small deterministic generator, so a failing seed can be replayed. */
function random(seed: number) {
  let state = seed >>> 0 || 1
  return () => {
    state ^= state << 13; state >>>= 0
    state ^= state >>> 17
    state ^= state << 5; state >>>= 0
    return state / 2 ** 32
  }
}

describe("paging the library under random changes", () => {
  // LIBRARY_FUZZ_SEEDS=5000 runs a longer search locally.
  const seeds = Number(process.env.LIBRARY_FUZZ_SEEDS) || 150
  async function fuzz(seed: number, pageSize: number, pages: number) {
    const next = random(seed)
    const pick = <T,>(items: readonly T[]) => items[Math.floor(next() * items.length)]
    let serial = 0
    const fresh = (startedAt: number) => summary(`00000000-0000-4000-8000-${String(serial++).padStart(12, "0")}`, startedAt)
    // Few distinct start times, so ties on the start time are common.
    const time = () => start - Math.floor(next() * 40) * 1000
    // Lists of exactly a whole number of pages are common: a page then ends on the oldest loaded row.
    const size = next() < 0.5 ? pick([Math.min(pages, 3), Math.min(pages, 3), 1, 2]) * pageSize : Math.floor(next() * 3 * pageSize)
    const server = new ListServer(Array.from({ length: size }, () => fresh(time())))
    const client = new Client(server, pageSize, pages)
    const change = () => {
      const roll = next()
      if (roll < 0.35) server.rows.push(fresh(time()))
      else if (roll < 0.5) server.rows.push(fresh(start + serial * 1000))
      else if (roll < 0.85 && server.rows.length) server.remove(pick(server.rows).id)
      else if (server.rows.length) {
        const target = pick(server.rows)
        server.rows = server.rows.map((recording) => recording.id === target.id ? { ...recording, status: recording.status === "complete" ? "recording" : "complete" } : recording)
      }
    }
    const check = (step: string) => {
      const shown = ids(client.recordings)
      expect(new Set(shown).size, step).toBe(shown.length)
      expect(shown, step).toEqual(ids([...client.recordings].sort(serverOrder)))
    }
    await client.run("restart")
    check("load")
    client.last = null
    for (let step = 0; step < 60; step++) {
      const concurrent = next() < 0.3
      const during = new Set<string>()
      server.beforePage = concurrent ? () => { if (next() < 0.5) change() } : null
      if (concurrent && client.recordings.length && next() < 0.3) {
        const target = pick(client.recordings).id
        const page = server.page
        let done = false
        server.page = async (limit, after) => {
          if (!done) { done = true; client.deleteHere(target, during) }
          return page(limit, after)
        }
        await client.run(pick(["refresh", "more", "restart"] as const), during)
        server.page = page
      } else {
        const roll = next()
        if (roll < 0.25) change()
        else if (roll < 0.55) await client.run("refresh", during)
        else if (roll < 0.85) await client.run("more", during)
        else if (roll < 0.9) await client.run("restart", during)
        else if (client.recordings.length) client.deleteHere(pick(client.recordings).id)
      }
      server.beforePage = null
      const label = `seed ${seed} step ${step}`
      check(label)
      // Without changes during the read, what the read covered matches the server exactly.
      const read: ListingRead | null = client.last as ListingRead | null
      // Whole rows, so a row that kept its old status is caught as well as a missing one.
      if (!concurrent && read && read.mode !== "more") {
        const confirmed = client.recordings.filter((recording) => !client.unverified.has(recording.id))
        expect(confirmed, label).toEqual(server.sorted().slice(0, confirmed.length))
        if (!client.hasMore && !client.unverified.size) expect(client.recordings.length, label).toBe(server.rows.length)
      } else if (!concurrent && read) {
        const within = (range: ListingRange, recording: ListKey) => (!range.after || serverOrder(range.after, recording) < 0) && (range.exhausted || (range.last !== null && serverOrder(recording, range.last) <= 0))
        const covered = (recording: ListKey) => within(read, recording) || (read.jump != null && within(read.jump, recording))
        expect(client.recordings.filter(covered), label).toEqual(server.sorted().filter(covered))
      }
      client.last = null
    }
    // Once nothing changes, a refresh and "Load older sessions" always reach the server's list exactly.
    const settle = async (label: string) => {
      for (let i = 0; i < 1000 && client.hasMore; i++) await client.run("more")
      expect(client.recordings, label).toEqual(server.sorted())
      expect(client.hasMore, label).toBe(false)
      expect(client.unverified.size, label).toBe(0)
    }
    await client.run("refresh")
    await settle(`seed ${seed} settled`)
    // A refresh of an unchanged list keeps it; one capped above the end leaves the rest unconfirmed and offers to load them.
    await client.run("refresh")
    expect(client.recordings, `seed ${seed} refreshed`).toEqual(server.sorted())
    expect(client.hasMore, `seed ${seed} refreshed`).toBe(client.unverified.size > 0)
    if (!client.last!.capped) expect(client.unverified.size, `seed ${seed} refreshed`).toBe(0)
    await settle(`seed ${seed} confirmed`)
    return server.requests
  }

  it("never duplicates, misorders, skips or strands a row, with an uncapped refresh", async () => {
    for (let seed = 1; seed <= seeds; seed++) await fuzz(seed, 4, 1000)
  })

  it("never duplicates, misorders, skips or strands a row, with a refresh capped at a few pages", async () => {
    for (let seed = 1; seed <= seeds; seed++) await fuzz(seed * 7919, 4, 3)
  })
})
