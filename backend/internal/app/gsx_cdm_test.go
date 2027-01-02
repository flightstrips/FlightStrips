package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	appconfig "FlightStrips/internal/config"
	"FlightStrips/internal/models"
	"FlightStrips/internal/repository"

	"github.com/stretchr/testify/require"
)

type gsxSessions struct{ repository.SessionRepository }

func (gsxSessions) GetByNameAndAirport(_ context.Context, name, airport string) (*models.Session, error) {
	return &models.Session{ID: 1, Name: name, Airport: airport}, nil
}

type gsxStrips struct{ repository.StripRepository }

func (gsxStrips) GetByCallsign(context.Context, int32, string) (*models.Strip, error) {
	tobt := "1015"
	return &models.Strip{Callsign: "SAS1402", Origin: "EKCH", CdmData: &models.CdmData{Tobt: &tobt}}, nil
}

func TestShippedAirportsPublishGSXTimesOnlyForEKCH(t *testing.T) {
	root, err := filepath.Abs("../../..")
	require.NoError(t, err)
	definitions, err := appconfig.LoadAirportFiles(appconfig.ProductionAirportCatalog(), []string{
		"backend/config/airports/ekch.airport.yaml", "backend/config/airports/ekbi.airport.yaml", "backend/config/airports/ekyt.airport.yaml",
	}, appconfig.AirportLoadOptions{RepositoryRoot: root, GSXEnabled: true,
		DeploymentServices: map[string]bool{"stand_assignment": true, "cdm": true, "text_pilot": true},
		LookupEnv:          func(string) (string, bool) { return "backend/config/test/ICAO_Aircraft.json", true }})
	require.NoError(t, err)

	store := configureCDMInputs(Config{Airports: definitions})
	require.True(t, store.IsCdmMaster("EKCH"))
	require.False(t, store.IsCdmMaster("EKBI"))
	require.False(t, store.IsCdmMaster("EKYT"))
}

func TestGSXTimesAreServedOnlyWhenTheFeedIsEnabled(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		handler := buildHandler(buildHandlerConfig{
			enableGSXStandFeed: enabled, sessionRepo: gsxSessions{}, stripRepo: gsxStrips{},
			isCdmMaster: func(airport string) bool { return airport == "EKCH" },
		})
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/gsx/cdm?callsign=SAS1402&icao=EKCH", nil))

		if !enabled {
			require.Equal(t, http.StatusNotFound, recorder.Code)
			continue
		}
		require.Equal(t, http.StatusOK, recorder.Code)
		require.JSONEq(t, `{"tobt":"1015","tsat":null,"ctot":null}`, recorder.Body.String())
	}
}
