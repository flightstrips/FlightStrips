package sequence

import (
	"math"
	"slices"
	"time"

	"FlightStrips/internal/aman"
)

// Compare nearby allocation orders using the same placement rules as normal
// sequencing. Two sweeps bound the work; equal-delay sequences change only
// when that reduces physical STAR-order inversions. This is a local optimization, not a
// globally optimal scheduling search.
func optimizeMovableOrder(policy preparedPolicy, protected []allocatedEntry, ordered []preparedFlight, best []allocatedEntry) []allocatedEntry {
	ordered = slices.Clone(ordered)
	bestDelay := sequenceDelay(best)
	trials := 0
adjacent:
	for pass := 0; pass < 2; pass++ {
		changed := false
		for i := 0; i+1 < len(ordered); i++ {
			left, right := ordered[i], ordered[i+1]
			if !automaticOrderEligible(left) || !automaticOrderEligible(right) || left.State != right.State {
				continue
			}
			if trials == 32 {
				break adjacent
			}
			trials++
			ordered[i], ordered[i+1] = right, left
			candidate, err := allocateMovableFlights(policy, protected, ordered)
			if err == nil && retainsSTAROrder(best, candidate) && (sequenceDelay(candidate) < bestDelay ||
				(sequenceDelay(candidate) == bestDelay && reducesSTARInversions(best, candidate))) && retainsOrderBoundaries(best, candidate) {
				best, bestDelay = candidate, sequenceDelay(candidate)
				noteOperation(&ordered[i], "automatic_order_optimization")
				noteOperation(&ordered[i+1], "automatic_order_optimization")
				for index := range best {
					if best[index].flight.Callsign == left.Callsign || best[index].flight.Callsign == right.Callsign {
						noteOperation(&best[index].flight, "automatic_order_optimization")
					}
				}
				changed = true
			} else {
				ordered[i], ordered[i+1] = left, right
			}
		}
		if !changed {
			break
		}
	}
	return optimizeSTARInterleaving(policy, protected, ordered, best, bestDelay)
}

// An adjacent trial can leave the sequence unchanged even when trying the
// other STAR two or more places earlier would use an otherwise empty interval.
func optimizeSTARInterleaving(policy preparedPolicy, protected []allocatedEntry, ordered []preparedFlight, best []allocatedEntry, bestDelay time.Duration) []allocatedEntry {
	if !policy.AllowCrossFeederOvertake {
		return best
	}
	const (
		lookAhead  = 6
		trialLimit = 12
	)
	trials := 0
	for gap := 1; gap < len(best) && trials < trialLimit; gap++ {
		leading, trailing := best[gap-1], best[gap]
		if !automaticOrderEligible(trailing.flight) || sameSTARGap(policy, leading.flight, trailing.flight, trailing.time) == 0 {
			continue
		}
		insertion := slices.IndexFunc(ordered, func(f preparedFlight) bool { return f.Callsign == trailing.flight.Callsign })
		if insertion < 0 {
			continue
		}
		for i := gap + 1; i < min(len(best), gap+1+lookAhead) && trials < trialLimit; i++ {
			filler := best[i].flight
			if !automaticOrderEligible(filler) || filler.State != trailing.flight.State || filler.STARFamily == "" || filler.STARFamily == trailing.flight.STARFamily {
				continue
			}
			original := slices.IndexFunc(ordered, func(f preparedFlight) bool { return f.Callsign == filler.Callsign })
			if original <= insertion+1 {
				continue
			}
			trial := slices.Clone(ordered)
			copy(trial[insertion+1:original+1], ordered[insertion:original])
			trial[insertion] = ordered[original]
			trials++
			candidate, err := allocateMovableFlights(policy, protected, trial)
			if err != nil {
				continue
			}
			delay := sequenceDelay(candidate)
			if delay >= bestDelay {
				continue
			}
			leadIndex := slices.IndexFunc(candidate, func(e allocatedEntry) bool { return e.flight.Callsign == leading.flight.Callsign })
			fillIndex := slices.IndexFunc(candidate, func(e allocatedEntry) bool { return e.flight.Callsign == filler.Callsign })
			trailIndex := slices.IndexFunc(candidate, func(e allocatedEntry) bool { return e.flight.Callsign == trailing.flight.Callsign })
			if fillIndex <= leadIndex || fillIndex >= trailIndex || !retainsSTAROrder(best, candidate) || !retainsOrderBoundaries(best, candidate) {
				continue
			}
			noteOperation(&trial[insertion], "automatic_order_optimization")
			noteOperation(&candidate[fillIndex].flight, "automatic_order_optimization")
			ordered, best, bestDelay = trial, candidate, delay
			break
		}
	}
	return best
}

func automaticOrderEligible(flight preparedFlight) bool {
	return flight.FreezeReason == aman.FreezeNone && !flight.ProtectCurrentSlot &&
		flight.ManualOrder == nil && flight.State != aman.StateStable &&
		flight.State != aman.StateGoAround && !hasHoldingPriority(&flight)
}

func hasHoldingPriority(flight *preparedFlight) bool {
	// Selected holding fixes and arrival predictions exist for ordinary STAR
	// traffic too; only evidence of an actual holding queue protects its order.
	return flight.HoldingSlotProtected || flight.HoldingStackID != "" ||
		flight.HoldingQueueTime != nil || flight.ActiveHoldingSince != nil
}

const (
	stableSTARTrialLimit      = 128
	stableSTARAdjacentReserve = 16
)

// Stable arrivals on the same explicitly selected STAR may exchange their
// existing slots across intervening traffic to restore the physical order.
func optimizeStableSameSTAR(policy preparedPolicy, entries []allocatedEntry) []allocatedEntry {
	// Exchanges preserve the STAR at every slot, so the predecessor index
	// stays valid even as the aircraft at those slots change.
	previous := make([]int, len(entries))
	lastBySTAR := make(map[string]int)
	for i := range entries {
		previous[i] = -1
		if family := entries[i].flight.SelectedSTARFamily; family != "" {
			if j, ok := lastBySTAR[family]; ok {
				previous[i] = j
			}
			lastBySTAR[family] = i
		}
	}

	trialsBySTAR := make(map[string]int)
	// An exchange can change another pair's spacing, including on a different
	// STAR. Repeat only after a successful exchange, which consumes a trial.
	for {
		changed := false
		for slot := 1; slot < len(entries); slot++ {
			family := entries[slot].flight.SelectedSTARFamily
			trials := trialsBySTAR[family]
			for later := slot; previous[later] >= 0 && trials < stableSTARTrialLimit; {
				earlier, used := tryEarlierStableSTARSlot(policy, entries, previous, later, stableSTARTrialLimit-trials)
				trials += used
				if earlier < 0 {
					break
				}
				changed = true
				// Keep following the advancing aircraft from its newly
				// assigned slot before processing the next runway slot.
				later = earlier
			}
			trialsBySTAR[family] = trials
		}
		if !changed {
			break
		}
	}
	return entries
}

// tryEarlierStableSTARSlot returns the new slot index or -1, and the number
// of exchange trials used. Once a slot is too early or a crossing is blocked,
// every earlier candidate is also unavailable.
func tryEarlierStableSTARSlot(policy preparedPolicy, entries []allocatedEntry, previous []int, later, trialsRemaining int) (int, int) {
	front := &entries[later]
	if !stableSwapEligible(front) || front.flight.STARProgress == nil {
		return -1, 0
	}
	earliest := automaticTargetNotBefore(policy, &front.flight)
	checked := later
	trials := 0
	for earlier := previous[later]; earlier >= 0 && trials < trialsRemaining; earlier = previous[earlier] {
		// Keep part of the existing STAR budget available for adjacent runway
		// corrections, even if a wider exchange appears earlier in the queue.
		if earlier+1 != later && trialsRemaining-trials <= stableSTARAdjacentReserve {
			break
		}
		back := &entries[earlier]
		if back.time.Before(earliest) || !stableExchangeMayReverse(policy, &back.flight, &front.flight) {
			break
		}
		// Each preceding slot would cross these same intervening aircraft.
		// Check each relationship once for this search.
		for k := checked - 1; k > earlier; k-- {
			if !stableExchangeMayReverse(policy, &entries[k].flight, &front.flight) {
				return -1, trials
			}
		}
		checked = earlier
		if !stableSwapEligible(back) || !automaticTargetReachable(policy, &back.flight, front.time) {
			continue
		}
		trials++
		if tryStableSTARExchange(policy, entries, earlier, later) {
			return earlier, trials
		}
	}
	return -1, trials
}

func tryStableSTARExchange(policy preparedPolicy, entries []allocatedEntry, i, j int) bool {
	left, right := entries[i], entries[j]
	trialLeft, trialRight := right, left
	trialLeft.time, trialRight.time = left.time, right.time
	if sequenceDelay([]allocatedEntry{trialLeft, trialRight}) > sequenceDelay([]allocatedEntry{left, right}) {
		return false
	}
	for k := i + 1; k < j; k++ {
		// The search already checked the advancing aircraft's crossings.
		if !stableExchangeMayReverse(policy, &left.flight, &entries[k].flight) {
			return false
		}
	}
	entries[i], entries[j] = trialLeft, trialRight
	if !stableExchangeSpacingValid(policy, entries, i) || !stableExchangeSpacingValid(policy, entries, j) ||
		!stableExchangeHoldingValid(policy, entries, i, j) ||
		!stableExchangePreservesHoldingGaps(policy, entries, i, j, &left, &right) {
		entries[i], entries[j] = left, right
		return false
	}
	noteOperation(&entries[i].flight, "star_exchange")
	noteOperation(&entries[j].flight, "star_exchange")
	return true
}

func stableExchangeHoldingValid(policy preparedPolicy, entries []allocatedEntry, i, j int) bool {
	for _, index := range [2]int{i, j} {
		entry := &entries[index]
		if entry.time.Before(holdingPlacementNotBefore(policy, entries, &entry.flight, entry.time, index)) {
			return false
		}
	}
	delayed := &entries[j].flight
	// Actual holding traffic is ineligible for the exchange. A ranked flight
	// can still set a bound for an unchanged follower after it moves later.
	if delayed.ReleaseRank != nil {
		for index := range entries {
			entry := &entries[index]
			if policy.holdingPrecedes(delayed.Flight, entry.flight.Flight) &&
				entry.time.Before(holdingPlacementNotBefore(policy, entries, &entry.flight, entry.time, index)) {
				return false
			}
		}
	}
	return true
}

func stableExchangePreservesHoldingGaps(policy preparedPolicy, entries []allocatedEntry, i, j int, left, right *allocatedEntry) bool {
	if !policy.AllowCrossFeederOvertake || policy.allowInboundGapFill {
		return true
	}
	for index := range entries {
		if index == i || index == j {
			continue
		}
		// An unchanged inbound can use a gap when an older hold cannot fit
		// between its neighbors. The check skips the inbound and its later
		// holding reservation, so the trailing neighbor can be two slots away.
		if (index < i-2 || index > i+1) && (index < j-2 || index > j+1) {
			continue
		}
		entry := &entries[index]
		if entry.flight.ArrivalQueueTime == nil || entry.flight.ReleaseRank != nil ||
			!entry.time.Before(holdingPlacementNotBefore(policy, entries, &entry.flight, entry.time, index)) {
			continue
		}
		// Compare against the original order so only a lost holding-gap
		// exception can veto this exchange.
		swappedLeft, swappedRight := entries[i], entries[j]
		entries[i], entries[j] = *left, *right
		wasValid := !entry.time.Before(holdingPlacementNotBefore(policy, entries, &entry.flight, entry.time, index))
		entries[i], entries[j] = swappedLeft, swappedRight
		if wasValid {
			return false
		}
	}
	return true
}

func stableExchangeMayReverse(policy preparedPolicy, leading, trailing *preparedFlight) bool {
	if positionPrecedes(*leading, *trailing) || policy.holdingPrecedes(leading.Flight, trailing.Flight) {
		return false
	}
	if !sameSelectedSTAR(leading, trailing) {
		return true
	}
	precedes, _ := starPrecedes(trailing, leading)
	return precedes
}

func stableExchangeSpacingValid(policy preparedPolicy, entries []allocatedEntry, index int) bool {
	// Check the live neighbors and the protected neighbors that final
	// protected-slot validation compares across movable arrivals.
	for _, step := range []int{-1, 1} {
		for neighbor := index + step; neighbor >= 0 && neighbor < len(entries); neighbor += step {
			protected := entries[neighbor].reason != ReasonRateWTC
			if (neighbor == index+step || protected) &&
				!adjacentValid(policy, entries[min(index, neighbor)], entries[max(index, neighbor)]) {
				return false
			}
			if protected {
				break
			}
		}
	}
	return true
}

// These read-only comparisons take pointers to avoid repeatedly copying the
// full prepared flight during candidate searches. They never retain pointers.
// Timing to the same fix orders approaching traffic. Once both aircraft have
// passed it, compare distance only on matching remaining route suffixes.
// Small differences are inconclusive to avoid reordering on prediction jitter.
func starPrecedes(a, b *preparedFlight) (bool, bool) {
	left, right := a.STARProgress, b.STARProgress
	if a.SelectedSTARFamily == "" || a.SelectedSTARFamily != b.SelectedSTARFamily ||
		left == nil || right == nil || left.Fix == "" || left.Fix != right.Fix ||
		left.TerminalDigest == "" || left.TerminalDigest != right.TerminalDigest {
		return false, false
	}
	if left.Passed != right.Passed {
		return left.Passed, true
	}
	if !left.Passed {
		if left.ETA == nil || right.ETA == nil || !validUTC(*left.ETA) || !validUTC(*right.ETA) {
			return false, false
		}
		difference := right.ETA.Sub(*left.ETA)
		return difference > 15*time.Second, difference > 15*time.Second || difference < -15*time.Second
	}
	if !matchingRouteSuffix(left.RemainingFixes, right.RemainingFixes) ||
		math.IsNaN(left.DistanceToGoNM) || math.IsNaN(right.DistanceToGoNM) ||
		math.IsInf(left.DistanceToGoNM, 0) || math.IsInf(right.DistanceToGoNM, 0) ||
		left.DistanceToGoNM < 0 || right.DistanceToGoNM < 0 {
		return false, false
	}
	difference := right.DistanceToGoNM - left.DistanceToGoNM
	return difference > 0.5, math.Abs(difference) > 0.5
}

func matchingRouteSuffix(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	return slices.Equal(a, b[len(b)-len(a):])
}

func reducesSTARInversions(before, after []allocatedEntry) bool {
	return starInversions(after) < starInversions(before)
}

// Reallocation can move flights other than the adjacent trial pair. Check
// every crossing, rather than an aggregate inversion count: unknown progress
// must not authorize a crossing, nor may fixing one inversion pay for another.
func retainsSTAROrder(before, after []allocatedEntry) bool {
	positions := make(map[aman.Callsign]int, len(after))
	for i, entry := range after {
		positions[entry.flight.Callsign] = i
	}
	for i, entry := range before {
		for _, later := range before[i+1:] {
			if sameSelectedSTAR(&entry.flight, &later.flight) && positions[later.flight.Callsign] < positions[entry.flight.Callsign] {
				if precedes, comparable := starPrecedes(&later.flight, &entry.flight); !comparable || !precedes {
					return false
				}
			}
		}
	}
	return true
}

func sameSelectedSTAR(a, b *preparedFlight) bool {
	return a.SelectedSTARFamily != "" && a.SelectedSTARFamily == b.SelectedSTARFamily
}

// Ordinary inbound traffic needs positive physical evidence to pass an
// earlier arrival on its selected STAR. Actual holding queues and controller
// relationships have their own precedence rules and are deliberately excluded.
func automaticSTARPrecedes(a, b *preparedFlight) bool {
	if !automaticSTAROrderApplies(a, b) {
		return false
	}
	if precedes, comparable := starPrecedes(a, b); comparable {
		return precedes
	}
	// With two reservations, retain their committed relative order despite
	// changing operational estimates. New arrivals use initial timing order;
	// this is a conservative scheduling boundary, not claimed physical evidence.
	if a.CurrentSlot != nil && b.CurrentSlot != nil {
		return automaticSTARReservationPrecedes(a, b)
	}
	return a.OperationalTETA.Before(b.OperationalTETA) ||
		(a.OperationalTETA.Equal(b.OperationalTETA) && a.Callsign < b.Callsign)
}

func automaticSTAROrderApplies(a, b *preparedFlight) bool {
	return sameSelectedSTAR(a, b) && a.ManualOrder == nil && b.ManualOrder == nil &&
		!positionPrecedes(*a, *b) && !positionPrecedes(*b, *a) &&
		a.FreezeReason != aman.FreezeManual && b.FreezeReason != aman.FreezeManual &&
		a.State != aman.StateGoAround && b.State != aman.StateGoAround &&
		a.ReleaseRank == nil && b.ReleaseRank == nil && !a.RebuildTMA && !b.RebuildTMA &&
		!hasHoldingPriority(a) && !hasHoldingPriority(b)
}

// Process committed arrivals in reservation order, which remains acyclic even
// when only some physical progress is comparable. Physical corrections belong
// to placement and optimization, where all crossed arrivals remain visible;
// mixing physical and fallback edges here can deadlock A -> B -> C -> A.
func automaticSTARReservationPrecedes(a, b *preparedFlight) bool {
	if a.CurrentSlot == nil || b.CurrentSlot == nil || !automaticSTAROrderApplies(a, b) {
		return false
	}
	if !a.CurrentSlot.Time.Equal(b.CurrentSlot.Time) {
		return a.CurrentSlot.Time.Before(b.CurrentSlot.Time)
	}
	return a.CurrentSlot.Sequence < b.CurrentSlot.Sequence
}

func starInversions(entries []allocatedEntry) int {
	inversions := 0
	for i, entry := range entries {
		for _, later := range entries[i+1:] {
			if precedes, _ := starPrecedes(&later.flight, &entry.flight); precedes {
				inversions++
			}
		}
	}
	return inversions
}

func stableSwapEligible(entry *allocatedEntry) bool {
	flight := &entry.flight
	return !flight.PreserveTMASlot && entry.reason == ReasonStable && flight.SelectedSTARFamily != "" &&
		flight.State == aman.StateStable && flight.ProtectCurrentSlot &&
		flight.FreezeReason == aman.FreezeNone && flight.ManualOrder == nil && !hasHoldingPriority(flight)
}

func automaticTargetReachable(policy preparedPolicy, flight *preparedFlight, target time.Time) bool {
	return !target.Before(automaticTargetNotBefore(policy, flight))
}

func automaticTargetNotBefore(policy preparedPolicy, flight *preparedFlight) time.Time {
	earliest := flight.OperationalTETA.Add(-policy.EarlyTolerance)
	if flight.SlotNotBefore != nil && flight.SlotNotBefore.After(earliest) {
		earliest = *flight.SlotNotBefore
	}
	if flight.PromotionNotBefore != nil && flight.PromotionNotBefore.After(earliest) {
		earliest = *flight.PromotionNotBefore
	}
	return earliest
}

func sequenceDelay(entries []allocatedEntry) time.Duration {
	var delay time.Duration
	for _, entry := range entries {
		delay += max(time.Duration(0), entry.time.Sub(entry.flight.OperationalTETA))
	}
	return delay
}

// A trial must not carry any arrival across a protected, manual, Stable or
// holding boundary, even when doing so would reduce the total delay.
func retainsOrderBoundaries(before, after []allocatedEntry) bool {
	positions := make(map[aman.Callsign]int, len(after))
	for i, entry := range after {
		positions[entry.flight.Callsign] = i
	}
	for i, anchor := range before {
		if automaticOrderEligible(anchor.flight) && anchor.reason == ReasonRateWTC {
			continue
		}
		for j, entry := range before {
			if i != j && (j < i) != (positions[entry.flight.Callsign] < positions[anchor.flight.Callsign]) {
				return false
			}
		}
	}
	return true
}
