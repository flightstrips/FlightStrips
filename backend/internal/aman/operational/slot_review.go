package operational

import (
	"slices"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/prediction"
	"FlightStrips/internal/aman/sequence"
)

// Review the accepted routine plan, never a controller command or an
// intermediate holding repair. A failed search also consumes the cooldown.
func reviewLateSlots(state *aman.AirportState, input sequence.Input, result *sequence.Result, promotions []sequence.VacancyPromotion, now time.Time) {
	var ready map[aman.Callsign]time.Time
	for i := range state.Flights {
		f := &state.Flights[i]
		if f.Slot == nil || f.Prediction == nil ||
			f.LastSlotReviewAt != nil && now.Sub(*f.LastSlotReviewAt) < 10*time.Minute ||
			f.Slot.Time.Sub(f.Prediction.OperationalTETA) <= 15*time.Minute {
			continue
		}
		physical, ok := prediction.RecoveryEstimate(*f, now)
		if !ok || !f.HasCurrentPredictionRoute() || f.SlotProtectionReason(state.Airport) != "none" ||
			f.Prediction.OperationalTETA.Sub(physical).Abs() >= 3*time.Minute ||
			!f.Prediction.OperationalTETA.After(now.Add(10*time.Minute)) {
			continue
		}
		if ready == nil {
			ready = make(map[aman.Callsign]time.Time)
		}
		ready[f.Callsign] = maxTime(physical, f.Prediction.RawTETA)
	}
	if len(ready) == 0 {
		return
	}
	for _, p := range promotions {
		delete(ready, p.Callsign)
	}
	input.Flights = slices.Clone(input.Flights)
	byID := make(map[aman.Callsign]*aman.AMANFlight, len(state.Flights))
	for i := range state.Flights {
		byID[state.Flights[i].Callsign] = &state.Flights[i]
	}
	for i := range input.Flights {
		f := &input.Flights[i]
		source := byID[f.Callsign]
		if source == nil || source.HoldingClearance != nil || source.HoldingReleaseReservation != nil ||
			source.ApproachRelease != nil || source.FeederETA != nil && source.FeederETA.Source == aman.FeederETASourceManual {
			f.UsePhysicalTimeForGaps = false
			continue
		}
		if f.STARProgress == nil {
			f.STARProgress = reviewFeederProgress(*source, now)
		}
	}
	for _, id := range sequence.RevalidateLateSlots(input, result, promotions, ready) {
		byID[id].LastSlotReviewAt = &now
	}
}

// Basic joins lack an enroute progress cursor. Only compare physical route
// estimates to the same downstream fix under the same terminal geometry.
func reviewFeederProgress(f aman.AMANFlight, now time.Time) *sequence.STARProgress {
	p := f.Prediction
	if !f.HasCurrentPredictionRoute() || p.Basis != aman.PredictionBasisFallback || p.TerminalDigest == "" ||
		p.RouteFeederETA == nil || p.RouteFeederETA.Source != aman.FeederETASourceRoute ||
		p.RouteFeederETA.ETA == nil || !p.RouteFeederETA.ETA.After(now) ||
		f.SelectedFeederFix == nil || f.SelectedSTARFamily == nil {
		return nil
	}
	if _, ok := prediction.RecoveryEstimate(f, now); !ok {
		return nil
	}
	return &sequence.STARProgress{Fix: *f.SelectedFeederFix, TerminalDigest: p.TerminalDigest, ETA: p.RouteFeederETA.ETA}
}
