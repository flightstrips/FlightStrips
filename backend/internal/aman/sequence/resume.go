package sequence

import (
	"slices"

	"FlightStrips/internal/aman"
)

// ForRunwayGroup isolates one runway's calculations without modifying the
// full airport input used to validate committed slots.
func (input Input) ForRunwayGroup(group aman.RunwayGroupID) Input {
	input.Policies = slices.DeleteFunc(slices.Clone(input.Policies), func(p Policy) bool { return p.RunwayGroupID != group })
	input.Flights = slices.DeleteFunc(slices.Clone(input.Flights), func(f Flight) bool { return f.RunwayGroupID != group })
	return input
}

// GenerateForResume first replans the selected runway normally. If another
// arrival cannot be allocated, try only the returning flight against the
// published slots, without any exchanges.
func GenerateForResume(input Input, target aman.Callsign) (Result, error) {
	result, err := Generate(input)
	var blocked allocationError
	switch e := err.(type) {
	case allocationError:
		blocked = e
	case noSlotGridError:
		blocked = allocationError(e)
	default:
		return result, err
	}
	if blocked.flight == target || len(input.Policies) != 1 {
		return result, err
	}

	policies, groups, prepErr := prepareInput(input)
	if prepErr != nil {
		return Result{}, prepErr
	}
	policy, flights := policies[blocked.group], groups[blocked.group]
	index := slices.IndexFunc(flights, func(f preparedFlight) bool { return f.Callsign == target })
	if index < 0 || flights[index].CurrentSlot != nil || flights[index].FreezeReason != aman.FreezeNone {
		return Result{}, err
	}
	for _, flight := range flights {
		slot := flight.CurrentSlot
		if flight.FreezeReason != aman.FreezeNone {
			captured := flight.CapturedSlot
			if slot == nil || captured == nil || captured.RunwayGroupID != blocked.group ||
				captured.Sequence < 1 || !validUTC(captured.Time) || !captured.Time.Equal(slot.Time) {
				return Result{}, err
			}
		}
		if slot == nil {
			// Leave unrelated unslotted traffic pending. Never bypass a
			// predecessor without a reservation to sequence behind.
			if orderPrecedes(flight, flights[index]) || HoldingPrecedes(flight.Flight, flights[index].Flight) {
				return Result{}, err
			}
			continue
		}
		if _, closed, _ := policy.blockingClosure(slot.Time); closed || policy.intervalAt(slot.Time) == 0 {
			return Result{}, err
		}
	}

	current := committedHoldingSlotEntries(flights)
	entries, err := allocateMovableFlights(policy, current, flights[index:index+1])
	if err != nil {
		return Result{}, err
	}
	// Inserting an earlier holder must not invalidate an existing release.
	oldIndex := 0
	for i, entry := range entries {
		if entry.flight.Callsign == target {
			continue
		}
		minimum := holdingPlacementNotBefore(policy, entries, &entry.flight, entry.time, i)
		if minimum.After(entry.time) && minimum.After(holdingPlacementNotBefore(policy, current, &entry.flight, entry.time, oldIndex)) {
			return Result{}, allocationError{blocked.group, target}
		}
		oldIndex++
		entries[i].reason = CandidateReason(entry.flight.CurrentSlot.Reason)
	}
	result = insertionResult(input, blocked.group, entries)
	result.Warnings = appendSpacingConflicts(result.Warnings, policy, entries)
	sortWarnings(result.Warnings)
	return result, nil
}
