// Package maestro projects committed AMAN state to the MAESTRO 1.1
// sequence file (§2.2). Only explicitly selected fields leave the backend.
package maestro

import (
	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/terminal"
	"cmp"
	"slices"
	"time"
)

type Snapshot struct {
	Data     Header    `json:"data"`
	Wind     Wind      `json:"wind"`
	Airports []Airport `json:"airports"`
	Runways  []Runway  `json:"runways"`
	Feeders  []Feeder  `json:"feeders"`
	Sequence []Arrival `json:"sequence"`
}
type Header struct {
	ICAO      string `json:"icao"`
	Source    string `json:"source"`
	Timestamp int64  `json:"timestamp"`
}
type Wind struct {
	Direction10k     int  `json:"10k_deg"`
	Speed10k         int  `json:"10k_kts"`
	SurfaceDirection int  `json:"sfc_deg"`
	SurfaceSpeed     int  `json:"sfc_kts"`
	Auto             bool `json:"sfc_auto"`
}
type Airport struct {
	ICAO string `json:"icao"`
}
type Runway struct {
	ICAO   string `json:"icao"`
	ID     string `json:"id"`
	Active bool   `json:"active"`
	Rate   int    `json:"rate"`
}
type Feeder struct {
	ICAO  string   `json:"icao"`
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Fixes []string `json:"fixes"`
}
type Arrival struct {
	Callsign           string `json:"callsign"`
	Aircraft           string `json:"atyp"`
	Wake               string `json:"wtc"`
	Origin             string `json:"adep"`
	Destination        string `json:"ades"`
	InitialETA         int64  `json:"initial_eta"`
	Runway             string `json:"rwy"`
	Position           int    `json:"rwy_seq"`
	Family             string `json:"feeder_group"`
	Fix                string `json:"ff"`
	STA                int64  `json:"sta_ff"`
	Guidance           int64  `json:"ttlttg_ff"`
	FeederMinutes      int64  `json:"eet_ff"`
	RunwaySeconds      int64  `json:"eet_rwy"`
	TransitSeconds     int64  `json:"eet_ff_to_rwy"`
	DestinationSeconds int64  `json:"eet_ades"`
	State              int    `json:"state"`
	Delay              int64  `json:"delay_total"`
	Lost               bool   `json:"lost"`
	SlotBefore         int    `json:"slot_before"`
	SlotAfter          int    `json:"slot_after"`
}

// EKCH uses the historical Copenhagen feeder IDs. The actual fix depends
// on the configured terminal path and runway, even within a STAR family.
var feederIDs = map[string]string{"TESPI": "T", "TUDLO": "U", "MONAK": "M", "ERNOV": "E", "TIDVU": "I"}

type assignment struct {
	group       aman.RunwayGroupID
	family, fix string
}

// Project keeps the original generation time across polls. Wind is unavailable
// in the committed snapshot. No slot tolerance is advertised.
func Project(s aman.AirportState, cfg terminal.Configuration) Snapshot {
	out := Snapshot{Data: Header{"EKCH", "EKCH_FMP", s.GeneratedAt.Unix()}, Wind: Wind{-1, -1, -1, -1, false},
		Airports: []Airport{{"EKCH"}}, Runways: []Runway{}, Feeders: []Feeder{}, Sequence: []Arrival{}}
	if s.Airport != "EKCH" || cfg.Airport != "EKCH" {
		return out
	}
	active := map[aman.RunwayGroupID]string{}
	for _, g := range s.RunwayGroups {
		idx := slices.IndexFunc(cfg.RunwayGroups, func(r terminal.RunwayGroup) bool { return r.ID == g.ID })
		if idx < 0 || len(cfg.RunwayGroups[idx].Runways) != 1 {
			continue
		}
		id := string(cfg.RunwayGroups[idx].Runways[0])
		enabled := slices.Contains(s.ActiveRunwayGroups, g.ID) || s.ActiveRunwayGroups == nil && g.Selected
		rate := int(g.ActiveRatePerHour)
		if rate > 0 {
			rate = (3600 + rate/2) / rate
		}
		out.Runways = append(out.Runways, Runway{s.Airport, id, enabled, rate})
		if enabled {
			active[g.ID] = id
		}
	}
	paths := map[assignment]bool{}
	for _, p := range cfg.Paths {
		family, fix := string(p.STARFamily), string(p.FeederFix)
		for _, alias := range cfg.FixAliases {
			if alias.Alias == p.FeederFix {
				fix = string(alias.Canonical)
				break
			}
		}
		if active[p.RunwayGroup] == "" || feederIDs[family] == "" || fix == "" {
			continue
		}
		paths[assignment{p.RunwayGroup, family, fix}] = true
		i := slices.IndexFunc(out.Feeders, func(f Feeder) bool { return f.Name == family })
		if i < 0 {
			out.Feeders = append(out.Feeders, Feeder{s.Airport, feederIDs[family], family, []string{fix}})
		} else if !slices.Contains(out.Feeders[i].Fixes, fix) {
			out.Feeders[i].Fixes = append(out.Feeders[i].Fixes, fix)
		}
	}
	for i := range s.Flights {
		f := &s.Flights[i]
		if f.Slot == nil || f.SelectedFeederFix == nil || !paths[assignment{f.Slot.RunwayGroupID, f.STARFamilyIdentity(), *f.SelectedFeederFix}] {
			continue
		}
		if row, ok := arrival(s.GeneratedAt, f, active[f.Slot.RunwayGroupID]); ok {
			out.Sequence = append(out.Sequence, row)
		}
	}
	slices.SortFunc(out.Sequence, func(a, b Arrival) int {
		return cmp.Or(cmp.Compare(a.Runway, b.Runway), cmp.Compare(a.Position, b.Position), cmp.Compare(a.Callsign, b.Callsign))
	})
	return out
}

func arrival(now time.Time, f *aman.AMANFlight, rwy string) (Arrival, bool) {
	p, obs := f.Prediction, f.LatestObservation
	if f.State != aman.StateStable && f.State != aman.StateUnstable || f.DataStatus != aman.DataFresh ||
		!f.SequenceDisposition.Participates() || f.Slot.Sequence < 1 || !f.Slot.Time.After(now) ||
		obs == nil || obs.Destination != "EKCH" || obs.Callsign != f.Callsign || f.Callsign == "" ||
		!f.HasCurrentPredictionRoute() || p.RawTETA.IsZero() ||
		f.RouteProgress != nil && f.RouteProgress.GeometryDigest != p.GeometryDigest {
		return Arrival{}, false
	}
	// Physical progress can pass the fix while a pending spike retains the old ETA.
	if filter := f.PredictionFilter; filter != nil && (filter.Pending != nil || filter.Unreliable) {
		return Arrival{}, false
	}
	// A holding plan or manual ETA can replace the displayed feeder clock.
	// Only the predictor's independent route ETA measures remaining guidance.
	route := p.RouteFeederETA
	sta := aman.ScheduledFeederTime(*f)
	if route == nil || route.Source != aman.FeederETASourceRoute || route.Passed || route.ETA == nil || route.ETA.Before(now) ||
		sta == nil || sta.IsZero() || !sta.Before(f.Slot.Time) {
		return Arrival{}, false
	}
	initial := p.RawTETA
	if h := f.InitialTiming; h != nil && h.RunwayETA != nil && !h.RunwayETA.IsZero() {
		initial = *h.RunwayETA
	}
	state := 1
	switch {
	case f.FreezeReason == aman.FreezeManual || f.FreezeReason == aman.FreezeTMA:
		state = 3
	case f.FreezeReason == aman.FreezeSuperstable:
		state = 2
	case f.State == aman.StateUnstable:
		state = 0
	}
	slot := f.Slot.Time.Unix()
	row := Arrival{
		Callsign: f.Callsign, Origin: obs.Origin, Destination: obs.Destination,
		InitialETA: initial.Unix(), Runway: rwy, Position: f.Slot.Sequence, Family: f.STARFamilyIdentity(), Fix: *f.SelectedFeederFix,
		STA: sta.Unix(), Guidance: sta.Unix() - route.ETA.Unix(), FeederMinutes: (route.ETA.Unix() - now.Unix()) / 60,
		RunwaySeconds: slot - now.Unix(), TransitSeconds: slot - sta.Unix(), DestinationSeconds: p.RawTETA.Unix() - now.Unix(),
		State: state, Delay: slot - initial.Unix(),
	}
	if obs.AircraftType != nil {
		row.Aircraft = *obs.AircraftType
	}
	if obs.WakeCategory != nil {
		row.Wake = *obs.WakeCategory
	}
	return row, true
}
