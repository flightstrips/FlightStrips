package sequence

import (
	"slices"

	"FlightStrips/internal/aman"
)

// CommittedSpacingAllowance captures the spacing conflicts that already exist
// in the committed sequence for comparison with a scoped allocation.
func CommittedSpacingAllowance(input Input) (RetainedSpacing, error) {
	warnings, err := CommittedSpacingWarnings(input)
	if err != nil {
		return RetainedSpacing{}, err
	}
	return retainCommittedWarnings(warnings), nil
}

// CommittedSpacingWarnings inspects published slots even if new demand cannot
// be allocated.
func CommittedSpacingWarnings(input Input) ([]Warning, error) {
	policies, groups, err := prepareInput(input)
	if err != nil {
		return nil, err
	}
	warnings := committedSpacingWarnings(policies, groups)
	sortWarnings(warnings)
	return warnings, nil
}

func committedSpacingWarnings(policies map[aman.RunwayGroupID]preparedPolicy, groups map[aman.RunwayGroupID][]preparedFlight) []Warning {
	var warnings []Warning
	for group, flights := range groups {
		warnings = appendSpacingConflicts(warnings, policies[group], committedHoldingSlotEntries(flights))
	}
	return warnings
}

// HoldingStackSlotsValid checks a proposed reuse of a settled stack's slots
// against the ordinary placement policy and existing holding reservations.
func HoldingStackSlotsValid(before, trial Input, movable map[aman.Callsign]bool) bool {
	originalPolicies, originals, err := prepareInput(before)
	if err != nil {
		return false
	}
	policies, groups, err := prepareInput(trial)
	if err != nil {
		return false
	}
	committedSlots := make(map[aman.Callsign]*aman.Slot, len(before.Flights))
	for _, flight := range before.Flights {
		committedSlots[flight.Callsign] = flight.committedReservation()
	}
	var candidate Result
	for group, flights := range groups {
		if !slices.ContainsFunc(flights, func(f preparedFlight) bool {
			return movable[f.Callsign]
		}) {
			continue
		}
		entries := committedHoldingSlotEntries(flights)
		for i := range entries {
			flight := &entries[i].flight
			flight.priorCommittedSlot = committedSlots[flight.Callsign]
			flight.usePriorCommittedSlot = true
		}
		originalEntries := committedHoldingSlotEntries(originals[group])
		policy := policies[group]
		candidate.Warnings = appendSpacingConflicts(candidate.Warnings, policy, entries)
		for index := range entries {
			entry := &entries[index]
			flight := &entry.flight
			if movable[flight.Callsign] {
				_, closed, _ := policy.blockingClosure(entry.time)
				if closed || policy.intervalAt(entry.time) == 0 ||
					flight.PromotionNotBefore != nil && entry.time.Before(*flight.PromotionNotBefore) {
					return false
				}
				others := slices.Concat(entries[:index], entries[index+1:])
				if ok, _, _ := placementWithStableOrder(policy, others, *flight, entry.time, false); !ok {
					return false
				}
				continue
			}
			if !entry.time.Before(holdingPlacementNotBefore(policy, entries, flight, entry.time, index)) {
				continue
			}
			// Reassigning the stack can change an unchanged arrival's gap
			// exception. Preserve previously valid reservations.
			for oldIndex := range originalEntries {
				old := &originalEntries[oldIndex]
				if old.flight.Callsign == flight.Callsign &&
					!old.time.Before(holdingPlacementNotBefore(originalPolicies[group], originalEntries, &old.flight, old.time, oldIndex)) {
					return false
				}
			}
		}
	}
	return retainCommittedWarnings(committedSpacingWarnings(originalPolicies, originals)).Allows(candidate)
}

func appendSpacingConflicts(warnings []Warning, policy preparedPolicy, entries []allocatedEntry) []Warning {
	for i := 1; i < len(entries); i++ {
		if warning, conflict := checkAdjacentSpacing(policy, entries[i-1], entries[i]); conflict {
			warnings = append(warnings, warning)
		}
	}
	return warnings
}

func committedHoldingSlotEntries(flights []preparedFlight) []allocatedEntry {
	entries := make([]allocatedEntry, 0, len(flights))
	for _, flight := range flights {
		if flight.CurrentSlot != nil && flight.State != aman.StateLanded && flight.State != aman.StateRemoved {
			entries = append(entries, allocatedEntry{flight: flight, time: flight.CurrentSlot.Time, reason: protectedReason(flight)})
		}
	}
	sortEntries(entries)
	return entries
}
