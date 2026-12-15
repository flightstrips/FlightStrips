import type { ServerRecordingSummary } from "./types"

/** The server's order: newest first, then by id. */
export function serverOrder(a: ServerRecordingSummary, b: ServerRecordingSummary): number {
  return b.startedAt - a.startedAt || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0)
}

/** What one list request read from the server. */
export interface ListingRead {
  /** Where the read started: 0 reads from the newest session. */
  offset: number
  /** Rows read, across overlapping pages, without rows deleted in this tab while the request ran. */
  listed: readonly ServerRecordingSummary[]
  /** Neighbouring rows read from two pages with rows missing between them: a deletion shifted the page boundary. */
  gaps: ReadonlyArray<readonly [ServerRecordingSummary, ServerRecordingSummary]>
  /** The server ran out of rows: it lists nothing past what was read. */
  exhausted: boolean
  /** A background refresh stopped at its page limit before it covered every loaded row. */
  capped: boolean
  /** A background refresh, which keeps the loaded rows; a refresh the controller asked for starts from the newest page. */
  background: boolean
  /** How many rows a background refresh shows from the top: the loaded count. The row read past them is not added. */
  shown: number
}

export interface ListingView {
  recordings: ServerRecordingSummary[]
  /** Rows shown but not confirmed by a read. "Load older sessions" does not count them, so it never skips a row. */
  unverified: ReadonlySet<string>
  hasMore: boolean
}

/**
 * Applies a list read to the rows shown.
 *
 * Inside the range the read covered, the server's rows are the truth: a shown row missing there was deleted, unless a
 * shifted page boundary may have hidden it. Outside it, shown rows stay as they were. A background refresh reads one
 * row past the loaded ones only to learn whether older sessions exist; that row is not added.
 */
export function mergeListing(before: readonly ServerRecordingSummary[], view: Pick<ListingView, "unverified" | "hasMore">, read: ListingRead, deleted: (id: string) => boolean): ListingView {
  const fresh = new Map<string, ServerRecordingSummary>()
  for (const recording of read.listed) fresh.set(recording.id, recording)
  const sorted = [...fresh.values()].sort(serverOrder)
  // A read from the top covers everything above its lowest row; a read at an offset only from its first row down.
  const top = read.offset ? sorted[0] : undefined
  const lowest = sorted[sorted.length - 1]
  const known = !read.offset || top !== undefined
  // The server orders by start time in microseconds, the list carries milliseconds: a row in the same millisecond as
  // a boundary row may sit on either side of it, so only rows strictly inside count as covered.
  const covers = (recording: ServerRecordingSummary) => known
    && (!top || recording.startedAt < top.startedAt)
    && (read.exhausted || (lowest !== undefined && recording.startedAt > lowest.startedAt))
  const hiddenByShift = (recording: ServerRecordingSummary) => read.gaps.some(([above, below]) => serverOrder(above, recording) < 0 && serverOrder(recording, below) < 0)

  const kept: ServerRecordingSummary[] = []
  const unverified = new Set<string>()
  // A refresh the controller asked for starts over from the newest page.
  const restart = !read.offset && !read.background
  for (const recording of before) {
    if (fresh.has(recording.id) || deleted(recording.id)) continue
    if (covers(recording)) {
      if (!hiddenByShift(recording)) continue
    } else if (restart) {
      continue
    }
    kept.push(recording)
    // A refresh confirms nothing outside what it read; a page further down leaves rows outside it as they were.
    if (!read.offset || view.unverified.has(recording.id) || covers(recording)) unverified.add(recording.id)
  }

  let shown = sorted
  if (read.background && !read.offset && !read.exhausted) {
    // Only the row read past the loaded ones is cut: it answers whether older sessions exist, and the list keeps its
    // length. A loaded row the new sessions above it pushed past that length stays.
    const loaded = new Set(before.map((recording) => recording.id))
    shown = sorted.filter((recording, index) => index < read.shown || loaded.has(recording.id))
  }
  return {
    recordings: [...shown, ...kept].sort(serverOrder),
    unverified: unverified.size ? unverified : none,
    // A capped refresh learned nothing about older sessions.
    hasMore: read.capped && !read.offset ? view.hasMore : !read.exhausted,
  }
}

const none: ReadonlySet<string> = new Set()
