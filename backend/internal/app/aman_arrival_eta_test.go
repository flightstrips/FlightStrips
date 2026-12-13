package app

import (
	"context"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/compatibility"
	"FlightStrips/internal/models"
	"github.com/stretchr/testify/require"
)

type fakeArrivalETAStore struct {
	strips  []*models.Strip
	updates map[string]models.ArrivalETA
	batches int
}

func (s *fakeArrivalETAStore) List(context.Context, int32) ([]*models.Strip, error) {
	for i, strip := range s.strips {
		strip.ID = int32(i + 1)
	}
	return s.strips, nil
}

func (s *fakeArrivalETAStore) ProjectAMANArrivalETAs(_, _ context.Context, _ int32, _ string, _ aman.SequenceRevision, updates map[int32]models.ArrivalETA, _ func() time.Time) ([]string, bool, error) {
	s.batches++
	if s.updates == nil {
		s.updates = map[string]models.ArrivalETA{}
	}
	var changed []string
	for _, strip := range s.strips {
		if eta, ok := updates[strip.ID]; ok {
			s.updates[strip.Callsign] = eta
			strip.ArrivalETA = &eta
			if strip.EuroscopeSeenAt != nil {
				changed = append(changed, strip.Callsign)
			}
		}
	}
	return changed, false, nil
}

func runETAProjectionPass(t *testing.T, projection *amanArrivalETAProjection) bool {
	t.Helper()
	worked, _ := projection.projectNext(t.Context())
	return worked
}

func amanETAPrediction(teta, generated time.Time) *aman.Prediction {
	return &aman.Prediction{OperationalTETA: teta, GeneratedAt: generated, Publishable: true}
}

func TestAMANArrivalETAProjectionWritesMissingAndChangedETAs(t *testing.T) {
	now := time.Date(2026, time.November, 19, 12, 0, 0, 0, time.UTC)
	teta := now.Add(40 * time.Minute)
	seen := now
	store := &fakeArrivalETAStore{strips: []*models.Strip{
		{Callsign: "SAS123", EuroscopeSeenAt: &seen},
		{Callsign: "DLH4", ArrivalETA: &models.ArrivalETA{Time: teta, Source: compatibility.ArrivalETASource, CalculatedAt: now.Add(-time.Minute)}},
		{Callsign: "BAW9", ArrivalETA: &models.ArrivalETA{Time: teta, Source: "LIVE"}},
	}}
	var notified []string
	projection := newAMANArrivalETAProjection(aman.ModeAuthoritative, store, func() time.Time { return now }, func(_ context.Context, _ int32, callsign string) {
		notified = append(notified, callsign)
	})

	projection.enqueue(aman.AirportState{SessionID: 7, Airport: "EKCH", Flights: []aman.AMANFlight{
		{Callsign: "SAS123", Prediction: amanETAPrediction(teta, now)},
		// Same time and source with a newer GeneratedAt must not rewrite.
		{Callsign: "DLH4", Prediction: amanETAPrediction(teta, now)},
		// A legacy ETA is replaced by the AMAN projection.
		{Callsign: "BAW9", Prediction: amanETAPrediction(teta, now)},
		// Flights without a strip are ignored.
		{Callsign: "KLM1", Prediction: amanETAPrediction(teta, now)},
	}}, aman.TechnicalHealth{AuthorityAllowed: true})
	require.True(t, runETAProjectionPass(t, projection))

	require.Len(t, store.updates, 2)
	require.Equal(t, 1, store.batches)
	require.True(t, store.updates["SAS123"].Time.Equal(teta))
	require.Equal(t, compatibility.ArrivalETASource, store.updates["SAS123"].Source)
	require.Contains(t, store.updates, "BAW9")
	require.Equal(t, []string{"SAS123"}, notified)
}

func TestAMANArrivalETAProjectionLeavesFlightsWithoutPredictionToFallback(t *testing.T) {
	now := time.Date(2026, time.November, 19, 12, 0, 0, 0, time.UTC)
	teta := now.Add(20 * time.Minute)
	store := &fakeArrivalETAStore{strips: []*models.Strip{
		{Callsign: "SAS1", ArrivalETA: &models.ArrivalETA{Time: teta, Source: compatibility.ArrivalETASource, CalculatedAt: now.Add(-time.Hour)}},
		{Callsign: "SAS2", ArrivalETA: &models.ArrivalETA{Time: teta, Source: "LIVE", CalculatedAt: now}},
	}}
	projection := newAMANArrivalETAProjection(aman.ModeAuthoritative, store, func() time.Time { return now }, nil)

	projection.enqueue(aman.AirportState{SessionID: 7, Flights: []aman.AMANFlight{
		{Callsign: "SAS1", Prediction: amanETAPrediction(teta, now.Add(-compatibility.FreshFor-time.Minute))},
		{Callsign: "SAS2"},
	}}, aman.TechnicalHealth{AuthorityAllowed: true})
	projection.projectNext(t.Context())

	require.Empty(t, store.updates)
}

func TestAMANArrivalETAProjectionRefreshesUnchangedETABeforeItGoesStale(t *testing.T) {
	now := time.Date(2026, time.November, 19, 12, 0, 0, 0, time.UTC)
	teta := now.Add(20 * time.Minute)
	store := &fakeArrivalETAStore{strips: []*models.Strip{
		{Callsign: "SAS1", ArrivalETA: &models.ArrivalETA{Time: teta, Source: compatibility.ArrivalETASource, CalculatedAt: now.Add(-amanArrivalETARefreshAfter - time.Second)}},
	}}
	projection := newAMANArrivalETAProjection(aman.ModeAuthoritative, store, func() time.Time { return now }, nil)

	projection.enqueue(aman.AirportState{SessionID: 7, Flights: []aman.AMANFlight{
		{Callsign: "SAS1", Prediction: amanETAPrediction(teta, now)},
	}}, aman.TechnicalHealth{AuthorityAllowed: true})
	projection.projectNext(t.Context())

	require.Contains(t, store.updates, "SAS1")
	require.True(t, compatibility.IsFresh(&models.ArrivalETA{Time: store.updates["SAS1"].Time, Source: store.updates["SAS1"].Source, CalculatedAt: store.updates["SAS1"].CalculatedAt}, now))
}

func TestAMANArrivalETAProjectionRejectsOlderPublications(t *testing.T) {
	now := time.Date(2026, time.November, 19, 12, 0, 0, 0, time.UTC)
	newer, older := now.Add(30*time.Minute), now.Add(10*time.Minute)
	store := &fakeArrivalETAStore{strips: []*models.Strip{{Callsign: "SAS1"}}}
	projection := newAMANArrivalETAProjection(aman.ModeAuthoritative, store, func() time.Time { return now }, nil)
	healthy := aman.TechnicalHealth{AuthorityAllowed: true}

	projection.enqueue(aman.AirportState{SessionID: 7, Revision: 5, Flights: []aman.AMANFlight{
		{Callsign: "SAS1", Prediction: amanETAPrediction(newer, now)},
	}}, healthy)
	projection.projectNext(t.Context())
	require.True(t, store.strips[0].ArrivalETA.Time.Equal(newer))

	// An older revision resuming after the newer one has published.
	projection.enqueue(aman.AirportState{SessionID: 7, Revision: 4, Flights: []aman.AMANFlight{
		{Callsign: "SAS1", Prediction: amanETAPrediction(older, now.Add(-time.Minute))},
	}}, healthy)
	projection.projectNext(t.Context())
	require.True(t, store.strips[0].ArrivalETA.Time.Equal(newer), "an older revision must not overwrite the newer ETA")

	// The same revision republished with an older prediction is also ignored.
	projection.enqueue(aman.AirportState{SessionID: 7, Revision: 5, Flights: []aman.AMANFlight{
		{Callsign: "SAS1", Prediction: amanETAPrediction(older, now.Add(-time.Minute))},
	}}, healthy)
	projection.projectNext(t.Context())
	require.True(t, store.strips[0].ArrivalETA.Time.Equal(newer))
}

func TestAMANArrivalETAProjectionDoesNotWriteWhenAuthorityIsBlocked(t *testing.T) {
	now := time.Date(2026, time.November, 19, 12, 0, 0, 0, time.UTC)
	store := &fakeArrivalETAStore{strips: []*models.Strip{{Callsign: "SAS1"}}}
	projection := newAMANArrivalETAProjection(aman.ModeAuthoritative, store, func() time.Time { return now }, nil)

	projection.enqueue(aman.AirportState{SessionID: 7, Flights: []aman.AMANFlight{
		{Callsign: "SAS1", Prediction: amanETAPrediction(now.Add(time.Hour), now)},
	}}, aman.TechnicalHealth{AuthorityAllowed: false})
	require.False(t, runETAProjectionPass(t, projection))

	require.Empty(t, store.updates)
}

func TestAMANArrivalETAProjectionChecksFreshnessAfterQueueing(t *testing.T) {
	now := time.Now().UTC()
	store := &fakeArrivalETAStore{strips: []*models.Strip{{Callsign: "SAS1"}}}
	projection := newAMANArrivalETAProjection(aman.ModeAuthoritative, store, func() time.Time { return now }, nil)
	projection.enqueue(aman.AirportState{SessionID: 7, Flights: []aman.AMANFlight{
		{Callsign: "SAS1", Prediction: amanETAPrediction(now.Add(time.Hour), now)},
	}}, aman.TechnicalHealth{AuthorityAllowed: true})
	now = now.Add(compatibility.FreshFor + time.Second)

	require.True(t, runETAProjectionPass(t, projection))
	require.Empty(t, store.updates)
}

func TestAMANArrivalETAProjectionChecksCurrentAuthorityBeforeWriting(t *testing.T) {
	now := time.Now().UTC()
	store := &fakeArrivalETAStore{strips: []*models.Strip{{Callsign: "SAS1"}}}
	projection := newAMANArrivalETAProjection(aman.ModeAuthoritative, store, func() time.Time { return now }, nil)
	projection.authorityAllowed = func(ctx context.Context) bool {
		require.EqualValues(t, 7, aman.SessionID(ctx))
		return false
	}
	projection.enqueue(aman.AirportState{SessionID: 7, Flights: []aman.AMANFlight{
		{Callsign: "SAS1", Prediction: amanETAPrediction(now.Add(time.Hour), now)},
	}}, aman.TechnicalHealth{AuthorityAllowed: true})

	require.True(t, runETAProjectionPass(t, projection))
	require.Empty(t, store.updates)
}

func TestAMANArrivalETAProjectionSkipsAnIdenticalPredictionEvenNearExpiry(t *testing.T) {
	now := time.Now().UTC()
	generated := now.Add(-amanArrivalETARefreshAfter - time.Second)
	eta := now.Add(time.Hour)
	store := &fakeArrivalETAStore{strips: []*models.Strip{{Callsign: "SAS1", ArrivalETA: &models.ArrivalETA{
		Time: eta, Source: compatibility.ArrivalETASource, CalculatedAt: generated,
	}}}}
	projection := newAMANArrivalETAProjection(aman.ModeAuthoritative, store, func() time.Time { return now }, nil)
	projection.enqueue(aman.AirportState{SessionID: 7, Flights: []aman.AMANFlight{
		{Callsign: "SAS1", Prediction: amanETAPrediction(eta, generated)},
	}}, aman.TechnicalHealth{AuthorityAllowed: true})

	require.True(t, runETAProjectionPass(t, projection))
	require.Zero(t, store.batches)
}
