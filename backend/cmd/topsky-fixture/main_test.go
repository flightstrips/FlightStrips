package main

import (
	"testing"
	"time"

	"FlightStrips/internal/aman"
)

func TestFeederClocks(t *testing.T) {
	now := time.Unix(1800000000, 0).UTC()
	rows := snapshot(now, "fresh").Sequence
	if len(rows) != 4 {
		t.Fatal(rows)
	}
	for i, delta := range []int64{120, -120, 0, 11} {
		row := rows[i]
		sta := int64(900 + i*300)
		if row.Guidance != delta || row.STA != now.Unix()+sta ||
			row.FeederMinutes != (sta-delta)/60 || row.TransitSeconds != int64(720) ||
			row.RunwaySeconds != sta+720 || row.DestinationSeconds != sta+660 || row.Delay != int64(60) {
			t.Errorf("unexpected clocks for delta %d: %v", delta, row)
		}
	}
}

func TestExpiryProbes(t *testing.T) {
	now := time.Unix(1800000000, 0).UTC()
	stale := snapshot(now, "stale")
	if stale.Data.Timestamp != now.Unix()-660 ||
		stale.Sequence[0].STA != now.Unix()+240 {
		t.Fatal("aged snapshot must still have future feeder times")
	}
	past := snapshot(now, "past")
	rows := past.Sequence
	if past.Data.Timestamp != now.Unix() || rows[0].STA != now.Unix()-240 ||
		rows[0].FeederMinutes != int64(2) || rows[0].Guidance != int64(-360) || rows[1].STA != now.Unix()+1200 {
		t.Fatal("past STA must have a fresh timestamp and future control row")
	}
	if rows := snapshot(now, "withdrawn").Sequence; rows == nil || len(rows) != 0 {
		t.Fatalf("want empty replacement array, got %#v", rows)
	}
}

func TestNoFallbackToRunwayOrScheduledEstimate(t *testing.T) {
	now := time.Unix(1800000000, 0).UTC()
	for name, change := range map[string]func(*aman.AMANFlight){
		"legacy":      func(f *aman.AMANFlight) { f.Prediction.RouteFeederETA = nil },
		"unpublished": func(f *aman.AMANFlight) { f.Prediction.Publishable = false },
		"wrong fix":   func(f *aman.AMANFlight) { f.SelectedFeederFix = new("NEKSO") },
		"scheduled":   func(f *aman.AMANFlight) { f.Prediction.RouteFeederETA = f.DerivedFeederETA },
		"passed":      func(f *aman.AMANFlight) { f.Prediction.RouteFeederETA.Passed = true },
		"stale":       func(f *aman.AMANFlight) { f.DataStatus = aman.DataStale },
		"landed":      func(f *aman.AMANFlight) { f.State = aman.StateLanded },
		"released":    func(f *aman.AMANFlight) { f.Slot = nil },
		"desequenced": func(f *aman.AMANFlight) { f.SequenceDisposition = aman.SequenceDispositionDesequenced },
	} {
		f := arrival("FST101", now.Add(time.Hour), 120)
		change(&f)
		if row := project(now, []aman.AMANFlight{f}).Sequence; len(row) != 0 {
			t.Errorf("%s: unexpected guidance %v", name, row)
		}
	}
}
