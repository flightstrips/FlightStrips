package shared

import (
	"FlightStrips/internal/models"
	frontendEvents "FlightStrips/pkg/events/frontend"
)

func BuildFrontendCdmDataEvent(callsign string, data *models.CdmData) frontendEvents.CdmDataEvent {
	if data == nil {
		data = (&models.CdmData{}).Normalize()
	}

	return frontendEvents.CdmDataEvent{
		Callsign:                  callsign,
		Eobt:                      truncateFrontendClockValue(valueOrEmpty(data.EffectiveEobt())),
		Tobt:                      truncateFrontendClockValue(valueOrEmpty(data.EffectiveTobt())),
		TobtSetBy:                 valueOrEmpty(data.TobtSetBy),
		Tsat:                      truncateFrontendClockValue(valueOrEmpty(data.EffectiveTsat())),
		Ttot:                      truncateFrontendClockValue(valueOrEmpty(data.EffectiveTtot())),
		Ctot:                      truncateFrontendClockValue(valueOrEmpty(data.EffectiveCtot())),
		TaxiMinutes:               effectiveTaxiMinutes(data),
		TaxiRunway:                effectiveTaxiRunway(data),
		Aobt:                      truncateFrontendClockValue(valueOrEmpty(data.EffectiveAobt())),
		StartupGiven:              data.StartupGiven,
		Asat:                      truncateFrontendClockValue(valueOrEmpty(data.EffectiveAsat())),
		Asrt:                      truncateFrontendClockValue(valueOrEmpty(data.Asrt)),
		Tsac:                      truncateFrontendClockValue(valueOrEmpty(data.Tsac)),
		Status:                    valueOrEmpty(data.EffectiveStatus()),
		DeicePlatform:             valueOrEmpty(data.DeicePlatform),
		DeicePlatformAcknowledged: data.DeicePlatformAcknowledged,
		MostPenalizingAirspace:    valueOrEmpty(data.MostPenalizingAirspace),
		EcfmpID:                   valueOrEmpty(data.EcfmpID),
		CtotSource:                valueOrEmpty(data.CtotSource),
		Phase:                     valueOrEmpty(data.EffectivePhase()),
		EcfmpRestrictions:         convertEcfmpRestrictions(data.EcfmpRestrictions),
	}
}

// effectiveTaxiMinutes is the taxi time of the last CDM calculation (taxi zone
// by stand and runway, else the airport default); 0 when none was calculated.
func effectiveTaxiMinutes(data *models.CdmData) int {
	if calculation := data.EffectiveCalculation(); calculation != nil && calculation.TaxiMinutes != nil {
		return *calculation.TaxiMinutes
	}
	return 0
}

// effectiveTaxiRunway is the runway the taxi time was calculated for, so the
// board can ignore it after a runway change until CDM recalculates.
func effectiveTaxiRunway(data *models.CdmData) string {
	if calculation := data.EffectiveCalculation(); calculation != nil {
		return valueOrEmpty(calculation.TaxiRunway)
	}
	return ""
}

func convertEcfmpRestrictions(restrictions []models.EcfmpRestriction) []frontendEvents.EcfmpRestrictionDTO {
	if len(restrictions) == 0 {
		return nil
	}
	result := make([]frontendEvents.EcfmpRestrictionDTO, 0, len(restrictions))
	for _, r := range restrictions {
		result = append(result, frontendEvents.EcfmpRestrictionDTO{
			MeasureID:   r.MeasureID,
			Ident:       r.Ident,
			Type:        r.Type,
			Reason:      r.Reason,
			Routes:      r.Routes,
			Destination: r.Destination,
			MaxLevel:    r.MaxLevel,
			MinLevel:    r.MinLevel,
			ExactLevels: r.ExactLevels,
			HasCtot:     r.HasCtot,
		})
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

func truncateFrontendClockValue(value string) string {
	if len(value) > 4 {
		return value[:4]
	}
	return value
}

func valueOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
