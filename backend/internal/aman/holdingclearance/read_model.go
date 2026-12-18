package holdingclearance

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"FlightStrips/internal/aman"
)

// ReadModel is the presentation-neutral list of authoritative en-route holds
// for one AMAN airport. Missing display facts remain explicit nil values.
type ReadModel struct {
	Entries  []Entry
	Warnings []aman.Warning
}

type Entry struct {
	Callsign        string
	Holding         string
	ReleaseTime     *time.Time
	EATFix          string
	EAT             *time.Time
	ClearedAltitude *int32
	SourceStatus    aman.DataStatus
	ObservedAt      time.Time
}

func BuildReadModel(state aman.AirportState) ReadModel {
	result := ReadModel{Entries: make([]Entry, 0)}
	for _, flight := range state.Flights {
		if !flight.OnHoldingList(state.Airport) {
			continue
		}
		clearance := flight.HoldingClearance
		entry := Entry{
			Callsign: flight.Callsign, Holding: clearance.Hold,
			ClearedAltitude: cloneAltitude(clearance.ClearedAltitude), SourceStatus: flight.DataStatus,
			ObservedAt: clearance.ObservedAt,
		}
		if p := flight.Prediction; p != nil && p.Publishable && p.HoldingPlan != nil && !p.HoldingPlan.ApproachReleaseTime.IsZero() {
			release := p.HoldingPlan.ApproachReleaseTime.UTC()
			entry.ReleaseTime = &release
		}
		entry.EAT = aman.HoldingEAT(flight)
		if entry.EAT != nil {
			entry.EATFix = *flight.SelectedFeederFix
		}
		result.Entries = append(result.Entries, entry)
		if entry.EAT == nil {
			result.Warnings = append(result.Warnings, unavailableReleaseWarning(flight))
		} else if flight.Prediction.HoldingPlanBlockedBy != nil {
			component, callsign := "holding_release", flight.Callsign
			warning := aman.Warning{Source: aman.WarningSourceSequence, Component: &component, Callsign: &callsign,
				RelatedCallsign: flight.Prediction.HoldingPlanBlockedBy, Severity: aman.WarningSeverityWarning, Code: "holding_release_order_conflict"}
			warning.Message = fmt.Sprintf("%s EAT %s for %s conflicts with the preferred holding release order behind %s. The calculated EAT and assigned runway slot are retained; review the holding sequence.",
				callsign, entry.EAT.Format("15:04 UTC"), entry.EATFix, *warning.RelatedCallsign)
			warning.ID = warning.Identity()
			result.Warnings = append(result.Warnings, warning)
		}
	}

	slices.SortFunc(result.Entries, func(left, right Entry) int {
		if comparison := strings.Compare(strings.ToUpper(strings.TrimSpace(left.Callsign)), strings.ToUpper(strings.TrimSpace(right.Callsign))); comparison != 0 {
			return comparison
		}
		return strings.Compare(left.Callsign, right.Callsign)
	})
	slices.SortFunc(result.Warnings, func(left, right aman.Warning) int { return strings.Compare(left.ID, right.ID) })
	return result
}

func unavailableReleaseWarning(flight aman.AMANFlight) aman.Warning {
	component, callsign := "holding_release", flight.Callsign
	warning := aman.Warning{Source: aman.WarningSourceSequence, Component: &component, Callsign: &callsign,
		Severity: aman.WarningSeverityWarning, Code: "holding_release_unavailable"}
	cause := "no calculated holding release has been accepted"
	prediction := flight.Prediction
	switch {
	case !flight.SequenceDisposition.Participates():
		cause = "the aircraft is desequenced"
	case flight.Slot == nil:
		cause = "the aircraft has no assigned runway slot"
	case prediction == nil || !prediction.Publishable:
		cause = "no usable arrival calculation is available"
		if prediction != nil && prediction.DegradationReason != nil {
			cause += " (" + *prediction.DegradationReason + ")"
		}
	case prediction.HoldingPlanBlockedBy != nil:
		warning.Code, warning.RelatedCallsign = "holding_release_order_conflict", prediction.HoldingPlanBlockedBy
		cause = "a safe release behind " + *prediction.HoldingPlanBlockedBy + " cannot be established in the holding queue"
	case prediction.HoldingPlan != nil:
		cause = "the planned crossing time at the feeder fix is unavailable"
	case prediction.HoldingFixETA == nil:
		cause = "the current trajectory has no time at the cleared holding fix"
	case !flight.Slot.Time.After(prediction.RawTETA):
		cause = fmt.Sprintf("the protected runway slot %s is no later than the current free-flight arrival %s, so it cannot accommodate a holding delay", flight.Slot.Time.UTC().Format("15:04 UTC"), prediction.RawTETA.UTC().Format("15:04 UTC"))
	case !prediction.RawTETA.After(*prediction.HoldingFixETA):
		cause = "the travel time from the holding fix to the runway is unavailable"
	}
	warning.Message = fmt.Sprintf("%s has no calculated EAT for %s: %s.", callsign, flight.HoldingClearance.Hold, cause)
	if flight.Slot != nil {
		warning.Message += " Its assigned runway slot is retained; review the holding sequence before release."
	}
	warning.ID = warning.Identity()
	return warning
}
