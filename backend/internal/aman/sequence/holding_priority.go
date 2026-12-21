package sequence

import "FlightStrips/internal/aman"

// The operational input supplies arrival queue times only for aircraft on
// the holding list. Keep the extra priority local to reachable exchanges:
// ordinary traffic must still be able to use slots the queue cannot reach.
func holdingPriority(flight *preparedFlight) int {
	if flight.ActiveHoldingSince != nil {
		return 2
	}
	if flight.ArrivalQueueTime != nil {
		return 1
	}
	return 0
}

// Each exchange advances a higher priority aircraft within its runway group,
// keeping the runway opportunities fixed and preserving holding order.
func prioritizeHeldAircraft(policy preparedPolicy, entries []allocatedEntry) []allocatedEntry {
	var trial, others []allocatedEntry
	// Work backwards so ordinary traffic can yield to all the established
	// holders before a clearance needs to move behind them as a group.
	for next := len(entries) - 1; next > 0; next-- {
		advanced := &entries[next].flight
		if holdingPriority(advanced) == 0 || !holdingExchangeEligible(advanced) {
			continue
		}
		// Try the nearest slot first. An interleaved arrival can stay in
		// place if an adjacent exchange would breach STAR or wake spacing.
		for first := next - 1; first >= 0; first-- {
			incoming := &entries[first].flight
			if !holdingExchangeEligible(incoming) || entries[first].time.Before(*advanced.PromotionNotBefore) ||
				incoming.ActiveHoldingSince != nil || HoldingPrecedes(incoming.Flight, advanced.Flight) {
				break
			}
			// Independent clearances may reach different slots. Never delay
			// one for another, but look past it for ordinary traffic.
			if holdingPriority(incoming) >= holdingPriority(advanced) {
				continue
			}
			last := next
			if incoming.ArrivalQueueTime != nil {
				// A displaced clearance must follow the whole group of holders.
				for last+1 < len(entries) && entries[last+1].flight.ActiveHoldingSince != nil && holdingExchangeEligible(&entries[last+1].flight) {
					last++
				}
			}
			if trial == nil {
				trial = make([]allocatedEntry, len(entries))
				others = make([]allocatedEntry, 0, len(entries)-1)
			}
			if exchangeHoldingSlots(policy, entries, trial, others, first, next, last) {
				// Revisit the promoted flight and any displaced arrivals.
				next = min(last+2, len(entries))
				break
			}
		}
	}
	return entries
}

// Advance entries[next:last+1] to the slot at first, moving its original
// occupant to last. Any intervening entries before next stay in place.
func exchangeHoldingSlots(policy preparedPolicy, entries, trial, others []allocatedEntry, first, next, last int) bool {
	incoming := entries[first]
	incoming.time = entries[last].time
	if !automaticTargetReachable(policy, &incoming.flight, incoming.time) {
		return false
	}
	copy(trial, entries)
	target := first
	for i := next; i <= last; i++ {
		advanced := entries[i]
		advanced.time = entries[target].time
		// Only established holders can use the current physical release
		// bound instead of a potentially delayed operational prediction.
		if advanced.time.Before(*advanced.flight.PromotionNotBefore) ||
			advanced.flight.ActiveHoldingSince == nil && !automaticTargetReachable(policy, &advanced.flight, advanced.time) {
			return false
		}
		trial[target] = advanced
		target = i
	}
	trial[last] = incoming
	if !holdingExchangeSpacingValid(policy, trial, first, last) {
		return false
	}
	// A holder just outside the exchange can lose its gap exception when
	// its neighbors change. The gap check can skip one older reservation.
	// Compare against the entire original order, including multi-holder moves.
	if policy.AllowCrossFeederOvertake {
		for _, i := range []int{first - 2, first - 1, last + 1} {
			if i < 0 || i >= len(trial) {
				continue
			}
			e := &trial[i]
			if holdingGapCandidate(e.flight) && e.time.Before(holdingPlacementNotBefore(policy, trial, &e.flight, e.time, i)) &&
				!e.time.Before(holdingPlacementNotBefore(policy, entries, &e.flight, e.time, i)) {
				return false
			}
		}
	}
	for index := first; index < len(trial); index++ {
		candidate := &trial[index]
		// Delaying the inbound also tightens its followers' release bounds,
		// including frozen reservations that later repair cannot move.
		moved := index == first || index >= next && index <= last
		if !moved {
			if index < next {
				// Do not let an unchanged arrival pass its same-STAR leader
				// or violate the advanced holder's release bound.
				if automaticSTARPrecedes(&incoming.flight, &candidate.flight) ||
					candidate.time.Before(holdingPlacementNotBefore(policy, trial, &candidate.flight, candidate.time, index)) {
					return false
				}
			}
			if !HoldingPrecedes(incoming.flight.Flight, candidate.flight.Flight) {
				continue
			}
		}
		others = append(others[:0], trial[:index]...)
		others = append(others, trial[index+1:]...)
		if ok, _, _ := placementWithStableOrder(policy, others, candidate.flight, candidate.time, false); !ok {
			return false
		}
	}
	for i := first; i <= last; i++ {
		if i > first && i < next {
			continue
		}
		entries[i] = trial[i]
		noteOperation(&entries[i].flight, "holding_priority_exchange")
	}
	return true
}

// Final validation skips movable arrivals. Recheck the protected pairs
// spanning the exchange, including neighbors exposed by a vacated slot.
func holdingExchangeSpacingValid(policy preparedPolicy, trial []allocatedEntry, first, last int) bool {
	previous := first - 1
	for previous >= 0 && trial[previous].reason == ReasonRateWTC {
		previous--
	}
	for i := first; i < len(trial); i++ {
		if trial[i].reason == ReasonRateWTC {
			continue
		}
		if previous >= 0 && !adjacentValid(policy, trial[previous], trial[i]) {
			return false
		}
		if i > last {
			break
		}
		previous = i
	}
	return true
}

func holdingExchangeEligible(flight *preparedFlight) bool {
	return flight.HoldingPriorityExchange && flight.PromotionNotBefore != nil && flight.FreezeReason == aman.FreezeNone &&
		flight.ManualOrder == nil && flight.ReleaseRank == nil &&
		!flight.RebuildTMA && !flight.committedToApproach() &&
		(flight.State == aman.StateStable || flight.State == aman.StateUnstable || flight.State == aman.StateAirborne)
}
