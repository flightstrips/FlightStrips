package sector

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"FlightStrips/internal/aman/navdata"
	"FlightStrips/internal/aman/terminal"
)

// The active manifest only contains fixes needed by terminal procedures.
// Keep the parsed navigation indexes for new flight plans, without the SCT
// file, its comments, paths or map layers.
type checkpoint struct {
	Schema     int
	Version    navdata.DatasetVersion
	Provenance navdata.Provenance
	Terminal   terminal.Configuration
	Fixes      map[navdata.FixID]navdata.Coordinate
	Ambiguous  map[navdata.FixID]bool
	Airports   map[navdata.AirportID]navdata.Coordinate
	Airways    map[string][]segment
}

func (a *Adapter) Checkpoint() ([]byte, error) {
	payload, err := json.Marshal(checkpoint{Schema: 1, Version: a.version, Provenance: a.provenance, Terminal: a.terminal,
		Fixes: a.fixes, Ambiguous: a.ambiguous, Airports: a.airports, Airways: a.airways})
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(payload)
	return append(digest[:], payload...), nil
}

// CanJoin checks the same coordinate tolerance used when connecting a
// locally resolved route to a provider's terminal. A cached online catalog
// can be valid even when the replacement sector has lost a terminal fix.
func (a *Adapter) CanJoin(version navdata.DatasetVersion, fixes []navdata.Fix) bool {
	if !a.terminal.CoversDataset(a.terminal.Airport, version) {
		return false
	}
	if strings.HasPrefix(version.SourceRevision, "sector-") {
		return version.Equal(a.version)
	}
	positions := make(map[navdata.FixID]navdata.Coordinate, len(fixes))
	for _, fix := range fixes {
		positions[fix.ID] = fix.Position
	}
	for _, path := range a.terminal.Paths {
		for _, id := range path.Fixes {
			// Synthetic runway and overlay points need no filed-route join.
			if p, ok := positions[id]; ok && (!a.HasFix(id) || navdata.CoordinateDistanceNM(a.fixes[id], p) >= 0.05) {
				return false
			}
		}
	}
	return true
}

// RestoreCheckpoint accepts only data saved alongside the validated active
// manifest. Online manifests may have a different source revision, but must
// cover the same airport, cycle and effective dates.
func RestoreCheckpoint(ctx context.Context, data []byte, active navdata.ActiveGeometrySnapshot, now func() time.Time) (*Adapter, terminal.Configuration, error) {
	var empty terminal.Configuration
	if len(data) <= sha256.Size {
		return nil, empty, fmt.Errorf("missing sector checkpoint")
	}
	payload := data[sha256.Size:]
	digest := sha256.Sum256(payload)
	if !bytes.Equal(data[:sha256.Size], digest[:]) {
		return nil, empty, fmt.Errorf("sector checkpoint checksum mismatch")
	}
	var c checkpoint
	if err := json.Unmarshal(payload, &c); err != nil {
		return nil, empty, fmt.Errorf("decode sector checkpoint: %w", err)
	}
	if c.Schema != 1 || len(c.Fixes) == 0 || len(c.Airports) == 0 || c.Provenance.SourceRevision != c.Version.SourceRevision ||
		active.Manifest.TerminalDigest == "" || len(active.TerminalPaths) == 0 || c.Terminal.ConfigVersion != active.TerminalVersion ||
		!c.Terminal.CoversDataset(active.Manifest.Airport, c.Version) {
		return nil, empty, fmt.Errorf("sector checkpoint does not match active terminal")
	}
	if err := c.Version.Validate(); err != nil {
		return nil, empty, err
	}
	if err := c.Provenance.Validate(); err != nil {
		return nil, empty, err
	}
	if now == nil {
		now = time.Now
	}
	a := &Adapter{allowExpired: true, version: c.Version, provenance: c.Provenance, terminal: c.Terminal,
		fixes: c.Fixes, ambiguous: c.Ambiguous, airports: c.Airports, airways: c.Airways, now: now}
	if err := a.compatible(ctx, active.Manifest.Version); err != nil {
		return nil, empty, err
	}
	if !a.CanJoin(active.Manifest.Version, active.Fixes) {
		return nil, empty, fmt.Errorf("saved sector cannot join the active terminal")
	}
	refs := terminal.ReferenceSet{Version: active.Manifest.Version, Airport: active.Airport, Runways: active.Runways, Fixes: active.Fixes, Procedures: active.Procedures}
	if err := c.Terminal.Validate(refs); err != nil {
		return nil, empty, err
	}
	return a, c.Terminal, nil
}
