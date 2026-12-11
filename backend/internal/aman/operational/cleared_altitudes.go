package operational

import (
	"context"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/holdingclearance"
)

type ClearedAltitudeSource interface {
	LoadDedicatedClearedAltitudes(context.Context, string) ([]aman.HoldingClearanceFact, error)
}

func (s *Service) persistedClearedAltitudes(ctx context.Context, airport string) (map[aman.Callsign]aman.HoldingClearanceFact, error) {
	if s.deps.ClearedAltitudes == nil || aman.SessionID(ctx) <= 0 {
		return nil, nil
	}
	facts, err := s.deps.ClearedAltitudes.LoadDedicatedClearedAltitudes(ctx, airport)
	if err != nil {
		return nil, err
	}
	byCallsign := make(map[aman.Callsign]aman.HoldingClearanceFact, len(facts))
	for _, fact := range facts {
		byCallsign[fact.Callsign] = fact
	}
	return byCallsign, nil
}

func applySavedClearedAltitude(flight *aman.AMANFlight, fact aman.HoldingClearanceFact, latest aman.FlightObservation, now time.Time) {
	if !fact.StripRevision.Known() || flight.State == aman.StateLanded || flight.State == aman.StateRemoved {
		return
	}
	fact.ObservedAt = now
	clearance := holdingclearance.NormalizeStripFact(fact)
	// A strip update unrelated to the cleared level can advance the row
	// version without superseding the saved clearance.
	if clearance.ConflictsWithNewerCFL(&latest) {
		return
	}
	if applied, _ := holdingclearance.ApplyStripFact(flight, clearance, true, now); applied && flight.LatestObservation != nil {
		observation := *flight.LatestObservation
		applySavedAltitudeToObservation(&observation, fact)
		flight.LatestObservation = &observation
	}
}

func applySavedAltitudeToObservation(observation *aman.FlightObservation, fact aman.HoldingClearanceFact) {
	if fact.StripRevision.Known() && fact.Destination == observation.Destination &&
		!fact.StripRevision.IsOlderThan(observation.ClearedAltitudeStripRevision) {
		observation.ClearedAltitude = clearedAltitude(fact.ClearedAltitude)
		observation.ClearedAltitudeStripRevision = fact.StripRevision
	}
}
