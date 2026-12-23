package server

import (
	"strings"
	"testing"

	"FlightStrips/internal/config"
	"FlightStrips/internal/models"
	pkgModels "FlightStrips/pkg/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func ekchPositions(t *testing.T, names ...string) []*config.Position {
	t.Helper()
	positions := make([]*config.Position, 0, len(names))
	for _, name := range names {
		position, err := config.GetPositionByName(name)
		require.NoError(t, err)
		positions = append(positions, position)
	}
	return positions
}

func ekchSectorOwners(positions []*config.Position, active []string) []*models.SectorOwner {
	owners := make([]*models.SectorOwner, 0)
	for frequency, sectors := range config.GetControllerSectors(positions, active) {
		owner := &models.SectorOwner{Position: frequency}
		for _, sector := range sectors {
			owner.Sector = append(owner.Sector, sector.KeyOrName())
		}
		owners = append(owners, owner)
	}
	return owners
}

// Runway 12/30 belongs to TE. TW is only in use when 22R is also active.
func TestEKCHRunway1230TowerStaffing(t *testing.T) {
	const aTower, dTower = "EKCH_A_TWR", "EKCH_D_TWR"
	tests := []struct {
		name               string
		arrival, departure string
		online             []string
		wantTE, wantTW     string
	}{
		{"12/12", "12", "12", []string{aTower, dTower}, aTower, ""},
		{"30/30", "30", "30", []string{aTower, dTower}, aTower, ""},
		{"12/12 without A tower", "12", "12", []string{dTower}, dTower, ""},
		{"30/30 without A tower", "30", "30", []string{dTower}, dTower, ""},
		{"12/22R", "12", "22R", []string{aTower, dTower}, aTower, dTower},
		{"30/22R", "30", "22R", []string{aTower, dTower}, aTower, dTower},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			active := pkgModels.ActiveRunways{ArrivalRunways: []string{test.arrival}, DepartureRunways: []string{test.departure}}
			sectors := config.GetControllerSectors(ekchPositions(t, test.online...), active.GetAllActiveRunways())

			assert.Equal(t, frequencyForPosition(t, test.wantTE), ownerOfSectorKey(sectors, "TE"))
			if test.wantTW == "" {
				assert.Empty(t, ownerOfSectorKey(sectors, "TW"))
			} else {
				assert.Equal(t, frequencyForPosition(t, test.wantTW), ownerOfSectorKey(sectors, "TW"))
			}
		})
	}
}

func TestEKCHRunway1230BothTowersGetTowerLayout(t *testing.T) {
	positions := ekchPositions(t, "EKCH_A_TWR", "EKCH_D_TWR")
	for _, active := range [][]string{{"12", "12"}, {"30", "30"}, {"22R", "12"}, {"22R", "30"}} {
		t.Run(strings.Join(active, "/"), func(t *testing.T) {
			for frequency, layout := range config.GetLayouts(positions, active) {
				require.NotNil(t, layout, "no layout for %s", frequency)
				assert.Equal(t, "TWTE", *layout)
			}
		})
	}
}

func TestEKCHRunway1230SingleTowerLayouts(t *testing.T) {
	for _, tower := range []string{"EKCH_A_TWR", "EKCH_D_TWR"} {
		for _, runway := range []string{"12", "30"} {
			t.Run(tower+" "+runway, func(t *testing.T) {
				active := []string{runway, runway}
				frequency := frequencyForPosition(t, tower)

				withGround := config.GetLayouts(ekchPositions(t, tower, "EKCH_AA_GND"), active)[frequency]
				require.NotNil(t, withGround)
				assert.Equal(t, "TWTE", *withGround)

				alone := config.GetLayouts(ekchPositions(t, tower), active)[frequency]
				require.NotNil(t, alone)
				assert.Equal(t, "TWRGND", *alone)
			})
		}
	}
}

func TestEKCHRunway1230StripsReachTE(t *testing.T) {
	staffing := []struct {
		name   string
		towers []string
		wantTE string
	}{
		{"both towers", []string{"EKCH_D_TWR", "EKCH_A_TWR"}, "EKCH_A_TWR"},
		{"D tower only", []string{"EKCH_D_TWR"}, "EKCH_D_TWR"},
	}
	for _, runway := range []string{"12", "30"} {
		for _, staff := range staffing {
			session := &models.Session{
				Airport:       "EKCH",
				ActiveRunways: pkgModels.ActiveRunways{ArrivalRunways: []string{runway}, DepartureRunways: []string{runway}},
			}
			online := append([]string{"EKCH_AA_GND", "EKCH_SP_GND", "EKCH_AD_GND", "EKCH_GW_TWR", "EKCH_GE_TWR"}, staff.towers...)
			owners := ekchSectorOwners(ekchPositions(t, online...), session.ActiveRunways.GetAllActiveRunways())
			tower := frequencyForPosition(t, staff.wantTE)

			for _, stand := range []string{"A12", "G120", "262", "W1"} {
				t.Run(staff.name+" departure "+runway+" from "+stand, func(t *testing.T) {
					strip := &models.Strip{Origin: "EKCH", Destination: "ESSA", Runway: handoverStringPtr(runway), Stand: handoverStringPtr(stand)}
					state, updated, err := computeRouteStateForStrip(strip, session, owners, routeRadioState{})
					require.NoError(t, err)
					require.True(t, updated)
					require.NotEmpty(t, state.NextOwners)
					assert.Equal(t, tower, state.NextOwners[len(state.NextOwners)-1])
					assert.NotContains(t, state.RouteSectors, "TW")
				})
			}
			t.Run(staff.name+" arrival "+runway+" without stand", func(t *testing.T) {
				strip := &models.Strip{Origin: "ESSA", Destination: "EKCH", Runway: handoverStringPtr(runway)}
				state, updated, err := computeRouteStateForStrip(strip, session, owners, routeRadioState{})
				require.NoError(t, err)
				require.True(t, updated)
				assert.Equal(t, []string{"TE"}, state.RouteSectors)
				assert.Equal(t, []string{tower}, state.NextOwners)
			})
		}
	}
}
