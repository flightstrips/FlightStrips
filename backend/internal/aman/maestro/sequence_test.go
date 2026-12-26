package maestro

import (
	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/prediction"
	"FlightStrips/internal/aman/terminal"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestCommittedSequence(t *testing.T) {
	cfg, err := terminal.LoadFile("../../../config/aman/ekch-terminal-2612.json")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1800000000, 0).UTC()
	const group = "ARRIVAL-30"
	family, fix, aircraft, wake := "MONAK", "KUBIS", "B738", "M"
	eta, initial := now.Add(8*time.Minute), now.Add(17*time.Minute)
	makeFlight := func(cs string, pos int) aman.AMANFlight {
		return aman.AMANFlight{
			Callsign: cs, SelectedSTARFamily: &family, SelectedFeederFix: &fix,
			State: aman.StateStable, FreezeReason: aman.FreezeSuperstable, DataStatus: aman.DataFresh,
			Slot:              &aman.Slot{RunwayGroupID: group, Time: now.Add(time.Duration(18+pos*2) * time.Minute), Sequence: pos},
			InitialTiming:     &aman.FlightInitialTiming{RunwayETA: &initial},
			LatestObservation: &aman.FlightObservation{Callsign: cs, Destination: "EKCH", Origin: "ENGM", AircraftType: &aircraft, WakeCategory: &wake, FiledRoute: new("PRIVATE")},
			Prediction: &aman.Prediction{Publishable: true, RawTETA: now.Add(18 * time.Minute),
				RouteFeederETA: &aman.FeederETAState{ETA: &eta, Source: aman.FeederETASourceRoute},
				Calculation:    &aman.PredictionCalculation{Legs: []aman.PredictionLeg{{To: fix, Duration: 8 * time.Minute}, {To: "30", Duration: 10 * time.Minute}}}},
		}
	}
	s := aman.AirportState{Airport: "EKCH", GeneratedAt: now, ActiveRunwayGroups: []aman.RunwayGroupID{group},
		RunwayGroups: []aman.RunwayGroupPolicy{{ID: "ARRIVAL-22L", Selected: true}, {ID: group, ActiveRatePerHour: 40}},
		Flights:      []aman.AMANFlight{makeFlight("SAS2", 2), makeFlight("SAS1", 1)}}
	s.Flights[1].FeederETA = &aman.FeederETAState{Source: aman.FeederETASourceManual, ETA: &initial}
	out := Project(s, cfg)
	if len(out.Runways) != 2 || out.Runways[0].Active || out.Runways[1] != (Runway{"EKCH", "30", true, 90}) ||
		len(out.Sequence) != 2 || out.Sequence[1].Position != 2 || s.Flights[0].Callsign != "SAS2" {
		t.Fatal(out)
	}
	want := Arrival{Callsign: "SAS1", Aircraft: "B738", Wake: "M", Origin: "ENGM", Destination: "EKCH", InitialETA: initial.Unix(),
		Runway: "30", Position: 1, Family: "MONAK", Fix: "KUBIS", STA: now.Unix() + 600, Guidance: 120, FeederMinutes: 8,
		RunwaySeconds: 1200, TransitSeconds: 600, DestinationSeconds: 1080, State: 2, Delay: 180}
	if out.Sequence[0] != want {
		t.Fatalf("got %+v want %+v", out.Sequence[0], want)
	}
	t.Run("canonical feeder assignment and metadata", func(t *testing.T) {
		aliased := cfg
		aliased.FixAliases = []terminal.FixAlias{{Alias: "OLD", Canonical: "KUBIS"}}
		aliased.Paths = []terminal.Path{{RunwayGroup: group, STARFamily: "MONAK", FeederFix: "OLD"}}
		got := Project(s, aliased)
		if len(got.Sequence) != 2 || got.Sequence[0] != want || len(got.Feeders) != 1 ||
			len(got.Feeders[0].Fixes) != 1 || got.Feeders[0].Fixes[0] != fix {
			t.Fatalf("expected canonical feeder for both flights, got %+v", got)
		}
	})
	b, err := json.Marshal(out)
	if err != nil || strings.Contains(string(b), "PRIVATE") || !strings.Contains(string(b), `"ttlttg_ff":120`) || !strings.Contains(string(b), `"fixes":["KUBIS"]`) {
		t.Fatal(string(b), err)
	}
	t.Run("withhold retained ETA during a prediction spike", func(t *testing.T) {
		f := makeFlight("SAS1", 1)
		f.Prediction.GeometryDigest = "same-route"
		raw := *f.Prediction
		raw.GeneratedAt = now
		raw.RawTETA = now.Add(12 * time.Minute)
		raw.RouteFeederETA = &aman.FeederETAState{Source: aman.FeederETASourcePassed, Passed: true}
		filtered, accepted, _ := prediction.Filter(f, raw, nil, false, false)
		if accepted || filtered.PredictionFilter.Pending == nil || filtered.PredictionFilter.Unreliable {
			t.Fatal("expected an unresolved spike with retained timing")
		}
		// Physical progress advances even though the previous ETA is still ahead.
		filtered.RouteProgress = &aman.RouteProgress{GeometryDigest: "same-route", LegIndex: 1}
		state := s
		state.Flights = []aman.AMANFlight{filtered, s.Flights[0]}
		if rows := Project(state, cfg).Sequence; len(rows) != 1 || rows[0].Callsign != "SAS2" {
			t.Fatalf("expected only the unaffected arrival, got %+v", rows)
		}

		// A subsequent observation can disprove the spike and restore guidance.
		fresh := *f.Prediction
		fresh.GeneratedAt = now.Add(10 * time.Second)
		nextETA := eta.Add(time.Minute)
		fresh.RouteFeederETA = &aman.FeederETAState{Source: aman.FeederETASourceRoute, ETA: &nextETA}
		resolved, accepted, _ := prediction.Filter(filtered, fresh, &nextETA, false, false)
		if !accepted {
			t.Fatal("expected the filter to accept the corrected observation")
		}
		resolved.Prediction = &fresh
		resolved.RouteProgress = &aman.RouteProgress{GeometryDigest: "same-route"}
		state.GeneratedAt = fresh.GeneratedAt
		state.Flights[0] = resolved
		if rows := Project(state, cfg).Sequence; len(rows) != 2 || rows[0].Callsign != "SAS1" || rows[0].Guidance != 60 {
			t.Fatalf("expected updated feeder guidance, got %+v", rows)
		}
	})
	for name, change := range map[string]func(*aman.AMANFlight){
		"wrong runway path":   func(f *aman.AMANFlight) { f.SelectedFeederFix = new("NEKSO") },
		"removed":             func(f *aman.AMANFlight) { f.State = aman.StateRemoved },
		"missing observation": func(f *aman.AMANFlight) { f.LatestObservation = nil },
		"unpublishable":       func(f *aman.AMANFlight) { f.Prediction.Publishable = false },
		"pending route":       func(f *aman.AMANFlight) { f.Prediction.RouteProjectionPending = true },
		"runway change":       func(f *aman.AMANFlight) { f.RunwayChangePending = true },
		"path change":         func(f *aman.AMANFlight) { f.ArrivalPathChanged = true },
		"new geometry":        func(f *aman.AMANFlight) { f.RouteProgress = &aman.RouteProgress{GeometryDigest: "new"} },
		"past ETA":            func(f *aman.AMANFlight) { f.Prediction.RouteFeederETA.ETA = new(now.Add(-time.Second)) },
		"inactive runway":     func(f *aman.AMANFlight) { f.Slot.RunwayGroupID = "ARRIVAL-22L"; f.SelectedFeederFix = new("NEKSO") },
	} {
		f := makeFlight("SAS1", 1)
		change(&f)
		s.Flights = []aman.AMANFlight{f}
		if rows := Project(s, cfg).Sequence; len(rows) != 0 || rows == nil {
			t.Errorf("%s: %v", name, rows)
		}
	}
}
