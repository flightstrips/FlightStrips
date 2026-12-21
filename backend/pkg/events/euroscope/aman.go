package euroscope

import (
	"FlightStrips/internal/aman"
	"fmt"
	"strings"
	"time"
)

func NewAMANGainLossEvent(state aman.AirportState) (AMANGainLossEvent, error) {
	generatedAt, err := aman.FormatTime(state.GeneratedAt)
	if err != nil {
		return AMANGainLossEvent{}, fmt.Errorf("map AMAN gain/loss generated time: %w", err)
	}
	event := AMANGainLossEvent{
		Version: 1, Airport: state.Airport, Revision: uint64(state.Revision), GeneratedAt: generatedAt,
		Authoritative: true, Values: make([]*AMANGainLossValue, 0, len(state.Flights)),
	}
	// Callsign is the AMAN identity. Keep one active projection per normalized
	// callsign so an in-memory transition cannot make EuroScope reject the
	// complete replacement as a duplicate.
	active := make(map[string]aman.AMANFlight, len(state.Flights))
	order := make([]string, 0, len(state.Flights))
	for _, flight := range state.Flights {
		// Commit results retain removed flights for lifecycle processing even
		// though the repository excludes them from subsequent reads.
		callsign := strings.ToUpper(strings.TrimSpace(flight.Callsign))
		if flight.State == aman.StateRemoved {
			continue
		}
		current, exists := active[callsign]
		if !exists {
			order = append(order, callsign)
		}
		if !exists || flight.UpdatedAt.After(current.UpdatedAt) {
			flight.Callsign = callsign
			active[callsign] = flight
		}
	}
	for _, callsign := range order {
		flight := active[callsign]
		value := &AMANGainLossValue{
			Callsign: callsign, DataStatus: string(flight.DataStatus),
			StarFamily: cloneString(flight.SelectedSTARFamily), FeederFix: cloneString(flight.SelectedFeederFix), HoldingFix: cloneString(flight.SelectedHolding),
		}
		event.Values = append(event.Values, value)
		if flight.TMAEntry != nil {
			insideTMA := flight.TMAEntry.LastContainment == aman.TMAInside
			value.InsideTma = &insideTMA
		}
		if crossing := aman.HoldingEAT(flight); flight.State != aman.StateLanded && flight.Slot != nil && crossing != nil {
			eat := crossing.Unix()
			value.HoldingEatUnixSeconds = &eat
		}
		if flight.FeederETA != nil {
			if flight.FeederETA.ETA != nil {
				feederETA, formatErr := aman.FormatTime(*flight.FeederETA.ETA)
				if formatErr != nil {
					return AMANGainLossEvent{}, fmt.Errorf("map AMAN feeder ETA flight %q: %w", flight.Callsign, formatErr)
				}
				value.FeederFixEta = &feederETA
			}
			source, passed := string(flight.FeederETA.Source), flight.FeederETA.Passed
			value.FeederFixEtaSource, value.FeederFixPassed = &source, &passed
		}
		var legs []aman.PredictionLeg
		if p := flight.Prediction; p != nil {
			// Local TopSky holds use the current route prediction and full
			// runway slot, including RETA routes without a performance model.
			legs = p.RouteEstimate
			if p.Calculation != nil {
				legs = p.Calculation.Legs
			}
		}
		if predicted, available := aman.GainLossPrediction(flight); available && len(legs) > 0 {
			referencePoint := strings.TrimSpace(legs[len(legs)-1].To)
			if referencePoint == "" {
				return AMANGainLossEvent{}, fmt.Errorf("map AMAN gain/loss flight %q: terminal reference point is empty", flight.Callsign)
			}
			landingSeconds, err := aman.GainLossGuidance(flight.Prediction.RawTETA, flight.Slot.Time)
			if err != nil {
				return AMANGainLossEvent{}, fmt.Errorf("map AMAN landing gain/loss flight %q: %w", flight.Callsign, err)
			}
			// Whole-second rounding must not bring a hold inside the four-minute
			// window early. Keep the usual rounding everywhere else.
			const holdWindow = 4 * time.Minute
			if landingSeconds == -int64(holdWindow/time.Second) && flight.Slot.Time.Sub(flight.Prediction.RawTETA) > holdWindow {
				landingSeconds--
			}
			value.LandingGainLossSeconds = &landingSeconds
			if flight.Prediction.Calculation == nil {
				// RETA-only flights have no ordinary EuroScope presentation.
				continue
			}
			// Keep the physical runway reference, but publish the effective
			// guidance target after planned downstream approach absorption.
			target := aman.GainLossTarget(flight, predicted)
			seconds, secondsErr := aman.GainLossGuidance(predicted, target)
			if secondsErr != nil {
				return AMANGainLossEvent{}, fmt.Errorf("map AMAN gain/loss flight %q: %w", flight.Callsign, secondsErr)
			}
			targetTime, targetErr := aman.FormatTime(target)
			if targetErr != nil {
				return AMANGainLossEvent{}, fmt.Errorf("map AMAN target time flight %q: %w", flight.Callsign, targetErr)
			}
			predictedTime, predictedErr := aman.FormatTime(predicted)
			if predictedErr != nil {
				return AMANGainLossEvent{}, fmt.Errorf("map AMAN predicted time flight %q: %w", flight.Callsign, predictedErr)
			}
			value.GainLossSeconds = &seconds
			value.ReferencePoint = &referencePoint
			value.TargetTime = &targetTime
			value.PredictedTime = &predictedTime
			if target.Before(flight.Slot.Time) && flight.ApproachRelease == nil && flight.ApproachGuidance != nil {
				forecast := flight.ApproachGuidance.Plan.ApproachReleaseTime.Unix()
				value.ApproachReleaseForecastUnixSeconds = &forecast
			}
		}
	}
	return event, nil
}

func (e AMANGainLossEvent) GetType() EventType { return AMANGainLoss }

func (e AMANGainLossEvent) Marshal() ([]byte, error) { return marshalMessage(&e) }

func (e AMANRouteFactEvent) GetType() EventType { return AMANRouteFact }

func (e AMANRouteFactEvent) Marshal() ([]byte, error) { return marshalMessage(&e) }

func cloneString(value *string) *string {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}
