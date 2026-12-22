package operational

import (
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
	frontend "FlightStrips/pkg/events/frontend"
	"github.com/stretchr/testify/require"
)

func TestReorderInterleavesAfterHeavy(t *testing.T) {
	for _, action := range []string{"move", "swap", "insert", "draft"} {
		t.Run(action, func(t *testing.T) {
			now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
			svc, state, observation := fallbackFixture(t, now)
			svc.deps.Terminal.ApproachRelease = &aman.ApproachReleasePolicy{Enabled: true, TargetBuffer: 10, TaperStart: 6, MaxAdvanceSeconds: 600, LookaheadSeconds: 120}
			start := now.Add(20 * time.Minute)
			group := &state.RunwayGroups[0]
			group.ActiveRatePerHour, group.RateSchedule[0].ArrivalsPerHour = 40, 40
			group.RateSchedule[0].EffectiveAt = start
			group.SameSTARSpacing = &aman.SameSTARSpacingPolicy{Enabled: true, ActivationRatePerHour: 4, MinimumEmptySlots: 1}
			state.Flights = []aman.AMANFlight{
				gapCommandFlight("TAIL", group.ID, start, 1, aman.StateStable, aman.FreezeSuperstable),
				gapCommandFlight("HEAVY", group.ID, start.Add(180*time.Second), 2, aman.StateStable, aman.FreezeSuperstable),
				gapCommandFlight("OTHER", group.ID, start.Add(270*time.Second), 3, aman.StateStable, aman.FreezeSuperstable),
			}
			for i, family := range []string{"TESPI", "TESPI", "MONAK"} {
				f := &state.Flights[i]
				f.SelectedSTARFamily, f.SelectedFeeder = &family, &family
				o := observation
				o.Callsign, o.WakeCategory = f.Callsign, stringPointer("M")
				f.LatestObservation = &o
				f.Prediction.GeneratedAt, f.Prediction.InputObservedAt = now, now
				f.UpdatedAt, f.FrozenAt = now, &now
				f.Prediction.RawTETA, f.Prediction.OperationalTETA = start, start
			}
			state.Flights[1].LatestObservation.WakeCategory = stringPointer("H")
			if action == "swap" {
				// A legacy published EAT can be due before the first admission
				// record is available. The optional fill must not displace it.
				due := cloneGapState(t, state)
				f := &due.Flights[2]
				f.SelectedHolding, f.SelectedFeederFix = stringPointer("OLPIB"), stringPointer("MONAK")
				f.HoldingClearance = &aman.HoldingClearance{HoldType: aman.HoldingClearanceEnroute, Hold: "OLPIB"}
				f.Prediction.GeometryDigest = "test"
				f.Prediction.HoldingPlan = &aman.HoldingPlan{HoldingEntryTime: now.Add(-time.Minute), ApproachReleaseTime: now, PostHoldingTransit: f.Slot.Time.Sub(now)}
				decision, err := svc.swapAndInterleave(due, closureAuth(now), aman.SwapFlightsCommand{
					Metadata: aman.CommandMetadata{CommandID: "due", ExpectedRevision: state.Revision}, Callsign: "HEAVY", OtherCallsign: "TAIL",
				})
				require.NoError(t, err)
				require.Equal(t, "OTHER", decision.Candidate.Entries[2].Callsign)
				require.Equal(t, f.Slot.Time, decision.Candidate.Entries[2].Time)
			}
			if action == "insert" {
				// The target moves from behind the other stream to behind the Heavy.
				for i, slot := range []int{2, 0, 1} {
					f := &state.Flights[i]
					f.Slot.Sequence, f.Slot.Time = slot+1, start.Add(time.Duration(slot)*120*time.Second)
					*f.FrozenSlot = *f.Slot
				}
			}
			repo := &memoryRepository{has: true, state: state}
			publisher := &recordingPublisher{}
			coordinator, err := sequence.NewCoordinator(sequence.CoordinatorDependencies{States: repo, Outcomes: repo, Committer: repo, Publisher: publisher, Now: func() time.Time { return now.Add(time.Second) }})
			require.NoError(t, err)
			actions, err := sequence.NewActionService(coordinator, svc)
			require.NoError(t, err)
			auth := closureAuth(now)
			meta := aman.CommandMetadata{CommandID: action, ExpectedRevision: state.Revision}
			switch action {
			case "draft":
				draft := aman.MoveFlightCommand{Metadata: meta, Callsign: "HEAVY", RunwayGroupID: group.ID, BeforeCallsign: &state.Flights[0].Callsign,
					AdditionalMoves: []aman.FlightMove{{Callsign: "MISSING", BeforeCallsign: &state.Flights[0].Callsign}}}
				_, err = actions.MoveFlight(t.Context(), auth, draft)
				require.Error(t, err)
				require.Empty(t, publisher.states)
				require.Empty(t, repo.commits)
				require.Equal(t, 1, repo.state.Flights[0].Slot.Sequence)
				draft.AdditionalMoves[0].Callsign = "OTHER"
				repo.state.Flights[2].DataStatus = aman.DataStale
				_, err = actions.MoveFlight(t.Context(), auth, draft)
				require.ErrorContains(t, err, "OTHER needs a current")
				require.Empty(t, publisher.states)
				require.Empty(t, repo.commits)
				repo.state.Flights[2].DataStatus = aman.DataFresh
				_, err = actions.MoveFlight(t.Context(), auth, draft)
			case "swap":
				_, err = actions.SwapFlights(t.Context(), auth, aman.SwapFlightsCommand{Metadata: meta, Callsign: "HEAVY", OtherCallsign: "TAIL"})
			case "move":
				_, err = actions.MoveFlight(t.Context(), auth, aman.MoveFlightCommand{Metadata: meta, Callsign: "HEAVY", RunwayGroupID: group.ID, BeforeCallsign: &state.Flights[0].Callsign})
			case "insert":
				_, err = actions.InsertFlightAfter(t.Context(), auth, aman.InsertFlightAfterCommand{Metadata: meta, Callsign: "TAIL", AfterCallsign: "HEAVY"})
			}
			require.NoError(t, err)
			require.Len(t, publisher.states, 1)
			require.Len(t, repo.commits, 1)
			restored := cloneGapState(t, repo.state)
			refreshed := cloneGapState(t, restored)
			for i := 1; i <= 2; i++ {
				svc.resequence(&refreshed, now.Add(time.Duration(i)*time.Second))
			}
			for pass, updated := range []aman.AirportState{publisher.states[0], restored, refreshed} {
				offsets := []time.Duration{0, 120, 210}
				if action == "draft" && pass < 2 {
					// Explicit placement reuses the existing opportunities. The
					// next automatic refresh can tighten spacing in the same order.
					offsets = []time.Duration{0, 180, 270}
				}
				event, err := frontend.NewAMANStateEvent(updated, aman.EffectiveAuthoritative, aman.TechnicalHealth{DesiredMode: updated.Mode, EffectiveMode: aman.EffectiveAuthoritative})
				require.NoError(t, err)
				require.Len(t, event.Data.Flights, 3)
				for i, id := range []string{"HEAVY", "OTHER", "TAIL"} {
					f := stateFlight(t, updated, id)
					require.Equal(t, i+1, f.Slot.Sequence, id)
					require.Equal(t, start.Add(offsets[i]*time.Second), f.Slot.Time, id)
					require.Equal(t, f.Slot.Time, f.FrozenSlot.Time)
				}
				for _, f := range event.Data.Flights {
					require.Equal(t, stateFlight(t, updated, f.Callsign).Slot.Time.Format("2006-01-02T15:04:05.000Z"), f.Slot.Time)
				}
			}
		})
	}
}

func TestMoveRecoversExcessHoldingDelayBeforePublication(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	svc, state, observation := fallbackFixture(t, now)
	svc.deps.Terminal.ApproachRelease = &aman.ApproachReleasePolicy{Enabled: true, TargetBuffer: 10, TaperStart: 6, MaxAdvanceSeconds: 600, LookaheadSeconds: 120}
	group := &state.RunwayGroups[0]
	group.ActiveRatePerHour, group.RateSchedule[0].ArrivalsPerHour = 44, 44
	group.SameSTARSpacing = &aman.SameSTARSpacingPolicy{Enabled: true, ActivationRatePerHour: 4, MinimumEmptySlots: 1}
	start := now.Add(25 * time.Minute)
	transit := 15 * time.Minute
	entered := now.Add(-time.Minute)
	for i, id := range []string{"HOLD1", "HOLD2", "MOVE"} {
		at := start.Add([]time.Duration{0, 284, 448}[i] * time.Second)
		f := gapCommandFlight(id, group.ID, at, i+1, aman.StateStable, aman.FreezeNone)
		o := observation
		o.Callsign, o.WakeCategory = id, stringPointer("M")
		f.LatestObservation = &o
		f.SelectedSTARFamily = f.SelectedFeeder
		f.Prediction.GeneratedAt, f.Prediction.InputObservedAt = now, now
		f.Prediction.RawTETA = now.Add(transit)
		f.UpdatedAt = now
		if i < 2 {
			f.SelectedHolding = stringPointer("STACK")
			f.HoldingClearance = &aman.HoldingClearance{HoldType: aman.HoldingClearanceEnroute, Hold: "FIX", ObservedAt: entered}
			f.HoldingStack = &aman.HoldingStackState{HoldingID: "STACK", Confirmed: true, ConsecutiveObservations: 3, CandidateObservedAt: now, FirstObservedAt: entered}
			f.Prediction.HoldingFixETA = &now
		}
		state.Flights = append(state.Flights, f)
	}
	svc.refreshHoldingPlans(&state)
	repo := &memoryRepository{has: true, state: state}
	publisher := &recordingPublisher{}
	actions := recomputeActions(t, svc, repo, publisher, now)
	command := aman.MoveFlightCommand{
		Metadata:      aman.CommandMetadata{CommandID: "move", ExpectedRevision: state.Revision},
		RunwayGroupID: group.ID, Callsign: "MOVE", BeforeCallsign: &state.Flights[0].Callsign,
	}
	_, err := actions.MoveFlight(t.Context(), closureAuth(now), command)
	require.NoError(t, err)
	require.Len(t, publisher.states, 1)
	require.Len(t, repo.commits, 1)
	for _, updated := range []aman.AirportState{publisher.states[0], cloneGapState(t, repo.state)} {
		event, err := frontend.NewAMANStateEvent(updated, aman.EffectiveAuthoritative, aman.TechnicalHealth{DesiredMode: updated.Mode, EffectiveMode: aman.EffectiveAuthoritative})
		require.NoError(t, err)
		require.Len(t, event.Data.Flights, 3)
		releases := make(map[string]*string)
		for _, published := range event.Data.Flights {
			releases[published.Callsign] = published.ApproachReleaseTime
		}
		for i, id := range []string{"MOVE", "HOLD1", "HOLD2"} {
			f := stateFlight(t, updated, id)
			want := start.Add(time.Duration(i) * 164 * time.Second)
			require.Equal(t, i+1, f.Slot.Sequence)
			require.Equal(t, want, f.Slot.Time)
			if i > 0 {
				require.NotNil(t, releases[id])
				require.Equal(t, want.Add(-transit).Format("2006-01-02T15:04:05.000Z"), *releases[id])
			}
		}
	}

	// With the same receipt time but a later planning clock, the original
	// recovery would backdate release. Allow only the remaining slack.
	plannedAt := now.Add(13 * time.Minute)
	svc.deps.Now = func() time.Time { return plannedAt }
	apply, err := svc.MoveFlight(closureAuth(now), command)
	require.NoError(t, err)
	change, err := apply(state)
	require.NoError(t, err)
	first := stateFlight(t, change.State, "HOLD1")
	require.Equal(t, plannedAt.Add(time.Second), first.Prediction.HoldingPlan.ApproachReleaseTime)
}
