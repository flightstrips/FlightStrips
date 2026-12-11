package airportworkflow

import (
	"FlightStrips/internal/config"
	"bytes"
	"github.com/stretchr/testify/require"
	"os"
	"testing"
	"time"
)

func TestRADISAdmissionAndAnnotationContract(t *testing.T) {
	data, err := os.ReadFile("../config/testdata/radis-ekbi.yaml")
	require.NoError(t, err)
	defs, err := config.NewAirportRegistry(config.ProductionAirportCatalog(), []config.AirportInput{{Source: "synthetic-only", Reader: bytes.NewReader(data)}})
	require.NoError(t, err)
	definition, _ := defs.Lookup("EKBI")
	b, err := Bind(definition, RADISDescriptor())
	require.NoError(t, err)
	for _, tc := range []struct {
		origin, dest string
		lat          float64
		alt          int32
		admit        bool
		bay          string
	}{{"EKBI", "EKYT", 0, 100, true, "PASSIVE_TOP"}, {"EKYT", "EKBI", 0, 10000, true, "PASSIVE_BOTTOM"}, {"EGLL", "EHAM", 0, 0, false, "PASSIVE_BOTTOM"}, {"EKBI", "EKYT", 0, 9000, false, "PASSIVE_TOP"}, {"EKYT", "EKBI", 20, 100, false, "PASSIVE_BOTTOM"}} {
		d, err := b.Lifecycle(Context{Session: 1}, Lifecycle{Origin: tc.origin, Destination: tc.dest, Latitude: tc.lat, Altitude: tc.alt})
		require.NoError(t, err)
		require.Equal(t, tc.admit, d.Admit)
		require.Equal(t, tc.bay, *d.Bay)
	}
	c := Context{Session: 1, Source: HumanSource, Now: time.Date(2026, 1, 1, 12, 34, 56, 0, time.UTC)}
	d, err := b.Action(c, "strip.annotate", StripAnnotation{Field: "rea", Enabled: true})
	require.NoError(t, err)
	require.Equal(t, "2026-01-01T12:34:56Z", *d.Annotations.REA)
	require.Nil(t, d.GroundState)
	require.Nil(t, d.Cleared)
	for _, edit := range []StripAnnotation{{Field: "not-a-field"}, {Field: "atd", Value: "2460"}, {Field: "rnav", Value: "arbitrary"}, {Field: "qnh", Value: "fake"}} {
		_, err = b.Action(c, "strip.annotate", edit)
		require.Error(t, err)
	}
	_, err = b.Action(Context{Session: 1, Source: ObservationSource}, "strip.annotate", StripAnnotation{Field: "notes"})
	require.Error(t, err)
	_, err = b.Action(c, "strip.move", Move{Bay: "RUNWAY"})
	require.Error(t, err, "local strips have no ES context")
	c.Strip = Snapshot{Exists: true, BoardMember: true, Origin: "EKBI", Bay: "ACTIVE", EuroscopeSeen: true, HasFP: true}
	d, err = b.Action(c, "strip.move", Move{Bay: "RUNWAY"})
	require.NoError(t, err)
	require.Equal(t, "LINEUP", *d.GroundState)
	d, err = b.Observe(c, Observation{Kind: FullFlight, Origin: "EKBI", GroundState: "TAXI"})
	require.NoError(t, err)
	require.Equal(t, "ACTIVE", *d.Bay)
	require.Nil(t, d.GroundState)
}

func TestRADISClearanceFollowsEuroScopeFlag(t *testing.T) {
	data, err := os.ReadFile("../config/testdata/radis-ekbi.yaml")
	require.NoError(t, err)
	defs, err := config.NewAirportRegistry(config.ProductionAirportCatalog(), []config.AirportInput{{Source: "synthetic-only", Reader: bytes.NewReader(data)}})
	require.NoError(t, err)
	definition, _ := defs.Lookup("EKBI")
	b, err := Bind(definition, RADISDescriptor())
	require.NoError(t, err)
	strip := Snapshot{Exists: true, BoardMember: true, Origin: "EKBI", Bay: "ACTIVE", EuroscopeSeen: true, HasFP: true}
	human := Context{Session: 1, Source: HumanSource, Now: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC), Strip: strip}

	// CLD marks the strip and sets EuroScope's clearance flag.
	d, err := b.Action(human, "strip.annotate", StripAnnotation{Field: "cld", Enabled: true})
	require.NoError(t, err)
	require.True(t, d.Annotations.CLD)
	require.True(t, *d.Cleared)

	// Binning a cleared strip withdraws the mark and the flag.
	human.Strip.Annotations.CLD, human.Strip.Cleared = true, true
	d, err = b.Action(human, "strip.remove", StripRemoval{})
	require.NoError(t, err)
	require.Equal(t, "manual", d.Visibility.Reason)
	require.False(t, d.Annotations.CLD)
	require.False(t, *d.Cleared)
	// An uncleared strip is binned without touching EuroScope.
	human.Strip.Annotations.CLD, human.Strip.Cleared = false, false
	d, err = b.Action(human, "strip.remove", StripRemoval{})
	require.NoError(t, err)
	require.Nil(t, d.Cleared)
	require.Nil(t, d.Annotations)

	// EuroScope's flag drives the mark; the echo of our own command is ignored.
	observed := Context{Session: 1, Strip: strip}
	d, err = b.Observe(observed, Observation{Kind: ClearedFlag, Cleared: true})
	require.NoError(t, err)
	require.True(t, *d.ReconciledCLD)
	observed.Strip.Annotations.CLD, observed.Strip.Cleared = true, true
	d, err = b.Observe(observed, Observation{Kind: ClearedFlag, Cleared: true})
	require.NoError(t, err)
	require.Nil(t, d.ReconciledCLD)
	require.True(t, d.Ignore)
	d, err = b.Observe(observed, Observation{Kind: ClearedFlag, Cleared: false})
	require.NoError(t, err)
	require.False(t, *d.ReconciledCLD)
	// A full-flight snapshot never changes the mark.
	d, err = b.Observe(observed, Observation{Kind: FullFlight, Origin: "EKBI", Cleared: false})
	require.NoError(t, err)
	require.Nil(t, d.ReconciledCLD)
}

func TestRADISRunwayMarkBelongsToTheRunwayBay(t *testing.T) {
	data, err := os.ReadFile("../config/testdata/radis-ekbi.yaml")
	require.NoError(t, err)
	defs, err := config.NewAirportRegistry(config.ProductionAirportCatalog(), []config.AirportInput{{Source: "synthetic-only", Reader: bytes.NewReader(data)}})
	require.NoError(t, err)
	definition, _ := defs.Lookup("EKBI")
	b, err := Bind(definition, RADISDescriptor())
	require.NoError(t, err)
	c := Context{Session: 1, Source: HumanSource, Strip: Snapshot{Exists: true, BoardMember: true, Origin: "EKBI", Bay: "RUNWAY", EuroscopeSeen: true, HasFP: true}}

	for _, mark := range []string{"GREEN", "RED"} {
		d, err := b.Action(c, "strip.annotate", StripAnnotation{Field: "runway_mark", Value: mark})
		require.NoError(t, err)
		require.Equal(t, mark, d.Annotations.RunwayMark)
	}
	_, err = b.Action(c, "strip.annotate", StripAnnotation{Field: "runway_mark", Value: "BLUE"})
	require.Error(t, err)
	active := c
	active.Strip.Bay = "ACTIVE"
	_, err = b.Action(active, "strip.annotate", StripAnnotation{Field: "runway_mark", Value: "GREEN"})
	require.Error(t, err, "only the RUNWAY bay has the mark")

	// Leaving RUNWAY clears the mark; moves elsewhere leave annotations alone.
	c.Strip.Annotations.RunwayMark = "RED"
	d, err := b.Action(c, "strip.move", Move{Bay: "ACTIVE"})
	require.NoError(t, err)
	require.Empty(t, d.Annotations.RunwayMark)
	d, err = b.Action(active, "strip.move", Move{Bay: "RUNWAY"})
	require.NoError(t, err)
	require.Nil(t, d.Annotations)
}
