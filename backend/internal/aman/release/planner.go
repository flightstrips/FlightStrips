// Package release plans approach intake without changing runway slots.
package release

import (
	"slices"
	"sort"
	"time"

	"FlightStrips/internal/aman"
)

const PolicyVersion = "aman-approach-release-v1"

const TimingConflictReason = "approach_release_timing_conflict"

// GuidanceLookahead supports enroute planning independently of the two-minute
// admission window. It never assumes that current approach traffic has landed.
const GuidanceLookahead = 30 * time.Minute

// StreamSpacing carries the base and additional gaps effective from a rate point.
type StreamSpacing struct {
	EffectiveAt   time.Time
	Minimum, Busy time.Duration
}

// Traffic contains accepted facts only. Unknown traffic remains capacity
// consuming; the planner never invents a departure from an elapsed target.
type Traffic struct {
	WakeSpacing *aman.WakeSpacing
	// Preserve offer order when fresh readiness or capacity postpones a leader.
	ReservationOrderAt                                        time.Time
	Spacing                                                   []StreamSpacing
	NewHoldingEpisode                                         bool
	WakeCategory                                              string
	Callsign                                                  aman.Callsign
	Active, Eligible, InApproach, Incoming, Unknown, Released bool
	Episode, HoldingID, STARFamily, FeederFix, RouteDigest    string
	RunwayGroupID                                             aman.RunwayGroupID
	EntryAt, ReadyAt, BaselineReleaseAt, SlotAt               time.Time
	Transit, MinimumSpacing, BusySpacing                      time.Duration
	FeederTransit                                             *time.Duration
	Reservation                                               *aman.ApproachReleaseReservation
	PredictedApproachEntry                                    *time.Time
	// Flights outside the holding list still contribute to approach workload,
	// physical stream spacing and guidance previews. They cannot join the queue.
	Unlisted bool
	// Settled release order within the flight's confirmed holding stack.
	HoldingStackRank int
	// Only flights linked by the same controller instruction exchange positions.
	ManualHoldingGroup aman.Callsign
	// Fresh unheld traffic with no planned delay still precedes its stream.
	// This is a forecast of passage, never a release reservation.
	PredictedStreamPassage *time.Time
}

type Input struct {
	WorkloadUnknown bool
	BlockedReason   string
	At              time.Time
	Policy          *aman.ApproachReleasePolicy
	Traffic         []Traffic
}

type Decision struct {
	Callsign    aman.Callsign
	Reservation *aman.ApproachReleaseReservation
}

// A committed release whose wake minimum exceeds both the actual
// interval and the other applicable minima.
type WakeConflict struct {
	Leader, Follower string
	Required         time.Duration
}

type Result struct {
	WakeConflicts []WakeConflict
	Buffer        aman.ReleaseBufferSummary
	Decisions     []Decision
}

func Allowance(policy aman.ApproachReleasePolicy, count int) time.Duration {
	if count >= policy.TargetBuffer {
		return 0
	}
	seconds := policy.MaxAdvanceSeconds
	if count > policy.TaperStart {
		seconds = seconds * int64(policy.TargetBuffer-count) / int64(policy.TargetBuffer-policy.TaperStart)
	}
	return time.Duration(seconds) * time.Second
}

func sharedStream(a, b Traffic) bool {
	return a.HoldingID != "" && a.HoldingID == b.HoldingID ||
		a.STARFamily != "" && a.STARFamily == b.STARFamily ||
		a.FeederFix != "" && a.FeederFix == b.FeederFix
}

// Give ranked holders their stack's existing queue positions in rank order.
// Every stream then sees the same order, even if it includes unranked traffic
// between those positions. EntryAt remains the physical time used for releases.
func queueEntryTimes(traffic []Traffic) map[aman.Callsign]time.Time {
	entries := make(map[aman.Callsign]time.Time, len(traffic))
	type stackKey struct{ holding, family, manualGroup string }
	stacks := make(map[stackKey][]Traffic)
	for _, flight := range traffic {
		entries[flight.Callsign] = flight.EntryAt
		if flight.Active && flight.HoldingID != "" && flight.HoldingStackRank > 0 && !flight.EntryAt.IsZero() {
			key := stackKey{flight.HoldingID, flight.STARFamily, flight.ManualHoldingGroup}
			stacks[key] = append(stacks[key], flight)
		}
	}
	for _, stack := range stacks {
		if len(stack) < 2 {
			continue
		}
		times := make([]time.Time, len(stack))
		for i, flight := range stack {
			times[i] = flight.EntryAt
		}
		slices.SortFunc(times, time.Time.Compare)
		sort.Slice(stack, func(i, j int) bool {
			a, b := stack[i], stack[j]
			if a.HoldingStackRank != b.HoldingStackRank {
				return a.HoldingStackRank < b.HoldingStackRank
			}
			return a.EntryAt.Before(b.EntryAt)
		})
		for i, flight := range stack {
			entries[flight.Callsign] = times[i]
		}
	}
	return entries
}

func queuePrecedes(a, b Traffic, entries map[aman.Callsign]time.Time) bool {
	if order := entries[a.Callsign].Compare(entries[b.Callsign]); order != 0 {
		return order < 0
	}
	return a.HoldingID != "" && a.HoldingID == b.HoldingID && a.STARFamily == b.STARFamily &&
		a.ManualHoldingGroup == b.ManualHoldingGroup && a.HoldingStackRank > 0 && b.HoldingStackRank > 0 && a.HoldingStackRank < b.HoldingStackRank
}

func cloneReservation(r *aman.ApproachReleaseReservation) *aman.ApproachReleaseReservation {
	if r == nil {
		return nil
	}
	copy := *r
	if r.FeederTransit != nil {
		transit := *r.FeederTransit
		copy.FeederTransit = &transit
	}
	if r.HoldingReentryAfter != nil {
		at := *r.HoldingReentryAfter
		copy.HoldingReentryAfter = &at
	}
	if r.ReleasedAt != nil {
		at := *r.ReleasedAt
		copy.ReleasedAt = &at
	}
	return &copy
}

// Plan is deterministic and does not mutate input. Offered releases reserve
// capacity immediately, even while their aircraft remain outside the TMA.
func Plan(input Input) Result {
	return plan(input, 0)
}

// GuidancePlans projects the same constrained releases beyond the admission
// window without committing them. Keep current approach occupancy throughout
// this bounded preview and count known incoming traffic by each release;
// future landings never create assumed spare capacity.
func GuidancePlans(input Input) map[aman.Callsign]aman.HoldingPlan {
	if input.Policy == nil || !input.Policy.Enabled || input.Policy.Validate() != nil {
		return nil
	}
	forecast := plan(input, GuidanceLookahead)
	if forecast.Buffer.Status != "ready" {
		return nil
	}
	stabilizeGuidancePlans(input, forecast.Decisions)
	facts := make(map[aman.Callsign]Traffic, len(input.Traffic))
	for _, f := range input.Traffic {
		facts[f.Callsign] = f
	}
	plans := make(map[aman.Callsign]aman.HoldingPlan)
	for _, d := range forecast.Decisions {
		f, r := facts[d.Callsign], d.Reservation
		if f.Reservation != nil || r == nil || r.AdditionalApproachTime <= 0 || !r.ReleaseAt.After(f.EntryAt) ||
			r.ReleaseAt.After(input.At.Add(max(GuidanceLookahead, time.Duration(input.Policy.LookaheadSeconds)*time.Second))) {
			continue
		}
		plans[d.Callsign] = aman.HoldingPlan{HoldingEntryTime: f.EntryAt, ApproachReleaseTime: r.ReleaseAt,
			ExpectedHoldingDuration: r.ReleaseAt.Sub(f.EntryAt), PostHoldingTransit: r.Transit, AdditionalApproachTime: r.AdditionalApproachTime}
	}
	return plans
}

// A later-processed independent stream can release before an earlier offer.
// Recheck every provisional offer against the final intake, only postponing
// forecasts and retaining their initial stream order until all times settle.
// The decisions are private forecast copies; accepted input reservations stay
// untouched, and a postponed forecast never frees capacity through a landing.
func stabilizeGuidancePlans(input Input, decisions []Decision) {
	reservations := make(map[aman.Callsign]*aman.ApproachReleaseReservation, len(decisions))
	for _, d := range decisions {
		reservations[d.Callsign] = d.Reservation
	}
	var pending, fixed []Traffic
	for _, f := range input.Traffic {
		if f.Reservation == nil && reservations[f.Callsign] != nil {
			f.Spacing = append([]StreamSpacing(nil), f.Spacing...)
			sort.SliceStable(f.Spacing, func(i, j int) bool { return f.Spacing[i].EffectiveAt.Before(f.Spacing[j].EffectiveAt) })
			pending = append(pending, f)
		} else {
			fixed = append(fixed, f)
		}
	}
	sort.Slice(pending, func(i, j int) bool {
		a, b := reservations[pending[i].Callsign], reservations[pending[j].Callsign]
		if !a.ReleaseAt.Equal(b.ReleaseAt) {
			return a.ReleaseAt.Before(b.ReleaseAt)
		}
		return pending[i].Callsign < pending[j].Callsign
	})
	for {
		changed := false
		preceding := append([]Traffic(nil), fixed...)
		for _, f := range pending {
			r := reservations[f.Callsign]
			capacityAt := maxTime(r.ReleaseAt, input.At.Add(time.Duration(input.Policy.LookaheadSeconds)*time.Second))
			count := previewOccupancy(capacityAt, f.Callsign, input.Traffic, reservations) + 1
			at := maxTime(r.ReleaseAt, f.BaselineReleaseAt.Add(-Allowance(*input.Policy, count)))
			at = earliestStreamRelease(at, f, preceding, reservations, count >= input.Policy.TargetBuffer)
			if at.After(r.ReleaseAt) {
				r.ReleaseAt = at
				r.AdditionalApproachTime = max(time.Duration(0), f.BaselineReleaseAt.Sub(at))
				changed = true
			}
			preceding = append(preceding, f)
		}
		if !changed {
			return
		}
	}
}

func plan(input Input, previewHorizon time.Duration) Result {
	result := Result{Buffer: aman.ReleaseBufferSummary{Status: "disabled"}, Decisions: []Decision{}}
	enabled := input.Policy != nil && input.Policy.Enabled && input.Policy.Validate() == nil
	if input.Policy != nil {
		result.Buffer.Target = input.Policy.TargetBuffer
	}
	if enabled {
		result.Buffer.Status = "ready"
	}
	if input.WorkloadUnknown {
		result.Buffer.Unknown++
	}
	if input.BlockedReason != "" {
		result.Buffer.BlockedReasons = []string{input.BlockedReason}
	}
	traffic := append([]Traffic(nil), input.Traffic...)
	for i := range traffic {
		traffic[i].Spacing = append([]StreamSpacing(nil), traffic[i].Spacing...)
		sort.SliceStable(traffic[i].Spacing, func(a, b int) bool {
			return traffic[i].Spacing[a].EffectiveAt.Before(traffic[i].Spacing[b].EffectiveAt)
		})
	}
	sort.Slice(traffic, func(i, j int) bool {
		a, b := traffic[i], traffic[j]
		if !a.ReadyAt.Equal(b.ReadyAt) {
			return a.ReadyAt.Before(b.ReadyAt)
		}
		if !a.EntryAt.Equal(b.EntryAt) {
			return a.EntryAt.Before(b.EntryAt)
		}
		return a.Callsign < b.Callsign
	})
	lookahead := 2 * time.Minute
	if input.Policy != nil && input.Policy.LookaheadSeconds > 0 {
		lookahead = time.Duration(input.Policy.LookaheadSeconds) * time.Second
	}
	if previewHorizon > lookahead {
		lookahead = previewHorizon
	}
	countedReservation := func(r *aman.ApproachReleaseReservation) bool {
		return r != nil && (r.ReleasedAt != nil || !r.ReleaseAt.After(input.At.Add(lookahead)))
	}
	reservations := make(map[aman.Callsign]*aman.ApproachReleaseReservation)
	for _, flight := range traffic {
		if !flight.Active {
			continue
		}
		r := cloneReservation(flight.Reservation)
		// A genuinely new confirmed holding episode replaces the prior admission.
		if r != nil && flight.NewHoldingEpisode && flight.Episode != r.Episode {
			r = nil
		}
		if r != nil {
			if flight.Released && r.ReleasedAt == nil {
				at := input.At
				r.ReleasedAt = &at
			}
			reservations[flight.Callsign] = r
		}
	}
	reason, conflicts := revalidateReservations(input, traffic, reservations)
	result.WakeConflicts = conflicts
	if reason != "" {
		input.BlockedReason = reason
		result.Buffer.BlockedReasons = []string{reason}
	}
	unaccounted := 0
	for _, flight := range traffic {
		if !flight.Active {
			continue
		}
		r := reservations[flight.Callsign]
		if flight.Unknown {
			result.Buffer.Unknown++
			result.Buffer.UnknownCallsigns = append(result.Buffer.UnknownCallsigns, flight.Callsign)
		}
		switch {
		case flight.InApproach || r != nil && r.ReleasedAt != nil:
			result.Buffer.InApproach++
		case countedReservation(r):
			result.Buffer.Reserved++
		case flight.Incoming:
			result.Buffer.Incoming++
		case flight.Unknown:
			// Budget one place for each uncertain arrival not already counted.
			unaccounted++
		}
	}
	sort.Strings(result.Buffer.UnknownCallsigns)
	if enabled && (input.WorkloadUnknown || input.BlockedReason != "") {
		result.Buffer.Status = "degraded"
	}

	queueEntries := queueEntryTimes(traffic)
	// Select one eligible head from each stream per sweep. A blocked
	// head does not prevent independent heads from being considered.
	considered := make(map[aman.Callsign]bool)
	for result.Buffer.Status == "ready" {
		progressed := false
		var sweep []Traffic
		for _, flight := range traffic {
			if flight.Unlisted && previewHorizon == 0 {
				continue
			}
			if !flight.Active || !flight.Eligible || flight.Unknown || flight.InApproach || considered[flight.Callsign] || reservations[flight.Callsign] != nil && !reservations[flight.Callsign].ReleaseAt.After(input.At) {
				continue
			}
			olderPending := false
			for _, older := range traffic {
				if older.Callsign == flight.Callsign || !older.Active || !sharedStream(older, flight) ||
					reservations[older.Callsign] != nil || older.PredictedStreamPassage != nil {
					continue
				}
				// A route forecast is not a predecessor of a listed holder.
				// Previews still account for other traffic on the same stream.
				if older.Unlisted && !flight.Unlisted {
					continue
				}
				if queuePrecedes(older, flight, queueEntries) && (older.Eligible || !older.EntryAt.IsZero()) ||
					older.Unknown && older.EntryAt.IsZero() && !older.InApproach && !older.SlotAt.IsZero() && older.SlotAt.Before(flight.SlotAt) {
					olderPending = true
					break
				}
			}
			if olderPending {
				continue
			}
			sameSweep := false
			for _, chosen := range sweep {
				if sharedStream(chosen, flight) {
					sameSweep = true
					break
				}
			}
			if sameSweep {
				continue
			}
			sweep = append(sweep, flight)
		}
		for _, flight := range sweep {
			considered[flight.Callsign] = true
			if flight.Transit <= 0 || flight.Episode == "" || flight.HoldingID == "" ||
				flight.STARFamily == "" || flight.FeederFix == "" || flight.RouteDigest == "" ||
				flight.RunwayGroupID == "" || flight.EntryAt.IsZero() || flight.BaselineReleaseAt.IsZero() {
				continue
			}
			existing := reservations[flight.Callsign]
			count := result.Buffer.Projected() + unaccounted + 1
			if countedReservation(existing) {
				count--
			}
			// An incoming aircraft already counted in the lookahead only changes
			// category when its release becomes reserved.
			if flight.Incoming && !countedReservation(existing) {
				count--
			}
			at := maxTime(input.At, flight.ReadyAt, flight.EntryAt.Add(time.Second))
			for {
				if previewHorizon > 0 {
					// A later arrival cannot fill the buffer before this release.
					// Recheck after taper/spacing postpones it across an arrival.
					capacityAt := maxTime(at, input.At.Add(time.Duration(input.Policy.LookaheadSeconds)*time.Second))
					count = previewOccupancy(capacityAt, flight.Callsign, traffic, reservations) + 1
				}
				next := maxTime(at, flight.BaselineReleaseAt.Add(-Allowance(*input.Policy, count)))
				next = earliestStreamRelease(next, flight, releasePredecessors(flight.Callsign, traffic, reservations), reservations, count >= input.Policy.TargetBuffer)
				if previewHorizon == 0 || next.Equal(at) {
					at = next
					break
				}
				at = next
			}
			advance := flight.BaselineReleaseAt.Sub(at)
			if advance < 0 || existing != nil && !at.Before(existing.ReleaseAt) || at.After(input.At.Add(lookahead)) {
				continue
			}
			reservations[flight.Callsign] = &aman.ApproachReleaseReservation{
				Episode: flight.Episode, HoldingID: flight.HoldingID, STARFamily: flight.STARFamily, FeederFix: flight.FeederFix,
				RunwayGroupID: flight.RunwayGroupID, HoldingEntryAt: flight.EntryAt, ReleaseAt: at, Transit: flight.Transit, AdditionalApproachTime: advance,
				FeederTransit: flight.FeederTransit, RouteDigest: flight.RouteDigest, PolicyVersion: PolicyVersion,
			}
			if existing != nil && existing.Episode == flight.Episode {
				reservations[flight.Callsign].HoldingReentryAfter = existing.HoldingReentryAfter
			}
			if !countedReservation(existing) {
				if flight.Incoming {
					result.Buffer.Incoming--
				}
				result.Buffer.Reserved++
			}
			progressed = true
		}
		if !progressed {
			break
		}
	}
	for _, flight := range traffic {
		r := reservations[flight.Callsign]
		// Landing targets may be optimistic relative to the nominal route:
		// controllers can shorten the approach. This does not free the reserved
		// buffer place or prove departure, and must not stop additional intake.
		// Report against final offers so a repaired future EAT leaves no warning.
		if r != nil && !flight.Unknown && flight.Transit > 0 && !flight.EntryAt.IsZero() && !flight.BaselineReleaseAt.IsZero() &&
			(r.ReleaseAt.After(flight.BaselineReleaseAt) || !flight.InApproach && !flight.Released && r.ReleasedAt == nil && !r.ReleaseAt.After(flight.EntryAt)) {
			result.Buffer.AdvisoryReasons = []string{TimingConflictReason}
		}
		result.Decisions = append(result.Decisions, Decision{Callsign: flight.Callsign, Reservation: r})
	}
	sort.Slice(result.Decisions, func(i, j int) bool { return result.Decisions[i].Callsign < result.Decisions[j].Callsign })
	return result
}

func maxTime(values ...time.Time) time.Time {
	var at time.Time
	for _, value := range values {
		if value.After(at) {
			at = value
		}
	}
	return at
}

// Forecast occupancy is monotonic: count physical occupancy, commitments and
// predicted intake, once per aircraft, with no assumed future departures.
// A provisional later release cannot erase an earlier predicted arrival.
func previewOccupancy(at time.Time, self aman.Callsign, traffic []Traffic, reservations map[aman.Callsign]*aman.ApproachReleaseReservation) int {
	count := 0
	for _, f := range traffic {
		if !f.Active || f.Callsign == self {
			continue
		}
		r := reservations[f.Callsign]
		if f.Unknown || f.InApproach || r != nil && (r.ReleasedAt != nil || !r.ReleaseAt.After(at)) ||
			f.Incoming ||
			f.PredictedApproachEntry != nil && !f.PredictedApproachEntry.After(at) ||
			f.PredictedStreamPassage != nil && !f.PredictedStreamPassage.After(at) {
			count++
		}
	}
	return count
}

func (flight Traffic) wakeSpacing(leading string) time.Duration {
	spacing := flight.WakeSpacing
	if spacing == nil {
		return aman.DefaultWakeSpacing().Minimum(leading, flight.WakeCategory)
	}
	return spacing.Minimum(leading, flight.WakeCategory)
}

// Search each rate period rather than retaining a spacing value from a later
// baseline target. Crossing a rate boundary can make its first instant legal.
func earliestStreamRelease(start time.Time, flight Traffic, traffic []Traffic, reservations map[aman.Callsign]*aman.ApproachReleaseReservation, busy bool) time.Time {
	at := ceilReleaseTime(start)
	for {
		candidate, next, _ := streamReleaseBoundary(at, flight, traffic, reservations, busy, nil)
		candidate = ceilReleaseTime(candidate)
		if !next.IsZero() && !candidate.Before(next) {
			at = ceilReleaseTime(next)
			continue
		}
		return candidate
	}
}

// A rate cut cannot widen an interval between two irrevocable EATs.
// Only retain the accepted gap if it met the rate at the first EAT.
// Measuring it from the observed leader still catches a late departure.
func committedStreamMinimum(flight Traffic, leader, follower *aman.ApproachReleaseReservation, minimum time.Duration) time.Duration {
	gap := follower.ReleaseAt.Sub(leader.ReleaseAt)
	if gap <= 0 || gap >= minimum {
		return minimum
	}
	prior, _, _ := streamSpacingAt(flight, leader.ReleaseAt)
	if prior <= 0 || gap < prior {
		return minimum
	}
	return gap
}

// Only a due or observed follower supplies a commitment. Future offers
// always use the current rate and account for predicted stream entries.
func streamReleaseBoundary(at time.Time, flight Traffic, traffic []Traffic, reservations map[aman.Callsign]*aman.ApproachReleaseReservation, busy bool, committed *aman.ApproachReleaseReservation) (time.Time, time.Time, []WakeConflict) {
	var conflicts []WakeConflict
	minimum, extra, next := streamSpacingAt(flight, at)
	candidate := at
	for _, other := range traffic {
		r := reservations[other.Callsign]
		if other.Callsign == flight.Callsign || !sharedStream(other, flight) {
			continue
		}
		var leadingAt time.Time
		pairMinimum := minimum
		if r != nil {
			leadingAt = r.ReleaseAt
			if r.ReleasedAt != nil && r.ReleasedAt.After(leadingAt) {
				leadingAt = *r.ReleasedAt
			} else if committed == nil && r.ReleasedAt == nil && other.EntryAt.After(leadingAt) {
				leadingAt = other.EntryAt.Add(time.Second)
			}
			if committed != nil {
				pairMinimum = committedStreamMinimum(flight, r, committed, minimum)
			}
		} else if committed == nil && other.PredictedStreamPassage != nil && other.EntryAt.Before(flight.EntryAt) {
			leadingAt = *other.PredictedStreamPassage
		} else {
			continue
		}
		spacing := pairMinimum
		if busy {
			spacing = max(spacing, extra)
		}
		if flight.HoldingID == other.HoldingID {
			spacing = max(spacing, time.Minute)
		}
		wake := flight.wakeSpacing(other.WakeCategory)
		if committed != nil && wake > max(spacing, at.Sub(leadingAt)) {
			conflicts = append(conflicts, WakeConflict{Leader: other.WakeCategory, Follower: flight.WakeCategory, Required: wake})
		}
		boundary := leadingAt.Add(max(spacing, wake))
		if boundary.After(candidate) {
			candidate = boundary
		}
	}
	return candidate, next, conflicts
}

func releasePredecessors(callsign aman.Callsign, traffic []Traffic, reservations map[aman.Callsign]*aman.ApproachReleaseReservation) []Traffic {
	self := reservations[callsign]
	if self == nil {
		return traffic
	}
	var preceding []Traffic
	for _, flight := range traffic {
		if r := reservations[flight.Callsign]; r != nil && !r.ReleaseAt.After(self.ReleaseAt) || r == nil && flight.PredictedStreamPassage != nil {
			preceding = append(preceding, flight)
		}
	}
	return preceding
}

func streamSpacingAt(flight Traffic, at time.Time) (time.Duration, time.Duration, time.Time) {
	minimum, busy := flight.MinimumSpacing, flight.BusySpacing
	for _, point := range flight.Spacing {
		if point.EffectiveAt.After(at) {
			return minimum, busy, point.EffectiveAt
		}
		minimum, busy = point.Minimum, point.Busy
	}
	return minimum, busy, time.Time{}
}

func ceilReleaseTime(at time.Time) time.Time {
	rounded := at.Truncate(time.Second)
	if rounded.Before(at) {
		rounded = rounded.Add(time.Second)
	}
	return rounded
}

// Validate spacing for irrevocable due/observed commitments without moving
// their EATs. Repair future offers before counting their intake; a postponed
// leader must also constrain later offers in its stream.
func revalidateReservations(input Input, traffic []Traffic, reservations map[aman.Callsign]*aman.ApproachReleaseReservation) (string, []WakeConflict) {
	var conflicts []WakeConflict
	ordered := append([]Traffic(nil), traffic...)
	orderAt := func(f Traffic, r *aman.ApproachReleaseReservation) time.Time {
		if !f.ReservationOrderAt.IsZero() {
			return f.ReservationOrderAt
		}
		return r.ReleaseAt
	}
	sort.Slice(ordered, func(i, j int) bool {
		a, b := reservations[ordered[i].Callsign], reservations[ordered[j].Callsign]
		if a == nil || b == nil {
			return a != nil && b == nil
		}
		left, right := orderAt(ordered[i], a), orderAt(ordered[j], b)
		if !left.Equal(right) {
			return left.Before(right)
		}
		return ordered[i].Callsign < ordered[j].Callsign
	})
	var preceding []Traffic
	for _, flight := range traffic {
		if reservations[flight.Callsign] == nil && flight.PredictedStreamPassage != nil {
			preceding = append(preceding, flight)
		}
	}
	reason := ""
	for _, flight := range ordered {
		r := reservations[flight.Callsign]
		if r == nil {
			continue
		}
		if r.ReleasedAt != nil || !r.ReleaseAt.After(input.At) {
			entryAt := r.ReleaseAt
			if r.ReleasedAt != nil && r.ReleasedAt.After(entryAt) {
				entryAt = *r.ReleasedAt
			}
			boundary, _, wake := streamReleaseBoundary(entryAt, flight, preceding, reservations, false, r)
			conflicts = append(conflicts, wake...)
			if boundary.After(entryAt) {
				reason = "approach_release_spacing_conflict"
			}
		} else if !flight.Unknown && flight.Transit > 0 && !flight.EntryAt.IsZero() && !flight.ReadyAt.IsZero() {
			start := r.ReleaseAt
			if flight.ReadyAt.After(start) {
				start = flight.ReadyAt
			}
			if !start.After(flight.EntryAt) {
				start = flight.EntryAt.Add(time.Second)
			}
			r.ReleaseAt = earliestStreamRelease(start, flight, preceding, reservations, false)
			r.HoldingEntryAt = flight.EntryAt
			if !flight.BaselineReleaseAt.IsZero() {
				r.AdditionalApproachTime = max(time.Duration(0), flight.BaselineReleaseAt.Sub(r.ReleaseAt))
			}
		}
		preceding = append(preceding, flight)
	}
	return reason, conflicts
}
