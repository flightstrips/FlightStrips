package sequence_test

import (
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
	"github.com/stretchr/testify/require"
)

func TestSlotReviewRequiresFeasibleVacancyAndKeepsOtherTimes(t *testing.T) {
	now := time.Date(2026, 12, 28, 18, 0, 0, 0, time.UTC)
	at := func(n int) time.Time { return now.Add(time.Duration(n) * time.Minute) }
	ready := map[aman.Callsign]time.Time{"TARGET": at(22)}
	for _, tc := range []struct {
		name  string
		block func(*sequence.Flight)
		want  int
	}{
		{"vacancy", func(*sequence.Flight) {}, 25},
		{"manual order", func(f *sequence.Flight) { order := 1; f.ManualOrder = &order }, 62},
		{"approach", func(f *sequence.Flight) { f.UsePhysicalTimeForGaps = false }, 62},
		{"hold", func(f *sequence.Flight) { f.ActiveHoldingSince = &now }, 62},
		{"unknown STAR order", func(f *sequence.Flight) { f.STARFamily = "TARGET"; f.SelectedSTARFamily = "TARGET" }, 62},
	} {
		t.Run(tc.name, func(t *testing.T) {
			policy := wtcPolicy("A", now, 30)
			policy.AllowCrossFeederOvertake = true
			policy.Gaps = []sequence.Gap{{Start: at(22), End: at(25)}}
			policy.ContinuousSpacing = true
			input := sequence.Input{Revision: 7, Policies: []sequence.Policy{policy}}
			result := sequence.Result{}
			add := func(id string, cat sequence.WakeCategory, eta, slot int) {
				f := flight(id, "A", at(eta), cat)
				f.STARFamily, f.SelectedSTARFamily = id, id
				f.PromotionNotBefore, f.UsePhysicalTimeForGaps = &f.OperationalTETA, true
				order := len(input.Flights) + 1
				f.CurrentSlot = &aman.Slot{RunwayGroupID: "A", Sequence: order, Time: at(slot), Revision: 7, Reason: "rate_wtc"}
				input.Flights = append(input.Flights, f)
				result.Entries = append(result.Entries, sequence.CandidateEntry{Callsign: id, RunwayGroupID: "A", Time: at(slot), Sequence: order, Reason: sequence.ReasonRateWTC})
			}
			add("LEAD", "H", 21, 21)
			add("BLOCK", "M", 60, 60)
			add("TARGET", "M", 20, 62)
			if tc.name == "vacancy" {
				// Without the GAP, the heavy leader still requires three
				// minutes. The operational ETA alone would put TARGET first.
				trial := result
				trial.Entries = append([]sequence.CandidateEntry(nil), result.Entries...)
				input.Policies[0].Gaps = nil
				sequence.RevalidateLateSlots(input, &trial, nil, ready)
				require.Equal(t, at(24), entryFor(t, trial, "TARGET").Time)
				input.Policies[0] = policy
			}
			tc.block(&input.Flights[1])
			attempts := sequence.RevalidateLateSlots(input, &result, nil, ready)
			require.Equal(t, []aman.Callsign{"TARGET"}, attempts)
			require.Equal(t, at(tc.want), entryFor(t, result, "TARGET").Time)
			require.Equal(t, at(21), entryFor(t, result, "LEAD").Time)
			require.Equal(t, at(60), entryFor(t, result, "BLOCK").Time)
			if tc.want == 25 {
				require.Len(t, result.Movements, 2)
				require.Equal(t, 2, entryFor(t, result, "TARGET").Sequence)
				require.Equal(t, 3, entryFor(t, result, "BLOCK").Sequence)
			} else {
				require.Empty(t, result.Movements)
				require.Empty(t, result.Operations)
			}
		})
	}
}

func TestSlotReviewPreservesExistingHoldingGap(t *testing.T) {
	now := testTime()
	at := func(n int) time.Time { return now.Add(time.Duration(n) * time.Minute) }
	policy := wtcPolicy("A", now, 30)
	policy.ContinuousSpacing, policy.AllowCrossFeederOvertake = true, true
	input := sequence.Input{Revision: 7, Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{
		flight("TARGET", "A", at(20), "H"), flight("YOUNGER", "A", at(20), "H"), flight("OLDER", "A", at(20), "M"),
	}}
	result := sequence.Result{}
	for i, minute := range []int{40, 42, 45} {
		f := &input.Flights[i]
		f.STARFamily, f.SelectedSTARFamily = f.Callsign, f.Callsign
		f.UsePhysicalTimeForGaps, f.PromotionNotBefore = true, &f.OperationalTETA
		f.CurrentSlot = &aman.Slot{RunwayGroupID: "A", Sequence: i + 1, Time: at(minute), Revision: 7, Reason: "rate_wtc"}
		result.Entries = append(result.Entries, sequence.CandidateEntry{Callsign: f.Callsign, RunwayGroupID: "A", Time: at(minute), Sequence: i + 1})
		if i > 0 {
			entered := at(-i)
			f.HoldingQueueID, f.HoldingQueueTime = f.Callsign, &entered
			f.ActiveHoldingSince, f.ArrivalQueueTime, f.HoldingTransit = &entered, &entered, 5*time.Minute
		}
	}
	// Only the younger heavy can fit two minutes behind TARGET.
	// Moving TARGET earlier would let the older medium use that slot.
	ready := map[aman.Callsign]time.Time{"TARGET": at(20)}
	require.Equal(t, []aman.Callsign{"TARGET"}, sequence.RevalidateLateSlots(input, &result, nil, ready))
	require.Empty(t, result.Operations)
	require.Equal(t, at(40), entryFor(t, result, "TARGET").Time)
}

func TestSlotReviewRejectsNewWakeConflictAtVacatedSlot(t *testing.T) {
	now := time.Date(2026, 12, 28, 18, 0, 0, 0, time.UTC)
	at := func(n int) time.Time { return now.Add(time.Duration(n) * time.Minute) }
	policy := wtcPolicy("A", now, 30)
	policy.ContinuousSpacing, policy.AllowCrossFeederOvertake = true, true
	for i, rule := range policy.SeparationRules {
		if rule.Leading == "H" && rule.Trailing == "H" {
			policy.SeparationRules[i].Minimum = 6 * time.Minute
		}
	}
	input := sequence.Input{Revision: 7, Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{
		flight("LEAD", "A", at(60), "H"), flight("TARGET", "A", at(20), "M"), flight("TAIL", "A", at(65), "H"),
	}}
	result := sequence.Result{}
	for i, minute := range []int{60, 63, 65} {
		f := &input.Flights[i]
		f.STARFamily, f.UsePhysicalTimeForGaps, f.PromotionNotBefore = f.Callsign, true, &f.OperationalTETA
		f.CurrentSlot = &aman.Slot{RunwayGroupID: "A", Sequence: i + 1, Time: at(minute), Revision: 7, Reason: "rate_wtc"}
		result.Entries = append(result.Entries, sequence.CandidateEntry{Callsign: f.Callsign, RunwayGroupID: "A", Time: at(minute), Sequence: i + 1})
	}
	ready := map[aman.Callsign]time.Time{"TARGET": at(20)}
	require.Equal(t, []aman.Callsign{"TARGET"}, sequence.RevalidateLateSlots(input, &result, nil, ready))
	require.Empty(t, result.Operations)
	require.Equal(t, at(63), entryFor(t, result, "TARGET").Time)
	input.Policies[0] = wtcPolicy("A", now, 30)
	input.Policies[0].ContinuousSpacing, input.Policies[0].AllowCrossFeederOvertake = true, true
	sequence.RevalidateLateSlots(input, &result, nil, ready)
	require.Equal(t, at(20), entryFor(t, result, "TARGET").Time)
}
