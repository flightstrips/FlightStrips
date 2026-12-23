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

type object = map[string]any

func snapshot(now time.Time, mode string) object {
	if mode == "stale" {
		now = now.Add(-11 * time.Minute)
	}
	sequence := []object{}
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
		if row := feederRow(now, flight, i+1); row != nil {
			sequence = append(sequence, row)
		}
	}
	return object{
		"data":     object{"icao": "EKCH", "source": "EKCH_FMP", "timestamp": now.Unix()},
		"wind":     object{"10k_deg": -1, "10k_kts": -1, "sfc_deg": -1, "sfc_kts": -1, "sfc_auto": false},
		"airports": []object{{"icao": "EKCH"}},
		"runways":  []object{{"icao": "EKCH", "id": "22L", "active": true, "rate": 100}},
		"feeders":  []object{{"icao": "EKCH", "id": "E", "name": "ERNOV", "fixes": []string{"ERNOV"}}},
		"sequence": sequence,
	}
}

func arrival(callsign string, sta time.Time, delta int) aman.AMANFlight {
	fix := "ERNOV"
	eta := sta.Add(-time.Duration(delta) * time.Second)
	slot := sta.Add(12 * time.Minute)
	// A holding-derived crossing already includes the schedule. Keep the
	// physical route estimate independent, and runway loss fixed at one minute.
	scheduled := &aman.FeederETAState{Source: aman.FeederETASourceHolding, ETA: &sta}
	return aman.AMANFlight{
		Callsign: callsign, State: aman.StateStable, DataStatus: aman.DataFresh,
		SelectedFeederFix: &fix, DerivedFeederETA: scheduled, FeederETA: scheduled,
		Slot: &aman.Slot{Time: slot},
		Prediction: &aman.Prediction{
			Publishable: true, RawTETA: slot.Add(-time.Minute),
			RouteFeederETA: &aman.FeederETAState{Source: aman.FeederETASourceRoute, ETA: &eta},
		},
	}
}

// feederRow uses FlightStrips clocks with the fixed scenario's aircraft,
// airport and runway metadata. MAESTRO v1.1 section 2.2 uses mixed units.
func feederRow(now time.Time, f aman.AMANFlight, position int) object {
	if f.State != aman.StateStable || f.DataStatus != aman.DataFresh || !f.SequenceDisposition.Participates() ||
		f.SelectedFeederFix == nil || *f.SelectedFeederFix != "ERNOV" {
		return nil
	}
	sta := aman.ScheduledFeederTime(f)
	if sta == nil || sta.IsZero() {
		return nil
	}
	route := f.Prediction.RouteFeederETA
	if route == nil || route.Source != aman.FeederETASourceRoute || route.Passed || route.ETA == nil || route.ETA.IsZero() {
		return nil
	}
	slot, initial := f.Slot.Time.Unix(), f.Prediction.RawTETA.Unix()
	return object{
		"callsign": f.Callsign, "atyp": "A320", "wtc": "M", "adep": "ESSA", "ades": "EKCH",
		"initial_eta": initial, "rwy": "22L", "rwy_seq": position,
		"feeder_group": "ERNOV", "ff": *f.SelectedFeederFix, "sta_ff": sta.Unix(),
		"ttlttg_ff": sta.Unix() - route.ETA.Unix(),
		"eet_ff":    (route.ETA.Unix() - now.Unix()) / 60, "eet_rwy": slot - now.Unix(),
		"eet_ff_to_rwy": slot - sta.Unix(), "eet_ades": initial - now.Unix(),
		"state": 1, "delay_total": slot - initial, "lost": false, "slot_before": 0, "slot_after": 0,
	}
}
