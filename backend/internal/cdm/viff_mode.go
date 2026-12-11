package cdm

import (
	"context"
	"strings"

	"FlightStrips/internal/models"
)

// viffCtotOnly reports whether a departure airport exchanges only AOBT/ATOT
// milestones and CTOTs with vIFF (services.cdm.config.viff: ctot_only). Such an
// airport never registers FlightStrips as its vIFF CDM master and never exports
// TOBT, TSAT, TTOT, REA or TOBT requests.
func (s *Service) viffCtotOnly(airport string) bool {
	store, ok := s.configProvider.(*CdmConfigStore)
	if !ok || strings.TrimSpace(airport) == "" {
		return false
	}
	config := store.DefaultConfigForAirport(airport)
	return config != nil && config.ViffCtotOnly
}

func (s *Service) anyViffCtotOnly() bool {
	store, ok := s.configProvider.(*CdmConfigStore)
	if !ok {
		return false
	}
	for _, input := range store.airportInputs {
		if input.Config != nil && input.Config.ViffCtotOnly {
			return true
		}
	}
	return false
}

// viffCtotOnlyFlight applies viffCtotOnly to a flight's departure airport,
// falling back to the session's airport when the strip is unknown.
func (s *Service) viffCtotOnlyFlight(session int32, strip *models.Strip) bool {
	if strip != nil && strings.TrimSpace(strip.Origin) != "" {
		return s.viffCtotOnly(strip.Origin)
	}
	// Most deployments have no ctot_only airport: skip the session lookup.
	if session == 0 || s.sessionRepo == nil || !s.anyViffCtotOnly() {
		return false
	}
	current, err := s.sessionRepo.GetByID(context.Background(), session)
	return err == nil && current != nil && s.viffCtotOnly(current.Airport)
}

// syncCtotOnlyFlight takes only the CTOT from a vIFF row. A ctot_only airport
// does not answer TOBT requests, so they are dropped before the merge.
func (c *SyncService) syncCtotOnlyFlight(ctx context.Context, session *models.Session, row IFPSData, flight *models.CdmData, nextCtot, nextCtotSource string) (*models.CdmData, error) {
	s := c.service
	row.ReqTOBT = ""
	row.CDMData.ReqTOBT = ""
	row.CDMData.ReqTOBTType = ""
	current, needsRecalculate, err := s.mergeMasterViffFlight(ctx, session.ID, row.Callsign, flight, row, nextCtot, nextCtotSource)
	if err != nil {
		return nil, err
	}
	if needsRecalculate {
		s.TriggerRecalculate(ctx, session.ID, session.Airport)
	}
	return current, nil
}
