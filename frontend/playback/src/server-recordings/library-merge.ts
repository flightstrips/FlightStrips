import type { ServerRecordingSummary } from "./types"

/** A list position: the server pages continue after it. */
export interface ListKey {
  startedAt: number
  id: string
}

/**
 * The server's order: newest first, then by id. Start times are whole milliseconds on both sides, and ids are
 * lowercase uuids, whose string order is the server's uuid order.
 */
export function serverOrder(a: ListKey, b: ListKey): number {
  return b.startedAt - a.startedAt || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0)
}

export function listKey(recording: ListKey): ListKey {
  return { startedAt: recording.startedAt, id: recording.id }
}

/**
 * - restart: a refresh the controller asked for shows the newest page only.
 * - refresh: a background refresh re-reads the loaded rows from the top.
 * - more: "Load older sessions" continues after the rows the server confirmed.
 */
export type ListingMode = "restart" | "refresh" | "more"

/** What one list request read: consecutive keyset pages, so it covers one unbroken range of the list. */
export interface ListingRead {
  mode: ListingMode
  /** The row the read continued after; none for a read from the top. */
  after: ListKey | null
  /** The last row the server returned; the read covers everything after `after` up to it. */
  last: ListKey | null
  /** Rows read, without rows deleted in this tab while the request ran. */
  listed: readonly ServerRecordingSummary[]
  /** The server has no rows past `last`. */
  exhausted: boolean
  /** refresh: the oldest row loaded when it started. Rows read past it only tell whether older sessions exist. */
  boundary: ListKey | null
  /** refresh: it stopped at its page limit before it reached `boundary`. */
  capped: boolean
}

export interface ListingView {
  recordings: ServerRecordingSummary[]
  /**
   * Rows below a capped refresh: still shown, but not confirmed. They are always the end of the list, and "Load older
   * sessions" continues from the last confirmed row above them, so it confirms or removes them.
   */
  unverified: ReadonlySet<string>
  hasMore: boolean
}

/**
 * Applies a read to the rows shown. Inside the range the read covered, the server's rows are the truth: rows missing
 * there are gone and new ones appear. Rows outside it stay as they were.
 */
export function mergeListing(before: readonly ServerRecordingSummary[], view: Pick<ListingView, "unverified" | "hasMore">, read: ListingRead, deleted: (id: string) => boolean): ListingView {
  const listed = read.listed.filter((recording) => !deleted(recording.id))
  if (read.mode === "restart") return { recordings: [...listed].sort(serverOrder), unverified: none, hasMore: !read.exhausted }

  const { after, last, boundary } = read
  const covered = (recording: ListKey) => (!after || serverOrder(after, recording) < 0) && (read.exhausted || (last !== null && serverOrder(recording, last) <= 0))
  // A refresh adds nothing past the loaded rows: the rows it read there only answer whether older sessions exist.
  const fresh = read.mode === "refresh" && boundary ? listed.filter((recording) => serverOrder(recording, boundary) <= 0) : listed
  const freshIds = new Set(fresh.map((recording) => recording.id))

  const kept: ServerRecordingSummary[] = []
  const unverified = new Set<string>()
  for (const recording of before) {
    if (freshIds.has(recording.id) || deleted(recording.id) || covered(recording)) continue
    kept.push(recording)
    // A capped refresh confirms nothing below what it read; a page further down leaves rows outside it as they were.
    if (read.mode === "refresh" || view.unverified.has(recording.id)) unverified.add(recording.id)
  }

  let hasMore: boolean
  if (read.mode === "more") hasMore = !read.exhausted
  else if (read.capped) hasMore = view.hasMore || unverified.size > 0
  else if (boundary) hasMore = last !== null && serverOrder(last, boundary) > 0
  else hasMore = !read.exhausted
  return { recordings: [...fresh, ...kept].sort(serverOrder), unverified: unverified.size ? unverified : none, hasMore }
}

/** Reads one list page: up to `limit` rows after `after`, or from the top. Null when the read was abandoned. */
export type FetchListPage = (limit: number, after: ListKey | null) => Promise<readonly ServerRecordingSummary[] | null>

/**
 * Reads what a list request needs, page by page. Pages continue after a row, not at an offset, so rows added or
 * deleted above a page never shift it.
 * - restart reads the newest page.
 * - refresh re-reads every loaded row from the top, so each shows its current status, rows deleted elsewhere leave and
 *   rows imported in between appear; it reads one row past them to learn whether older sessions exist.
 * - more continues after the last confirmed row and reads on past rows already shown (rows a capped refresh left
 *   unconfirmed) until a new one arrives, so a click adds sessions while older ones exist.
 * refresh and more stop after `pages` pages; a refresh still reads its one-row probe.
 */
export async function readListing(
  mode: ListingMode, shown: readonly ServerRecordingSummary[], unverified: ReadonlySet<string>,
  fetchPage: FetchListPage, pageSize: number, pages: number,
): Promise<ListingRead | null> {
  const shownIds = new Set(shown.map((recording) => recording.id))
  const boundary = mode === "refresh" && shown.length ? listKey(shown[shown.length - 1]) : null
  const from = mode === "more" ? confirmedEnd(shown, unverified) : null
  let after = from
  const listed: ServerRecordingSummary[] = []
  let last: ListKey | null = null
  let exhausted = false
  let limit = pageSize
  // The one-row probe after the oldest loaded row is read even past the page limit, so a capped refresh always ends
  // above that row and leaves rows unconfirmed.
  for (let index = 0; index < (mode === "restart" ? 1 : pages) || limit === 1; index++) {
    const rows = await fetchPage(limit, after)
    if (!rows) return null
    listed.push(...rows)
    if (rows.length) last = listKey(rows[rows.length - 1])
    if (rows.length < limit) {
      exhausted = true
      break
    }
    if (mode === "refresh" && (!boundary || serverOrder(last!, boundary) > 0)) break
    if (mode === "more" && rows.some((recording) => !shownIds.has(recording.id))) break
    after = last
    // A refresh whose page ended exactly on the oldest loaded row needs one more row only, to answer "older?".
    limit = mode === "refresh" && boundary && serverOrder(last!, boundary) === 0 ? 1 : pageSize
  }
  const capped = mode === "refresh" && boundary !== null && !exhausted && (last === null || serverOrder(last, boundary) <= 0)
  return { mode, after: from, last, listed, exhausted, boundary, capped }
}

/** Where "Load older sessions" continues: after the last row of the confirmed run at the top of the list. */
export function confirmedEnd(recordings: readonly ServerRecordingSummary[], unverified: ReadonlySet<string>): ListKey | null {
  let end: ListKey | null = null
  for (const recording of recordings) {
    if (unverified.has(recording.id)) break
    end = recording
  }
  return end && listKey(end)
}

const none: ReadonlySet<string> = new Set()
