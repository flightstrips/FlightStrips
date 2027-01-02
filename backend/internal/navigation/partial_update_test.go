package navigation

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/materializer"
	"FlightStrips/internal/aman/navdata"
	"FlightStrips/internal/aman/navdata/fixture"
	"FlightStrips/internal/aman/terminal"
	"FlightStrips/internal/pdc/testdata"
	"FlightStrips/internal/repository/postgres"
	"github.com/stretchr/testify/require"
)

func TestPartialAIRACUpdate(t *testing.T) {
	for _, mode := range []string{SourceSector, SourceVIFF, SourceAIRACNet, "viff-online-manifest"} {
		t.Run(mode, func(t *testing.T) {
			pool, _ := testdata.SetupTestDB(t)
			ctx := t.Context()
			old := sectorTestConfig()
			next := old
			next.ConfigVersion = "replacement"
			next.ApplicabilityFrom = old.ApplicabilityUntil
			next.ApplicabilityUntil = next.ApplicabilityFrom.AddDate(0, 0, 28)
			next.Dataset = terminal.DatasetCompatibility{Cycle: "2609", EffectiveFrom: next.ApplicabilityFrom, EffectiveUntil: next.ApplicabilityUntil}
			nextSector := strings.NewReplacer("2608", "2609", "ENROUTE", "NEWFIX").Replace(localTestSector)
			now := old.ApplicabilityUntil.Add(-time.Hour)
			dir := t.TempDir()
			cfg := Config{
				Source: mode, TerminalGeometryPath: filepath.Join(dir, "terminal.json"), SectorFilePath: filepath.Join(dir, "test.sct"),
				Now: func() time.Time { return now },
				HTTPClient: &http.Client{Transport: testTransport(func(*http.Request) (*http.Response, error) {
					return nil, fmt.Errorf("offline")
				})},
			}
			install := func(c terminal.Configuration, sct string) {
				t.Helper()
				buf, err := json.Marshal(c)
				require.NoError(t, err)
				require.NoError(t, os.WriteFile(cfg.TerminalGeometryPath, buf, 0600))
				require.NoError(t, os.WriteFile(cfg.SectorFilePath, []byte(sct), 0600))
			}
			request := materializer.Request{Airport: "EKCH"}
			restart := func(want terminal.Configuration) *Source {
				t.Helper()
				s, err := Assemble(cfg, pool)
				require.NoError(t, err)
				require.Equal(t, want.ConfigVersion, s.Terminal.ConfigVersion)
				require.Equal(t, want.Dataset, s.Terminal.Dataset)
				require.NoError(t, s.Materializer.Refresh(ctx, request))
				h := s.Materializer.Health("EKCH")
				require.True(t, h.CacheReady)
				require.Equal(t, want.Dataset.Cycle, h.ActiveVersion.Cycle)
				if !now.Before(want.Dataset.EffectiveUntil) {
					require.Equal(t, materializer.ReasonDatasetExpired, h.Reason)
				}
				return s
			}
			checkRoute := func(s *Source, fix string) {
				t.Helper()
				entry, group := navdata.FixID("SOK"), aman.RunwayGroupID("SOUTH")
				v, err := s.Geometry.ActiveVersion(ctx, "EKCH")
				require.NoError(t, err)
				q := navdata.RouteQuery{Version: v, Callsign: "AIR123", Origin: "ENGM", Destination: "EKCH", FiledRoute: fix + " DCT SOK", TerminalEntry: &entry, RunwayGroup: &group}
				key, err := s.MaterializeRoute(ctx, q, "test")
				require.NoError(t, err)
				route, err := s.Geometry.Route(ctx, key)
				require.NoError(t, err)
				require.False(t, navdata.HasRouteGaps(route))
				require.Equal(t, v, route.Version)
				path, err := s.Geometry.TerminalPath(ctx, "EKCH", "SOK", group)
				require.NoError(t, err)
				require.Equal(t, v, path.Version)
				require.NotEmpty(t, path.HoldingIDs)
			}
			if mode == "viff-online-manifest" {
				cfg.Source = SourceVIFF
			}
			install(old, nextSector)
			_, err := Assemble(cfg, pool)
			require.ErrorContains(t, err, "does not match")
			if mode == "viff-online-manifest" {
				provider := fixture.New(fixture.EKCH())
				seed, err := materializer.New(materializer.Dependencies{
					Cycles: provider, Airports: provider, Runways: old, Procedures: provider, Fixes: provider, Routes: provider,
					Cache: postgres.NewNavigationCache(pool), Terminal: old, Now: cfg.Now,
				})
				require.NoError(t, err)
				require.NoError(t, seed.Refresh(ctx, request))
			}
			install(old, localTestSector)
			restart(old)
			// A parseable but unusable same-cycle edit must not displace
			// the working resolver even if vIFF can reuse the old terminal.
			install(old, strings.Replace(localTestSector, "SOK", "OTHER", 1))
			broken, err := Assemble(cfg, pool)
			require.NoError(t, err)
			if mode == "viff-online-manifest" {
				// The online references still work, but the incomplete
				// sector must not replace the known working checkpoint.
				require.NoError(t, broken.Materializer.Refresh(ctx, request))
			} else {
				require.Error(t, broken.Materializer.Refresh(ctx, request))
			}
			install(old, nextSector)
			checkRoute(restart(old), "ENROUTE")
			install(next, nextSector)
			checkRoute(restart(old), "ENROUTE")
			now = next.ApplicabilityFrom.Add(time.Hour)
			install(next, localTestSector)
			retained := restart(old)
			checkRoute(retained, "ENROUTE")
			restart(old)
			install(next, nextSector)
			checkRoute(restart(next), "NEWFIX")
			require.Error(t, retained.Materializer.Refresh(ctx, request))
			install(next, localTestSector)
			early := restart(next)
			checkRoute(early, "NEWFIX")
			install(next, strings.Replace(nextSector, "NEWFIX", "REVISED", 1))
			checkRoute(restart(next), "REVISED")
			require.Error(t, early.Materializer.Refresh(ctx, request), "a restored process cannot replace a newer same-cycle revision")
			install(next, localTestSector)
			checkRoute(restart(next), "REVISED")
			// The stored replacement must never be used before its own start.
			now = next.ApplicabilityFrom.Add(-time.Second)
			_, err = Assemble(cfg, pool)
			require.ErrorContains(t, err, "not currently effective")
			now = next.ApplicabilityFrom.Add(time.Hour)
			_, err = pool.Exec(ctx, "UPDATE aman_nav_active_manifests SET local_pair=set_byte(local_pair,0,255-get_byte(local_pair,0)) WHERE airport='EKCH'")
			require.NoError(t, err)
			_, err = Assemble(cfg, pool)
			require.ErrorContains(t, err, "checksum mismatch")
		})
	}
}
