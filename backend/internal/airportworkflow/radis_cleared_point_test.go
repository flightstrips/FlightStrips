package airportworkflow

import (
	"FlightStrips/internal/config"
	"bytes"
	"os"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFirstRouteWaypointSkipsOriginSpeedLevelsAndKeywords(t *testing.T) {
	for route, want := range map[string]string{
		"N0120F060 DCT GIPUG DCT ODN":    "GIPUG",
		"EKYT/22 n0450f350 SID upziw L7": "UPZIW",
		"IFR M082F390 BAKIT/N0400F200":   "BAKIT",
		"DCT N0120VFR":                   "",
		"":                               "",
	} {
		require.Equal(t, want, firstRouteWaypoint(route, "EKYT", ""), route)
	}
	// EuroScope may write the SID as the route's first item.
	require.Equal(t, "UPZIW", firstRouteWaypoint("UPZIW1A/08R UPZIW DCT ODN", "EKYT", "UPZIW1A"))
}

func TestRADISCLDRecordsTheFirstRouteWaypointAtEKYT(t *testing.T) {
	b := regionalWorkflow(t, "EKYT")
	strip := Snapshot{Exists: true, BoardMember: true, Origin: "EKYT", Destination: "EKCH", Bay: "ACTIVE", EuroscopeSeen: true, HasFP: true, Route: "N0120F060 DCT GIPUG DCT ODN", SID: "GIPUG2A"}
	human := Context{Session: 1, Source: HumanSource, Strip: strip}

	// EKYT uses no SIDs: CLD writes the route's first waypoint even when a SID is filed.
	d, err := b.Action(human, "strip.annotate", StripAnnotation{Field: "cld", Enabled: true})
	require.NoError(t, err)
	require.True(t, d.Annotations.CLD)
	require.Equal(t, "GIPUG", d.Annotations.ClearedPoint)

	// The point is what was written at CLD: a strip already cleared keeps it as stored.
	human.Strip.Annotations = *d.Annotations
	human.Strip.Cleared = true
	human.Strip.Route = "N0120F060 DCT BAKIT"
	d, err = b.Action(human, "strip.annotate", StripAnnotation{Field: "notes", Value: "x"})
	require.NoError(t, err)
	require.Equal(t, "GIPUG", d.Annotations.ClearedPoint)

	// Withdrawing CLD empties the box; pressing it again writes the amended route's point.
	d, err = b.Action(human, "strip.annotate", StripAnnotation{Field: "cld", Enabled: false})
	require.NoError(t, err)
	require.Empty(t, d.Annotations.ClearedPoint)
	human.Strip.Annotations, human.Strip.Cleared = *d.Annotations, false
	d, err = b.Action(human, "strip.annotate", StripAnnotation{Field: "cld", Enabled: true})
	require.NoError(t, err)
	require.Equal(t, "BAKIT", d.Annotations.ClearedPoint)

	// Binning withdraws the clearance and its point.
	human.Strip.Annotations, human.Strip.Cleared = *d.Annotations, true
	d, err = b.Action(human, "strip.remove", StripRemoval{})
	require.NoError(t, err)
	require.False(t, d.Annotations.CLD)
	require.Empty(t, d.Annotations.ClearedPoint)

	// EuroScope's clearance flag writes and empties the point the same way.
	observed := Context{Session: 1, Strip: strip}
	d, err = b.Observe(observed, Observation{Kind: ClearedFlag, Cleared: true})
	require.NoError(t, err)
	require.True(t, *d.ReconciledCLD)
	require.Equal(t, "GIPUG", *d.ReconciledClearedPoint)
	observed.Strip.Annotations.CLD, observed.Strip.Annotations.ClearedPoint, observed.Strip.Cleared = true, "GIPUG", true
	d, err = b.Observe(observed, Observation{Kind: ClearedFlag, Cleared: false})
	require.NoError(t, err)
	require.False(t, *d.ReconciledCLD)
	require.Empty(t, *d.ReconciledClearedPoint)

	point, ok := b.ClearedPoint(strip, true)
	require.True(t, ok)
	require.Equal(t, "GIPUG", point)
}

func TestRADISCLDRecordsNoPointWhereSIDsAreUsed(t *testing.T) {
	b := regionalWorkflow(t, "EKBI")
	strip := Snapshot{Exists: true, BoardMember: true, Origin: "EKBI", Destination: "EKCH", Bay: "ACTIVE", EuroscopeSeen: true, HasFP: true, Route: "N0120F060 DCT GELBA"}
	d, err := b.Action(Context{Session: 1, Source: HumanSource, Strip: strip}, "strip.annotate", StripAnnotation{Field: "cld", Enabled: true})
	require.NoError(t, err)
	require.True(t, d.Annotations.CLD)
	require.Empty(t, d.Annotations.ClearedPoint)
	d, err = b.Observe(Context{Session: 1, Strip: strip}, Observation{Kind: ClearedFlag, Cleared: true})
	require.NoError(t, err)
	require.Nil(t, d.ReconciledClearedPoint)
	_, ok := b.ClearedPoint(strip, true)
	require.False(t, ok)
}

// An EKYT definition that predates cleared_point still clears without it.
func TestRADISCLDWithoutDeclaredClearedPoint(t *testing.T) {
	data, err := os.ReadFile("../config/testdata/radis-ekyt.yaml")
	require.NoError(t, err)
	data = regexp.MustCompile(`(?m)^ +cleared_point:\r?\n(?: {6,}.*\r?\n)+`).ReplaceAll(data, nil)
	require.NotContains(t, string(data), "cleared_point")
	defs, err := config.NewAirportRegistry(config.ProductionAirportCatalog(), []config.AirportInput{{Source: "synthetic-only", Reader: bytes.NewReader(data)}})
	require.NoError(t, err)
	definition, _ := defs.Lookup("EKYT")
	b, err := Bind(definition, RADISDescriptor())
	require.NoError(t, err)
	strip := Snapshot{Exists: true, BoardMember: true, Origin: "EKYT", Bay: "ACTIVE", EuroscopeSeen: true, HasFP: true, Route: "DCT GIPUG"}
	d, err := b.Action(Context{Session: 1, Source: HumanSource, Strip: strip}, "strip.annotate", StripAnnotation{Field: "cld", Enabled: true})
	require.NoError(t, err)
	require.True(t, d.Annotations.CLD)
	require.Empty(t, d.Annotations.ClearedPoint)
	d, err = b.Observe(Context{Session: 1, Strip: strip}, Observation{Kind: ClearedFlag, Cleared: true})
	require.NoError(t, err)
	require.Nil(t, d.ReconciledClearedPoint)
}
