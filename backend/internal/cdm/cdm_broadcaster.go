package cdm

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	euroscopeEvents "FlightStrips/pkg/events/euroscope"
	frontendEvents "FlightStrips/pkg/events/frontend"
	"FlightStrips/pkg/helpers"
)

type CdmBroadcaster struct {
	service *Service
}

type cdmSnapshot struct {
	TaxiMinutes int
	TaxiRunway  string

	Eobt, Tobt, Tsat, Ctot, CtotSource, Ttot, Asat, Asrt, Tsac, Aobt, Status, DeicePlatform, MostPenalizingAirspace, EcfmpID, TobtSetBy, TobtConfirmedBy, Phase string
	EcfmpRestrictionsJSON                                                                                                                                       string
	TobtAutoSynced, TobtManuallyConfirmed, DeicePlatformAcknowledged, StartupGiven                                                                              bool
}

func (c *CdmBroadcaster) broadcastIfChanged(session int32, callsign string, before, after cdmSnapshot) {
	s := c.service
	if before == after {
		return
	}

	cdmData := &models.CdmData{
		Eobt:                      stringPointerIfPresent(after.Eobt),
		Tobt:                      stringPointerIfPresent(after.Tobt),
		Tsat:                      stringPointerIfPresent(after.Tsat),
		Ttot:                      stringPointerIfPresent(after.Ttot),
		Ctot:                      stringPointerIfPresent(after.Ctot),
		CtotSource:                stringPointerIfPresent(after.CtotSource),
		Aobt:                      stringPointerIfPresent(after.Aobt),
		StartupGiven:              after.StartupGiven,
		Asat:                      stringPointerIfPresent(after.Asat),
		Asrt:                      stringPointerIfPresent(after.Asrt),
		Tsac:                      stringPointerIfPresent(after.Tsac),
		Status:                    stringPointerIfPresent(after.Status),
		DeicePlatform:             stringPointerIfPresent(after.DeicePlatform),
		DeicePlatformAcknowledged: after.DeicePlatformAcknowledged,
		MostPenalizingAirspace:    stringPointerIfPresent(after.MostPenalizingAirspace),
		EcfmpID:                   stringPointerIfPresent(after.EcfmpID),
		Phase:                     stringPointerIfPresent(after.Phase),
	}
	if before.EcfmpRestrictionsJSON != after.EcfmpRestrictionsJSON {
		storedData, err := s.stripRepo.GetCdmDataForCallsign(context.Background(), session, callsign)
		if err == nil && storedData != nil {
			cdmData.EcfmpRestrictions = storedData.EcfmpRestrictions
		}
	}
	event := shared.BuildFrontendCdmDataEvent(callsign, cdmData)
	event.TaxiMinutes, event.TaxiRunway = after.TaxiMinutes, after.TaxiRunway
	s.publisher.SendCdmUpdates(session, []frontendEvents.CdmDataEvent{event})

	data, err := s.stripRepo.GetCdmDataForCallsign(context.Background(), session, callsign)
	if err == nil {
		s.euroscopeHub.BroadcastCdmUpdates(session, []euroscopeEvents.CdmUpdateEvent{shared.BuildEuroscopeCdmUpdateEvent(callsign, data)})
	}
}

func (c *CdmBroadcaster) persistCdmUpdate(ctx context.Context, session int32, callsign string, before cdmSnapshot, updated *models.CdmData) error {
	s := c.service
	if _, human := shared.HumanCommand(ctx); human {
		strip, err := s.stripRepo.GetByCallsign(ctx, session, callsign)
		if err != nil {
			return err
		}
		if err := s.captureViffAuthority(ctx, session, strip, updated); err != nil {
			return err
		}
	}
	rows, err := s.stripRepo.SetCdmData(ctx, session, callsign, updated.Normalize())
	if err != nil {
		return err
	}
	if rows == 0 {
		// Sync work can outlive a strip that was removed concurrently.
		return nil
	}
	if rows != 1 {
		return fmt.Errorf("failed to persist CDM data for %s session %d", callsign, session)
	}
	s.broadcastIfChanged(session, callsign, before, snapshotCdm(updated))
	return nil
}

func (c *CdmBroadcaster) persistCdmUpdateSilently(ctx context.Context, session int32, callsign string, updated *models.CdmData) error {
	s := c.service
	rows, err := s.stripRepo.SetCdmData(ctx, session, callsign, updated.Normalize())
	if err != nil {
		return err
	}
	if rows == 0 {
		return nil
	}
	if rows != 1 {
		return fmt.Errorf("failed to persist CDM data for %s session %d", callsign, session)
	}
	return nil
}

func snapshotCdm(data *models.CdmData) cdmSnapshot {
	if data == nil {
		return cdmSnapshot{}
	}
	ecfmpJSON, _ := json.Marshal(data.EcfmpRestrictions)
	var minutes int
	var runway string
	if calc := data.Calculation; calc != nil {
		minutes, runway = helpers.ValueOrDefault(calc.TaxiMinutes), helpers.ValueOrDefault(calc.TaxiRunway)
	}
	return cdmSnapshot{
		TaxiMinutes: minutes, TaxiRunway: runway,
		Eobt:                      truncateCDMClockValue(helpers.ValueOrDefault(data.Eobt)),
		Tobt:                      truncateCDMClockValue(helpers.ValueOrDefault(data.Tobt)),
		Tsat:                      truncateCDMClockValue(helpers.ValueOrDefault(data.Tsat)),
		Ctot:                      truncateCDMClockValue(helpers.ValueOrDefault(data.Ctot)),
		CtotSource:                helpers.ValueOrDefault(data.CtotSource),
		Ttot:                      truncateCDMClockValue(helpers.ValueOrDefault(data.Ttot)),
		Asat:                      truncateCDMClockValue(helpers.ValueOrDefault(data.Asat)),
		Asrt:                      truncateCDMClockValue(helpers.ValueOrDefault(data.Asrt)),
		Tsac:                      helpers.ValueOrDefault(data.Tsac),
		Aobt:                      truncateCDMClockValue(helpers.ValueOrDefault(data.Aobt)),
		StartupGiven:              data.StartupGiven,
		Status:                    helpers.ValueOrDefault(data.Status),
		DeicePlatform:             helpers.ValueOrDefault(data.DeicePlatform),
		DeicePlatformAcknowledged: data.DeicePlatformAcknowledged,
		MostPenalizingAirspace:    helpers.ValueOrDefault(data.MostPenalizingAirspace),
		EcfmpID:                   helpers.ValueOrDefault(data.EcfmpID),
		TobtSetBy:                 helpers.ValueOrDefault(data.TobtSetBy),
		TobtConfirmedBy:           helpers.ValueOrDefault(data.TobtConfirmedBy),
		Phase:                     helpers.ValueOrDefault(data.Phase),
		EcfmpRestrictionsJSON:     string(ecfmpJSON),
		TobtAutoSynced:            data.TobtAutoSynced,
		TobtManuallyConfirmed:     data.TobtManuallyConfirmed,
	}
}

func stringPointerIfPresent(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	result := value
	return &result
}
