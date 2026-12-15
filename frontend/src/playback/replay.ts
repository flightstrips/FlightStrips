import { EventType, type FrontendAtisUpdateEvent, type FrontendInitialEvent } from '@/api/models';
import type { WebSocketClient } from '@/api/websocket';
import { createWebSocketStore, type WebSocketState } from '@/store/store';
import { PlaybackClock } from './clock';
import { PassiveEventSource } from './passive-source';

export interface RecordingActivity {
  time: number;
  type: string;
  callsign?: string;
  data: Record<string, unknown>;
}
export interface PlaybackLoad {
  type: 'flightstrips-playback/load';
  sessionId: string;
  startTime: number;
  endTime: number;
  events: RecordingActivity[];
}
/** More of a recording still being written: events after the ones already loaded, and the new end of the timeline. */
export interface PlaybackAppend {
  type: 'flightstrips-playback/append';
  sessionId: string;
  endTime: number;
  events: RecordingActivity[];
}
export interface RecordedAirport { sessionId: number; airport: string }
export type PlaybackStore = ReturnType<typeof createWebSocketStore>;
export interface ReplayView {
  sessionId: string | null;
  time: number;
  airports: RecordedAirport[];
  selectedAirport: number | null;
  store: PlaybackStore | null;
  status: 'empty' | 'missing' | 'ready' | 'disconnected' | 'invalid';
  message: string;
  hasCalendarDate: boolean;
  revision: number;
}
type ReplayEvent = { time: number; kind: string; sessionId: number; state: Record<string, unknown> | null; snapshot: FrontendInitialEvent | null; atis?: FrontendAtisUpdateEvent | null; aman?: Record<string, unknown> | null; amanCoordination?: Record<string, unknown> | null };

/** Store data after replaying events up to `index` from the snapshot at `snapshotIndex`. */
interface Checkpoint { index: number; data: Partial<WebSocketState> }
interface CheckpointSegment { interval: number; checkpoints: Checkpoint[] }
// A backward seek rebuilds from the nearest checkpoint instead of the snapshot.
// Checkpoints sit every `interval` events after a snapshot; when a segment holds
// too many, every other one is dropped and the interval doubles, so long
// single-snapshot recordings keep evenly spaced checkpoints. Memory is bounded by
// MAX_CHECKPOINT_SEGMENTS × MAX_CHECKPOINTS_PER_SEGMENT (8 × 32) full copies of the
// board data; the least recently used stretch is evicted first.
export const CHECKPOINT_INTERVAL = 250;
export const MAX_CHECKPOINTS_PER_SEGMENT = 32;
const MAX_CHECKPOINT_SEGMENTS = 8;
// Store fields that are not board data and cannot be cloned.
const transientStoreKeys = new Set(['vacsClient']);

function storeData(store: PlaybackStore): Partial<WebSocketState> {
  const data: Record<string, unknown> = {};
  for (const [key, value] of Object.entries(store.getState())) {
    if (typeof value !== 'function' && !transientStoreKeys.has(key)) data[key] = value;
  }
  return structuredClone(data) as Partial<WebSocketState>;
}

export const EKCH_PLAYBACK_LAYOUTS = ['CLX', 'AAAD', 'AA', 'AD', 'SEQPLN', 'GEGW', 'TWTE', 'TWRGND', 'EST', 'AMAN'] as const;
const acceptedKinds = new Set<string>([
  EventType.FrontendMasterInfo, EventType.FrontendStripUpdate,
  EventType.FrontendControllerOnline, EventType.FrontendControllerUpdate, EventType.FrontendControllerOffline,
  EventType.FrontendAssignedSquawk, EventType.FrontendSquawk, EventType.FrontendRequestedAltitude,
  EventType.FrontendClearedAltitude, EventType.FrontendBay, EventType.FrontendBulkBay,
  EventType.FrontendDisconnect, EventType.FrontendAircraftDisconnect, EventType.FrontendStand,
  EventType.FrontendSetHeading, EventType.FrontendCommunicationType, EventType.FrontendOwnersUpdate,
  EventType.FrontendLayoutUpdate, EventType.FrontendBroadcast, EventType.FrontendCdmData,
  EventType.FrontendCdmDataBatch, EventType.FrontendCdmWait, EventType.FrontendCdmDeicePlatformUpdate,
  EventType.FrontendReleasePoint, EventType.FrontendMarked, EventType.FrontendPdcStateChange,
  EventType.FrontendCoordinationTransferBroadcast, EventType.FrontendCoordinationAssumeBroadcast,
  EventType.FrontendCoordinationRejectBroadcast, EventType.FrontendCoordinationFreeBroadcast,
  EventType.FrontendCoordinationTagRequestBroadcast, EventType.FrontendRunWayConfiguration,
  EventType.FrontendTacticalStripCreated, EventType.FrontendTacticalStripUpdated,
  EventType.FrontendTacticalStripMoved, EventType.FrontendTacticalStripDeleted,
  EventType.FrontendMessageReceived, EventType.FrontendAtisUpdate, EventType.FrontendAvailableSids,
  EventType.FrontendStandStatusSnapshot, EventType.FrontendStandAssignmentUpdate,
  EventType.FrontendStandAssignmentRemoved, EventType.FrontendStandBlockUpdate,
  EventType.FrontendAMANState, EventType.FrontendAMANCoordinationState, EventType.FrontendInboundDepartures,
]);

export function record(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

/** Valid recorded activity in time order; ECMAScript's stable sort preserves source order for tied timestamps. */
function activities(events: RecordingActivity[]): RecordingActivity[] {
  return [...events].filter(event => record(event) && Number.isFinite(event.time)
    && event.type === 'activity' && record(event.data)).sort((a, b) => a.time - b.time);
}
const sessionNumber = (value: unknown): value is number => typeof value === 'number' && Number.isSafeInteger(value) && value >= 0;

function recordedAtis(value: unknown): FrontendAtisUpdateEvent | null {
  if (!record(value) || typeof value.metar !== 'string' || typeof value.arr_atis_code !== 'string' || typeof value.dep_atis_code !== 'string') return null;
  return {type: EventType.FrontendAtisUpdate, metar: value.metar, arr_atis_code: value.arr_atis_code, dep_atis_code: value.dep_atis_code};
}

function snapshotAtis(stream: ReplayEvent[], index: number, airport: string): FrontendAtisUpdateEvent | null {
  // Older snapshots omitted weather. Restore the last recorded replacement in
  // this airport's stream, respecting explicit empty weather in newer snapshots.
  for (let i = index; i >= 0; i--) {
    const event = stream[i];
    if (event.kind === 'board_snapshot' && event.atis !== undefined) return event.atis;
    if (event.kind === EventType.FrontendAtisUpdate && event.state
      && (event.state.airport === undefined || event.state.airport === airport)) return recordedAtis(event.state);
  }
  return null;
}

function snapshotAuxiliary(stream: ReplayEvent[], index: number, key: 'aman' | 'amanCoordination', kind: EventType, airport: string): Record<string, unknown> | null {
  for (let i = index; i >= 0; i--) {
    const event = stream[i];
    if (event.kind === 'board_snapshot' && event[key] !== undefined) return event[key] ?? null;
    if (event.kind === kind && event.state
      && (!record(event.state.data) || event.state.data.airport === undefined || event.state.data.airport === airport)) return event.state;
  }
  return null;
}

function fullSnapshot(value: unknown, sessionId: number): value is FrontendInitialEvent & Record<string, unknown> {
  if (!record(value) || value.type !== EventType.FrontendInitial || !record(value.definition)
    || !record(value.definition.capabilities) || typeof value.definition.definition_revision !== 'string'
    || typeof value.definition.view !== 'string' || !Array.isArray(value.definition.actions)
    || typeof value.airport !== 'string' || !value.airport || typeof value.layout !== 'string'
    || !record(value.me) || typeof value.me.position !== 'string' || typeof value.me.identifier !== 'string'
    || typeof value.callsign !== 'string' || !Array.isArray(value.controllers) || !Array.isArray(value.strips)
    || !Array.isArray(value.tactical_strips) || !Array.isArray(value.coordinations)
    || !record(value.runway_setup) || !Array.isArray(value.runway_setup.departure) || !Array.isArray(value.runway_setup.arrival)) return false;
  if (value.session_id !== undefined && value.session_id !== sessionId) return false;
  return !record(value.board) || (value.board.session_id === sessionId && value.board.airport === value.airport);
}

function passiveSnapshot(snapshot: FrontendInitialEvent, sessionId: number, dated: boolean): FrontendInitialEvent {
  const state = structuredClone(snapshot);
  state.session_id = sessionId;
  state.read_only = true;
  state.observer = true;
  state.own_plugin_ready = false;
  state.local_ip = '';
  state.capabilities = { aman_fmp: false };
  // An ISO timer has no meaningful age without the recording's calendar date.
  if (!dated) state.tactical_strips = state.tactical_strips.map(strip => ({...strip, timer_start: null}));
  return state;
}

function lockActions(store: PlaybackStore): void {
  const blocked = Object.fromEntries(Object.entries(store.getState())
    .filter(([, value]) => typeof value === 'function').map(([key]) => [key, () => false]));
  // Preserve the recorded definition for rendering; deny all board intents,
  // including local optimistic changes that do not send a transport command.
  store.setState({ ...blocked, readOnly: true, observer: true, ownPluginReady: false,
    amanFMPAuthority: false, amanForcedFMP: null, localIp: '', amanSelectedView: 'ALL' });
  const vacs = store.getState().vacsClient;
  vacs.start = () => {};
}

/** Latest-snapshot replay. Backward seeks discard the later store and rebuild
 * from the nearest checkpoint at or before the target time. */
export class BoardReplay {
  private streams = new Map<number, ReplayEvent[]>();
  // Keyed by `${airport}:${snapshotIndex}`; Map order doubles as LRU order.
  private segments = new Map<string, CheckpointSegment>();
  private listeners = new Set<() => void>();
  private source: PassiveEventSource | null = null;
  private emptyStoreState: WebSocketState | null = null;
  private cursor = -1;
  private snapshotIndex = -1;
  private startTime = 0;
  private endTime = 0;
  private layout: string | null = null;
  private view: ReplayView = { sessionId: null, time: 0, airports: [], selectedAirport: null,
    store: null, status: 'empty', message: 'Load a recording in FlightStrips playback to view its strip board.',
    hasCalendarDate: false, revision: 0 };

  constructor(readonly clock = new PlaybackClock()) {}
  getSnapshot = (): ReplayView => this.view;
  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  };
  private publish(patch: Partial<ReplayView>): void {
    this.view = {...this.view, ...patch};
    for (const listener of this.listeners) listener();
  }
  private dropStore(): void {
    const store = this.view.store;
    if (store) {
      store.dispose();
      // Consumers holding an old store reference cannot keep private strips or
      // messages after a clear, airport switch or backward seek.
      if (this.emptyStoreState) store.setState(this.emptyStoreState, true);
    }
    this.source?.clear();
    this.source = null;
    this.emptyStoreState = null;
    this.cursor = -1;
    this.snapshotIndex = -1;
  }
  private segment(snapshotIndex: number, create: boolean): CheckpointSegment | undefined {
    const key = `${this.view.selectedAirport}:${snapshotIndex}`;
    let segment = this.segments.get(key);
    if (segment) this.segments.delete(key);
    else if (create) segment = {interval: CHECKPOINT_INTERVAL, checkpoints: []};
    if (!segment) return undefined;
    this.segments.set(key, segment);
    for (const oldest of this.segments.keys()) {
      if (this.segments.size <= MAX_CHECKPOINT_SEGMENTS) break;
      this.segments.delete(oldest);
    }
    return segment;
  }
  private checkpointAt(snapshotIndex: number, end: number): Checkpoint | null {
    const checkpoints = this.segment(snapshotIndex, false)?.checkpoints ?? [];
    let best: Checkpoint | null = null;
    for (const checkpoint of checkpoints) if (checkpoint.index <= end) best = checkpoint;
    return best;
  }
  private capture(store: PlaybackStore, index: number): void {
    const segment = this.segment(this.snapshotIndex, true)!;
    const offset = index - this.snapshotIndex;
    if (offset % segment.interval !== 0 || segment.checkpoints.some(checkpoint => checkpoint.index === index)) return;
    segment.checkpoints.push({index, data: storeData(store)});
    segment.checkpoints.sort((a, b) => a.index - b.index);
    if (segment.checkpoints.length > MAX_CHECKPOINTS_PER_SEGMENT) {
      segment.interval *= 2;
      segment.checkpoints = segment.checkpoints.filter(checkpoint => (checkpoint.index - this.snapshotIndex) % segment.interval === 0);
    }
  }
  private apply(event: ReplayEvent, store: PlaybackStore): void {
    if (!event.state || !acceptedKinds.has(event.kind)) return;
    if (typeof event.state.airport === 'string' && event.state.airport !== store.getState().airport) return;
    this.clock.setTime(event.time);
    const payload: Record<string, unknown> = structuredClone({...event.state, type: event.kind});
    if (event.kind === EventType.FrontendDisconnect) Object.assign(payload, {read_only: true});
    if (!this.clock.hasCalendarDate && record(payload.strip) && 'timer_start' in payload.strip) payload.strip.timer_start = null;
    this.source!.emit(event.kind as EventType, payload);
  }
  clear(): void {
    this.dropStore();
    this.segments.clear();
    this.streams.clear();
    this.layout = null;
    this.startTime = this.endTime = 0;
    this.clock.clear();
    this.publish({sessionId: null, time: 0, airports: [], selectedAirport: null, store: null,
      status: 'empty', message: 'Load a recording in FlightStrips playback to view its strip board.',
      hasCalendarDate: false, revision: this.view.revision + 1});
  }
  /** Converts one recorded activity into its airport's replay event, noting airports and the calendar date. */
  private convert(event: RecordingActivity, airports: Map<number, RecordedAirport>, offset: {value: number | null}): ReplayEvent | null {
    const {data} = event;
    const legacy = data.type === 'session_snapshot' && record(data.session) ? data.session : null;
    const sessionId = data.sessionId ?? legacy?.id;
    if (!sessionNumber(sessionId) || typeof data.type !== 'string') return null;
    const state = record(data.state) ? data.state : null;
    if (state?.session_id !== undefined && state.session_id !== sessionId) return null;
    if (record(state?.board) && state.board.session_id !== sessionId) return null;
    const snapshot = data.type === 'board_snapshot' && fullSnapshot(state, sessionId) ? structuredClone(state) : null;
    // A snapshot is restored from `snapshot` only; its raw state is never replayed.
    const airport = snapshot?.airport ?? (typeof legacy?.airport === 'string' ? legacy.airport : null);
    if (airport) airports.set(sessionId, {sessionId, airport});
    if (offset.value === null) {
      const recordedAt = typeof data.recordedAt === 'string' ? Date.parse(data.recordedAt) : data.recordedAt;
      if (typeof recordedAt === 'number' && Number.isFinite(recordedAt)) offset.value = recordedAt - event.time * 1000;
    }
    const atis = data.type === 'board_snapshot' && Object.hasOwn(data, 'atis') ? recordedAtis(data.atis) : undefined;
    const auxiliary = (key: 'aman' | 'amanCoordination') => data.type === 'board_snapshot' && Object.hasOwn(data, key)
      ? record(data[key]) ? structuredClone(data[key]) : null : undefined;
    // The public backend's accepted heading replacement uses "heading".
    const kind = data.type === 'heading' ? EventType.FrontendSetHeading : data.type;
    return {time: event.time, kind, sessionId, state: state && kind !== 'board_snapshot' ? structuredClone(state) : null, snapshot, atis,
      aman: auxiliary('aman'), amanCoordination: auxiliary('amanCoordination')};
  }
  load(load: PlaybackLoad): void {
    this.clear();
    this.startTime = load.startTime;
    this.endTime = load.endTime;
    const airports = new Map<number, RecordedAirport>();
    const offset = {value: null as number | null};
    // ECMAScript's stable sort preserves source order for tied timestamps.
    for (const event of activities(load.events)) {
      const entry = this.convert(event, airports, offset);
      if (!entry) continue;
      const stream = this.streams.get(entry.sessionId) ?? [];
      stream.push(entry);
      this.streams.set(entry.sessionId, stream);
    }
    this.clock.setOffset(offset.value);
    const choices = [...airports.values()];
    this.publish({sessionId: load.sessionId, airports: choices, selectedAirport: choices[0]?.sessionId ?? null,
      hasCalendarDate: this.clock.hasCalendarDate});
    this.seek(load.sessionId, load.startTime);
  }
  /** Adds what a recording in progress recorded since the last load or append, keeping the board where it is. */
  append(update: PlaybackAppend): void {
    if (update.sessionId !== this.view.sessionId) return;
    this.endTime = Math.max(this.endTime, update.endTime);
    const airports = new Map(this.view.airports.map(airport => [airport.sessionId, airport]));
    const offset = {value: this.clock.offset};
    let rewind = false;
    for (const event of activities(update.events)) {
      const entry = this.convert(event, airports, offset);
      if (!entry) continue;
      const stream = this.streams.get(entry.sessionId) ?? [];
      // Snapshots go before changes at the same instant, as in a full load, and after snapshots already there: the last
      // snapshot to arrive is the one a seek restores.
      let at = stream.length;
      while (at > 0 && (stream[at - 1].time > entry.time
        || (entry.kind === 'board_snapshot' && stream[at - 1].time === entry.time && stream[at - 1].kind !== 'board_snapshot'))) at--;
      if (at < stream.length) {
        // Activity recorded earlier arrived late: later indices shift, so this airport's checkpoints are stale, and a
        // board already past it is rebuilt.
        for (const key of [...this.segments.keys()]) if (key.startsWith(`${entry.sessionId}:`)) this.segments.delete(key);
        if (entry.sessionId === this.view.selectedAirport && at <= this.cursor) rewind = true;
      }
      stream.splice(at, 0, entry);
      this.streams.set(entry.sessionId, stream);
    }
    if (this.clock.offset === null && offset.value !== null) {
      // The calendar date arrived only now: strips already applied were built without it (no timers), so rebuild.
      this.clock.setOffset(offset.value);
      for (const key of [...this.segments.keys()]) this.segments.delete(key);
      rewind = true;
    }
    const choices = [...airports.values()];
    this.view = {...this.view, airports: choices, selectedAirport: this.view.selectedAirport ?? choices[0]?.sessionId ?? null,
      hasCalendarDate: this.clock.hasCalendarDate};
    if (rewind) {
      this.dropStore();
      this.view = {...this.view, store: null};
    }
    // Show what arrived at or before the current time.
    this.seek(update.sessionId, Math.max(this.startTime, Math.min(this.view.time, this.endTime)));
  }
  selectAirport(sessionId: number): void {
    if (!this.view.airports.some(airport => airport.sessionId === sessionId) || sessionId === this.view.selectedAirport) return;
    this.dropStore();
    // Checkpoints carry the displayed layout of their airport.
    this.segments.clear();
    this.layout = null;
    this.view = {...this.view, selectedAirport: sessionId, store: null};
    if (this.view.sessionId) this.seek(this.view.sessionId, this.view.time);
  }
  selectLayout(layout: string): void {
    if (!(EKCH_PLAYBACK_LAYOUTS as readonly string[]).includes(layout)) return;
    this.layout = layout;
    this.view.store?.setState({displayedLayout: layout, followRecommendedLayout: false});
    this.publish({revision: this.view.revision + 1});
  }
  seek(sessionId: string, time: number): boolean {
    if (sessionId !== this.view.sessionId || !Number.isFinite(time) || time < this.startTime || time > this.endTime) return false;
    const stream = this.streams.get(this.view.selectedAirport ?? -1) ?? [];
    let snapshotIndex = -1;
    let end = -1;
    for (let i = 0; i < stream.length && stream[i].time <= time; i++) {
      end = i;
      // Even an invalid newer snapshot is a boundary: showing a stale older
      // board would silently substitute for a missing historical state.
      if (stream[i].kind === 'board_snapshot') snapshotIndex = i;
    }
    if (snapshotIndex < 0 || !stream[snapshotIndex].snapshot) {
      this.dropStore();
      this.clock.setTime(time);
      this.clock.publish();
      this.publish({time, store: null, status: 'missing', revision: this.view.revision + 1,
        message: 'Strip history is unavailable at this time. A full recorded board snapshot, including its airport definition, is required. Legacy session snapshots and radar-only recordings cannot restore a strip board.'});
      return true;
    }
    try {
      let store = this.view.store;
      const checkpoint = this.checkpointAt(snapshotIndex, end);
      const rebuild = !store || time < this.view.time || snapshotIndex !== this.snapshotIndex;
      // A forward jump far past the current store also starts from a checkpoint.
      const jump = !rebuild && checkpoint !== null && checkpoint.index - this.cursor > CHECKPOINT_INTERVAL * 4;
      if (rebuild || jump) {
        this.dropStore();
        this.source = new PassiveEventSource();
        store = createWebSocketStore(this.source as unknown as WebSocketClient);
        lockActions(store);
        this.emptyStoreState = store.getState();
        this.view = {...this.view, store};
        this.clock.setTime(stream[snapshotIndex].time);
        this.source.emit(EventType.FrontendInitial, passiveSnapshot(stream[snapshotIndex].snapshot!, stream[snapshotIndex].sessionId, this.clock.hasCalendarDate));
        const atis = snapshotAtis(stream, snapshotIndex, store.getState().airport);
        if (atis) this.source.emit(EventType.FrontendAtisUpdate, atis);
        for (const [key, kind] of [['aman', EventType.FrontendAMANState], ['amanCoordination', EventType.FrontendAMANCoordinationState]] as const) {
          const value = snapshotAuxiliary(stream, snapshotIndex, key, kind, store.getState().airport);
          if (value) this.source.emit(kind, structuredClone({...value, type: kind}));
        }
        this.snapshotIndex = snapshotIndex;
        this.cursor = snapshotIndex;
        if (checkpoint) {
          // The snapshot above sets up the store's own lifecycle; the
          // checkpoint then replaces all board data with its replayed state.
          store.setState(structuredClone(checkpoint.data));
          this.clock.setTime(stream[checkpoint.index].time);
          this.cursor = checkpoint.index;
        }
        this.view = {...this.view, store};
      }
      if (!store) throw new Error('No playback store');
      for (let i = this.cursor + 1; i <= end; i++) {
        this.apply(stream[i], store);
        if ((i - this.snapshotIndex) % CHECKPOINT_INTERVAL === 0) this.capture(store, i);
      }
      this.cursor = end;
      lockActions(store);
      if (this.layout) store.setState({displayedLayout: this.layout, followRecommendedLayout: false});
      const disconnected = !store.getState().isInitialized;
      this.clock.setTime(time);
      this.clock.publish();
      this.publish({time, store, status: disconnected ? 'disconnected' : 'ready', revision: this.view.revision + 1,
        message: disconnected ? 'The recorded board disconnected. Seek to a recorded connected period to view strips.' : ''});
    } catch {
      this.dropStore();
      this.clock.setTime(time);
      this.clock.publish();
      this.publish({time, store: null, status: 'invalid', revision: this.view.revision + 1,
        message: 'This part of the recording contains an incomplete or unsupported board event. Seek to the next full recorded snapshot.'});
    }
    return true;
  }
}
