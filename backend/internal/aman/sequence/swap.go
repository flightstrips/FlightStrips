package sequence

import (
	"slices"
	"sort"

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
	current, err := Generate(working)
	if err != nil {
		return Decision{}, err
	}
	order := groupOrder(current, first.RunwayGroupID)
	// The operator swaps the displayed, committed positions. A fresh automatic
	// candidate may already differ because predictions changed in the meantime.
	// Keep uncommitted new arrivals after the existing sequence.
	sort.SliceStable(order, func(i, j int) bool {
		a := working.Flights[flightIndex(working.Flights, order[i])].CurrentSlot
		b := working.Flights[flightIndex(working.Flights, order[j])].CurrentSlot
		if a == nil || b == nil {
			return a != nil && b == nil
		}
		if !a.Time.Equal(b.Time) {
			return a.Time.Before(b.Time)
		}
		return a.Sequence < b.Sequence
	})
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

func swapFreezeAllowed(reason aman.FreezeReason) bool {
	return reason == aman.FreezeNone || reason == aman.FreezeSuperstable
}
