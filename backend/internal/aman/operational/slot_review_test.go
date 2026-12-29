package operational

import (
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
	"github.com/stretchr/testify/require"
)

func lateSlotFixture() (*Service, aman.AirportState, time.Time) {
	s, st, now := holdingPriorityExchangeFixture()
	group := st.RunwayGroups[0].ID
	makeFlight := func(id string, order, eta, slot int) aman.AMANFlight {
		at := now.Add(time.Duration(eta) * time.Minute)
		f := operationalFlight(id, group, "MONAK", "M", at)
		f.DataStatus = aman.DataFresh
		f.SelectedSTARFamily, f.SelectedFeederFix = stringPointer("MONAK"), stringPointer("FIX")
		f.Prediction.GeneratedAt, f.Prediction.InputObservedAt, f.Prediction.RawTETA = now, now, at
		f.Prediction.Basis, f.Prediction.TerminalDigest = aman.PredictionBasisFallback, "terminal"
		feeder := at.Add(-12 * time.Minute)
		f.Prediction.RouteFeederETA = &aman.FeederETAState{ETA: &feeder, Source: aman.FeederETASourceRoute}
		for i := 2; i >= 0; i-- {
			obs := now.Add(-time.Duration(i) * time.Minute)
			f.RawTETASamples = append(f.RawTETASamples, aman.RawTETASample{TETA: at, GeneratedAt: obs, ObservedAt: obs})
		}
		f.Slot = &aman.Slot{RunwayGroupID: group, Time: now.Add(time.Duration(slot) * time.Minute), Sequence: order, Revision: 7, Reason: "rate_wtc"}
		return f
	}
	st.Flights = []aman.AMANFlight{makeFlight("LATER", 1, 70, 70), makeFlight("EARLY", 2, 30, 73)}
	return s, st, now
}

func TestReviewLateSlotOnRoutineUpdateOnly(t *testing.T) {
	s, state, now := lateSlotFixture()
	command := cloneGapState(t, state)
	s.resequenceWithAcceptedReleases(&command, now, "")
	require.Nil(t, command.Flights[1].LastSlotReviewAt)
	require.Greater(t, command.Flights[1].Slot.Time.Sub(now), time.Hour)
	changes := s.resequenceWithOptions(&state, now, "", true)
	require.Contains(t, changes.Operations, sequence.Operation{Callsign: "EARLY", Kind: "slot_revalidation"})
	require.Equal(t, command.Flights[0].Slot.Time, state.Flights[0].Slot.Time)
	require.Equal(t, 2, state.Flights[0].Slot.Sequence)
	require.Equal(t, 1, state.Flights[1].Slot.Sequence)
	require.Equal(t, now.Add(30*time.Minute), state.Flights[1].Slot.Time)
	require.Equal(t, now, *state.Flights[1].LastSlotReviewAt)
	restart := cloneGapState(t, state)
	again := s.resequenceWithOptions(&restart, now, "", true)
	require.NotContains(t, again.Operations, sequence.Operation{Callsign: "EARLY", Kind: "slot_revalidation"})
	require.Equal(t, 1, restart.Flights[1].Slot.Sequence)
}

func TestLateSlotRequiresPositiveOrderEvidenceAndRespectsCommitments(t *testing.T) {
	for name, block := range map[string]func(*aman.AMANFlight){
		"no evidence":    func(f *aman.AMANFlight) { f.Prediction.RouteFeederETA = nil },
		"other terminal": func(f *aman.AMANFlight) { f.Prediction.TerminalDigest = "old" },
		"other fix":      func(f *aman.AMANFlight) { f.SelectedFeederFix = stringPointer("OTHER") },
		"holding ETA":    func(f *aman.AMANFlight) { f.Prediction.RouteFeederETA.Source = aman.FeederETASourceHolding },
		"manual freeze":  func(f *aman.AMANFlight) { f.FreezeReason = aman.FreezeManual; f.FrozenSlot = f.Slot },
		"stable":         func(f *aman.AMANFlight) { f.State = aman.StateStable },
		"unreliable":     func(f *aman.AMANFlight) { f.PredictionFilter = &aman.PredictionFilterState{Unreliable: true} },
	} {
		t.Run(name, func(t *testing.T) {
			s, state, now := lateSlotFixture()
			block(&state.Flights[0])
			// Start at the review boundary. Ordinary allocation may already
			// allow an inbound to land ahead of a fixed manual target.
			input := s.sequenceInput(state)
			result := sequence.Result{}
			for _, f := range state.Flights {
				result.Entries = append(result.Entries, sequence.CandidateEntry{Callsign: f.Callsign, RunwayGroupID: f.Slot.RunwayGroupID, Time: f.Slot.Time, Sequence: f.Slot.Sequence})
			}
			reviewLateSlots(&state, input, &result, nil, now)
			require.NotNil(t, state.Flights[1].LastSlotReviewAt)
			require.Empty(t, result.Operations)
			require.Empty(t, result.Movements)
			require.Equal(t, "EARLY", result.Entries[1].Callsign)
			require.Equal(t, 2, result.Entries[1].Sequence)
			require.Equal(t, state.Flights[1].Slot.Time, result.Entries[1].Time)
		})
	}
}

func TestRejectedSlotReviewCooldownSurvivesRestart(t *testing.T) {
	s, state, now := lateSlotFixture()
	state.Flights[0].Prediction.TerminalDigest = "other"
	s.resequenceWithOptions(&state, now, "", true)
	restart := cloneGapState(t, state)
	require.Equal(t, now, *restart.Flights[1].LastSlotReviewAt)
	restart.Flights[0].Prediction.TerminalDigest = "terminal"
	for _, elapsed := range []time.Duration{9 * time.Minute, 10 * time.Minute} {
		at := now.Add(elapsed)
		for i := range restart.Flights {
			f := &restart.Flights[i]
			f.Prediction.GeneratedAt, f.Prediction.InputObservedAt = at, at
			for j := range f.RawTETASamples {
				tm := at.Add(time.Duration(j-2) * time.Minute)
				f.RawTETASamples[j].ObservedAt, f.RawTETASamples[j].GeneratedAt = tm, tm
			}
		}
		s.resequenceWithOptions(&restart, at, "", true)
		if elapsed < 10*time.Minute {
			require.Equal(t, 2, restart.Flights[1].Slot.Sequence)
		} else {
			require.Equal(t, 1, restart.Flights[1].Slot.Sequence)
		}
	}
}
