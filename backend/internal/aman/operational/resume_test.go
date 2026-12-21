package operational

import (
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
	frontendEvents "FlightStrips/pkg/events/frontend"
	"github.com/stretchr/testify/require"
)

func blockedResumeTraffic(now time.Time, group aman.RunwayGroupID) (aman.AMANFlight, aman.AMANFlight) {
	first := dispositionFlight("FIRST", group, now.Add(20*time.Minute), now.Add(6*time.Minute), 1)
	first.State, first.UpdatedAt = aman.StateUnstable, now
	first.ManualPosition = &aman.ManualSequencePosition{BeforeCallsign: "FIXED"}
	at := now.Add(9 * time.Minute)
	fixed := dispositionTMAFlight("FIXED", group, at, at, 2, "M", aman.FreezeTMA, now)
	for _, f := range []aman.AMANFlight{first, fixed} {
		f.Prediction.GeneratedAt, f.Prediction.InputObservedAt = now, now
	}
	return first, fixed
}

func TestResumeAroundBlockedManualOrder(t *testing.T) {
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	service, state, observation, _ := arrivalChangeFixture(now)
	group := state.ActiveRunwayGroups[0]
	first, fixed := blockedResumeTraffic(now, group)
	dseq := dispositionFlight("DSEQ", group, now, first.Slot.Time, 1)
	dseq.SequenceDisposition, dseq.UpdatedAt = aman.SequenceDispositionDesequenced, now
	repo := dispositionRepository(now, group, first, fixed, dseq)
	for _, id := range []string{"BACK1", "BACK2"} {
		observation.Callsign = id
		removed := newFlight(observation, now)
		removed.State = aman.StateRemoved
		removed.Lifecycle = &aman.LifecycleState{EnteredAt: now, Reason: aman.LifecycleReasonManualRemoval, LastEventAt: now, LastEventID: "remove", LastEventFingerprint: "test"}
		repo.state.Flights = append(repo.state.Flights, removed)
	}
	_, err := sequence.Generate(service.sequenceInput(repo.state))
	require.ErrorContains(t, err, "could not allocate flight \"FIRST\"")

	publisher := &recordingPublisher{}
	actions := recomputeActions(t, service, repo, publisher, now)
	auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
	slots := map[aman.Callsign]time.Time{"FIRST": first.Slot.Time, "FIXED": fixed.Slot.Time}
	for i, id := range []aman.Callsign{"BACK1", "BACK2", "DSEQ"} {
		command := aman.ResumeFlightCommand{Metadata: aman.CommandMetadata{CommandID: string(id), ExpectedRevision: repo.state.Revision}, Callsign: id}
		result, err := actions.ResumeFlight(t.Context(), auth, command)
		require.NoError(t, err)
		require.True(t, result.Changed)
		retry, err := actions.ResumeFlight(t.Context(), auth, command)
		require.NoError(t, err)
		require.True(t, retry.Duplicate)
		require.Len(t, publisher.states, i+1)
		restored := stateFlight(t, repo.state, id)
		require.Equal(t, aman.SequenceDispositionActive, restored.SequenceDisposition)
		require.NotNil(t, restored.Slot)
		require.Equal(t, fixed.Slot.Time.Add(time.Duration(i+1)*3*time.Minute), restored.Slot.Time)
		slots[id] = restored.Slot.Time

		reloaded := cloneGapState(t, repo.state)
		service.resequence(&reloaded, now)
		for _, snapshot := range []aman.AirportState{publisher.states[i], reloaded} {
			require.Equal(t, first.ManualPosition, snapshot.Flights[0].ManualPosition)
			require.Equal(t, fixed.FrozenSlot, snapshot.Flights[1].FrozenSlot)
			event, err := frontendEvents.NewAMANStateEvent(snapshot, aman.EffectiveAuthoritative, aman.TechnicalHealth{
				DesiredMode: snapshot.Mode, EffectiveMode: aman.EffectiveAuthoritative,
			})
			require.NoError(t, err)
			for callsign, at := range slots {
				count := 0
				for _, flight := range event.Data.Flights {
					if flight.Callsign == string(callsign) {
						count++
						require.NotNil(t, flight.Slot)
						require.Equal(t, at.Format("2006-01-02T15:04:05.000Z"), flight.Slot.Time)
					}
				}
				require.Equal(t, 1, count)
			}
		}
	}
}

func TestResumeIgnoresBlockedOtherRunway(t *testing.T) {
	t.Run("blocked manual order", func(t *testing.T) { checkResumeOtherRunway(t, false) })
	t.Run("no rate", func(t *testing.T) { checkResumeOtherRunway(t, true) })
}

func checkResumeOtherRunway(t *testing.T, noRate bool) {
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	first, fixed := blockedResumeTraffic(now, "south")
	target := dispositionFlight("DSEQ", "north", now, now, 1)
	target.SequenceDisposition = aman.SequenceDispositionDesequenced
	at := now.Add(6 * time.Minute)
	leader := dispositionFlight("LEAD", "north", at, at, 1)
	leader.UpdatedAt = now
	repo := dispositionRepository(now, "north", first, fixed, target, leader)
	south := dispositionRepository(now, "south").state.RunwayGroups[0]
	south.Selected, south.Gaps = false, nil
	if noRate {
		south.RateSchedule, south.ActiveRatePerHour = nil, 0
	}
	repo.state.RunwayGroups = append(repo.state.RunwayGroups, south)
	repo.state.ActiveRunwayGroups = append(repo.state.ActiveRunwayGroups, "south")
	auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
	result, err := dispositionActions(t, repo, now).ResumeFlight(t.Context(), auth, aman.ResumeFlightCommand{
		Metadata: aman.CommandMetadata{CommandID: "resume", ExpectedRevision: 5}, Callsign: target.Callsign,
	})
	require.NoError(t, err)
	require.True(t, result.Changed)
	restored := stateFlight(t, repo.state, target.Callsign)
	require.Equal(t, at.Add(3*time.Minute), restored.Slot.Time)
	require.Len(t, restored.QueueOffers, 1)
	require.Equal(t, at, restored.QueueOffers[0].CandidateSlot.Time)
	require.Equal(t, repo.state.Revision, restored.QueueOffers[0].AirportRevision)
	for i, original := range []aman.AMANFlight{first, fixed} {
		slot := *original.Slot
		slot.Revision = repo.state.Revision
		require.Equal(t, &slot, repo.state.Flights[i].Slot)
		require.Equal(t, original.ManualPosition, repo.state.Flights[i].ManualPosition)
	}
}

func TestResumePreservesUnslottedTraffic(t *testing.T) {
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	first, fixed := blockedResumeTraffic(now, "north")
	first.Slot, first.Order = nil, nil
	target := dispositionFlight("DSEQ", "north", fixed.Slot.Time, now, 1)
	target.SequenceDisposition = aman.SequenceDispositionDesequenced
	repo := dispositionRepository(now, "north", first, fixed, target)
	_, err := sequence.Generate((&Service{}).sequenceInput(repo.state))
	require.ErrorContains(t, err, "could not allocate flight \"FIRST\"")
	auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
	_, err = dispositionActions(t, repo, now).ResumeFlight(t.Context(), auth, aman.ResumeFlightCommand{
		Metadata: aman.CommandMetadata{CommandID: "resume", ExpectedRevision: 5}, Callsign: target.Callsign,
	})
	require.NoError(t, err)
	require.Equal(t, first, stateFlight(t, repo.state, first.Callsign))
	require.Equal(t, fixed.Slot.Time.Add(3*time.Minute), stateFlight(t, repo.state, target.Callsign).Slot.Time)
}

func TestResumeRetainsMultipleSpacingWarningsInPublicationOrder(t *testing.T) {
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	first, fixed := blockedResumeTraffic(now, "north")
	first.Slot.Time = now.Add(8 * time.Minute)
	at := now.Add(10 * time.Minute)
	last := dispositionFlight("ALFA", "north", at, at, 3)
	last.UpdatedAt = now
	target := dispositionFlight("DSEQ", "north", at, now, 1)
	target.SequenceDisposition = aman.SequenceDispositionDesequenced
	repo := dispositionRepository(now, "north", first, fixed, last, target)
	auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
	_, err := dispositionActions(t, repo, now).ResumeFlight(t.Context(), auth, aman.ResumeFlightCommand{
		Metadata: aman.CommandMetadata{CommandID: "resume", ExpectedRevision: 5}, Callsign: target.Callsign,
	})
	require.NoError(t, err)
	warnings := repo.state.RunwayGroups[0].SequenceWarnings
	require.Len(t, warnings, 2)
	require.Equal(t, last.Callsign, warnings[0].Callsign)
	require.Equal(t, fixed.Callsign, warnings[1].Callsign)
	require.Equal(t, at.Add(3*time.Minute), stateFlight(t, repo.state, target.Callsign).Slot.Time)
}

func TestResumeRejectsUnsafeInsertionWhileBlocked(t *testing.T) {
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name    string
		change  func(*aman.AirportState)
		message string
	}{
		{"closed", func(state *aman.AirportState) {
			state.RunwayGroups[0].Closures = []aman.RunwayClosure{{ID: "closed", Start: now.Add(21 * time.Minute), CreatedAt: now, CreatedBy: "fmp", Reason: "inspection"}}
			at := now.Add(22 * time.Minute)
			state.Flights[2].Prediction.RawTETA, state.Flights[2].Prediction.OperationalTETA = at, at
		}, "no slot grid"},
		{"missing protected slot", func(state *aman.AirportState) {
			at := now.Add(15 * time.Minute)
			missing := dispositionTMAFlight("MISSING", "north", at, at, 3, "M", aman.FreezeManual, now)
			missing.FrozenSlot = nil
			state.Flights = append(state.Flights, missing)
		}, "could not allocate flight"},
		{"new same STAR conflict", func(state *aman.AirportState) {
			// Returning demand activates extra spacing between FIRST and FIXED.
			state.RunwayGroups[0].SameSTARSpacing.ActivationRatePerHour = 8
		}, "Spacing between FIRST and FIXED"},
		{"ineligible", func(state *aman.AirportState) {
			state.Flights[2].Prediction = nil
		}, "no resumable operational prediction"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first, fixed := blockedResumeTraffic(now, "north")
			target := dispositionFlight("DSEQ", "north", fixed.Slot.Time, first.Slot.Time, 1)
			target.SequenceDisposition = aman.SequenceDispositionDesequenced
			repo := dispositionRepository(now, "north", first, fixed, target)
			tc.change(&repo.state)
			before := cloneGapState(t, repo.state)
			publisher := &recordingPublisher{}
			auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
			_, err := runwayGapActions(t, repo, publisher, now).ResumeFlight(t.Context(), auth, aman.ResumeFlightCommand{
				Metadata: aman.CommandMetadata{CommandID: "resume", ExpectedRevision: 5}, Callsign: target.Callsign,
			})
			requireDomainErrorClass(t, err, aman.ErrorInvalidTransition)
			require.ErrorContains(t, err, tc.message)
			require.Equal(t, before, cloneGapState(t, repo.state))
			require.Empty(t, repo.commits)
			require.Empty(t, publisher.states)
		})
	}
}
