package frontend

import (
	"errors"
	"fmt"
	"sort"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/holdingclearance"
	"FlightStrips/internal/aman/navdata"
	"FlightStrips/internal/aman/trafficprediction"
	"FlightStrips/internal/config"
)

const AMANWireVersion = 1

const (
	AMANStateType           EventType = "aman.state"
	AMANCommandRejectedType EventType = "aman.command_rejected"
)

// AMANFreezeReason is an additive string enum in the V1 wire contract. Keeping
// the JSON representation as a string lets deployed V1 decoders retain the
// surrounding flight when a newer producer publishes a newly known reason.
type AMANFreezeReason string

const (
	AMANFreezeNone        AMANFreezeReason = "none"
	AMANFreezeSuperstable AMANFreezeReason = "superstable"
	AMANFreezeTMA         AMANFreezeReason = "tma"
	AMANFreezeManual      AMANFreezeReason = "manual"
)

// AMANStateEvent is the only frontend AMAN state event. Data is a complete
// replacement; the wire contract has no patch, gap-repair, or subscription
// messages.
type AMANStateEvent struct {
	Version int       `json:"version"`
	Data    AMANState `json:"data"`
}

func (e AMANStateEvent) Marshal() ([]byte, error) { return marshall(e) }
func (AMANStateEvent) GetType() EventType         { return AMANStateType }

type AMANWakeSpacing struct {
	Categories string           `json:"categories"`
	Seconds    aman.WakeSpacing `json:"seconds"`
	Defaults   aman.WakeSpacing `json:"defaults"`
	MaxSeconds int              `json:"max_seconds"`
}

type AMANState struct {
	WakeSpacing                  AMANWakeSpacing                 `json:"wake_spacing"`
	InsertionSTARFamilies        map[aman.RunwayGroupID][]string `json:"insertion_star_families,omitempty"`
	SessionID                    int32                           `json:"session_id,omitempty"`
	Airport                      string                          `json:"airport"`
	Revision                     uint64                          `json:"revision"`
	GeneratedAt                  string                          `json:"generated_at"`
	PolicyVersion                string                          `json:"policy_version"`
	EffectiveMode                string                          `json:"effective_mode"`
	HoldingEATWritebackEnabled   bool                            `json:"holding_eat_writeback_enabled"`
	HoldingEATWritebackAvailable bool                            `json:"holding_eat_writeback_available"`
	Authoritative                bool                            `json:"authoritative"`
	Flights                      []AMANFlight                    `json:"flights"`
	RunwayGroups                 []AMANRunwayGroup               `json:"runway_groups"`
	ActiveRunwayGroups           []string                        `json:"active_runway_groups,omitempty"`
	Header                       *AMANHeader                     `json:"header,omitempty"`
	TimelineConfig               *AMANTimelineConfig             `json:"timeline_configuration,omitempty"`
	TrafficPrediction            AMANTrafficPrediction           `json:"traffic_prediction"`
	HoldingInformation           []AMANHoldingEntry              `json:"holding_information"`
	Warnings                     []AMANWarning                   `json:"warnings"`
	TechnicalHealth              AMANTechnicalHealth             `json:"technical_health"`
}

// AMANHeader is a display-ready projection of backend-owned state. It keeps
// operational counting and readiness decisions out of React while remaining
// optional for rolling V1 deployments.
type AMANHeader struct {
	ActiveRunwayGroups []AMANHeaderRunwayGroup  `json:"active_runway_groups"`
	Readiness          AMANHeaderReadiness      `json:"readiness"`
	TrafficSummary     AMANHeaderTrafficSummary `json:"traffic_summary"`
	ReleaseBuffer      *AMANReleaseBuffer       `json:"release_buffer,omitempty"`
	Wind               *AMANHeaderWind          `json:"wind"`
}

type AMANReleaseBuffer struct {
	BlockedReasons   []string `json:"blocked_reasons,omitempty"`
	UnknownCallsigns []string `json:"unknown_callsigns,omitempty"`
	AdvisoryReasons  []string `json:"advisory_reasons,omitempty"`
	Status           string   `json:"status"`
	Target           int      `json:"target"`
	InApproach       int      `json:"in_approach"`
	Reserved         int      `json:"reserved"`
	Incoming         int      `json:"incoming"`
	Projected        int      `json:"projected"`
	Unknown          int      `json:"unknown"`
}

type AMANHeaderRunwayGroup struct {
	ID                string  `json:"id"`
	ActiveRatePerHour *uint32 `json:"active_rate_per_hour"`
	RateEffectiveAt   *string `json:"rate_effective_at"`
}

type AMANHeaderReadiness struct {
	Status         string   `json:"status"`
	Ready          bool     `json:"ready"`
	BlockedReasons []string `json:"blocked_reasons"`
}

type AMANHeaderTrafficSummary struct {
	Status                string `json:"status"`
	TMAAbove1500FeetCount int    `json:"tma_above_1500_feet_count"`
	MaestroHorizonCount   int    `json:"maestro_horizon_count"`
}

// AMANHeaderWind is reserved for an authoritative airport observation. The
// current upper-wind predictor source does not provide a surface observation,
// so the projection deliberately publishes null instead of deriving values.
type AMANHeaderWind struct {
	SurfaceDirectionDegrees int    `json:"surface_direction_degrees"`
	SurfaceSpeedKnots       int    `json:"surface_speed_knots"`
	Direction10000Degrees   int    `json:"direction_10000_degrees"`
	Speed10000Knots         int    `json:"speed_10000_knots"`
	ObservedAt              string `json:"observed_at"`
	Source                  string `json:"source"`
}

type AMANWarning struct {
	ID              string  `json:"id"`
	Source          string  `json:"source"`
	Component       *string `json:"component,omitempty"`
	Severity        string  `json:"severity"`
	Code            string  `json:"code"`
	RunwayGroupID   *string `json:"runway_group_id,omitempty"`
	Callsign        *string `json:"callsign,omitempty"`
	RelatedCallsign *string `json:"related_callsign,omitempty"`
	Message         string  `json:"message"`
}

type AMANTimelineConfig struct {
	Version  string                `json:"version"`
	Mappings []AMANTimelineMapping `json:"mappings"`
}

type AMANTimelineMapping struct {
	ID    uint32  `json:"id"`
	Left  *string `json:"left"`
	Right *string `json:"right"`
}

// ProjectAMANTimelineConfig maps the active terminal snapshot without making
// presentation preferences part of shared AMAN state.
func ProjectAMANTimelineConfig(version string, mappings []navdata.TimelineMapping) *AMANTimelineConfig {
	if version == "" || len(mappings) == 0 {
		return nil
	}
	ordered := append([]navdata.TimelineMapping(nil), mappings...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].ID < ordered[j].ID })
	result := &AMANTimelineConfig{Version: version, Mappings: make([]AMANTimelineMapping, len(ordered))}
	for i, mapping := range ordered {
		result.Mappings[i] = AMANTimelineMapping{
			ID: uint32(mapping.ID), Left: stringPointer(mapping.Left), Right: stringPointer(mapping.Right),
		}
	}
	return result
}

type AMANFeederEAT struct {
	Fix  string `json:"fix"`
	Time string `json:"time"`
}

type AMANHoldingEntry struct {
	Callsign string `json:"callsign"`
	Holding  string `json:"holding"`
	// V1 clients always label eat with the holding fix in controller messages.
	ReleaseTime     *string        `json:"eat"`
	FeederEAT       *AMANFeederEAT `json:"feeder_eat"`
	ClearedAltitude *int32         `json:"cleared_altitude"`
	SourceStatus    string         `json:"source_status"`
	ObservedAt      string         `json:"observed_at"`
}

type AMANTrafficPrediction struct {
	GeneratedAt     string              `json:"generated_at"`
	RangeStart      string              `json:"range_start"`
	RangeEnd        string              `json:"range_end"`
	BucketMinutes   int                 `json:"bucket_minutes"`
	SourceStatus    string              `json:"source_status"`
	Status          string              `json:"status"`
	DegradedReasons []string            `json:"degraded_reasons"`
	Buckets         []AMANTrafficBucket `json:"buckets"`
}

type AMANTrafficBucket struct {
	Start         string                   `json:"start"`
	End           string                   `json:"end"`
	PlannedCount  int                      `json:"planned_count"`
	AirborneCount int                      `json:"airborne_count"`
	Count         int                      `json:"count"`
	LoadFactor    int                      `json:"load_factor"`
	SelectedRate  *AMANTrafficSelectedRate `json:"selected_rate"`
	BucketHigh    bool                     `json:"bucket_high"`
	WindowHigh    bool                     `json:"window_high"`
	Alert         string                   `json:"alert"`
	Flights       []AMANTrafficFlight      `json:"flights"`
}

type AMANTrafficSelectedRate struct {
	RunwayGroupID   string `json:"runway_group_id"`
	ArrivalsPerHour uint32 `json:"arrivals_per_hour"`
	EffectiveAt     string `json:"effective_at"`
}

type AMANTrafficFlight struct {
	Callsign     string `json:"callsign"`
	Airborne     bool   `json:"airborne"`
	LandingAt    string `json:"landing_at"`
	TimingSource string `json:"timing_source"`
	DataStatus   string `json:"data_status"`
}

type AMANFlight struct {
	SurveillanceFresh     bool    `json:"surveillance_fresh"`
	STARSelectionRequired bool    `json:"star_selection_required,omitempty"`
	BasicEstimate         bool    `json:"basic_estimate,omitempty"`
	PredictionReason      *string `json:"prediction_reason,omitempty"`
	ControllerSTARFamily  *string `json:"controller_star_family,omitempty"`
	AssignedSTAR          *string `json:"assigned_star,omitempty"`
	Callsign              string  `json:"callsign"`
	AircraftType          *string `json:"aircraft_type,omitempty"`
	WakeCategory          *string `json:"wake_category,omitempty"`
	// ClearedAltitude is the EuroScope CFL in feet, or 1 (ILS) / 2 (visual).
	ClearedAltitude *int `json:"cleared_altitude,omitempty"`
	LifecycleState        string  `json:"lifecycle_state"`
	LifecycleReason       string  `json:"lifecycle_reason,omitempty"`
	Expedited             bool    `json:"expedited,omitempty"`
	SequenceDisposition   string  `json:"sequence_disposition"`
	DataStatus            string  `json:"data_status"`
	RunwayGroupID         *string `json:"runway_group_id"`
	// Feeder and Star retain the deployed STAR-family aliases for older V1
	// clients. New clients must use the explicit identities below.
	Feeder                    *string                   `json:"feeder"`
	Star                      *string                   `json:"star"`
	STARFamily                *string                   `json:"star_family"`
	FeederFix                 *string                   `json:"feeder_fix"`
	FeederFixETA              *string                   `json:"feeder_fix_eta,omitempty"`
	FeederFixETASource        *string                   `json:"feeder_fix_eta_source,omitempty"`
	FeederFixPassed           *bool                     `json:"feeder_fix_passed,omitempty"`
	HoldingFix                *string                   `json:"holding_fix"`
	HoldingFixETA             *string                   `json:"holding_fix_eta"`
	HoldingStartedAt          *string                   `json:"holding_started_at,omitempty"`
	HoldingStartSource        *string                   `json:"holding_start_source,omitempty"`
	HoldingElapsedSeconds     *int64                    `json:"holding_elapsed_seconds,omitempty"`
	HoldingEntryTime          *string                   `json:"holding_entry_time"`
	ApproachReleaseTime       *string                   `json:"approach_release_time"`
	FeederEAT                 *AMANFeederEAT            `json:"feeder_eat"`
	ExpectedHoldingSeconds    *int64                    `json:"expected_holding_seconds"`
	AdditionalApproachSeconds *int64                    `json:"additional_approach_seconds,omitempty"`
	PostHoldingTransitSeconds *int64                    `json:"post_holding_transit_seconds"`
	RouteFact                 *AMANRouteFact            `json:"route_fact"`
	RawTETA                   *string                   `json:"raw_teta"`
	OperationalTETA           *string                   `json:"operational_teta"`
	GainLossSeconds           *int64                    `json:"gain_loss_seconds"`
	GuidanceTargetTime        *string                   `json:"guidance_target_time,omitempty"`
	ApproachAbsorptionSeconds *int64                    `json:"approach_absorption_seconds,omitempty"`
	FreezeReason              AMANFreezeReason          `json:"freeze_reason"`
	SlotProtectionReason      string                    `json:"slot_protection_reason,omitempty"`
	FrozenAt                  *string                   `json:"frozen_at"`
	Confidence                *string                   `json:"confidence"`
	Provenance                *AMANProvenance           `json:"provenance"`
	InputAgeSeconds           *int64                    `json:"input_age_seconds"`
	GeometryVersion           *string                   `json:"geometry_version"`
	GeometryDigest            *string                   `json:"geometry_digest"`
	DistanceToGoNM            *float64                  `json:"distance_to_go_nm"`
	Slot                      *AMANSlot                 `json:"slot"`
	Order                     *int                      `json:"order"`
	ETAReview                 *AMANETAReview            `json:"eta_review"`
	QueueOffers               []AMANQueueOffer          `json:"queue_offers"`
	GoAroundConfirmation      *AMANGoAroundConfirmation `json:"go_around_confirmation"`
	RunwayGapException        *AMANRunwayGapException   `json:"runway_gap_exception,omitempty"`

	ApproachReleaseForecastTime *string `json:"approach_release_forecast_time,omitempty"`
}

type AMANRunwayGapException struct {
	GapID         string `json:"gap_id"`
	RunwayGroupID string `json:"runway_group_id"`
	Opportunity   string `json:"opportunity"`
	CommandID     string `json:"command_id"`
}

type AMANGoAroundConfirmation struct {
	EpisodeID         string   `json:"episode_id"`
	Reason            string   `json:"reason"`
	DetectedAt        string   `json:"detected_at"`
	EvidenceTimes     []string `json:"evidence_times"`
	Status            string   `json:"status"`
	DecidedAt         *string  `json:"decided_at"`
	DecidedBy         *string  `json:"decided_by"`
	ResultingRevision *uint64  `json:"resulting_revision"`
}

type AMANRouteFact struct {
	ID         string `json:"id"`
	Fix        string `json:"fix"`
	ObservedAt string `json:"observed_at"`
	State      string `json:"state"`
}

type AMANProvenance struct {
	ModelVersion         string   `json:"model_version"`
	ConfigVersion        string   `json:"config_version"`
	PerformanceProfileID *string  `json:"performance_profile_id"`
	WeatherSource        *string  `json:"weather_source"`
	Sources              []string `json:"sources"`
}

type AMANSlot struct {
	Time          string `json:"time"`
	RunwayGroupID string `json:"runway_group_id"`
	Sequence      int    `json:"sequence"`
	Revision      uint64 `json:"revision"`
	Reason        string `json:"reason"`
}

type AMANETAReview struct {
	Status                    string  `json:"status"`
	CreatedAt                 string  `json:"created_at"`
	DeadlineAt                string  `json:"deadline_at"`
	ResolvedAt                *string `json:"resolved_at"`
	Actor                     *string `json:"actor"`
	Note                      *string `json:"note"`
	InitialBaselineTETA       string  `json:"initial_baseline_teta"`
	CalculatedOperationalTETA string  `json:"calculated_operational_teta"`
	SelectedTETA              string  `json:"selected_teta"`
	ManualTETA                *string `json:"manual_teta"`
}

type AMANQueueOffer struct {
	Callsign        string   `json:"callsign"`
	RunwayGroupID   string   `json:"runway_group_id"`
	CandidateSlot   AMANSlot `json:"candidate_slot"`
	QueuePosition   int      `json:"queue_position"`
	ExpiresAt       string   `json:"expires_at"`
	AirportRevision uint64   `json:"airport_revision"`
	Reason          string   `json:"reason"`
}

type AMANScheduledRate struct {
	EffectiveAt     string `json:"effective_at"`
	ArrivalsPerHour uint32 `json:"arrivals_per_hour"`
}

type AMANRunwayGroup struct {
	ScheduledRates       []AMANScheduledRate              `json:"scheduled_rates,omitzero"`
	ID                   string                           `json:"id"`
	Selected             bool                             `json:"selected"`
	SelectionSchedule    []string                         `json:"selection_schedule"`
	SelectionConflict    *string                          `json:"selection_conflict,omitempty"`
	ActiveRatePerHour    *uint32                          `json:"active_rate_per_hour,omitempty"`
	RateEffectiveAt      *string                          `json:"rate_effective_at,omitempty"`
	SequenceWarnings     []AMANRunwayGroupSequenceWarning `json:"sequence_warnings,omitempty"`
	Gaps                 []AMANRunwayGap                  `json:"gaps"`
	Closures             []AMANRunwayClosure              `json:"closures"`
	CapacityReservations []AMANCapacityReservation        `json:"capacity_reservations"`
}

type AMANCapacityReservation struct {
	ID        string `json:"id"`
	Start     string `json:"start"`
	End       string `json:"end"`
	Label     string `json:"label"`
	CreatedAt string `json:"created_at"`
	CreatedBy string `json:"created_by"`
}

type AMANRunwayGap struct {
	ID        string `json:"id"`
	Start     string `json:"start"`
	End       string `json:"end"`
	Label     string `json:"label"`
	CreatedAt string `json:"created_at"`
	CreatedBy string `json:"created_by"`
}

type AMANRunwayClosure struct {
	ID        string  `json:"id"`
	Start     string  `json:"start"`
	End       *string `json:"end"`
	Reason    string  `json:"reason"`
	CreatedAt string  `json:"created_at"`
	CreatedBy string  `json:"created_by"`
}

type AMANRunwayGroupSequenceWarning struct {
	Code            string `json:"code"`
	Callsign        string `json:"callsign"`
	RelatedCallsign string `json:"related_callsign"`
	STARFamily      string `json:"star_family"`
}

type AMANTechnicalHealth struct {
	Status           string              `json:"status"`
	Ready            bool                `json:"ready"`
	BlockedReasons   []string            `json:"blocked_reasons"`
	VATSIM           AMANComponentHealth `json:"vatsim"`
	Navigation       AMANComponentHealth `json:"navigation"`
	Weather          AMANComponentHealth `json:"weather"`
	Repository       AMANComponentHealth `json:"repository"`
	Predictor        AMANComponentHealth `json:"predictor"`
	ReplayValidation AMANComponentHealth `json:"replay_validation"`
}

type AMANComponentHealth struct {
	Status     string   `json:"status"`
	Reason     *string  `json:"reason"`
	UpdatedAt  *string  `json:"updated_at"`
	AgeSeconds *float64 `json:"age_seconds"`
}

type AMANCommandRejectedEvent struct {
	Version int                  `json:"version"`
	Data    AMANCommandRejection `json:"data"`
}

func (e AMANCommandRejectedEvent) Marshal() ([]byte, error) { return marshall(e) }
func (AMANCommandRejectedEvent) GetType() EventType         { return AMANCommandRejectedType }

type AMANCommandRejection struct {
	CommandID       string `json:"command_id"`
	Code            string `json:"code"`
	Message         string `json:"message"`
	CurrentRevision uint64 `json:"current_revision"`
	Retryable       bool   `json:"retryable"`
}

// NewAMANStateEvent projects one coherent domain state and its matching
// technical-health reading into the transport-only V1 DTO. Callers must obtain
// both values atomically; this mapper rejects mismatched desired/effective mode.
func NewAMANStateEvent(state aman.AirportState, effectiveMode aman.EffectiveRolloutMode, health aman.TechnicalHealth) (AMANStateEvent, error) {
	if err := state.Validate(); err != nil {
		return AMANStateEvent{}, fmt.Errorf("map AMAN state event: %w", err)
	}
	if health.EffectiveMode != effectiveMode {
		return AMANStateEvent{}, fmt.Errorf("map AMAN state event: effective mode and health must belong to the same state")
	}
	if health.DesiredMode != state.Mode {
		return AMANStateEvent{}, fmt.Errorf("map AMAN state event: desired mode does not match persisted state")
	}

	generatedAt, err := aman.FormatTime(state.GeneratedAt)
	if err != nil {
		return AMANStateEvent{}, err
	}
	technicalHealth, err := mapAMANTechnicalHealth(health)
	if err != nil {
		return AMANStateEvent{}, fmt.Errorf("map AMAN technical health: %w", err)
	}
	data := AMANState{
		InsertionSTARFamilies: state.InsertionSTARFamilies,
		SessionID:             state.SessionID, Airport: state.Airport, Revision: uint64(state.Revision), GeneratedAt: generatedAt,
		WakeSpacing:   AMANWakeSpacing{Categories: aman.WakeCategories, Seconds: state.WakeSpacing(), Defaults: aman.DefaultWakeSpacing(), MaxSeconds: aman.MaxWakeSeconds},
		PolicyVersion: state.PolicyVersion, EffectiveMode: string(effectiveMode), Authoritative: state.Authoritative,
		Flights: make([]AMANFlight, 0, len(state.Flights)), RunwayGroups: make([]AMANRunwayGroup, len(state.RunwayGroups)),
		TechnicalHealth: technicalHealth,
	}
	if state.ActiveRunwayGroups != nil {
		active := make(map[aman.RunwayGroupID]struct{}, len(state.ActiveRunwayGroups))
		for _, id := range state.ActiveRunwayGroups {
			active[id] = struct{}{}
		}
		for _, group := range state.RunwayGroups {
			if _, ok := active[group.ID]; ok {
				data.ActiveRunwayGroups = append(data.ActiveRunwayGroups, string(group.ID))
			}
		}
	}
	holding := holdingclearance.BuildReadModel(state)
	data.HoldingInformation, err = mapAMANHoldingInformation(holding)
	if err != nil {
		return AMANStateEvent{}, fmt.Errorf("map AMAN holding information: %w", err)
	}
	latitude, longitude := config.GetAirportCoordinates()
	sourceHealth := health.ObservationSource
	if sourceHealth.Status == "" {
		sourceHealth = health.VATSIM
	}
	traffic := trafficprediction.BuildWithAirportPosition(state, sourceHealth, trafficprediction.AirportPosition{LatitudeDegrees: latitude, LongitudeDegrees: longitude})
	data.Warnings = mapAMANWarnings(aman.CurrentWarningSnapshot(health, state, append(traffic.Warnings, holding.Warnings...)...))
	data.TrafficPrediction, err = mapAMANTrafficPrediction(traffic)
	if err != nil {
		return AMANStateEvent{}, fmt.Errorf("map AMAN traffic prediction: %w", err)
	}
	for _, flight := range state.Flights {
		// Commit results include the removal marker for lifecycle processing;
		// the expired aircraft is absent from the controller's current view.
		if flight.State == aman.StateRemoved && flight.Lifecycle != nil && flight.Lifecycle.Reason == aman.LifecycleReasonSourceDisappearance {
			continue
		}
		mapped, mapErr := mapAMANFlight(state.GeneratedAt, flight)
		if mapErr != nil {
			return AMANStateEvent{}, fmt.Errorf("map AMAN flight %q: %w", flight.Callsign, mapErr)
		}
		mapped.SlotProtectionReason = flight.SlotProtectionReason(state.Airport)
		data.Flights = append(data.Flights, mapped)
	}
	for i, group := range state.RunwayGroups {
		mapped := AMANRunwayGroup{
			// Publish [] for a known empty schedule. Older publishers omit the field.
			ScheduledRates: []AMANScheduledRate{},
			ID: string(group.ID), Selected: group.Selected, SelectionSchedule: make([]string, len(group.SelectionSchedule)),
			SelectionConflict: group.SelectionConflict, SequenceWarnings: make([]AMANRunwayGroupSequenceWarning, len(group.SequenceWarnings)), Gaps: make([]AMANRunwayGap, 0, len(group.Gaps)), Closures: make([]AMANRunwayClosure, 0, len(group.Closures)), CapacityReservations: make([]AMANCapacityReservation, 0, len(group.CapacityReservations)),
		}
		for _, reservation := range group.CapacityReservations {
			start, startErr := aman.FormatTime(reservation.Start)
			end, endErr := aman.FormatTime(reservation.End)
			createdAt, createdErr := aman.FormatTime(reservation.CreatedAt)
			if err := errors.Join(startErr, endErr, createdErr); err != nil {
				return AMANStateEvent{}, fmt.Errorf("map AMAN capacity reservation %q: %w", reservation.ID, err)
			}
			mapped.CapacityReservations = append(mapped.CapacityReservations, AMANCapacityReservation{ID: string(reservation.ID), Start: start, End: end, Label: reservation.Label, CreatedAt: createdAt, CreatedBy: reservation.CreatedBy})
		}
		for _, closure := range group.Closures {
			start, startErr := aman.FormatTime(closure.Start)
			createdAt, createdErr := aman.FormatTime(closure.CreatedAt)
			var end *string
			if closure.End != nil {
				value, endErr := aman.FormatTime(*closure.End)
				if endErr != nil {
					return AMANStateEvent{}, fmt.Errorf("map AMAN runway closure %q: %w", closure.ID, endErr)
				}
				end = &value
			}
			if err := errors.Join(startErr, createdErr); err != nil {
				return AMANStateEvent{}, fmt.Errorf("map AMAN runway closure %q: %w", closure.ID, err)
			}
			mapped.Closures = append(mapped.Closures, AMANRunwayClosure{ID: string(closure.ID), Start: start, End: end, Reason: closure.Reason, CreatedAt: createdAt, CreatedBy: closure.CreatedBy})
		}
		for _, gap := range group.Gaps {
			start, startErr := aman.FormatTime(gap.Start)
			end, endErr := aman.FormatTime(gap.End)
			createdAt, createdErr := aman.FormatTime(gap.CreatedAt)
			if err := errors.Join(startErr, endErr, createdErr); err != nil {
				return AMANStateEvent{}, fmt.Errorf("map AMAN runway gap %q: %w", gap.ID, err)
			}
			mapped.Gaps = append(mapped.Gaps, AMANRunwayGap{ID: string(gap.ID), Start: start, End: end, Label: gap.Label, CreatedAt: createdAt, CreatedBy: gap.CreatedBy})
		}
		for warningIndex, warning := range group.SequenceWarnings {
			mapped.SequenceWarnings[warningIndex] = AMANRunwayGroupSequenceWarning{
				Code: warning.Code, Callsign: string(warning.Callsign), RelatedCallsign: string(warning.RelatedCallsign), STARFamily: warning.STARFamily,
			}
		}
		for selectionIndex, selection := range group.SelectionSchedule {
			mapped.SelectionSchedule[selectionIndex], err = aman.FormatTime(selection.EffectiveAt)
			if err != nil {
				return AMANStateEvent{}, fmt.Errorf("map AMAN runway group %q selection: %w", group.ID, err)
			}
		}
		for _, point := range group.RateSchedule {
			if !point.EffectiveAt.After(state.GeneratedAt) {
				continue
			}
			at, formatErr := aman.FormatTime(point.EffectiveAt)
			if formatErr != nil {
				return AMANStateEvent{}, fmt.Errorf("map AMAN runway group %q scheduled rate: %w", group.ID, formatErr)
			}
			mapped.ScheduledRates = append(mapped.ScheduledRates, AMANScheduledRate{EffectiveAt: at, ArrivalsPerHour: point.ArrivalsPerHour})
		}
		if group.ActiveRatePerHour > 0 {
			rate := group.ActiveRatePerHour
			mapped.ActiveRatePerHour = &rate
		}
		if group.RateEffectiveAt != nil {
			formatted, formatErr := aman.FormatTime(*group.RateEffectiveAt)
			if formatErr != nil {
				return AMANStateEvent{}, fmt.Errorf("map AMAN runway group %q rate: %w", group.ID, formatErr)
			}
			mapped.RateEffectiveAt = &formatted
		}
		data.RunwayGroups[i] = mapped
	}
	data.Header = projectAMANHeader(state, technicalHealth, data.TrafficPrediction.Status, data.RunwayGroups, data.ActiveRunwayGroups)
	return AMANStateEvent{Version: AMANWireVersion, Data: data}, nil
}

func projectAMANHeader(state aman.AirportState, health AMANTechnicalHealth, trafficStatus string, groups []AMANRunwayGroup, activeIDs []string) *AMANHeader {
	active := make(map[string]struct{}, len(activeIDs))
	for _, id := range activeIDs {
		active[id] = struct{}{}
	}
	result := &AMANHeader{
		ActiveRunwayGroups: []AMANHeaderRunwayGroup{},
		Readiness:          AMANHeaderReadiness{Status: health.Status, Ready: health.Ready, BlockedReasons: health.BlockedReasons},
		TrafficSummary:     AMANHeaderTrafficSummary{Status: trafficStatus},
	}
	if b := state.ReleaseBuffer; b != nil {
		result.ReleaseBuffer = &AMANReleaseBuffer{Status: b.Status, BlockedReasons: b.BlockedReasons, UnknownCallsigns: b.UnknownCallsigns, AdvisoryReasons: b.AdvisoryReasons, Target: b.Target, InApproach: b.InApproach, Reserved: b.Reserved, Incoming: b.Incoming, Projected: b.Projected(), Unknown: b.Unknown}
	}
	for _, group := range groups {
		_, explicitlyActive := active[group.ID]
		if (activeIDs != nil && !explicitlyActive) || (activeIDs == nil && !group.Selected) {
			continue
		}
		result.ActiveRunwayGroups = append(result.ActiveRunwayGroups, AMANHeaderRunwayGroup{
			ID: group.ID, ActiveRatePerHour: group.ActiveRatePerHour, RateEffectiveAt: group.RateEffectiveAt,
		})
	}
	for _, flight := range state.Flights {
		if flight.SequenceDisposition.Participates() && (flight.State == aman.StateUnstable || flight.State == aman.StateStable) {
			result.TrafficSummary.MaestroHorizonCount++
		}
		if flight.State == aman.StateLanded || flight.State == aman.StateRemoved || flight.TMAEntry == nil ||
			flight.TMAEntry.LastContainment != aman.TMAInside || flight.LatestObservation == nil ||
			flight.LatestObservation.Surveillance == nil || flight.LatestObservation.Surveillance.AltitudeFeet == nil {
			continue
		}
		if *flight.LatestObservation.Surveillance.AltitudeFeet > 1500 {
			result.TrafficSummary.TMAAbove1500FeetCount++
		}
	}
	return result
}

func mapAMANWarnings(snapshot aman.WarningSnapshot) []AMANWarning {
	result := make([]AMANWarning, len(snapshot.Warnings))
	for index, warning := range snapshot.Warnings {
		result[index] = AMANWarning{
			ID: warning.ID, Source: string(warning.Source), Component: stringPointer(warning.Component),
			Severity: string(warning.Severity), Code: warning.Code, RunwayGroupID: stringPointer(warning.RunwayGroupID),
			Callsign: stringPointer(warning.Callsign), RelatedCallsign: stringPointer(warning.RelatedCallsign), Message: warning.Message,
		}
	}
	return result
}

func mapAMANHoldingInformation(model holdingclearance.ReadModel) ([]AMANHoldingEntry, error) {
	result := make([]AMANHoldingEntry, len(model.Entries))
	for index, entry := range model.Entries {
		observedAt, err := aman.FormatTime(entry.ObservedAt)
		if err != nil {
			return nil, err
		}
		result[index] = AMANHoldingEntry{
			Callsign: entry.Callsign, Holding: entry.Holding,
			ClearedAltitude: cloneInt32(entry.ClearedAltitude), SourceStatus: string(entry.SourceStatus), ObservedAt: observedAt,
		}
		result[index].ReleaseTime, err = formatOptionalTime(entry.ReleaseTime)
		if err != nil {
			return nil, err
		}
		if entry.EAT != nil {
			formatted, formatErr := aman.FormatTime(*entry.EAT)
			if formatErr != nil {
				return nil, formatErr
			}
			result[index].FeederEAT = &AMANFeederEAT{Fix: entry.EATFix, Time: formatted}
		}
	}
	return result, nil
}

func mapAMANTrafficPrediction(model trafficprediction.ReadModel) (AMANTrafficPrediction, error) {
	if err := model.Validate(); err != nil {
		return AMANTrafficPrediction{}, err
	}
	generatedAt, err := aman.FormatTime(model.GeneratedAt)
	if err != nil {
		return AMANTrafficPrediction{}, err
	}
	rangeStart, err := aman.FormatTime(model.RangeStart)
	if err != nil {
		return AMANTrafficPrediction{}, err
	}
	rangeEnd, err := aman.FormatTime(model.RangeEnd)
	if err != nil {
		return AMANTrafficPrediction{}, err
	}
	result := AMANTrafficPrediction{
		GeneratedAt: generatedAt, RangeStart: rangeStart, RangeEnd: rangeEnd,
		BucketMinutes: model.BucketMinutes, SourceStatus: string(model.SourceStatus), Status: string(model.Status),
		DegradedReasons: append([]string{}, model.DegradedReasons...),
		Buckets:         make([]AMANTrafficBucket, len(model.Buckets)),
	}
	for index, bucket := range model.Buckets {
		start, formatErr := aman.FormatTime(bucket.Start)
		if formatErr != nil {
			return AMANTrafficPrediction{}, formatErr
		}
		end, formatErr := aman.FormatTime(bucket.End)
		if formatErr != nil {
			return AMANTrafficPrediction{}, formatErr
		}
		mapped := AMANTrafficBucket{
			Start: start, End: end, PlannedCount: bucket.PlannedCount, AirborneCount: bucket.AirborneCount,
			Count: bucket.Count, LoadFactor: bucket.LoadFactor, BucketHigh: bucket.BucketHigh,
			WindowHigh: bucket.WindowHigh, Alert: string(bucket.Alert), Flights: make([]AMANTrafficFlight, len(bucket.Flights)),
		}
		if bucket.SelectedRate != nil {
			effectiveAt, effectiveErr := aman.FormatTime(bucket.SelectedRate.EffectiveAt)
			if effectiveErr != nil {
				return AMANTrafficPrediction{}, effectiveErr
			}
			mapped.SelectedRate = &AMANTrafficSelectedRate{RunwayGroupID: string(bucket.SelectedRate.RunwayGroupID), ArrivalsPerHour: bucket.SelectedRate.ArrivalsPerHour, EffectiveAt: effectiveAt}
		}
		for flightIndex, flight := range bucket.Flights {
			landingAt, landingErr := aman.FormatTime(flight.LandingAt)
			if landingErr != nil {
				return AMANTrafficPrediction{}, landingErr
			}
			mapped.Flights[flightIndex] = AMANTrafficFlight{Callsign: flight.Callsign, Airborne: flight.Airborne, LandingAt: landingAt, TimingSource: string(flight.TimingSource), DataStatus: string(flight.DataStatus)}
		}
		result.Buckets[index] = mapped
	}
	return result, nil
}

func NewAMANCommandRejectedEvent(commandID string, currentRevision aman.SequenceRevision, domainError *aman.DomainError, retryable bool) (AMANCommandRejectedEvent, error) {
	if commandID == "" || domainError == nil || !domainError.Class.Valid() {
		return AMANCommandRejectedEvent{}, fmt.Errorf("map AMAN command rejection: command ID and stable domain error are required")
	}
	return AMANCommandRejectedEvent{Version: AMANWireVersion, Data: AMANCommandRejection{
		CommandID: commandID, Code: string(domainError.Class), Message: domainError.Message,
		CurrentRevision: uint64(currentRevision), Retryable: retryable,
	}}, nil
}

func mapAMANFlight(generatedAt time.Time, flight aman.AMANFlight) (AMANFlight, error) {
	freezeReason, err := mapAMANFreezeReason(flight.FreezeReason)
	if err != nil {
		return AMANFlight{}, err
	}
	result := AMANFlight{
		SurveillanceFresh:     aman.HasFreshArrivalSurveillance(flight.LatestObservation, generatedAt),
		STARSelectionRequired: flight.STARSelectionRequired, ControllerSTARFamily: cloneString(flight.ControllerSTARFamily), PredictionReason: cloneString(flight.PredictionFailureReason), BasicEstimate: flight.Prediction != nil && flight.Prediction.Basis == aman.PredictionBasisFallback,
		Callsign: flight.Callsign, LifecycleState: string(flight.State),
		SequenceDisposition: string(flight.SequenceDisposition.OrDefault()),
		Expedited:           flight.Expedited,
		DataStatus:          string(flight.DataStatus), RunwayGroupID: stringPointer(flight.SelectedRunwayGroup),
		Feeder: cloneString(flight.SelectedFeeder), Star: cloneString(flight.SelectedFeeder),
		STARFamily: cloneString(flight.SelectedSTARFamily), FeederFix: cloneString(flight.SelectedFeederFix), HoldingFix: cloneString(flight.SelectedHolding),
		FreezeReason: freezeReason, Order: cloneInt(flight.Order), QueueOffers: make([]AMANQueueOffer, len(flight.QueueOffers)),
	}
	if result.PredictionReason == nil && flight.Prediction != nil {
		result.PredictionReason = cloneString(flight.Prediction.DegradationReason)
	}
	observation := flight.LatestObservation
	if observation != nil {
		result.AssignedSTAR = cloneString(observation.AssignedSTAR)
		result.AircraftType = cloneString(observation.AircraftType)
		result.WakeCategory = cloneString(observation.WakeCategory)
		result.ClearedAltitude = cloneInt(observation.ClearedAltitude)
	}
	if clearance := flight.HoldingClearance; clearance != nil && clearance.ArrivalClearedAltitude != nil {
		// Position reports reread the persisted strip. For unversioned snapshots,
		// the EuroScope flight plan time stays tied to the report across network updates.
		newerEuroScopeObservation := observation != nil && observation.Provider == aman.ObservationProviderEuroScope &&
			observation.FlightPlan.ObservedAt != nil && clearance.PredatesStripSnapshot(observation.ClearedAltitudeStripRevision, *observation.FlightPlan.ObservedAt)
		if !newerEuroScopeObservation {
			result.ClearedAltitude = nil
			if level := *clearance.ArrivalClearedAltitude; level > 0 {
				value := int(level)
				result.ClearedAltitude = &value
			}
		}
	}
	if flight.Lifecycle != nil {
		result.LifecycleReason = string(flight.Lifecycle.Reason)
	}
	if exception := flight.RunwayGapException; exception != nil {
		opportunity, formatErr := aman.FormatTime(exception.Opportunity)
		if formatErr != nil {
			return AMANFlight{}, formatErr
		}
		result.RunwayGapException = &AMANRunwayGapException{GapID: string(exception.GapID), RunwayGroupID: string(exception.RunwayGroupID), Opportunity: opportunity, CommandID: exception.CommandID}
	}
	if result.FrozenAt, err = formatOptionalTime(flight.FrozenAt); err != nil {
		return AMANFlight{}, err
	}
	if flight.FeederETA != nil {
		if result.FeederFixETA, err = formatOptionalTime(flight.FeederETA.ETA); err != nil {
			return AMANFlight{}, err
		}
		source, passed := string(flight.FeederETA.Source), flight.FeederETA.Passed
		result.FeederFixETASource, result.FeederFixPassed = &source, &passed
	}
	if flight.ActiveRouteFact != nil {
		observedAt, formatErr := aman.FormatTime(flight.ActiveRouteFact.ObservedAt)
		if formatErr != nil {
			return AMANFlight{}, formatErr
		}
		state := flight.ActiveRouteFact.State
		if state == "" {
			state = aman.RouteFactActive
		}
		result.RouteFact = &AMANRouteFact{ID: flight.ActiveRouteFact.ID, Fix: flight.ActiveRouteFact.Fix, ObservedAt: observedAt, State: string(state)}
	}
	if episode := aman.ActiveHoldingEpisode(flight); episode != nil && !episode.StartedAt.After(generatedAt) {
		value, err := aman.FormatTime(*episode.StartedAt)
		if err != nil {
			return AMANFlight{}, err
		}
		source := episode.Source
		elapsed := int64(generatedAt.Sub(*episode.StartedAt) / time.Second)
		result.HoldingStartedAt = &value
		result.HoldingStartSource = &source
		result.HoldingElapsedSeconds = &elapsed
	}
	if flight.Prediction != nil && flight.Prediction.Publishable {
		prediction := flight.Prediction
		if result.RawTETA, err = formatOptionalValue(prediction.RawTETA); err != nil {
			return AMANFlight{}, err
		}
		if result.OperationalTETA, err = formatOptionalValue(prediction.OperationalTETA); err != nil {
			return AMANFlight{}, err
		}
		if result.HoldingFixETA, err = formatOptionalTime(prediction.HoldingFixETA); err != nil {
			return AMANFlight{}, err
		}
		if prediction.HoldingPlan != nil {
			if result.HoldingEntryTime, err = formatOptionalValue(prediction.HoldingPlan.HoldingEntryTime); err != nil {
				return AMANFlight{}, err
			}
			if result.ApproachReleaseTime, err = formatOptionalValue(prediction.HoldingPlan.ApproachReleaseTime); err != nil {
				return AMANFlight{}, err
			}
			if eat := aman.HoldingEAT(flight); eat != nil {
				formatted, formatErr := aman.FormatTime(*eat)
				if formatErr != nil {
					return AMANFlight{}, formatErr
				}
				result.FeederEAT = &AMANFeederEAT{Fix: *flight.SelectedFeederFix, Time: formatted}
			}
			expected, expectedErr := aman.WholeSeconds(prediction.HoldingPlan.ExpectedHoldingDuration.Round(time.Second))
			transit, transitErr := aman.WholeSeconds(prediction.HoldingPlan.PostHoldingTransit.Round(time.Second))
			if expectedErr != nil || transitErr != nil {
				return AMANFlight{}, errors.Join(expectedErr, transitErr)
			}
			result.ExpectedHoldingSeconds, result.PostHoldingTransitSeconds = &expected, &transit
			additional := int64(prediction.HoldingPlan.AdditionalApproachTime / time.Second)
			if additional > 0 {
				result.AdditionalApproachSeconds = &additional
			}
		}
		confidence := string(prediction.Confidence)
		result.Confidence = &confidence
		result.Provenance = &AMANProvenance{ModelVersion: prediction.ModelVersion, ConfigVersion: prediction.ConfigVersion, PerformanceProfileID: cloneString(prediction.PerformanceProfileID), WeatherSource: cloneString(prediction.WeatherSource), Sources: append([]string(nil), prediction.Sources...)}
		// PostgreSQL airport timestamps retain microseconds while flight JSON
		// retains nanoseconds. Compare at the shared persistence precision so
		// loading an otherwise identical snapshot cannot make its input future.
		age := generatedAt.Truncate(time.Microsecond).Sub(prediction.InputObservedAt.Truncate(time.Microsecond))
		if age < 0 {
			return AMANFlight{}, fmt.Errorf("prediction input time follows state generation")
		}
		// Input observations from pre-existing persisted state can retain
		// sub-second source precision. The V1 wire contract is integer seconds,
		// so explicitly round this display-only age while new operational state
		// is normalized to whole seconds at its producer boundary.
		ageSeconds, secondsErr := aman.WholeSeconds(age.Round(time.Second))
		if secondsErr != nil {
			return AMANFlight{}, secondsErr
		}
		result.InputAgeSeconds = &ageSeconds
		result.GeometryVersion = stringValue(prediction.DatasetVersion)
		result.GeometryDigest = stringValue(prediction.GeometryDigest)
		result.DistanceToGoNM = cloneFloat(prediction.DistanceToGoNM)
	}
	if flight.Slot != nil {
		mapped, mapErr := mapAMANSlot(*flight.Slot)
		if mapErr != nil {
			return AMANFlight{}, mapErr
		}
		result.Slot = &mapped
		if predicted, available := aman.GainLossPrediction(flight); available {
			target := aman.GainLossTarget(flight, predicted)
			seconds, secondsErr := aman.GainLossGuidance(predicted, target)
			if secondsErr != nil {
				return AMANFlight{}, secondsErr
			}
			result.GainLossSeconds = &seconds
			if target.Before(flight.Slot.Time) {
				result.GuidanceTargetTime, err = formatOptionalValue(target)
				if err != nil {
					return AMANFlight{}, err
				}
				absorbed := int64(flight.Slot.Time.Sub(target).Round(time.Second) / time.Second)
				result.ApproachAbsorptionSeconds = &absorbed
				if flight.ApproachRelease == nil && flight.ApproachGuidance != nil {
					result.ApproachReleaseForecastTime, err = formatOptionalValue(flight.ApproachGuidance.Plan.ApproachReleaseTime)
					if err != nil {
						return AMANFlight{}, err
					}
				}
			}
		}
	}
	if flight.ETAReview != nil {
		result.ETAReview, err = mapAMANETAReview(*flight.ETAReview)
		if err != nil {
			return AMANFlight{}, err
		}
	}
	if flight.GoAroundConfirmation != nil {
		confirmation := flight.GoAroundConfirmation
		detectedAt, formatErr := aman.FormatTime(confirmation.DetectedAt)
		if formatErr != nil {
			return AMANFlight{}, formatErr
		}
		mapped := &AMANGoAroundConfirmation{EpisodeID: confirmation.EpisodeID, Reason: confirmation.Reason, DetectedAt: detectedAt, Status: string(confirmation.Status), DecidedBy: cloneString(confirmation.DecidedBy), EvidenceTimes: make([]string, len(confirmation.EvidenceTimes))}
		for index, evidenceAt := range confirmation.EvidenceTimes {
			mapped.EvidenceTimes[index], formatErr = aman.FormatTime(evidenceAt)
			if formatErr != nil {
				return AMANFlight{}, formatErr
			}
		}
		mapped.DecidedAt, formatErr = formatOptionalTime(confirmation.DecidedAt)
		if formatErr != nil {
			return AMANFlight{}, formatErr
		}
		if confirmation.ResultingRevision != nil {
			revision := uint64(*confirmation.ResultingRevision)
			mapped.ResultingRevision = &revision
		}
		result.GoAroundConfirmation = mapped
	}
	for i, offer := range flight.QueueOffers {
		candidate, mapErr := mapAMANSlot(offer.CandidateSlot)
		if mapErr != nil {
			return AMANFlight{}, mapErr
		}
		expiresAt, formatErr := aman.FormatTime(offer.ExpiresAt)
		if formatErr != nil {
			return AMANFlight{}, formatErr
		}
		result.QueueOffers[i] = AMANQueueOffer{Callsign: string(offer.Callsign), RunwayGroupID: string(offer.RunwayGroupID), CandidateSlot: candidate, QueuePosition: offer.QueuePosition, ExpiresAt: expiresAt, AirportRevision: uint64(offer.AirportRevision), Reason: string(offer.Reason)}
	}
	return result, nil
}

func mapAMANFreezeReason(reason aman.FreezeReason) (AMANFreezeReason, error) {
	switch reason {
	case aman.FreezeNone:
		return AMANFreezeNone, nil
	case aman.FreezeSuperstable:
		return AMANFreezeSuperstable, nil
	case aman.FreezeTMA:
		return AMANFreezeTMA, nil
	case aman.FreezeManual:
		return AMANFreezeManual, nil
	default:
		return "", fmt.Errorf("unsupported freeze reason %q", reason)
	}
}

func mapAMANSlot(slot aman.Slot) (AMANSlot, error) {
	value, err := aman.FormatTime(slot.Time)
	return AMANSlot{Time: value, RunwayGroupID: string(slot.RunwayGroupID), Sequence: slot.Sequence, Revision: uint64(slot.Revision), Reason: slot.Reason}, err
}

func mapAMANETAReview(review aman.ETAReview) (*AMANETAReview, error) {
	createdAt, err := aman.FormatTime(review.CreatedAt)
	if err != nil {
		return nil, err
	}
	deadlineAt, err := aman.FormatTime(review.DeadlineAt)
	if err != nil {
		return nil, err
	}
	initial, err := aman.FormatTime(review.InitialBaselineTETA)
	if err != nil {
		return nil, err
	}
	calculated, err := aman.FormatTime(review.CalculatedOperationalTETA)
	if err != nil {
		return nil, err
	}
	selected, err := aman.FormatTime(review.SelectedTETA)
	if err != nil {
		return nil, err
	}
	resolved, err := formatOptionalTime(review.ResolvedAt)
	if err != nil {
		return nil, err
	}
	manual, err := formatOptionalTime(review.ManualTETA)
	if err != nil {
		return nil, err
	}
	return &AMANETAReview{Status: string(review.Status), CreatedAt: createdAt, DeadlineAt: deadlineAt, ResolvedAt: resolved, Actor: cloneString(review.Actor), Note: cloneString(review.Note), InitialBaselineTETA: initial, CalculatedOperationalTETA: calculated, SelectedTETA: selected, ManualTETA: manual}, nil
}

func mapAMANTechnicalHealth(value aman.TechnicalHealth) (AMANTechnicalHealth, error) {
	blockedReasons := make([]string, len(value.BlockedReasons))
	copy(blockedReasons, value.BlockedReasons)
	components := []*aman.ComponentHealth{&value.VATSIM, &value.Navigation, &value.Weather, &value.Repository, &value.Predictor, &value.ReplayValidation}
	mapped := make([]AMANComponentHealth, len(components))
	for index, component := range components {
		var err error
		mapped[index], err = mapAMANComponentHealth(*component, value.Status)
		if err != nil {
			return AMANTechnicalHealth{}, err
		}
	}
	return AMANTechnicalHealth{
		Status: string(value.Status), Ready: value.Ready, BlockedReasons: blockedReasons,
		VATSIM: mapped[0], Navigation: mapped[1], Weather: mapped[2], Repository: mapped[3], Predictor: mapped[4], ReplayValidation: mapped[5],
	}, nil
}

func mapAMANComponentHealth(value aman.ComponentHealth, aggregateStatus aman.HealthStatus) (AMANComponentHealth, error) {
	reason := cloneNonEmptyString(value.Reason)
	updatedAt, err := formatOptionalTime(value.UpdatedAt)
	if err != nil {
		return AMANComponentHealth{}, err
	}
	status := value.Status
	if status == "" {
		status = aman.HealthUnavailable
		if aggregateStatus == aman.HealthDisabled {
			status = aman.HealthDisabled
		}
	}
	return AMANComponentHealth{Status: string(status), Reason: reason, UpdatedAt: updatedAt, AgeSeconds: cloneFloat(value.AgeSeconds)}, nil
}

func formatOptionalValue(value time.Time) (*string, error) {
	result, err := aman.FormatTime(value)
	return &result, err
}
func formatOptionalTime(value *time.Time) (*string, error) {
	if value == nil {
		return nil, nil
	}
	return formatOptionalValue(*value)
}
func stringPointer[T ~string](value *T) *string {
	if value == nil {
		return nil
	}
	result := string(*value)
	return &result
}
func stringValue(value string) *string { result := value; return &result }
func cloneString(value *string) *string {
	if value == nil {
		return nil
	}
	result := *value
	return &result
}
func cloneNonEmptyString(value string) *string {
	if value == "" {
		return nil
	}
	result := value
	return &result
}
func cloneInt(value *int) *int {
	if value == nil {
		return nil
	}
	result := *value
	return &result
}

func cloneInt32(value *int32) *int32 {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}
func cloneFloat(value *float64) *float64 {
	if value == nil {
		return nil
	}
	result := *value
	return &result
}
