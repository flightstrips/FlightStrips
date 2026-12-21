package sequence

import (
	"fmt"
	"slices"
	"sort"
	"time"

	"FlightStrips/internal/aman"
)

// Decision is the complete, uncommitted result of one pure sequence-policy
// operation. #323 owns revision allocation, persistence, and publication.
type Decision struct {
	Input              Input
	Candidate          Result
	Changed            bool
	RateReplanDeferred string
}

func ApplyMove(input Input, command MoveFlightCommand) (Decision, error) {
	plan, err := PlanMove(input, command)
	if err != nil {
		return Decision{}, err
	}
	return plan.Apply(input)
}

// Resolve edits before releasing any holding rebuilds. A move undone in
// the same draft must not clear a reservation or create a manual position.
type MovePlan struct {
	command       MoveFlightCommand
	order         []aman.Callsign
	firstAffected int
	Targets       []aman.Callsign
}

func PlanMove(input Input, command MoveFlightCommand) (MovePlan, error) {
	if err := command.Validate(input.Revision); err != nil {
		return MovePlan{}, err
	}
	moves := aman.MoveFlightCommand(command).Moves()
	batch := len(moves) > 1
	order, err := moveOrder(input, command.RunwayGroupID, batch)
	if err != nil {
		return MovePlan{}, err
	}
	original := slices.Clone(order)
	type pair struct{ before, after aman.Callsign }
	crossings := make(map[pair]aman.Callsign)
	// Each anchor refers to the result of earlier edits. Only the final order
	// is a proposed sequence, so calculate slots and spacing exactly once.
	for _, move := range moves {
		anchorID := move.BeforeCallsign
		if anchorID == nil {
			anchorID = move.AfterCallsign
		}
		_, target, err := activeFlight(input, move.Callsign)
		if err != nil {
			return MovePlan{}, err
		}
		_, anchor, err := activeFlight(input, *anchorID)
		if err != nil {
			return MovePlan{}, err
		}
		if target.RunwayGroupID != command.RunwayGroupID || anchor.RunwayGroupID != command.RunwayGroupID {
			return MovePlan{}, invalidArgument("move flight and anchor must belong to the requested runway group")
		}
		if target.FreezeReason != aman.FreezeNone && !target.canRespaceSuperstable() {
			return MovePlan{}, invalidTransition("move requires the flight freeze to be released first")
		}
		from := slices.Index(order, move.Callsign)
		if from < 0 || !slices.Contains(order, *anchorID) || batch && (target.CurrentSlot == nil || anchor.CurrentSlot == nil) {
			return MovePlan{}, notFound("move flight or anchor has no active slot")
		}
		order = slices.Delete(order, from, from+1)
		insertAt := slices.Index(order, *anchorID)
		if move.AfterCallsign != nil {
			insertAt++
		}
		if batch {
			// Reverse crossings cancel even if the other aircraft moved back.
			for _, peer := range order[min(from, insertAt):max(from, insertAt)] {
				before, after := move.Callsign, peer
				if insertAt > from {
					before, after = peer, move.Callsign
				}
				if _, undo := crossings[pair{after, before}]; undo {
					delete(crossings, pair{after, before})
				} else {
					crossings[pair{before, after}] = move.Callsign
				}
			}
		}
		order = slices.Insert(order, insertAt, move.Callsign)
	}
	firstAffected := 0
	for firstAffected < len(order) && original[firstAffected] == order[firstAffected] {
		firstAffected++
	}
	if firstAffected == len(order) {
		if batch {
			return MovePlan{}, invalidTransition("draft does not change the runway order")
		}
		firstAffected = slices.Index(order, command.Callsign)
	}
	plan := MovePlan{command: command, order: order, firstAffected: firstAffected}
	if batch {
		selected := make(map[aman.Callsign]bool)
		for _, id := range crossings {
			selected[id] = true
		}
		for _, id := range order {
			if selected[id] {
				plan.Targets = append(plan.Targets, id)
			}
		}
	} else {
		plan.Targets = []aman.Callsign{command.Callsign}
	}
	return plan, nil
}

func (plan MovePlan) Apply(input Input) (Decision, error) {
	command, order := plan.command, plan.order
	if err := validateMetadata(command.Metadata, input.Revision); err != nil {
		return Decision{}, err
	}
	working := cloneInput(input)
	candidate, err := generateReorder(&working, input, order, plan.firstAffected)
	if err != nil {
		return Decision{}, invalidTransition("move cannot satisfy rate and WTC policy: " + err.Error())
	}
	if !candidate.CanCommit() {
		return Decision{}, invalidTransition("move would conflict with a protected slot")
	}
	wantOrder := groupOrder(candidate, command.RunwayGroupID)
	if len(command.AdditionalMoves) > 0 {
		if !slices.Equal(order, wantOrder) {
			return Decision{}, invalidTransition("cannot retain the drafted runway order with protected slots and spacing constraints")
		}
	} else {
		targetAt := slices.Index(wantOrder, command.Callsign)
		if command.BeforeCallsign != nil && targetAt+1 != slices.Index(wantOrder, *command.BeforeCallsign) ||
			command.AfterCallsign != nil && targetAt-1 != slices.Index(wantOrder, *command.AfterCallsign) {
			return Decision{}, invalidTransition("move cannot satisfy the requested anchor under rate and WTC policy")
		}
	}
	retainManualPositions(&working, input, wantOrder, plan.Targets...)
	return Decision{Input: working, Candidate: candidate, Changed: !inputsEqualOrder(input, working) || len(candidate.Movements) > 0}, nil
}

func moveOrder(working Input, group aman.RunwayGroupID, batch bool) ([]aman.Callsign, error) {
	if batch {
		return swapOrder(working, group)
	}
	// Resolve the controller's anchor before ordinary arrivals yield their
	// slots to holds. Otherwise an unrelated automatic exchange can become
	// part of the manual order and make a feasible move impossible.
	baseline := working
	baseline.Flights = slices.Clone(working.Flights)
	for i := range baseline.Flights {
		f := &baseline.Flights[i]
		if f.ArrivalQueueTime == nil && f.ActiveHoldingSince == nil {
			f.HoldingPriorityExchange = false
		}
	}
	current, err := Generate(baseline)
	if err != nil {
		return nil, err
	}
	return groupOrder(current, group), nil
}

// Reuse the runway opportunities in the affected part of the sequence.
// A prior promotion can leave the operational ETA much later than the slot
// the aircraft can already reach. Reapplying that delay to one follower
// would push the entire remaining sequence back until the next gap fill.
func generateReorder(working *Input, committed Input, order []aman.Callsign, first int, swap ...aman.Callsign) (Result, error) {
	trial := *working
	trial.Flights = slices.Clone(working.Flights)
	byID := make(map[aman.Callsign]int, len(trial.Flights))
	for i, f := range trial.Flights {
		byID[f.Callsign] = i
	}
	times := make([]time.Time, 0, len(order)-first)
	for _, id := range order[first:] {
		if slot := trial.Flights[byID[id]].CurrentSlot; slot != nil {
			times = append(times, slot.Time)
		}
	}
	slices.SortFunc(times, time.Time.Compare)
	for position, id := range order {
		f := &trial.Flights[byID[id]]
		f.ManualOrder, f.ManualPosition = intPointer(position+1), nil
		if position < first {
			continue
		}
		if f.canRespaceSuperstable() || f.FreezeReason == aman.FreezeSuperstable && slices.Contains(swap, id) {
			f.FreezeReason, f.FrozenAt, f.FrozenOperationalTETA, f.CapturedSlot = aman.FreezeNone, nil, nil, nil
		}
		if f.FreezeReason == aman.FreezeNone {
			f.ProtectCurrentSlot = false
		}
		if f.CurrentSlot == nil {
			continue
		}
		target := times[0]
		times = times[1:]
		if f.canUsePhysicalTimeForReorder() {
			// A follower already assigned a gain can retain that target.
			// New earlier opportunities must be physically reachable.
			keepGain := f.SlotNotBefore != nil && !target.Before(*f.SlotNotBefore) && target.Equal(f.CurrentSlot.Time)
			if f.PromotionNotBefore.After(target) && !keepGain {
				target = *f.PromotionNotBefore
			}
			f.reorderTarget = target
		}
	}
	candidate, err := GenerateWithCommittedSpacing(trial, committed)
	if err != nil {
		return Result{}, err
	}
	// Only the slot changes. Retain the original frozen prediction and clock.
	for i := range candidate.Entries {
		entry := &candidate.Entries[i]
		index := byID[entry.Callsign]
		f := &working.Flights[index]
		if f.FreezeReason != aman.FreezeSuperstable || trial.Flights[index].FreezeReason != aman.FreezeNone {
			continue
		}
		entry.FreezeReason, entry.Protected, entry.Reason = aman.FreezeSuperstable, true, ReasonFreezeSuperstable
		if f.CapturedSlot != nil && f.CapturedSlot.Time.Equal(entry.Time) && f.CapturedSlot.Sequence == entry.Sequence {
			continue
		}
		f.CapturedSlot = &aman.Slot{Time: entry.Time, RunwayGroupID: entry.RunwayGroupID, Sequence: entry.Sequence, Revision: committed.Revision, Reason: string(ReasonFreezeSuperstable)}
	}
	return candidate, nil
}

// Move and swap assign a temporary ManualOrder to the entire sequence.
// Check eligibility independently of that temporary placement instruction.
func (f Flight) canUsePhysicalTimeForReorder() bool {
	return f.UsePhysicalTimeForGaps && f.ReleaseRank == nil && f.canFillVacancy()
}

func (f Flight) canRespaceSuperstable() bool {
	return f.FreezeReason == aman.FreezeSuperstable && f.AllowSuperstableRespace && f.canUsePhysicalTimeForReorder()
}

func ApplyManualFreeze(input Input, command ApplyManualFreezeCommand) (Decision, error) {
	if err := command.Validate(input.Revision); err != nil {
		return Decision{}, err
	}
	working := cloneInput(input)
	index, flight, err := activeFlight(working, command.Callsign)
	if err != nil {
		return Decision{}, err
	}
	if flight.State == aman.StateGoAround {
		return Decision{}, invalidTransition("go-around flight cannot be manually frozen")
	}
	if flight.FreezeReason != aman.FreezeNone {
		return Decision{}, invalidTransition("manual freeze requires an unfrozen flight")
	}
	if flight.CurrentSlot == nil {
		return Decision{}, invalidTransition("manual freeze requires a committed current slot")
	}
	at, operational := command.At, flight.OperationalTETA
	working.Flights[index].FreezeReason = aman.FreezeManual
	working.Flights[index].FrozenAt = &at
	working.Flights[index].FrozenOperationalTETA = &operational
	working.Flights[index].CapturedSlot = cloneSlot(flight.CurrentSlot)
	candidate, err := Generate(working)
	if err != nil {
		return Decision{}, err
	}
	return Decision{Input: working, Candidate: candidate, Changed: true}, nil
}

func ReleaseManualFreeze(input Input, command ReleaseManualFreezeCommand) (Decision, error) {
	if err := command.Validate(input.Revision); err != nil {
		return Decision{}, err
	}
	working := cloneInput(input)
	index, flight, err := activeFlight(working, command.Callsign)
	if err != nil {
		return Decision{}, err
	}
	if flight.FreezeReason != aman.FreezeManual {
		return Decision{}, invalidTransition("manual freeze release requires FreezeManual")
	}
	working.Flights[index].FreezeReason = aman.FreezeNone
	working.Flights[index].FrozenAt = nil
	working.Flights[index].FrozenOperationalTETA = nil
	working.Flights[index].CapturedSlot = nil
	candidate, err := Generate(working)
	if err != nil {
		return Decision{}, err
	}
	return Decision{Input: working, Candidate: candidate, Changed: true}, nil
}

func ApplyRate(input Input, command SetRateCommand) (Decision, error) {
	if err := command.Validate(input.Revision); err != nil {
		return Decision{}, err
	}
	return applyRate(input, command, false)
}

// RetryDeferredRate replans an already accepted change while retaining its
// original spacing baseline. A blocked retry leaves the deferred point intact.
func RetryDeferredRate(input Input, group aman.RunwayGroupID, rate RatePoint, holdingBounds map[aman.Callsign]time.Time) (Decision, error) {
	return applyRate(input, SetRateCommand{
		RunwayGroupID: group, ArrivalsPerHour: rate.ArrivalsPerHour,
		EffectiveAt: rate.EffectiveAt, HoldingSlotNotBefore: holdingBounds,
	}, true)
}

func applyRate(input Input, command SetRateCommand, retry bool) (Decision, error) {
	policyIndex := slices.IndexFunc(input.Policies, func(policy Policy) bool {
		return policy.RunwayGroupID == command.RunwayGroupID
	})
	if policyIndex < 0 {
		return Decision{}, notFound("rate runway group was not found")
	}
	working := cloneInput(input)
	rates := working.Policies[policyIndex].Rates
	sort.Slice(rates, func(i, j int) bool { return rates[i].EffectiveAt.Before(rates[j].EffectiveAt) })
	previous := preparedPolicy{rates: slices.Clone(rates)}
	scheduledRate := previous.rateAt(command.EffectiveAt)
	previousRate := scheduledRate
	index := sort.Search(len(rates), func(i int) bool {
		return !rates[i].EffectiveAt.Before(command.EffectiveAt)
	})
	rate := RatePoint{EffectiveAt: command.EffectiveAt, ArrivalsPerHour: command.ArrivalsPerHour}
	if index < len(rates) && rates[index].EffectiveAt.Equal(rate.EffectiveAt) {
		current := rates[index]
		if retry {
			if current.ReplanFromRate == 0 || current.ArrivalsPerHour != rate.ArrivalsPerHour {
				return Decision{Input: working}, nil
			}
		} else if current.ArrivalsPerHour == rate.ArrivalsPerHour {
			return Decision{Input: working}, nil
		}
		// A pending reduction still needs its original spacing baseline.
		// A replacement cut after an increase starts at the published rate.
		if current.ReplanFromRate != 0 && (retry || current.ReplanFromRate > current.ArrivalsPerHour) {
			previousRate = current.ReplanFromRate
			previous.rates[index].ArrivalsPerHour = previousRate
		}
		rates[index] = rate
	} else {
		if retry {
			return Decision{Input: working}, nil
		}
		rates = slices.Insert(rates, index, rate)
	}
	reduction := rate.ArrivalsPerHour < previousRate
	working.Policies[policyIndex].Rates = rates
	working.Policies[policyIndex].retainRankedReleases = reduction
	PreserveTMASlots(&working, "")
	PreserveTMASlots(&working, command.RunwayGroupID)
	var anchor time.Time
	if reduction {
		anchor = lastTMATarget(working.Flights, command.RunwayGroupID)
		rates[index].RetainedSpacing = retainedRatePairs(working.Flights, command.RunwayGroupID, previous, rate, anchor)
	}
	for i := range working.Flights {
		flight := &working.Flights[i]
		if flight.RunwayGroupID != command.RunwayGroupID || flight.CurrentSlot == nil {
			continue
		}
		if !flight.CurrentSlot.Time.After(anchor) {
			// A reduction starts behind the last committed TMA landing,
			// including when an outside arrival is interleaved ahead of it.
			flight.ProtectCurrentSlot = flight.FreezeReason == aman.FreezeNone
			flight.HoldingPriorityExchange = false
			continue
		}
		earliest, movable := command.HoldingSlotNotBefore[flight.Callsign]
		if reduction && command.HoldingSlotNotBefore != nil && flight.ActiveHoldingSince != nil && !movable {
			flight.ProtectCurrentSlot = flight.FreezeReason == aman.FreezeNone
			continue
		}
		future := !flight.CurrentSlot.Time.Before(command.EffectiveAt)
		if !anchor.IsZero() && future {
			// Retime frozen and unfrozen followers together in slot order.
			// Allocating the unfrozen ones later can strand them behind the
			// entire frozen part of a tightly spaced sequence.
			flight.ProtectCurrentSlot = flight.FreezeReason == aman.FreezeNone
			flight.respaceCommitted = true
			if movable && flight.FreezeReason != aman.FreezeManual {
				flight.respaceHoldingTarget = true
				if flight.SlotNotBefore == nil || flight.SlotNotBefore.Before(earliest) {
					flight.SlotNotBefore = &earliest
				}
			}
			continue
		}
		if reduction && movable && flight.FreezeReason != aman.FreezeManual && (future || flight.CurrentSlot.Time.Before(earliest)) {
			flight.respaceHoldingTarget = true
		} else if !future || flight.PreserveTMASlot || !flight.ProtectCurrentSlot || flight.FreezeReason != aman.FreezeNone {
			continue
		}
		// An explicit capacity change overrides routine reservation
		// protection from its effective time, retaining committed order.
		flight.respaceCommitted = reduction
		flight.ProtectCurrentSlot = false
		lower := command.EffectiveAt
		if flight.respaceHoldingTarget {
			lower = earliest
			if flight.CurrentSlot.Time.After(lower) {
				lower = flight.CurrentSlot.Time
			}
		}
		if flight.PromotionNotBefore != nil && flight.PromotionNotBefore.After(lower) {
			lower = *flight.PromotionNotBefore
		}
		if flight.SlotNotBefore == nil || flight.SlotNotBefore.Before(lower) {
			flight.SlotNotBefore = &lower
		}
	}
	policies, groups, err := prepareInput(working)
	if err != nil {
		return Decision{}, err
	}
	policy, flights := policies[command.RunwayGroupID], groups[command.RunwayGroupID]
	previousRates := previous.rates
	previous = policy
	previous.rates = previousRates
	deferReplan := func(err error) (Decision, error) {
		if retry {
			return Decision{Input: input, RateReplanDeferred: err.Error()}, nil
		}
		// Publish only the schedule. Reconciliation retries from the same
		// spacing baseline without committing any partially moved slots.
		retained := cloneInput(input)
		rates[index].ReplanFromRate = previousRate
		rates[index].RetainedSpacing = nil
		retained.Policies[policyIndex].Rates = rates
		if !reduction && (scheduledRate == 0 || rate.ArrivalsPerHour <= scheduledRate || !canDeferRateIncrease(input, retained, err)) {
			return Decision{}, err
		}
		return Decision{Input: retained, Changed: true, RateReplanDeferred: err.Error()}, nil
	}
	if err := respaceProtectedSlots(&working, policy, flights, time.Time{}, func(f Flight, slot *aman.Slot) bool {
		if !slot.Time.After(anchor) || f.committedToApproach() {
			return false
		}
		if reduction && command.HoldingSlotNotBefore != nil && f.ActiveHoldingSince != nil && !f.respaceHoldingTarget {
			return false
		}
		return f.respaceHoldingTarget || (f.respaceCommitted || f.FreezeReason != aman.FreezeNone) && !slot.Time.Before(command.EffectiveAt)
	}); err != nil {
		return deferReplan(err)
	}
	candidate, err := Generate(working)
	if blocked, ok := err.(allocationError); ok && !reduction && blocked.group != command.RunwayGroupID {
		// Generation stops at the first blocked runway. Check this runway
		// independently so another group's failure cannot mask a new one.
		candidate, err = generateRateGroup(working, command.RunwayGroupID)
	}
	if err != nil {
		return deferReplan(err)
	}
	if err := rejectChangedRateSpacing(input, previous, policy, flights, candidate); err != nil {
		return deferReplan(err)
	}
	working.Policies[policyIndex].retainRankedReleases = input.Policies[policyIndex].retainRankedReleases
	for index := range working.Flights {
		working.Flights[index].ProtectCurrentSlot = input.Flights[index].ProtectCurrentSlot
		working.Flights[index].SlotNotBefore = input.Flights[index].SlotNotBefore
		working.Flights[index].PreserveTMASlot = input.Flights[index].PreserveTMASlot
		working.Flights[index].HoldingPriorityExchange = input.Flights[index].HoldingPriorityExchange
		working.Flights[index].respaceCommitted = input.Flights[index].respaceCommitted
		working.Flights[index].respaceHoldingTarget = input.Flights[index].respaceHoldingTarget
	}
	for _, entry := range candidate.Entries {
		index := flightIndex(working.Flights, entry.Callsign)
		if captured, original := working.Flights[index].CapturedSlot, input.Flights[index].CapturedSlot; captured != nil && (original == nil || !captured.Time.Equal(original.Time)) {
			captured.Sequence = entry.Sequence
		}
	}
	return Decision{Input: working, Candidate: candidate, Changed: true}, nil
}

func generateRateGroup(input Input, group aman.RunwayGroupID) (Result, error) {
	input.Flights = slices.DeleteFunc(slices.Clone(input.Flights), func(f Flight) bool {
		return f.RunwayGroupID != group
	})
	return Generate(input)
}

// A higher rate can be saved without moving aircraft only if the same
// allocation already fails and no committed pair acquires a worse conflict.
func canDeferRateIncrease(input, retained Input, err error) bool {
	blocked, ok := err.(allocationError)
	if !ok {
		return false
	}
	if _, original := generateRateGroup(input, blocked.group); original != blocked {
		return false
	}
	allowed, err := CommittedSpacingAllowance(input)
	if err != nil {
		return false
	}
	warnings, err := CommittedSpacingWarnings(retained)
	return err == nil && allowed.Allows(Result{Warnings: warnings})
}

func rejectChangedRateSpacing(input Input, previous, policy preparedPolicy, flights []preparedFlight, result Result) error {
	for _, warning := range result.Warnings {
		if warning.RunwayGroupID != policy.RunwayGroupID || warning.Severity != SeverityConflict {
			continue
		}
		if warning.Spacing == nil || warning.RelatedCallsign == nil {
			return invalidTransition(fmt.Sprintf("Protected slot for %s prevents the requested rate on runway group %s (%s)",
				warning.Callsign, policy.RunwayGroupID, warning.Code))
		}
		leadID, trailID := *warning.RelatedCallsign, warning.Callsign
		lead := flights[slices.IndexFunc(flights, func(f preparedFlight) bool { return f.Callsign == leadID })]
		trail := flights[slices.IndexFunc(flights, func(f preparedFlight) bool { return f.Callsign == trailID })]
		spacing := *warning.Spacing
		originalLead := input.Flights[flightIndex(input.Flights, leadID)]
		originalTrail := input.Flights[flightIndex(input.Flights, trailID)]
		leadSlot, trailSlot := retainedTarget(originalLead, spacing.LeadingAt), retainedTarget(originalTrail, spacing.TrailingAt)
		if leadSlot != nil && trailSlot != nil {
			requiredBefore := requiredSpacing(previous, lead, trail, spacing.TrailingAt)
			if !spacing.worsens(requiredBefore) {
				continue
			}
			// A lower rate can widen the required gap between two targets
			// already committed together. Keep those assignments and enforce
			// the new spacing on all new or moved placements.
			if spacing.Actual > 0 && leadSlot.RunwayGroupID == policy.RunwayGroupID && trailSlot.RunwayGroupID == policy.RunwayGroupID &&
				trailSlot.Sequence-leadSlot.Sequence == 1 && policy.rateAt(spacing.TrailingAt) < previous.rateAt(spacing.TrailingAt) &&
				spacing.Wake <= max(requiredBefore.wake, spacing.Actual) {
				continue
			}
		}
		return invalidTransition(fmt.Sprintf("Protected slots for %s and %s prevent the requested rate on runway group %s (%s)",
			leadID, trailID, policy.RunwayGroupID, warning.Code))
	}
	return nil
}

func retainedTarget(flight Flight, at time.Time) *aman.Slot {
	if slot := flight.CurrentSlot; slot != nil && slot.Time.Equal(at) {
		return slot
	}
	if slot := protectedReservation(flight); slot != nil && slot.Time.Equal(at) {
		return slot
	}
	return nil
}

// PreserveTMASlots pins committed TMA targets in the selected rate-change
// group. An empty group pins only unfrozen non-holding TMA arrivals so routine
// sequencing can still reconcile confirmed holds and their release order.
func PreserveTMASlots(input *Input, group aman.RunwayGroupID) {
	for i := range input.Flights {
		flight := &input.Flights[i]
		if flight.ActiveHoldingSince != nil && flight.FreezeReason == aman.FreezeTMA {
			flight.FreezeReason, flight.FrozenAt, flight.FrozenOperationalTETA, flight.CapturedSlot = aman.FreezeNone, nil, nil, nil
			flight.ProtectCurrentSlot = flight.CurrentSlot != nil
		}
		if (group == "" && flight.FreezeReason == aman.FreezeNone || group != "" && flight.RunwayGroupID == group) &&
			flight.committedToApproach() && flight.CurrentSlot != nil {
			flight.PreserveTMASlot = true
			flight.ProtectCurrentSlot = flight.FreezeReason == aman.FreezeNone
			flight.HoldingPriorityExchange = false
			if flight.FreezeReason != aman.FreezeNone && (flight.CapturedSlot == nil || !flight.CapturedSlot.Time.Equal(flight.CurrentSlot.Time)) {
				captured := *flight.CurrentSlot
				if flight.CapturedSlot != nil {
					captured.Reason = flight.CapturedSlot.Reason
				}
				flight.CapturedSlot = &captured
			}
		}
	}
}

func (f Flight) committedToApproach() bool {
	// A hold can lie inside the volume (ERNOV). Its landing target is
	// still adjustable until the aircraft leaves the hold for approach.
	if f.ActiveHoldingSince != nil {
		return false
	}
	if f.TMAContainment.Valid() {
		return f.TMAContainment == aman.TMAInside
	}
	return f.FreezeReason == aman.FreezeTMA
}

// A mixed pair in the committed prefix can span two successive rate cuts.
// Carry forward only its own previous allowance, never the fastest rate
// across the entire prefix or a different pair that later occupies it.
func retainedRatePairs(flights []Flight, group aman.RunwayGroupID, previous preparedPolicy, rate RatePoint, anchor time.Time) []aman.RetainedRateSpacing {
	if anchor.Before(rate.EffectiveAt) {
		return nil
	}
	byPosition := make(map[int]*Flight)
	for i := range flights {
		f := &flights[i]
		if f.RunwayGroupID == group && f.CurrentSlot != nil && !f.CurrentSlot.Time.After(anchor) && f.State != aman.StateLanded && f.State != aman.StateRemoved {
			byPosition[f.CurrentSlot.Sequence] = f
		}
	}
	var pairs []aman.RetainedRateSpacing
	for position, trail := range byPosition {
		lead := byPosition[position-1]
		if lead == nil || lead.committedToApproach() && trail.committedToApproach() || lead.ExitedTMA || trail.ExitedTMA {
			continue
		}
		a, b := lead.CurrentSlot.Time, trail.CurrentSlot.Time
		if b.Before(rate.EffectiveAt) || !b.After(a) {
			continue
		}
		prior := previous.ratePointAt(b)
		former := retainedPairRate(prior, lead.Callsign, trail.Callsign, a, b)
		if former > rate.ArrivalsPerHour {
			pairs = append(pairs, aman.RetainedRateSpacing{Leader: lead.Callsign, Follower: trail.Callsign, LeadingAt: a, TrailingAt: b, ArrivalsPerHour: former})
		}
	}
	slices.SortFunc(pairs, func(a, b aman.RetainedRateSpacing) int { return a.TrailingAt.Compare(b.TrailingAt) })
	return pairs
}

func lastTMATarget(flights []Flight, group aman.RunwayGroupID) time.Time {
	var last time.Time
	for i := range flights {
		f := &flights[i]
		if f.RunwayGroupID == group && f.CurrentSlot != nil && f.committedToApproach() &&
			f.State != aman.StateLanded && f.State != aman.StateRemoved && f.CurrentSlot.Time.After(last) {
			last = f.CurrentSlot.Time
		}
	}
	return last
}

// RepairProtectedSpacing retimes eligible automatic targets outside the TMA
// and frozen targets that exited the TMA. The caller validates the result.
func RepairProtectedSpacing(input Input, warnings []Warning, now time.Time, automatic map[aman.Callsign]bool) (Input, map[aman.Callsign]*aman.Slot) {
	conflicted := make(map[aman.Callsign]bool)
	for _, warning := range warnings {
		if warning.Severity == SeverityConflict && warning.RelatedCallsign != nil &&
			(warning.Code == WarningProtectedSpacing || warning.Code == WarningProtectedSameSTAR) {
			conflicted[warning.Callsign] = true
			conflicted[*warning.RelatedCallsign] = true
		}
	}
	canMove := func(f Flight, _ *aman.Slot) bool {
		return conflicted[f.Callsign] && !f.committedToApproach() &&
			(f.ExitedTMA && f.FreezeReason != aman.FreezeNone || automatic[f.Callsign] && f.FreezeReason != aman.FreezeManual)
	}
	groupsToRepair := make(map[aman.RunwayGroupID]bool)
	for _, f := range input.Flights {
		if slot := protectedReservation(f); slot != nil && canMove(f, slot) {
			groupsToRepair[f.RunwayGroupID] = true
		}
	}
	if len(groupsToRepair) == 0 {
		return input, nil
	}
	working := cloneInput(input)
	policies, groups, err := prepareInput(working)
	if err != nil {
		return input, nil
	}
	for _, policy := range working.Policies {
		group := policy.RunwayGroupID
		if !groupsToRepair[group] {
			continue
		}
		if err := respaceProtectedSlots(&working, policies[group], groups[group], now, canMove); err != nil {
			return input, nil
		}
	}
	repairs := make(map[aman.Callsign]*aman.Slot)
	for i, f := range working.Flights {
		slot, original := protectedReservation(f), protectedReservation(input.Flights[i])
		if slot != nil && original != nil && !slot.Time.Equal(original.Time) {
			repairs[f.Callsign] = slot
		}
	}
	return working, repairs
}

func respaceProtectedSlots(input *Input, policy preparedPolicy, flights []preparedFlight, now time.Time, canMove func(Flight, *aman.Slot) bool) error {
	var fixed, movable []allocatedEntry
	for _, flight := range flights {
		slot := protectedReservation(flight.Flight)
		if slot == nil || flight.State == aman.StateLanded || flight.State == aman.StateRemoved {
			continue
		}
		entry := allocatedEntry{flight: flight, time: slot.Time, reason: protectedReason(flight)}
		if !canMove(flight.Flight, slot) {
			fixed = append(fixed, entry)
		} else {
			movable = append(movable, entry)
		}
	}
	sortEntries(fixed)
	sortEntries(movable)
	var previous time.Time
	for _, entry := range movable {
		position := sort.Search(len(fixed), func(i int) bool { return !fixed[i].time.Before(entry.time) })
		_, closed, _ := policy.blockingClosure(entry.time)
		if !entry.time.After(previous) || closed ||
			entry.flight.respaceHoldingTarget && entry.flight.SlotNotBefore != nil && entry.time.Before(*entry.flight.SlotNotBefore) ||
			position > 0 && !adjacentValid(policy, fixed[position-1], entry) ||
			position < len(fixed) && !adjacentValid(policy, entry, fixed[position]) {
			moving := entry.flight
			moving.respaceCommitted = true
			earliest := entry.time
			if earliest.Before(now) {
				earliest = now
			}
			if !earliest.After(previous) {
				earliest = previous.Add(time.Nanosecond)
			}
			if moving.SlotNotBefore != nil && earliest.Before(*moving.SlotNotBefore) {
				earliest = *moving.SlotNotBefore
			}
			moving.OperationalTETA, moving.SlotNotBefore = earliest, &earliest
			at, err := findCandidate(policy, fixed, moving)
			if err != nil && !now.IsZero() && moving.stableOrder != nil {
				// Allow an automatic target to move across old Stable reservations.
				// Controller and STAR order still apply.
				moving.stableOrder = nil
				at, err = findCandidate(policy, fixed, moving)
			}
			if err != nil {
				return invalidTransition(err.Error())
			}
			entry.time = at
			target := &input.Flights[flightIndex(input.Flights, entry.flight.Callsign)]
			protectedReservation(*target).Time = entry.time
		}
		previous = entry.time
		fixed = append(fixed, entry)
		sortEntries(fixed)
	}
	return nil
}

func ApplyGoAround(input Input, policy GoAroundPolicy, command ApplyGoAroundCommand) (Decision, error) {
	if err := policy.Validate(); err != nil {
		return Decision{}, err
	}
	if err := command.Validate(input.Revision); err != nil {
		return Decision{}, err
	}
	working := cloneInput(input)
	targetIndex, target, err := activeFlight(working, command.Callsign)
	if err != nil {
		return Decision{}, err
	}
	if target.State != aman.StateGoAround {
		return Decision{}, invalidTransition("go-around sequence policy requires StateGoAround")
	}
	if target.CurrentSlot == nil {
		return Decision{}, invalidTransition("go-around sequence policy requires a current slot")
	}
	ForgetManualPosition(&working, target.Callsign)
	policies, prepared, err := prepareInput(working)
	if err != nil {
		return Decision{}, err
	}

	groupPolicy := policies[target.RunwayGroupID]
	groupFlights := prepared[target.RunwayGroupID]
	var moving preparedFlight
	entries := make([]allocatedEntry, 0, len(groupFlights))
	for _, flight := range groupFlights {
		if flight.Callsign == target.Callsign {
			moving = flight
			continue
		}
		if flight.State == aman.StateLanded || flight.State == aman.StateRemoved {
			continue
		}
		if flight.CurrentSlot == nil {
			return Decision{}, invalidTransition(fmt.Sprintf("go-around cascade requires current slot for flight %q", flight.Callsign))
		}
		slot := flight.CurrentSlot
		if flight.FreezeReason != aman.FreezeNone {
			if flight.CapturedSlot == nil {
				return Decision{}, invalidTransition(fmt.Sprintf("frozen flight %q has no captured slot", flight.Callsign))
			}
			slot = flight.CapturedSlot
		}
		entries = append(entries, allocatedEntry{flight: flight, time: slot.Time, reason: protectedReason(flight)})
	}
	moving.FreezeReason = aman.FreezeNone
	moving.CapturedSlot = nil
	moving.FrozenAt = nil
	moving.FrozenOperationalTETA = nil
	moving.ManualOrder = nil
	sortEntries(entries)

	earliest := command.DetectedAt.Add(policy.Delay)
	var allocated []allocatedEntry
	var cascaded map[aman.Callsign]struct{}
	for attempts := 0; attempts <= len(entries)+1; attempts++ {
		candidate, ok := nextGridAtOrAfter(groupPolicy, earliest)
		if !ok {
			return Decision{}, invalidTransition("go-around has no rate slot at or after its target")
		}
		allocated, cascaded, earliest, err = cascadeGoAround(groupPolicy, entries, moving, candidate, policy.MaxCascade)
		if err != nil {
			return Decision{}, err
		}
		if allocated != nil {
			break
		}
	}
	if allocated == nil {
		return Decision{}, invalidTransition("go-around could not pass a protected manual slot")
	}

	working.Flights[targetIndex].FreezeReason = aman.FreezeNone
	working.Flights[targetIndex].FrozenAt = nil
	working.Flights[targetIndex].FrozenOperationalTETA = nil
	working.Flights[targetIndex].CapturedSlot = nil
	working.Flights[targetIndex].ManualOrder = nil

	result, err := resultWithGoAroundGroup(working, target.RunwayGroupID, allocated, target.Callsign)
	if err != nil {
		return Decision{}, err
	}
	for _, entry := range result.Entries {
		if entry.RunwayGroupID != target.RunwayGroupID {
			continue
		}
		index := flightIndex(working.Flights, entry.Callsign)
		// Only the re-entry and existing explicit orders need a new rank.
		// Ranking other arrivals can trap a delayed flight ahead of a
		// newly stable slot and prevent allocation for the whole runway.
		if entry.Callsign != target.Callsign && working.Flights[index].ManualOrder == nil {
			continue
		}
		working.Flights[index].ManualOrder = intPointer(entry.Sequence)
	}
	for _, entry := range result.Entries {
		if _, moved := cascaded[entry.Callsign]; !moved {
			continue
		}
		index := flightIndex(working.Flights, entry.Callsign)
		if working.Flights[index].FreezeReason == aman.FreezeSuperstable || working.Flights[index].FreezeReason == aman.FreezeTMA {
			working.Flights[index].CapturedSlot = &aman.Slot{Time: entry.Time, RunwayGroupID: entry.RunwayGroupID, Sequence: entry.Sequence, Revision: input.Revision, Reason: string(entry.Reason)}
		}
	}
	return Decision{Input: working, Candidate: result, Changed: true}, nil
}

func cascadeGoAround(policy preparedPolicy, current []allocatedEntry, moving preparedFlight, candidate time.Time, limit int) ([]allocatedEntry, map[aman.Callsign]struct{}, time.Time, error) {
	index := sort.Search(len(current), func(i int) bool { return !current[i].time.Before(candidate) })
	if index > 0 {
		leading := current[index-1]
		required := requiredGap(policy, leading.flight, moving, candidate)
		if candidate.Sub(leading.time) < required {
			return nil, nil, leading.time.Add(required), nil
		}
	}
	result := append([]allocatedEntry(nil), current[:index]...)
	last := allocatedEntry{flight: moving, time: candidate, reason: ReasonGoAround}
	result = append(result, last)
	cascaded := map[aman.Callsign]struct{}{}
	for position := index; position < len(current); position++ {
		next := current[position]
		if adjacentValid(policy, last, next) {
			result = append(result, current[position:]...)
			return result, cascaded, time.Time{}, nil
		}
		if next.flight.FreezeReason == aman.FreezeManual {
			required := requiredGap(policy, next.flight, moving, next.time)
			return nil, nil, next.time.Add(required), nil
		}
		if len(cascaded) >= limit {
			return nil, nil, time.Time{}, invalidTransition("go-around cascade bound exceeded")
		}
		nextTime, ok := nextGridAtOrAfter(policy, last.time.Add(requiredGap(policy, last.flight, next.flight, last.time)))
		if !ok {
			return nil, nil, time.Time{}, invalidTransition("go-around cascade has no following rate slot")
		}
		for !adjacentValid(policy, last, allocatedEntry{flight: next.flight, time: nextTime}) {
			nextTime, ok = nextGridAtOrAfter(policy, nextTime.Add(time.Nanosecond))
			if !ok {
				return nil, nil, time.Time{}, invalidTransition("go-around cascade has no WTC-valid following slot")
			}
		}
		next.time = nextTime
		next.reason = ReasonGoAroundCascade
		result = append(result, next)
		last = next
		cascaded[next.flight.Callsign] = struct{}{}
	}
	return result, cascaded, time.Time{}, nil
}

func resultWithGoAroundGroup(input Input, group aman.RunwayGroupID, allocated []allocatedEntry, target aman.Callsign) (Result, error) {
	result := Result{Entries: []CandidateEntry{}, Movements: []SlotMovement{}, Warnings: []Warning{}}
	for index, entry := range allocated {
		candidate := CandidateEntry{Callsign: entry.flight.Callsign, RunwayGroupID: group, Sequence: index + 1, Time: entry.time, OperationalTETA: entry.flight.OperationalTETA, WakeCategory: entry.flight.category, FreezeReason: entry.flight.FreezeReason, Protected: entry.flight.FreezeReason != aman.FreezeNone, Reason: entry.reason}
		if entry.flight.Callsign == target {
			candidate.FreezeReason, candidate.Protected, candidate.Reason = aman.FreezeNone, false, ReasonGoAround
		}
		result.Entries = append(result.Entries, candidate)
		if movement := movementFor(entry.flight, candidate); movement != nil {
			result.Movements = append(result.Movements, *movement)
		}
		if !entry.flight.known {
			result.Warnings = append(result.Warnings, Warning{Severity: SeverityDegraded, Code: WarningUnknownWakeCategory, RunwayGroupID: group, Callsign: entry.flight.Callsign})
		}
	}
	for _, policy := range input.Policies {
		if policy.RunwayGroupID == group {
			continue
		}
		flights := make([]Flight, 0)
		for _, flight := range input.Flights {
			if flight.RunwayGroupID == policy.RunwayGroupID {
				flights = append(flights, flight)
			}
		}
		other, err := Generate(Input{Revision: input.Revision, Policies: []Policy{policy}, STARFamilyPolicies: input.STARFamilyPolicies, Flights: flights})
		if err != nil {
			return Result{}, err
		}
		result.Entries = append(result.Entries, other.Entries...)
		result.Movements = append(result.Movements, other.Movements...)
		result.Warnings = append(result.Warnings, other.Warnings...)
	}
	sort.Slice(result.Entries, func(i, j int) bool {
		if result.Entries[i].RunwayGroupID != result.Entries[j].RunwayGroupID {
			return result.Entries[i].RunwayGroupID < result.Entries[j].RunwayGroupID
		}
		return result.Entries[i].Sequence < result.Entries[j].Sequence
	})
	sort.Slice(result.Movements, func(i, j int) bool {
		if result.Movements[i].RunwayGroupID != result.Movements[j].RunwayGroupID {
			return result.Movements[i].RunwayGroupID < result.Movements[j].RunwayGroupID
		}
		return result.Movements[i].Callsign < result.Movements[j].Callsign
	})
	sortWarnings(result.Warnings)
	return result, nil
}

func cloneInput(input Input) Input {
	copy := Input{
		Revision: input.Revision, Policies: make([]Policy, len(input.Policies)),
		STARFamilyPolicies: slices.Clone(input.STARFamilyPolicies), Flights: make([]Flight, len(input.Flights)),
	}
	for index, policy := range input.Policies {
		copy.Policies[index] = policy
		copy.Policies[index].Rates = slices.Clone(policy.Rates)
		copy.Policies[index].Gaps = slices.Clone(policy.Gaps)
		copy.Policies[index].Closures = slices.Clone(policy.Closures)
		copy.Policies[index].SeparationRules = slices.Clone(policy.SeparationRules)
	}
	for index, flight := range input.Flights {
		copy.Flights[index] = flight
		copy.Flights[index].Operations = slices.Clone(flight.Operations)
		copy.Flights[index].DemandArrivalAt = cloneTime(flight.DemandArrivalAt)
		copy.Flights[index].InitialBaselineTETA = cloneTime(flight.InitialBaselineTETA)
		copy.Flights[index].PromotionNotBefore = cloneTime(flight.PromotionNotBefore)
		if flight.STARProgress != nil {
			progress := *flight.STARProgress
			progress.ETA = cloneTime(progress.ETA)
			progress.RemainingFixes = slices.Clone(progress.RemainingFixes)
			copy.Flights[index].STARProgress = &progress
		}
		copy.Flights[index].SlotNotBefore = cloneTime(flight.SlotNotBefore)
		copy.Flights[index].ReleaseRank = cloneInt(flight.ReleaseRank)
		copy.Flights[index].HoldingStackRank = cloneInt(flight.HoldingStackRank)
		copy.Flights[index].HoldingReleaseAt = cloneTime(flight.HoldingReleaseAt)
		copy.Flights[index].HoldingStartedAt = cloneTime(flight.HoldingStartedAt)
		copy.Flights[index].ManualOrder = cloneInt(flight.ManualOrder)
		if flight.ManualPosition != nil {
			position := *flight.ManualPosition
			position.HoldingPeers = slices.Clone(position.HoldingPeers)
			copy.Flights[index].ManualPosition = &position
		}
		copy.Flights[index].FrozenAt = cloneTime(flight.FrozenAt)
		copy.Flights[index].FrozenOperationalTETA = cloneTime(flight.FrozenOperationalTETA)
		copy.Flights[index].CapturedSlot = cloneSlot(flight.CapturedSlot)
		copy.Flights[index].CurrentSlot = cloneSlot(flight.CurrentSlot)
	}
	return copy
}

func activeFlight(input Input, id aman.Callsign) (int, Flight, error) {
	index := flightIndex(input.Flights, id)
	if index < 0 {
		return -1, Flight{}, notFound(fmt.Sprintf("flight %q was not found", id))
	}
	flight := input.Flights[index]
	if flight.State == aman.StateLanded || flight.State == aman.StateRemoved {
		return -1, Flight{}, invalidTransition(fmt.Sprintf("flight %q is not active", id))
	}
	return index, flight, nil
}

func groupOrder(result Result, group aman.RunwayGroupID) []aman.Callsign {
	values := []aman.Callsign{}
	for _, entry := range result.Entries {
		if entry.RunwayGroupID == group {
			values = append(values, entry.Callsign)
		}
	}
	return values
}

func protectedReason(flight preparedFlight) CandidateReason {
	if flight.FreezeReason == aman.FreezeSuperstable {
		return ReasonFreezeSuperstable
	}
	if flight.FreezeReason == aman.FreezeTMA {
		return ReasonFreezeTMA
	}
	if flight.ProtectCurrentSlot {
		return ReasonStable
	}
	if flight.FreezeReason == aman.FreezeManual {
		return ReasonFreezeManual
	}
	return ReasonRateWTC
}

func flightIndex(flights []Flight, id aman.Callsign) int {
	return slices.IndexFunc(flights, func(flight Flight) bool { return flight.Callsign == id })
}

func cloneSlot(value *aman.Slot) *aman.Slot {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneInt(value *int) *int {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func intPointer(value int) *int { return &value }

func inputsEqualOrder(a, b Input) bool {
	if len(a.Flights) != len(b.Flights) {
		return false
	}
	for index := range a.Flights {
		leftPosition, rightPosition := a.Flights[index].ManualPosition, b.Flights[index].ManualPosition
		if leftPosition == nil || rightPosition == nil {
			if leftPosition != nil || rightPosition != nil {
				return false
			}
		} else if leftPosition.Inserted != rightPosition.Inserted || leftPosition.AfterCallsign != rightPosition.AfterCallsign || leftPosition.BeforeCallsign != rightPosition.BeforeCallsign ||
			!slices.Equal(leftPosition.HoldingPeers, rightPosition.HoldingPeers) {
			return false
		}
		left, right := a.Flights[index].ManualOrder, b.Flights[index].ManualOrder
		if left == nil || right == nil {
			if left != nil || right != nil {
				return false
			}
			continue
		}
		if *left != *right {
			return false
		}
	}
	return true
}
