package operational

import (
	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/terminal"
	"encoding/json"
	"github.com/stretchr/testify/require"
	"io"
	"os"
	"slices"

	"testing"
	"time"
)

// Offline EKCH playback, one runway and one session per input. The recording
// supplies facts, not private command links. Mark known edits as controller
// and inferred discontinuities (e.g. a rate change) as boundary. Both adopt
// the published plan. Never infer that a changed slot alone was an edit.
type stabilityFrame struct {
	Session  int
	At       time.Time
	Revision aman.SequenceRevision
	Kind     string
	Group    struct {
		ID        aman.RunwayGroupID
		Effective time.Time `json:"rate_effective_at"`
		Rate      uint32    `json:"active_rate_per_hour"`
	}
	Flights []stabilityFlight
}

type stabilityFlight struct {
	TransitSeconds int64  `json:"post_holding_transit_seconds"`
	Clearance      string // holding_information.holding, empty when absent from the holding list
	Callsign       string
	Slot           aman.Slot
	Family         string            `json:"star_family"`
	Wake           string            `json:"wake_category"`
	Hold           string            `json:"holding_fix"`
	Started        *time.Time        `json:"holding_started_at"`
	FixETA         *time.Time        `json:"holding_fix_eta"`
	Release        *time.Time        `json:"approach_release_time"`
	Level          *int32            `json:"cleared_altitude"`
	Status         aman.DataStatus   `json:"data_status"`
	State          aman.FlightState  `json:"lifecycle_state"`
	Freeze         aman.FreezeReason `json:"freeze_reason"`
	Protection     string            `json:"slot_protection_reason"`
	Raw            time.Time         `json:"raw_teta"`
	ETA            time.Time         `json:"operational_teta"`
}

func (x stabilityFlight) reconstruct(frame *stabilityFrame, previous map[aman.Callsign]replayTarget) aman.AMANFlight {
	group := frame.Group.ID
	x.Slot.RunwayGroupID = group
	if x.ETA.IsZero() {
		x.ETA = x.Slot.Time
	}
	f := operationalFlight(x.Callsign, group, x.Family, x.Wake, x.ETA)
	f.State, f.DataStatus, f.SelectedSTARFamily = x.State, x.Status, &x.Family
	f.LatestObservation.Destination = "EKCH"
	f.Prediction.RawTETA, f.Prediction.GeneratedAt, f.Prediction.HoldingFixETA = x.Raw, frame.At, x.FixETA
	f.Slot, f.FreezeReason = &x.Slot, x.Freeze
	if x.Freeze != aman.FreezeNone {
		f.FrozenSlot, f.FrozenAt, f.FrozenOperationalTETA = f.Slot, &frame.At, &x.ETA
	} else if x.Protection == "manual_order" {
		rank := x.Slot.Sequence
		f.ManualOrder = &rank
	} else if old, ok := previous[f.Callsign]; ok {
		// The current roster is sorted by the inherited times below.
		slot := old.slot

		slot.Revision = frame.Revision
		f.Slot = &slot
	}
	// During an outage refreshHoldingPlanTimings keeps the accepted plan.
	// The replay only records its release clock, independently of slot ownership.
	if old, ok := previous[f.Callsign]; ok && !old.eat.IsZero() && retainedTimingUnavailable(f) {
		f.Prediction.HoldingPlan = &aman.HoldingPlan{ApproachReleaseTime: old.eat}
	}
	if x.Hold != "" {
		f.SelectedHolding = &x.Hold
	}
	if x.Clearance != "" {
		fix := x.Clearance
		entered := frame.At
		if x.Started != nil && x.Hold != "" {
			entered = *x.Started
			f.HoldingStack = &aman.HoldingStackState{HoldingID: x.Hold, Confirmed: true, FirstObservedAt: entered, CandidateObservedAt: frame.At}
			if x.Release != nil && x.Release.Before(x.Slot.Time) {
				f.HoldingReleaseBasis = &aman.HoldingReleaseBasis{HoldingID: x.Hold, Fix: fix, RunwayGroupID: group, HoldingEntryTime: entered, PostHoldingTransit: x.Slot.Time.Sub(*x.Release)}
			}
		}
		f.HoldingClearance = &aman.HoldingClearance{Hold: fix, HoldType: aman.HoldingClearanceEnroute, ObservedAt: entered, ClearedAltitude: x.Level}
	}
	return f
}

func (r *stabilityReplay) step(t *testing.T, s *Service, frame stabilityFrame, relaxed bool) {
	g := frame.Group
	counts := &r.Routine
	switch frame.Kind {
	case "controller":
		counts = &r.Controller
	case "boundary":
		counts = &r.Boundary
	case "", "routine":
	default:
		t.Fatalf("unknown frame kind %q", frame.Kind)
	}
	if counts != &r.Routine || r.previous == nil {
		plan := map[aman.Callsign]replayTarget{}
		for _, x := range frame.Flights {
			x.Slot.RunwayGroupID = g.ID
			target := replayTarget{slot: x.Slot}
			if x.Release != nil {
				target.eat = *x.Release
			}
			plan[aman.Callsign(x.Callsign)] = target
		}
		if r.previous == nil {
			counts = &r.Boundary
		}
		r.prior = nil
		r.record(counts, frame.At, plan)
		r.prior = nil
		return
	}
	state := aman.AirportState{Airport: "EKCH", Revision: frame.Revision, GeneratedAt: frame.At, RunwayGroups: []aman.RunwayGroupPolicy{{ID: g.ID, ActiveRatePerHour: g.Rate, RateEffectiveAt: &g.Effective}}}
	if relaxed {
		m := state.WakeSpacing()
		m[2][1] = m[1][1]
		state.SetWakeSpacing(m)
	}
	for _, x := range frame.Flights {
		state.Flights = append(state.Flights, x.reconstruct(&frame, r.previous))
	}
	slices.SortStableFunc(state.Flights, func(a, b aman.AMANFlight) int { return a.Slot.Time.Compare(b.Slot.Time) })
	for i := range state.Flights {
		state.Flights[i].Slot.Sequence = i + 1
	}
	if _, ok := s.resequenceCurrent(&state, frame.At, nil, ""); !ok {
		counts.Rejected++
		r.prior = nil
		return
	}
	plan := map[aman.Callsign]replayTarget{}
	for _, f := range state.Flights {
		if f.Slot == nil {
			continue
		}
		target := replayTarget{slot: *f.Slot}
		if p := f.Prediction.HoldingPlan; p != nil {
			target.eat = p.ApproachReleaseTime
		}
		plan[f.Callsign] = target
	}
	r.record(counts, frame.At, plan)
}

// AMAN_STABILITY_INPUT points to a local stream of JSON stabilityFrame
// objects. Never commit recordings. EAT here means planned hold release.
func TestEKCHStabilityReplay(t *testing.T) {
	path := os.Getenv("AMAN_STABILITY_INPUT")
	if path == "" {
		t.Skip("optional local recording")
	}
	fp, err := os.Open(path)
	require.NoError(t, err)
	defer fp.Close()
	config, err := terminal.LoadFile("../../../config/aman/ekch-terminal-2612.json")
	require.NoError(t, err)
	s := Service{deps: Dependencies{Terminal: config}}
	var replay stabilityReplay
	var prior stabilityFrame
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
		if prior.Revision != 0 {
			require.Equal(t, prior.Group.ID, frame.Group.ID)
		}
		replay.step(t, &s, frame, os.Getenv("AMAN_EQUAL_HM") == "1")
		prior = frame
	}
	require.Positive(t, replay.Routine.Accepted)
	report, err := json.Marshal(replay)
	require.NoError(t, err)
	t.Log(string(report))
}
