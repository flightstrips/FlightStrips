package sequence

import "FlightStrips/internal/aman"

// Once ordinary vacancy promotions have settled, let the lead of an
// independent occupied hold use an otherwise empty same-STAR interval.
// The fixed-time interleaver checks intervals across manual positions or ranks.
// Take one per runway update so the next search sees the published order.
// Keep all other times fixed, including promotions already accepted.
func balanceOccupiedHolds(policy preparedPolicy, entries []allocatedEntry) {
	at := policy.BalanceHoldsAt
	seen := map[string]bool{}
	reserved := map[aman.Callsign]bool{}
	for i := range entries {
		f := &entries[i].flight
		if f.ActiveHoldingSince == nil || f.HoldingQueueID == "" {
			reserved[f.Callsign] = true
			continue
		}
		reserved[f.Callsign] = seen[f.HoldingQueueID] || f.HoldingTransit <= 0 || !holdingExchangeEligible(f) ||
			f.ManualPosition != nil || f.PreserveTMASlot || f.HoldingReleaseAt != nil || entries[i].reason != ReasonStable
		seen[f.HoldingQueueID] = true
	}
	if len(seen) < 2 {
		return
	}
	for gap := 0; gap+2 < len(entries); gap++ {
		lead, tail := &entries[gap], &entries[gap+1]
		if !lead.time.After(at) || sameSTARGap(policy, lead.flight, tail.flight, tail.time) == 0 || !canTimeInterleave(tail.flight) {
			continue
		}
		indices := gapFillCandidateOrder(entries, gap+2)
		preferOlderHolders(policy, *lead, *tail, entries, indices, reserved)
		trial := interleavePair(policy, entries, gap, at, true, reserved, indices)
		if trial == nil {
			continue
		}
		copy(entries, trial)
		noteOperation(&entries[gap+1].flight, "gap_fill")
		return
	}
}
