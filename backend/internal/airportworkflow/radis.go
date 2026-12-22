package airportworkflow

import (
	"FlightStrips/internal/config"
	"FlightStrips/internal/shared"
	pkg "FlightStrips/pkg/models"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
)

var departurePoints = map[string]map[string]bool{
	"EKBI": {"EPARA": true, "GELBA": true, "GIVNA": true, "ODNEV": true, "LOKSA": true, "UVINA": true},
	"EKYT": {"GIPUG": true, "UPZIW": true, "BAKIT": true, "EWTIQ": true},
}

// firstWaypointClearance lists the airports that use no SIDs: CLD writes the
// first waypoint of the filed route in the SID/POINT box instead.
var firstWaypointClearance = map[string]bool{"EKYT": true}

// ICAO item 15 speed/level groups (N0450F350, K0800S1200, M082F390, N0120VFR)
// and the plain route keywords that are not points to fly to.
var routeSpeedLevel = regexp.MustCompile(`^(?:[NK]\d{4}|M\d{3})(?:[FA]\d{3}|[SM]\d{4}|VFR)?$`)
var routeKeywords = map[string]bool{"DCT": true, "SID": true, "STAR": true, "IFR": true, "VFR": true, "OAT": true, "GAT": true, "IFPSTOP": true, "IFPSTART": true}

// firstRouteWaypoint is the first point of the filed route, skipping the
// origin, a SID written in the route, speed/level groups and keywords.
func firstRouteWaypoint(route, origin, sid string) string {
	for _, raw := range strings.Fields(strings.ToUpper(route)) {
		token, _, _ := strings.Cut(raw, "/")
		if token == "" || token == origin || sid != "" && token == strings.ToUpper(sid) || routeKeywords[token] || routeSpeedLevel.MatchString(token) {
			continue
		}
		return token
	}
	return ""
}

type radis struct {
	airport                        string
	latitude, longitude, elevation float64
	settings                       config.RADISSettings
	// recordsClearedPoint is set when the airport declares cleared_point, so an
	// older airport definition keeps clearing without it.
	recordsClearedPoint bool
}

func RADISDescriptor() Descriptor {
	return Descriptor{ID: "radis/v1", BoardState: func(d *config.AirportDefinition) BoardStatePolicy {
		s := d.Document().Workflow.Settings.(config.RADISSettings)
		return BoardStatePolicy{Revisioned: true, RecoverySeconds: s.RecoverySeconds}
	}, Bind: func(d *config.AirportDefinition) (Handler, []ActionDescriptor, error) {
		doc := d.Document()
		s, ok := doc.Workflow.Settings.(config.RADISSettings)
		if !ok {
			return nil, nil, fmt.Errorf("RADIS requires typed settings")
		}
		h := radis{d.Airport(), doc.Geography.Latitude, doc.Geography.Longitude, doc.Geography.ElevationFT, s, doc.Workflow.Annotations["cleared_point"].Type == "string"}
		return h, []ActionDescriptor{Action("strip.annotate", h.annotate), Action("strip.create-local", h.createLocal), Action("flight.find-connected", h.findConnected), Action("strip.admit-connected", h.admitConnected), Action("strip.remove", h.remove), Action("strip.restore", h.restore), Action("strip.move", h.move), Action("strip.state-for-move", h.move)}, nil
	}}
}
func (h radis) initial(origin string) string {
	if origin == h.airport {
		return h.settings.DepartureInitialBay
	}
	return h.settings.ArrivalInitialBay
}

// initialAtTop reports whether a newly admitted strip enters above the strips
// already in its bay. Arrivals do, so departures are pushed below them.
func (h radis) initialAtTop(origin string) bool {
	return origin != h.airport
}

// clearedPoint is what CLD writes for a departure at an airport without SIDs:
// the first waypoint of its route at that moment. Elsewhere it records nothing
// and the board keeps showing the SID.
func (h radis) clearedPoint(s Snapshot, cleared bool) (string, bool) {
	if !h.recordsClearedPoint || !firstWaypointClearance[h.airport] {
		return "", false
	}
	if !cleared {
		return "", true
	}
	return firstRouteWaypoint(s.Route, s.Origin, s.SID), true
}
func (h radis) move(c Context, a Move) (Decision, error) {
	states, ok := h.settings.BayGroundStates[a.Bay]
	if !ok || a.Clearance || a.ConfirmedRemoval {
		return Decision{}, shared.RejectAction("invalid RADIS move")
	}
	if c.Strip.Bay == a.Bay {
		return Decision{Bay: &a.Bay}, nil
	}
	// The runway mark belongs to the RUNWAY bay: leaving it clears the mark.
	var annotations *pkg.StripAnnotations
	if c.Strip.Bay == "RUNWAY" && c.Strip.Annotations.RunwayMark != "" {
		v := c.Strip.Annotations
		v.RunwayMark = ""
		annotations = &v
	}
	// Moving between bays with the same ground states, such as the two ACTIVE
	// sections, only rearranges the board, like ordering within one bay.
	if from, ok := h.settings.BayGroundStates[c.Strip.Bay]; ok && from == states {
		return Decision{Bay: &a.Bay, Annotations: annotations}, nil
	}
	if (c.Strip.Local || c.Strip.ManualAdmission) && !c.Strip.HasFP ||
		c.Strip.RemovedAt != nil && (!c.Strip.EuroscopeSeen || !c.Strip.HasFP) {
		return Decision{Bay: &a.Bay, Annotations: annotations}, nil
	}
	if !c.Strip.EuroscopeSeen || !c.Strip.HasFP {
		return Decision{}, shared.RejectAction("an associated EuroScope flight is required for this bay effect")
	}
	state := states.Arrival
	if c.Strip.Origin == h.airport {
		state = states.Departure
	}
	return Decision{Bay: &a.Bay, GroundState: &state, Annotations: annotations}, nil
}
func (h radis) Observe(c Context, o Observation) (Decision, error) {
	bay := c.Strip.Bay
	d := Decision{Bay: &bay}
	if !c.Strip.Exists || !c.Strip.BoardMember {
		origin := o.Origin
		if origin == "" {
			origin = c.Strip.Origin
		}
		bay = h.initial(origin)
		d.PlaceAtTop = h.initialAtTop(origin)
	}
	// ES observations update flight facts, never overwrite explicit board placement
	// or echo a controller command back to ES.
	if o.Kind == FullFlight || o.Kind == Position {
		d.Visibility = h.visibility(c, o)
		// Only a flight departing this airport gets an ATD: arrivals and overflights
		// are already airborne when they reach the board.
		if h.settings.AutomaticATDAGLFT != nil && c.Strip.Origin == h.airport && c.Strip.BoardMember && c.Strip.RemovedAt == nil && !c.Strip.ATDManual && c.Strip.Annotations.ATD == "" && !c.Now.IsZero() && float64(o.Altitude)-h.elevation >= float64(*h.settings.AutomaticATDAGLFT) {
			stamp := c.Now.UTC().Format("1504")
			d.ReconciledATD = &stamp
		}
	}
	if o.Kind == BackendState && c.Strip.GroundStateKnown {
		d.ReconciledGroundState = &c.Strip.GroundState
	}
	if o.Kind == FullFlight || o.Kind == GroundState {
		d.ReconciledGroundState = &o.GroundState
	}
	if o.Kind == FullFlight || o.Kind == ClearedFlag {
		d.ReconciledCleared = &o.Cleared
	}
	// A clearance-flag change in EuroScope sets or clears the CLD mark. Full-flight
	// snapshots do not, so a stale snapshot cannot undo a CLD just pressed.
	if o.Kind == ClearedFlag && c.Strip.BoardMember && c.Strip.Origin == h.airport {
		if c.Strip.Annotations.CLD != o.Cleared {
			d.ReconciledCLD = &o.Cleared
			if point, ok := h.clearedPoint(c.Strip, o.Cleared); ok {
				d.ReconciledClearedPoint = &point
			}
		} else if c.Strip.Cleared == o.Cleared {
			// The echo of our own CLD/bin command: nothing to store, no version bump.
			d.Ignore = true
		}
	}
	return d, nil
}
func (h radis) Lifecycle(c Context, l Lifecycle) (LifecycleDecision, error) {
	if l.Kind == Removal {
		delay := time.Duration(h.settings.DisconnectRemovalSeconds * float64(time.Second))
		d := LifecycleDecision{RemovalDelay: &delay}
		if c.Strip.BoardMember && !c.Strip.Local && !c.Strip.ManualAdmission && (c.Strip.EuroscopeSeen || c.Strip.HasFP) {
			d.Visibility = &StripVisibility{Reason: l.Reason}
		}
		return d, nil
	} // retained recovery state; never hard-delete an airport strip
	if l.Kind == BackendAdmission {
		return LifecycleDecision{Admit: c.Strip.Exists && c.Strip.BoardMember && c.Strip.EuroscopeSeen && c.Strip.HasFP && c.Strip.RemovedAt == nil}, nil
	}
	if c.Strip.Exists && c.Strip.BoardMember {
		return LifecycleDecision{Admit: true}, nil
	}
	relevant := l.Origin == h.airport || l.Destination == h.airport
	distance := RADISDistanceNM(h.latitude, h.longitude, l.Latitude, l.Longitude)
	admit := relevant && distance <= h.settings.AdmissionDistanceNM
	if l.Origin == h.airport {
		admit = admit && float64(l.Altitude)-h.elevation <= float64(h.settings.DepartureAdmissionAGLFT)
	} else if h.settings.ArrivalAdmissionMinAltitudeFT != nil {
		admit = admit && l.Altitude >= *h.settings.ArrivalAdmissionMinAltitudeFT
	}
	bay := h.initial(l.Origin)
	return LifecycleDecision{Admit: admit, Bay: &bay}, nil
}
func (radis) Coordinate(Context, Coordination) (CoordinationDecision, error) {
	return CoordinationDecision{}, nil
}

func RADISDistanceNM(lat1, lon1, lat2, lon2 float64) float64 {
	r := math.Pi / 180
	a := math.Pow(math.Sin((lat2-lat1)*r/2), 2) + math.Cos(lat1*r)*math.Cos(lat2*r)*math.Pow(math.Sin((lon2-lon1)*r/2), 2)
	return 3440.065 * 2 * math.Asin(math.Sqrt(math.Min(1, math.Max(0, a))))
}

// The approach types offered in each airport's flight-plan STAR box, default first.
var radisApproaches = map[string][]string{
	"EKBI": {"ILS-Z", "ILS-Y", "RNP", "LOC"},
	"EKYT": {"ILS", "RNP", "LOC"},
}

func (h radis) annotate(c Context, a StripAnnotation) (Decision, error) {
	v := c.Strip.Annotations
	stamp := func() *string {
		if !a.Enabled {
			return nil
		}
		t := c.Now.UTC().Format(time.RFC3339)
		return &t
	}
	switch a.Field {
	case "notes":
		if len(a.Value) > 2048 {
			return Decision{}, fmt.Errorf("notes too long")
		}
		v.Notes = a.Value
	case "deicing":
		v.Deicing = a.Enabled
	case "rea":
		if c.Now.IsZero() {
			return Decision{}, fmt.Errorf("server clock required")
		}
		v.REA = stamp()
	case "ata":
		if c.Now.IsZero() {
			return Decision{}, fmt.Errorf("server clock required")
		}
		v.ATA = stamp()
	case "atd":
		if a.Value != "" && !regexp.MustCompile(`^(?:[01][0-9]|2[0-3])[0-5][0-9]$`).MatchString(a.Value) {
			return Decision{}, fmt.Errorf("ATD must be HHMM UTC")
		}
		v.ATD = a.Value
		if a.Value != "" {
			// Airborne: the taxi routing no longer applies.
			v.Taxi = ""
		}
		return Decision{Annotations: &v, ATDManual: true}, nil
	case "endurance_pob":
		if len(a.Value) > 16 || !regexp.MustCompile(`^[0-9./]*$`).MatchString(a.Value) {
			return Decision{}, fmt.Errorf("invalid endurance/POB")
		}
		v.EndurancePOB = a.Value
	case "qnh":
		if a.Value != "" && !regexp.MustCompile(`^Q[0-9]{4}$`).MatchString(a.Value) {
			return Decision{}, fmt.Errorf("invalid QNH stamp")
		}
		v.QNH = a.Value
	case "rnav":
		if a.Value != "" && a.Value != "1" && a.Value != "NON" {
			return Decision{}, fmt.Errorf("invalid RNAV mark")
		}
		v.RNAV = a.Value
	case "taxi":
		// A point picked on the RADIS taxi map, such as "K/N".
		if len(a.Value) > 8 || !regexp.MustCompile(`^[A-Z0-9/]*$`).MatchString(a.Value) {
			return Decision{}, fmt.Errorf("invalid taxi point")
		}
		if a.Value != "" && ((c.Strip.Bay != "ACTIVE" && c.Strip.Bay != "ACTIVE_BOTTOM" && c.Strip.Bay != "RUNWAY") || (v.ATA == nil && (c.Strip.Origin != h.airport || v.ATD != ""))) {
			return Decision{}, shared.RejectAction("taxi requires a ground strip in an active bay")
		}
		v.Taxi = a.Value
	case "heading_mark":
		// VA or CA in the HDG box instead of a heading; a new heading clears it.
		if a.Value != "" && a.Value != "VA" && a.Value != "CA" {
			return Decision{}, fmt.Errorf("invalid heading mark")
		}
		v.HeadingMark = a.Value
	case "point":
		// A departure point from the POINT map, such as "GELBA"; empty clears it.
		if h.airport == "EKYT" && (a.Value == "TOSVO" || a.Value == "KUDEV") {
			return Decision{}, shared.RejectAction("point unavailable")
		}
		if a.Value != "" && c.Strip.Origin == h.airport && !departurePoints[h.airport][a.Value] {
			return Decision{}, fmt.Errorf("unavailable departure point")
		}
		if len(a.Value) > 8 || !regexp.MustCompile(`^[A-Z0-9]*$`).MatchString(a.Value) {
			return Decision{}, fmt.Errorf("invalid departure point")
		}
		v.Point = a.Value
	case "runway_mark":
		if c.Strip.Bay != "RUNWAY" {
			return Decision{}, shared.RejectAction("the runway mark is only used in the RUNWAY bay")
		}
		if a.Value != "GREEN" && a.Value != "RED" {
			return Decision{}, fmt.Errorf("invalid runway mark")
		}
		v.RunwayMark = a.Value
	case "cld":
		if c.Strip.Origin != h.airport || !c.Strip.EuroscopeSeen || !c.Strip.HasFP {
			return Decision{}, shared.RejectAction("clearance requires an associated departure")
		}
		// CLD is the ATC clearance: it also sets EuroScope's clearance flag.
		v.CLD = a.Enabled
		if point, ok := h.clearedPoint(c.Strip, a.Enabled); ok {
			v.ClearedPoint = point
		}
		return Decision{Annotations: &v, Cleared: &a.Enabled}, nil
	case "approach":
		if c.Strip.Origin == h.airport || c.Strip.Destination != h.airport {
			return Decision{}, shared.RejectAction("approach requires an arrival")
		}
		// The approach type in the flight plan's STAR box; empty is the airport default.
		if a.Value != "" && !slices.Contains(radisApproaches[h.airport], a.Value) {
			return Decision{}, fmt.Errorf("invalid approach type")
		}
		v.Approach = a.Value
	case "vfr":
		v.VFR = a.Enabled
	default:
		return Decision{}, fmt.Errorf("unknown RADIS annotation")
	}
	return Decision{Annotations: &v}, nil
}

func (h radis) visibility(c Context, o Observation) *StripVisibility {
	if !c.Strip.BoardMember || c.Strip.Local || c.Strip.ManualAdmission {
		return nil
	}
	origin, destination := o.Origin, o.Destination
	if origin == "" {
		origin = c.Strip.Origin
	}
	if destination == "" {
		destination = c.Strip.Destination
	}
	distance := RADISDistanceNM(h.latitude, h.longitude, o.Latitude, o.Longitude)
	agl := float64(o.Altitude) - h.elevation
	departureBreached := h.settings.DepartureRemovalAGLFT != nil && origin == h.airport && agl >= float64(*h.settings.DepartureRemovalAGLFT)
	distanceBreached := h.settings.RemovalDistanceNM != nil && distance > *h.settings.RemovalDistanceNM
	if c.Strip.RemovedAt != nil {
		if !departureBreached && !distanceBreached && c.Strip.RemovalReason != "manual" && h.settings.AutomaticReappearance && !c.Now.IsZero() && !c.Now.Before(*c.Strip.RemovedAt) && c.Now.Before(c.Strip.RemovedAt.Add(time.Duration(h.settings.RecoverySeconds)*time.Second)) && (origin == h.airport || destination == h.airport) {
			return &StripVisibility{Visible: true}
		}
		return nil
	}
	if departureBreached {
		return &StripVisibility{Reason: "departure-altitude"}
	}
	if distanceBreached {
		return &StripVisibility{Reason: "distance"}
	}
	return nil
}

func (h radis) createLocal(c Context, r pkg.LocalStripCreation) (Decision, error) {
	return Decision{Admission: &StripAdmission{Bay: h.initial(r.Origin), AtTop: h.initialAtTop(r.Origin), Annotations: pkg.StripAnnotations{Notes: r.Notes}}}, nil
}
func (h radis) findConnected(c Context, r ConnectedFlightSearch) (Decision, error) {
	return Decision{ConnectedFlights: &ConnectedFlightLookup{Airport: h.airport, Query: r.Query}}, nil
}
func (h radis) admitConnected(c Context, r pkg.ConnectedFlightCandidate) (Decision, error) {
	if r.TargetBay != "" {
		if r.TargetBay != "ACTIVE" || r.Origin == h.airport || r.Destination != h.airport {
			return Decision{}, shared.RejectAction("only arrivals may join ACTIVE from the flight list")
		}
		return Decision{Admission: &StripAdmission{Bay: "ACTIVE", AtTop: true}}, nil
	}
	return Decision{Admission: &StripAdmission{Bay: h.initial(r.Origin), AtTop: h.initialAtTop(r.Origin)}}, nil
}
func (h radis) remove(c Context, _ StripRemoval) (Decision, error) {
	if c.Strip.RemovedAt != nil {
		return Decision{}, nil
	}
	d := Decision{Visibility: &StripVisibility{Reason: "manual"}}
	// Binning a strip withdraws its clearance: the CLD mark and EuroScope's flag.
	if c.Strip.Origin == h.airport && (c.Strip.Annotations.CLD || c.Strip.Cleared) {
		v, cleared := c.Strip.Annotations, false
		v.CLD = false
		v.ClearedPoint = ""
		d.Annotations, d.Cleared = &v, &cleared
	}
	return d, nil
}
func (h radis) restore(c Context, _ StripRestoration) (Decision, error) {
	if c.Strip.RemovedAt == nil {
		return Decision{}, nil
	}
	// A controller may restore a removed strip at any time. The recovery window
	// only limits automatic reappearance (see visibility).
	return Decision{Visibility: &StripVisibility{Visible: true}}, nil
}

// occupiesRunway follows the RUNWAY bay. A departure has left the runway once it
// has an ATD, even while its strip is still there. A circuit flight uses the same
// strip to land, so its ATD does not tell whether it is back on the runway.
func (h radis) occupiesRunway(s Snapshot) bool {
	if s.Bay != "RUNWAY" || s.RemovedAt != nil {
		return false
	}
	return s.Origin != h.airport || s.Destination == h.airport || strings.TrimSpace(s.Annotations.ATD) == ""
}

// RADIS requests a departure squawk until the flight has departed: it has no
// ATD and has not climbed to the automatic ATD height.
func (h radis) departureSquawk(r DepartureSquawk) bool {
	if strings.TrimSpace(r.ATD) != "" {
		return false
	}
	return h.settings.AutomaticATDAGLFT == nil || float64(r.Altitude)-h.elevation < float64(*h.settings.AutomaticATDAGLFT)
}
