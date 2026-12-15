package recordings

import (
	fe "FlightStrips/pkg/events/frontend"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

type SnapshotRequest struct {
	SessionID                            int32
	Position, Airport, Callsign, UserCID string
}
type SnapshotProvider func(context.Context, SnapshotRequest) (fe.InitialEvent, []fe.OutgoingMessage, error)

// SetSnapshotProvider is called once at assembly, before publishers/API start.
func (s *Store) SetSnapshotProvider(provider SnapshotProvider) { s.snapshotProvider = provider }

func (s *Store) sessionLock(session int32) *sync.Mutex {
	lock, _ := s.sessionLocks.LoadOrStore(session, &sync.Mutex{})
	return lock.(*sync.Mutex)
}

func (s *Store) memberships(ctx context.Context, owner, callsign string, session int32) ([]SnapshotRequest, error) {
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT c.session,c.position,s.airport,c.callsign,c.cid
		FROM controllers c JOIN sessions s ON s.id=c.session
		WHERE s.name='LIVE' AND NOT c.observer AND c.cid IS NOT NULL AND c.cid<>''
		AND c.last_seen_euroscope > now()-interval '2 minutes'
		AND ($1='' OR c.cid=$1) AND ($2='' OR c.callsign=$2) AND ($3::integer=0 OR c.session=$3)
		ORDER BY c.session,c.cid,c.callsign,c.position`, owner, callsign, session)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var requests []SnapshotRequest
	for rows.Next() {
		var r SnapshotRequest
		if err = rows.Scan(&r.SessionID, &r.Position, &r.Airport, &r.Callsign, &r.UserCID); err != nil {
			return nil, err
		}
		requests = append(requests, r)
	}
	return requests, rows.Err()
}

func (s *Store) captureBoard(ctx context.Context, r SnapshotRequest) (Event, error) {
	if s.snapshotProvider == nil {
		return Event{}, fmt.Errorf("recording snapshot provider unavailable for session %d", r.SessionID)
	}
	state, auxiliary, err := s.snapshotProvider(ctx, r)
	if err != nil {
		return Event{}, fmt.Errorf("capture recording board %d: %w", r.SessionID, err)
	}
	if state.Definition == nil {
		return Event{}, fmt.Errorf("recording board %d has no historical definition", r.SessionID)
	}
	state.SessionID = r.SessionID
	state.ReadOnly = true
	state.Observer = true
	state.OwnPluginReady = false
	state.PositionAvailable = false
	state.LocalIP = ""
	state.Messages = nil
	if state.Contsollers == nil {
		state.Contsollers = []fe.Controller{}
	}
	if state.Strips == nil {
		state.Strips = []fe.Strip{}
	}
	if state.TacticalStrips == nil {
		state.TacticalStrips = []fe.TacticalStripPayload{}
	}
	if state.Coordinations == nil {
		state.Coordinations = []fe.SyncCoordination{}
	}
	if state.RunwaySetup.Departure == nil {
		state.RunwaySetup.Departure = []string{}
	}
	if state.RunwaySetup.Arrival == nil {
		state.RunwaySetup.Arrival = []string{}
	}
	state.AircraftSelection = nil
	state.Capabilities = fe.FrontendCapabilities{}
	definition := *state.Definition
	definition.Actions = []string{}
	state.Definition = &definition
	raw, err := state.Marshal()
	if err != nil {
		return Event{}, err
	}
	var sanitized map[string]any
	if err = json.Unmarshal(raw, &sanitized); err != nil {
		return Event{}, err
	}
	sanitizeOperational(sanitized)
	payload := map[string]any{"type": "board_snapshot", "description": r.Airport + " recorded board state", "sessionId": r.SessionID, "state": sanitized, "atis": nil, "aman": nil, "amanCoordination": nil}
	for _, message := range auxiliary {
		key := ""
		switch message.GetType() {
		case fe.AtisUpdate:
			key = "atis"
		case fe.AMANStateType:
			key = "aman"
		case fe.AMANCoordinationStateType:
			key = "amanCoordination"
		default:
			continue
		}
		raw, err := message.Marshal()
		if err != nil {
			return Event{}, err
		}
		var value map[string]any
		if err = json.Unmarshal(raw, &value); err != nil {
			return Event{}, err
		}
		sanitizeOperational(value)
		payload[key] = value
	}
	data, err := json.Marshal(payload)
	// This is capture time, never the beginning of previously buffered radar.
	return Event{Time: time.Now().UnixMilli(), Type: "activity", Data: data}, err
}

func (s *Store) captureBoards(ctx context.Context, owner, callsign string, session int32) ([]Event, error) {
	requests, err := s.memberships(ctx, owner, callsign, session)
	if err != nil {
		return nil, err
	}
	var result []Event
	for _, r := range requests {
		lock := s.sessionLock(r.SessionID)
		lock.Lock()
		event, err := s.captureBoard(ctx, r)
		lock.Unlock()
		if err != nil {
			return nil, err
		}
		result = append(result, event)
	}
	return result, nil
}

// RecordBoardAdmission also covers membership/position changes when no browser
// is connected. Like the public journal it precedes the plugin's first batch.
func (s *Store) RecordBoardAdmission(ctx context.Context, session int32, owner string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	lock := s.sessionLock(session)
	lock.Lock()
	defer lock.Unlock()
	return s.recordBoardSnapshots(ctx, session, owner, "")
}

// The caller holds the session lock, so accepted publications follow snapshots
// in timestamp/insert order without holding a recording transaction while Build
// reads from the ordinary repository pool.
func (s *Store) recordBoardSnapshots(ctx context.Context, session int32, owner, callsign string) error {
	requests, err := s.memberships(ctx, owner, callsign, session)
	if err != nil {
		return err
	}
	for _, r := range requests {
		event, err := s.captureBoard(ctx, r)
		if err != nil {
			return err
		}
		if _, err = s.pool.Exec(ctx, `INSERT INTO controller_activity_journal(owner_cid,controller_callsign,happened_at,data) VALUES($1,$2,$3,$4)`, r.UserCID, r.Callsign, event.Time, event.Data); err != nil {
			return err
		}
	}
	return nil
}

// RecordPeriodicSnapshots gives every live controller with a plugin recording
// in progress a fresh board snapshot. Replay rebuilds a backward seek from the
// nearest earlier snapshot, so this bounds how much history it re-applies in a
// quiet session that otherwise has only its opening snapshot.
func (s *Store) RecordPeriodicSnapshots(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT owner_cid,controller_callsign FROM controller_recordings
        WHERE source='plugin' AND ended_at IS NULL AND NOT interrupted AND updated_at > now()-interval '2 minutes'`)
	if err != nil {
		return err
	}
	recording := map[[2]string]bool{}
	for rows.Next() {
		var key [2]string
		if err = rows.Scan(&key[0], &key[1]); err != nil {
			rows.Close()
			return err
		}
		recording[key] = true
	}
	rows.Close()
	if err = rows.Err(); err != nil || len(recording) == 0 {
		return err
	}
	requests, err := s.memberships(ctx, "", "", 0)
	if err != nil {
		return err
	}
	var failures []error
	for _, r := range requests {
		if !recording[[2]string{r.UserCID, r.Callsign}] {
			continue
		}
		if err = s.recordBoardSnapshot(ctx, r); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func (s *Store) recordBoardSnapshot(ctx context.Context, r SnapshotRequest) error {
	lock := s.sessionLock(r.SessionID)
	lock.Lock()
	defer lock.Unlock()
	event, err := s.captureBoard(ctx, r)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `INSERT INTO controller_activity_journal(owner_cid,controller_callsign,happened_at,data) VALUES($1,$2,$3,$4)`, r.UserCID, r.Callsign, event.Time, event.Data)
	return err
}
