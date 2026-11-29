package aman

import (
	"context"
	"errors"
	"time"
)

// ForcedFMPGrant gives one controller callsign FMP authority for an AMAN
// session while no FMP position is online.
type ForcedFMPGrant struct {
	SessionID int32
	Airport   string
	Callsign  string
	CID       string
	GrantedAt time.Time
	// ControllerID identifies the holder's current logon.
	ControllerID int32
}

var ErrForcedFMPPresenceChanged = errors.New("controller presence changed while granting FORCE FMP")

// ForcedFMPStore persists one grant per session. The configured FMP
// frequencies let controller presence updates revoke it durably.
type ForcedFMPStore interface {
	LoadForcedFMP(ctx context.Context, sessionID int32) (ForcedFMPGrant, bool, error)
	// SaveForcedFMP verifies presence and replaces the grant in one transaction.
	SaveForcedFMP(ctx context.Context, grant ForcedFMPGrant, holderFrequency string, fmpFrequencies []string) error
	ClearForcedFMP(ctx context.Context, grant ForcedFMPGrant) (bool, error)
}
