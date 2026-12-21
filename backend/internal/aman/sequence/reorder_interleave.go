package sequence

import (
	"slices"
	"time"

	"FlightStrips/internal/aman"
)

const maxInterleaveDelay = 30 * time.Second

// InterleaveAfterReorder runs once in the controller's command, before publishing
// the new order. Routine vacancy promotions may advance flights but must never
// add the allowance again. Only the affected runway is considered.
func (d *Decision) InterleaveAfterReorder(target aman.Callsign, at time.Time) {
	if !d.Changed || at.IsZero() {
		return
	}
	input := cloneInput(d.Input)
	indices := make(map[aman.Callsign]int, len(input.Flights))
	for i, f := range input.Flights {
		indices[f.Callsign] = i
	}
	targetIndex, ok := indices[target]
	if !ok {
		return
	}
	group := input.Flights[targetIndex].RunwayGroupID
	for _, warning := range d.Candidate.Warnings {
		if warning.RunwayGroupID == group && warning.Severity == SeverityConflict {
			return
		}
	}
	// Resolve controller relationships (including holding peers) against the
	// requested sequence, not the positions before the command.
	for _, e := range d.Candidate.Entries {
		if e.RunwayGroupID == group {
			input.Flights[indices[e.Callsign]].CurrentSlot = &aman.Slot{RunwayGroupID: group, Sequence: e.Sequence, Time: e.Time, Revision: input.Revision, Reason: string(e.Reason)}
		}
	}
	policies, flights, err := prepareInput(input)
	if err != nil || !policies[group].AllowCrossFeederOvertake {
		return
	}
	queue, err := baselineQueueEntries(input.Revision, group, flights[group], d.Candidate)
	if err != nil {
		return
	}
	policy := policies[group]
	entries := allocatedQueueEntries(queue)
	changed := false
	// Complete ordinary interleaving first. Taking a holder earlier in the
	// runway sequence must not displace a later fill or delay its follower.
	reserved := make(map[aman.Callsign]bool)
	for _, fixedTimes := range []bool{false, true} {
		for i := 0; i+2 < len(entries); i++ {
			lead, tail := entries[i], entries[i+1]
			if !lead.time.After(at) || sameSTARGap(policy, lead.flight, tail.flight, tail.time) == 0 {
				continue
			}
			if !canTimeInterleave(tail.flight) || !fixedTimes && tail.flight.ManualOrder != nil {
				continue
			}
			if trial := interleavePair(policy, entries, i, at, fixedTimes, reserved); trial != nil {
				entries = trial
				changed = true
				for _, e := range entries[i : i+3] {
					reserved[e.flight.Callsign] = true
				}
				d.Candidate.Operations = append(d.Candidate.Operations, Operation{Callsign: entries[i+1].flight.Callsign, Kind: "gap_fill"})
				if entries[i+2].time.After(tail.time) {
					d.Candidate.Operations = append(d.Candidate.Operations, Operation{Callsign: tail.flight.Callsign, Kind: "protected_slot_respace"})
				}
				i++
			}
		}
	}
	if !changed {
		return
	}

	// Preserve the command's reasons, protections and other runways. Recapture
	// automatic freezes together with their updated sequence numbers.
	previous := make(map[aman.Callsign]CandidateEntry, len(entries))
	for _, e := range d.Candidate.Entries {
		previous[e.Callsign] = e
	}
	d.Candidate.Movements = nil
	for i, e := range d.Candidate.Entries {
		if e.RunwayGroupID == group {
			slot := entries[e.Sequence-1]
			updated := previous[slot.flight.Callsign]
			moved := updated.Sequence != e.Sequence || !updated.Time.Equal(slot.time)
			updated.Sequence, updated.Time = e.Sequence, slot.time
			d.Candidate.Entries[i] = updated
			e = updated
			f := &d.Input.Flights[indices[e.Callsign]]
			if moved && f.FreezeReason == aman.FreezeSuperstable && f.CapturedSlot != nil {
				capture := *f.CapturedSlot
				capture.Sequence, capture.Time = e.Sequence, e.Time
				f.CapturedSlot = &capture
			}
		}
		if movement := movementFor(preparedFlight{Flight: d.Input.Flights[indices[e.Callsign]]}, e); movement != nil {
			d.Candidate.Movements = append(d.Candidate.Movements, *movement)
		}
	}
}

func canTimeInterleave(f preparedFlight) bool {
	return f.canUsePhysicalTimeForReorder() && (f.FreezeReason == aman.FreezeNone || f.canRespaceSuperstable())
}

// A committed time may include scheduled gain. Check physical readiness
// again for both flights, including transit from an occupied hold now.
func interleaveTime(policy preparedPolicy, lead allocatedEntry, f preparedFlight, at, lower time.Time) (time.Time, bool) {
	if f.PromotionNotBefore.After(lower) {
		lower = *f.PromotionNotBefore
	}
	if f.ActiveHoldingSince != nil && f.HoldingTransit > 0 {
		if earliest := at.Add(f.HoldingTransit + time.Second); earliest.After(lower) {
			lower = earliest
		}
	}
	// A scheduled rate change inside the interval is a point to recheck
	// spacing. It does not end the wake requirement from the preceding slot.
	for {
		candidate, ok := nextGridAtOrAfter(policy, lower)
		if !ok {
			return time.Time{}, false
		}
		minimum := lead.time.Add(requiredGap(policy, lead.flight, f, candidate))
		if !candidate.Before(minimum) {
			return candidate, true
		}
		lower = policy.limitToNextRateChange(candidate, minimum)
	}
}

// Move only one other stream's first eligible arrival and its new follower.
// Prefer a fit with no delay. Never cascade into subsequent reservations.
func interleavePair(policy preparedPolicy, entries []allocatedEntry, gap int, at time.Time, fixedTimes bool, reserved map[aman.Callsign]bool) []allocatedEntry {
	tail := entries[gap+1]
	var best []allocatedEntry
	for _, index := range gapFillCandidateOrder(entries, gap+2) {
		filler := entries[index]
		if filler.flight.ManualOrder != nil || !canTimeInterleave(filler.flight) || linkedToNeighbour(entries, index) {
			continue
		}
		if fixedTimes {
			if filler.flight.ActiveHoldingSince == nil || reserved[filler.flight.Callsign] {
				continue
			}
			if !slices.ContainsFunc(entries[gap+1:index], func(e allocatedEntry) bool {
				return e.flight.ManualOrder != nil || e.flight.ManualPosition != nil
			}) {
				continue
			}
			// Only the filler can pass a rank. The tail and all other
			// placements still use the ordinary holding and order checks.
			policy.reorderFiller = filler.flight.Callsign
		}
		lower, ok := gapFillLowerBound(policy, entries, gap, index, at)
		if !ok {
			continue
		}
		when, ok := interleaveTime(policy, entries[gap], filler.flight, at, lower)
		if !ok || !when.Before(tail.time) {
			continue
		}
		filler.time = when
		follow, ok := interleaveTime(policy, filler, tail.flight, at, tail.time)
		if !ok || follow.Sub(tail.time) > maxInterleaveDelay || best != nil && !follow.Before(best[gap+2].time) {
			continue
		}
		if fixedTimes && !follow.Equal(tail.time) {
			continue
		}
		if index > gap+2 && !follow.Before(entries[gap+2].time) {
			continue
		}
		trial := slices.Clone(entries)
		copy(trial[gap+2:index+1], entries[gap+1:index])
		trial[gap+1] = filler
		trial[gap+2].time = follow
		if !validInterleave(policy, entries, trial, gap) {
			continue
		}
		best = trial
		if follow.Equal(tail.time) {
			break
		}
	}
	return best
}

// An older holder retains priority if it could take this gap. It cannot
// leave a controller link or jump its own stream to do so.
func blockedFromInterleave(entries []allocatedEntry, older allocatedEntry, candidate time.Time) bool {
	if older.flight.ManualOrder != nil {
		return true
	}
	for i, e := range entries {
		if e.flight.Callsign == older.flight.Callsign {
			return i > 0 && linkedToNeighbour(entries, i)
		}
		if candidate.Before(e.time) && (e.flight.STARFamily == older.flight.STARFamily ||
			older.flight.HoldingQueueID != "" && e.flight.HoldingQueueID == older.flight.HoldingQueueID ||
			positionPrecedes(e.flight, older.flight)) {
			return true
		}
	}
	return false
}

// Keep an explicitly linked pair from different streams together. Within
// one STAR the order is binding but a different stream may still interleave.
func linkedToNeighbour(entries []allocatedEntry, i int) bool {
	f := entries[i].flight
	prev := entries[i-1].flight
	if prev.STARFamily != f.STARFamily && positionPrecedes(prev, f) {
		return true
	}
	return i+1 < len(entries) && f.STARFamily != entries[i+1].flight.STARFamily && positionPrecedes(f, entries[i+1].flight)
}

func validInterleave(policy preparedPolicy, before, trial []allocatedEntry, gap int) bool {
	fixedTimes := policy.reorderFiller != ""
	for _, i := range []int{gap + 1, gap + 2} {
		entry := trial[i]
		// The fixed follower keeps its controller-assigned position relative
		// to everyone except the filler. Its new spacing is checked with the
		// filler and its holding priority against the original plan below.
		if fixedTimes && i == gap+2 {
			if entry.flight.SlotNotBefore != nil && entry.time.Before(*entry.flight.SlotNotBefore) {
				return false
			}
			continue
		}
		others := slices.Delete(slices.Clone(trial), i, i+1)
		if ok, _, _ := placementWithStableOrder(policy, others, entry.flight, entry.time, false); !ok {
			return false
		}
	}
	// A later follower may have committed to release before a displaced holder
	// can now leave its stack. Do not introduce any new holding-order violation.
	for i := range trial {
		e := &trial[i]
		if i == gap+1 || !fixedTimes && i == gap+2 {
			continue
		}
		bound := holdingPlacementNotBefore(policy, trial, &e.flight, e.time, i)
		if !e.time.Before(bound) {
			continue
		}
		old := slices.IndexFunc(before, func(x allocatedEntry) bool { return x.flight.Callsign == e.flight.Callsign })
		prior := holdingPlacementNotBefore(policy, before, &e.flight, e.time, old)
		if !e.time.Before(prior) || fixedTimes && bound.After(prior) {
			return false
		}
	}
	return true
}
