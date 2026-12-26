package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRegionalSectorCoverageNeedsNoAdditionalOperatingInputs(t *testing.T) {
	for _, airport := range []string{"EKBI", "EKYT"} {
		t.Run(airport, func(t *testing.T) {
			registry, err := LoadAirportFiles(ProductionAirportCatalog(), []string{"backend/config/airports/" + strings.ToLower(airport) + ".airport.yaml"}, AirportLoadOptions{RepositoryRoot: testAirportRoot(t), LookupEnv: func(string) (string, bool) { return "backend/config/test/ICAO_Aircraft.json", true }})
			require.NoError(t, err)
			d, _ := registry.Lookup(airport)
			frequency := func(name string) string {
				for _, p := range d.Document().Positions {
					if p.Name == name {
						return p.Frequency
					}
				}
				t.Fatalf("missing sector position %s", name)
				return ""
			}
			participant := func(key, name string) CoverageParticipant {
				return CoverageParticipant{Key: key, Callsign: name, PrimaryFrequency: frequency(name)}
			}
			area := participant("area", "EKDK_L_CTR")
			tower := participant("tower", airport+"_TWR")
			approach := participant("approach", airport+"_APP")
			final := participant("final", airport+"_F_APP")
			require.Contains(t, d.CoverageResponsibilities([]CoverageParticipant{area})[area.Key], "approach")
			require.Contains(t, d.CoverageResponsibilities([]CoverageParticipant{area, tower})[area.Key], "approach", "TWR leaves EKDK's approach responsibility intact")
			require.NotContains(t, d.CoverageResponsibilities([]CoverageParticipant{area, tower, approach}), area.Key, "APP replaces EKDK's remaining duties")
			require.Equal(t, []string{"final"}, d.CoverageResponsibilities([]CoverageParticipant{area, tower, approach, final})[final.Key])
			require.Contains(t, d.CoverageResponsibilities([]CoverageParticipant{area, tower})[area.Key], "approach", "EKDK returns when APP leaves")
			for _, fallback := range []string{"EKDK_V_CTR", "EKDK_UV_CTR", "EKDK_UN_CTR", "EKDK_N_CTR"} {
				require.Contains(t, d.CoverageResponsibilities([]CoverageParticipant{participant("fallback", fallback)})["fallback"], "approach")
			}
			area.TunedFrequencies = []string{frequency(airport + "_TWR")}
			require.Contains(t, d.CoverageResponsibilities([]CoverageParticipant{area, approach})[area.Key], "tower", "tuned local frequency retains its supplied duty")
			area.Observer = true
			require.NotContains(t, d.CoverageResponsibilities([]CoverageParticipant{area}), area.Key)
			require.Zero(t, d.RelinquishGrace())
			require.Less(t, d.MasterPriority(tower.Callsign, tower.PrimaryFrequency), d.MasterPriority(approach.Callsign, approach.PrimaryFrequency))
			require.Less(t, d.MasterPriority(approach.Callsign, approach.PrimaryFrequency), d.MasterPriority("EKDK_L_CTR", frequency("EKDK_L_CTR")))
		})
	}
}

// A foreign controller can share a Danish frequency: LKPR_APP and EKBI_APP both
// use 127.580. Only callsigns from the position's own region may cover by frequency.
func TestRegionalCoverageIgnoresForeignControllersOnSharedFrequencies(t *testing.T) {
	for _, airport := range []string{"EKBI", "EKYT"} {
		t.Run(airport, func(t *testing.T) {
			registry, err := LoadAirportFiles(ProductionAirportCatalog(), []string{"backend/config/airports/" + strings.ToLower(airport) + ".airport.yaml"}, AirportLoadOptions{RepositoryRoot: testAirportRoot(t), LookupEnv: func(string) (string, bool) { return "backend/config/test/ICAO_Aircraft.json", true }})
			require.NoError(t, err)
			d, _ := registry.Lookup(airport)
			area := CoverageParticipant{Key: "area", Callsign: "EKDK_V_CTR", PrimaryFrequency: "135.565"}
			for _, position := range d.Document().Positions {
				foreign := CoverageParticipant{Key: "foreign", Callsign: "LKPR_APP", PrimaryFrequency: position.Frequency}
				duties := d.CoverageResponsibilities([]CoverageParticipant{foreign, area})
				require.NotContains(t, duties, foreign.Key, position.Name)
				require.Contains(t, duties[area.Key], "approach", position.Name)
				foreign.PrimaryFrequency, foreign.TunedFrequencies = "118.000", []string{position.Frequency}
				require.NotContains(t, d.CoverageResponsibilities([]CoverageParticipant{foreign, area}), foreign.Key, position.Name)
			}
			// Generic and relief callsigns from the region still match by frequency.
			generic := CoverageParticipant{Key: "generic", Callsign: "EKDK_CTR", PrimaryFrequency: "136.555"}
			require.Contains(t, d.CoverageResponsibilities([]CoverageParticipant{generic})[generic.Key], "approach")
			for _, position := range d.Document().Positions {
				if position.Name == airport+"_APP" {
					foreign := CoverageParticipant{Key: "foreign", Callsign: "LKPR_APP", PrimaryFrequency: position.Frequency}
					require.Contains(t, d.CoverageResponsibilities([]CoverageParticipant{foreign, generic})[generic.Key], "approach")
					local := CoverageParticipant{Key: "local", Callsign: position.Name, PrimaryFrequency: position.Frequency}
					duties := d.CoverageResponsibilities([]CoverageParticipant{foreign, generic, area, local})
					require.Contains(t, duties[local.Key], "approach")
					require.Len(t, duties, 1, "the real APP still takes every duty")
					relief := CoverageParticipant{Key: "relief", Callsign: airport + "_1_APP", PrimaryFrequency: position.Frequency}
					require.Contains(t, d.CoverageResponsibilities([]CoverageParticipant{relief, area})[relief.Key], "approach")
				}
			}
		})
	}
}
