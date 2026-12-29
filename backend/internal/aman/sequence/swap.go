package sequence

import (
	"slices"
	"time"

	"FlightStrips/internal/aman"
)

// ApplySwap exchanges positions atomically, retaining the order of every other
// flight. The selected flights and eligible FMP-controlled followers can
// recapture automatic slots. Manual locks and TMA freezes remain binding.
// Timings are regenerated under the existing spacing and capacity constraints,
// so exchanging positions does not promise identical slot times.
func ApplySwap(input Input, command aman.SwapFlightsCommand) (Decision, error) {
	return applySwap(input, command, time.Time{})
}

// ApplyHoldingSwap is for two established holders whose release order can
// still change. Keep the remaining runway plan intact whenever possible.
func ApplyHoldingSwap(input Input, command aman.SwapFlightsCommand, at time.Time) (Decision, error) {
	return applySwap(input, command, at)
}

func applySwap(input Input, command aman.SwapFlightsCommand, holdingAt time.Time) (Decision, error) {
	if err := command.Validate(); err != nil {
		return Decision{}, err
	}
	if err := validateMetadata(command.Metadata, input.Revision); err != nil {
		return Decision{}, err
	}
	working := cloneInput(input)
	a, first, err := activeFlight(working, command.Callsign)
	if err != nil {
		return Decision{}, err
	}
	b, second, err := activeFlight(working, command.OtherCallsign)
	if err != nil {
		return Decision{}, err
	}
	if first.RunwayGroupID != second.RunwayGroupID || first.SelectedSTARFamily == "" || first.SelectedSTARFamily != second.SelectedSTARFamily {
		return Decision{}, invalidArgument("swap requires flights on the same selected STAR family and runway group")
	}
	if !swapFreezeAllowed(first.FreezeReason) || !swapFreezeAllowed(second.FreezeReason) {
		return Decision{}, invalidTransition("swap cannot override manual or TMA freezes")
	}
	order, err := swapOrder(working, first.RunwayGroupID)
	if err != nil {
		return Decision{}, invalidTransition("swap cannot determine the runway order: " + err.Error())
	}
	from, to := slices.Index(order, first.Callsign), slices.Index(order, second.Callsign)
	if from < 0 || to < 0 || first.CurrentSlot == nil || second.CurrentSlot == nil {
		return Decision{}, invalidTransition("swap requires two committed sequence positions")
	}
	order[from], order[to] = order[to], order[from]
	if !holdingAt.IsZero() && sameHoldingQueue(first, second) && first.HoldingQueueID != "" &&
		first.ActiveHoldingSince != nil && second.ActiveHoldingSince != nil && first.HoldingTransit > 0 && second.HoldingTransit > 0 {
		// The occupants can use the same path from the fix. Do not count
		// time to the next crossing of that fix as extra flying time.
		for _, i := range []int{a, b} {
			f := &working.Flights[i]
			ready := holdingAt.Add(f.HoldingTransit).Add(time.Nanosecond)
			f.UsePhysicalTimeForGaps = true
			f.PromotionNotBefore = &ready
		}
		if decision, ok := swapCommittedHoldingSlots(working, input, order, a, b, min(from, to)); ok {
			return decision, nil
		}
	}
	candidate, err := generateReorder(&working, input, order, min(from, to), first.Callsign, second.Callsign)
	if err != nil {
		return Decision{}, invalidTransition("swap cannot satisfy rate and WTC policy: " + err.Error())
	}
	if !candidate.CanCommit() || !slices.Equal(order, groupOrder(candidate, first.RunwayGroupID)) {
		return Decision{}, invalidTransition("swap cannot retain the requested order with protected slots and spacing constraints")
	}
	retainSwapPositions(&working, input, order, first.Callsign, second.Callsign)
	return Decision{Input: working, Candidate: candidate, Changed: true}, nil
}

// Work from the displayed slots. Only a new spacing requirement or a slot
// too early for a release from the fix should disturb other arrivals.
func swapCommittedHoldingSlots(working, original Input, order []aman.Callsign, a, b, first int) (Decision, bool) {
	trial := cloneInput(working)
	left, right := &trial.Flights[a], &trial.Flights[b]
	left.CurrentSlot, right.CurrentSlot = right.CurrentSlot, left.CurrentSlot
	// As in generateReorder, pin the requested order during allocation only.
	// Automatic holding priority must not reverse the controller's instruction.
	byID := make(map[aman.Callsign]int, len(trial.Flights))
	for i, f := range trial.Flights {
		byID[f.Callsign] = i
	}
	for i, id := range order {
		f := &trial.Flights[byID[id]]
		f.ManualOrder, f.ManualPosition = intPointer(i+1), nil
	}
	policies, groups, err := prepareInput(trial)
	if err != nil {
		return Decision{}, false
	}
	group := left.RunwayGroupID
	policy := policies[group]
	entries := committedHoldingSlotEntries(groups[group])
	if len(entries) != len(order) {
		return Decision{}, false
	}
	moved := map[aman.Callsign]bool{left.Callsign: true, right.Callsign: true}
	// A heavy may need extra room ahead of a fixed follower. Use slack
	// before it if reachable, without advancing an ineligible aircraft.
	for i := len(entries) - 2; i >= first; i-- {
		e, next := &entries[i], entries[i+1]
		f := e.flight
		if (!moved[f.Callsign] && !moved[next.flight.Callsign]) || adjacentValid(policy, *e, next) {
			continue
		}
		if !moved[f.Callsign] && !canAdjustSwapFollower(f.Flight) {
			continue
		}
		earlier, ok := previousGridAtOrBefore(policy, next.time.Add(-requiredGap(policy, f, next.flight, next.time)))
		if ok && !earlier.Before(*f.PromotionNotBefore) && (f.SlotNotBefore == nil || !earlier.Before(*f.SlotNotBefore)) {
			e.time, moved[f.Callsign] = earlier, true
		}
	}
	for i := range entries {
		e := &entries[i]
		f := &e.flight
		if !moved[f.Callsign] {
			if i == 0 || !moved[entries[i-1].flight.Callsign] || adjacentValid(policy, entries[i-1], *e) {
				continue
			}
			if !canAdjustSwapFollower(f.Flight) {
				return Decision{}, false
			}
			moved[f.Callsign] = true
		}
		if valid, _, _ := placementWithStableOrder(policy, entries[:i], *f, e.time, false); !valid || e.time.Before(*f.PromotionNotBefore) {
			when, ok := insertionTime(policy, entries[:i], *f, e.time)
			if !ok {
				return Decision{}, false
			}
			e.time = when
		}
		index := byID[f.Callsign]
		slot := trial.Flights[index].CurrentSlot
		slot.Time, slot.Reason = e.time, string(e.reason)
		if f.FreezeReason == aman.FreezeSuperstable {
			trial.Flights[index].CapturedSlot = cloneSlot(slot)
		}
		f.CurrentSlot = original.Flights[index].CurrentSlot
	}
	if !HoldingStackSlotsValid(original, trial, moved) {
		return Decision{}, false
	}
	retainSwapPositions(&trial, original, order, left.Callsign, right.Callsign)
	result := insertionResult(original, group, entries)
	// Leave unrelated slot reasons and captures intact, including TMA rebuilds.
	for i := range result.Entries {
		entry := &result.Entries[i]
		if !moved[entry.Callsign] {
			entry.Reason = CandidateReason(entries[i].flight.CurrentSlot.Reason)
		}
	}
	if !slices.Equal(order, groupOrder(result, group)) {
		return Decision{}, false
	}
	warnings, err := CommittedSpacingWarnings(trial)
	if err != nil {
		return Decision{}, false
	}
	result.Warnings = append(result.Warnings, warnings...)
	sortWarnings(result.Warnings)
	result.retainedSpacing, err = CommittedSpacingAllowance(original)
	return Decision{Input: trial, Candidate: result, Changed: true}, err == nil && result.CanCommit()
}

func canAdjustSwapFollower(f Flight) bool {
	return f.canUsePhysicalTimeForReorder() && (f.FreezeReason != aman.FreezeSuperstable || f.AllowSuperstableRespace)
}

// A changed estimate can make the old order infeasible even when the swap
// resolves it. Use the displayed positions for every committed arrival.
func swapOrder(input Input, group aman.RunwayGroupID) ([]aman.Callsign, error) {
	policies, groups, err := prepareInput(input)
	if err != nil {
		return nil, err
	}
	flights := groups[group]
	order := make([]aman.Callsign, 0, len(flights))
	for _, entry := range committedHoldingSlotEntries(flights) {
		order = append(order, entry.flight.Callsign)
	}
	var pending []preparedFlight
	for _, f := range flights {
		if f.CurrentSlot == nil && f.State != aman.StateLanded && f.State != aman.StateRemoved {
			pending = append(pending, f)
		}
	}
	if len(pending) == 0 {
		return order, nil
	}
	if len(pending) == 1 {
		return append(order, pending[0].Callsign), nil
	}
	// If the old sequence is blocked, optimize the new arrivals separately.
	// Only their relative order is used. generateReorder checks the full proposal.
	entries, _, err := generateGroup(policies[group], flights, nil)
	if err != nil {
		entries, _, err = generateGroup(policies[group], pending, nil)
		if err != nil {
			return nil, err
		}
	}
	for _, entry := range entries {
		if entry.flight.CurrentSlot == nil {
			order = append(order, entry.flight.Callsign)
		}
	}
	return order, nil
}

func swapFreezeAllowed(reason aman.FreezeReason) bool {
	return reason == aman.FreezeNone || reason == aman.FreezeSuperstable
}
