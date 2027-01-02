package sequence

import (
	"slices"
	"time"

	"FlightStrips/internal/aman"
)

// An aircraft already in an independent hold may take a slot its predecessor
// cannot reach or use under runway spacing, while keeping that reservation.
func canFillHoldingGap(policy preparedPolicy, entries []allocatedEntry, older allocatedEntry, later preparedFlight, candidate time.Time, candidateIndex int) bool {
	if !policy.AllowCrossFeederOvertake || !holdingGapCandidate(later) || !candidate.Before(older.time) ||
		!policy.canPassForGap(later, older.flight) || older.flight.ReleaseRank != nil || later.ReleaseRank != nil {
		return false
	}
	if policy.reorderFiller == later.Callsign && blockedFromInterleave(entries, older, candidate) {
		return true
	}
	if older.flight.PromotionNotBefore != nil && candidate.Before(*older.flight.PromotionNotBefore) {
		return true
	}
	// OperationalTETA and the assigned slot can contain accumulated delay;
	// neither proves that the held aircraft cannot arrive sooner.
	var leading, trailing *allocatedEntry
	for i := range entries {
		entry := &entries[i]
		if i == candidateIndex || entry.flight.Callsign == older.flight.Callsign {
			continue
		}
		if entry.time.Before(candidate) {
			leading = entry
		} else {
			trailing = entry
			break
		}
	}
	return leading != nil && candidate.Sub(leading.time) < requiredGap(policy, leading.flight, older.flight, candidate) ||
		trailing != nil && trailing.time.Sub(candidate) < requiredGap(policy, older.flight, trailing.flight, trailing.time)
}

// Fill unused capacity at the head of the queue and between arrivals.
// Prefer holding aircraft while preserving in-order compaction.
func fillSequenceGaps(policy preparedPolicy, entries []allocatedEntry, at time.Time) []allocatedEntry {
	entries = slices.Clone(entries)
	moved := make(map[aman.Callsign]bool)
	for len(moved) < len(entries) {
		filled := false
		for gap := -1; gap+1 < len(entries) && !filled; gap++ {
			trailing := entries[gap+1]
			end := len(entries)
			if gap < 0 || !policy.AllowCrossFeederOvertake {
				end = gap + 2
			}
			indices := gapFillCandidateOrder(entries[:end], gap+1)
			if gap >= 0 && len(indices) > 1 {
				// Keep the immediate follower in its original priority position.
				if indices[0] == gap+1 {
					preferOlderHolders(policy, entries[gap], trailing, entries, indices[1:], nil)
				} else {
					preferOlderHolders(policy, entries[gap], trailing, entries, indices, nil)
				}
			}
			for _, index := range indices {
				target := entries[index]
				flight := target.flight
				if moved[flight.Callsign] || !gapFillEligible(flight) {
					continue
				}
				lower, ok := gapFillLowerBound(policy, entries, gap, index, at)
				if !ok {
					continue
				}
				remaining := slices.Delete(slices.Clone(entries), index, index+1)
				candidate, ok := nextGridAtOrAfter(policy, lower)
				for attempts := 0; ok && candidate.Before(trailing.time) && attempts <= len(remaining)+len(policy.Gaps)+len(policy.Closures)+len(policy.rates); attempts++ {
					valid, _, later := placementWithStableOrder(policy, remaining, flight, candidate, false)
					if valid {
						target.time = candidate
						noteOperation(&target.flight, "gap_fill")
						entries = append(remaining, target)
						sortEntries(entries)
						moved[flight.Callsign] = true
						filled = true
						break
					}
					candidate, ok = nextGridAtOrAfter(policy, policy.limitToNextRateChange(candidate, later))
				}
				if filled {
					break
				}
			}
		}
		if !filled {
			break
		}
	}
	return entries
}

// gap indexes the leading arrival, or -1 for a vacancy before the first arrival.
func gapFillLowerBound(policy preparedPolicy, entries []allocatedEntry, gap, index int, at time.Time) (time.Time, bool) {
	flight := entries[index].flight
	next := gap + 1
	slot := flight.committedReservation()
	advanced := slot != nil && policy.firstVacancy > 0 && slot.Sequence > policy.firstVacancy && slot.Sequence > index+1
	// A ranked holder can take a vacated position in order. Placement still
	// enforces preceding release times, including unequal transit times.
	usePhysical := flight.UsePhysicalTimeForGaps && (flight.ReleaseRank == nil || index == next && advanced)
	if index == next && !usePhysical {
		// In-order compaction at the operational ETA is handled separately.
		return time.Time{}, false
	}
	if index > next && index+1 < len(entries) && !adjacentValid(policy, entries[index-1], entries[index+1]) {
		// Moving this aircraft must leave valid wake and STAR spacing at its old slot.
		return time.Time{}, false
	}
	lower := promotionLowerBound(policy, flight, at)
	if usePhysical {
		lower = *flight.PromotionNotBefore
		if !lower.After(at) {
			lower = at.Add(time.Nanosecond)
		}
	}
	if flight.SlotNotBefore != nil && flight.SlotNotBefore.After(lower) {
		lower = *flight.SlotNotBefore
	}
	if gap < 0 {
		return lower, index == 0 && policy.firstVacancy == 1 && advanced && lower.Before(entries[0].time)
	}
	for _, crossed := range entries[next:index] {
		if !policy.canPassForGap(flight, crossed.flight) {
			// A reservation that cannot be crossed can still have usable space after it.
			if boundary := crossed.time.Add(time.Nanosecond); boundary.After(lower) {
				lower = boundary
			}
		}
	}
	leading := entries[gap]
	// A rate change can reduce the spacing inside this gap, but it cannot
	// move the start of the search to the other side of the leading slot.
	if !lower.After(leading.time) {
		lower = leading.time.Add(time.Nanosecond)
	}
	if boundary := leading.time.Add(requiredGap(policy, leading.flight, flight, lower)); boundary.After(lower) {
		lower = policy.limitToNextRateChange(lower, boundary)
	}
	return lower, lower.Before(entries[next].time)
}

func gapFillEligible(flight preparedFlight) bool {
	return flight.canFillVacancy() && flight.ManualOrder == nil &&
		(flight.ReleaseRank == nil || holdingGapCandidate(flight) && flight.HoldingTransit > 0)
}

func (f Flight) canFillVacancy() bool {
	return !f.PreserveTMASlot && f.STARFamily != "" && !f.RebuildTMA && f.PromotionNotBefore != nil &&
		(f.FreezeReason == aman.FreezeNone || f.FreezeReason == aman.FreezeSuperstable) &&
		(f.State == aman.StateStable || f.State == aman.StateUnstable || f.State == aman.StateAirborne)
}

func holdingGapCandidate(flight preparedFlight) bool {
	return flight.ActiveHoldingSince != nil || flight.HoldingStartedAt != nil && flight.HoldingStackID != ""
}

func gapFillCandidateOrder(entries []allocatedEntry, first int) []int {
	indices := make([]int, 0, len(entries)-first)
	for _, held := range []bool{true, false} {
		for index := first; index < len(entries); index++ {
			if holdingGapCandidate(entries[index].flight) == held {
				indices = append(indices, index)
			}
		}
	}
	return indices
}

func (p preparedPolicy) canPassForGap(target, crossed preparedFlight) bool {
	if p.reorderFiller == target.Callsign {
		if positionPrecedes(crossed, target) || crossed.ReleaseRank != nil || sameRankedHoldingStack(target.Flight, crossed.Flight) {
			return false
		}
	} else if crossed.ManualOrder != nil {
		return false
	}
	return crossed.STARFamily != "" && crossed.STARFamily != target.STARFamily &&
		(crossed.FreezeReason == aman.FreezeNone || crossed.FreezeReason == aman.FreezeSuperstable) &&
		!crossed.RebuildTMA &&
		(target.HoldingQueueID == "" || target.HoldingQueueID != crossed.HoldingQueueID)
}

// In an interval with room for one arrival, try established holders by
// entry time before testing their individual readiness. A later earliest
// landing can still leave both neighbours untouched. Keep sequence order
// for ties and for wider gaps where choosing a late fit can cost a slot.
func preferOlderHolders(policy preparedPolicy, lead, tail allocatedEntry, entries []allocatedEntry, indices []int, reserved map[aman.Callsign]bool) {
	if len(indices) < 2 || !policy.AllowCrossFeederOvertake {
		return
	}
	interval := policy.intervalAt(lead.time)
	if interval == 0 || !policy.ratePointAt(lead.time).EffectiveAt.Equal(policy.ratePointAt(tail.time).EffectiveAt) {
		return
	}
	space := tail.time.Sub(lead.time)
	for _, i := range indices {
		f := entries[i].flight
		if reserved[f.Callsign] || !gapFillEligible(f) || f.STARFamily == tail.flight.STARFamily {
			continue
		}
		first := max(interval, policy.wakeGap(lead.flight.category, f.category))
		if ready := entries[i].flight.PromotionNotBefore; ready != nil {
			first = max(first, ready.Sub(lead.time))
		}
		if first+2*interval <= space {
			return
		}
	}
	slices.SortStableFunc(indices, func(a, b int) int {
		x, y := entries[a].flight.ActiveHoldingSince, entries[b].flight.ActiveHoldingSince
		switch {
		case x != nil && y != nil:
			return x.Compare(*y)
		case x != nil:
			return -1
		case y != nil:
			return 1
		default:
			return 0
		}
	})
}
