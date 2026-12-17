// Package webapi exposes on-demand AMAN inspection data. The realtime AMAN
// event remains a small operational board projection; this package is the
// explicit read path for route geometry and prediction evidence.
package webapi

import (
	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/navdata"
	"FlightStrips/internal/aman/terminal"
	"FlightStrips/internal/aman/trajectory"
	"FlightStrips/internal/shared"
	"FlightStrips/pkg/events"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
)

type WebAPI struct {
	airportEnabled  func(string) bool
	auth            shared.AuthenticationService
	states          aman.AirportStateReader
	geometry        navdata.GeometryReader
	snapshots       navdata.GeometrySnapshotReader
	terminal        terminal.Configuration
	sessionResolver func(context.Context, string, string, events.BoardContext) (int32, error)
}

func New(auth shared.AuthenticationService, states aman.AirportStateReader) *WebAPI {
	return &WebAPI{auth: auth, states: states}
}

// WithTerminal supplies the approved STAR point lists, separately from the
// approach legs and en-route geometry composed into a prediction.
func (a *WebAPI) WithTerminal(config terminal.Configuration) *WebAPI {
	a.terminal = config
	return a
}

// WithSessionResolver uses authenticated server-side membership, never a
// caller-supplied session ID, to scope inspection to the caller's session.
func (a *WebAPI) WithSessionResolver(resolve func(context.Context, string, string, events.BoardContext) (int32, error)) *WebAPI {
	a.sessionResolver = resolve
	return a
}

// WithNavigation adds the cache-only readers needed to render the filed route
// on the on-demand detail map. Missing navigation never makes the detail API
// unavailable; the operational evidence still remains useful by itself.
func (a *WebAPI) WithNavigation(geometry navdata.GeometryReader, snapshots navdata.GeometrySnapshotReader) *WebAPI {
	a.geometry, a.snapshots = geometry, snapshots
	return a
}

func (a *WebAPI) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /aman/airports/{airport}/flights/{callsign}/detail", a.handleFlightDetail)
}

func (a *WebAPI) handleFlightDetail(w http.ResponseWriter, r *http.Request) {
	if !a.authenticate(w, r) {
		return
	}
	if a.states == nil {
		writeError(w, http.StatusServiceUnavailable, "AMAN detail is unavailable")
		return
	}
	airport := strings.ToUpper(strings.TrimSpace(r.PathValue("airport")))
	if a.airportEnabled != nil && !a.airportEnabled(airport) {
		writeError(w, http.StatusForbidden, "AMAN is disabled for this airport")
		return
	}
	callsign := strings.TrimSpace(r.PathValue("callsign"))
	if airport == "" || callsign == "" {
		writeError(w, http.StatusBadRequest, "airport and callsign are required")
		return
	}
	state, err := a.states.LoadAirportState(r.Context(), airport)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "AMAN state is unavailable")
		return
	}
	flight := findFlight(state.Flights, aman.Callsign(callsign))
	if flight == nil {
		writeError(w, http.StatusNotFound, "AMAN flight was not found")
		return
	}
	detail, err := a.mapDetail(r.Context(), state, *flight)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "AMAN flight detail is unavailable")
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (a *WebAPI) authenticate(w http.ResponseWriter, r *http.Request) bool {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	token := strings.TrimSpace(strings.TrimPrefix(header, "Bearer"))
	if header == "" || token == header || token == "" || a.auth == nil {
		writeError(w, http.StatusUnauthorized, "invalid authorization header")
		return false
	}
	user, err := a.auth.Validate(token)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid token")
		return false
	}
	if a.sessionResolver != nil {
		airport := strings.ToUpper(strings.TrimSpace(r.PathValue("airport")))
		var board events.BoardContext
		if err := json.Unmarshal([]byte(r.Header.Get("X-FlightStrips-Board")), &board); err != nil || !board.Complete() {
			writeError(w, http.StatusForbidden, "selected board context is required")
			return false
		}
		id, err := a.sessionResolver(r.Context(), user.GetCid(), airport, board)
		if err != nil || id <= 0 {
			writeError(w, http.StatusForbidden, "AMAN detail requires membership of this airport session")
			return false
		}
		*r = *r.WithContext(aman.WithSession(r.Context(), id))
	}
	return true
}

type flightDetail struct {
	Airport            string              `json:"airport"`
	Revision           uint64              `json:"revision"`
	GeneratedAt        string              `json:"generated_at"`
	Flight             flightSummary       `json:"flight"`
	Position           *position           `json:"position"`
	Calculation        *calculation        `json:"calculation"`
	RouteEstimate      *routeEstimate      `json:"route_estimate,omitempty"`
	FiledRouteGeometry *filedRouteGeometry `json:"filed_route_geometry"`
	TETABasis          *tetaBasis          `json:"teta_basis"`
	SlotBasis          *slotBasis          `json:"slot_basis"`
	HoldingPlan        *holdingPlan        `json:"holding_plan"`
	InitialTiming      *initialTiming      `json:"initial_timing"`
	STARRoute          []starWaypoint      `json:"star_route"`
}

type starWaypoint struct {
	Fix string `json:"fix"`
	ETA string `json:"eta"`
}

type initialTiming struct {
	FeederETA *string `json:"feeder_eta"`
	FeederSTA *string `json:"feeder_sta"`
	RunwayETA *string `json:"runway_eta"`
	RunwaySTA *string `json:"runway_sta"`
}

type flightSummary struct {
	Callsign             string  `json:"callsign"`
	Origin               string  `json:"origin"`
	Destination          string  `json:"destination"`
	LifecycleState       string  `json:"lifecycle_state"`
	DataStatus           string  `json:"data_status"`
	RunwayGroupID        *string `json:"runway_group_id"`
	Feeder               *string `json:"feeder"`
	Star                 *string `json:"star"`
	FeederFix            *string `json:"feeder_fix"`
	FeederETA            *string `json:"feeder_eta"`
	DerivedFeederETA     *string `json:"derived_feeder_eta"`
	FeederSTA            *string `json:"feeder_sta"`
	DirectTo             *string `json:"direct_to"`
	HoldingFix           *string `json:"holding_fix"`
	ControllerSTARFamily *string `json:"controller_star_family,omitempty"`
	AircraftType         *string `json:"aircraft_type"`
	WakeCategory         *string `json:"wake_category"`
	FiledRoute           *string `json:"filed_route"`
}
type position struct {
	Latitude         float64  `json:"latitude"`
	Longitude        float64  `json:"longitude"`
	AltitudeFeet     *int     `json:"altitude_feet"`
	GroundspeedKnots *float64 `json:"groundspeed_knots"`
	TrackTrueDegrees *float64 `json:"track_true_degrees"`
	ObservedAt       string   `json:"observed_at"`
}
type calculation struct {
	NoWindDurationSeconds int64                `json:"no_wind_duration_seconds"`
	DurationSeconds       int64                `json:"duration_seconds"`
	DistanceToGoNM        *float64             `json:"distance_to_go_nm"`
	Legs                  []calculationLeg     `json:"legs"`
	Segments              []calculationSegment `json:"segments"`
}
type filedRouteGeometry struct {
	Legs    []routeLeg `json:"legs"`
	Reasons []string   `json:"reasons"`
}
type routeEstimate struct {
	DistanceToGoNM *float64   `json:"distance_to_go_nm"`
	Legs           []routeLeg `json:"legs"`
}
type routeLeg struct {
	ID             string  `json:"id"`
	From           string  `json:"from"`
	To             string  `json:"to"`
	StartLatitude  float64 `json:"start_latitude"`
	StartLongitude float64 `json:"start_longitude"`
	EndLatitude    float64 `json:"end_latitude"`
	EndLongitude   float64 `json:"end_longitude"`
}
type calculationLeg struct {
	ID                    string  `json:"id"`
	From                  string  `json:"from"`
	To                    string  `json:"to"`
	StartLatitude         float64 `json:"start_latitude"`
	StartLongitude        float64 `json:"start_longitude"`
	EndLatitude           float64 `json:"end_latitude"`
	EndLongitude          float64 `json:"end_longitude"`
	DistanceNM            float64 `json:"distance_nm"`
	CourseTrueDegrees     float64 `json:"course_true_degrees"`
	NoWindDurationSeconds *int64  `json:"no_wind_duration_seconds"`
	DurationSeconds       int64   `json:"duration_seconds"`
}
type calculationSegment struct {
	RouteLegIndex          int      `json:"route_leg_index"`
	PreTOD                 bool     `json:"pre_tod"`
	PhaseID                string   `json:"phase_id"`
	PhaseName              string   `json:"phase_name"`
	PhaseFormula           string   `json:"phase_formula"`
	DistanceNM             float64  `json:"distance_nm"`
	CourseTrueDegrees      float64  `json:"course_true_degrees"`
	StartAltitudeFeet      float64  `json:"start_altitude_feet"`
	EndAltitudeFeet        float64  `json:"end_altitude_feet"`
	AltitudeFeet           float64  `json:"altitude_feet"`
	IndicatedAirspeedKnots *float64 `json:"indicated_airspeed_knots"`
	NoWindGroundspeedKnots float64  `json:"no_wind_groundspeed_knots"`
	GroundspeedKnots       float64  `json:"groundspeed_knots"`
	TailwindKnots          *float64 `json:"tailwind_knots"`
	NoWindDurationSeconds  int64    `json:"no_wind_duration_seconds"`
	DurationSeconds        int64    `json:"duration_seconds"`
}
type tetaBasis struct {
	RawTETA              string      `json:"raw_teta"`
	RawRETA              string      `json:"raw_reta"`
	OperationalTETA      string      `json:"operational_teta"`
	GeneratedAt          string      `json:"generated_at"`
	InputObservedAt      string      `json:"input_observed_at"`
	OperationalReason    string      `json:"operational_reason"`
	FreezeReason         string      `json:"freeze_reason"`
	FrozenAt             *string     `json:"frozen_at"`
	Confidence           string      `json:"confidence"`
	ModelVersion         string      `json:"model_version"`
	ConfigVersion        string      `json:"config_version"`
	PredictionBasis      string      `json:"prediction_basis"`
	PerformanceProfileID *string     `json:"performance_profile_id"`
	WeatherSource        *string     `json:"weather_source"`
	Sources              []string    `json:"sources"`
	DegradationReason    *string     `json:"degradation_reason"`
	RawSamples           []rawSample `json:"raw_samples"`
	Baseline             *baseline   `json:"baseline"`
	ETAReview            *etaReview  `json:"eta_review"`
}
type rawSample struct {
	TETA        string `json:"teta"`
	GeneratedAt string `json:"generated_at"`
}
type baseline struct {
	ArrivalAt        string `json:"arrival_at"`
	AirborneSensedAt string `json:"airborne_sensed_at"`
	Source           string `json:"source"`
}
type etaReview struct {
	Status                    string  `json:"status"`
	InitialBaselineTETA       string  `json:"initial_baseline_teta"`
	CalculatedOperationalTETA string  `json:"calculated_operational_teta"`
	SelectedTETA              string  `json:"selected_teta"`
	ManualTETA                *string `json:"manual_teta"`
}
type slotBasis struct {
	Time            string         `json:"time"`
	RunwayGroupID   string         `json:"runway_group_id"`
	Reason          string         `json:"reason"`
	Sequence        int            `json:"sequence"`
	Revision        uint64         `json:"revision"`
	RatePerHour     uint32         `json:"rate_per_hour"`
	RateEffectiveAt *string        `json:"rate_effective_at"`
	PreviousFlight  *slotNeighbour `json:"previous_flight"`
	Frozen          bool           `json:"frozen"`
	Infeasible      bool           `json:"infeasible"`
}
type holdingPlan struct {
	EAT                       *string `json:"eat"`
	HoldingEntryTime          string  `json:"holding_entry_time"`
	ApproachReleaseTime       string  `json:"approach_release_time"`
	ExpectedHoldingSeconds    int64   `json:"expected_holding_seconds"`
	AdditionalApproachSeconds int64   `json:"additional_approach_seconds,omitempty"`
	PostHoldingTransitSeconds int64   `json:"post_holding_transit_seconds"`
}
type slotNeighbour struct {
	Callsign string `json:"callsign"`
	SlotTime string `json:"slot_time"`
}

func (a *WebAPI) mapDetail(ctx context.Context, state aman.AirportState, flight aman.AMANFlight) (flightDetail, error) {
	generatedAt, err := format(state.GeneratedAt)
	if err != nil {
		return flightDetail{}, err
	}
	star := flight.SelectedSTARFamily
	if star == nil {
		star = flight.SelectedFeeder
	}
	result := flightDetail{Airport: state.Airport, Revision: uint64(state.Revision), GeneratedAt: generatedAt, Flight: flightSummary{
		Callsign: flight.Callsign, LifecycleState: string(flight.State), DataStatus: string(flight.DataStatus),
		RunwayGroupID: stringPointer(flight.SelectedRunwayGroup), Feeder: cloneString(flight.SelectedFeeder), Star: cloneString(star), FeederFix: cloneString(flight.SelectedFeederFix), HoldingFix: a.holdingFix(flight),
	}}
	if observation := flight.LatestObservation; observation != nil {
		result.Flight.Origin, result.Flight.Destination = observation.Origin, observation.Destination
		result.Flight.ControllerSTARFamily = cloneString(flight.ControllerSTARFamily)
		result.Flight.AircraftType, result.Flight.WakeCategory, result.Flight.FiledRoute = cloneString(observation.AircraftType), cloneString(observation.WakeCategory), cloneString(observation.FiledRoute)
	}
	if flight.FeederETA != nil && flight.FeederETA.ETA != nil {
		value, formatErr := format(*flight.FeederETA.ETA)
		if formatErr != nil {
			return flightDetail{}, formatErr
		}
		result.Flight.FeederETA = &value
	}
	if flight.DerivedFeederETA != nil && flight.DerivedFeederETA.ETA != nil {
		value, formatErr := format(*flight.DerivedFeederETA.ETA)
		if formatErr != nil {
			return flightDetail{}, formatErr
		}
		result.Flight.DerivedFeederETA = &value
	}
	if flight.ActiveRouteFact != nil && flight.ActiveRouteFact.State == aman.RouteFactActive {
		result.Flight.DirectTo = cloneString(&flight.ActiveRouteFact.Fix)
	}
	if scheduled := aman.ScheduledFeederTime(flight); scheduled != nil {
		value, formatErr := format(*scheduled)
		if formatErr != nil {
			return flightDetail{}, formatErr
		}
		result.Flight.FeederSTA = &value
	}
	if flight.InitialTiming != nil {
		initial := &initialTiming{}
		for _, clock := range []struct {
			value  *time.Time
			target **string
		}{
			{flight.InitialTiming.FeederETA, &initial.FeederETA},
			{flight.InitialTiming.FeederSTA, &initial.FeederSTA},
			{flight.InitialTiming.RunwayETA, &initial.RunwayETA},
			{flight.InitialTiming.RunwaySTA, &initial.RunwaySTA},
		} {
			if clock.value == nil {
				continue
			}
			value, formatErr := format(*clock.value)
			if formatErr != nil {
				return flightDetail{}, formatErr
			}
			*clock.target = &value
		}
		result.InitialTiming = initial
	}
	if observation := flight.LatestObservation; observation != nil && observation.Surveillance != nil {
		observedAt, formatErr := format(*observation.Surveillance.ObservedAt)
		if formatErr != nil {
			return flightDetail{}, formatErr
		}
		result.Position = &position{Latitude: observation.Surveillance.LatitudeDegrees, Longitude: observation.Surveillance.LongitudeDegrees, AltitudeFeet: cloneInt(observation.Surveillance.AltitudeFeet), GroundspeedKnots: cloneFloat(observation.Surveillance.GroundspeedKnots), TrackTrueDegrees: cloneFloat(observation.Surveillance.TrackTrueDegrees), ObservedAt: observedAt}
	}
	if prediction := flight.Prediction; prediction != nil && prediction.Publishable {
		if flight.HasCurrentPredictionRoute() {
			result.Calculation = mapCalculation(prediction)
			if estimate := prediction.RouteEstimate; len(estimate) > 0 {
				legs := make([]routeLeg, len(estimate))
				for i, leg := range estimate {
					legs[i] = routeLeg{ID: leg.ID, From: leg.From, To: leg.To, StartLatitude: leg.StartLatitude, StartLongitude: leg.StartLongitude, EndLatitude: leg.EndLatitude, EndLongitude: leg.EndLongitude}
				}
				result.RouteEstimate = &routeEstimate{DistanceToGoNM: cloneFloat(prediction.DistanceToGoNM), Legs: legs}
			}
		}
		basis, mapErr := mapTETABasis(flight, *prediction)
		if mapErr != nil {
			return flightDetail{}, mapErr
		}
		result.TETABasis = &basis
	}
	if flight.Slot != nil {
		basis, mapErr := mapSlotBasis(state, flight)
		if mapErr != nil {
			return flightDetail{}, mapErr
		}
		result.SlotBasis = &basis
	}
	if prediction := flight.Prediction; prediction != nil && prediction.Publishable && prediction.HoldingPlan != nil {
		plan, mapErr := mapHoldingPlan(*prediction.HoldingPlan)
		if mapErr != nil {
			return flightDetail{}, mapErr
		}
		if eat := aman.HoldingEAT(flight); eat != nil {
			value, err := format(*eat)
			if err != nil {
				return flightDetail{}, err
			}
			plan.EAT = &value
		}
		result.HoldingPlan = &plan
	}
	result.FiledRouteGeometry = a.mapFiledRouteGeometry(ctx, state, flight)
	result.STARRoute = a.mapSTARRoute(flight)
	return result, nil
}

func (a *WebAPI) holdingFix(flight aman.AMANFlight) *string {
	if clearance := flight.HoldingClearance; clearance != nil && clearance.HoldType == aman.HoldingClearanceEnroute && clearance.Hold != "" {
		return cloneString(&clearance.Hold)
	}
	// SelectedHolding identifies a pattern (e.g. EKCH-ROSBI-PRIMARY-LOW),
	// rather than its display fix. Never present that internal ID as a fix.
	if flight.SelectedHolding != nil {
		for _, holding := range a.terminal.OverlayHoldings {
			if string(holding.ID) == *flight.SelectedHolding {
				fix := string(holding.Fix)
				return &fix
			}
		}
	}
	return nil
}

func (a *WebAPI) mapSTARRoute(flight aman.AMANFlight) []starWaypoint {
	result := []starWaypoint{}
	prediction := flight.Prediction
	if !flight.HasCurrentPredictionRoute() || flight.SelectedRunwayGroup == nil || prediction.ConfigVersion != a.terminal.ConfigVersion {
		return result
	}
	legs := prediction.RouteEstimate
	if prediction.Calculation != nil {
		legs = prediction.Calculation.Legs
	}
	if len(legs) == 0 {
		return result
	}
	canonical := func(fix navdata.FixID) navdata.FixID {
		for _, alias := range a.terminal.FixAliases {
			if alias.Alias == fix {
				return alias.Canonical
			}
		}
		return fix
	}
	fixes := map[string]bool{}
	for _, path := range a.terminal.Paths {
		family := string(path.STARFamily)
		if family == "" {
			family = string(path.Feeder)
		}
		if path.RunwayGroup != *flight.SelectedRunwayGroup || family != flight.STARFamilyIdentity() {
			continue
		}
		if flight.SelectedFeederFix != nil && canonical(path.FeederFix) != navdata.FixID(*flight.SelectedFeederFix) {
			continue
		}
		for _, fix := range path.Fixes {
			fixes[string(canonical(fix))] = true
		}
		break
	}
	at := prediction.InputObservedAt
	for _, leg := range legs {
		at = at.Add(leg.Duration)
		if !fixes[leg.To] {
			continue
		}
		eta, err := format(at)
		if err == nil {
			result = append(result, starWaypoint{Fix: leg.To, ETA: eta})
		}
	}
	return result
}

func mapHoldingPlan(plan aman.HoldingPlan) (holdingPlan, error) {
	entry, entryErr := format(plan.HoldingEntryTime)
	release, releaseErr := format(plan.ApproachReleaseTime)
	if entryErr != nil || releaseErr != nil {
		return holdingPlan{}, errors.Join(entryErr, releaseErr)
	}
	return holdingPlan{HoldingEntryTime: entry, ApproachReleaseTime: release, ExpectedHoldingSeconds: seconds(plan.ExpectedHoldingDuration), PostHoldingTransitSeconds: seconds(plan.PostHoldingTransit), AdditionalApproachSeconds: seconds(plan.AdditionalApproachTime)}, nil
}

func (a *WebAPI) mapFiledRouteGeometry(ctx context.Context, state aman.AirportState, flight aman.AMANFlight) *filedRouteGeometry {
	feederFix, legacySTARFamily := flight.TerminalPathIdentity()
	if a.geometry == nil || a.snapshots == nil || flight.ActiveRouteKey == nil || (feederFix == "" && legacySTARFamily == "") || flight.SelectedRunwayGroup == nil {
		return nil
	}
	result, err := trajectory.ReadFiledRoute(ctx, trajectory.Readers{Geometry: a.geometry, Snapshot: a.snapshots}, navdata.AirportID(state.Airport), navdata.RouteKey(*flight.ActiveRouteKey), navdata.FixID(feederFix), navdata.FeederID(legacySTARFamily), *flight.SelectedRunwayGroup)
	if err != nil || len(result.Legs) == 0 {
		return nil
	}
	geometry := &filedRouteGeometry{Legs: make([]routeLeg, len(result.Legs)), Reasons: slices.Clone(result.Reasons)}
	for i, leg := range result.Legs {
		geometry.Legs[i] = routeLeg{ID: leg.ID, From: string(leg.From), To: string(leg.To), StartLatitude: leg.Start.LatitudeDeg, StartLongitude: leg.Start.LongitudeDeg, EndLatitude: leg.End.LatitudeDeg, EndLongitude: leg.End.LongitudeDeg}
	}
	return geometry
}

func mapCalculation(prediction *aman.Prediction) *calculation {
	if prediction.Calculation == nil {
		return nil
	}
	result := &calculation{NoWindDurationSeconds: seconds(prediction.Calculation.NoWindDuration), DurationSeconds: seconds(prediction.Calculation.Duration), DistanceToGoNM: cloneFloat(prediction.DistanceToGoNM), Legs: make([]calculationLeg, len(prediction.Calculation.Legs)), Segments: make([]calculationSegment, len(prediction.Calculation.Segments))}
	for i, leg := range prediction.Calculation.Legs {
		result.Legs[i] = calculationLeg{ID: leg.ID, From: leg.From, To: leg.To, StartLatitude: leg.StartLatitude, StartLongitude: leg.StartLongitude, EndLatitude: leg.EndLatitude, EndLongitude: leg.EndLongitude, DistanceNM: leg.DistanceNM, CourseTrueDegrees: leg.CourseTrueDegrees, NoWindDurationSeconds: optionalSeconds(leg.NoWindDuration), DurationSeconds: seconds(leg.Duration)}
	}
	for i, segment := range prediction.Calculation.Segments {
		result.Segments[i] = calculationSegment{RouteLegIndex: segment.RouteLegIndex, PreTOD: segment.PreTOD, PhaseID: segment.PhaseID, PhaseName: segment.PhaseName, PhaseFormula: segment.PhaseFormula, DistanceNM: segment.DistanceNM, CourseTrueDegrees: segment.CourseTrueDegrees, StartAltitudeFeet: segment.StartAltitudeFeet, EndAltitudeFeet: segment.EndAltitudeFeet, AltitudeFeet: segment.AltitudeFeet, IndicatedAirspeedKnots: cloneFloat(segment.IndicatedAirspeedKnots), NoWindGroundspeedKnots: segment.NoWindGroundspeedKnots, GroundspeedKnots: segment.GroundspeedKnots, TailwindKnots: cloneFloat(segment.TailwindKnots), NoWindDurationSeconds: seconds(segment.NoWindDuration), DurationSeconds: seconds(segment.Duration)}
	}
	return result
}

func mapTETABasis(flight aman.AMANFlight, prediction aman.Prediction) (tetaBasis, error) {
	raw, err := format(prediction.RawTETA)
	if err != nil {
		return tetaBasis{}, err
	}
	operational, err := format(prediction.OperationalTETA)
	if err != nil {
		return tetaBasis{}, err
	}
	generated, err := format(prediction.GeneratedAt)
	if err != nil {
		return tetaBasis{}, err
	}
	observed, err := format(prediction.InputObservedAt)
	if err != nil {
		return tetaBasis{}, err
	}
	result := tetaBasis{RawTETA: raw, OperationalTETA: operational, GeneratedAt: generated, InputObservedAt: observed, OperationalReason: string(prediction.OperationalReason), FreezeReason: string(flight.FreezeReason), RawSamples: make([]rawSample, len(flight.RawTETASamples))}
	result.Confidence, result.ModelVersion, result.ConfigVersion = string(prediction.Confidence), prediction.ModelVersion, prediction.ConfigVersion
	result.PredictionBasis = string(prediction.Basis)
	result.PerformanceProfileID, result.WeatherSource, result.DegradationReason = cloneString(prediction.PerformanceProfileID), cloneString(prediction.WeatherSource), cloneString(prediction.DegradationReason)
	result.Sources = slices.Clone(prediction.Sources)
	if prediction.RawRETA != nil {
		value, formatErr := format(*prediction.RawRETA)
		if formatErr != nil {
			return tetaBasis{}, formatErr
		}
		result.RawRETA = value
	}
	if flight.FrozenAt != nil {
		value, formatErr := format(*flight.FrozenAt)
		if formatErr != nil {
			return tetaBasis{}, formatErr
		}
		result.FrozenAt = &value
	}
	for i, sample := range flight.RawTETASamples {
		teta, tetaErr := format(sample.TETA)
		generatedAt, generatedErr := format(sample.GeneratedAt)
		if tetaErr != nil || generatedErr != nil {
			return tetaBasis{}, errors.Join(tetaErr, generatedErr)
		}
		result.RawSamples[i] = rawSample{TETA: teta, GeneratedAt: generatedAt}
	}
	if flight.ArrivalBaseline != nil {
		arrival, arrivalErr := format(flight.ArrivalBaseline.ArrivalAt)
		sensed, sensedErr := format(flight.ArrivalBaseline.AirborneSensedAt)
		if arrivalErr != nil || sensedErr != nil {
			return tetaBasis{}, errors.Join(arrivalErr, sensedErr)
		}
		result.Baseline = &baseline{ArrivalAt: arrival, AirborneSensedAt: sensed, Source: string(flight.ArrivalBaseline.Source)}
	}
	if flight.ETAReview != nil {
		initial, initialErr := format(flight.ETAReview.InitialBaselineTETA)
		calculated, calculatedErr := format(flight.ETAReview.CalculatedOperationalTETA)
		selected, selectedErr := format(flight.ETAReview.SelectedTETA)
		if initialErr != nil || calculatedErr != nil || selectedErr != nil {
			return tetaBasis{}, errors.Join(initialErr, calculatedErr, selectedErr)
		}
		review := &etaReview{Status: string(flight.ETAReview.Status), InitialBaselineTETA: initial, CalculatedOperationalTETA: calculated, SelectedTETA: selected}
		if flight.ETAReview.ManualTETA != nil {
			manual, manualErr := format(*flight.ETAReview.ManualTETA)
			if manualErr != nil {
				return tetaBasis{}, manualErr
			}
			review.ManualTETA = &manual
		}
		result.ETAReview = review
	}
	return result, nil
}

func mapSlotBasis(state aman.AirportState, flight aman.AMANFlight) (slotBasis, error) {
	slot := *flight.Slot
	timeValue, err := format(slot.Time)
	if err != nil {
		return slotBasis{}, err
	}
	result := slotBasis{Time: timeValue, RunwayGroupID: string(slot.RunwayGroupID), Reason: slot.Reason, Sequence: slot.Sequence, Revision: uint64(slot.Revision), Frozen: flight.FreezeReason != aman.FreezeNone}
	// A committed slot is immutable under normal prediction updates. Surface an
	// infeasible slot for controller action instead of silently moving it later.
	result.Infeasible = flight.Prediction != nil && flight.Prediction.Publishable && !slot.Time.After(flight.Prediction.RawTETA)
	for _, group := range state.RunwayGroups {
		if group.ID == slot.RunwayGroupID {
			result.RatePerHour = group.ActiveRatePerHour
			if group.RateEffectiveAt != nil {
				value, formatErr := format(*group.RateEffectiveAt)
				if formatErr != nil {
					return slotBasis{}, formatErr
				}
				result.RateEffectiveAt = &value
			}
			break
		}
	}
	prior := slices.Clone(state.Flights)
	slices.SortFunc(prior, func(left, right aman.AMANFlight) int {
		if left.Slot == nil {
			return 1
		}
		if right.Slot == nil {
			return -1
		}
		return left.Slot.Sequence - right.Slot.Sequence
	})
	for _, candidate := range prior {
		if candidate.Slot != nil && candidate.Slot.RunwayGroupID == slot.RunwayGroupID && candidate.Slot.Sequence == slot.Sequence-1 {
			candidateTime, formatErr := format(candidate.Slot.Time)
			if formatErr != nil {
				return slotBasis{}, formatErr
			}
			result.PreviousFlight = &slotNeighbour{Callsign: candidate.Callsign, SlotTime: candidateTime}
			break
		}
	}
	return result, nil
}

func findFlight(flights []aman.AMANFlight, id aman.Callsign) *aman.AMANFlight {
	for i := range flights {
		if flights[i].Callsign == id {
			return &flights[i]
		}
	}
	return nil
}
func format(value time.Time) (string, error) { return aman.FormatTime(value) }
func seconds(value time.Duration) int64      { return value.Round(time.Second).Milliseconds() / 1000 }
func optionalSeconds(value time.Duration) *int64 {
	if value <= 0 {
		return nil
	}
	result := seconds(value)
	return &result
}
func stringPointer(value *aman.RunwayGroupID) *string {
	if value == nil {
		return nil
	}
	result := string(*value)
	return &result
}
func cloneString(value *string) *string {
	if value == nil {
		return nil
	}
	result := *value
	return &result
}
func cloneInt(value *int) *int {
	if value == nil {
		return nil
	}
	result := *value
	return &result
}
func cloneFloat(value *float64) *float64 {
	if value == nil {
		return nil
	}
	result := *value
	return &result
}
func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func (a *WebAPI) WithAirportEnablement(enabled func(string) bool) *WebAPI {
	a.airportEnabled = enabled
	return a
}
