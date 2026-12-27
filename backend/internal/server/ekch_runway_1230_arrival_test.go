package server

import (
	"context"
	"strings"
	"testing"

	"FlightStrips/internal/config"
	"FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	"FlightStrips/internal/testutil"
	pkgModels "FlightStrips/pkg/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var ekchArrivalStaff = map[string]string{"TE": "EKCH_A_TWR", "GWA": "EKCH_GW_TWR", "AA": "EKCH_AA_GND"}

// Points along the 12/30 centreline and beside it. The half nearest the 12
// threshold lies in the ground west region.
var ekch1230Positions = map[string][2]float64{
	"airborne":            {55.70, 12.40},
	"runway, west half":   {55.6247, 12.6379},
	"runway, east half":   {55.6162, 12.6607},
	"vacated in the west": {55.6240, 12.6300},
	"apron":               {55.6290, 12.6480},
}

func TestEKCHRunway1230TestPositionsLieInTheExpectedRegions(t *testing.T) {
	for name, want := range map[string]string{
		"runway, west half": "GROUND_WEST", "runway, east half": "TOWER_EAST",
		"vacated in the west": "GROUND_WEST", "apron": "APRON_NORTH",
	} {
		point := ekch1230Positions[name]
		region, err := config.GetRegionForPosition(point[0], point[1])
		require.NoError(t, err, name)
		assert.Equal(t, want, region.Name, name)
	}
	_, err := config.GetRegionForPosition(ekch1230Positions["airborne"][0], ekch1230Positions["airborne"][1])
	assert.ErrorIs(t, err, config.ErrUnsupportedRegion)
}

func ekchArrivalSession(landing, departing string) *models.Session {
	return &models.Session{ID: 42, Airport: "EKCH", ActiveRunways: pkgModels.ActiveRunways{
		ArrivalRunways: []string{landing}, DepartureRunways: []string{departing},
	}}
}

func ekchArrivalStrip(runway, stand, bay, position string) *models.Strip {
	point := ekch1230Positions[position]
	strip := &models.Strip{
		ID: 7, Session: 42, Callsign: "SAS123", Origin: "ESSA", Destination: "EKCH", Bay: bay,
		Runway: handoverStringPtr(runway), PositionLatitude: &point[0], PositionLongitude: &point[1],
	}
	if stand != "" {
		strip.Stand = handoverStringPtr(stand)
	}
	return strip
}

func ekchOwnersFor(t *testing.T, sectors []string) []string {
	t.Helper()
	owners := make([]string, 0, len(sectors))
	for _, sector := range sectors {
		owners = append(owners, frequencyForPosition(t, ekchArrivalStaff[sector]))
	}
	return owners
}

func ekchArrivalOwners(t *testing.T, session *models.Session, positions ...string) []*models.SectorOwner {
	t.Helper()
	if len(positions) == 0 {
		positions = []string{"EKCH_AA_GND", "EKCH_SP_GND", "EKCH_AD_GND", "EKCH_GW_TWR", "EKCH_GE_TWR", "EKCH_D_TWR", "EKCH_A_TWR"}
	}
	return ekchSectorOwners(ekchPositions(t, positions...), session.ActiveRunways.GetAllActiveRunways())
}

var ekch1230ArrivalRoutes = []struct {
	runway string
	stands []string
	route  []string
}{
	{"12", []string{""}, []string{"TE"}},
	{"12", []string{"A4", "A12", "A34", "B4", "C35", "D1", "E20", "F1", "H101"}, []string{"TE", "GWA", "AA"}},
	{"12", []string{"G15", "G19", "G110", "G137"}, []string{"TE", "GWA"}},
	{"12", []string{"W1", "RI", "RII", "RIII"}, []string{"TE", "GWA", "AA", "GWA"}},
	{"12", []string{"104", "262", "273", "273-1", "303"}, []string{"TE", "GWA"}},
	{"30", []string{""}, []string{"TE"}},
	{"30", []string{"A4", "A12", "A34", "B4", "C35", "D1", "E20", "F1", "H101"}, []string{"TE", "AA"}},
	{"30", []string{"G15", "G19", "G110", "G137"}, []string{"TE", "AA", "GWA"}},
	{"30", []string{"W1", "RI", "RII", "RIII"}, []string{"TE", "GWA"}},
	{"30", []string{"104", "262", "273", "273-1", "303"}, []string{"TE", "GWA"}},
}

func TestEKCHRunway1230ArrivalRoutes(t *testing.T) {
	for _, test := range ekch1230ArrivalRoutes {
		for _, departing := range []string{"12", "30", "22R"} {
			session := ekchArrivalSession(test.runway, departing)
			owners := ekchArrivalOwners(t, session)
			for _, stand := range test.stands {
				t.Run(strings.Join([]string{"landing", test.runway, "departing", departing, "stand", stand}, " "), func(t *testing.T) {
					strip := ekchArrivalStrip(test.runway, stand, shared.BAY_FINAL, "airborne")
					state, updated, err := computeRouteStateForStrip(strip, session, owners, routeRadioState{})
					require.NoError(t, err)
					require.True(t, updated)
					assert.Equal(t, test.route, state.RouteSectors)
					assert.Equal(t, ekchOwnersFor(t, test.route), state.NextOwners)
				})
			}
		}
	}
}

// The tower keeps the strip until it hands it over, wherever the aircraft is.
func TestEKCHRunway1230ArrivalKeepsNextControllerWhileTowerHasIt(t *testing.T) {
	stages := []struct{ bay, position string }{
		{shared.BAY_FINAL, "airborne"},
		{shared.BAY_RWY_ARR, "runway, west half"},
		{shared.BAY_RWY_ARR, "runway, east half"},
		{shared.BAY_TWY_ARR, "vacated in the west"},
		{shared.BAY_TWY_ARR, "runway, east half"},
	}
	for _, test := range ekch1230ArrivalRoutes {
		if test.stands[0] == "" {
			continue
		}
		session := ekchArrivalSession(test.runway, "22R")
		owners := ekchArrivalOwners(t, session)
		tower := frequencyForPosition(t, "EKCH_A_TWR")
		for _, stage := range stages {
			t.Run(strings.Join([]string{test.runway, test.stands[0], stage.bay, stage.position}, " "), func(t *testing.T) {
				strip := ekchArrivalStrip(test.runway, test.stands[0], stage.bay, stage.position)
				strip.Owner = &tower
				state, _, err := computeRouteStateForStrip(strip, session, owners, routeRadioState{})
				require.NoError(t, err)
				assert.Equal(t, ekchOwnersFor(t, test.route[1:]), state.NextOwners)
				require.NotNil(t, state.NextDisplay)
				assert.Equal(t, state.NextOwners[0], state.NextDisplay.Frequency)
			})
		}
	}
}

// Ground west has a West stand arrival twice when landing 12.
func TestEKCHRunway12ArrivalToWestStandPassesGroundWestTwice(t *testing.T) {
	session := ekchArrivalSession("12", "22R")
	owners := ekchArrivalOwners(t, session)
	tower, ground, apron := frequencyForPosition(t, "EKCH_A_TWR"), frequencyForPosition(t, "EKCH_GW_TWR"), frequencyForPosition(t, "EKCH_AA_GND")
	for _, test := range []struct {
		name, owner string
		previous    []string
		want        []string
	}{
		{"tower", tower, nil, []string{ground, apron, ground}},
		{"ground west first", ground, []string{tower}, []string{apron, ground}},
		{"ground west after freeing and assuming again", ground, []string{tower, ground}, []string{apron, ground}},
		{"apron", apron, []string{tower, ground}, []string{ground}},
		{"ground west again", ground, []string{tower, ground, apron}, []string{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			strip := ekchArrivalStrip("12", "W1", shared.BAY_TWY_ARR, "vacated in the west")
			strip.Owner, strip.PreviousOwners = &test.owner, test.previous
			state, _, err := computeRouteStateForStrip(strip, session, owners, routeRadioState{})
			require.NoError(t, err)
			assert.Equal(t, test.want, state.NextOwners)
		})
	}
}

func TestEKCHRunway1230ArrivalSkipsStepsOfTheSamePosition(t *testing.T) {
	apron, tower := frequencyForPosition(t, "EKCH_AA_GND"), frequencyForPosition(t, "EKCH_A_TWR")
	// Without ground positions the tower also works GW.
	for _, test := range []struct {
		runway, stand string
		want          []string
	}{
		{"12", "A12", []string{apron}},
		{"12", "G120", []string{}},
		{"12", "W1", []string{apron, tower}},
		{"30", "A12", []string{apron}},
		{"30", "G120", []string{apron, tower}},
		{"30", "W1", []string{}},
	} {
		t.Run(test.runway+" "+test.stand, func(t *testing.T) {
			session := ekchArrivalSession(test.runway, test.runway)
			owners := ekchArrivalOwners(t, session, "EKCH_AA_GND", "EKCH_A_TWR")
			strip := ekchArrivalStrip(test.runway, test.stand, shared.BAY_RWY_ARR, "runway, west half")
			strip.Owner = &tower
			state, _, err := computeRouteStateForStrip(strip, session, owners, routeRadioState{})
			require.NoError(t, err)
			assert.Equal(t, test.want, state.NextOwners)
		})
	}
}

// Without an owner on the route, only the position says how far a vacated
// arrival has come. Until it vacates, the tower is still to receive it; after
// that the tower must not come back, wherever the aircraft is.
func TestEKCHRunway1230ArrivalOwnedOutsideTheRoute(t *testing.T) {
	delivery := frequencyForPosition(t, "EKCH_CL_DEL")
	for _, test := range []struct {
		runway, stand, bay, position string
		want                         []string
	}{
		{"12", "A12", shared.BAY_RWY_ARR, "runway, west half", []string{"TE", "GWA", "AA"}},
		{"12", "A12", shared.BAY_TWY_ARR, "vacated in the west", []string{"GWA", "AA"}},
		{"12", "A12", shared.BAY_TWY_ARR, "runway, east half", []string{"GWA", "AA"}},
		{"12", "A12", shared.BAY_TWY_ARR, "apron", []string{"AA"}},
		{"12", "G120", shared.BAY_TWY_ARR, "apron", []string{"GWA"}},
		{"30", "A12", shared.BAY_RWY_ARR, "runway, west half", []string{"TE", "AA"}},
		{"30", "A12", shared.BAY_TWY_ARR, "vacated in the west", []string{"AA"}},
		{"30", "A12", shared.BAY_TWY_ARR, "airborne", []string{"AA"}},
		{"30", "G120", shared.BAY_TWY_ARR, "apron", []string{"AA", "GWA"}},
		{"30", "G120", shared.BAY_TWY_ARR, "vacated in the west", []string{"GWA"}},
		{"30", "W1", shared.BAY_TWY_ARR, "apron", []string{"GWA"}},
	} {
		for _, owner := range []*string{nil, &delivery} {
			t.Run(strings.Join([]string{test.runway, test.stand, test.bay, test.position}, " "), func(t *testing.T) {
				session := ekchArrivalSession(test.runway, "22R")
				strip := ekchArrivalStrip(test.runway, test.stand, test.bay, test.position)
				strip.Owner = owner
				state, _, err := computeRouteStateForStrip(strip, session, ekchArrivalOwners(t, session), routeRadioState{})
				require.NoError(t, err)
				assert.Equal(t, ekchOwnersFor(t, test.want), state.NextOwners)
				assert.Equal(t, "TE", state.RouteSectors[0], "the complete route is still published")
			})
		}
	}
}

// The tower can hand a runway 30 arrival that vacates west to ground west,
// which is not on the route to a terminal stand. APRON ARR still follows.
func TestEKCHRunway30ArrivalHandedToGroundWestContinuesToApron(t *testing.T) {
	session := ekchArrivalSession("30", "22R")
	strip := ekchArrivalStrip("30", "A12", shared.BAY_TWY_ARR, "vacated in the west")
	strip.Owner = handoverStringPtr(frequencyForPosition(t, "EKCH_GW_TWR"))
	strip.PreviousOwners = []string{frequencyForPosition(t, "EKCH_A_TWR")}

	state, _, err := computeRouteStateForStrip(strip, session, ekchArrivalOwners(t, session), routeRadioState{})

	require.NoError(t, err)
	assert.Equal(t, ekchOwnersFor(t, []string{"AA"}), state.NextOwners)
}

// The assigned runway selects the route when it differs from the session's.
func TestEKCHRunway1230ArrivalFollowsTheAssignedRunway(t *testing.T) {
	session := ekchArrivalSession("12", "22R")
	strip := ekchArrivalStrip("30", "A12", shared.BAY_FINAL, "airborne")
	state, _, err := computeRouteStateForStrip(strip, session, ekchArrivalOwners(t, session), routeRadioState{})
	require.NoError(t, err)
	assert.Equal(t, []string{"TE", "AA"}, state.RouteSectors)
}

// The recalculated route is stored for reconnecting clients and sent to every
// client of the session.
func TestEKCHRunway1230ArrivalRouteIsStoredAndPublished(t *testing.T) {
	session := ekchArrivalSession("30", "22R")
	strip := ekchArrivalStrip("30", "G120", shared.BAY_RWY_ARR, "runway, west half")
	strip.Owner = handoverStringPtr(frequencyForPosition(t, "EKCH_A_TWR"))
	owners := ekchArrivalOwners(t, session)
	hub := &testutil.MockFrontendHub{}
	var stored []string
	srv := &Server{
		workflows:   testWorkflows,
		frontendHub: hub,
		stripRepo: &testutil.MockStripRepository{
			ListFn: func(context.Context, int32) ([]*models.Strip, error) { return []*models.Strip{strip}, nil },
			SetRouteStateFn: func(_ context.Context, _ int32, _ string, next []string, _ *models.NextDisplay, _ []string) error {
				stored = next
				return nil
			},
		},
		sessionRepo: &testutil.MockSessionRepository{GetByIDFn: func(context.Context, int32) (*models.Session, error) { return session, nil }},
		sectorRepo:  &testutil.MockSectorOwnerRepository{ListBySessionFn: func(context.Context, int32) ([]*models.SectorOwner, error) { return owners, nil }},
	}

	require.NoError(t, srv.UpdateRoutesForSession(42, true))

	want := ekchOwnersFor(t, []string{"AA", "GWA"})
	assert.Equal(t, want, stored)
	require.Len(t, hub.OwnersUpdates, 1)
	assert.Equal(t, want, hub.OwnersUpdates[0].NextOwners)
}
