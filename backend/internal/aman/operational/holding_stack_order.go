package operational

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/navdata"
	"FlightStrips/internal/aman/sequence"
)

const holdingLevelSettleDelay = time.Minute

type holdingStackMember struct {
	index     int
	level     int
	episode   *aman.HoldingEpisode
	releaseAt time.Time
	fixed     bool
}

type holdingStackScope struct {
	runways         map[aman.RunwayGroupID]bool
	movable         map[aman.Callsign]bool
	advance         map[aman.Callsign]bool
	retainedSpacing sequence.RetainedSpacing
}

func (scope holdingStackScope) input(input sequence.Input) sequence.Input {
	input.Policies = slices.DeleteFunc(input.Policies, func(policy sequence.Policy) bool {
		return !scope.runways[policy.RunwayGroupID]
	})
	input.Flights = slices.DeleteFunc(input.Flights, func(flight sequence.Flight) bool {
		return !scope.runways[flight.RunwayGroupID]
	})
	return input
}

func (s *Service) settledHoldingStackOrders(state aman.AirportState, now time.Time, fixedFlight func(aman.AMANFlight) bool) [][]holdingStackMember {
	enabled := make(map[string]bool)
	for _, policy := range s.deps.Terminal.STARFamilyPolicies {
		if policy.EffectiveHoldingSequencePolicy() == navdata.HoldingSequenceLowestAltitudeFirst {
			enabled[string(policy.STARFamily)] = true
		}
	}
	if len(enabled) == 0 {
		return nil
	}

	families := make(map[string]string)
	for _, flight := range state.Flights {
		family := strings.ToUpper(strings.TrimSpace(explicitSTARFamily(flight.SelectedSTARFamily)))
		if episode := aman.ActiveHoldingEpisode(flight); flight.OnHoldingList(state.Airport) && episode != nil && enabled[family] && flight.SequenceDisposition.Participates() {
			families[episode.HoldingID] = family
		}
	}
	if len(families) == 0 {
		return nil
	}

	stacks := make(map[string][]holdingStackMember, len(families))
	for index, flight := range state.Flights {
		episode := aman.ActiveHoldingEpisode(flight)
		if !flight.OnHoldingList(state.Airport) || episode == nil || families[episode.HoldingID] == "" || !flight.SequenceDisposition.Participates() {
			continue
		}
		family := strings.ToUpper(strings.TrimSpace(explicitSTARFamily(flight.SelectedSTARFamily)))
		level := holdingStackAltitude(flight)
		fixed := fixedFlight(flight)
		releaseAt := heldStackReleaseAt(flight)
		if family != families[episode.HoldingID] || !fixed && (level == nil || *level <= 0) || holdingStackID(flight) != episode.HoldingID ||
			!sequenceEligible(flight) || flight.Slot == nil || releaseAt.IsZero() ||
			holdingTransit(flight) <= 0 || retainedTimingUnavailable(flight) ||
			!fixed && holdingLevelSettling(flight, now) ||
			holdingQueueTime(flight, state.Airport) == nil {
			delete(families, episode.HoldingID)
			continue
		}
		member := holdingStackMember{index: index, episode: episode, releaseAt: releaseAt, fixed: fixed}
		if level != nil {
			member.level = *level
		}
		stacks[episode.HoldingID] = append(stacks[episode.HoldingID], member)
	}

	var orders [][]holdingStackMember
	for _, id := range slices.Sorted(maps.Keys(stacks)) {
		stack := stacks[id]
		if families[id] == "" || len(stack) < 2 {
			continue
		}
		orderHoldingStackMembers(stack, state.Flights)
		if holdingStackNeedsResequence(stack, state.Flights) {
			orders = append(orders, stack)
		}
	}
	return orders
}

func holdingStackNeedsResequence(stack []holdingStackMember, flights []aman.AMANFlight) bool {
	firstLevel := 0
	var differentLevels, orderChanged bool
	var previous time.Time
	for i, member := range stack {
		flight := flights[member.index]
		if !member.fixed {
			if flight.PendingHoldingLevel != nil {
				return true
			}
			if firstLevel == 0 {
				firstLevel = member.level
			}
			differentLevels = differentLevels || member.level != firstLevel
		}
		order := aman.ActiveHoldingStackReleaseOrder(flight)
		release := member.releaseAt.Truncate(time.Minute)
		orderChanged = orderChanged || order == nil || order.Rank != i+1 || !release.After(previous)
		previous = release
	}
	// An already bottom-up release schedule may only need ranks, even
	// when its existing EATs are protected.
	lowestFirst := stack[0].level > 0 && stack[0].level < stack[len(stack)-1].level &&
		slices.IsSortedFunc(stack, func(a, b holdingStackMember) int { return cmp.Compare(a.level, b.level) })
	return orderChanged && (differentLevels || lowestFirst)
}

func orderHoldingStackMembers(stack []holdingStackMember, flights []aman.AMANFlight) {
	// Preserve the committed release positions of fixed holders. Only movable
	// members participate in the altitude sort for the remaining positions.
	slices.SortFunc(stack, func(a, b holdingStackMember) int {
		if order := a.releaseAt.Compare(b.releaseAt); order != 0 {
			return order
		}
		if a.fixed != b.fixed {
			if a.fixed {
				return -1
			}
			return 1
		}
		return cmp.Compare(flights[a.index].Callsign, flights[b.index].Callsign)
	})
	movable := make([]holdingStackMember, 0, len(stack))
	for _, member := range stack {
		if !member.fixed {
			movable = append(movable, member)
		}
	}
	slices.SortFunc(movable, func(a, b holdingStackMember) int {
		if order := cmp.Compare(a.level, b.level); order != 0 {
			return order
		}
		if order := a.episode.StartedAt.Compare(*b.episode.StartedAt); order != 0 {
			return order
		}
		return cmp.Compare(flights[a.index].Callsign, flights[b.index].Callsign)
	})
	next := 0
	for i := range stack {
		if !stack[i].fixed {
			stack[i] = movable[next]
			next++
		}
	}
}

func (s *Service) applySettledHoldingStackOrders(state *aman.AirportState, now time.Time, preserveTMAGroup aman.RunwayGroupID, changes *sequenceChanges) {
	s.applyHoldingStackOrders(state, now, preserveTMAGroup, changes, false)
}

func (s *Service) applyHoldingStackOrders(state *aman.AirportState, now time.Time, preserveTMAGroup aman.RunwayGroupID, changes *sequenceChanges, existingOnly bool) {
	var protectedTMA map[aman.Callsign]bool
	if preserveTMAGroup != "" {
		protectedTMA = make(map[aman.Callsign]bool)
		input := s.sequenceInput(*state)
		sequence.PreserveTMASlots(&input, preserveTMAGroup)
		for _, flight := range input.Flights {
			if flight.PreserveTMASlot {
				protectedTMA[flight.Callsign] = true
			}
		}
	}
	fixedFlight := func(flight aman.AMANFlight) bool {
		return protectedTMA[flight.Callsign] || s.fixedHoldingStackFlight(flight, now)
	}
	applied := false
	for _, stack := range s.settledHoldingStackOrders(*state, now, fixedFlight) {
		if existingOnly {
			var pending, unranked bool
			for _, m := range stack {
				f := state.Flights[m.index]
				pending = pending || !m.fixed && f.PendingHoldingLevel != nil
				unranked = unranked || aman.ActiveHoldingStackReleaseOrder(f) == nil
			}
			if !pending || !unranked {
				continue
			}
		}
		if slices.ContainsFunc(stack, func(member holdingStackMember) bool {
			return !member.fixed && fixedFlight(state.Flights[member.index])
		}) {
			continue
		}
		ranked := holdingStackTrial(*state)
		scope := holdingStackScope{runways: make(map[aman.RunwayGroupID]bool), movable: make(map[aman.Callsign]bool)}
		for rank, member := range stack {
			flight := &ranked.Flights[member.index]
			scope.runways[flight.Slot.RunwayGroupID] = true
			if !member.fixed {
				scope.movable[flight.Callsign] = true
				flight.PendingHoldingLevel = nil
				flight.HoldingReleaseReservation = nil
			}
			flight.HoldingStackReleaseOrder = &aman.HoldingStackReleaseOrder{EpisodeID: member.episode.ID, Rank: rank + 1}
		}
		originalInput := scope.input(s.sequenceInput(*state))
		valid := func(trial aman.AirportState) bool {
			return holdingStackOrderApplied(*state, trial, scope, now) &&
				sequence.HoldingStackSlotsValid(originalInput, scope.input(s.sequenceInput(trial)), scope.movable)
		}
		s.refreshHoldingPlanTimings(&ranked)
		trial, matched := ranked, valid(ranked)
		if !matched && (existingOnly || len(scope.movable) == 0) {
			continue
		}
		if !matched {
			trial, matched = s.reassignHoldingStackSlots(ranked, stack, scope, now, valid)
		}
		if !matched {
			// The existing slots can be unusable with different transits or
			// spacing. The allocator may still find a legal repair.
			retained, err := sequence.CommittedSpacingAllowance(originalInput)
			if err != nil {
				continue
			}
			scope.retainedSpacing = retained
			trial = holdingStackTrial(ranked)
			if _, allocated := s.resequenceCurrent(&trial, now, &scope, preserveTMAGroup); !allocated || !valid(trial) {
				// If delaying later releases failed, let the holders that
				// need to lead use earlier vacancies on the same runway.
				scope.advance = holdingStackAdvances(ranked, stack, scope)
				if len(scope.advance) == 0 {
					continue
				}
				trial = holdingStackTrial(ranked)
				if _, allocated := s.resequenceCurrent(&trial, now, &scope, preserveTMAGroup); !allocated || !valid(trial) {
					continue
				}
			}
		}
		for _, member := range stack {
			flight := &trial.Flights[member.index]
			if !scope.movable[flight.Callsign] {
				continue
			}
			prior := state.Flights[member.index].Slot
			slot := *flight.Slot
			if slot.RunwayGroupID != prior.RunwayGroupID || !slot.Time.Equal(prior.Time) {
				slot.Reason = string(sequence.ReasonHoldingStackReorder)
				flight.Slot = &slot
				// The rebuild marker on a capture also selects TMA spacing policy.
				if capture := flight.FrozenSlot; capture != nil &&
					capture.RunwayGroupID == slot.RunwayGroupID && capture.Time.Equal(slot.Time) &&
					capture.Reason != string(sequence.ReasonRebuildTMA) {
					updated := *capture
					updated.Reason = slot.Reason
					flight.FrozenSlot = &updated
				}
			}
			changes.Operations = append(changes.Operations, sequence.Operation{Callsign: flight.Callsign, Kind: "holding_stack_resequence"})
		}
		*state = trial
		applied = true
	}
	if applied && len(changes.Promotions) > 0 {
		slots := make(map[aman.Callsign]*aman.Slot, len(state.Flights))
		for _, flight := range state.Flights {
			slots[flight.Callsign] = flight.Slot
		}
		committed := changes.Promotions[:0]
		superseded := make(map[aman.Callsign]bool)
		for _, promotion := range changes.Promotions {
			slot := slots[promotion.Callsign]
			if slot == nil || slot.RunwayGroupID != promotion.To.RunwayGroupID || !slot.Time.Equal(promotion.To.Time) {
				superseded[promotion.Callsign] = true
				continue
			}
			promotion.To.Sequence = slot.Sequence
			committed = append(committed, promotion)
		}
		changes.Promotions = committed
		changes.Operations = slices.DeleteFunc(changes.Operations, func(op sequence.Operation) bool {
			return superseded[op.Callsign] && (op.Kind == "vacancy_promotion" || op.Kind == "gap_fill")
		})
	}
}

func holdingStackAdvances(state aman.AirportState, stack []holdingStackMember, scope holdingStackScope) map[aman.Callsign]bool {
	advance := make(map[aman.Callsign]bool)
	earliestLater := stack[len(stack)-1].releaseAt.Truncate(time.Minute)
	for i := len(stack) - 2; i >= 0; i-- {
		member := stack[i]
		release := member.releaseAt.Truncate(time.Minute)
		callsign := state.Flights[member.index].Callsign
		if scope.movable[callsign] && !release.Before(earliestLater) {
			advance[callsign] = true
		}
		if release.Before(earliestLater) {
			earliestLater = release
		}
	}
	return advance
}

func holdingStackTrial(state aman.AirportState) aman.AirportState {
	state.Flights = slices.Clone(state.Flights)
	state.RunwayGroups = slices.Clone(state.RunwayGroups)
	return state
}

// Search existing opportunities in release-rank order. Each candidate release
// is computed using that aircraft's own transit, so landing order can differ.
func (s *Service) reassignHoldingStackSlots(state aman.AirportState, stack []holdingStackMember, scope holdingStackScope, now time.Time, valid func(aman.AirportState) bool) (aman.AirportState, bool) {
	var slots []aman.Slot
	for _, member := range stack {
		if flight := state.Flights[member.index]; scope.movable[flight.Callsign] {
			slots = append(slots, *flight.Slot)
		}
	}
	slices.SortFunc(slots, func(a, b aman.Slot) int { return a.Time.Compare(b.Time) })
	used := make([]bool, len(slots))
	assigned := make([]aman.Slot, len(stack))
	const matchLimit = 256
	remaining := matchLimit
	var result aman.AirportState
	var match func(int, time.Time) bool
	match = func(rank int, previous time.Time) bool {
		if rank == len(stack) {
			trial := holdingStackTrial(state)
			for i, member := range stack {
				flight := &trial.Flights[member.index]
				if scope.movable[flight.Callsign] {
					assignExistingHoldingSlot(flight, assigned[i], now)
				}
			}
			s.refreshHoldingPlanTimings(&trial)
			if valid(trial) {
				result = trial
				return true
			}
			return false
		}
		flight := state.Flights[stack[rank].index]
		if !scope.movable[flight.Callsign] {
			release := heldStackReleaseAt(flight).Truncate(time.Minute)
			return release.After(previous) && match(rank+1, release)
		}
		transit := holdingTransit(flight)
		earliest := promotionNotBefore(flight)
		for i, opportunity := range slots {
			if remaining == 0 {
				break
			}
			if used[i] || opportunity.RunwayGroupID != flight.Slot.RunwayGroupID {
				continue
			}
			release := opportunity.Time.Add(-transit)
			minute := release.Truncate(time.Minute)
			if !release.After(now) || !minute.After(previous) ||
				earliest != nil && opportunity.Time.Before(*earliest) {
				continue
			}
			remaining--
			used[i], assigned[rank] = true, opportunity
			if match(rank+1, minute) {
				return true
			}
			used[i] = false
		}
		return false
	}
	ok := match(0, time.Time{})
	return result, ok
}

func assignExistingHoldingSlot(flight *aman.AMANFlight, opportunity aman.Slot, now time.Time) {
	slot := *flight.Slot
	if slot.Time.Equal(opportunity.Time) && slot.Sequence == opportunity.Sequence {
		return
	}
	slot.Time, slot.Sequence = opportunity.Time, opportunity.Sequence
	flight.Slot, flight.Order = &slot, &slot.Sequence
	flight.QueueOffers = nil
	if flight.FrozenSlot != nil {
		captured, target := slot, slot.Time
		flight.FrozenSlot, flight.FrozenOperationalTETA, flight.FrozenAt = &captured, &target, &now
		prediction := *flight.Prediction
		prediction.OperationalTETA = target
		flight.Prediction = &prediction
	}
}

func heldStackReleaseAt(flight aman.AMANFlight) time.Time {
	if flight.ApproachRelease != nil {
		return flight.ApproachRelease.ReleaseAt
	}
	if flight.Prediction != nil && flight.Prediction.HoldingPlan != nil {
		return flight.Prediction.HoldingPlan.ApproachReleaseTime
	}
	return time.Time{}
}

func (s *Service) fixedHoldingStackFlight(flight aman.AMANFlight, now time.Time) bool {
	if flight.ApproachRelease != nil || flight.ManualOrder != nil || flight.ManualPosition != nil || flight.FreezeReason == aman.FreezeManual {
		return true
	}
	// With approach admissions enabled, published due EATs have already
	// been captured as reservations. A fresh slot-derived EAT can still move.
	policy := s.deps.Terminal.ApproachRelease
	return (policy == nil || !policy.Enabled) && !heldStackReleaseAt(flight).After(now)
}

func holdingStackOrderApplied(before, trial aman.AirportState, scope holdingStackScope, now time.Time) bool {
	type release struct {
		rank int
		at   time.Time
	}
	var releases []release
	for i, flight := range trial.Flights {
		prior := before.Flights[i]
		order := flight.HoldingStackReleaseOrder
		if !scope.movable[flight.Callsign] {
			a, b := prior.Slot, flight.Slot
			if (a == nil) != (b == nil) || a != nil && (a.RunwayGroupID != b.RunwayGroupID || !a.Time.Equal(b.Time)) {
				return false
			}
			if reserved := prior.ApproachRelease; reserved != nil &&
				(flight.ApproachRelease == nil || !reserved.ReleaseAt.Equal(flight.ApproachRelease.ReleaseAt)) {
				return false
			}
			if prior.Prediction != nil && prior.Prediction.HoldingPlan != nil &&
				(flight.Prediction == nil || flight.Prediction.HoldingPlan == nil ||
					!prior.Prediction.HoldingPlan.ApproachReleaseTime.Equal(flight.Prediction.HoldingPlan.ApproachReleaseTime)) {
				return false
			}
		}
		if flight.Prediction != nil && flight.Prediction.HoldingPlanBlockedBy != nil &&
			(prior.Prediction == nil || prior.Prediction.HoldingPlanBlockedBy == nil) {
			return false
		}
		if order == prior.HoldingStackReleaseOrder {
			continue
		}
		if order == nil {
			return false
		}
		at := heldStackReleaseAt(flight)
		if at.IsZero() || scope.movable[flight.Callsign] &&
			(flight.Slot == nil || !at.After(now) || flight.Slot.Time.Before(at.Add(holdingTransit(flight)))) {
			return false
		}
		releases = append(releases, release{order.Rank, at.Truncate(time.Minute)})
	}
	slices.SortFunc(releases, func(a, b release) int { return cmp.Compare(a.rank, b.rank) })
	for i := 1; i < len(releases); i++ {
		if !releases[i].at.After(releases[i-1].at) {
			return false
		}
	}
	return true
}
