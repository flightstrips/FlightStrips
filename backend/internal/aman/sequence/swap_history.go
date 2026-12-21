package sequence

import (
	"cmp"
	"reflect"
	"slices"
	"sync"

	"FlightStrips/internal/aman"
)

// SwapHistory retains only the order needed to interpret recent V1 swaps.
// The bound is shared across sessions so departed sessions cannot leak memory.
// A restart, eviction or publication on another server fails closed.
type SwapHistory struct {
	mu     sync.Mutex
	recent [128]swapSnapshot
	next   int
}

type swapSnapshot struct {
	airport  string
	session  int32
	revision aman.SequenceRevision
	groups   map[aman.RunwayGroupID][]swapPosition
}

type swapPosition struct {
	callsign            aman.Callsign
	sequence            int
	family, holding     string
	freeze              aman.FreezeReason
	state               aman.FlightState
	origin, destination string
	manualOrder         int
	manualPosition      *aman.ManualSequencePosition
	releaseOrder        aman.HoldingStackReleaseOrder
	reservation         aman.HoldingReleaseReservation
}

// Remember records the committed positions behind both login and broadcast
// snapshots. Reprojecting the same revision does not displace older revisions.
func (h *SwapHistory) Remember(state aman.AirportState) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range h.recent {
		s := &h.recent[i]
		if s.airport == state.Airport && s.session == state.SessionID && s.revision == state.Revision {
			return
		}
	}
	h.recent[h.next] = snapshotForSwap(state)
	h.next = (h.next + 1) % len(h.recent)
}

func snapshotForSwap(state aman.AirportState) swapSnapshot {
	snapshot := swapSnapshot{state.Airport, state.SessionID, state.Revision, make(map[aman.RunwayGroupID][]swapPosition)}
	groups := make(map[aman.RunwayGroupID][]*aman.AMANFlight)
	for i := range state.Flights {
		f := &state.Flights[i]
		if f.Slot == nil || !f.SequenceDisposition.Participates() || f.SelectedRunwayGroup == nil || *f.SelectedRunwayGroup != f.Slot.RunwayGroupID {
			continue
		}
		group := f.Slot.RunwayGroupID
		groups[group] = append(groups[group], f)
	}
	for group, flights := range groups {
		slices.SortFunc(flights, func(a, b *aman.AMANFlight) int { return cmp.Compare(a.Slot.Sequence, b.Slot.Sequence) })
		positions := make([]swapPosition, len(flights))
		for i, f := range flights {
			// Policy orders by time with sequence as the tie-breaker.
			// Never infer intent from contradictory or ambiguous positions.
			if i > 0 && (flights[i-1].Slot.Sequence == f.Slot.Sequence || flights[i-1].Slot.Time.After(f.Slot.Time)) {
				positions = nil
				break
			}
			positions[i] = positionForSwap(f)
		}
		snapshot.groups[group] = positions
	}
	return snapshot
}

func positionForSwap(f *aman.AMANFlight) swapPosition {
	p := swapPosition{callsign: f.Callsign, sequence: f.Slot.Sequence, freeze: f.FreezeReason, state: f.State}
	if f.SelectedSTARFamily != nil {
		p.family = *f.SelectedSTARFamily
	}
	if f.SelectedHolding != nil {
		p.holding = *f.SelectedHolding
	}
	if f.LatestObservation != nil {
		p.origin, p.destination = f.LatestObservation.Origin, f.LatestObservation.Destination
	}
	// A new controller instruction can preserve the displayed order and
	// still be superseded by the swap. Keep detached values for comparison.
	if f.ManualOrder != nil {
		p.manualOrder = *f.ManualOrder
	}
	if f.ManualPosition != nil {
		pos := *f.ManualPosition
		pos.HoldingPeers = slices.Clone(pos.HoldingPeers)
		p.manualPosition = &pos
	}
	if f.HoldingStackReleaseOrder != nil {
		p.releaseOrder = *f.HoldingStackReleaseOrder
	}
	if f.HoldingReleaseReservation != nil {
		p.reservation = *f.HoldingReleaseReservation
	}
	return p
}

// A swap specifies two positions, not fixed landing times. Recheck timing,
// spacing and release feasibility in policy, but never silently cross a
// different set of arrivals, reverse a competing swap or switch streams.
func (h *SwapHistory) matches(state aman.AirportState, command aman.SwapFlightsCommand) bool {
	if h == nil || command.Metadata.ExpectedRevision >= state.Revision {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range h.recent {
		old := &h.recent[i]
		if old.airport != state.Airport || old.session != state.SessionID || old.revision != command.Metadata.ExpectedRevision {
			continue
		}
		for group, positions := range old.groups {
			first := slices.IndexFunc(positions, func(p swapPosition) bool { return p.callsign == command.Callsign })
			second := slices.IndexFunc(positions, func(p swapPosition) bool { return p.callsign == command.OtherCallsign })
			if first < 0 || second < 0 {
				continue
			}
			a, b := positions[first], positions[second]
			if a.family == "" || a.family != b.family || !swapFreezeAllowed(a.freeze) || !swapFreezeAllowed(b.freeze) {
				return false
			}
			start, end := min(first, second), max(first, second)+1
			current := snapshotForSwap(state).groups[group]
			return len(current) >= end && reflect.DeepEqual(positions[start:end], current[start:end])
		}
	}
	return false
}
