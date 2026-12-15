import { useSyncExternalStore } from "react"
import type { RecorderStatus } from "./types"

/** What the UI knows about the recorder: native's latest status and the last command failure. Replaced, never mutated. */
export interface RecorderSnapshot {
  /** Latest native status. null until the first answer. The UI is a view of this; it never owns recording state. */
  status: RecorderStatus | null
  /** The last command failure, in words. */
  error: string | null
}

/**
 * External store for the recorder status. Native emits `recorder://status` at 5 Hz in every state except idle (also in
 * `completed` and `failed`), so the status must not live in `App`'s React state: the whole app would re-render five times a
 * second. Components subscribe through `useRecorderSelector` and re-render only when the value THEY select changes.
 */
export class RecorderStore {
  private snap: RecorderSnapshot = { status: null, error: null }
  private listeners = new Set<() => void>()

  getSnapshot = (): RecorderSnapshot => this.snap

  subscribe = (fn: () => void): (() => void) => {
    this.listeners.add(fn)
    return () => void this.listeners.delete(fn)
  }

  private set(next: RecorderSnapshot) {
    this.snap = next
    this.listeners.forEach((l) => l())
  }

  setStatus(status: RecorderStatus | null) {
    this.set({ ...this.snap, status })
  }

  /** The initial snapshot read must never overwrite a status event that arrived while it was in flight. */
  setStatusIfEmpty(status: RecorderStatus) {
    if (this.snap.status === null) this.setStatus(status)
  }

  setError(error: string | null) {
    if (error === this.snap.error) return
    this.set({ ...this.snap, error })
  }

  reset() {
    if (this.snap.status === null && this.snap.error === null) return
    this.set({ status: null, error: null })
  }
}

/**
 * Subscribe to a derived value. `select` must return a primitive or an object that keeps its identity while the data it
 * reads is unchanged (the status object itself qualifies): the component re-renders only when that value changes.
 */
export function useRecorderSelector<T>(store: RecorderStore, select: (s: RecorderSnapshot) => T): T {
  return useSyncExternalStore(store.subscribe, () => select(store.getSnapshot()))
}

const NEVER = () => () => {}

/** The full status (changes at 5 Hz while a session is active). Pass `enabled=false` to not subscribe at all. */
export function useRecorderStatus(store: RecorderStore, enabled = true): RecorderStatus | null {
  return useSyncExternalStore(enabled ? store.subscribe : NEVER, () => (enabled ? store.getSnapshot().status : null))
}

/** True while native is capturing or finishing a capture: the window must keep showing the recording indicator. */
export function isRecordingState(state: RecorderStatus["state"] | undefined): boolean {
  return state === "recording" || state === "degraded" || state === "finalizing"
}

/** The status while a capture is running or being finished, otherwise null (a stable value: no re-render at 5 Hz afterwards). */
export const selectActiveStatus = (s: RecorderSnapshot): RecorderStatus | null => (isRecordingState(s.status?.state) ? s.status : null)
export const selectIsRecording = (s: RecorderSnapshot): boolean => isRecordingState(s.status?.state)
export const selectState = (s: RecorderSnapshot): RecorderStatus["state"] | undefined => s.status?.state
export const selectError = (s: RecorderSnapshot): string | null => s.error
