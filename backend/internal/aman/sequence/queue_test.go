package sequence_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
	"github.com/stretchr/testify/require"
)

func TestQueueOffersRespectToleranceAndAssignDeterministicPositions(t *testing.T) {
	start := testTime()
	policy := queuePolicy("A", start, 60)
	policy.EarlyTolerance = 90 * time.Second
	input := sequence.Input{Revision: 7, Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{
		queueFlight("LEAD", "A", start, "M", 1, start),
		queueFlight("OCCUPIED", "A", start.Add(time.Minute), "M", 2, start.Add(time.Minute)),
		queueFlight("FIRST", "A", start.Add(2*time.Minute), "M", 3, start.Add(2*time.Minute)),
		queueFlight("SECOND", "A", start.Add(2*time.Minute), "M", 4, start.Add(3*time.Minute)),
	}}
	bindQueueRevision(&input)

	offers, err := sequence.CalculateQueueOffers(input, sequence.QueueOfferConfig{Validity: 10 * time.Minute}, start.Add(-time.Minute))
	require.NoError(t, err)
	candidateTwo := make([]aman.QueueOffer, 0, 2)
	for _, offer := range offers {
		if offer.CandidateSlot.Sequence == 2 {
			candidateTwo = append(candidateTwo, offer)
		}
		if offer.Callsign == "FIRST" {
			require.NotEqual(t, 1, offer.CandidateSlot.Sequence, "slot outside operational TETA tolerance must not be offered")
		}
	}
	require.Equal(t, []aman.QueueOffer{
		queueOffer("FIRST", "A", 2, start.Add(time.Minute), 1, 7, start.Add(time.Minute)),
	}, candidateTwo)
}

func TestQueueOffersValidateBothWTCBoundaries(t *testing.T) {
	start := testTime()
	policy := sequence.Policy{
		RunwayGroupID: "A", Rates: []sequence.RatePoint{{EffectiveAt: start, ArrivalsPerHour: 120}}, EarlyTolerance: 5 * time.Minute,
		SeparationRules: []sequence.SeparationRule{
			{Leading: "H", Trailing: "H", Minimum: 2 * time.Minute},
			{Leading: "H", Trailing: "M", Minimum: 30 * time.Second},
			{Leading: "M", Trailing: "H", Minimum: 30 * time.Second},
			{Leading: "M", Trailing: "M", Minimum: 30 * time.Second},
		}, UnknownSeparation: 2 * time.Minute,
	}
	input := sequence.Input{Revision: 3, Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{
		queueFlight("LEADING-H", "A", start, "H", 1, start),
		queueFlight("CANDIDATE-M", "A", start.Add(30*time.Second), "M", 2, start.Add(30*time.Second)),
		queueFlight("TRAILING-H", "A", start.Add(time.Minute), "H", 3, start.Add(time.Minute)),
		queueFlight("TARGET-H", "A", start.Add(30*time.Second), "H", 4, start.Add(3*time.Minute)),
	}}
	bindQueueRevision(&input)

	offers, err := sequence.CalculateQueueOffers(input, sequence.QueueOfferConfig{Validity: time.Minute}, start.Add(-time.Minute))
	require.NoError(t, err)
	for _, offer := range offers {
		require.NotEqual(t, 2, offer.CandidateSlot.Sequence, "candidate must fail leading and trailing H/H spacing")
	}
}

func TestQueueOffersDoNotCrossFreezeManualOrRunwayGroups(t *testing.T) {
	start := testTime()
	frozenAt := start.Add(-time.Minute)
	frozenTETA := start.Add(time.Minute)
	manualOrder := 1
	superstable := queueFlight("SUPER", "A", start.Add(time.Minute), "M", 2, start.Add(time.Minute))
	superstable.FreezeReason = aman.FreezeSuperstable
	superstable.FrozenAt = &frozenAt
	superstable.FrozenOperationalTETA = &frozenTETA
	superstable.CapturedSlot = superstable.CurrentSlot
	manual := queueFlight("MANUAL", "A", start.Add(2*time.Minute), "M", 3, start.Add(2*time.Minute))
	manual.FreezeReason = aman.FreezeManual
	manual.FrozenAt = &frozenAt
	manual.FrozenOperationalTETA = &frozenTETA
	manual.CapturedSlot = manual.CurrentSlot
	ordered := queueFlight("ORDERED", "A", start.Add(3*time.Minute), "M", 4, start.Add(3*time.Minute))
	ordered.ManualOrder = &manualOrder
	input := sequence.Input{Revision: 5, Policies: []sequence.Policy{queuePolicy("B", start, 60), queuePolicy("A", start, 60)}, Flights: []sequence.Flight{
		queueFlight("A-LEAD", "A", start, "M", 1, start), superstable, manual, ordered,
		queueFlight("A-TARGET", "A", start, "M", 5, start.Add(4*time.Minute)),
		queueFlight("B-LEAD", "B", start, "M", 1, start),
		queueFlight("B-TARGET", "B", start, "M", 2, start.Add(time.Minute)),
	}}
	bindQueueRevision(&input)

	offers, err := sequence.CalculateQueueOffers(input, sequence.QueueOfferConfig{Validity: 10 * time.Minute}, start.Add(-time.Minute))
	require.NoError(t, err)
	require.NotEmpty(t, offers)
	for _, offer := range offers {
		require.NotContains(t, []aman.Callsign{"SUPER", "MANUAL", "ORDERED"}, offer.Callsign)
		if offer.Callsign == "A-TARGET" {
			t.Fatalf("target received protected/manual candidate offer: %+v", offer)
		}
		if offer.Callsign == "B-TARGET" {
			require.Equal(t, aman.RunwayGroupID("B"), offer.CandidateSlot.RunwayGroupID)
		}
	}
}

func TestQueueOffersRejectProtectedCandidateSlot(t *testing.T) {
	start := testTime()
	frozenAt := start.Add(-time.Minute)
	frozenTETA := start
	manualOrder := 1
	tests := []struct {
		name      string
		configure func(*sequence.Flight)
	}{
		{name: "manual order", configure: func(candidate *sequence.Flight) { candidate.ManualOrder = &manualOrder }},
		{name: "manual freeze", configure: func(candidate *sequence.Flight) {
			candidate.FreezeReason = aman.FreezeManual
			candidate.FrozenAt = &frozenAt
			candidate.FrozenOperationalTETA = &frozenTETA
			candidate.CapturedSlot = candidate.CurrentSlot
		}},
		{name: "Superstable freeze", configure: func(candidate *sequence.Flight) {
			candidate.FreezeReason = aman.FreezeSuperstable
			candidate.FrozenAt = &frozenAt
			candidate.FrozenOperationalTETA = &frozenTETA
			candidate.CapturedSlot = candidate.CurrentSlot
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			candidate := queueFlight("PROTECTED", "A", start, "M", 1, start)
			test.configure(&candidate)
			input := sequence.Input{Revision: 6, Policies: []sequence.Policy{queuePolicy("A", start, 60)}, Flights: []sequence.Flight{
				candidate,
				queueFlight("TARGET", "A", start, "M", 2, start.Add(time.Minute)),
			}}
			bindQueueRevision(&input)

			offers, err := sequence.CalculateQueueOffers(input, sequence.QueueOfferConfig{Validity: time.Minute}, start.Add(-time.Minute))
			require.NoError(t, err)
			require.Empty(t, offers)
		})
	}
}

func TestQueueOffersExpireAndRateChangesRecompute(t *testing.T) {
	start := testTime()
	input := sequence.Input{Revision: 8, Policies: []sequence.Policy{queuePolicy("A", start, 60)}, Flights: []sequence.Flight{
		queueFlight("LEAD", "A", start, "M", 1, start),
		queueFlight("TARGET", "A", start, "M", 2, start.Add(time.Minute)),
	}}
	bindQueueRevision(&input)

	active, err := sequence.CalculateQueueOffers(input, sequence.QueueOfferConfig{Validity: 30 * time.Second}, start.Add(-time.Minute))
	require.NoError(t, err)
	require.Len(t, active, 1)
	require.Equal(t, start.Add(-30*time.Second), active[0].ExpiresAt)

	expired, err := sequence.CalculateQueueOffers(input, sequence.QueueOfferConfig{Validity: 30 * time.Second}, start)
	require.NoError(t, err)
	require.Empty(t, expired)

	rateInput := sequence.Input{Revision: 9, Policies: []sequence.Policy{queuePolicy("A", start, 60)}, Flights: []sequence.Flight{
		queueFlight("RATE-LEAD", "A", start, "M", 1, start),
		queueFlight("RATE-MIDDLE", "A", start, "M", 2, start.Add(time.Minute)),
		queueFlight("RATE-TARGET", "A", start, "M", 3, start.Add(2*time.Minute)),
	}}
	bindQueueRevision(&rateInput)
	beforeRateChange, err := sequence.CalculateQueueOffers(rateInput, sequence.QueueOfferConfig{Validity: time.Minute}, start.Add(-time.Minute))
	require.NoError(t, err)
	require.True(t, slices.ContainsFunc(beforeRateChange, func(offer aman.QueueOffer) bool { return offer.Callsign == "RATE-TARGET" }))
	rateInput.Policies = []sequence.Policy{queuePolicy("A", start, 30)}
	recomputed, err := sequence.CalculateQueueOffers(rateInput, sequence.QueueOfferConfig{Validity: time.Minute}, start.Add(-time.Minute))
	require.NoError(t, err)
	require.False(t, slices.ContainsFunc(recomputed, func(offer aman.QueueOffer) bool { return offer.Callsign == "RATE-TARGET" }), "the lower rate increases both adjacent base intervals")
}

func TestQueueOffersRejectStaleRevisionAndReplayDeterministically(t *testing.T) {
	start := testTime()
	input := sequence.Input{Revision: 11, Policies: []sequence.Policy{queuePolicy("B", start, 60), queuePolicy("A", start, 60)}, Flights: []sequence.Flight{
		queueFlight("B1", "B", start, "M", 1, start), queueFlight("B2", "B", start, "M", 2, start.Add(time.Minute)),
		queueFlight("A1", "A", start, "M", 1, start), queueFlight("A2", "A", start, "M", 2, start.Add(time.Minute)),
	}}
	bindQueueRevision(&input)
	config := sequence.QueueOfferConfig{Validity: time.Minute}
	at := start.Add(-time.Minute)

	first, err := sequence.CalculateQueueOffers(input, config, at)
	require.NoError(t, err)
	encodedInput, err := json.Marshal(input)
	require.NoError(t, err)
	var restored sequence.Input
	require.NoError(t, json.Unmarshal(encodedInput, &restored))
	slices.Reverse(restored.Policies)
	slices.Reverse(restored.Flights)
	second, err := sequence.CalculateQueueOffers(restored, config, at)
	require.NoError(t, err)
	firstJSON, err := json.Marshal(first)
	require.NoError(t, err)
	secondJSON, err := json.Marshal(second)
	require.NoError(t, err)
	require.Equal(t, string(firstJSON), string(secondJSON))

	restored.Flights[0].CurrentSlot.Revision--
	_, err = sequence.CalculateQueueOffers(restored, config, at)
	require.ErrorContains(t, err, "stale")
}

func TestQueueOfferProjectionPersistsWithOneAirportRevision(t *testing.T) {
	start := testTime()
	input := sequence.Input{Revision: 12, Policies: []sequence.Policy{queuePolicy("A", start, 60)}, Flights: []sequence.Flight{
		queueFlight("LEAD", "A", start, "M", 1, start),
		queueFlight("TARGET", "A", start, "M", 2, start.Add(time.Minute)),
	}}
	bindQueueRevision(&input)
	generatedAt := start.Add(-time.Minute)
	state := queueState(input, generatedAt)

	projected, err := sequence.ProjectQueueOffers(state, input, sequence.QueueOfferConfig{Validity: 30 * time.Second}, generatedAt)
	require.NoError(t, err)
	require.Len(t, projected.Flights[1].QueueOffers, 1)
	require.Equal(t, projected.Revision, projected.Flights[1].QueueOffers[0].AirportRevision)
	require.Equal(t, projected.Revision, projected.Flights[1].QueueOffers[0].CandidateSlot.Revision)

	encoded, err := json.Marshal(projected)
	require.NoError(t, err)
	var restored aman.AirportState
	require.NoError(t, json.Unmarshal(encoded, &restored))
	require.NoError(t, restored.Validate())
	require.Equal(t, projected, restored)

	input.Revision--
	_, err = sequence.ProjectQueueOffers(state, input, sequence.QueueOfferConfig{Validity: time.Minute}, generatedAt)
	var domainError *aman.DomainError
	require.ErrorAs(t, err, &domainError)
	require.Equal(t, aman.ErrorRevisionConflict, domainError.Class)
}

func TestQueueOfferProjectionIgnoresDesequencedPersistedSlot(t *testing.T) {
	start := testTime()
	input := sequence.Input{Revision: 7, Policies: []sequence.Policy{queuePolicy("A", start, 60)}, Flights: []sequence.Flight{
		queueFlight("ACTIVE", "A", start, "M", 1, start),
	}}
	bindQueueRevision(&input)
	state := queueState(input, start.Add(-time.Minute))
	desequenced := state.Flights[0]
	desequenced.Callsign = "DSEQ"
	desequenced.Callsign = "DSEQ"
	desequenced.SequenceDisposition = aman.SequenceDispositionDesequenced
	desequenced.QueueOffers = []aman.QueueOffer{{Callsign: desequenced.Callsign}}
	state.Flights = append([]aman.AMANFlight{desequenced}, state.Flights...)

	projected, err := sequence.ProjectQueueOffers(state, input, sequence.QueueOfferConfig{Validity: time.Minute}, start.Add(-time.Minute))

	require.NoError(t, err)
	require.Len(t, projected.Flights, 2)
	require.Equal(t, desequenced.Slot, projected.Flights[0].Slot, "projection must preserve DSEQ operational state")
	require.Empty(t, projected.Flights[0].QueueOffers, "stale DSEQ offers must not re-enter allocation")
}

func TestCoordinatorRecomputesQueueOffersInChangedSlotRevision(t *testing.T) {
	start := testTime()
	input := sequence.Input{Revision: 12, Policies: []sequence.Policy{queuePolicy("A", start, 60)}, Flights: []sequence.Flight{
		queueFlight("LEAD", "A", start, "M", 1, start),
		queueFlight("TARGET", "A", start, "M", 2, start.Add(time.Minute)),
	}}
	bindQueueRevision(&input)
	initial, err := sequence.ProjectQueueOffers(queueState(input, start.Add(-2*time.Minute)), input, sequence.QueueOfferConfig{Validity: time.Minute}, start.Add(-2*time.Minute))
	require.NoError(t, err)
	require.Len(t, initial.Flights[1].QueueOffers, 1)

	repository := newCoordinatorRepository(initial)
	publisher := &recordingPublisher{repository: repository}
	coordinator, err := sequence.NewCoordinator(sequence.CoordinatorDependencies{
		States: repository, Outcomes: repository, Committer: repository, Publisher: publisher,
		Now: func() time.Time { return start.Add(-30 * time.Second) },
	})
	require.NoError(t, err)
	metadata := aman.CommandMetadata{CommandID: "rate-recompute", ExpectedRevision: input.Revision}
	result, err := coordinator.ExecuteCommand(context.Background(), "EKCH", metadata, func(state aman.AirportState) (sequence.CommandChange, error) {
		state.Flights[1].Slot.Time = start.Add(2 * time.Minute)
		updatedInput := input
		updatedInput.Flights = slices.Clone(input.Flights)
		for index := range updatedInput.Flights {
			updatedInput.Flights[index].CurrentSlot = cloneQueueSlot(input.Flights[index].CurrentSlot)
		}
		updatedInput.Flights[1].CurrentSlot.Time = start.Add(2 * time.Minute)
		change := commandChange(state, true)
		change.QueueOffers = &sequence.QueueOfferCalculation{Input: updatedInput, Config: sequence.QueueOfferConfig{Validity: time.Minute}}
		return change, nil
	})
	require.NoError(t, err)
	require.Equal(t, aman.SequenceRevision(13), result.State.Revision)
	require.Len(t, result.State.Flights[1].QueueOffers, 1)
	offer := result.State.Flights[1].QueueOffers[0]
	require.Equal(t, result.State.Revision, offer.AirportRevision)
	require.Equal(t, result.State.Revision, offer.CandidateSlot.Revision)
	require.Equal(t, result.State.Revision, result.State.Flights[1].Slot.Revision)
	require.Equal(t, result.State, repository.current())
	require.Equal(t, 1, publisher.calls())
}

func TestCoordinatorSkipsOffersOnlyOnRunwayWithEqualCommittedTimes(t *testing.T) {
	start := testTime()
	input := sequence.Input{Revision: 12, Policies: []sequence.Policy{queuePolicy("A", start, 60), queuePolicy("B", start, 60)}, Flights: []sequence.Flight{
		queueFlight("A-LEAD", "A", start, "M", 1, start),
		queueFlight("A-TIED", "A", start, "M", 2, start),
		queueFlight("A-TARGET", "A", start, "M", 3, start.Add(time.Minute)),
		queueFlight("B-LEAD", "B", start, "M", 1, start),
		queueFlight("B-TARGET", "B", start, "M", 2, start.Add(time.Minute)),
	}}
	bindQueueRevision(&input)
	repository := newCoordinatorRepository(queueState(input, start.Add(-2*time.Minute)))
	publisher := &recordingPublisher{repository: repository}
	coordinator, err := sequence.NewCoordinator(sequence.CoordinatorDependencies{
		States: repository, Outcomes: repository, Committer: repository, Publisher: publisher,
		Now: func() time.Time { return start.Add(-30 * time.Second) },
	})
	require.NoError(t, err)
	result, err := coordinator.ExecuteCommand(t.Context(), "EKCH", aman.CommandMetadata{CommandID: "other-runway", ExpectedRevision: input.Revision}, func(state aman.AirportState) (sequence.CommandChange, error) {
		updated := input
		updated.Flights = slices.Clone(input.Flights)
		slot := *updated.Flights[4].CurrentSlot
		slot.Time = start.Add(2 * time.Minute)
		updated.Flights[4].CurrentSlot, state.Flights[4].Slot = &slot, cloneQueueSlot(&slot)
		change := commandChange(state, true)
		change.QueueOffers = &sequence.QueueOfferCalculation{Input: updated, Config: sequence.QueueOfferConfig{Validity: time.Minute}}
		return change, nil
	})
	require.NoError(t, err)
	require.Equal(t, aman.SequenceRevision(13), result.State.Revision)
	for _, flight := range result.State.Flights[:3] {
		require.Empty(t, flight.QueueOffers)
	}
	require.Equal(t, start, result.State.Flights[0].Slot.Time)
	require.Equal(t, start, result.State.Flights[1].Slot.Time)
	require.Len(t, result.State.Flights[4].QueueOffers, 1)
	require.Equal(t, aman.RunwayGroupID("B"), result.State.Flights[4].QueueOffers[0].RunwayGroupID)
	require.Equal(t, result.State.Revision, result.State.Flights[4].QueueOffers[0].AirportRevision)
	require.Equal(t, 1, publisher.calls())
}

func TestVacantSlotAutomaticallyPromotesFirstEligibleQueuedFlight(t *testing.T) {
	start := testTime()
	target := queueFlight("SECOND", "A", start.Add(time.Minute), "M", 3, start.Add(2*time.Minute))
	target.ProtectCurrentSlot = true
	input := sequence.Input{Revision: 20, Policies: []sequence.Policy{queuePolicy("A", start, 60)}, Flights: []sequence.Flight{
		queueFlight("LEAD", "A", start, "M", 1, start),
		target,
	}}
	bindQueueRevision(&input)
	candidate := aman.Slot{Time: start.Add(time.Minute), RunwayGroupID: "A", Sequence: 2, Revision: input.Revision, Reason: "rate_wtc"}
	offers := []aman.QueueOffer{
		{Callsign: "NO-LONGER-ELIGIBLE", RunwayGroupID: "A", CandidateSlot: candidate, QueuePosition: 1, ExpiresAt: candidate.Time, AirportRevision: input.Revision, Reason: aman.QueueOfferEarlierOccupiedSlot},
		{Callsign: "SECOND", RunwayGroupID: "A", CandidateSlot: candidate, QueuePosition: 2, ExpiresAt: candidate.Time, AirportRevision: input.Revision, Reason: aman.QueueOfferEarlierOccupiedSlot},
	}

	result, promotions, err := sequence.GenerateWithVacancyPromotions(input, offers, start)
	require.NoError(t, err)
	promoted := candidate
	promoted.Reason = string(sequence.ReasonQueuePromotion)
	require.Equal(t, []sequence.VacancyPromotion{{Callsign: "SECOND", From: *input.Flights[1].CurrentSlot, To: promoted}}, promotions)
	entry := candidateEntry(result, "SECOND")
	require.Equal(t, candidate.Time, entry.Time)
	require.Equal(t, sequence.ReasonQueuePromotion, entry.Reason)
	require.Equal(t, 2, entry.Sequence)
}

func TestStableFlightCompactsIntoEmptyOpportunityWithoutPriorOffer(t *testing.T) {
	start := testTime()
	lead := queueFlight("LEAD", "A", start, "M", 1, start)
	lead.ProtectCurrentSlot = true
	target := queueFlight("TARGET", "A", start.Add(time.Minute), "M", 4, start.Add(3*time.Minute))
	target.ProtectCurrentSlot = true
	input := sequence.Input{Revision: 30, Policies: []sequence.Policy{queuePolicy("A", start, 60)}, Flights: []sequence.Flight{lead, target}}
	bindQueueRevision(&input)

	result, promotions, err := sequence.GenerateWithVacancyPromotions(input, nil, start)
	require.NoError(t, err)
	require.Equal(t, start.Add(time.Minute), candidateEntry(result, target.Callsign).Time)
	require.Equal(t, sequence.ReasonQueuePromotion, candidateEntry(result, target.Callsign).Reason)
	require.Equal(t, []sequence.VacancyPromotion{{
		Callsign: target.Callsign,
		From:     *target.CurrentSlot,
		To: aman.Slot{
			Time: start.Add(time.Minute), RunwayGroupID: "A", Sequence: 2,
			Revision: input.Revision, Reason: string(sequence.ReasonQueuePromotion),
		},
	}}, promotions)
}

func TestStableCompactionSkipsPastAndPhysicallyUnreachableSlots(t *testing.T) {
	start := testTime()
	target := queueFlight("TARGET", "A", start.Add(time.Minute), "M", 7, start.Add(6*time.Minute))
	target.ProtectCurrentSlot = true
	physicalETA := start.Add(4*time.Minute + time.Nanosecond)
	target.PromotionNotBefore = &physicalETA
	input := sequence.Input{Revision: 34, Policies: []sequence.Policy{queuePolicy("A", start, 60)}, Flights: []sequence.Flight{target}}
	bindQueueRevision(&input)

	result, promotions, err := sequence.GenerateWithVacancyPromotions(input, nil, start.Add(3*time.Minute))
	require.NoError(t, err)
	require.Len(t, promotions, 1)
	require.Equal(t, start.Add(5*time.Minute), candidateEntry(result, target.Callsign).Time)

	input.Flights[0].PromotionNotBefore = nil
	result, promotions, err = sequence.GenerateWithVacancyPromotions(input, nil, start.Add(4*time.Minute))
	require.NoError(t, err)
	require.Len(t, promotions, 1)
	require.Equal(t, start.Add(5*time.Minute), candidateEntry(result, target.Callsign).Time,
		"an elapsed opportunity cannot be promoted even when the operational TETA is older")
}

func TestStableCompactionCannotOvertakeStableFlightBehindUnstableNeighbor(t *testing.T) {
	start := testTime()
	policy := queuePolicy("A", start, 60)
	policy.EarlyTolerance = 0
	unstable := queueFlight("UNSTABLE", "A", start.Add(time.Minute), "M", 1, start.Add(time.Minute))
	unstable.State = aman.StateUnstable
	earlier := queueFlight("EARLIER", "A", start.Add(2*time.Minute), "M", 2, start.Add(2*time.Minute))
	earlier.ProtectCurrentSlot = true
	target := queueFlight("TARGET", "A", start, "M", 3, start.Add(4*time.Minute))
	target.ProtectCurrentSlot = true
	input := sequence.Input{Revision: 35, Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{target, earlier, unstable}}
	bindQueueRevision(&input)

	result, promotions, err := sequence.GenerateWithVacancyPromotions(input, nil, start)
	require.NoError(t, err)
	require.Len(t, promotions, 1)
	require.Equal(t, start.Add(3*time.Minute), candidateEntry(result, target.Callsign).Time)
	require.Equal(t, []aman.Callsign{"UNSTABLE", "EARLIER", "TARGET"}, entryIDs(result))
}

func TestStableCompactionPreservesRelativeOrderAndCascadesForward(t *testing.T) {
	start := testTime()
	lead := queueFlight("LEAD", "A", start, "M", 1, start)
	lead.ProtectCurrentSlot = true
	first := queueFlight("FIRST", "A", start.Add(time.Minute), "M", 4, start.Add(3*time.Minute))
	first.ProtectCurrentSlot = true
	second := queueFlight("SECOND", "A", start.Add(time.Minute), "M", 5, start.Add(4*time.Minute))
	second.ProtectCurrentSlot = true
	input := sequence.Input{Revision: 31, Policies: []sequence.Policy{queuePolicy("A", start, 60)}, Flights: []sequence.Flight{second, lead, first}}
	bindQueueRevision(&input)

	result, promotions, err := sequence.GenerateWithVacancyPromotions(input, nil, start)
	require.NoError(t, err)
	require.Len(t, promotions, 2)
	require.Equal(t, start.Add(time.Minute), candidateEntry(result, first.Callsign).Time)
	require.Equal(t, start.Add(2*time.Minute), candidateEntry(result, second.Callsign).Time)
	require.Equal(t, []aman.Callsign{"LEAD", "FIRST", "SECOND"}, entryIDs(result))
}

func TestStableCompactionDoesNotCrossFrozenBoundary(t *testing.T) {
	start := testTime()
	frozenAt := start.Add(-time.Minute)
	frozenTETA := start.Add(2 * time.Minute)
	barrier := queueFlight("BARRIER", "A", frozenTETA, "M", 3, frozenTETA)
	barrier.FreezeReason = aman.FreezeManual
	barrier.FrozenAt = &frozenAt
	barrier.FrozenOperationalTETA = &frozenTETA
	barrier.CapturedSlot = barrier.CurrentSlot
	target := queueFlight("TARGET", "A", start.Add(time.Minute), "M", 5, start.Add(4*time.Minute))
	target.ProtectCurrentSlot = true
	input := sequence.Input{Revision: 32, Policies: []sequence.Policy{queuePolicy("A", start, 60)}, Flights: []sequence.Flight{target, barrier}}
	bindQueueRevision(&input)

	result, promotions, err := sequence.GenerateWithVacancyPromotions(input, nil, start)
	require.NoError(t, err)
	require.Len(t, promotions, 1)
	require.Equal(t, start.Add(3*time.Minute), candidateEntry(result, target.Callsign).Time)
	require.Equal(t, frozenTETA, candidateEntry(result, barrier.Callsign).Time)
}

func TestSuperstableFlightMayPromoteEarlierWithoutCrossingProtection(t *testing.T) {
	start := testTime()
	frozenAt := start.Add(-time.Minute)
	lead := queueFlight("LEAD", "A", start, "M", 1, start)
	lead.ProtectCurrentSlot = true
	target := queueFlight("TARGET", "A", start.Add(time.Minute), "M", 4, start.Add(3*time.Minute))
	target.FreezeReason = aman.FreezeSuperstable
	target.FrozenAt = &frozenAt
	frozenTETA := target.OperationalTETA
	target.FrozenOperationalTETA = &frozenTETA
	target.CapturedSlot = target.CurrentSlot
	input := sequence.Input{Revision: 33, Policies: []sequence.Policy{queuePolicy("A", start, 60)}, Flights: []sequence.Flight{target, lead}}
	bindQueueRevision(&input)

	result, promotions, err := sequence.GenerateWithVacancyPromotions(input, nil, start)
	require.NoError(t, err)
	require.Len(t, promotions, 1)
	require.Equal(t, start.Add(time.Minute), candidateEntry(result, target.Callsign).Time)
	require.Equal(t, sequence.ReasonFreezeSuperstable, candidateEntry(result, target.Callsign).Reason)
}

func TestVacancyCompactionDoesNotDeadlockOnRetroactiveHoldingPriority(t *testing.T) {
	for _, sameHold := range []bool{false, true} {
		t.Run(fmt.Sprintf("same hold %v", sameHold), func(t *testing.T) {
			start := testTime()
			lead := queueFlight("LEAD", "A", start, "M", 1, start)
			lead.ProtectCurrentSlot = true
			incoming := queueFlight("COMMITTED", "A", start.Add(3*time.Minute), "M", 2, start.Add(30*time.Minute))
			incoming.ProtectCurrentSlot = true
			incoming.PromotionNotBefore = &incoming.OperationalTETA
			incoming.HoldingQueueID = "HOLD-B"
			arrives := start.Add(5 * time.Minute)
			incoming.HoldingQueueTime, incoming.ArrivalQueueTime = &arrives, &arrives
			held := queueFlight("HELD", "A", start.Add(4*time.Minute), "M", 3, start.Add(40*time.Minute))
			held.ProtectCurrentSlot, held.HoldingSlotProtected, held.HoldingQueueID = true, true, "HOLD-A"
			held.PromotionNotBefore = &held.OperationalTETA
			entered := start.Add(-time.Minute)
			held.HoldingQueueTime, held.ActiveHoldingSince, held.ArrivalQueueTime = &entered, &entered, &entered
			if sameHold {
				incoming.HoldingQueueID = held.HoldingQueueID
			}
			fresh := queueFlight("NEW", "A", start.Add(2*time.Minute), "M", 4, start.Add(2*time.Minute))
			fresh.State, fresh.CurrentSlot, fresh.HoldingQueueID = aman.StateUnstable, nil, "HOLD-C"
			fresh.ArrivalQueueTime = &arrives
			input := sequence.Input{Revision: 33, Policies: []sequence.Policy{queuePolicy("A", start, 60)}, Flights: []sequence.Flight{fresh, held, incoming, lead}}
			bindQueueRevision(&input)
			result, promotions, err := sequence.GenerateWithVacancyPromotions(input, nil, start)
			require.NoError(t, err)
			require.False(t, result.HasConflicts())
			require.Len(t, promotions, 2)
			require.Equal(t, start.Add(3*time.Minute), candidateEntry(result, incoming.Callsign).Time)
			require.Equal(t, start.Add(4*time.Minute), candidateEntry(result, held.Callsign).Time)
			require.Equal(t, start.Add(5*time.Minute), candidateEntry(result, fresh.Callsign).Time, "a new arrival must still follow the occupied hold")
		})
	}
}

func TestVacancyCreatedByBaselineResequencePromotesQueuedStableFlight(t *testing.T) {
	start := testTime()
	lead := queueFlight("LEAD", "A", start, "M", 1, start)
	lead.ProtectCurrentSlot = true
	occupant := queueFlight("MOVES-LATER", "A", start.Add(3*time.Minute), "M", 2, start.Add(time.Minute))
	occupant.State = aman.StateUnstable
	target := queueFlight("TARGET", "A", start.Add(time.Minute), "M", 3, start.Add(2*time.Minute))
	target.ProtectCurrentSlot = true
	input := sequence.Input{Revision: 24, Policies: []sequence.Policy{queuePolicy("A", start, 60)}, Flights: []sequence.Flight{lead, occupant, target}}
	bindQueueRevision(&input)
	candidate := aman.Slot{Time: start.Add(time.Minute), RunwayGroupID: "A", Sequence: 2, Revision: input.Revision, Reason: "rate_wtc"}
	offer := aman.QueueOffer{Callsign: target.Callsign, RunwayGroupID: "A", CandidateSlot: candidate, QueuePosition: 1, ExpiresAt: candidate.Time, AirportRevision: input.Revision, Reason: aman.QueueOfferEarlierOccupiedSlot}

	result, promotions, err := sequence.GenerateWithVacancyPromotions(input, []aman.QueueOffer{offer}, start)
	require.NoError(t, err)
	require.Len(t, promotions, 1)
	require.Equal(t, target.Callsign, promotions[0].Callsign)
	require.Equal(t, candidate.Time, candidateEntry(result, target.Callsign).Time)
	require.Equal(t, start.Add(3*time.Minute), candidateEntry(result, occupant.Callsign).Time)
}

func TestVacancyPromotionRejectsOfferOutsideCurrentRateGrid(t *testing.T) {
	start := testTime()
	lead := queueFlight("LEAD", "A", start, "M", 1, start)
	lead.ProtectCurrentSlot = true
	target := queueFlight("TARGET", "A", start.Add(time.Minute), "M", 3, start.Add(3*time.Minute))
	target.State = aman.StateUnstable
	target.ProtectCurrentSlot = true
	input := sequence.Input{Revision: 25, Policies: []sequence.Policy{queuePolicy("A", start, 40)}, Flights: []sequence.Flight{lead, target}}
	bindQueueRevision(&input)
	candidate := aman.Slot{Time: start.Add(time.Minute), RunwayGroupID: "A", Sequence: 2, Revision: input.Revision, Reason: "rate_wtc"}
	offer := aman.QueueOffer{Callsign: target.Callsign, RunwayGroupID: "A", CandidateSlot: candidate, QueuePosition: 1, ExpiresAt: candidate.Time, AirportRevision: input.Revision, Reason: aman.QueueOfferEarlierOccupiedSlot}

	result, promotions, err := sequence.GenerateWithVacancyPromotions(input, []aman.QueueOffer{offer}, start)
	require.NoError(t, err)
	require.Empty(t, promotions)
	require.Equal(t, target.CurrentSlot.Time, candidateEntry(result, target.Callsign).Time)
}

func TestVacancyPromotionReportsFinalRenumberedSlot(t *testing.T) {
	start := testTime()
	target := queueFlight("TARGET", "A", start.Add(time.Minute), "M", 3, start.Add(2*time.Minute))
	target.ProtectCurrentSlot = true
	input := sequence.Input{Revision: 26, Policies: []sequence.Policy{queuePolicy("A", start, 60)}, Flights: []sequence.Flight{target}}
	bindQueueRevision(&input)
	candidate := aman.Slot{Time: start.Add(time.Minute), RunwayGroupID: "A", Sequence: 2, Revision: input.Revision, Reason: "rate_wtc"}
	offer := aman.QueueOffer{Callsign: target.Callsign, RunwayGroupID: "A", CandidateSlot: candidate, QueuePosition: 1, ExpiresAt: candidate.Time, AirportRevision: input.Revision, Reason: aman.QueueOfferEarlierOccupiedSlot}

	result, promotions, err := sequence.GenerateWithVacancyPromotions(input, []aman.QueueOffer{offer}, start)
	require.NoError(t, err)
	require.Len(t, promotions, 1)
	entry := candidateEntry(result, target.Callsign)
	require.Equal(t, 1, entry.Sequence)
	require.Equal(t, entry.Sequence, promotions[0].To.Sequence)
	require.Equal(t, string(entry.Reason), promotions[0].To.Reason)
}

func TestVacancyPromotionRejectsRunwayGapOpportunity(t *testing.T) {
	start := testTime()
	policy := queuePolicy("A", start, 60)
	policy.Gaps = []sequence.Gap{{Start: start.Add(time.Minute), End: start.Add(2 * time.Minute)}}
	lead := queueFlight("LEAD", "A", start, "M", 1, start)
	target := queueFlight("TARGET", "A", start.Add(time.Minute), "M", 3, start.Add(2*time.Minute))
	target.ProtectCurrentSlot = true
	input := sequence.Input{Revision: 27, Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{lead, target}}
	bindQueueRevision(&input)
	candidate := aman.Slot{Time: start.Add(time.Minute), RunwayGroupID: "A", Sequence: 2, Revision: input.Revision, Reason: "rate_wtc"}
	offer := aman.QueueOffer{Callsign: target.Callsign, RunwayGroupID: "A", CandidateSlot: candidate, QueuePosition: 1, ExpiresAt: candidate.Time, AirportRevision: input.Revision, Reason: aman.QueueOfferEarlierOccupiedSlot}

	result, promotions, err := sequence.GenerateWithVacancyPromotions(input, []aman.QueueOffer{offer}, start)
	require.NoError(t, err)
	require.Empty(t, promotions)
	require.Equal(t, target.CurrentSlot.Time, candidateEntry(result, target.Callsign).Time)
}

func TestVacancyPromotionPreservesStableOrderAndProtectedBoundaries(t *testing.T) {
	start := testTime()
	frozenAt := start.Add(-time.Minute)
	frozenTETA := start.Add(2 * time.Minute)
	lead := queueFlight("LEAD", "A", start, "M", 1, start)
	protected := queueFlight("PROTECTED", "A", frozenTETA, "M", 3, frozenTETA)
	protected.FreezeReason = aman.FreezeManual
	protected.FrozenAt = &frozenAt
	protected.FrozenOperationalTETA = &frozenTETA
	protected.CapturedSlot = protected.CurrentSlot
	target := queueFlight("TARGET", "A", start.Add(time.Minute), "M", 4, start.Add(3*time.Minute))
	target.ProtectCurrentSlot = true
	input := sequence.Input{Revision: 21, Policies: []sequence.Policy{queuePolicy("A", start, 60)}, Flights: []sequence.Flight{lead, protected, target}}
	bindQueueRevision(&input)
	candidate := aman.Slot{Time: start.Add(time.Minute), RunwayGroupID: "A", Sequence: 2, Revision: input.Revision, Reason: "rate_wtc"}
	offer := aman.QueueOffer{Callsign: "TARGET", RunwayGroupID: "A", CandidateSlot: candidate, QueuePosition: 1, ExpiresAt: candidate.Time, AirportRevision: input.Revision, Reason: aman.QueueOfferEarlierOccupiedSlot}

	result, promotions, err := sequence.GenerateWithVacancyPromotions(input, []aman.QueueOffer{offer}, start)
	require.NoError(t, err)
	require.Empty(t, promotions)
	require.Equal(t, target.CurrentSlot.Time, candidateEntry(result, "TARGET").Time)
	require.Equal(t, protected.CurrentSlot.Time, candidateEntry(result, "PROTECTED").Time)

	// Without the freeze, both Stable flights compact while retaining their
	// committed relative order.
	protected.FreezeReason = aman.FreezeNone
	protected.FrozenAt, protected.FrozenOperationalTETA, protected.CapturedSlot = nil, nil, nil
	protected.ProtectCurrentSlot = true
	input.Flights = []sequence.Flight{lead, protected, target}
	bindQueueRevision(&input)
	result, promotions, err = sequence.GenerateWithVacancyPromotions(input, []aman.QueueOffer{offer}, start)
	require.NoError(t, err)
	require.Len(t, promotions, 2)
	require.Equal(t, start.Add(time.Minute), candidateEntry(result, "PROTECTED").Time)
	require.Equal(t, start.Add(2*time.Minute), candidateEntry(result, "TARGET").Time)
	require.Equal(t, []aman.Callsign{"LEAD", "PROTECTED", "TARGET"}, entryIDs(result))
}

func TestVacancyPromotionRejectsStaleCrossRunwayTooEarlyAndFrozenOffers(t *testing.T) {
	start := testTime()
	policyA, policyB := queuePolicy("A", start, 60), queuePolicy("B", start, 60)
	target := queueFlight("TARGET", "A", start.Add(2*time.Minute), "M", 3, start.Add(3*time.Minute))
	target.State = aman.StateUnstable
	target.ProtectCurrentSlot = true
	input := sequence.Input{Revision: 22, Policies: []sequence.Policy{policyA, policyB}, Flights: []sequence.Flight{
		queueFlight("LEAD", "A", start, "M", 1, start), target,
	}}
	bindQueueRevision(&input)
	base := aman.QueueOffer{
		Callsign: "TARGET", RunwayGroupID: "A",
		CandidateSlot: aman.Slot{Time: start.Add(time.Minute), RunwayGroupID: "A", Sequence: 2, Revision: input.Revision, Reason: "rate_wtc"},
		QueuePosition: 1, ExpiresAt: start.Add(time.Minute), AirportRevision: input.Revision, Reason: aman.QueueOfferEarlierOccupiedSlot,
	}
	tests := []struct {
		name   string
		mutate func(*aman.QueueOffer, *sequence.Input)
	}{
		{name: "stale revision", mutate: func(offer *aman.QueueOffer, _ *sequence.Input) { offer.AirportRevision-- }},
		{name: "cross runway", mutate: func(offer *aman.QueueOffer, _ *sequence.Input) {
			offer.RunwayGroupID, offer.CandidateSlot.RunwayGroupID = "B", "B"
		}},
		{name: "too early", mutate: func(_ *aman.QueueOffer, input *sequence.Input) { input.Policies[0].EarlyTolerance = 30 * time.Second }},
		{name: "manual freeze", mutate: func(_ *aman.QueueOffer, input *sequence.Input) {
			at, teta := start.Add(-time.Minute), input.Flights[1].OperationalTETA
			input.Flights[1].FreezeReason, input.Flights[1].FrozenAt, input.Flights[1].FrozenOperationalTETA = aman.FreezeManual, &at, &teta
			input.Flights[1].CapturedSlot = input.Flights[1].CurrentSlot
		}},
		{name: "Superstable freeze", mutate: func(_ *aman.QueueOffer, input *sequence.Input) {
			at, teta := start.Add(-time.Minute), input.Flights[1].OperationalTETA
			input.Flights[1].FreezeReason, input.Flights[1].FrozenAt, input.Flights[1].FrozenOperationalTETA = aman.FreezeSuperstable, &at, &teta
			input.Flights[1].CapturedSlot = input.Flights[1].CurrentSlot
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			candidateInput := input
			candidateInput.Policies = slices.Clone(input.Policies)
			candidateInput.Flights = slices.Clone(input.Flights)
			offer := base
			test.mutate(&offer, &candidateInput)
			result, promotions, err := sequence.GenerateWithVacancyPromotions(candidateInput, []aman.QueueOffer{offer}, start)
			require.NoError(t, err)
			require.Empty(t, promotions)
			require.Equal(t, target.CurrentSlot.Time, candidateEntry(result, "TARGET").Time)
		})
	}
}

func TestVacancyPromotionRecoversIndependentMoveAfterBatchConflict(t *testing.T) {
	input, offer, start := vacancyInputWithConflictingOffer()
	bridge, follower := input.Flights[1], input.Flights[3]

	result, promotions, err := sequence.GenerateWithVacancyPromotions(input, []aman.QueueOffer{offer}, start)
	require.NoError(t, err)
	require.False(t, result.HasConflicts())
	require.Equal(t, bridge.CurrentSlot.Time, candidateEntry(result, bridge.Callsign).Time)
	require.Equal(t, follower.OperationalTETA, candidateEntry(result, follower.Callsign).Time)
	require.Len(t, promotions, 1)
	require.Equal(t, follower.Callsign, promotions[0].Callsign)
	require.NotContains(t, result.Operations, sequence.Operation{Callsign: bridge.Callsign, Kind: "vacancy_promotion"})
}

func TestVacancyPromotionRecoversCrossFeederGapFillOnAnotherRunway(t *testing.T) {
	input, offer, at := vacancyInputWithConflictingOffer()
	gap, _ := starGapInput()
	gap.Policies[0].RunwayGroupID = "B"
	for i := range gap.Flights {
		flight := &gap.Flights[i]
		flight.RunwayGroupID = "B"
		flight.CurrentSlot.RunwayGroupID = "B"
		flight.CapturedSlot.RunwayGroupID = "B"
	}
	input.Policies = append(input.Policies, gap.Policies...)
	input.Flights = append(input.Flights, gap.Flights...)

	result, promotions, err := sequence.GenerateWithVacancyPromotions(input, []aman.QueueOffer{offer}, at)
	require.NoError(t, err)
	require.False(t, result.HasConflicts())
	require.Equal(t, input.Flights[1].CurrentSlot.Time, entryFor(t, result, "BRIDGE").Time)
	require.Equal(t, input.Flights[3].OperationalTETA, entryFor(t, result, "FOLLOWER").Time)
	require.Equal(t, at.Add(12*time.Minute), entryFor(t, result, "CTN480").Time)
	require.Equal(t, gap.Flights[1].CurrentSlot.Time, entryFor(t, result, "FIN3WR").Time)
	require.Len(t, promotions, 2)
	require.Equal(t, aman.Callsign("CTN480"), promotions[1].Callsign)
	require.Contains(t, result.Operations, sequence.Operation{Callsign: "CTN480", Kind: "gap_fill"})
}

func TestVacancyPromotionRecoversDependentMovesOnAnotherRunway(t *testing.T) {
	input, conflictingOffer, at := vacancyInputWithConflictingOffer()
	other, _, _ := vacancyInputWithConflictingOffer()
	group := aman.RunwayGroupID("B")
	other.Policies[0].RunwayGroupID = group
	for i := range other.Flights {
		flight := &other.Flights[i]
		flight.Callsign = "B-" + flight.Callsign
		flight.RunwayGroupID = group
		flight.CurrentSlot.RunwayGroupID = group
	}
	bridge, follower := &other.Flights[1], &other.Flights[3]
	follower.State = aman.StateUnstable
	follower.OperationalTETA = bridge.CurrentSlot.Time
	expiry := at.Add(time.Minute)
	advanceBridge := queueOffer(bridge.Callsign, group, 1, bridge.OperationalTETA, 1, input.Revision, expiry)
	replaceBridge := queueOffer(follower.Callsign, group, 2, bridge.CurrentSlot.Time, 1, input.Revision, expiry)
	input.Policies = append(input.Policies, other.Policies...)
	input.Flights = append(input.Flights, other.Flights...)

	// On B, moving the bridge only works if its replacement keeps the
	// same-STAR pair separated. The unrelated conflict on A forces recovery.
	result, promotions, err := sequence.GenerateWithVacancyPromotions(input, []aman.QueueOffer{conflictingOffer, advanceBridge, replaceBridge}, at)
	require.NoError(t, err)
	require.False(t, result.HasConflicts())
	require.Equal(t, input.Flights[1].CurrentSlot.Time, entryFor(t, result, "BRIDGE").Time)
	require.Equal(t, input.Flights[3].OperationalTETA, entryFor(t, result, "FOLLOWER").Time)
	require.Equal(t, advanceBridge.CandidateSlot.Time, entryFor(t, result, bridge.Callsign).Time)
	require.Equal(t, replaceBridge.CandidateSlot.Time, entryFor(t, result, follower.Callsign).Time)
	require.Len(t, promotions, 3)
}

func TestVacancyPromotionKeepsDependentMovesWithRejectedOfferOnSameRunway(t *testing.T) {
	input, invalidOffer, at := vacancyInputWithConflictingOffer()
	later, _, _ := vacancyInputWithConflictingOffer()
	for i := range later.Flights {
		f := &later.Flights[i]
		f.Callsign = "LATER-" + f.Callsign
		f.STARFamily = "LATER-" + f.STARFamily
		f.OperationalTETA = f.OperationalTETA.Add(20 * time.Minute)
		f.CurrentSlot.Time = f.CurrentSlot.Time.Add(20 * time.Minute)
		f.CurrentSlot.Sequence += len(input.Flights)
		f.DemandArrivalAt, f.PromotionNotBefore = &f.OperationalTETA, &f.OperationalTETA
	}
	bridge, follower := &later.Flights[1], &later.Flights[3]
	follower.State, follower.OperationalTETA = aman.StateUnstable, bridge.CurrentSlot.Time
	expiry := at.Add(time.Minute)
	advance := queueOffer(bridge.Callsign, bridge.RunwayGroupID, 5, bridge.OperationalTETA, 1, input.Revision, expiry)
	replace := queueOffer(follower.Callsign, follower.RunwayGroupID, 6, bridge.CurrentSlot.Time, 1, input.Revision, expiry)
	input.Flights = append(input.Flights, later.Flights...)

	// With the first bridge unfilled its old neighbors violate same-STAR
	// spacing. The later bridge and its replacement can still move together.
	result, promotions, err := sequence.GenerateWithVacancyPromotions(input, []aman.QueueOffer{replace, invalidOffer, advance}, at)
	require.NoError(t, err)
	require.False(t, result.HasConflicts())
	require.Equal(t, input.Flights[1].CurrentSlot.Time, entryFor(t, result, "BRIDGE").Time)
	require.Equal(t, advance.CandidateSlot.Time, entryFor(t, result, bridge.Callsign).Time)
	require.Equal(t, replace.CandidateSlot.Time, entryFor(t, result, follower.Callsign).Time)
	require.Len(t, promotions, 3)
}

func TestVacancyPassKeepsValidRepairWithoutPromotions(t *testing.T) {
	now := testTime()
	first, second, repaired := now.Add(2*time.Minute), now.Add(3*time.Minute), now.Add(4*time.Minute)
	in := sequence.Input{
		Revision: 7,
		Policies: []sequence.Policy{queuePolicy("A", now, 30), queuePolicy("B", now, 30)},
		Flights: []sequence.Flight{
			queueFlight("A-LEAD", "A", first, "M", 1, first),
			queueFlight("A-REPAIR", "A", second, "M", 2, second),
			queueFlight("B-LEAD", "B", first, "M", 1, first),
			queueFlight("B-CONFLICT", "B", second, "M", 2, second),
		},
	}
	for i := range in.Flights {
		f := &in.Flights[i]
		f.FreezeReason = aman.FreezeManual
		f.FrozenAt, f.FrozenOperationalTETA = &now, &f.OperationalTETA
		f.CapturedSlot = cloneQueueSlot(f.CurrentSlot)
	}
	// A prior repair pass has updated the capture, but the committed slots
	// still describe the starting sequence on both runways.
	in.Flights[1].CapturedSlot.Time = repaired

	result, promotions, err := sequence.GenerateWithVacancyPromotions(in, nil, now)
	require.NoError(t, err)
	require.Empty(t, promotions)
	require.True(t, result.HasConflicts(), "the original conflict remains visible")
	require.Len(t, result.Warnings, 1)
	require.Equal(t, aman.RunwayGroupID("B"), result.Warnings[0].RunwayGroupID)
	require.Equal(t, repaired, entryFor(t, result, "A-REPAIR").Time)
	require.Equal(t, second, entryFor(t, result, "B-CONFLICT").Time)
	require.True(t, result.CanCommit(), "an independent repair can commit without a vacancy promotion")
}

func vacancyInputWithConflictingOffer() (sequence.Input, aman.QueueOffer, time.Time) {
	start := testTime()
	group := aman.RunwayGroupID("A")
	policy := queuePolicy(group, start, 60)
	policy.SameSTARSpacing = sequence.SameSTARSpacing{Enabled: true, ActivationRatePerHour: 4, MinimumEmptySlots: 2}
	leading := queueFlight("LEADING", group, start.Add(8*time.Minute), "M", 1, start.Add(8*time.Minute))
	bridge := queueFlight("BRIDGE", group, start.Add(6*time.Minute), "M", 2, start.Add(9*time.Minute))
	trailing := queueFlight("TRAILING", group, start.Add(10*time.Minute), "M", 3, start.Add(10*time.Minute))
	follower := queueFlight("FOLLOWER", group, start.Add(11*time.Minute), "M", 4, start.Add(14*time.Minute))
	bridge.State = aman.StateUnstable
	leading.STARFamily, bridge.STARFamily, trailing.STARFamily, follower.STARFamily = "COMMON", "BRIDGE", "COMMON", "FOLLOWER"
	input := sequence.Input{Revision: 7, Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{leading, bridge, trailing, follower}}
	for i := range input.Flights {
		flight := &input.Flights[i]
		flight.ProtectCurrentSlot = true
		flight.DemandArrivalAt = &flight.OperationalTETA
		flight.PromotionNotBefore = &flight.OperationalTETA
	}
	offer := queueOffer(bridge.Callsign, group, 1, start.Add(6*time.Minute), 1, input.Revision, start.Add(time.Minute))
	return input, offer, start
}

func TestVacancyPromotionIsDeterministicAcrossReplay(t *testing.T) {
	start := testTime()
	target := queueFlight("TARGET", "A", start.Add(time.Minute), "M", 3, start.Add(2*time.Minute))
	target.ProtectCurrentSlot = true
	input := sequence.Input{Revision: 23, Policies: []sequence.Policy{queuePolicy("B", start, 60), queuePolicy("A", start, 60)}, Flights: []sequence.Flight{
		queueFlight("B-LEAD", "B", start, "M", 1, start), queueFlight("A-LEAD", "A", start, "M", 1, start), target,
	}}
	bindQueueRevision(&input)
	offer := aman.QueueOffer{
		Callsign: "TARGET", RunwayGroupID: "A", CandidateSlot: aman.Slot{Time: start.Add(time.Minute), RunwayGroupID: "A", Sequence: 2, Revision: input.Revision, Reason: "rate_wtc"},
		QueuePosition: 1, ExpiresAt: start.Add(time.Minute), AirportRevision: input.Revision, Reason: aman.QueueOfferEarlierOccupiedSlot,
	}
	first, firstPromotions, err := sequence.GenerateWithVacancyPromotions(input, []aman.QueueOffer{offer}, start)
	require.NoError(t, err)
	slices.Reverse(input.Policies)
	slices.Reverse(input.Flights)
	second, secondPromotions, err := sequence.GenerateWithVacancyPromotions(input, []aman.QueueOffer{offer}, start)
	require.NoError(t, err)
	require.Equal(t, first, second)
	require.Equal(t, firstPromotions, secondPromotions)
}

func candidateEntry(result sequence.Result, id aman.Callsign) sequence.CandidateEntry {
	for _, entry := range result.Entries {
		if entry.Callsign == id {
			return entry
		}
	}
	return sequence.CandidateEntry{}
}

func queuePolicy(group aman.RunwayGroupID, start time.Time, rate uint32) sequence.Policy {
	return sequence.Policy{
		RunwayGroupID: group, Rates: []sequence.RatePoint{{EffectiveAt: start, ArrivalsPerHour: rate}}, EarlyTolerance: 10 * time.Minute,
		SeparationRules: []sequence.SeparationRule{{Leading: "M", Trailing: "M", Minimum: 0}}, UnknownSeparation: time.Minute,
	}
}

func queueFlight(id aman.Callsign, group aman.RunwayGroupID, teta time.Time, category sequence.WakeCategory, number int, slotTime time.Time) sequence.Flight {
	return sequence.Flight{
		Callsign: id, RunwayGroupID: group, State: aman.StateStable, OperationalTETA: teta, WakeCategory: category, FreezeReason: aman.FreezeNone,
		CurrentSlot: &aman.Slot{Time: slotTime, RunwayGroupID: group, Sequence: number, Revision: 7, Reason: "rate_wtc"},
	}
}

func queueOffer(flightID aman.Callsign, group aman.RunwayGroupID, sequenceNumber int, slotTime time.Time, position int, revision aman.SequenceRevision, expiresAt time.Time) aman.QueueOffer {
	return aman.QueueOffer{
		Callsign: flightID, RunwayGroupID: group,
		CandidateSlot: aman.Slot{Time: slotTime, RunwayGroupID: group, Sequence: sequenceNumber, Revision: revision, Reason: "rate_wtc"},
		QueuePosition: position, ExpiresAt: expiresAt, AirportRevision: revision, Reason: aman.QueueOfferEarlierOccupiedSlot,
	}
}

func bindQueueRevision(input *sequence.Input) {
	for index := range input.Flights {
		if input.Flights[index].CurrentSlot != nil {
			input.Flights[index].CurrentSlot.Revision = input.Revision
		}
		if input.Flights[index].CapturedSlot != nil {
			input.Flights[index].CapturedSlot.Revision = input.Revision
		}
	}
}

func queueState(input sequence.Input, generatedAt time.Time) aman.AirportState {
	state := aman.AirportState{
		Airport: "EKCH", Revision: input.Revision, GeneratedAt: generatedAt, PolicyVersion: "queue-v1", Mode: aman.ModeShadow,
		RunwayGroups: make([]aman.RunwayGroupPolicy, len(input.Policies)), Flights: make([]aman.AMANFlight, len(input.Flights)),
	}
	for index, policy := range input.Policies {
		state.RunwayGroups[index] = aman.RunwayGroupPolicy{ID: policy.RunwayGroupID}
	}
	for index, flight := range input.Flights {
		slot := *flight.CurrentSlot
		state.Flights[index] = aman.AMANFlight{
			Callsign: string(flight.Callsign),
			State:    flight.State, DataStatus: aman.DataFresh, FreezeReason: flight.FreezeReason,
			Slot: &slot, UpdatedAt: generatedAt,
		}
	}
	return state
}

func cloneQueueSlot(slot *aman.Slot) *aman.Slot {
	if slot == nil {
		return nil
	}
	copy := *slot
	return &copy
}

func TestQueueOffersAndVacanciesUseFamilyHoldingActivation(t *testing.T) {
	start := testTime()
	for _, active := range []bool{false, true} {
		input := sequence.Input{Revision: 7, Policies: []sequence.Policy{queuePolicy("A", start, 60)}, STARFamilyPolicies: []sequence.STARFamilyPolicy{{STARFamily: "MONAK", SameSTARSpacing: sequence.SameSTARSpacing{Enabled: true, ActivationRatePerHour: 20, MinimumEmptySlots: 1}}}, Flights: []sequence.Flight{
			queueFlight("LEAD", "A", start, "M", 1, start),
			queueFlight("OCCUPIED", "A", start.Add(time.Minute), "M", 2, start.Add(time.Minute)),
			queueFlight("TARGET", "A", start.Add(time.Minute), "M", 3, start.Add(4*time.Minute)),
		}}
		input.Flights[0].STARFamily = "MONAK"
		input.Flights[2].STARFamily = "MONAK"
		if active {
			input.Flights[0].ActiveHoldingSince = &start
		}
		offers, err := sequence.CalculateQueueOffers(input, sequence.QueueOfferConfig{Validity: time.Minute}, start.Add(-time.Minute))
		require.NoError(t, err)
		found := false
		for _, offer := range offers {
			if offer.Callsign == "TARGET" && offer.CandidateSlot.Sequence == 2 {
				found = true
			}
		}
		require.Equal(t, !active, found, "occupied slot offer must use the family holding trigger")
		input.Flights = []sequence.Flight{input.Flights[0], input.Flights[2]}
		result, _, err := sequence.GenerateWithVacancyPromotions(input, nil, start.Add(-time.Minute))
		require.NoError(t, err)
		want := start.Add(time.Minute)
		if active {
			want = start.Add(2 * time.Minute)
		}
		require.Equal(t, want, entryFor(t, result, "TARGET").Time, "vacancy compaction must use the same activation")
	}
}
