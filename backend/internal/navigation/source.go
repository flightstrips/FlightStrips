package navigation

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/materializer"
	"FlightStrips/internal/aman/navdata"
	"FlightStrips/internal/aman/navdata/airacnet"
	"FlightStrips/internal/aman/navdata/sector"
	"FlightStrips/internal/aman/navdata/viff"
	"FlightStrips/internal/aman/terminal"
	"FlightStrips/internal/repository/postgres"

	"github.com/jackc/pgx/v5/pgxpool"
)

const refreshInterval = 6 * time.Hour

// GeometryCache is the cache-only view shared by AMAN and flight-facing
// consumers. It never exposes provider acquisition methods.
type GeometryCache interface {
	aman.Component
	navdata.GeometryReader
	navdata.GeometrySnapshotReader
}

// Source is the assembled provider, canonical cache, and terminal data for a
// single airport. AMAN may consume it, but does not own its lifecycle.
type Source struct {
	Materializer Importer
	Geometry     GeometryCache
	Terminal     terminal.Configuration
	// Arrivals is the shared bulk response used by CDM's existing inbound poll.
	Arrivals interface {
		Arrivals(context.Context, string) ([]byte, error)
	}
	routeSource string
}

// Importer owns acquisition and manifest activation, including local fallback.
type Importer interface {
	Refresh(context.Context, materializer.Request) error
	MaterializeRoute(context.Context, navdata.RouteQuery, string) (navdata.RouteKey, error)
	Health(navdata.AirportID) materializer.Health
}

func Assemble(config Config, pool *pgxpool.Pool) (*Source, error) {
	config = config.Normalize()
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if !config.Enabled() {
		return nil, nil
	}
	terminalConfig, err := terminal.LoadFile(config.TerminalGeometryPath)
	if err != nil {
		return nil, fmt.Errorf("load navigation terminal configuration: %w", err)
	}
	cache := postgres.NewNavigationCache(pool)
	var local *sector.Adapter
	if config.SectorFilePath != "" {
		if config.Now == nil {
			config.Now = time.Now
		}
		local, err = sector.LoadFallback(config.SectorFilePath, terminalConfig, config.Now)
		var data []byte
		future := err == nil && config.Now().Before(terminalConfig.Dataset.EffectiveFrom)
		restore := errors.Is(err, sector.ErrCycleMismatch) || future
		if restore {
			// Resolve both inputs before constructing any consumer, including
			// AMAN and EFB, which take their own copy of the terminal settings.
			mismatch := err
			if future {
				mismatch = fmt.Errorf("AIRAC %s is not yet effective", terminalConfig.Dataset.Cycle)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			active, readErr := cache.ActiveGeometrySnapshot(ctx, terminalConfig.Airport)
			if readErr == nil {
				data, readErr = cache.ActiveLocalPair(ctx, terminalConfig.Airport, active.ManifestRevision)
			}
			if readErr == nil {
				local, terminalConfig, readErr = sector.RestoreCheckpoint(ctx, data, active, config.Now)
			}
			if readErr != nil {
				return nil, fmt.Errorf("cannot restore last working AIRAC pair: %w", errors.Join(mismatch, readErr))
			}
			slog.Warn("Navigation retained the last working AIRAC pair during a partial update", "airport", terminalConfig.Airport, "cycle", terminalConfig.Dataset.Cycle, "error", mismatch)
		} else if err != nil {
			return nil, fmt.Errorf("load navigation sector: %w", err)
		} else {
			data, err = local.Checkpoint()
			if err != nil {
				return nil, fmt.Errorf("prepare navigation sector checkpoint: %w", err)
			}
		}
		cache = cache.WithLocalPair(data, restore, local.CanJoin)
	}
	importer, arrivals, err := buildImporter(config, terminalConfig, local, cache, airacnet.NewPostgresCheckpoints(pool))
	if err != nil {
		return nil, fmt.Errorf("initialize navigation materializer: %w", err)
	}
	result := &Source{Materializer: importer, Geometry: cache, Terminal: terminalConfig, routeSource: config.Source}
	if arrivals != nil {
		result.Arrivals = arrivals
	}
	return result, nil
}

type materializerCache interface {
	navdata.NavigationCandidateWriter
	navdata.NavigationManifestActivator
	navdata.ActiveManifestReader
	navdata.GeometryReader
	navdata.GeometrySnapshotReader
}

func buildImporter(config Config, terminalConfig terminal.Configuration, local *sector.Adapter, cache materializerCache, checkpoints airacnet.CheckpointStore) (Importer, *viff.Adapter, error) {
	if config.Source == SourceSector {
		if local == nil {
			return nil, nil, fmt.Errorf("sector navigation source requires a sector file")
		}
		importer, err := sectorMaterializer(local, terminalConfig, cache, config.Now)
		return importer, nil, err
	}
	deps := materializer.Dependencies{Cache: cache, Terminal: terminalConfig, Now: config.Now}
	var arrivals *viff.Adapter
	if config.Source == SourceVIFF {
		resolver, err := viff.New(viff.Config{BaseURL: config.VIFFBaseURL, APIKey: config.VIFFAPIKey, HTTPClient: config.HTTPClient, References: cache, Now: config.Now, AllowExpiredTerminal: terminalConfig.CoversDataset})
		if err != nil {
			return nil, nil, err
		}
		deps.Routes, deps.CachedReferences, deps.AllowExpiredLocal = resolver, cache, true
		arrivals = resolver
	} else {
		source, err := airacnet.New(airacnet.Config{Now: config.Now, HTTPClient: config.HTTPClient, Checkpoints: checkpoints})
		if err != nil {
			return nil, nil, err
		}
		deps.Cycles, deps.Airports, deps.Procedures, deps.Fixes, deps.Routes, deps.Runways = source, source, source, source, source, terminalConfig
	}
	var routes *fallbackRoutes
	if local != nil {
		routes = &fallbackRoutes{primary: deps.Routes, local: local, references: cache, primaryRequiresCatalog: config.Source == SourceAIRACNet, checkFiledRoute: config.Source == SourceVIFF}
		deps.Routes = routes
	}
	importer, err := materializer.New(deps)
	if err != nil || local == nil {
		return importer, arrivals, err
	}
	fallback, err := sectorMaterializer(local, terminalConfig, cache, config.Now)
	if err != nil {
		return nil, nil, err
	}
	retained, err := materializer.New(materializer.Dependencies{AllowExpiredLocal: true, CachedReferences: cache, Routes: local, Cache: cache, Terminal: terminalConfig, Now: config.Now})
	if err != nil {
		return nil, nil, err
	}
	return &fallbackImporter{primary: importer, local: fallback, retained: retained, routes: routes}, arrivals, nil
}

func (*Source) Name() string { return "navigation source" }

// MaterializeRoute delegates on-demand route imports to the configured source.
// AMAN consumes this provider boundary rather than owning a second importer.
func (s *Source) MaterializeRoute(ctx context.Context, query navdata.RouteQuery, resolverVersion string) (navdata.RouteKey, error) {
	if s == nil || s.Materializer == nil {
		return "", fmt.Errorf("navigation source is unavailable")
	}
	if s.routeSource == SourceVIFF {
		resolverVersion = viff.ResolverVersion
	}
	if s.routeSource == SourceSector {
		resolverVersion = sector.ResolverVersion
	}
	return s.Materializer.MaterializeRoute(ctx, query, resolverVersion)
}

// RouteRefreshInterval lets flight-based routes pick up later vIFF processing
// without issuing a network request per flight or on every prediction tick.
func (s *Source) RouteRefreshInterval() time.Duration {
	if s.routeSource == SourceVIFF {
		return viff.RefreshInterval
	}
	return 0
}

// Start refreshes the configured airport immediately and then periodically so
// non-AMAN clients can read an active geometry snapshot from the cache.
func (s *Source) Start(ctx context.Context) {
	if s == nil || s.Materializer == nil || s.Terminal.Airport == "" {
		return
	}
	refresh := func() {
		if err := s.Materializer.Refresh(ctx, materializer.Request{Airport: s.Terminal.Airport}); err != nil && ctx.Err() == nil {
			slog.Warn("Navigation refresh failed", "airport", s.Terminal.Airport, "source", s.routeSource, "error", err)
		} else if h := s.Materializer.Health(s.Terminal.Airport); h.Reason == materializer.ReasonDatasetExpired && h.ActiveVersion != nil {
			slog.Warn("Navigation is using an expired AIRAC fallback", "airport", s.Terminal.Airport, "cycle", h.ActiveVersion.Cycle, "effective_until", h.ActiveVersion.EffectiveUntil)
		}
	}
	refresh()
	ticker := time.NewTicker(refreshInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			refresh()
		}
	}
}
