package aman

import (
	"fmt"
	"time"
)

// HoldingEpisode is observation evidence, not a clearance or predicted ETA.
// EndedAt remains durable so reinstating a clearance cannot resurrect its clock.
type HoldingEpisode struct {
	ID              string
	HoldingID       string
	Fix             string
	StartedAt       *time.Time
	Source          string
	PendingAt       *time.Time
	PendingSource   string
	LastObservation *SurveillanceFact
	EndedAt         *time.Time
	// A declined replacement is not a legacy admission on the next refresh.
	PendingApproachAdmission bool `json:",omitempty"`
}

type HoldingReleaseReservation struct {
	CommandID string
	EpisodeID string
	HoldingID string
	Level     int
	Rank      int
}

// PendingHoldingLevel retains the original clearance while an altitude edit settles.
type PendingHoldingLevel struct {
	Previous  *int32
	ChangedAt time.Time
}

// HoldingStackReleaseOrder is local to one physical holding stack.
type HoldingStackReleaseOrder struct {
	EpisodeID string
	Rank      int
}

type RebuildDiagnostic struct {
	Code     string    `json:"code"`
	Callsign Callsign  `json:"callsign"`
	Blocker  *Callsign `json:"blocker,omitempty"`
	Message  string    `json:"message"`
}

type ArrivalSequenceRebuildOutcome struct {
	ReleaseOrder []Callsign          `json:"release_order"`
	Diagnostics  []RebuildDiagnostic `json:"diagnostics"`
}

func (e HoldingEpisode) Validate() error {
	if e.HoldingID == "" || e.Fix == "" {
		return invalid("holding episode requires identity and fix")
	}
	for _, at := range []*time.Time{e.StartedAt, e.PendingAt, e.EndedAt} {
		if at != nil {
			if err := requireUTCTime("holding episode time", *at); err != nil {
				return err
			}
		}
	}
	if e.StartedAt != nil && (e.ID == "" || (e.Source != "fix_crossing" && e.Source != "near_fix" && e.Source != "estimated_detection")) {
		return invalid("holding episode start requires identity and provenance")
	}
	if e.StartedAt != nil && e.EndedAt != nil && e.EndedAt.Before(*e.StartedAt) {
		return invalid("holding episode ends before start")
	}
	return nil
}

func HoldingEpisodeID(callsign Callsign, hold string, at time.Time) string {
	return fmt.Sprintf("%s/%s/%s", callsign, hold, at.UTC().Format(time.RFC3339Nano))
}

func EndHoldingEpisode(flight *AMANFlight, at time.Time) {
	// Accepted clearance and lifecycle termination may predate the latest radar
	// report, but must not end an episode that started after the termination.
	if e := flight.HoldingEpisode; e != nil && e.StartedAt != nil && at.Before(*e.StartedAt) {
		return
	}
	if flight.HoldingEpisode != nil && flight.HoldingEpisode.EndedAt == nil {
		episode := *flight.HoldingEpisode
		episode.EndedAt = &at
		flight.HoldingEpisode = &episode
	}
	flight.HoldingReleaseReservation = nil
	flight.PendingHoldingLevel = nil
	flight.HoldingStackReleaseOrder = nil
}

// EndHoldingEpisodeFromObservation ignores delayed radar evidence without
// preventing an independently accepted clearance from terminating the episode.
func EndHoldingEpisodeFromObservation(flight *AMANFlight, at time.Time) {
	if e := flight.HoldingEpisode; e != nil && e.LastObservation != nil && e.LastObservation.ObservedAt != nil && at.Before(*e.LastObservation.ObservedAt) {
		return
	}
	EndHoldingEpisode(flight, at)
}

func ActiveHoldingEpisode(flight AMANFlight) *HoldingEpisode {
	if flight.State == StateLanded || flight.State == StateRemoved || flight.State == StatePlanned {
		return nil
	}
	e := flight.HoldingEpisode
	if e == nil || e.StartedAt == nil || e.EndedAt != nil || flight.SelectedHolding == nil || e.HoldingID != *flight.SelectedHolding {
		return nil
	}
	return e
}

func ValidHoldingReleaseReservation(flight AMANFlight) *HoldingReleaseReservation {
	r := flight.HoldingReleaseReservation
	e := ActiveHoldingEpisode(flight)
	if r == nil || e == nil || r.EpisodeID != e.ID || r.HoldingID != e.HoldingID || r.Rank < 1 {
		return nil
	}
	if level := scheduledHoldingLevel(flight); level == nil || int(*level) != r.Level {
		return nil
	}
	return r
}

func ActiveHoldingStackReleaseOrder(flight AMANFlight) *HoldingStackReleaseOrder {
	episode := ActiveHoldingEpisode(flight)
	order := flight.HoldingStackReleaseOrder
	if episode == nil || order == nil || order.EpisodeID != episode.ID || order.Rank < 1 {
		return nil
	}
	return order
}

func scheduledHoldingLevel(flight AMANFlight) *int32 {
	if flight.PendingHoldingLevel != nil {
		return flight.PendingHoldingLevel.Previous
	}
	if flight.HoldingClearance == nil {
		return nil
	}
	return flight.HoldingClearance.ClearedAltitude
}

// RebuiltHoldingPrecedes is shared by sequencing and publication. It describes
// release precedence, which need not be the order of landing slots.
func RebuiltHoldingPrecedes(older, later AMANFlight) (bool, bool) {
	// Keep the scheduled release order while a clearance edit settles.
	ea, eb := ActiveHoldingEpisode(older), ActiveHoldingEpisode(later)
	ra, rb := older.HoldingReleaseReservation, later.HoldingReleaseReservation
	if ea != nil && eb != nil && ea.HoldingID == eb.HoldingID {
		a, b := ActiveHoldingStackReleaseOrder(older), ActiveHoldingStackReleaseOrder(later)
		if a != nil && b != nil {
			return a.Rank < b.Rank, true
		}
	}
	if ea != nil && eb != nil && ea.HoldingID == eb.HoldingID && ((ra != nil && ra.EpisodeID == ea.ID) || (rb != nil && rb.EpisodeID == eb.ID)) {
		olderLevel, laterLevel := scheduledHoldingLevel(older), scheduledHoldingLevel(later)
		if olderLevel == nil {
			return true, true
		}
		if laterLevel == nil {
			return false, true
		}
		if *olderLevel != *laterLevel {
			return *olderLevel < *laterLevel, true
		}
	}
	a, b := ValidHoldingReleaseReservation(older), ValidHoldingReleaseReservation(later)
	if a == nil || b == nil || a.CommandID != b.CommandID {
		return false, false
	}
	return a.Rank < b.Rank, true
}
