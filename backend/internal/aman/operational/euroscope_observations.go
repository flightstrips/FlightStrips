package operational

import (
	"FlightStrips/internal/aman"
	"FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
)

const euroScopeMaximumDerivedGroundspeed = 700.0

// EuroScopePositionObserver maps authoritative EuroScope position reports to
// the provider-neutral AMAN observation contract. AMAN identifies flights by
// normalized callsign; the EuroScope session only isolates position history.
type EuroScopePositionObserver struct {
	sink     aman.ObservationSink
	airports map[string]struct{}
	now      func() time.Time

	mu       sync.Mutex
	previous map[string]euroScopePosition
	history  map[string][]euroScopePosition
}

type EuroScopePositionObserverDependencies struct {
	Sink            aman.ObservationSink
	EnabledAirports []string
	Now             func() time.Time
}

type euroScopePosition struct {
	latitude, longitude float64
	at                  time.Time
	groundspeed, track  *float64
	altitude            int32
	speedSource         string
}

func NewEuroScopePositionObserver(deps EuroScopePositionObserverDependencies) (*EuroScopePositionObserver, error) {
	if deps.Sink == nil {
		return nil, fmt.Errorf("EuroScope AMAN position observer requires observation sink")
	}
	airports := map[string]struct{}{}
	for _, airport := range deps.EnabledAirports {
		if value := strings.ToUpper(strings.TrimSpace(airport)); value != "" {
			airports[value] = struct{}{}
		}
	}
	if len(airports) == 0 {
		return nil, fmt.Errorf("EuroScope AMAN position observer requires enabled airport")
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	return &EuroScopePositionObserver{sink: deps.Sink, airports: airports, now: deps.Now, previous: map[string]euroScopePosition{}, history: map[string][]euroScopePosition{}}, nil
}

// ObserveEuroScopePosition is called from the EuroScope strip path. The
// first report creates the flight and establishes a reliable reference; every
// later coherent report derives the ground speed and true track needed by the
// physical predictor.
func (o *EuroScopePositionObserver) ObserveEuroScopePosition(ctx context.Context, session int32, strip *models.Strip, latitude, longitude float64, altitude int32) error {
	if strip == nil {
		return nil
	}
	destination := strings.ToUpper(strings.TrimSpace(strip.Destination))
	callsign, origin := strings.ToUpper(strings.TrimSpace(strip.Callsign)), strings.ToUpper(strings.TrimSpace(strip.Origin))
	if callsign == "" || origin == "" {
		return nil
	}
	filedRoute := optionalStripString(strip.Route)
	if latitude < -90 || latitude > 90 || longitude < -180 || longitude > 180 {
		return fmt.Errorf("EuroScope AMAN position has invalid coordinates")
	}
	now := shared.ReceiptTime(ctx, o.now).UTC()
	motion := shared.PositionMotionFromContext(ctx)
	at := now
	if motion.PositionAgeMS != nil && *motion.PositionAgeMS >= 0 {
		// Bound before converting to Duration, including malicious overflow.
		age := min(*motion.PositionAgeMS, int64((24*time.Hour)/time.Millisecond))
		at = now.Add(-time.Duration(age) * time.Millisecond)
	}
	current := euroScopePosition{latitude: latitude, longitude: longitude, at: at, altitude: altitude}
	if session == 0 {
		session = strip.Session
	}
	positionKey := fmt.Sprintf("%d\x00%s", session, callsign)
	o.mu.Lock()
	previous, known := o.previous[positionKey]
	var groundspeed, track *float64
	speedSource := "derived"
	if known && !current.at.After(previous.at) {
		o.mu.Unlock()
		return nil
	}
	duplicate := known && latitude == previous.latitude && longitude == previous.longitude && altitude == previous.altitude
	history := o.history[positionKey]
	first := 0
	for first < len(history) && current.at.Sub(history[first].at) > 2*time.Minute {
		first++
	}
	history = append([]euroScopePosition(nil), history[first:]...)
	if duplicate {
		speedSource = previous.speedSource
		if now.Sub(previous.at) <= euroScopeSurveillanceFresh {
			groundspeed, track = previous.groundspeed, previous.track
		}
		current = previous // Do not renew freshness on repeated radar data.
	} else {
		// Use the most recent baseline at least thirty seconds old. Short
		// receipt intervals amplify radar quantisation and network jitter.
		for i := len(history) - 1; i >= 0; i-- {
			interval := current.at.Sub(history[i].at)
			if interval < 30*time.Second {
				continue
			}
			distance := geoDistanceNM(history[i].latitude, history[i].longitude, latitude, longitude)
			derived := distance / interval.Hours()
			if derived >= 1 && derived <= euroScopeMaximumDerivedGroundspeed {
				bearing := geoBearingTrue(history[i].latitude, history[i].longitude, latitude, longitude)
				groundspeed, track = &derived, &bearing
			}
			break
		}
		if motion.GroundspeedKnots != nil && !math.IsNaN(*motion.GroundspeedKnots) && !math.IsInf(*motion.GroundspeedKnots, 0) && *motion.GroundspeedKnots >= 0 && *motion.GroundspeedKnots <= euroScopeMaximumDerivedGroundspeed && (*motion.GroundspeedKnots > 0 || altitude <= 1000) {
			value := *motion.GroundspeedKnots
			groundspeed, speedSource = &value, "reported"
		}
		history = append(history, current)
		if len(history) > 64 {
			history = history[len(history)-64:]
		}
	}
	o.history[positionKey] = history
	current.groundspeed, current.track = groundspeed, track
	current.speedSource = speedSource
	o.previous[positionKey] = current
	o.mu.Unlock()
	altitudeFeet := int(altitude)
	aircraftType, wakeCategory := euroScopeAircraft(strip.AircraftType, strip.AircraftCategory)
	observation := aman.FlightObservation{
		Callsign: callsign,
		Origin:   origin, Destination: destination,
		AircraftType: aircraftType, WakeCategory: wakeCategory, FiledRoute: filedRoute, RequestedLevel: requestedLevel(strip.RequestedAltitude),
		ClearedAltitude:              clearedAltitude(strip.ClearedAltitude),
		ClearedAltitudeStripRevision: stripRevision(strip),
		AssignedSTAR:                 optionalStripString(strip.Star),
		FlightPlan:                   aman.FlightPlanFact{Revision: vatsimRevision(strip.VatsimRevision), ObservedAt: &now},
		Surveillance:                 &aman.SurveillanceFact{LatitudeDegrees: latitude, LongitudeDegrees: longitude, AltitudeFeet: &altitudeFeet, GroundspeedKnots: groundspeed, GroundspeedSource: speedSource, TrackTrueDegrees: track, ObservedAt: &current.at},
		SurveillanceSource:           aman.SurveillanceSourceEuroScope, Provider: aman.ObservationProviderEuroScope, ReconciledAt: now, SourceStatus: aman.DataFresh,
	}
	if airborneSurveillance(observation.Surveillance) && now.Sub(current.at) <= aman.ArrivalSurveillanceFreshness {
		observation.TakeoffDetected = &now
	}
	if err := observation.Validate(); err != nil {
		return fmt.Errorf("map EuroScope AMAN observation: %w", err)
	}
	if err := o.sink.Observe(aman.WithSession(ctx, session), observation); err != nil {
		return fmt.Errorf("publish EuroScope AMAN observation: %w", err)
	}
	return nil
}

func stripStringValue(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

func optionalStripString(value *string) *string {
	if text := stripStringValue(value); text != "" {
		return &text
	}
	return nil
}

// EuroScope supplies ICAO item 9 with equipment, e.g. A320/M-SDE3/LB1.
// Keep the type and explicit wake category separate for performance and spacing.
func euroScopeAircraft(value, category *string) (*string, *string) {
	wake := euroScopeWakeCategory(strings.ToUpper(stripStringValue(category)))
	text := strings.ToUpper(stripStringValue(value))
	if text == "" {
		return nil, wake
	}
	aircraft, equipment, found := strings.Cut(text, "/")
	if wake == nil && found && equipment != "" {
		wake = euroScopeWakeCategory(equipment[:1])
	}
	return &aircraft, wake
}

func euroScopeWakeCategory(wake string) *string {
	switch wake {
	case "L", "M", "H", "J":
		return &wake
	default:
		return nil
	}
}

func requestedLevel(value *int32) *int {
	if value == nil || *value < 0 {
		return nil
	}
	level := int(*value)
	return &level
}

// clearedAltitude maps the EuroScope CFL. Zero means no cleared level; the
// approach codes 1 (ILS) and 2 (visual) pass through for the client to label.
func clearedAltitude(value *int32) *int {
	if value == nil || *value <= 0 {
		return nil
	}
	level := int(*value)
	return &level
}

func vatsimRevision(value *int64) *uint64 {
	if value == nil || *value < 0 {
		return nil
	}
	revision := uint64(*value)
	return &revision
}

func geoDistanceNM(latitudeA, longitudeA, latitudeB, longitudeB float64) float64 {
	return math.Hypot((latitudeA-latitudeB)*60, (longitudeA-longitudeB)*60*math.Cos((latitudeA+latitudeB)*math.Pi/360))
}

func geoBearingTrue(latitudeA, longitudeA, latitudeB, longitudeB float64) float64 {
	if latitudeA == latitudeB && longitudeA == longitudeB {
		return 0
	}
	latitudeARadians, latitudeBRadians := latitudeA*math.Pi/180, latitudeB*math.Pi/180
	deltaLongitude := (longitudeB - longitudeA) * math.Pi / 180
	y := math.Sin(deltaLongitude) * math.Cos(latitudeBRadians)
	x := math.Cos(latitudeARadians)*math.Sin(latitudeBRadians) - math.Sin(latitudeARadians)*math.Cos(latitudeBRadians)*math.Cos(deltaLongitude)
	return math.Mod(math.Atan2(y, x)*180/math.Pi+360, 360)
}
