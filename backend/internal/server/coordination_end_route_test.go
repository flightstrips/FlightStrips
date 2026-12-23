package server

import (
	"FlightStrips/internal/models"
	"FlightStrips/internal/services"
	"FlightStrips/internal/testutil"
	pkgModels "FlightStrips/pkg/models"
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Edits made while a transfer is open must not retarget it, but they have to
// reach the next owner as soon as the transfer ends without being accepted.
func TestEndingTransferWithoutAcceptanceAppliesPendingRouteChange(t *testing.T) {
	apron := frequencyForPosition(t, "EKCH_AA_GND")
	groundWest := frequencyForPosition(t, "EKCH_GW_TWR")
	groundEast := frequencyForPosition(t, "EKCH_GE_TWR")
	towerWest := frequencyForPosition(t, "EKCH_D_TWR")
	towerEast := frequencyForPosition(t, "EKCH_A_TWR")
	delivery := frequencyForPosition(t, "EKCH_CL_DEL")

	edits := []struct {
		name   string
		owner  string
		edit   func(*models.Strip)
		before []string
		after  []string
	}{
		{
			"stand", delivery, func(strip *models.Strip) { strip.Stand = stringPtr("G105") },
			[]string{apron, groundWest, towerWest}, []string{groundEast, groundWest, towerEast},
		},
		{
			"runway", apron, func(strip *models.Strip) { strip.Runway = stringPtr("22L") },
			[]string{groundWest, towerWest}, []string{towerEast},
		},
	}
	endings := []struct {
		name       string
		tagRequest bool
		end        func(*services.StripService, *models.Coordination) error
	}{
		{"reject", false, func(svc *services.StripService, coord *models.Coordination) error {
			return svc.RejectCoordination(context.Background(), 42, "SAS909", coord.ToPosition)
		}},
		{"cancel", false, func(svc *services.StripService, coord *models.Coordination) error {
			return svc.CancelCoordinationTransfer(context.Background(), 42, "SAS909", coord.FromPosition)
		}},
		{"decline tag request", true, func(svc *services.StripService, coord *models.Coordination) error {
			return svc.CancelCoordinationTransfer(context.Background(), 42, "SAS909", coord.FromPosition)
		}},
	}

	for _, edit := range edits {
		for _, ending := range endings {
			t.Run(edit.name+"/"+ending.name, func(t *testing.T) {
				ctx := context.Background()
				strip := &models.Strip{
					ID: 7, Session: 42, Callsign: "SAS909", Origin: "EKCH", Destination: "EKYT",
					Runway: stringPtr("22R"), Stand: stringPtr("C35"), Owner: stringPtr(edit.owner),
				}
				var coord *models.Coordination
				pending := func() (*models.Coordination, error) {
					if coord == nil {
						return nil, pgx.ErrNoRows
					}
					return coord, nil
				}
				hub := &testutil.MockFrontendHub{}
				stripRepo := &testutil.MockStripRepository{
					GetByCallsignFn: func(context.Context, int32, string) (*models.Strip, error) {
						current := *strip
						return &current, nil
					},
					SetRouteStateFn: func(_ context.Context, _ int32, _ string, next []string, display *models.NextDisplay, sectors []string) error {
						strip.NextOwners, strip.NextDisplay, strip.RouteSectors = next, display, sectors
						return nil
					},
				}
				coordRepo := &testutil.MockCoordinationRepository{
					GetByStripIDFn:       func(context.Context, int32, int32) (*models.Coordination, error) { return pending() },
					GetByStripCallsignFn: func(context.Context, int32, string) (*models.Coordination, error) { return pending() },
					DeleteFn:             func(context.Context, int32) error { coord = nil; return nil },
				}
				srv := &Server{
					workflows: testWorkflows, frontendHub: hub, stripRepo: stripRepo, coordRepo: coordRepo,
					sessionRepo: &testutil.MockSessionRepository{GetByIDFn: func(context.Context, int32) (*models.Session, error) {
						return &models.Session{ID: 42, Airport: "EKCH", ActiveRunways: pkgModels.ActiveRunways{DepartureRunways: []string{"22R", "22L"}}}, nil
					}},
					sectorRepo: &testutil.MockSectorOwnerRepository{ListBySessionFn: func(context.Context, int32) ([]*models.SectorOwner, error) {
						return []*models.SectorOwner{
							{Sector: []string{"SQ"}, Position: delivery},
							{Sector: []string{"AA", "AD"}, Position: apron},
							{Sector: []string{"GW", "GWD"}, Position: groundWest},
							{Sector: []string{"GE", "GED"}, Position: groundEast},
							{Sector: []string{"TW"}, Position: towerWest},
							{Sector: []string{"TE"}, Position: towerEast},
						}, nil
					}},
					controllerRepo: &testutil.MockControllerRepository{ListFn: func(context.Context, int32) ([]*models.Controller, error) { return nil, nil }},
				}
				svc := services.NewStripService(stripRepo, services.WithAirportWorkflows(testWorkflows))
				svc.SetFrontendHub(hub)
				svc.SetCoordinationRepo(coordRepo)
				svc.SetRouteRecalculator(srv)

				require.NoError(t, srv.UpdateRouteForStripContext(ctx, strip.Callsign, 42, false))
				require.Equal(t, edit.before, strip.NextOwners)
				coord = &models.Coordination{ID: 5, Session: 42, StripID: strip.ID, FromPosition: edit.owner, ToPosition: edit.before[0], IsTagRequest: ending.tagRequest}

				edit.edit(strip)
				require.NoError(t, srv.UpdateRouteForStripContext(ctx, strip.Callsign, 42, true))
				assert.Equal(t, edit.before, strip.NextOwners, "an open transfer keeps its target")
				assert.Empty(t, hub.OwnersUpdates)

				require.NoError(t, ending.end(svc, coord))
				require.Len(t, hub.CoordinationRejects, 1)
				require.Len(t, hub.OwnersUpdates, 1, "clients receive the recalculated route")
				assert.Equal(t, edit.after, strip.NextOwners, "the route is stored for reconnecting clients")
				update := hub.OwnersUpdates[0]
				assert.Equal(t, edit.after, update.NextOwners)
				assert.Equal(t, edit.owner, update.Owner)
				require.NotNil(t, update.NextDisplay)
				assert.Equal(t, edit.after[0], update.NextDisplay.Frequency)
				assert.Equal(t, strip.NextDisplay, update.NextDisplay)
			})
		}
	}
}
