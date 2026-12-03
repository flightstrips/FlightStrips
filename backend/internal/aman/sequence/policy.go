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
	Input     Input
	Candidate Result
	Changed   bool
}

func ApplyMove(input Input, command MoveFlightCommand) (Decision, error) {
	if err := command.Validate(input.Revision); err != nil {
		return Decision{}, err
	}
	working := cloneInput(input)
	targetIndex, target, err := activeFlight(working, command.Callsign)
	if err != nil {
		return Decision{}, err
	}
	anchorID := command.BeforeCallsign
	if anchorID == nil {
		anchorID = command.AfterCallsign
	}
	_, anchor, err := activeFlight(working, *anchorID)
	if err != nil {
		return Decision{}, err
	}
	if target.RunwayGroupID != command.RunwayGroupID || anchor.RunwayGroupID != command.RunwayGroupID {
		return Decision{}, invalidArgument("move flight and anchor must belong to the requested runway group")
	}
	if target.FreezeReason != aman.FreezeNone {
		return Decision{}, invalidTransition("move requires the flight freeze to be released first")
	}
	current, err := Generate(working)
	if err != nil {
		return Decision{}, err
	}
	if current.HasConflicts() {
		return Decision{}, invalidTransition("move cannot start from a conflicting protected sequence")
	}
	order := groupOrder(current, command.RunwayGroupID)
	from, anchorAt := slices.Index(order, command.Callsign), slices.Index(order, *anchorID)
	if from < 0 || anchorAt < 0 {
		return Decision{}, notFound("move flight or anchor has no active slot")
	}
	order = slices.Delete(order, from, from+1)
	anchorAt = slices.Index(order, *anchorID)
	insertAt := anchorAt
	if command.AfterCallsign != nil {
		insertAt++
	}
	order = slices.Insert(order, insertAt, command.Callsign)
	firstAffected := min(from, insertAt)

	for position, id := range order {
		index := flightIndex(working.Flights, id)
		value := position + 1
		working.Flights[index].ManualOrder = &value
		working.Flights[index].ManualPosition = nil
		// Controller reordering may shift the following Stable and holding
		// reservations. Explicit freezes remain barriers to the move.
		if position >= firstAffected && working.Flights[index].FreezeReason == aman.FreezeNone {
			working.Flights[index].ProtectCurrentSlot = false
		}
	}
	working.Flights[targetIndex].ManualOrder = intPointer(slices.Index(order, command.Callsign) + 1)

	candidate, err := Generate(working)
	if err != nil {
		return Decision{}, invalidTransition("move cannot satisfy rate and WTC policy: " + err.Error())
	}
	if candidate.HasConflicts() {
		return Decision{}, invalidTransition("move would conflict with a protected slot")
	}
	wantOrder := groupOrder(candidate, command.RunwayGroupID)
	targetAt, finalAnchorAt := slices.Index(wantOrder, command.Callsign), slices.Index(wantOrder, *anchorID)
	validAnchor := command.BeforeCallsign != nil && targetAt+1 == finalAnchorAt || command.AfterCallsign != nil && finalAnchorAt+1 == targetAt
	if !validAnchor {
		return Decision{}, invalidTransition("move cannot satisfy the requested anchor under rate and WTC policy")
	}
	for index := range working.Flights {
		working.Flights[index].ProtectCurrentSlot = input.Flights[index].ProtectCurrentSlot
	}
	retainManualPositions(&working, input, wantOrder, command.Callsign)
	return Decision{Input: working, Candidate: candidate, Changed: !inputsEqualOrder(input, working) || len(candidate.Movements) > 0}, nil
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
	working := cloneInput(input)
	policyIndex := -1
	for index := range working.Policies {
		if working.Policies[index].RunwayGroupID == command.RunwayGroupID {
			policyIndex = index
			break
		}
	}
	if policyIndex < 0 {
		return Decision{}, notFound("rate runway group was not found")
	}
	rates := working.Policies[policyIndex].Rates
	replaced := false
	for index := range rates {
		if rates[index].EffectiveAt.Equal(command.EffectiveAt) {
			if rates[index].ArrivalsPerHour == command.ArrivalsPerHour {
				return Decision{Input: working}, nil
			}
			rates[index].ArrivalsPerHour = command.ArrivalsPerHour
			replaced = true
			break
		}
	}
	if !replaced {
		rates = append(rates, RatePoint{EffectiveAt: command.EffectiveAt, ArrivalsPerHour: command.ArrivalsPerHour})
	}
	sort.Slice(rates, func(i, j int) bool { return rates[i].EffectiveAt.Before(rates[j].EffectiveAt) })
	working.Policies[policyIndex].Rates = rates
	PreserveTMASlots(&working, "")
	PreserveTMASlots(&working, command.RunwayGroupID)
	for index := range working.Flights {
		flight := &working.Flights[index]
		if flight.RunwayGroupID != command.RunwayGroupID || flight.PreserveTMASlot || !flight.ProtectCurrentSlot || flight.FreezeReason != aman.FreezeNone ||
			flight.CurrentSlot == nil || flight.CurrentSlot.Time.Before(command.EffectiveAt) {
			continue
		}
		// An explicit capacity change overrides routine reservation
		// protection from its effective time, retaining committed order.
		flight.ProtectCurrentSlot = false
		lower := command.EffectiveAt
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
	if err := respaceFrozenSlots(&working, policy, flights, time.Time{}, func(f Flight, slot *aman.Slot) bool {
		return !f.inTerminalArea() && !slot.Time.Before(command.EffectiveAt)
	}); err != nil {
		return Decision{}, err
	}
	candidate, err := Generate(working)
	if err != nil {
		return Decision{}, err
	}
	if err := rejectChangedRateSpacing(input, input.Policies[policyIndex].Rates, policy, flights, candidate); err != nil {
		return Decision{}, err
	}
	for index := range working.Flights {
		working.Flights[index].ProtectCurrentSlot = input.Flights[index].ProtectCurrentSlot
		working.Flights[index].SlotNotBefore = input.Flights[index].SlotNotBefore
		working.Flights[index].PreserveTMASlot = input.Flights[index].PreserveTMASlot
		working.Flights[index].HoldingPriorityExchange = input.Flights[index].HoldingPriorityExchange
	}
	for _, entry := range candidate.Entries {
		index := flightIndex(working.Flights, entry.Callsign)
		if captured, original := working.Flights[index].CapturedSlot, input.Flights[index].CapturedSlot; captured != nil && (original == nil || !captured.Time.Equal(original.Time)) {
			captured.Sequence = entry.Sequence
		}
	}
	return Decision{Input: working, Candidate: candidate, Changed: true}, nil
}

func rejectChangedRateSpacing(input Input, previousRates []RatePoint, policy preparedPolicy, flights []preparedFlight, result Result) error {
	previous := policy
	previous.rates = slices.Clone(previousRates)
	sort.Slice(previous.rates, func(i, j int) bool { return previous.rates[i].EffectiveAt.Before(previous.rates[j].EffectiveAt) })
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
		if retainedTargetTime(originalLead, spacing.LeadingAt) && retainedTargetTime(originalTrail, spacing.TrailingAt) &&
			!spacing.worsens(requiredSpacing(previous, lead, trail, spacing.TrailingAt)) {
			continue
		}
		return invalidTransition(fmt.Sprintf("Protected slots for %s and %s prevent the requested rate on runway group %s (%s)",
			leadID, trailID, policy.RunwayGroupID, warning.Code))
	}
	return nil
}

func retainedTargetTime(flight Flight, at time.Time) bool {
	slot := protectedReservation(flight)
	if slot == nil {
		slot = flight.CurrentSlot
	}
	return slot != nil && slot.Time.Equal(at)
}

// PreserveTMASlots pins committed TMA targets in the selected rate-change
// group. An empty group pins only unfrozen non-holding TMA arrivals so routine
// sequencing can still reconcile confirmed holds and their release order.
func PreserveTMASlots(input *Input, group aman.RunwayGroupID) {
	for i := range input.Flights {
		flight := &input.Flights[i]
		if (group == "" && flight.FreezeReason == aman.FreezeNone && flight.ActiveHoldingSince == nil || group != "" && flight.RunwayGroupID == group) &&
			flight.inTerminalArea() && flight.CurrentSlot != nil {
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

func (f Flight) inTerminalArea() bool {
	if f.TMAContainment.Valid() {
		return f.TMAContainment == aman.TMAInside
	}
	return f.FreezeReason == aman.FreezeTMA
}

// RepairExitedTMASlots retries only spacing conflicts involving an exited,
// still-frozen target. The caller must validate the regenerated sequence
// before committing any of the new captures.
func RepairExitedTMASlots(input Input, warnings []Warning, now time.Time) (Input, map[aman.Callsign]*aman.Slot) {
	conflicted := make(map[aman.Callsign]bool)
	for _, warning := range warnings {
		if warning.Severity == SeverityConflict && warning.RelatedCallsign != nil &&
			(warning.Code == WarningProtectedSpacing || warning.Code == WarningProtectedSameSTAR) {
			conflicted[warning.Callsign] = true
			conflicted[*warning.RelatedCallsign] = true
		}
	}
	canMove := func(f Flight, _ *aman.Slot) bool {
		return f.ExitedTMA && !f.inTerminalArea() && conflicted[f.Callsign]
	}
	groupsToRepair := make(map[aman.RunwayGroupID]bool)
	for _, f := range input.Flights {
		if f.FreezeReason != aman.FreezeNone && f.CapturedSlot != nil && canMove(f, f.CapturedSlot) {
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
		if err := respaceFrozenSlots(&working, policies[group], groups[group], now, canMove); err != nil {
			return input, nil
		}
	}
	repairs := make(map[aman.Callsign]*aman.Slot)
	for i, f := range working.Flights {
		original := input.Flights[i].CapturedSlot
		if f.CapturedSlot != nil && original != nil && !f.CapturedSlot.Time.Equal(original.Time) {
			repairs[f.Callsign] = f.CapturedSlot
		}
	}
	return working, repairs
}

func respaceFrozenSlots(input *Input, policy preparedPolicy, flights []preparedFlight, now time.Time, canMove func(Flight, *aman.Slot) bool) error {
	var fixed, movable []allocatedEntry
	for _, flight := range flights {
		slot := protectedReservation(flight.Flight)
		if slot == nil || flight.State == aman.StateLanded || flight.State == aman.StateRemoved {
			continue
		}
		entry := allocatedEntry{flight: flight, time: slot.Time, reason: protectedReason(flight)}
		if flight.FreezeReason == aman.FreezeNone || !canMove(flight.Flight, slot) {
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
			position > 0 && !adjacentValid(policy, fixed[position-1], entry) ||
			position < len(fixed) && !adjacentValid(policy, entry, fixed[position]) {
			moving := entry.flight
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
				// A retained TMA target takes priority over an exited arrival's
				// automatic Stable order. Controller and STAR order still apply.
				moving.stableOrder = nil
				at, err = findCandidate(policy, fixed, moving)
			}
			if err != nil {
				return invalidTransition(err.Error())
			}
			entry.time = at
			input.Flights[flightIndex(input.Flights, entry.flight.Callsign)].CapturedSlot.Time = entry.time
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
		flight := working.Flights[index]
		// Stable and holding reservations retain the cascade through their
		// committed slots. A synthetic manual order would unnecessarily disable
		// later vacancy promotions. Keep existing controller orders explicit.
		if entry.Callsign != target.Callsign && flight.ManualOrder == nil && (flight.State == aman.StateStable || flight.HoldingSlotProtected) {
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
		} else if *leftPosition != *rightPosition {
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
