package aman

import (
	"cmp"
	"strings"
	"time"
)

// OnHoldingList is the shared membership rule for the airport's holding
// display and release order. Radar evidence alone cannot grant a clearance.
func (flight AMANFlight) OnHoldingList(airport string) bool {
	c := flight.HoldingClearance
	return flight.State != StateRemoved && flight.State != StateLanded &&
		c != nil && c.HoldType == HoldingClearanceEnroute && strings.TrimSpace(c.Hold) != "" &&
		flight.LatestObservation != nil && strings.EqualFold(strings.TrimSpace(flight.LatestObservation.Destination), strings.TrimSpace(airport))
}

// StripRevision identifies a persisted strip and its version. The row ID
// distinguishes a replacement strip whose version starts over.
type StripRevision struct {
	ID      int32
	Version int32
}

func (r StripRevision) Known() bool {
	return r.ID > 0 && r.Version > 0
}

func (r StripRevision) compare(other StripRevision) int {
	if r.ID != other.ID {
		return cmp.Compare(r.ID, other.ID)
	}
	return cmp.Compare(r.Version, other.Version)
}

func (r StripRevision) IsOlderThan(other StripRevision) bool {
	return r.Known() && other.Known() && r.compare(other) < 0
}

// LatestStripClearanceTime is the newest timestamp of the retained strip fact.
func (clearance HoldingClearance) LatestStripClearanceTime() time.Time {
	if clearance.ArrivalClearedAltitudeAt.After(clearance.ObservedAt) {
		return clearance.ArrivalClearedAltitudeAt
	}
	return clearance.ObservedAt
}

// PredatesStripSnapshot uses database order when both snapshots are versioned.
func (clearance *HoldingClearance) PredatesStripSnapshot(revision StripRevision, observedAt time.Time) bool {
	if clearance == nil {
		return true
	}
	if revision.Known() {
		if clearance.StripRevision.Known() {
			return revision.compare(clearance.StripRevision) > 0
		}
		if clearance.PreviousStripRevision.Known() && revision.compare(clearance.PreviousStripRevision) <= 0 {
			return false
		}
	}
	return observedAt.After(clearance.LatestStripClearanceTime())
}

// ConflictsWithNewerCFL rejects older holding data when a newer strip shows a
// different CFL. A matching position report can confirm the level before the
// holding plan has been updated.
func (clearance *HoldingClearance) ConflictsWithNewerCFL(observation *FlightObservation) bool {
	if observation == nil || !clearance.StripRevision.IsOlderThan(observation.ClearedAltitudeStripRevision) {
		return false
	}
	if clearance.StripRevision.ID != observation.ClearedAltitudeStripRevision.ID {
		return true
	}
	altitude := clearance.ArrivalClearedAltitude
	if altitude == nil {
		altitude = clearance.ClearedAltitude
	}
	clearedAltitude := 0
	if altitude != nil {
		clearedAltitude = int(*altitude)
	}
	observedAltitude := 0
	if observation.ClearedAltitude != nil {
		observedAltitude = *observation.ClearedAltitude
	}
	return clearedAltitude != observedAltitude
}

// ReplaceHoldingClearance records the actual end of a holding clearance episode.
// Repeated blank strip snapshots must not supersede fresh physical holding evidence.
// Callers only supply accepted, newer clearance facts.
func (flight *AMANFlight) ReplaceHoldingClearance(clearance *HoldingClearance) {
	var at time.Time
	if clearance != nil {
		at = clearance.ObservedAt
	}
	flight.ReplaceHoldingClearanceAt(clearance, at)
}

// ReplaceHoldingClearanceAt starts the stack-order timer when AMAN accepts
// the fact, including newer strip revisions with delayed source timestamps.
func (flight *AMANFlight) ReplaceHoldingClearanceAt(clearance *HoldingClearance, at time.Time) {
	active := func(value *HoldingClearance) bool {
		return value != nil && value.HoldType == HoldingClearanceEnroute && strings.TrimSpace(value.Hold) != ""
	}
	prior := flight.HoldingClearance
	if active(prior) && active(clearance) && prior.Hold == clearance.Hold && ActiveHoldingEpisode(*flight) != nil &&
		!sameHoldingLevel(prior.ClearedAltitude, clearance.ClearedAltitude) && !at.IsZero() {
		original := prior.ClearedAltitude
		at = at.UTC()
		if pending := flight.PendingHoldingLevel; pending != nil {
			original = pending.Previous
			if pending.ChangedAt.After(at) {
				at = pending.ChangedAt
			}
		}
		if sameHoldingLevel(original, clearance.ClearedAltitude) {
			flight.PendingHoldingLevel = nil
		} else {
			flight.PendingHoldingLevel = &PendingHoldingLevel{Previous: original, ChangedAt: at}
		}
	}
	if active(prior) && clearance != nil && (!active(clearance) || clearance.Hold != prior.Hold) {
		episode := ActiveHoldingEpisode(*flight)
		EndHoldingEpisode(flight, clearance.ObservedAt)
		if r := flight.ApproachRelease; r != nil && episode != nil && episode.HoldingID == r.HoldingID &&
			episode.Fix == prior.Hold && flight.HoldingEpisode.EndedAt != nil {
			flight.markHoldingReentryAfter(clearance.ObservedAt)
		}
	}
	if active(clearance) {
		if r := flight.ApproachRelease; r != nil && r.HoldingReentryAfter != nil && (!active(prior) || prior.Hold != clearance.Hold) {
			flight.markHoldingReentryAfter(clearance.ObservedAt)
		}
		flight.HoldingClearanceCanceledAt = nil
	} else if active(flight.HoldingClearance) && clearance != nil && !clearance.ObservedAt.IsZero() {
		at := clearance.ObservedAt
		flight.HoldingClearanceCanceledAt = &at
	}
	// Some full-sync snapshots do not carry a persisted version. Retain the
	// last known revision so a delayed dedicated event cannot replay it.
	if clearance != nil && !clearance.StripRevision.Known() && flight.HoldingClearance != nil {
		previousRevision := flight.HoldingClearance.StripRevision
		if !previousRevision.Known() {
			previousRevision = flight.HoldingClearance.PreviousStripRevision
		}
		if previousRevision.Known() {
			replacement := *clearance
			replacement.PreviousStripRevision = previousRevision
			clearance = &replacement
		}
	}
	flight.HoldingClearance = clearance
}

// A delayed strip update can replay a cached fix observation. Neither that
// observation nor one made while unlisted proves a return to the hold.
func (flight *AMANFlight) markHoldingReentryAfter(at time.Time) {
	r := *flight.ApproachRelease
	if r.HoldingReentryAfter != nil && r.HoldingReentryAfter.After(at) {
		at = *r.HoldingReentryAfter
	}
	if e := flight.HoldingEpisode; e != nil && e.LastObservation != nil && e.LastObservation.ObservedAt != nil && e.LastObservation.ObservedAt.After(at) {
		at = *e.LastObservation.ObservedAt
	}
	r.HoldingReentryAfter = &at
	flight.ApproachRelease = &r
}

func sameHoldingLevel(a, b *int32) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
