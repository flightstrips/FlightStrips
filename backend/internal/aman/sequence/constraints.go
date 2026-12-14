package sequence

import (
	"slices"
	"time"

	"FlightStrips/internal/aman"
)

// SpacingConflictDetails records the individual constraints in effect for the
// proposed pair. Times describe the proposal, even when it cannot be committed.
type SpacingConflictDetails struct {
	LeadingAt  time.Time
	TrailingAt time.Time
	Actual     time.Duration
	Rate       time.Duration
	Wake       time.Duration
	SameSTAR   time.Duration
}

func (s SpacingConflictDetails) violated() bool {
	return s.Actual <= 0 || s.Actual < max(s.Rate, s.Wake, s.SameSTAR)
}

func (s SpacingConflictDetails) worsens(previous spacingRequirements) bool {
	return s.Rate > max(previous.base, s.Actual) ||
		s.Wake > max(previous.wake, s.Actual) ||
		s.SameSTAR > max(previous.sameSTAR, s.Actual)
}

func spacingBetween(policy preparedPolicy, leading, trailing allocatedEntry) SpacingConflictDetails {
	required := requiredSpacing(policy, leading.flight, trailing.flight, trailing.time)
	return SpacingConflictDetails{
		LeadingAt: leading.time, TrailingAt: trailing.time, Actual: trailing.time.Sub(leading.time),
		Rate: required.base, Wake: required.wake, SameSTAR: required.sameSTAR,
	}
}

func checkAdjacentSpacing(policy preparedPolicy, leading, trailing allocatedEntry) (Warning, bool) {
	spacing := spacingBetween(policy, leading, trailing)
	if !spacing.violated() {
		return Warning{}, false
	}
	related := leading.flight.Callsign
	warning := Warning{
		Severity: SeverityConflict, Code: WarningProtectedSpacing, RunwayGroupID: policy.RunwayGroupID,
		Callsign: trailing.flight.Callsign, RelatedCallsign: &related, Spacing: &spacing,
	}
	if committedTMAPair(leading, trailing) {
		if retainedTMAPair(leading, trailing) && trailing.flight.ReportedTMASpacingLeader != related {
			return Warning{}, false
		}
		warning.Code, warning.Severity = WarningExposedTMASpacing, SeverityDegraded
		return warning, true
	}
	if retainsRateSpacing(policy, leading, trailing, spacing) {
		return Warning{}, false
	}
	if spacing.SameSTAR > 0 && spacing.Actual < spacing.SameSTAR {
		warning.Code = WarningProtectedSameSTAR
		warning.STARFamily = trailing.flight.STARFamily
	}
	return warning, true
}

// Only an unchanged pair can keep its pre-reduction interval. A new
// neighbour, a moved target or a wake conflict still needs normal validation.
func retainsRateSpacing(policy preparedPolicy, leading, trailing allocatedEntry, spacing SpacingConflictDetails) bool {
	a, b := committedSlotAt(leading), committedSlotAt(trailing)
	if a == nil || b == nil || b.Sequence-a.Sequence != 1 || spacing.Actual < spacing.Wake ||
		leading.flight.ExitedTMA || trailing.flight.ExitedTMA {
		return false
	}
	rate := policy.ratePointAt(trailing.time)
	prior := retainedPairRate(rate, leading.flight.Callsign, trailing.flight.Callsign, leading.time, trailing.time)
	if prior <= rate.ArrivalsPerHour {
		return false
	}
	policy.rates = []RatePoint{{EffectiveAt: rate.EffectiveAt, ArrivalsPerHour: prior}}
	return !spacingBetween(policy, leading, trailing).violated()
}

func retainedPairRate(rate RatePoint, leader, follower aman.Callsign, a, b time.Time) uint32 {
	for _, pair := range rate.RetainedSpacing {
		if pair.Leader == leader && pair.Follower == follower && pair.LeadingAt.Equal(a) && pair.TrailingAt.Equal(b) {
			return pair.ArrivalsPerHour
		}
	}
	return rate.ArrivalsPerHour
}

func protectedReservation(flight Flight) *aman.Slot {
	if flight.FreezeReason != aman.FreezeNone {
		return flight.CapturedSlot
	}
	if flight.ProtectCurrentSlot {
		return flight.CurrentSlot
	}
	return nil
}

type spacingPair struct {
	group             aman.RunwayGroupID
	leading, trailing aman.Callsign
}

// RetainedSpacing records baseline violations that a scoped proposal may
// leave untouched. Callers still receive the original warning and evidence.
type RetainedSpacing struct {
	committed map[spacingPair]SpacingConflictDetails
}

// GenerateWithCommittedSpacing keeps existing spacing warnings visible while
// allowing a proposal that leaves those committed pairs unchanged. Proposed
// slots cannot establish their own committed runway, time, or order.
func GenerateWithCommittedSpacing(input, committed Input) (Result, error) {
	slots := make(map[aman.Callsign]*aman.Slot, len(committed.Flights))
	for _, flight := range committed.Flights {
		slots[flight.Callsign] = flight.committedReservation()
	}
	input.Flights = slices.Clone(input.Flights)
	for i := range input.Flights {
		flight := &input.Flights[i]
		flight.priorCommittedSlot = slots[flight.Callsign]
		flight.usePriorCommittedSlot = true
	}
	result, err := Generate(input)
	if err != nil || !result.HasConflicts() {
		return result, err
	}
	result.retainedSpacing, err = CommittedSpacingAllowance(committed)
	return result, err
}

// ExistingSpacingConflicts permits only existing conflicts between consecutive
// committed slots that the baseline kept at the same times. A pair exposed by
// removing or moving an intervening aircraft is a new conflict.
func ExistingSpacingConflicts(input Input, baseline Result) RetainedSpacing {
	retained := RetainedSpacing{}
	if !baseline.HasConflicts() {
		return retained
	}
	slots := make(map[aman.Callsign]*aman.Slot, len(input.Flights))
	for _, flight := range input.Flights {
		slots[flight.Callsign] = flight.committedReservation()
	}
	for _, warning := range baseline.Warnings {
		if warning.Severity != SeverityConflict || warning.Spacing == nil || warning.RelatedCallsign == nil {
			continue
		}
		leading, trailing := slots[*warning.RelatedCallsign], slots[warning.Callsign]
		spacing := *warning.Spacing
		if spacing.Actual < 0 || leading == nil || trailing == nil || leading.RunwayGroupID != warning.RunwayGroupID ||
			trailing.RunwayGroupID != warning.RunwayGroupID || trailing.Sequence-leading.Sequence != 1 ||
			!spacing.LeadingAt.Equal(leading.Time) || !spacing.TrailingAt.Equal(trailing.Time) {
			continue
		}
		retained.remember(warning)
	}
	return retained
}

// retainCommittedWarnings takes warnings measured between adjacent published
// slots. Their sequence numbers may have gaps after a flight leaves.
func retainCommittedWarnings(warnings []Warning) RetainedSpacing {
	var retained RetainedSpacing
	for _, warning := range warnings {
		if warning.Severity == SeverityConflict && warning.Spacing != nil && warning.RelatedCallsign != nil {
			retained.remember(warning)
		}
	}
	return retained
}

func (r *RetainedSpacing) remember(warning Warning) {
	if r.committed == nil {
		r.committed = make(map[spacingPair]SpacingConflictDetails)
	}
	r.committed[spacingPair{warning.RunwayGroupID, *warning.RelatedCallsign, warning.Callsign}] = *warning.Spacing
}

// Allows reports whether every blocking warning is an existing spacing
// conflict with unchanged targets and no new or increased spacing shortfall.
func (r RetainedSpacing) Allows(candidate Result) bool {
	for _, warning := range candidate.Warnings {
		if r.Blocks(warning) {
			return false
		}
	}
	return true
}

func (r RetainedSpacing) Blocks(warning Warning) bool {
	if warning.Severity != SeverityConflict {
		return false
	}
	if warning.Spacing == nil || warning.RelatedCallsign == nil {
		return true
	}
	current := *warning.Spacing
	previous, found := r.committed[spacingPair{warning.RunwayGroupID, *warning.RelatedCallsign, warning.Callsign}]
	if !found || !current.LeadingAt.Equal(previous.LeadingAt) || !current.TrailingAt.Equal(previous.TrailingAt) {
		return true
	}
	return current.worsens(spacingRequirements{base: previous.Rate, wake: previous.Wake, sameSTAR: previous.SameSTAR})
}

func retainedTMAPair(leading, trailing allocatedEntry) bool {
	return committedTMAPair(leading, trailing) &&
		trailing.flight.committedReservation().Sequence-leading.flight.committedReservation().Sequence == 1
}

// Existing landing targets inside the TMA are operational commitments.
// Check changed or new slots against those commitments during placement.
func committedTMAPair(leading, trailing allocatedEntry) bool {
	return trailing.time.After(leading.time) && committedTMATarget(leading) && committedTMATarget(trailing)
}

func committedTMATarget(entry allocatedEntry) bool {
	return !entry.flight.respaceHoldingTarget && entry.flight.committedToApproach() && committedSlotAt(entry) != nil
}

func committedSlotAt(entry allocatedEntry) *aman.Slot {
	slot := entry.flight.committedReservation()
	if slot != nil && slot.RunwayGroupID == entry.flight.RunwayGroupID && slot.Time.Equal(entry.time) {
		return slot
	}
	return nil
}

func (f Flight) committedReservation() *aman.Slot {
	if f.usePriorCommittedSlot {
		return f.priorCommittedSlot
	}
	return f.CurrentSlot
}
