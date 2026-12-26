package operational

import (
	"cmp"
	"encoding/json"
	"io"
	"os"
	"slices"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/terminal"
	"github.com/stretchr/testify/require"
)

// Replay one EKCH session on one runway. Only traffic, clearances,
// physical transit and automatic freeze status come from the recording.
// Never seed or reset to the controller's published slot or manual ETA.
type unattendedReplay struct {
	stabilityReplay
	stacks                                               map[aman.Callsign]aman.AMANFlight
	LevelPairs, HigherFirst, EqualRelease, RankedHolders int
	manual                                               map[string]bool
	equalHM                                              bool
	rates                                                []aman.RunwayGroupRatePoint
	SkippedFlights, Unassigned, SpacingWarnings          int
	HoldingObservations, MissingRelease, OverdueMinute   int
	CrossHoldPairs, LaterFirst, LargeOvertakes           int
	GapFills                                             int
}

func (r *unattendedReplay) runway(frame stabilityFrame, fixed bool) aman.RunwayGroupPolicy {
	g := frame.Group
	if len(r.rates) == 0 || (!fixed && g.Rate != r.rates[len(r.rates)-1].ArrivalsPerHour) {
		r.rates = append(r.rates, aman.RunwayGroupRatePoint{EffectiveAt: g.Effective, ArrivalsPerHour: g.Rate})
	}
	last := r.rates[len(r.rates)-1]
	return aman.RunwayGroupPolicy{ID: g.ID, ActiveRatePerHour: last.ArrivalsPerHour, RateEffectiveAt: &last.EffectiveAt, RateSchedule: slices.Clone(r.rates)}
}

func (r *unattendedReplay) flight(frame *stabilityFrame, x stabilityFlight) (aman.AMANFlight, bool) {
	old, known := r.previous[aman.Callsign(x.Callsign)]
	if x.Freeze == "" {
		x.Freeze = aman.FreezeNone
	}
	if x.Freeze == aman.FreezeNone {
		delete(r.manual, x.Callsign)
	}
	if x.Freeze == aman.FreezeManual {
		if r.manual == nil {
			r.manual = map[string]bool{}
		}
		r.manual[x.Callsign] = true
	}
	// A TMA freeze can inherit a manually overridden operational ETA.
	if r.manual[x.Callsign] || x.ETA.IsZero() {
		x.ETA = x.Raw
	}
	if x.ETA.IsZero() {
		if !known {
			return aman.AMANFlight{}, false
		}
		x.ETA = old.slot.Time
	}
	x.Protection = ""
	if !known || x.Freeze == aman.FreezeManual {
		x.Freeze = aman.FreezeNone
	}
	x.Slot = aman.Slot{}
	x.Release = nil
	f := x.reconstruct(frame, nil)
	f.Slot = nil
	if known {
		old.slot.Revision = frame.Revision
		f.Slot = &old.slot
		if f.FreezeReason != aman.FreezeNone {
			f.FrozenSlot = f.Slot
		}
	}
	if f.HoldingStack != nil {
		id := x.Callsign + "/" + x.Hold + "/" + x.Started.UTC().Format(time.RFC3339Nano)
		f.HoldingEpisode = &aman.HoldingEpisode{ID: id, HoldingID: x.Hold, Fix: x.Clearance, StartedAt: x.Started}
		if prior := r.stacks[f.Callsign]; prior.HoldingEpisode != nil && prior.HoldingEpisode.ID == id && prior.HoldingEpisode.Fix == x.Clearance {
			clearance := f.HoldingClearance
			f.HoldingClearance = prior.HoldingClearance
			f.PendingHoldingLevel = prior.PendingHoldingLevel
			f.HoldingStackReleaseOrder = prior.HoldingStackReleaseOrder
			f.ReplaceHoldingClearanceAt(clearance, frame.At)
		}
	}
	if f.HoldingStack != nil && x.TransitSeconds > 0 {
		f.HoldingReleaseBasis = &aman.HoldingReleaseBasis{HoldingID: x.Hold, Fix: x.Clearance, RunwayGroupID: frame.Group.ID, HoldingEntryTime: *x.Started, PostHoldingTransit: time.Duration(x.TransitSeconds) * time.Second}
	}
	return f, true
}

// Count observations, not distinct aircraft or required interventions.
// A later entrant ahead may be justified by wake, altitude or readiness.
func (r *unattendedReplay) measure(at time.Time, flights []aman.AMANFlight, plan map[aman.Callsign]replayTarget) {
	var holds []aman.AMANFlight
	for _, f := range flights {
		if f.DataStatus != aman.DataFresh || !f.OnHoldingList("EKCH") || activeHoldingSince(f) == nil {
			continue
		}
		r.HoldingObservations++
		release := plan[f.Callsign].eat
		if release.IsZero() {
			r.MissingRelease++
			continue
		}
		if release.Before(at.Add(-time.Minute)) {
			r.OverdueMinute++
		}
		if !release.After(at) {
			continue
		}
		for _, other := range holds {
			if id := holdingStackID(f); id != "" && id == holdingStackID(other) {
				a, b := holdingStackAltitude(f), holdingStackAltitude(other)
				if a != nil && b != nil && *a > 0 && *b > 0 && *a != *b && !holdingLevelSettling(f, at) && !holdingLevelSettling(other, at) {
					r.LevelPairs++
					delta := release.Truncate(time.Minute).Sub(plan[other.Callsign].eat.Truncate(time.Minute))
					if delta == 0 {
						r.EqualRelease++
					} else if (*a > *b) != (delta > 0) {
						r.HigherFirst++
					}
				}
				continue
			}
			if holdingQueueID(f) == holdingQueueID(other) {
				continue
			}
			age := activeHoldingSince(f).Sub(*activeHoldingSince(other))
			delta := release.Sub(plan[other.Callsign].eat)
			if age == 0 || delta == 0 {
				continue
			}
			r.CrossHoldPairs++
			if (age > 0) != (delta > 0) {
				r.LaterFirst++
				if age.Abs() >= 5*time.Minute && delta.Abs() >= 5*time.Minute {
					r.LargeOvertakes++
				}
			}
		}
		holds = append(holds, f)
	}
}

func (r *unattendedReplay) update(s *Service, frame stabilityFrame, fixed bool) {
	state := aman.AirportState{Airport: "EKCH", Revision: frame.Revision, GeneratedAt: frame.At, RunwayGroups: []aman.RunwayGroupPolicy{r.runway(frame, fixed)}}
	if r.equalHM {
		m := state.WakeSpacing()
		m[2][1] = m[1][1]
		state.SetWakeSpacing(m)
	}
	for _, x := range frame.Flights {
		f, ok := r.flight(&frame, x)
		if !ok {
			r.SkippedFlights++
			continue
		}
		state.Flights = append(state.Flights, f)
	}
	// Do not leak published sequence order through the observation order.
	slices.SortFunc(state.Flights, func(a, b aman.AMANFlight) int { return cmp.Compare(a.Callsign, b.Callsign) })
	// Follow the stack passes in resequenceWithOptions, retaining allocator
	// acceptance separately and excluding downstream approach admissions.
	var settled sequenceChanges
	if slices.ContainsFunc(state.Flights, func(f aman.AMANFlight) bool {
		return f.PendingHoldingLevel != nil && !holdingLevelSettling(f, frame.At)
	}) {
		s.refreshHoldingPlanTimings(&state)
		s.applyHoldingStackOrders(&state, frame.At, "", &settled, true)
	}
	changes, ok := s.resequenceCurrent(&state, frame.At, nil, "")
	r.SpacingWarnings += len(changes.ExposedTMASpacing)
	if !ok {
		r.Routine.Rejected++
		r.prior = nil
		return
	}
	s.applySettledHoldingStackOrders(&state, frame.At, "", &changes)
	r.stacks = map[aman.Callsign]aman.AMANFlight{}
	for _, f := range state.Flights {
		if aman.ActiveHoldingEpisode(f) != nil {
			r.stacks[f.Callsign] = f
			if aman.ActiveHoldingStackReleaseOrder(f) != nil {
				r.RankedHolders++
			}
		}
	}
	for _, op := range changes.Operations {
		if op.Kind == "gap_fill" {
			r.GapFills++
		}
	}
	plan := map[aman.Callsign]replayTarget{}
	for _, f := range state.Flights {
		if f.Slot == nil {
			r.Unassigned++
			continue
		}
		target := replayTarget{slot: *f.Slot}
		if p := f.Prediction.HoldingPlan; p != nil {
			target.eat = p.ApproachReleaseTime
		}
		plan[f.Callsign] = target
	}
	r.measure(frame.At, state.Flights, plan)
	r.record(&r.Routine, frame.At, plan)
}

// From backend, set AMAN_UNATTENDED_INPUT to a private NDJSON stream of
// stabilityFrame values, then run go test -count=1 -v -run '^TestUnattendedEKCH$' ./internal/aman/operational.
// Start at revision 1. Include one session, one group, RFC3339 timestamps,
// and a complete flight roster per frame. Map holding_information.holding to
// Clearance, holding_information.cleared_altitude to cleared_altitude, and supply post_holding_transit_seconds independently of slot times.
// Use AMAN_FIXED_RATE=1 to retain the first rate or AMAN_EQUAL_HM=1 for
// experimental H-to-M spacing equal to M-to-M. Counts accumulate across
// snapshots, including repeated pairs. Recorded traffic still reflects ATC actions.
func TestUnattendedEKCH(t *testing.T) {
	path := os.Getenv("AMAN_UNATTENDED_INPUT")
	if path == "" {
		t.Skip("optional local traffic recording")
	}
	fp, err := os.Open(path)
	require.NoError(t, err)
	defer fp.Close()
	config, err := terminal.LoadFile("../../../config/aman/ekch-terminal-2612.json")
	require.NoError(t, err)
	s := Service{deps: Dependencies{Terminal: config}}
	var replay unattendedReplay
	replay.equalHM = os.Getenv("AMAN_EQUAL_HM") == "1"
	var prior stabilityFrame
	fixed := os.Getenv("AMAN_FIXED_RATE") == "1"
	dec := json.NewDecoder(fp)
	for {
		var frame stabilityFrame
		err = dec.Decode(&frame)
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		require.True(t, frame.At.After(prior.At))
		require.Greater(t, frame.Revision, prior.Revision)
		require.NotEmpty(t, frame.Group.ID)
		require.NotZero(t, frame.Group.Rate)
		require.False(t, frame.Group.Effective.IsZero())
		require.False(t, frame.Group.Effective.After(frame.At))
		if prior.Revision != 0 {
			require.Equal(t, prior.Group.ID, frame.Group.ID)
			require.Equal(t, prior.Session, frame.Session)
			if frame.Group.Rate != prior.Group.Rate {
				require.True(t, frame.Group.Effective.After(prior.Group.Effective))
			}
		} else {
			require.EqualValues(t, 1, frame.Revision)
		}
		replay.update(&s, frame, fixed)
		prior = frame
	}
	require.Positive(t, replay.Routine.Accepted)
	report, err := json.Marshal(replay)
	require.NoError(t, err)
	t.Logf("fixed=%t equalHM=%t %s", fixed, replay.equalHM, report)
}

func TestUnattendedIgnoresRecordedDecisions(t *testing.T) {
	s, state, now := holdingPriorityExchangeFixture()
	var frame stabilityFrame
	frame.At, frame.Revision = now, 1
	frame.Group.ID, frame.Group.Rate, frame.Group.Effective = state.RunwayGroups[0].ID, 40, now.Add(-time.Hour)
	run := func(edited bool) unattendedReplay {
		var replay unattendedReplay
		step := frame
		for i := 0; i < 3; i++ {
			x := stabilityFlight{Callsign: "AAA", Family: "TESPI", State: aman.StateStable, Freeze: aman.FreezeNone, Wake: "M", Status: aman.DataFresh, Raw: now.Add(25 * time.Minute), ETA: now.Add(25 * time.Minute)}
			if edited {
				step.Kind = "controller"
				x.Slot = aman.Slot{Time: now.Add(time.Hour), Sequence: 8}
				x.Protection = "manual_order"
				if i == 1 {
					x.Freeze = aman.FreezeManual
					x.ETA = x.Slot.Time
				}
			}
			if i == 2 {
				x.Freeze = aman.FreezeSuperstable
			}
			step.Flights = []stabilityFlight{x}
			replay.update(s, step, false)
			step.At = step.At.Add(time.Minute)
			step.Revision++
		}
		return replay
	}
	ref, edited := run(false), run(true)
	require.Equal(t, 3, ref.Routine.Accepted)
	require.Equal(t, ref.stabilityReplay, edited.stabilityReplay)
	require.Zero(t, ref.Routine.Slot.Changes)
	require.True(t, ref.previous["AAA"].slot.Time.Before(now.Add(time.Hour)))
}

func TestUnattendedRateAndHoldEvidence(t *testing.T) {
	_, state, now := holdingPriorityExchangeFixture()
	var frame stabilityFrame
	frame.At = now
	frame.Group.ID, frame.Group.Rate, frame.Group.Effective = state.RunwayGroups[0].ID, 40, now.Add(-time.Hour)
	var recorded, fixed unattendedReplay
	for _, rate := range []uint32{40, 44, 44} {
		frame.Group.Rate = rate
		recorded.runway(frame, false)
		fixed.runway(frame, true)
		frame.Group.Effective = now
	}
	require.Len(t, recorded.rates, 2)
	require.EqualValues(t, 44, recorded.rates[1].ArrivalsPerHour)
	require.Len(t, fixed.rates, 1)
	require.EqualValues(t, 40, fixed.rates[0].ArrivalsPerHour)
	var flights []aman.AMANFlight
	plan := map[aman.Callsign]replayTarget{}
	for i, hold := range []string{"TESPI", "MONAK", "TIDVU"} {
		entered := now.Add(time.Duration(i*6-18) * time.Minute)
		x := stabilityFlight{Callsign: hold, Clearance: hold, Hold: hold, Family: hold, Started: &entered, FixETA: &now, TransitSeconds: 600, Raw: now.Add(10 * time.Minute), Status: aman.DataFresh, State: aman.StateStable, Freeze: aman.FreezeNone}
		f, ok := recorded.flight(&frame, x)
		require.True(t, ok)
		require.Equal(t, 10*time.Minute, holdingTransit(f))
		flights = append(flights, f)
		plan[f.Callsign] = replayTarget{eat: now.Add(time.Duration(12-7*i) * time.Minute)}
	}
	recorded.measure(now, flights, plan)
	require.Equal(t, 3, recorded.HoldingObservations)
	require.Equal(t, 1, recorded.OverdueMinute)
	require.Equal(t, 1, recorded.CrossHoldPairs)
	require.Equal(t, 1, recorded.LaterFirst)
	require.Equal(t, 1, recorded.LargeOvertakes)
}

func TestUnattendedManualFreezeTransition(t *testing.T) {
	now := time.Unix(100000, 0)
	var frame stabilityFrame
	frame.At = now
	r := unattendedReplay{}
	r.previous = map[aman.Callsign]replayTarget{"AAA": {slot: aman.Slot{Time: now.Add(time.Hour)}}}
	x := stabilityFlight{Callsign: "AAA", Freeze: aman.FreezeManual, Raw: now.Add(time.Minute), ETA: now.Add(time.Hour)}
	_, ok := r.flight(&frame, x)
	require.True(t, ok)
	x.Freeze = aman.FreezeTMA
	f, ok := r.flight(&frame, x)
	require.True(t, ok)
	require.Equal(t, &x.Raw, f.FrozenOperationalTETA)
	x.Freeze = ""
	f, ok = r.flight(&frame, x)
	require.True(t, ok)
	require.Equal(t, aman.FreezeNone, f.FreezeReason)
	require.Nil(t, f.FrozenSlot)
	require.Empty(t, r.manual)
}

func TestUnattendedStackLevels(t *testing.T) {
	// Use a synthetic future runway opening so both releases stay ahead of the level change.
	s, state, now := denseHoldingStackFixture(t, "ARRIVAL-22L", "LUGAS-HOLD", "")
	var r unattendedReplay
	var frame stabilityFrame
	frame.At, frame.Revision = now, 1
	frame.Group.ID, frame.Group.Rate, frame.Group.Effective = state.RunwayGroups[0].ID, 20, *state.RunwayGroups[0].RateEffectiveAt
	for i, name := range []string{"UPPER", "LOWER"} {
		entered := now.Add(time.Duration(i-10) * time.Minute)
		eta := now.Add(time.Duration(21+6*i) * time.Minute)
		level := int32(9000 - i*1000)
		frame.Flights = append(frame.Flights, stabilityFlight{Callsign: name, Clearance: "LUGAS", Hold: "LUGAS-HOLD", Family: "STAR", Started: &entered, FixETA: &now, TransitSeconds: 600, Raw: eta, ETA: eta, Status: aman.DataFresh, State: aman.StateStable, Freeze: aman.FreezeNone, Level: &level, Wake: "M"})
	}
	for i := 1; i <= 2; i++ {
		r.update(s, frame, false)
		require.Equal(t, i, r.LevelPairs)
		require.Zero(t, r.HigherFirst)
		require.True(t, r.previous["LOWER"].eat.Before(r.previous["UPPER"].eat))
		require.Equal(t, 2*i, r.RankedHolders)
		frame.At = frame.At.Add(time.Minute)
		frame.Revision++
	}
	level := int32(7000)
	frame.Flights[0].Level = &level
	r.update(s, frame, false)
	require.Equal(t, 2, r.LevelPairs)
	frame.At = frame.At.Add(holdingLevelSettleDelay)
	frame.Revision++
	r.update(s, frame, false)
	require.Equal(t, 3, r.LevelPairs)
	require.True(t, r.previous["UPPER"].eat.Before(r.previous["LOWER"].eat))
	require.Zero(t, r.HigherFirst)
}

func TestUnattendedStackReleaseMinutes(t *testing.T) {
	_, state, now := denseHoldingStackFixture(t, "ARRIVAL-22L", "LUGAS-HOLD", "")
	for i := range state.Flights[:2] {
		f := &state.Flights[i]
		f.LatestObservation.Destination = "EKCH"
		f.PendingHoldingLevel = nil
	}
	upper, lower := state.Flights[0], state.Flights[1]
	require.Greater(t, *holdingStackAltitude(upper), *holdingStackAltitude(lower))
	at := now.Truncate(time.Minute).Add(5 * time.Minute)
	plan := map[aman.Callsign]replayTarget{upper.Callsign: {eat: at.Add(59 * time.Second)}, lower.Callsign: {eat: at}}
	var r unattendedReplay
	r.measure(now, state.Flights[:2], plan)
	require.Equal(t, 1, r.EqualRelease)
	plan[lower.Callsign] = replayTarget{eat: at.Add(time.Minute)}
	r.measure(now, state.Flights[:2], plan)
	require.Equal(t, 1, r.HigherFirst)
	require.Equal(t, 2, r.LevelPairs)
	require.Zero(t, r.CrossHoldPairs)
}
