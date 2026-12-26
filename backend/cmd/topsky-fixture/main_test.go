package main

import (
	"testing"
	"time"

	"FlightStrips/internal/aman"
)

func TestFeederClocks(t *testing.T) {
	now := time.Unix(1800000000, 0).UTC()
	rows := snapshot(now, "fresh")["sequence"].([]object)
	if len(rows) != 4 {
		t.Fatal(rows)
	}
	for i, delta := range []int64{120, -120, 0, 11} {
		row := rows[i]
		sta := int64(900 + i*300)
		if row["ttlttg_ff"] != delta || row["sta_ff"] != now.Unix()+sta ||
			row["eet_ff"] != (sta-delta)/60 || row["eet_ff_to_rwy"] != int64(720) ||
			row["eet_rwy"] != sta+720 || row["eet_ades"] != sta+660 || row["delay_total"] != int64(60) {
			t.Errorf("unexpected clocks for delta %d: %v", delta, row)
		}
	}
}

func TestExpiryProbes(t *testing.T) {
	now := time.Unix(1800000000, 0).UTC()
	stale := snapshot(now, "stale")
	if stale["data"].(object)["timestamp"] != now.Unix()-660 ||
		stale["sequence"].([]object)[0]["sta_ff"] != now.Unix()+240 {
		t.Fatal("aged snapshot must still have future feeder times")
	}
	past := snapshot(now, "past")
	rows := past["sequence"].([]object)
	if past["data"].(object)["timestamp"] != now.Unix() || rows[0]["sta_ff"] != now.Unix()-240 ||
		rows[0]["eet_ff"] != int64(2) || rows[0]["ttlttg_ff"] != int64(-360) || rows[1]["sta_ff"] != now.Unix()+1200 {
		t.Fatal("past STA must have a fresh timestamp and future control row")
	}
	if rows := snapshot(now, "withdrawn")["sequence"].([]object); rows == nil || len(rows) != 0 {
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
		if row := feederRow(now, f, 1); row != nil {
			t.Errorf("%s: unexpected guidance %v", name, row)
		}
	}
}
