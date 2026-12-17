package airportworkflow

import (
	"FlightStrips/internal/config"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func regionalWorkflow(t *testing.T, airport string) *Bound {
	t.Helper()
	_, source, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(source), "..", "..", "..")
	definitions, err := config.LoadAirportFiles(config.ProductionAirportCatalog(), []string{"backend/config/airports/" + strings.ToLower(airport) + ".airport.yaml"}, config.AirportLoadOptions{RepositoryRoot: root, LookupEnv: func(string) (string, bool) { return "backend/config/test/ICAO_Aircraft.json", true }})
	require.NoError(t, err)
	definition, ok := definitions.Lookup(airport)
	require.True(t, ok)
	b, err := Bind(definition, RADISDescriptor())
	require.NoError(t, err)
	return b
}

func TestRegionalRADISConfirmedBayEffectsAndLifecycle(t *testing.T) {
	for _, airport := range []string{"EKBI", "EKYT"} {
		t.Run(airport, func(t *testing.T) {
			b := regionalWorkflow(t, airport)
			geography := b.Definition().Document().Geography
			settings := b.Definition().Document().Workflow.Settings.(config.RADISSettings)
			// CDM follows the deployment switch (off here) and only exchanges AOBT and CTOT with vIFF.
			require.False(t, b.Definition().ServiceEnabled("cdm"))
			require.Equal(t, "ctot_only", b.Definition().DomainConfig().Cdm.Viff)
			require.Nil(t, settings.RemovalDistanceNM)
			require.Nil(t, settings.DepartureRemovalAGLFT)
			require.Equal(t, 60.0, settings.DisconnectRemovalSeconds)
			require.Equal(t, 300, settings.RecoverySeconds)
			for _, departure := range []bool{true, false} {
				origin, destination := "EGLL", airport
				if departure {
					origin, destination = airport, "EGLL"
				}
				c := Context{Session: 1, Source: HumanSource, Now: time.Date(2026, 11, 7, 12, 34, 0, 0, time.UTC), Strip: Snapshot{Exists: true, BoardMember: true, HasFP: true, EuroscopeSeen: true, Origin: origin, Destination: destination, Bay: "OTHER"}}
				for bay, pair := range map[string][2]string{"ACTIVE": {"TAXI", "TAXI"}, "ACTIVE_BOTTOM": {"TAXI", "TAXI"}, "RUNWAY": {"TKOFF", "LAND"}, "PASSIVE_TOP": {"", ""}, "PASSIVE_BOTTOM": {"PUSH", "PARK"}} {
					d, err := b.Action(c, "strip.move", Move{Bay: bay})
					require.NoError(t, err)
					index := 1
					if departure {
						index = 0
					}
					require.Equal(t, pair[index], *d.GroundState)
				}
				c.Strip.Bay = "ACTIVE"
				for _, bay := range []string{"ACTIVE_BOTTOM", "ACTIVE"} {
					d, err := b.Action(c, "strip.move", Move{Bay: bay})
					require.NoError(t, err)
					require.Equal(t, bay, *d.Bay)
					require.Nil(t, d.GroundState, "moving between the ACTIVE sections has no ES effect")
					c.Strip.Bay = bay
				}
				c.Strip.Bay = "RUNWAY"
				d, err := b.Action(c, "strip.move", Move{Bay: "RUNWAY"})
				require.NoError(t, err)
				require.Nil(t, d.GroundState, "same-bay ordering has no ES effect")
				d, err = b.Observe(c, Observation{Kind: Position, Latitude: 0, Longitude: 0, Altitude: 40000})
				require.NoError(t, err)
				require.Nil(t, d.Visibility, "admitted strips are not removed by distance or altitude")
				for _, altitude := range []int32{13000, 13001} {
					l, err := b.Lifecycle(Context{Session: 1}, Lifecycle{Origin: origin, Destination: destination, Latitude: geography.Latitude, Longitude: geography.Longitude, Altitude: altitude})
					require.NoError(t, err)
					require.Equal(t, !departure || altitude == 13000, l.Admit)
				}
				removed := c.Now.Add(-299 * time.Second)
				c.Strip.RemovedAt, c.Strip.RemovalReason = &removed, "disconnect"
				d, err = b.Observe(c, Observation{Kind: Position, Latitude: 0, Longitude: 0, Altitude: 40000})
				require.NoError(t, err)
				require.True(t, d.Visibility.Visible, "returning known flights do not need a second admission")
				c.Now = c.Now.Add(time.Second)
				d, err = b.Observe(c, Observation{Kind: Position})
				require.NoError(t, err)
				require.Nil(t, d.Visibility, "five-minute recovery boundary is exclusive")
				c.Strip.RemovedAt = nil
				for _, manual := range []bool{false, true} {
					c.Strip.ManualAdmission, c.Strip.Local = manual, !manual
					l, err := b.Lifecycle(c, Lifecycle{Kind: Removal, Reason: "disconnect"})
					require.NoError(t, err)
					require.Nil(t, l.Visibility, "NEW and FIND need manual deletion even after ES association")
				}
			}
			l, err := b.Lifecycle(Context{Session: 1}, Lifecycle{Origin: airport, Destination: airport, Latitude: geography.Latitude, Longitude: geography.Longitude})
			require.NoError(t, err)
			require.Equal(t, "PASSIVE_TOP", *l.Bay)
		})
	}
}

func TestRADISRecoveryWaitsUntilConfiguredRemovalBoundsClear(t *testing.T) {
	altitude, distance := int32(1000), 10.0
	for _, tc := range []struct {
		name        string
		settings    config.RADISSettings
		observation Observation
		reason      string
	}{
		{"altitude", config.RADISSettings{DepartureRemovalAGLFT: &altitude}, Observation{Altitude: 1000}, "departure-altitude"},
		{"distance", config.RADISSettings{RemovalDistanceNM: &distance}, Observation{Latitude: 1}, "distance"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := radis{airport: "EKBI", settings: tc.settings}
			h.settings.AutomaticReappearance, h.settings.RecoverySeconds = true, 300
			c := Context{Now: time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC), Strip: Snapshot{BoardMember: true, Origin: "EKBI", Destination: "EGLL"}}
			d := h.visibility(c, tc.observation)
			require.NotNil(t, d)
			require.Equal(t, tc.reason, d.Reason)
			removed := c.Now
			c.Strip.RemovedAt, c.Strip.RemovalReason = &removed, d.Reason
			for range 3 {
				c.Now = c.Now.Add(time.Second)
				require.Nil(t, h.visibility(c, tc.observation), "a still-breached removal bound must not restore the strip")
			}
			d = h.visibility(c, Observation{})
			require.NotNil(t, d)
			require.True(t, d.Visible, "recovery resumes when the configured removal bound clears")
		})
	}
}

func TestRegionalRADISATDUsesAGLAndRetainsManualOverrides(t *testing.T) {
	b := regionalWorkflow(t, "EKBI")
	c := Context{Session: 1, Now: time.Date(2026, 11, 7, 12, 34, 0, 0, time.UTC), Strip: Snapshot{BoardMember: true, HasFP: true, Origin: "EKBI", Destination: "EGLL", Bay: "ACTIVE"}}
	for _, altitude := range []int32{746, 747} {
		d, err := b.Observe(c, Observation{Kind: Position, Altitude: altitude})
		require.NoError(t, err)
		if altitude == 746 {
			require.Nil(t, d.ReconciledATD)
		} else {
			require.Equal(t, "1234", *d.ReconciledATD)
		}
	}
	c.Source = HumanSource
	d, err := b.Action(c, "strip.annotate", StripAnnotation{Field: "atd", Value: ""})
	require.NoError(t, err)
	require.True(t, d.ATDManual, "manual clearing also suppresses later automatic stamps")
	c.Strip.ATDManual = true
	d, err = b.Observe(c, Observation{Kind: Position, Altitude: 1000})
	require.NoError(t, err)
	require.Nil(t, d.ReconciledATD)
	c.Strip.ATDManual = false
	c.Strip.Annotations.ATD = "1100"
	d, err = b.Observe(c, Observation{Kind: Position, Altitude: 1000})
	require.NoError(t, err)
	require.Nil(t, d.ReconciledATD, "first timestamp stays frozen")
	c.Source = HumanSource
	stamp := "1234"
	require.Error(t, b.Validate(c, Decision{ReconciledATD: &stamp}), "controller actions cannot spoof observations")
}

func TestRegionalRADISManualATDClearsTaxiRouting(t *testing.T) {
	b := regionalWorkflow(t, "EKBI")
	c := Context{Session: 1, Source: HumanSource, Now: time.Date(2026, 11, 7, 12, 34, 0, 0, time.UTC), Strip: Snapshot{BoardMember: true, HasFP: true, Origin: "EKBI", Destination: "EGLL", Bay: "ACTIVE"}}
	c.Strip.Annotations.Taxi = "K/N"
	d, err := b.Action(c, "strip.annotate", StripAnnotation{Field: "atd", Value: "1234"})
	require.NoError(t, err)
	require.Empty(t, d.Annotations.Taxi, "an airborne aircraft has no taxi routing")
	airborne := c
	airborne.Strip.Annotations = *d.Annotations
	_, err = b.Action(airborne, "strip.annotate", StripAnnotation{Field: "taxi", Value: "K/N"})
	require.Error(t, err)
	d, err = b.Action(c, "strip.annotate", StripAnnotation{Field: "atd", Value: ""})
	require.NoError(t, err)
	require.Equal(t, "K/N", d.Annotations.Taxi, "clearing the ATD keeps the routing")
}

func TestRegionalRADISTaxiRoutingInEitherActiveSection(t *testing.T) {
	b := regionalWorkflow(t, "EKBI")
	c := Context{Session: 1, Source: HumanSource, Strip: Snapshot{BoardMember: true, HasFP: true, Origin: "EKBI", Destination: "EGLL"}}
	for _, bay := range []string{"ACTIVE", "ACTIVE_BOTTOM", "RUNWAY"} {
		c.Strip.Bay = bay
		d, err := b.Action(c, "strip.annotate", StripAnnotation{Field: "taxi", Value: "K/N"})
		require.NoError(t, err, bay)
		require.Equal(t, "K/N", d.Annotations.Taxi, bay)
	}
	for _, bay := range []string{"PASSIVE_TOP", "PASSIVE_BOTTOM"} {
		c.Strip.Bay = bay
		_, err := b.Action(c, "strip.annotate", StripAnnotation{Field: "taxi", Value: "K/N"})
		require.Error(t, err, bay)
	}
}

func TestRegionalRADISATDOnlyStampsDepartures(t *testing.T) {
	b := regionalWorkflow(t, "EKBI")
	for _, route := range [][2]string{{"EGLL", "EKBI"}, {"EGLL", "ESSA"}} {
		c := Context{Session: 1, Now: time.Date(2026, 11, 7, 12, 34, 0, 0, time.UTC), Strip: Snapshot{BoardMember: true, HasFP: true, Origin: route[0], Destination: route[1], Bay: "ACTIVE"}}
		d, err := b.Observe(c, Observation{Kind: Position, Altitude: 3000})
		require.NoError(t, err)
		require.Nil(t, d.ReconciledATD, "%s-%s is already airborne when it reaches the board", route[0], route[1])
	}
	c := Context{Session: 1, Now: time.Date(2026, 11, 7, 12, 34, 0, 0, time.UTC), Strip: Snapshot{BoardMember: true, HasFP: true, Origin: "EKBI", Destination: "EKBI", Bay: "ACTIVE"}}
	d, err := b.Observe(c, Observation{Kind: Position, Altitude: 3000})
	require.NoError(t, err)
	require.Equal(t, "1234", *d.ReconciledATD, "a circuit departs this airport")
}

func TestRegionalRADISHeadingMarkAcceptsOnlyVAOrCA(t *testing.T) {
	b := regionalWorkflow(t, "EKBI")
	c := Context{Session: 1, Source: HumanSource, Strip: Snapshot{BoardMember: true, HasFP: true, Origin: "EKBI", Destination: "EGLL", Bay: "ACTIVE"}}
	for _, mark := range []string{"VA", "CA", ""} {
		d, err := b.Action(c, "strip.annotate", StripAnnotation{Field: "heading_mark", Value: mark})
		require.NoError(t, err)
		require.Equal(t, mark, d.Annotations.HeadingMark)
	}
	_, err := b.Action(c, "strip.annotate", StripAnnotation{Field: "heading_mark", Value: "XX"})
	require.Error(t, err)
}

func TestRegionalRADISPointAcceptsWaypointNames(t *testing.T) {
	b := regionalWorkflow(t, "EKBI")
	c := Context{Session: 1, Source: HumanSource, Strip: Snapshot{BoardMember: true, HasFP: true, Origin: "EKBI", Destination: "EGLL", Bay: "ACTIVE"}}
	for _, point := range []string{"GELBA", "LOKSA", ""} {
		d, err := b.Action(c, "strip.annotate", StripAnnotation{Field: "point", Value: point})
		require.NoError(t, err)
		require.Equal(t, point, d.Annotations.Point)
	}
	for _, point := range []string{"gelba", "TOOLONGPOINT", "GEL BA", "GIPUG", "KUDEV"} {
		_, err := b.Action(c, "strip.annotate", StripAnnotation{Field: "point", Value: point})
		require.Error(t, err, point)
	}
}

func TestRegionalRADISApproachAcceptsOnlyTheAirportsTypes(t *testing.T) {
	for airport, approaches := range map[string][2][]string{
		"EKBI": {{"ILS-Z", "ILS-Y", "RNP", "LOC", ""}, {"ILS", "VOR"}},
		"EKYT": {{"ILS", "RNP", "LOC", ""}, {"ILS-Z", "ILS-Y"}},
	} {
		b := regionalWorkflow(t, airport)
		c := Context{Session: 1, Source: HumanSource, Strip: Snapshot{BoardMember: true, HasFP: true, Origin: "EGLL", Destination: airport, Bay: "PASSIVE_TOP"}}
		if airport == "EKYT" {
			_, err := b.Action(c, "strip.annotate", StripAnnotation{Field: "point", Value: "TOSVO"})
			require.Error(t, err)
		}
		_, err := b.Action(c, "strip.annotate", StripAnnotation{Field: "point", Value: "CUSTOM"})
		require.NoError(t, err)
		dep := c
		dep.Strip.Origin, dep.Strip.Destination = airport, "EGLL"
		_, err = b.Action(dep, "strip.annotate", StripAnnotation{Field: "approach", Value: "RNP"})
		require.Error(t, err)
		for _, approach := range approaches[0] {
			d, err := b.Action(c, "strip.annotate", StripAnnotation{Field: "approach", Value: approach})
			require.NoError(t, err, "%s %s", airport, approach)
			require.Equal(t, approach, d.Annotations.Approach)
		}
		for _, approach := range approaches[1] {
			_, err := b.Action(c, "strip.annotate", StripAnnotation{Field: "approach", Value: approach})
			require.Error(t, err, "%s %s", airport, approach)
		}
	}
}
