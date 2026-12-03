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
	if retainedTMAPair(leading, trailing) || !spacing.violated() {
		return Warning{}, false
	}
	related := leading.flight.Callsign
	warning := Warning{
		Severity: SeverityConflict, Code: WarningProtectedSpacing, RunwayGroupID: policy.RunwayGroupID,
		Callsign: trailing.flight.Callsign, RelatedCallsign: &related, Spacing: &spacing,
	}
	if spacing.SameSTAR > 0 && spacing.Actual < spacing.SameSTAR {
		warning.Code = WarningProtectedSameSTAR
		warning.STARFamily = trailing.flight.STARFamily
	}
	return warning, true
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
		if spacing.Actual <= 0 || leading == nil || trailing == nil || leading.RunwayGroupID != warning.RunwayGroupID ||
			trailing.RunwayGroupID != warning.RunwayGroupID || trailing.Sequence-leading.Sequence != 1 ||
			!spacing.LeadingAt.Equal(leading.Time) || !spacing.TrailingAt.Equal(trailing.Time) {
			continue
		}
		if retained.committed == nil {
			retained.committed = make(map[spacingPair]SpacingConflictDetails)
		}
		retained.committed[spacingPair{warning.RunwayGroupID, *warning.RelatedCallsign, warning.Callsign}] = spacing
	}
	return retained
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
	return trailing.time.After(leading.time) && committedTMATarget(leading) && committedTMATarget(trailing) &&
		trailing.flight.committedReservation().Sequence-leading.flight.committedReservation().Sequence == 1
}

func committedTMATarget(entry allocatedEntry) bool {
	slot := entry.flight.committedReservation()
	return entry.flight.inTerminalArea() && slot != nil && slot.RunwayGroupID == entry.flight.RunwayGroupID && slot.Time.Equal(entry.time)
}

func (f Flight) committedReservation() *aman.Slot {
	if f.priorCommittedSlot != nil {
		return f.priorCommittedSlot
	}
	return f.CurrentSlot
}

func exposedTMAPair(leading, trailing allocatedEntry, flights []preparedFlight) bool {
	if !trailing.time.After(leading.time) || !committedTMATarget(leading) || !committedTMATarget(trailing) {
		return false
	}
	first, last := leading.flight.committedReservation().Sequence, trailing.flight.committedReservation().Sequence
	if last-first < 2 {
		return false
	}
	// An aircraft that still participates must not be moved out of a gap
	// if doing so would create a conflict between its former neighbors.
	return !slices.ContainsFunc(flights, func(f preparedFlight) bool {
		slot := f.committedReservation()
		return f.State != aman.StateLanded && f.State != aman.StateRemoved && slot != nil && slot.Sequence > first && slot.Sequence < last
	})
}
