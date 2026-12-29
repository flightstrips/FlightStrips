package sequence

import (
	"fmt"
	"slices"
	"sort"
	"time"

	"FlightStrips/internal/aman"
)

// QueueOfferConfig owns the explicit lifetime of an earlier-slot opportunity.
// The effective expiry is capped at the candidate slot time.
type QueueOfferConfig struct {
	Validity time.Duration
}

// QueueOfferCalculation carries the pure sequence input through the existing
// coordinator seam until that coordinator binds slots and offers to the next
// committed revision.
type QueueOfferCalculation struct {
	Input  Input
	Config QueueOfferConfig
	// A runway-local command can still publish offers on its own runway
	// when another runway lacks a usable policy or order.
	FallbackGroup aman.RunwayGroupID
}

// VacancyPromotion records an automatic move from a flight's committed slot
// into an earlier queue opportunity that became vacant.
type VacancyPromotion struct {
	Callsign aman.Callsign
	From     aman.Slot
	To       aman.Slot
}

type queueEntry struct {
	flight preparedFlight
	slot   aman.Slot
}

type pendingOffer struct {
	offer            aman.QueueOffer
	assignedSequence int
	flight           preparedFlight
}

type offerKey struct {
	group    aman.RunwayGroupID
	sequence int
	at       time.Time
}

// Find missing positions before allocation renumbers the runway. Merely
// changing the order of the same aircraft must not create a vacancy.
func firstVacancy(flights []preparedFlight) int {
	occupied := make([]bool, len(flights)+1)
	for i := range flights {
		f := &flights[i]
		if f.State == aman.StateRemoved || f.State == aman.StateLanded {
			continue
		}
		if slot := f.committedReservation(); slot != nil && slot.Sequence < len(occupied) {
			occupied[slot.Sequence] = true
		}
	}
	for position := 1; position < len(occupied); position++ {
		if !occupied[position] {
			return position
		}
	}
	return len(occupied)
}

// GenerateWithVacancyPromotions consumes revision-bound queue offers whose
// candidate slots are no longer occupied and also compacts Stable flights into
// any earlier legal runway-grid opportunity. Offers remain evidence of queue
// order for Unstable traffic; a Stable flight no longer depends on a prior
// offer for a slot which is already empty. Every promotion is checked again
// for lifecycle, TETA, runway, manual/freeze boundaries, Stable order, WTC,
// and same-STAR spacing before it is applied. A result may retain spacing
// warnings for unchanged committed pairs, including when no flight is promoted.
func GenerateWithVacancyPromotions(input Input, offers []aman.QueueOffer, at time.Time) (Result, []VacancyPromotion, error) {
	if input.Revision == 0 {
		return Result{}, nil, fmt.Errorf("vacancy promotion requires a committed airport revision")
	}
	if !validUTC(at) {
		return Result{}, nil, fmt.Errorf("vacancy promotion time must be UTC")
	}
	policies, committed, err := prepareInput(input)
	if err != nil {
		return Result{}, nil, err
	}
	for group, flights := range committed {
		policy := policies[group]
		policy.firstVacancy = firstVacancy(flights)
		policies[group] = policy
	}
	// The initial allocation can already exchange a holder with an inbound.
	// An old fix ETA must not allow release before the current time.
	input.Flights = slices.Clone(input.Flights)
	for i := range input.Flights {
		f := &input.Flights[i]
		if f.ActiveHoldingSince != nil && f.HoldingTransit > 0 && f.PromotionNotBefore != nil {
			earliest := at.Add(f.HoldingTransit + time.Second)
			if f.PromotionNotBefore.Before(earliest) {
				f.PromotionNotBefore = &earliest
			}
		}
		// A delayed operational ETA can put an Unstable arrival behind its
		// Stable follower before the vacancy pass even sees it. Try its
		// reachable committed time on removal and after a promotion.
		if slot := f.CurrentSlot; slot != nil && (slot.Sequence > policies[f.RunwayGroupID].firstVacancy || slot.Reason == string(ReasonQueuePromotion)) &&
			f.canUsePhysicalTimeForReorder() && f.ManualOrder == nil && f.reorderTarget.IsZero() &&
			slot.Time.After(at) && slot.Time.Before(f.OperationalTETA) && !slot.Time.Before(*f.PromotionNotBefore) {
			f.reorderTarget = slot.Time
		}
	}
	baseline, err := generate(input, nil)
	if err != nil {
		return baseline, nil, err
	}
	conflicts := ExistingSpacingConflicts(input, baseline)
	if !conflicts.Allows(baseline) {
		return baseline, nil, nil
	}
	baseline.retainedSpacing = conflicts
	// Stable exchanges are already accepted in the baseline. Carry their
	// reservations and order into compaction and the final regeneration.
	working := vacancyBaselineInput(input, baseline)
	prepared, err := prepareFlights(working.Flights, policies)
	if err != nil {
		return Result{}, nil, err
	}

	canonical := append([]aman.QueueOffer(nil), offers...)
	sort.Slice(canonical, func(i, j int) bool {
		a, b := canonical[i], canonical[j]
		if a.RunwayGroupID != b.RunwayGroupID {
			return a.RunwayGroupID < b.RunwayGroupID
		}
		if a.CandidateSlot.Sequence != b.CandidateSlot.Sequence {
			return a.CandidateSlot.Sequence < b.CandidateSlot.Sequence
		}
		if !a.CandidateSlot.Time.Equal(b.CandidateSlot.Time) {
			return a.CandidateSlot.Time.Before(b.CandidateSlot.Time)
		}
		if a.QueuePosition != b.QueuePosition {
			return a.QueuePosition < b.QueuePosition
		}
		return a.Callsign < b.Callsign
	})

	promotionSlots := make(map[aman.Callsign]aman.Slot)
	gapFilled := make(map[aman.Callsign]bool)
	promotions := make([]VacancyPromotion, 0)
	groupIDs := make([]aman.RunwayGroupID, 0, len(prepared))
	for group := range prepared {
		groupIDs = append(groupIDs, group)
	}
	sort.Slice(groupIDs, func(i, j int) bool { return groupIDs[i] < groupIDs[j] })
	for _, group := range groupIDs {
		flights := prepared[group]
		entries, entryErr := baselineQueueEntries(input.Revision, group, flights, baseline)
		if entryErr != nil {
			return Result{}, nil, entryErr
		}
		policy := policies[group]
		for _, offer := range canonical {
			if offer.RunwayGroupID != group || offer.AirportRevision != input.Revision || offer.CandidateSlot.Revision != input.Revision ||
				offer.CandidateSlot.RunwayGroupID != group || !offer.ExpiresAt.After(at) {
				continue
			}
			if _, alreadyPromoted := promotionSlots[offer.Callsign]; alreadyPromoted {
				continue
			}
			if queueSlotOccupied(entries, offer.CandidateSlot) {
				continue
			}
			targetIndex := queueEntryIndex(entries, offer.Callsign)
			if targetIndex < 0 {
				continue
			}
			target := entries[targetIndex]
			if !queueEligible(target.flight) || !offer.CandidateSlot.Time.Before(target.slot.Time) || !isGridSlot(policy, offer.CandidateSlot.Time) ||
				offer.CandidateSlot.Time.Before(promotionLowerBound(policy, target.flight, at)) || crossesProtectedTime(entries, offer.CandidateSlot.Time, target.slot.Time) ||
				crossesStableOrder(entries, target.flight, offer.CandidateSlot.Time) {
				continue
			}
			remaining := make([]allocatedEntry, 0, len(entries)-1)
			for index, entry := range entries {
				if index == targetIndex {
					continue
				}
				remaining = append(remaining, allocatedEntry{flight: entry.flight, time: entry.slot.Time, reason: CandidateReason(entry.slot.Reason)})
			}
			valid, _, _ := placement(policy, remaining, target.flight, offer.CandidateSlot.Time)
			if !valid {
				continue
			}

			if target.flight.CurrentSlot == nil {
				continue
			}
			from, to := *target.flight.CurrentSlot, offer.CandidateSlot
			promotionSlots[target.flight.Callsign] = to
			promotions = append(promotions, VacancyPromotion{Callsign: target.flight.Callsign, From: from, To: to})
			entries[targetIndex].slot = to
			sort.Slice(entries, func(i, j int) bool {
				if !entries[i].slot.Time.Equal(entries[j].slot.Time) {
					return entries[i].slot.Time.Before(entries[j].slot.Time)
				}
				if entries[i].slot.Sequence != entries[j].slot.Sequence {
					return entries[i].slot.Sequence < entries[j].slot.Sequence
				}
				return entries[i].flight.Callsign < entries[j].flight.Callsign
			})
		}
		promotions = compactStableFlights(policy, entries, promotionSlots, promotions, at)
		for _, entry := range fillSequenceGaps(policy, allocatedQueueEntries(entries), at) {
			previous := entries[queueEntryIndex(entries, entry.flight.Callsign)]
			if !entry.time.Before(previous.slot.Time) {
				continue
			}
			to := previous.slot
			to.Time, to.Reason = entry.time, string(ReasonQueuePromotion)
			promotionSlots[entry.flight.Callsign] = to
			gapFilled[entry.flight.Callsign] = true
			if entry.flight.CurrentSlot != nil {
				found := false
				for i := range promotions {
					if promotions[i].Callsign == entry.flight.Callsign {
						promotions[i].To, found = to, true
						break
					}
				}
				if !found {
					promotions = append(promotions, VacancyPromotion{Callsign: entry.flight.Callsign, From: *entry.flight.CurrentSlot, To: to})
				}
			}
		}
	}

	result, err := generate(working, promotionSlots)
	if err != nil || !conflicts.Allows(result) {
		result, promotionSlots = recoverVacancyPromotions(working, policies, prepared, baseline, conflicts, promotionSlots, gapFilled, at)
		if len(promotionSlots) == 0 {
			return baseline, nil, nil
		}
		promotions = slices.DeleteFunc(promotions, func(promotion VacancyPromotion) bool {
			_, accepted := promotionSlots[promotion.Callsign]
			return !accepted
		})
	}
	reportSlotMovements(input, &result, promotions)
	// Reapplying an Unstable flight's earlier target after baseline allocation
	// can land it back in its committed slot. Do not audit that as a new move.
	promotions = slices.DeleteFunc(promotions, func(p VacancyPromotion) bool {
		if p.From.Sequence != p.To.Sequence || !p.From.Time.Equal(p.To.Time) {
			return false
		}
		delete(promotionSlots, p.Callsign)
		return true
	})
	for _, entry := range result.Entries {
		if _, promoted := promotionSlots[entry.Callsign]; !promoted {
			continue
		}
		if gapFilled[entry.Callsign] {
			result.Operations = append(result.Operations, Operation{Callsign: entry.Callsign, Kind: "gap_fill"})
		}
		result.Operations = append(result.Operations, Operation{Callsign: entry.Callsign, Kind: "vacancy_promotion"})
	}
	result.retainedSpacing = conflicts
	return result, promotions, nil
}

// Recover runway batches before retrying individual moves. A promotion can
// depend on another arrival taking its old slot to preserve spacing. Each
// individual retry sees the last validated queue and uses the placement rules
// that produced the proposal.
func recoverVacancyPromotions(input Input, policies map[aman.RunwayGroupID]preparedPolicy, prepared map[aman.RunwayGroupID][]preparedFlight, result Result, conflicts RetainedSpacing, proposals map[aman.Callsign]aman.Slot, gapFilled map[aman.Callsign]bool, at time.Time) (Result, map[aman.Callsign]aman.Slot) {
	callsigns := make([]aman.Callsign, 0, len(proposals))
	for callsign := range proposals {
		callsigns = append(callsigns, callsign)
	}
	sort.Slice(callsigns, func(i, j int) bool {
		a, b := proposals[callsigns[i]], proposals[callsigns[j]]
		if a.RunwayGroupID != b.RunwayGroupID {
			return a.RunwayGroupID < b.RunwayGroupID
		}
		if !a.Time.Equal(b.Time) {
			return a.Time.Before(b.Time)
		}
		return callsigns[i] < callsigns[j]
	})
	slots := make(map[aman.Callsign]aman.Slot)
	try := func(batch []aman.Callsign) bool {
		for _, callsign := range batch {
			slots[callsign] = proposals[callsign]
		}
		trial, err := generate(input, slots)
		if err == nil && conflicts.Allows(trial) {
			result = trial
			return true
		}
		for _, callsign := range batch {
			delete(slots, callsign)
		}
		return false
	}
	originals := make(map[aman.Callsign]time.Time, len(proposals))
	for _, entry := range result.Entries {
		originals[entry.Callsign] = entry.Time
	}
	for len(callsigns) > 0 {
		group := proposals[callsigns[0]].RunwayGroupID
		end := 1
		for end < len(callsigns) && proposals[callsigns[end]].RunwayGroupID == group {
			end++
		}
		batch := callsigns[:end]
		runwaySize := len(batch)
		callsigns = callsigns[end:]
		if len(batch) > 1 && try(batch) {
			continue
		}

		// Flights whose moves share runway time can depend on each other.
		// Keep overlapping moves together when an unrelated offer on the
		// same runway invalidates the runway-wide trial.
		for len(batch) > 0 {
			end := 1
			through := originals[batch[0]]
			for end < len(batch) && !proposals[batch[end]].Time.After(through) {
				if original := originals[batch[end]]; original.After(through) {
					through = original
				}
				end++
			}
			dependent := batch[:end]
			if len(dependent) > 1 && len(dependent) < runwaySize && try(dependent) {
				batch = batch[end:]
				continue
			}
			for _, callsign := range dependent {
				proposal := proposals[callsign]
				entries, err := baselineQueueEntries(input.Revision, group, prepared[group], result)
				if err == nil && canRetryVacancyPromotion(policies[group], entries, callsign, proposal.Time, at, gapFilled[callsign]) {
					try([]aman.Callsign{callsign})
				}
			}
			batch = batch[end:]
		}
	}
	return result, slots
}

func canRetryVacancyPromotion(policy preparedPolicy, entries []queueEntry, callsign aman.Callsign, candidate, at time.Time, gapFill bool) bool {
	index := queueEntryIndex(entries, callsign)
	if index < 0 || !candidate.Before(entries[index].slot.Time) {
		return false
	}
	target := entries[index]
	allocated := allocatedQueueEntries(entries)
	if gapFill {
		if !gapFillEligible(target.flight) || !isGridSlot(policy, candidate) {
			return false
		}
		// Check the proposed gap and the old slot in the latest validated
		// layout, since a rejected move may have restored a boundary.
		trailing := sort.Search(index+1, func(i int) bool { return !allocated[i].time.Before(candidate) })
		if trailing < index && !policy.AllowCrossFeederOvertake || !candidate.Before(allocated[trailing].time) {
			return false
		}
		lower, ok := gapFillLowerBound(policy, allocated, trailing-1, index, at)
		if !ok || candidate.Before(lower) {
			return false
		}
		valid, _, _ := placementWithStableOrder(policy, slices.Delete(allocated, index, index+1), target.flight, candidate, false)
		return valid
	}
	if crossesProtectedTime(entries, candidate, target.slot.Time) || crossesStableOrder(entries, target.flight, candidate) {
		return false
	}
	valid, _, _ := placement(policy, slices.Delete(allocated, index, index+1), target.flight, candidate)
	return valid
}

func allocatedQueueEntries(entries []queueEntry) []allocatedEntry {
	allocated := make([]allocatedEntry, 0, len(entries))
	for _, entry := range entries {
		allocated = append(allocated, allocatedEntry{flight: entry.flight, time: entry.slot.Time, reason: CandidateReason(entry.slot.Reason)})
	}
	return allocated
}

func vacancyBaselineInput(input Input, baseline Result) Input {
	working := cloneInput(input)
	for _, operation := range baseline.Operations {
		for i := range working.Flights {
			if working.Flights[i].Callsign == operation.Callsign {
				working.Flights[i].Operations = append(working.Flights[i].Operations, operation.Kind)
			}
		}
	}
	byCallsign := make(map[aman.Callsign]CandidateEntry, len(baseline.Entries))
	for _, entry := range baseline.Entries {
		byCallsign[entry.Callsign] = entry
	}
	for index, flight := range working.Flights {
		if flight.CurrentSlot == nil || flight.ManualOrder != nil ||
			(flight.State != aman.StateStable && !flight.HoldingSlotProtected) {
			continue
		}
		entry, exists := byCallsign[flight.Callsign]
		if !exists {
			continue
		}
		flight.priorCommittedSlot = input.Flights[index].committedReservation()
		flight.usePriorCommittedSlot = true
		flight.CurrentSlot.Sequence = entry.Sequence
		if entry.Reason == ReasonStable {
			flight.CurrentSlot.Time = entry.Time
		}
		working.Flights[index] = flight
	}
	return working
}

// compactStableFlights moves Stable and holding flights monotonically earlier without
// changing their committed relative order. A Superstable flight may accept an
// earlier vacancy, but it cannot cross another freeze or manual-order boundary.
// TMA and manual freezes remain immovable. The current slot is always retained
// when no earlier opportunity satisfies the complete placement policy.
func compactStableFlights(policy preparedPolicy, entries []queueEntry, promotionSlots map[aman.Callsign]aman.Slot, promotions []VacancyPromotion, at time.Time) []VacancyPromotion {
	stableCallsigns := make([]aman.Callsign, 0, len(entries))
	for _, entry := range entries {
		if stablePromotionEligible(entry.flight) {
			stableCallsigns = append(stableCallsigns, entry.flight.Callsign)
		}
	}

	promotionIndexes := make(map[aman.Callsign]int, len(promotions))
	for index := range promotions {
		promotionIndexes[promotions[index].Callsign] = index
	}
	for _, callsign := range stableCallsigns {
		targetIndex := queueEntryIndex(entries, callsign)
		if targetIndex < 0 {
			continue
		}
		target := entries[targetIndex]
		remaining := make([]allocatedEntry, 0, len(entries)-1)
		for index, entry := range entries {
			if index == targetIndex {
				continue
			}
			remaining = append(remaining, allocatedEntry{flight: entry.flight, time: entry.slot.Time, reason: CandidateReason(entry.slot.Reason)})
		}

		lower := promotionLowerBound(policy, target.flight, at)
		// Start beyond order/freeze boundaries rather than iterating through
		// the entire interval. Continuous spacing has no discrete next cell.
		for _, entry := range entries {
			if entry.flight.Callsign == callsign || !entry.slot.Time.Before(target.slot.Time) {
				continue
			}
			protected := entry.flight.FreezeReason != aman.FreezeNone || entry.flight.ManualOrder != nil
			priorStable := target.flight.stableOrder != nil && entry.flight.stableOrder != nil &&
				*entry.flight.stableOrder < *target.flight.stableOrder
			if protected || priorStable {
				boundary := entry.slot.Time.Add(time.Nanosecond)
				if boundary.After(lower) {
					lower = boundary
				}
			}
		}
		candidate, ok := nextGridAtOrAfter(policy, lower)
		for ok && candidate.Before(target.slot.Time) {
			if !crossesProtectedTime(entries, candidate, target.slot.Time) && !crossesStableOrder(entries, target.flight, candidate) {
				valid, _, later := placement(policy, remaining, target.flight, candidate)
				if valid {
					to := aman.Slot{
						Time: candidate, RunwayGroupID: target.slot.RunwayGroupID,
						Sequence: target.slot.Sequence, Revision: target.slot.Revision,
						Reason: string(ReasonQueuePromotion),
					}
					promotionSlots[callsign] = to
					if promotionIndex, promoted := promotionIndexes[callsign]; promoted {
						promotions[promotionIndex].To = to
					} else {
						promotionIndexes[callsign] = len(promotions)
						promotions = append(promotions, VacancyPromotion{Callsign: callsign, From: *target.flight.CurrentSlot, To: to})
					}
					entries[targetIndex].slot = to
					sort.Slice(entries, func(i, j int) bool {
						if !entries[i].slot.Time.Equal(entries[j].slot.Time) {
							return entries[i].slot.Time.Before(entries[j].slot.Time)
						}
						if entries[i].slot.Sequence != entries[j].slot.Sequence {
							return entries[i].slot.Sequence < entries[j].slot.Sequence
						}
						return entries[i].flight.Callsign < entries[j].flight.Callsign
					})
					break
				}
				if later.After(candidate) {
					candidate, ok = nextGridAtOrAfter(policy, later)
					continue
				}
			}
			advance := time.Nanosecond
			if policy.ContinuousSpacing {
				advance = policy.intervalAt(candidate)
			}
			candidate, ok = nextGridAtOrAfter(policy, candidate.Add(advance))
		}
	}
	return promotions
}

func stablePromotionEligible(flight preparedFlight) bool {
	if flight.PreserveTMASlot || (flight.State != aman.StateStable && !flight.HoldingSlotProtected) || flight.ManualOrder != nil || flight.ReleaseRank != nil || flight.CurrentSlot == nil {
		return false
	}
	switch flight.FreezeReason {
	case aman.FreezeNone:
		return flight.ProtectCurrentSlot
	case aman.FreezeSuperstable:
		return flight.CapturedSlot != nil
	default:
		return false
	}
}

func promotionLowerBound(policy preparedPolicy, flight preparedFlight, at time.Time) time.Time {
	lower := flight.OperationalTETA.Add(-policy.EarlyTolerance)
	if flight.HoldingPriorityExchange && flight.ActiveHoldingSince != nil && flight.PromotionNotBefore != nil {
		// A delayed operational estimate is not a physical release bound for
		// confirmed holding. Use the current journey when filling a vacancy.
		lower = *flight.PromotionNotBefore
	}
	if !lower.After(at) {
		lower = at.Add(time.Nanosecond)
	}
	if flight.PromotionNotBefore != nil && lower.Before(*flight.PromotionNotBefore) {
		lower = *flight.PromotionNotBefore
	}
	return lower
}

// Stable order is committed by sequence number. The nearest time neighbor may
// be Unstable, so checking only placement's adjacent neighbors is insufficient.
func crossesStableOrder(entries []queueEntry, target preparedFlight, candidate time.Time) bool {
	if target.stableOrder == nil {
		return false
	}
	for _, entry := range entries {
		if entry.flight.Callsign == target.Callsign || entry.flight.stableOrder == nil {
			continue
		}
		if *entry.flight.stableOrder < *target.stableOrder && !candidate.After(entry.slot.Time) {
			return true
		}
		if *entry.flight.stableOrder > *target.stableOrder && !candidate.Before(entry.slot.Time) {
			return true
		}
	}
	return false
}

func baselineQueueEntries(revision aman.SequenceRevision, group aman.RunwayGroupID, flights []preparedFlight, baseline Result) ([]queueEntry, error) {
	byID := make(map[aman.Callsign]preparedFlight, len(flights))
	for _, flight := range flights {
		byID[flight.Callsign] = flight
	}
	entries := make([]queueEntry, 0, len(flights))
	for _, candidate := range baseline.Entries {
		if candidate.RunwayGroupID != group {
			continue
		}
		flight, exists := byID[candidate.Callsign]
		if !exists {
			return nil, fmt.Errorf("baseline flight %q is missing from runway group %q", candidate.Callsign, group)
		}
		entries = append(entries, queueEntry{flight: flight, slot: aman.Slot{
			Time: candidate.Time, RunwayGroupID: group, Sequence: candidate.Sequence,
			Revision: revision, Reason: string(candidate.Reason),
		}})
	}
	return entries, nil
}

func queueEntryIndex(entries []queueEntry, callsign aman.Callsign) int {
	for index := range entries {
		if entries[index].flight.Callsign == callsign {
			return index
		}
	}
	return -1
}

func queueSlotOccupied(entries []queueEntry, slot aman.Slot) bool {
	for _, entry := range entries {
		if entry.slot.Time.Equal(slot.Time) {
			return true
		}
	}
	return false
}

func crossesProtectedTime(entries []queueEntry, candidateTime, targetTime time.Time) bool {
	for _, entry := range entries {
		if !entry.slot.Time.After(candidateTime) || !entry.slot.Time.Before(targetTime) {
			continue
		}
		if entry.flight.FreezeReason != aman.FreezeNone || entry.flight.ManualOrder != nil {
			return true
		}
	}
	return false
}

func isGridSlot(policy preparedPolicy, candidate time.Time) bool {
	grid, ok := previousGridAtOrBefore(policy, candidate)
	return ok && grid.Equal(candidate)
}

// CalculateQueueOffers calculates occupied earlier-slot opportunities from a
// committed sequence revision. It neither mutates input nor allocates a new
// revision.
func CalculateQueueOffers(input Input, config QueueOfferConfig, at time.Time) ([]aman.QueueOffer, error) {
	if input.Revision == 0 {
		return nil, fmt.Errorf("queue offers require a committed airport revision")
	}
	if config.Validity <= 0 {
		return nil, fmt.Errorf("queue offers require positive validity")
	}
	if !validUTC(at) {
		return nil, fmt.Errorf("queue offer calculation time must be UTC")
	}
	policies, prepared, err := prepareInput(input)
	if err != nil {
		return nil, err
	}

	pending := make(map[offerKey][]pendingOffer)
	for group, flights := range prepared {
		entries, err := queueEntries(input.Revision, flights)
		if err != nil {
			return nil, err
		}
		policy := policies[group]
		for targetIndex, target := range entries {
			if !queueEligible(target.flight) {
				continue
			}
			for candidateIndex := 0; candidateIndex < targetIndex; candidateIndex++ {
				candidate := entries[candidateIndex]
				if candidate.flight.FreezeReason != aman.FreezeNone || candidate.flight.ManualOrder != nil {
					continue
				}
				if candidate.slot.Time.Before(target.flight.OperationalTETA.Add(-policy.EarlyTolerance)) {
					continue
				}
				if crossesProtectedOrder(entries, candidateIndex, targetIndex) {
					continue
				}
				expiresAt := at.Add(config.Validity)
				if candidate.slot.Time.Before(expiresAt) {
					expiresAt = candidate.slot.Time
				}
				if !expiresAt.After(at) {
					continue
				}
				remaining := make([]allocatedEntry, 0, len(entries)-2)
				for index, entry := range entries {
					if index == candidateIndex || index == targetIndex {
						continue
					}
					remaining = append(remaining, allocatedEntry{flight: entry.flight, time: entry.slot.Time, reason: CandidateReason(entry.slot.Reason)})
				}
				valid, _, _ := queuePlacement(policy, remaining, target.flight, candidate.slot.Time)
				if !valid {
					continue
				}
				key := offerKey{group: group, sequence: candidate.slot.Sequence, at: candidate.slot.Time}
				pending[key] = append(pending[key], pendingOffer{
					offer: aman.QueueOffer{
						Callsign: target.flight.Callsign, RunwayGroupID: group, CandidateSlot: candidate.slot,
						ExpiresAt: expiresAt, AirportRevision: input.Revision, Reason: aman.QueueOfferEarlierOccupiedSlot,
					},
					assignedSequence: target.slot.Sequence,
					flight:           target.flight,
				})
			}
		}
	}

	offers := make([]aman.QueueOffer, 0)
	for _, candidates := range pending {
		sort.Slice(candidates, func(i, j int) bool {
			if candidates[i].assignedSequence != candidates[j].assignedSequence {
				return candidates[i].assignedSequence < candidates[j].assignedSequence
			}
			return flightLess(candidates[i].flight, candidates[j].flight)
		})
		for index := range candidates {
			candidates[index].offer.QueuePosition = index + 1
			offers = append(offers, candidates[index].offer)
		}
	}
	sort.Slice(offers, func(i, j int) bool {
		a, b := offers[i], offers[j]
		if a.RunwayGroupID != b.RunwayGroupID {
			return a.RunwayGroupID < b.RunwayGroupID
		}
		if a.CandidateSlot.Sequence != b.CandidateSlot.Sequence {
			return a.CandidateSlot.Sequence < b.CandidateSlot.Sequence
		}
		if !a.CandidateSlot.Time.Equal(b.CandidateSlot.Time) {
			return a.CandidateSlot.Time.Before(b.CandidateSlot.Time)
		}
		if a.QueuePosition != b.QueuePosition {
			return a.QueuePosition < b.QueuePosition
		}
		return a.Callsign < b.Callsign
	})
	return offers, nil
}

// ProjectQueueOffers replaces every flight's offers from one calculation and
// rejects a stale or slot-inconsistent projection.
func ProjectQueueOffers(state aman.AirportState, input Input, config QueueOfferConfig, at time.Time) (aman.AirportState, error) {
	return projectQueueOffers(state, input, config, at, "")
}

func projectQueueOffers(state aman.AirportState, input Input, config QueueOfferConfig, at time.Time, fallback aman.RunwayGroupID) (aman.AirportState, error) {
	if state.Revision != input.Revision {
		return aman.AirportState{}, &aman.DomainError{Class: aman.ErrorRevisionConflict, Message: fmt.Sprintf("queue offer revision %d does not match airport revision %d", input.Revision, state.Revision)}
	}
	offers, err := CalculateQueueOffers(input, config, at)
	if err != nil && fallback != "" {
		// Only narrow offer generation. Validate the complete airport below
		// and withdraw stale offers on every runway for the new revision.
		offers, err = CalculateQueueOffers(input.ForRunwayGroup(fallback), config, at)
	}
	if err != nil {
		return aman.AirportState{}, err
	}
	projected := state
	projected.Flights = append([]aman.AMANFlight(nil), state.Flights...)
	indexes := make(map[aman.Callsign]int, len(projected.Flights))
	for index := range projected.Flights {
		projected.Flights[index].QueueOffers = nil
		indexes[projected.Flights[index].Callsign] = index
	}
	inputFlights := make(map[aman.Callsign]Flight, len(input.Flights))
	for _, flight := range input.Flights {
		inputFlights[flight.Callsign] = flight
		index, exists := indexes[flight.Callsign]
		if !exists || !slotsEqual(projected.Flights[index].Slot, flight.CurrentSlot) {
			return aman.AirportState{}, fmt.Errorf("queue offer input flight %q does not match airport slot state", flight.Callsign)
		}
	}
	for _, flight := range projected.Flights {
		inputFlight, exists := inputFlights[flight.Callsign]
		if flight.SequenceDisposition.Participates() && flight.Slot != nil && (!exists || !slotsEqual(flight.Slot, inputFlight.CurrentSlot)) {
			return aman.AirportState{}, fmt.Errorf("airport slot flight %q is missing from queue offer input", flight.Callsign)
		}
	}
	for _, offer := range offers {
		index, exists := indexes[offer.Callsign]
		if !exists {
			return aman.AirportState{}, fmt.Errorf("queue offer flight %q does not match airport slot state", offer.Callsign)
		}
		projected.Flights[index].QueueOffers = append(projected.Flights[index].QueueOffers, offer)
	}
	for index := range projected.Flights {
		sort.Slice(projected.Flights[index].QueueOffers, func(i, j int) bool {
			a, b := projected.Flights[index].QueueOffers[i], projected.Flights[index].QueueOffers[j]
			if a.CandidateSlot.Sequence != b.CandidateSlot.Sequence {
				return a.CandidateSlot.Sequence < b.CandidateSlot.Sequence
			}
			return a.QueuePosition < b.QueuePosition
		})
	}
	if err := projected.Validate(); err != nil {
		return aman.AirportState{}, err
	}
	return projected, nil
}

func (c QueueOfferCalculation) project(state aman.AirportState, revision aman.SequenceRevision, at time.Time) (aman.AirportState, error) {
	input := cloneInput(c.Input)
	input.Revision = revision
	for index := range input.Flights {
		if input.Flights[index].CurrentSlot != nil {
			input.Flights[index].CurrentSlot.Revision = revision
		}
	}
	return projectQueueOffers(state, input, c.Config, at, c.FallbackGroup)
}

func queueEntries(revision aman.SequenceRevision, flights []preparedFlight) ([]queueEntry, error) {
	entries := make([]queueEntry, 0, len(flights))
	for _, flight := range flights {
		if flight.State == aman.StateLanded || flight.State == aman.StateRemoved || flight.CurrentSlot == nil {
			continue
		}
		slot := *flight.CurrentSlot
		if slot.Revision != revision || slot.Reason == "" {
			return nil, fmt.Errorf("flight %q has a stale or incomplete committed slot", flight.Callsign)
		}
		entries = append(entries, queueEntry{flight: flight, slot: slot})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].slot.Sequence != entries[j].slot.Sequence {
			return entries[i].slot.Sequence < entries[j].slot.Sequence
		}
		if !entries[i].slot.Time.Equal(entries[j].slot.Time) {
			return entries[i].slot.Time.Before(entries[j].slot.Time)
		}
		return entries[i].flight.Callsign < entries[j].flight.Callsign
	})
	tied := false
	for index := 1; index < len(entries); index++ {
		current, previous := entries[index].slot, entries[index-1].slot
		if current.Sequence == previous.Sequence || current.Time.Before(previous.Time) {
			return nil, fmt.Errorf("runway group %q has duplicate or unordered committed slots", current.RunwayGroupID)
		}
		tied = tied || current.Time.Equal(previous.Time)
	}
	if tied {
		// The committed slots remain valid state, but this runway cannot offer
		// an unambiguous earlier opportunity while two slots share a time.
		return nil, nil
	}
	return entries, nil
}

func queueEligible(flight preparedFlight) bool {
	return !flight.PreserveTMASlot && (flight.State == aman.StateUnstable || flight.State == aman.StateStable) && flight.FreezeReason == aman.FreezeNone && flight.ManualOrder == nil && flight.ReleaseRank == nil
}

func crossesProtectedOrder(entries []queueEntry, candidateIndex, targetIndex int) bool {
	for index := candidateIndex + 1; index < targetIndex; index++ {
		flight := entries[index].flight
		if flight.FreezeReason != aman.FreezeNone || flight.ManualOrder != nil {
			return true
		}
	}
	return false
}

func slotsEqual(left, right *aman.Slot) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return left.Time.Equal(right.Time) && left.RunwayGroupID == right.RunwayGroupID && left.Sequence == right.Sequence && left.Revision == right.Revision && left.Reason == right.Reason
}

func reportSlotMovements(input Input, result *Result, promotions []VacancyPromotion) {
	// Report changes against the original committed reservations, rather than
	// the intermediate baseline used to validate vacancy opportunities.
	originals := make(map[aman.Callsign]Flight, len(input.Flights))
	for _, flight := range input.Flights {
		originals[flight.Callsign] = flight
	}
	result.Movements = []SlotMovement{}
	finalEntries := make(map[aman.Callsign]CandidateEntry, len(result.Entries))
	for _, entry := range result.Entries {
		finalEntries[entry.Callsign] = entry
		if movement := movementFor(preparedFlight{Flight: originals[entry.Callsign]}, entry); movement != nil {
			result.Movements = append(result.Movements, *movement)
		}
	}
	for index := range promotions {
		promotion := &promotions[index]
		promotion.From = *originals[promotion.Callsign].CurrentSlot
		if entry, exists := finalEntries[promotion.Callsign]; exists {
			promotion.To = aman.Slot{
				Time: entry.Time, RunwayGroupID: entry.RunwayGroupID, Sequence: entry.Sequence,
				Revision: input.Revision, Reason: string(entry.Reason),
			}
		}
	}
}
