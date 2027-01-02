package operational

import (
	"FlightStrips/internal/aman"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

// Count changes only across contiguous accepted observations of the same
// aircraft. A missing EAT is not a shift to midnight.
type clockChanges struct {
	Comparisons, Changes, Over60s, Over180s, NearRelease int
	AbsoluteMilliseconds                                 int64
}

func (c *clockChanges) observe(before, after time.Time, near bool) {
	if before.IsZero() || after.IsZero() {
		return
	}
	c.Comparisons++
	delta := after.Sub(before).Abs()
	if delta == 0 {
		return
	}
	c.Changes++
	c.AbsoluteMilliseconds += delta.Milliseconds()
	if delta > time.Minute {
		c.Over60s++
	}
	if delta > 3*time.Minute {
		c.Over180s++
	}
	if near {
		c.NearRelease++
	}
}

type stabilityCounts struct {
	Accepted, Rejected, PlannedNextHour, Reversals int
	Slot, EAT                                      clockChanges
}

type replayTarget struct {
	slot aman.Slot
	eat  time.Time
}

// A reversal is A before B, then B before A, then A before B, over
// three successive plans. Renumbering after a departure is not a reversal.
type stabilityReplay struct {
	Routine, Controller, Boundary stabilityCounts
	previous, prior               map[aman.Callsign]replayTarget
}

func (r *stabilityReplay) record(counts *stabilityCounts, at time.Time, plan map[aman.Callsign]replayTarget) {
	counts.Accepted++
	for id, next := range plan {
		if next.slot.Time.After(at) && !next.slot.Time.After(at.Add(time.Hour)) {
			counts.PlannedNextHour++
		}
		old, ok := r.previous[id]
		if !ok {
			continue
		}
		near := old.eat.After(at) && !old.eat.After(at.Add(10*time.Minute))
		counts.Slot.observe(old.slot.Time, next.slot.Time, near)
		counts.EAT.observe(old.eat, next.eat, near)
		first, ok := r.prior[id]
		if !ok {
			continue
		}
		for other, last := range plan {
			if id >= other {
				continue
			}
			middle, mok := r.previous[other]
			start, sok := r.prior[other]
			if !mok || !sok {
				continue
			}
			a, b, c := first.slot.Time.Compare(start.slot.Time), old.slot.Time.Compare(middle.slot.Time), next.slot.Time.Compare(last.slot.Time)
			if a != 0 && a == c && b == -a {
				counts.Reversals++
			}
		}
	}
	r.prior, r.previous = r.previous, plan
}

func TestStabilityObservations(t *testing.T) {
	at := time.Date(2026, 12, 21, 19, 0, 0, 0, time.UTC)
	var r stabilityReplay
	record := func(counts *stabilityCounts, delta time.Duration) {
		plan := map[aman.Callsign]replayTarget{
			"A": {slot: aman.Slot{Time: at.Add(30*time.Minute + delta)}, eat: at.Add(5*time.Minute + delta)},
			"B": {slot: aman.Slot{Time: at.Add(31 * time.Minute)}},
		}
		r.record(counts, at, plan)
	}
	record(&r.Boundary, 0)
	record(&r.Routine, 4*time.Minute)
	record(&r.Routine, 0)
	record(&r.Routine, 0)
	require.Equal(t, 2, r.Routine.EAT.Over180s)
	require.Equal(t, 1, r.Routine.Reversals)
	require.Equal(t, 6, r.Routine.PlannedNextHour)
	require.Equal(t, 6, r.Routine.Slot.Comparisons)
	require.Equal(t, 3, r.Routine.EAT.Comparisons)
	require.Equal(t, 2, r.Routine.EAT.NearRelease)
	require.Equal(t, 2, r.Routine.Slot.Changes)
	require.Equal(t, int64(480000), r.Routine.Slot.AbsoluteMilliseconds)
}

func TestStabilityCarry(t *testing.T) {
	s, state, now := holdingPriorityExchangeFixture()
	var frame stabilityFrame
	frame.At, frame.Revision = now, 7
	frame.Group.ID, frame.Group.Rate, frame.Group.Effective = state.RunwayGroups[0].ID, 40, now.Add(-time.Hour)
	frame.Flights = []stabilityFlight{{Callsign: "AAA", Family: "TESPI", State: aman.StateStable, Freeze: aman.FreezeNone, Wake: "M", Status: aman.DataFresh, Slot: aman.Slot{Time: now.Add(30 * time.Minute), Sequence: 1, Revision: 7}, Raw: now.Add(25 * time.Minute), ETA: now.Add(25 * time.Minute)}}
	var r stabilityReplay
	r.step(t, s, frame, false)
	frame.At = now.Add(time.Minute)
	frame.Revision++
	frame.Flights[0].Slot.Time = now.Add(40 * time.Minute)
	r.step(t, s, frame, false)
	require.Equal(t, 1, r.Routine.Accepted)
	var repeated stabilityReplay
	repeated.previous = map[aman.Callsign]replayTarget{"AAA": {slot: aman.Slot{RunwayGroupID: frame.Group.ID, Time: now.Add(30 * time.Minute), Sequence: 1, Revision: 7}}}
	repeated.step(t, s, frame, false)
	require.Equal(t, r.previous, repeated.previous)
	require.Equal(t, r.Routine, repeated.Routine)
	require.Equal(t, now.Add(25*time.Minute), r.previous["AAA"].slot.Time)
	// The next observation inherits the promoted time, not the recorded 40-minute target.
	next := frame.Flights[0].reconstruct(&frame, r.previous)
	require.Equal(t, now.Add(25*time.Minute), next.Slot.Time)
	frame.Kind = "controller"
	r.step(t, s, frame, false)
	require.Equal(t, now.Add(40*time.Minute), r.previous["AAA"].slot.Time)
	require.Equal(t, 1, r.Controller.Slot.Changes)
}

func TestStabilityRetainsAcceptedEATThroughOutage(t *testing.T) {
	s, state, now := holdingPriorityExchangeFixture()
	var frame stabilityFrame
	frame.At, frame.Revision = now, 7
	frame.Group.ID, frame.Group.Rate, frame.Group.Effective = state.RunwayGroups[0].ID, 40, now.Add(-time.Hour)
	release := now.Add(10 * time.Minute)
	frame.Flights = []stabilityFlight{{
		Callsign: "AAA", Family: "TESPI", Wake: "M", State: aman.StateStable,
		Freeze: aman.FreezeNone, Status: aman.DataFresh, Release: &release,
		Hold: "ROSBI-HOLD", Clearance: "ROSBI", Started: &now,
		Slot: aman.Slot{Time: now.Add(30 * time.Minute), Sequence: 1, Revision: 7},
		Raw:  now.Add(20 * time.Minute), ETA: now.Add(20 * time.Minute),
	}}
	var r stabilityReplay
	r.step(t, s, frame, false)
	x := &frame.Flights[0]
	x.Release = nil
	for i, status := range []aman.DataStatus{aman.DataStale, aman.DataDisconnected} {
		frame.At = frame.At.Add(time.Minute)
		frame.Revision++
		x.Status = status
		r.step(t, s, frame, false)
		require.Equal(t, i+1, r.Routine.Accepted)
		require.Equal(t, release, r.previous["AAA"].eat)
		require.Equal(t, clockChanges{Comparisons: i + 1}, r.Routine.EAT)
	}

	// Fresh data recalculates the release against the frozen landing time.
	frame.At = frame.At.Add(time.Minute)
	frame.Revision++
	x.Status, x.Freeze, x.FixETA = aman.DataFresh, aman.FreezeManual, &frame.At
	r.step(t, s, frame, false)
	require.Equal(t, 3, r.Routine.Accepted)
	require.Equal(t, now.Add(13*time.Minute), r.previous["AAA"].eat)
	require.Equal(t, 3, r.Routine.EAT.Comparisons)
	require.Equal(t, 1, r.Routine.EAT.Changes)
	require.Equal(t, 1, r.Routine.EAT.NearRelease)
}

func TestStabilityRecordedClearance(t *testing.T) {
	_, _, now := holdingPriorityExchangeFixture()
	frame := stabilityFrame{At: now}
	level := int32(11000)
	release := now.Add(time.Minute)
	x := stabilityFlight{Hold: "EKCH-ROSBI-PRIMARY", Level: &level, Release: &release, Started: &now, Freeze: aman.FreezeNone}
	f := x.reconstruct(&frame, nil)
	require.Nil(t, f.HoldingClearance)
	x.Clearance = "ROSBI"
	x.Level = nil
	f = x.reconstruct(&frame, nil)
	require.Equal(t, "ROSBI", f.HoldingClearance.Hold)
	require.True(t, f.HoldingStack.Confirmed)
}
