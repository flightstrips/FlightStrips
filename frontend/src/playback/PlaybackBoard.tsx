import { Component, useSyncExternalStore, type ReactNode } from 'react';
import { useStore } from 'zustand';
import AppRouter from '@/routes/AppRouter';
import { WebSocketStoreContext } from '@/store/store-context';
import { BoardReplay, EKCH_PLAYBACK_LAYOUTS, type PlaybackStore } from './replay';
import { ReadOnlyBoard } from './ReadOnlyBoard';

function utc(time: number): string {
  const seconds = ((Math.floor(time) % 86400) + 86400) % 86400;
  return `${String(Math.floor(seconds / 3600)).padStart(2, '0')}:${String(Math.floor(seconds / 60) % 60).padStart(2, '0')}:${String(seconds % 60).padStart(2, '0')}Z`;
}

// A seek or snapshot change can replace the store. A failed board retries
// with the new store, while a healthy board is never remounted, so normal
// playback across recorded snapshots keeps its scroll position.
export class BoardBoundary extends Component<{children: ReactNode; store: object}, {failed: boolean; store: object}> {
  state = {failed: false, store: this.props.store};
  static getDerivedStateFromError() { return {failed: true}; }
  static getDerivedStateFromProps(props: {store: object}, state: {failed: boolean; store: object}) {
    return props.store === state.store ? null : {failed: false, store: props.store};
  }
  render() {
    return this.state.failed
      ? <p className="playback-empty" role="alert">This recorded board cannot be displayed by this frontend version. Choose another recorded airport or seek to a full snapshot.</p>
      : this.props.children;
  }
}

function RecordedBoard({store, replay}: {store: PlaybackStore; replay: BoardReplay}) {
  const definition = useStore(store, state => state.boardDefinition);
  const layout = useStore(store, state => state.displayedLayout);
  const runway = useStore(store, state => state.runwaySetup);
  const supported = definition?.view === 'radis' || (definition?.view === 'ekch'
    && (EKCH_PLAYBACK_LAYOUTS as readonly string[]).includes(layout));
  return <>
    <div className="playback-details">
      {definition?.view === 'ekch' && <label>Board view
        <select value={layout} onChange={event => replay.selectLayout(event.target.value)}>
          {!layout && <option value="">Choose a recorded board view</option>}
          {EKCH_PLAYBACK_LAYOUTS.map(value => <option key={value} value={value}>{value}</option>)}
        </select>
      </label>}
      <span>Departure runway <b>{runway.departure.join(' / ') || '—'}</b></span>
      <span>Arrival runway <b>{runway.arrival.join(' / ') || '—'}</b></span>
    </div>
    {supported ? <WebSocketStoreContext.Provider value={store}>
      <ReadOnlyBoard>
        <AppRouter />
      </ReadOnlyBoard>
    </WebSocketStoreContext.Provider>
      : <p className="playback-empty" role="status">{definition?.view === 'ekch'
        ? 'Choose a board view to display the recorded strips.'
        : 'The airport view in this recording is not supported by this frontend version.'}</p>}
  </>;
}

export function PlaybackBoard({replay}: {replay: BoardReplay}) {
  const view = useSyncExternalStore(replay.subscribe, replay.getSnapshot);
  return <main className="playback-shell">
    <header className="playback-toolbar">
      <strong>Historical strip board</strong>
      {view.airports.length > 0 && <label>Recorded airport
        <select value={view.selectedAirport ?? ''} onChange={event => replay.selectAirport(Number(event.target.value))}>
          {view.airports.map(airport => <option key={airport.sessionId} value={airport.sessionId}>{airport.airport} · Session {airport.sessionId}</option>)}
        </select>
      </label>}
      <span className="playback-mode">Read only</span>
      {view.sessionId && <time className="playback-time" aria-label="Recorded UTC time">{utc(view.time)}</time>}
    </header>
    {view.status === 'ready' && !view.hasCalendarDate && <p className="playback-notice" role="note">
      This recording has no calendar date. UTC strip times are replayed; dated tactical timers are unavailable.
    </p>}
    {view.status === 'ready' && view.store
      ? <BoardBoundary store={view.store} key={`${view.sessionId}:${view.selectedAirport}:${view.store.getState().boardDefinition?.definition_revision}:${view.status}`}>
        <RecordedBoard store={view.store} replay={replay}/>
      </BoardBoundary>
      : <div className="playback-empty" role="status"><p>{view.message}</p></div>}
  </main>;
}
