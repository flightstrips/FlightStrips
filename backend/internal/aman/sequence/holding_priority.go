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
	// Work backwards so ordinary traffic can yield to the whole queue before
	// reconciling the order between clearances and established holders.
	for i := len(entries) - 2; i >= 0; i-- {
		incoming := &entries[i].flight
		if !holdingExchangeEligible(incoming) || !holdingExchangeEligible(&entries[i+1].flight) ||
			holdingPriority(&entries[i+1].flight) <= holdingPriority(incoming) {
			continue
		}
		end := i + 1
		if incoming.ArrivalQueueTime != nil {
			// A cleared inbound must follow every established holder. Moving
			// just one would leave it ahead of the next, failing release order.
			for end+1 < len(entries) && entries[end+1].flight.ActiveHoldingSince != nil && holdingExchangeEligible(&entries[end+1].flight) {
				end++
			}
		}
		// A busy runway can require many trials. Reuse the two scratch slices
		// without allocating either for a sequence already in priority order.
		if trial == nil {
			trial = make([]allocatedEntry, len(entries))
			others = make([]allocatedEntry, 0, len(entries)-1)
		}
		if exchangeHoldingSlots(policy, entries, trial, others, i, i+1, end) {
			// The displaced arrival may still have priority traffic behind it.
			i = min(end+1, len(entries)-1)
			continue
		}
		// An adjacent swap can put two arrivals on the same STAR together.
		// Try earlier reachable slots across lower-priority traffic, leaving
		// the intervening arrivals in place regardless of STAR mix.
		advanced := &entries[i+1].flight
		for earlier := i - 1; earlier >= 0; earlier-- {
			other := &entries[earlier].flight
			if !holdingExchangeEligible(other) || holdingPriority(other) >= holdingPriority(advanced) ||
				entries[earlier].time.Before(*advanced.PromotionNotBefore) {
				break
			}
			if exchangeHoldingSlots(policy, entries, trial, others, earlier, i+1, i+1) {
				i = min(i+2, len(entries)-1)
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
	if next == last && !stableExchangePreservesHoldingGaps(policy, trial, first, last, &entries[first], &entries[last]) {
		return false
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
