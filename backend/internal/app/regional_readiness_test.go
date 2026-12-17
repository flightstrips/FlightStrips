package app

import (
	"FlightStrips/internal/aman"
	appconfig "FlightStrips/internal/config"
	"FlightStrips/internal/navigation"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNavigationGeometryIsScopedToEKCH(t *testing.T) {
	t.Setenv("GRPLUGIN_ICAO_AIRCRAFT_JSON", "backend/config/test/ICAO_Aircraft.json")
	for _, tc := range []struct {
		name   string
		source string
		efb    bool
		mode   aman.RolloutMode
	}{
		{"viff with AMAN", navigation.SourceVIFF, false, aman.ModeAuthoritative},
		{"navigation without AMAN", navigation.SourceAIRACNet, false, aman.ModeDisabled},
		{"EFB only", "", true, aman.ModeDisabled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			definitions, err := loadAirportDefinitions(Config{
				AirportRepositoryRoot: "../../..",
				AirportFiles: []string{
					"backend/config/airports/ekch.airport.yaml",
					"backend/config/airports/ekbi.airport.yaml",
					"backend/config/airports/ekyt.airport.yaml",
				},
				Navigation: navigation.Config{Source: tc.source},
				EnableEFB:  tc.efb,
				AMAN:       aman.RuntimeConfig{Mode: tc.mode},
			})
			require.NoError(t, err)
			ekch, ok := definitions.Lookup("EKCH")
			require.True(t, ok)
			require.Equal(t, tc.mode != aman.ModeDisabled, ekch.ServiceEnabled("aman"))
			_, ok = ekch.Resource("services.aman.terminal")
			require.True(t, ok)
			for _, airport := range []string{"EKBI", "EKYT"} {
				definition, ok := definitions.Lookup(airport)
				require.True(t, ok)
				require.False(t, definition.ServiceEnabled("aman"))
				_, ok = definition.Resource("services.aman.terminal")
				require.False(t, ok)
			}
		})
	}
}

func TestRealRegionalDefinitionsAssembleReadyStandServicesWithoutDeferredFeatures(t *testing.T) {
	root, err := filepath.Abs("../../..")
	require.NoError(t, err)
	definitions, err := appconfig.LoadAirportFiles(appconfig.ProductionAirportCatalog(), []string{
		"backend/config/airports/ekch.airport.yaml", "backend/config/airports/ekbi.airport.yaml", "backend/config/airports/ekyt.airport.yaml",
	}, appconfig.AirportLoadOptions{RepositoryRoot: root, GSXEnabled: true,
		DeploymentServices: map[string]bool{"stand_assignment": true, "cdm": true, "text_pilot": true},
		LookupEnv:          func(string) (string, bool) { return "backend/config/test/ICAO_Aircraft.json", true }})
	require.NoError(t, err)
	inputs := configureSATInputs(Config{Airports: definitions})
	for _, airport := range []string{"EKCH", "EKBI", "EKYT"} {
		require.True(t, inputs.readiness[airport].Ready, "%s: %s", airport, inputs.readiness[airport].Reason)
	}
	for _, airport := range []string{"EKBI", "EKYT"} {
		definition, _ := definitions.Lookup(airport)
		for _, service := range []string{"text_pilot", "cdm", "pdc", "aman"} {
			// EKBI and EKYT run CDM (deployment-switched, on here) only so vIFF gets
			// AOBTs and sends CTOTs.
			if service == "cdm" {
				require.True(t, definition.ServiceEnabled(service), "%s cdm carries vIFF AOBT/CTOT", airport)
				require.Equal(t, "ctot_only", definition.DomainConfig().Cdm.Viff)
				continue
			}
			require.False(t, definition.ServiceEnabled(service), "%s %s must remain disabled", airport, service)
		}
		input, ok := inputs.registry.Lookup(airport)
		require.True(t, ok)
		require.True(t, input.Policy.EnforceStandUse)
	}
	first, _ := inputs.registry.Lookup("EKCH")
	second, _ := inputs.registry.Lookup("EKBI")
	require.Same(t, first.Aircraft, second.Aircraft)
	require.False(t, first.Policy.EnforceStandUse, "preserve existing EKCH policy semantics")
}
