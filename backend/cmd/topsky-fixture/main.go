// Command topsky-fixture prints one synthetic MAESTRO snapshot for offline
// TopSky checks. It never connects to a session or writes a plugin file.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/maestro"
	"FlightStrips/internal/aman/navdata"
	"FlightStrips/internal/aman/terminal"
)

func main() {
	mode := flag.String("mode", "fresh", "fresh, stale, past or withdrawn")
	flag.Parse()
	now := time.Now().UTC().Truncate(time.Second)
	switch *mode {
	case "fresh", "past", "withdrawn", "stale":
	default:
		flag.Usage()
		os.Exit(2)
	}
	if err := json.NewEncoder(os.Stdout).Encode(snapshot(now, *mode)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

const group = "ARRIVAL-22L"

func snapshot(now time.Time, mode string) maestro.Snapshot {
	if mode == "stale" {
		now = now.Add(-11 * time.Minute)
	}
	var flights []aman.AMANFlight
	for i, delta := range []int{120, -120, 0, 11} {
		sta := now.Add(time.Duration(15+5*i) * time.Minute)
		if mode == "past" && i == 0 {
			// Keep ETA two minutes ahead so negative eet_ff cannot
			// independently suppress this past-STA probe as already passed.
			sta = now.Add(-4 * time.Minute)
			delta = -360
		}
		flight := arrival(fmt.Sprintf("FST10%d", i+1), sta, delta)
		if mode == "withdrawn" {
			flight.Prediction.RouteFeederETA = &aman.FeederETAState{Source: aman.FeederETASourcePassed, Passed: true}
		}
		flight.Slot.Sequence = i + 1
		flights = append(flights, flight)
	}
	return project(now, flights)
}

func project(now time.Time, flights []aman.AMANFlight) maestro.Snapshot {
	state := aman.AirportState{
		Flights: flights, Airport: "EKCH", GeneratedAt: now,
		RunwayGroups: []aman.RunwayGroupPolicy{{ID: group, Selected: true, ActiveRatePerHour: 36}},
	}
	config := terminal.Configuration{
		Airport:      "EKCH",
		RunwayGroups: []terminal.RunwayGroup{{ID: group, Runways: []navdata.RunwayID{"22L"}}},
		Paths:        []terminal.Path{{STARFamily: "ERNOV", FeederFix: "ERNOV", RunwayGroup: group}},
	}
	return maestro.Project(state, config)
}

func arrival(callsign string, sta time.Time, delta int) aman.AMANFlight {
	fix, aircraft, wake := "ERNOV", "A320", "M"
	eta := sta.Add(-time.Duration(delta) * time.Second)
	slot := sta.Add(12 * time.Minute)
	// A holding-derived crossing already includes the schedule. Keep the
	// physical route estimate independent, and runway loss fixed at one minute.
	scheduled := &aman.FeederETAState{Source: aman.FeederETASourceHolding, ETA: &sta}
	return aman.AMANFlight{
		Callsign: callsign, State: aman.StateStable, DataStatus: aman.DataFresh,
		LatestObservation:  &aman.FlightObservation{Callsign: callsign, AircraftType: &aircraft, WakeCategory: &wake, Origin: "ESSA", Destination: "EKCH"},
		SelectedSTARFamily: &fix, SelectedFeederFix: &fix, DerivedFeederETA: scheduled, FeederETA: scheduled,
		Slot: &aman.Slot{Time: slot, RunwayGroupID: group, Sequence: 1},
		Prediction: &aman.Prediction{
			Publishable: true, RawTETA: slot.Add(-time.Minute),
			RouteFeederETA: &aman.FeederETAState{Source: aman.FeederETASourceRoute, ETA: &eta},
		},
	}
}
