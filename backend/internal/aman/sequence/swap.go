package sequence

import (
	"slices"

	"FlightStrips/internal/aman"
)

// ApplySwap exchanges positions atomically, retaining the order of every other
// flight. The selected flights and eligible FMP-controlled followers can
// recapture automatic slots. Manual locks and TMA freezes remain binding.
// Timings are regenerated under the existing spacing and capacity constraints,
// so exchanging positions does not promise identical slot times.
func ApplySwap(input Input, command aman.SwapFlightsCommand) (Decision, error) {
	if err := command.Validate(); err != nil {
		return Decision{}, err
	}
	if err := validateMetadata(command.Metadata, input.Revision); err != nil {
		return Decision{}, err
	}
	working := cloneInput(input)
	_, first, err := activeFlight(working, command.Callsign)
	if err != nil {
		return Decision{}, err
	}
	_, second, err := activeFlight(working, command.OtherCallsign)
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
