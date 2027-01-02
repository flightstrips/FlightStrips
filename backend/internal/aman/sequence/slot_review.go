package sequence

import (
	"slices"
	"time"

	"FlightStrips/internal/aman"
)

// RevalidateLateSlots searches for unused capacity without moving another
// reservation. Return attempted callsigns so retries can be rate limited.
func RevalidateLateSlots(input Input, result *Result, promotions []VacancyPromotion, ready map[aman.Callsign]time.Time) []aman.Callsign {
	policies, groups, err := prepareInput(input)
	if err != nil {
		return nil
	}
	var reviewed []aman.Callsign
	changed := false
	for start := 0; start < len(result.Entries); {
		group := result.Entries[start].RunwayGroupID
		end := start + 1
		for end < len(result.Entries) && result.Entries[end].RunwayGroupID == group {
			end++
		}
		queue, err := baselineQueueEntries(input.Revision, group, groups[group], *result)
		if err != nil {
			break
		}
		entries := allocatedQueueEntries(queue)
		for i, entry := range entries {
			f := entry.flight
			lower, ok := ready[f.Callsign]
			if !ok || f.CurrentSlot == nil || f.ProtectCurrentSlot || !f.UsePhysicalTimeForGaps ||
				f.FreezeReason != aman.FreezeNone || f.State != aman.StateAirborne && f.State != aman.StateUnstable ||
				f.RepairHoldingOrder || !gapFillEligible(f) || f.ManualPosition != nil || hasHoldingPriority(&f) ||
				entry.time.Sub(f.OperationalTETA) <= 15*time.Minute {
				continue
			}
			reviewed = append(reviewed, f.Callsign)
			at, ok := earlierVacancy(policies[group], entries, i, lower)
			if !ok {
				continue
			}
			plan := result.Entries[start:end]
			moved := plan[i]
			moved.Time, moved.Reason = at, ReasonQueuePromotion
			pos := i
			for pos > 0 && plan[pos-1].Time.After(at) {
				plan[pos] = plan[pos-1]
				plan[pos].Sequence = pos + 1
				pos--
			}
			moved.Sequence = pos + 1
			plan[pos] = moved
			changed = true
			result.Operations = append(result.Operations, Operation{Callsign: f.Callsign, Kind: "slot_revalidation"})
			// Bound the size of one automatic correction per runway update.
			break
		}
		start = end
	}
	if changed {
		reportSlotMovements(input, result, promotions)
	}
	return reviewed
}

func earlierVacancy(policy preparedPolicy, entries []allocatedEntry, i int, ready time.Time) (time.Time, bool) {
	target := entries[i].flight
	if target.PromotionNotBefore.After(ready) {
		ready = *target.PromotionNotBefore
	}
	// Search after the last reservation we cannot pass. An earlier gap on
	// the wrong side of a commitment must not hide a later feasible one.
	for j := i - 1; j >= 0 && !entries[j].time.Before(ready); j-- {
		crossed := &entries[j].flight
		if !canPassOnReview(policy, &target, crossed) {
			ready = entries[j].time.Add(time.Nanosecond)
			break
		}
	}
	if target.SlotNotBefore == nil || target.SlotNotBefore.Before(ready) {
		target.SlotNotBefore = &ready
	}
	remaining := slices.Delete(slices.Clone(entries), i, i+1)
	at, err := findCandidate(policy, remaining, target)
	if err != nil || entries[i].time.Sub(at) < 5*time.Minute || target.CurrentSlot.Time.Sub(at) < 5*time.Minute {
		return time.Time{}, false
	}
	// Moving across a neighbour also exposes a new wake pair at the old slot.
	if i > 0 && i+1 < len(entries) && at.Before(entries[i-1].time) && !adjacentValid(policy, entries[i-1], entries[i+1]) {
		return time.Time{}, false
	}
	// A holder's existing gap exception may depend on the target's wake,
	// even if the target stays ahead of both holders.
	moved := entries[i]
	moved.time = at
	trial := append(remaining, moved)
	sortEntries(trial)
	if !preservesHoldingPlacements(policy, entries, trial, true) {
		return time.Time{}, false
	}
	return at, true
}

func canPassOnReview(policy preparedPolicy, target, crossed *preparedFlight) bool {
	if !policy.AllowCrossFeederOvertake || crossed.ProtectCurrentSlot || crossed.ManualPosition != nil ||
		crossed.ManualOrder != nil || crossed.FreezeReason != aman.FreezeNone || hasHoldingPriority(crossed) ||
		crossed.ReleaseRank != nil || crossed.RepairHoldingOrder || crossed.PreserveTMASlot || !crossed.UsePhysicalTimeForGaps {
		return false
	}
	if target.STARFamily != crossed.STARFamily {
		return policy.canPassForGap(*target, *crossed)
	}
	// In the same stream require positive physical order evidence as well
	// as the normal placement checks. A landing ETA alone is insufficient.
	precedes, comparable := starPrecedes(target, crossed)
	return comparable && precedes
}
