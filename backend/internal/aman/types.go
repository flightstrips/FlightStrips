package aman

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// Callsign is the sole AMAN flight identity. All adapters normalize it before
// observations enter the domain.
type Callsign = string

// RunwayGroupID identifies an airport-specific AMAN runway group.
type RunwayGroupID string

// SequenceRevision is the monotonically increasing committed revision for an
// airport AMAN state.
type SequenceRevision uint64

type FlightState string

const (
	StatePlanned  FlightState = "planned"
	StateAirborne FlightState = "airborne"
	StateUnstable FlightState = "unstable"
	StateStable   FlightState = "stable"
	StateLanded   FlightState = "landed"
	StateGoAround FlightState = "go_around"
	StateRemoved  FlightState = "removed"
)

func (s FlightState) Valid() bool {
	switch s {
	case StatePlanned, StateAirborne, StateUnstable, StateStable, StateLanded, StateGoAround, StateRemoved:
		return true
	default:
		return false
	}
}

// LifecycleReason records why the flight entered its current lifecycle state.
// It is persisted with the aggregate so restart and replay do not have to
// infer a transition from the current prediction or source status.
type LifecycleReason string

const (
	LifecycleReasonInitial             LifecycleReason = "initial"
	LifecycleReasonAirborneDetected    LifecycleReason = "airborne_detected"
	LifecycleReasonUnstableHorizon     LifecycleReason = "unstable_horizon"
	LifecycleReasonStableHorizon       LifecycleReason = "stable_horizon"
	LifecycleReasonGoAroundConfirmed   LifecycleReason = "go_around_confirmed"
	LifecycleReasonLandingConfirmed    LifecycleReason = "landing_confirmed"
	LifecycleReasonSuddenAppearance    LifecycleReason = "sudden_appearance"
	LifecycleReasonManualRemoval       LifecycleReason = "manual_removal"
	LifecycleReasonDiverted            LifecycleReason = "diverted"
	LifecycleReasonLandedTimeout       LifecycleReason = "landed_timeout"
	LifecycleReasonPlannedCancellation LifecycleReason = "planned_cancellation"
	LifecycleReasonSourceDisappearance LifecycleReason = "source_disappearance"
)

func (r LifecycleReason) Valid() bool {
	switch r {
	case LifecycleReasonInitial,
		LifecycleReasonAirborneDetected,
		LifecycleReasonUnstableHorizon,
		LifecycleReasonStableHorizon,
		LifecycleReasonGoAroundConfirmed,
		LifecycleReasonLandingConfirmed,
		LifecycleReasonSuddenAppearance,
		LifecycleReasonManualRemoval,
		LifecycleReasonDiverted,
		LifecycleReasonLandedTimeout,
		LifecycleReasonPlannedCancellation,
		LifecycleReasonSourceDisappearance:
		return true
	default:
		return false
	}
}

type DataStatus string

const (
	DataFresh        DataStatus = "fresh"
	DataStale        DataStatus = "stale"
	DataDisconnected DataStatus = "disconnected"
)

func (s DataStatus) Valid() bool {
	return s == DataFresh || s == DataStale || s == DataDisconnected
}

type RolloutMode string

const (
	ModeDisabled      RolloutMode = "disabled"
	ModeShadow        RolloutMode = "shadow"
	ModeReadOnly      RolloutMode = "read_only"
	ModeAuthoritative RolloutMode = "authoritative"
)

func (m RolloutMode) Valid() bool {
	switch m {
	case ModeDisabled, ModeShadow, ModeReadOnly, ModeAuthoritative:
		return true
	default:
		return false
	}
}

// ObservationSourceMode selects which external facts may establish and keep
// AMAN flights current. Hybrid is the backwards-compatible live mode;
// EuroScope mode is fully offline and never requires a VATSIM source.
type ObservationSourceMode string

const (
	ObservationSourceHybrid    ObservationSourceMode = "hybrid"
	ObservationSourceVATSIM    ObservationSourceMode = "vatsim"
	ObservationSourceEuroScope ObservationSourceMode = "euroscope"
)

func (m ObservationSourceMode) Valid() bool {
	return m == ObservationSourceHybrid || m == ObservationSourceVATSIM || m == ObservationSourceEuroScope
}

func (m ObservationSourceMode) UsesVATSIM() bool {
	return m == ObservationSourceHybrid || m == ObservationSourceVATSIM
}

func (m ObservationSourceMode) UsesEuroScope() bool {
	return m == ObservationSourceHybrid || m == ObservationSourceEuroScope
}

type Confidence string

const (
	ConfidenceUnknown Confidence = "unknown"
	ConfidenceLow     Confidence = "low"
	ConfidenceMedium  Confidence = "medium"
	ConfidenceHigh    Confidence = "high"
)

func (c Confidence) Valid() bool {
	switch c {
	case ConfidenceUnknown, ConfidenceLow, ConfidenceMedium, ConfidenceHigh:
		return true
	default:
		return false
	}
}

// OperationalReason explains why OperationalTETA differs from, or follows,
// the latest physical prediction. Lifecycle and sequencing consumers must use
// OperationalTETA rather than inferring policy from RawTETA or the flight
// state. Live advisory comparisons such as gain/loss may use RawTETA directly.
type OperationalReason string

const (
	OperationalReasonPredicted          OperationalReason = "predicted"
	OperationalReasonSmoothed           OperationalReason = "smoothed"
	OperationalReasonDeadband           OperationalReason = "deadband"
	OperationalReasonRateLimited        OperationalReason = "rate_limited"
	OperationalReasonRouteRevision      OperationalReason = "route_revision"
	OperationalReasonRouteRecovery      OperationalReason = "route_recovery"
	OperationalReasonRunwayGroupChanged OperationalReason = "runway_group_changed"
	OperationalReasonFirstUnstable      OperationalReason = "first_unstable"
	OperationalReasonManualOverride     OperationalReason = "manual_override"
	OperationalReasonSuperstableFreeze  OperationalReason = "superstable_freeze"
	OperationalReasonTMAFreeze          OperationalReason = "tma_freeze"
	OperationalReasonGoAround           OperationalReason = "go_around"
	OperationalReasonHoldingPriority    OperationalReason = "holding_priority"
)

func (r OperationalReason) Valid() bool {
	switch r {
	case OperationalReasonPredicted,
		OperationalReasonSmoothed,
		OperationalReasonDeadband,
		OperationalReasonRateLimited,
		OperationalReasonRouteRevision,
		OperationalReasonRouteRecovery,
		OperationalReasonRunwayGroupChanged,
		OperationalReasonFirstUnstable,
		OperationalReasonManualOverride,
		OperationalReasonSuperstableFreeze,
		OperationalReasonTMAFreeze,
		OperationalReasonGoAround,
		OperationalReasonHoldingPriority:
		return true
	default:
		return false
	}
}

// BaselineSource identifies the deterministic input used before the
// route-aware predictor can calculate a replacement raw prediction.
//
// The source is retained with a held first-airborne baseline so a restored
// aggregate retains the exact provenance of its initial prediction.
type BaselineSource string

const (
	BaselineSourceNone                                            BaselineSource = "none"
	BaselineSourcePlannedEOBTFiledEET                             BaselineSource = "planned_eobt_filed_eet"
	BaselineSourcePlannedEstimatedDepartureFiledEET               BaselineSource = "planned_estimated_departure_filed_eet"
	BaselineSourcePlannedEOBTAPIEstimatedFlightTime               BaselineSource = "planned_eobt_api_estimated_flight_time"
	BaselineSourcePlannedEstimatedDepartureAPIEstimatedFlightTime BaselineSource = "planned_estimated_departure_api_estimated_flight_time"
	BaselineSourceAirborneFiledEET                                BaselineSource = "airborne_filed_eet"
	BaselineSourceAirborneAPIEstimatedFlightTime                  BaselineSource = "airborne_api_estimated_flight_time"
	BaselineSourceAirborneGreatCircle                             BaselineSource = "airborne_great_circle"
	BaselineSourceRouteAware                                      BaselineSource = "route_aware"
)

func (s BaselineSource) Valid() bool {
	switch s {
	case BaselineSourceNone,
		BaselineSourcePlannedEOBTFiledEET,
		BaselineSourcePlannedEstimatedDepartureFiledEET,
		BaselineSourcePlannedEOBTAPIEstimatedFlightTime,
		BaselineSourcePlannedEstimatedDepartureAPIEstimatedFlightTime,
		BaselineSourceAirborneFiledEET,
		BaselineSourceAirborneAPIEstimatedFlightTime,
		BaselineSourceAirborneGreatCircle,
		BaselineSourceRouteAware:
		return true
	default:
		return false
	}
}

// BaselineDegradationReason is persisted with a successful degraded baseline.
// It is deliberately separate from transient unavailable reasons so corrupt
// aggregate JSON cannot claim a successful fallback with arbitrary text.
type BaselineDegradationReason string

const (
	BaselineDegradationFiledEETMissingAPIUsed BaselineDegradationReason = "filed_eet_missing_api_estimated_flight_time_used"
	BaselineDegradationGreatCircleUsed        BaselineDegradationReason = "route_geometry_or_duration_unavailable_great_circle_used"
)

func (r BaselineDegradationReason) Valid() bool {
	return r == BaselineDegradationFiledEETMissingAPIUsed || r == BaselineDegradationGreatCircleUsed
}

// FreezeReason is the only representation of an operational TETA/slot freeze.
// A flight must not add a parallel state or locked boolean.
type FreezeReason string

const (
	FreezeNone        FreezeReason = "none"
	FreezeSuperstable FreezeReason = "superstable"
	FreezeTMA         FreezeReason = "tma"
	FreezeManual      FreezeReason = "manual"
)

func (r FreezeReason) Valid() bool {
	switch r {
	case FreezeNone, FreezeSuperstable, FreezeTMA, FreezeManual:
		return true
	default:
		return false
	}
}

// FlightObservation is the provider-neutral reconciliation input. Adapters
// map their vendor data to this value before it reaches AMAN.
type FlightObservation struct {
	Callsign     string
	Origin       string
	Destination  string
	AircraftType *string
	WakeCategory *string
	FiledRoute   *string
	// AssignedSTAR is the authoritative EuroScope assignment; nil clears it.
	AssignedSTAR   *string
	RequestedLevel *int
	// ClearedAltitude is the EuroScope cleared flight level in feet, or the
	// EuroScope approach codes 1 (ILS) and 2 (visual). It is display-only:
	// holding logic reads the level from HoldingClearance instead.
	ClearedAltitude              *int
	ClearedAltitudeStripRevision StripRevision
	PlannedTiming                *PlannedTiming
	FlightPlan                   FlightPlanFact
	Surveillance                 *SurveillanceFact
	// HoldingClearance is an optional EuroScope strip fact. Keeping it with the
	// observation lets initial strip synchronization create the aggregate and
	// its clearance atomically on the next reconciliation.
	HoldingClearance *HoldingClearance
	// SurveillanceSource identifies the provider of Surveillance only. Flight
	// plan facts remain provider-neutral, allowing a fresh EuroScope position
	// to overlay VATSIM flight-plan data without replacing it.
	SurveillanceSource SurveillanceSource
	// Provider identifies the adapter that owns this complete source
	// view. It is independent of SurveillanceSource because an EuroScope strip
	// can exist before the first position report.
	Provider        ObservationProvider
	TakeoffDetected *time.Time
	ReconciledAt    time.Time
	SourceStatus    DataStatus
	Missing         bool
}

// HoldingClearanceFact is the authoritative controller clearance copied from
// an EuroScope strip. EAT deliberately remains the source HHMM text here; the
// AMAN owner resolves it against a trusted clock when it accepts the fact.
type HoldingClearanceFact struct {
	Callsign        string
	Origin          string
	Destination     string
	Hold            string
	HoldType        HoldingClearanceType
	HoldEAT         string
	ClearedAltitude *int32
	ObservedAt      time.Time
	StripRevision   StripRevision
	// DedicatedClearedAltitude marks an explicit controller CFL update.
	DedicatedClearedAltitude bool
}

type HoldingClearanceType string

const (
	HoldingClearanceEnroute HoldingClearanceType = "enroute"
	HoldingClearanceTSA     HoldingClearanceType = "tsa"
)

// HoldingClearance is the normalized, authoritative clearance retained on the
// flight aggregate. An empty Hold is a durable cancellation marker; keeping
// it prevents an older replayed observation from restoring a cleared hold.
type HoldingClearance struct {
	Hold            string
	HoldType        HoldingClearanceType
	HoldEAT         string
	ClearedAltitude *int32
	ObservedAt      time.Time
	// ArrivalClearedAltitude is the strip's CFL even without a hold. Zero
	// means no level is assigned. Nil means the fact lacks an arrival CFL.
	ArrivalClearedAltitude *int32 `json:",omitempty"`
	// ArrivalClearedAltitudeAt advances when a strip snapshot confirms the
	// same CFL without changing the holding clearance or its observation time.
	ArrivalClearedAltitudeAt time.Time     `json:",omitzero"`
	StripRevision            StripRevision `json:",omitzero"`
	// PreviousStripRevision keeps the last known version when the current
	// snapshot was assembled without the persisted row version.
	PreviousStripRevision StripRevision `json:",omitzero"`
}

type SurveillanceSource string

const (
	SurveillanceSourceVATSIM    SurveillanceSource = "vatsim"
	SurveillanceSourceEuroScope SurveillanceSource = "euroscope"
)

func (s SurveillanceSource) Valid() bool {
	switch s {
	case "", SurveillanceSourceVATSIM, SurveillanceSourceEuroScope:
		return true
	default:
		return false
	}
}

type ObservationProvider string

const (
	ObservationProviderVATSIM    ObservationProvider = "vatsim"
	ObservationProviderEuroScope ObservationProvider = "euroscope"
)

func (s ObservationProvider) Valid() bool {
	switch s {
	case "", ObservationProviderVATSIM, ObservationProviderEuroScope:
		return true
	default:
		return false
	}
}

// UsesEuroScopeSurveillance treats legacy observations with no explicit
// source as VATSIM observations, preserving persisted-state compatibility.
func (o FlightObservation) UsesEuroScopeSurveillance() bool {
	return o.SurveillanceSource == SurveillanceSourceEuroScope
}

// PlannedTiming contains provider-neutral planned times. Durations are domain
// time.Duration values; owning wire packages serialize them as whole seconds.
type PlannedTiming struct {
	EstimatedOffBlockTime *time.Time
	EstimatedEnrouteTime  *time.Duration
}

// FlightPlanFact records the source ordering facts for a flight plan.
type FlightPlanFact struct {
	Revision   *uint64
	ObservedAt *time.Time
}

// SurveillanceFact is an optional positional observation. Coordinates are
// WGS84 degrees, altitude is feet, ground speed is knots, and track is true
// degrees in [0,360).
type SurveillanceFact struct {
	LatitudeDegrees   float64
	LongitudeDegrees  float64
	AltitudeFeet      *int
	GroundspeedKnots  *float64
	GroundspeedSource string
	TrackTrueDegrees  *float64
	Sequence          *uint64
	ObservedAt        *time.Time
}

// Prediction separates a physical/model result from the backend-owned value
// used for lifecycle and sequencing. RawTETA continues to move during a
// freeze; OperationalTETA is the only value consumers sequence.
type Prediction struct {
	// HoldingToFeederTransit is derived from the same accepted terminal-leg
	// durations as TETA. It supplies EAT-based feeder timing when the terminal
	// configuration does not carry a nominal holding-to-feeder duration.
	HoldingToFeederTransit *time.Duration
	RawTETA                time.Time
	RawRETA                *time.Time
	OperationalTETA        time.Time
	OperationalReason      OperationalReason

	GeneratedAt       time.Time
	InputObservedAt   time.Time
	Confidence        Confidence
	Publishable       bool
	DegradationReason *string

	DatasetVersion string
	GeometryDigest string
	DistanceToGoNM *float64
	// RemainingRouteFixes records accepted physical route progress at
	// InputObservedAt for every prediction basis, including RETA, which has
	// no performance Calculation. An absent list supplies no release evidence.
	RemainingRouteFixes []string
	HoldingFixETA       *time.Time
	HoldingPlan         *HoldingPlan
	// RouteFeederETA preserves the physical feeder estimate from this prediction
	// while the controller-facing feeder clock follows a planned holding release.
	RouteFeederETA *FeederETAState
	// TerminalDigest identifies the geometry for a basic join without a progress cursor.
	TerminalDigest string
	// HoldingPlanBlockedBy identifies a protected earlier release that makes
	// this flight's current runway slot incompatible with the holding queue.
	// It blocks automatic advancement, never publication of the calculated EAT.
	HoldingPlanBlockedBy *Callsign

	ModelVersion  string
	ConfigVersion string
	// Basis names the operationally selected raw prediction policy. Empty is
	// accepted for aggregates written before this provenance was introduced.
	Basis                PredictionBasis
	PerformanceProfileID *string
	WeatherSource        *string
	Sources              []string
	// Calculation retains the exact route sections and model durations that
	// produced this raw prediction. It is deliberately persisted with the
	// prediction, but is served only from the on-demand flight-detail API.
	Calculation *PredictionCalculation
	// RouteEstimate retains the accepted route and leg times for estimates
	// made without the performance and wind model.
	RouteEstimate []PredictionLeg
	// RouteProjectionPending withholds the previous geometry while its
	// prediction remains usable for timing after a route clearance changes.
	RouteProjectionPending bool
}

// WithoutRouteProjection keeps the accepted timing while invalidating the
// route presented to controllers. A fresh prediction supplies the next route.
func (p Prediction) WithoutRouteProjection() Prediction {
	p.RouteProjectionPending = true
	p.RouteEstimate = nil
	p.RouteFeederETA = nil
	return p
}

func (f AMANFlight) HasCurrentPredictionRoute() bool {
	return f.Prediction != nil && f.Prediction.Publishable && !f.Prediction.RouteProjectionPending &&
		!f.RunwayChangePending && !f.ArrivalPathChanged
}

// FeederETASource records which policy owns the current feeder-fix timing.
// It is deliberately independent from landing and holding-fix prediction
// provenance so later lifecycle policy cannot silently substitute either.
type FeederETASource string

const (
	FeederETASourceRoute   FeederETASource = "route"
	FeederETASourceHolding FeederETASource = "holding"
	FeederETASourceManual  FeederETASource = "manual"
	FeederETASourcePassed  FeederETASource = "passed"
)

func (s FeederETASource) Valid() bool {
	switch s {
	case FeederETASourceRoute, FeederETASourceHolding, FeederETASourceManual, FeederETASourcePassed:
		return true
	default:
		return false
	}
}

// FeederETAState is the persisted feeder-fix timing and its provenance.
// Passed is an authoritative route-progress fact, not a synthetic timestamp:
// a passed feeder therefore has no ETA and uses the passed source.
type FeederETAState struct {
	ETA    *time.Time
	Source FeederETASource
	Passed bool
}

func (s FeederETAState) Validate() error {
	if !s.Source.Valid() {
		return invalid("feeder ETA source is invalid")
	}
	if s.Passed {
		if s.Source != FeederETASourcePassed || s.ETA != nil {
			return invalid("passed feeder must use passed provenance without an ETA")
		}
		return nil
	}
	if s.Source == FeederETASourcePassed || s.ETA == nil {
		return invalid("unpassed feeder requires an ETA and timing provenance")
	}
	return requireUTCTime("feeder ETA", *s.ETA)
}

type PredictionBasis string

const (
	PredictionBasisPerformanceWind PredictionBasis = "performance_wind"
	PredictionBasisRETA            PredictionBasis = "reta"
	PredictionBasisFallback        PredictionBasis = "basic_terminal"
)

func (b PredictionBasis) Valid() bool {
	return b == "" || b == PredictionBasisPerformanceWind || b == PredictionBasisRETA || b == PredictionBasisFallback
}

// HoldingPlan is the slot-derived arrival-management plan for a flight that
// can still use its configured holding fix. It never moves the committed slot:
// it explains how long the flight is expected to hold before being released
// toward that fixed landing time. Approaching traffic uses its live forecast;
// confirmed holding uses the retained fix-to-landing release basis.
type HoldingPlan struct {
	HoldingEntryTime    time.Time
	ApproachReleaseTime time.Time
	// FeederEAT is the planned feeder crossing, independent of lifecycle ETA overrides.
	FeederEAT               *time.Time `json:",omitempty"`
	ExpectedHoldingDuration time.Duration
	PostHoldingTransit      time.Duration
	AdditionalApproachTime  time.Duration
}

// HoldingReleaseBasis retains the fix-to-landing journey for one confirmed
// holding episode. Surveillance around the racetrack must not revise an EAT.
type HoldingReleaseBasis struct {
	HoldingID          string
	Fix                string
	RunwayGroupID      RunwayGroupID
	RouteDigest        string
	HoldingEntryTime   time.Time
	PostHoldingTransit time.Duration
	FeederFix          string         `json:",omitempty"`
	FeederTransit      *time.Duration `json:",omitempty"`
}

func (b HoldingReleaseBasis) Validate() error {
	if b.HoldingID == "" || b.Fix == "" || b.RunwayGroupID == "" || b.RouteDigest == "" || b.PostHoldingTransit <= 0 {
		return invalid("holding release basis requires a hold, runway, route and positive transit")
	}
	if b.FeederTransit != nil && (b.FeederFix == "" || *b.FeederTransit < 0 || *b.FeederTransit > b.PostHoldingTransit) {
		return invalid("holding release basis has invalid feeder transit")
	}
	return requireUTCTime("holding release entry time", b.HoldingEntryTime)
}

// HoldingStackState is a surveillance-derived operational fact. Confirmed is
// set only after consecutive observations inside the published holding
// geometry, so an aircraft merely approaching the holding fix is never used
// as stack traffic.
// An unconfirmed cleared aircraft may retain its first sighting with zero
// consecutive observations while outside the footprint on an outbound leg.
type HoldingStackState struct {
	HoldingID               string
	FirstObservedAt         time.Time
	CandidateObservedAt     time.Time
	ConsecutiveObservations uint32
	Confirmed               bool
}

func (p HoldingPlan) Validate() error {
	if err := requireUTCTime("holding entry time", p.HoldingEntryTime); err != nil {
		return err
	}
	if err := requireUTCTime("approach release time", p.ApproachReleaseTime); err != nil {
		return err
	}
	if p.FeederEAT != nil {
		if err := requireUTCTime("feeder EAT", *p.FeederEAT); err != nil {
			return err
		}
		if p.FeederEAT.Before(p.ApproachReleaseTime) {
			return invalid("feeder EAT precedes holding release")
		}
	}
	if p.AdditionalApproachTime < 0 {
		return invalid("additional approach time cannot be negative")
	}
	if !p.ApproachReleaseTime.After(p.HoldingEntryTime) || p.ExpectedHoldingDuration <= 0 || p.PostHoldingTransit <= 0 {
		return invalid("holding plan timing is invalid")
	}
	if p.ApproachReleaseTime.Sub(p.HoldingEntryTime) != p.ExpectedHoldingDuration {
		return invalid("holding plan duration does not match entry and release")
	}
	return nil
}

// PredictionCalculation is the inspectable physical-model breakdown for one
// accepted raw prediction. Operational smoothing, freezing and sequencing are
// intentionally not folded into these leg values.
type PredictionCalculation struct {
	NoWindDuration time.Duration
	Duration       time.Duration
	Legs           []PredictionLeg
	Segments       []PredictionSegment
}

// PredictionLeg describes one remaining route section at the instant the
// prediction was accepted. Coordinates are WGS84 degrees, course is true
// degrees, and duration is the modelled duration for this section.
type PredictionLeg struct {
	ID                string
	From, To          string
	StartLatitude     float64
	StartLongitude    float64
	EndLatitude       float64
	EndLongitude      float64
	DistanceNM        float64
	CourseTrueDegrees float64
	NoWindDuration    time.Duration
	Duration          time.Duration
}

// PredictionSegment preserves the model inputs underneath a route leg. It is
// diagnostic evidence for the on-demand detail view, not a sequencing input.
// Tailwind is positive; nil means wind was not applied for that segment.
type PredictionSegment struct {
	RouteLegIndex                                    int
	PreTOD                                           bool
	PhaseID, PhaseName, PhaseFormula                 string
	DistanceNM, CourseTrueDegrees                    float64
	StartAltitudeFeet, EndAltitudeFeet, AltitudeFeet float64
	IndicatedAirspeedKnots                           *float64
	NoWindGroundspeedKnots, GroundspeedKnots         float64
	TailwindKnots                                    *float64
	NoWindDuration, Duration                         time.Duration
}

// RawTETASample is one accepted physical/model output in the persisted
// smoothing window. The window is deliberately small and complete: retaining
// the TETA together with its generation time makes a restart produce the same
// median and rate-limited result without re-reading an external source.
type RawTETASample struct {
	TETA        time.Time
	GeneratedAt time.Time
	ObservedAt  time.Time
}

// PredictionFilterState contains only automatic outlier-filter bookkeeping.
// Prediction itself always remains the last accepted physical calculation.
type PredictionFilterState struct {
	LastObservedAt time.Time
	Pending        *PredictionCandidate
	Unreliable     bool
}

type PredictionCandidate struct {
	TETA            time.Time
	FeederETA       *time.Time
	FirstObservedAt time.Time
	Since           time.Time
	Samples         uint32
}

// BaselineState is the narrow persisted result of the first normal airborne
// calculation. It is held unchanged until the owning state engine supplies an
// explicit Unstable-review reset. The baseline predictor owns how this value
// is created; the aggregate owns its persistence through StateCommit.
type BaselineState struct {
	ArrivalAt            time.Time
	AirborneSensedAt     time.Time
	Source               BaselineSource
	Confidence           Confidence
	DegradationReason    *BaselineDegradationReason
	SpeedDefaultsVersion string
	FlightPlanRevision   *uint64
	FlightPlanObservedAt time.Time
	ModelVersion         string
	ConfigVersion        string
}

// Slot is a committed sequencing result. It intentionally has no locked
// field: freezes are represented exclusively by AMANFlight.FreezeReason.
type Slot struct {
	Time          time.Time
	RunwayGroupID RunwayGroupID
	Sequence      int
	Revision      SequenceRevision
	Reason        string
}

// QueueOfferReason explains why an occupied earlier slot is exposed as a
// revision-bound opportunity. Presentation code must not infer eligibility
// from this value.
type QueueOfferReason string

const (
	QueueOfferEarlierOccupiedSlot QueueOfferReason = "earlier_occupied_slot"
)

func (r QueueOfferReason) Valid() bool { return r == QueueOfferEarlierOccupiedSlot }

// QueueOffer is a persisted read model for one flight and one occupied earlier
// slot. CandidateSlot and AirportRevision always belong to the same committed
// airport replacement state.
type QueueOffer struct {
	Callsign        string
	RunwayGroupID   RunwayGroupID
	CandidateSlot   Slot
	QueuePosition   int
	ExpiresAt       time.Time
	AirportRevision SequenceRevision
	Reason          QueueOfferReason
}

// RouteFact is the currently active operational route fact. Transport and
// tracking-authority details belong to the route-fact owner, not this core
// contract.
type RouteFact struct {
	ID             string
	Callsign       string
	Fix            string
	Issuer         string
	ObservedAt     time.Time
	ReceivedAt     time.Time
	DatasetVersion string
	State          RouteFactState
}

// RouteFactState is supplied by the direct-to fact owner. Trajectory consumes
// it and never infers expiry from wall-clock time.
type RouteFactState string

const (
	RouteFactActive  RouteFactState = "active"
	RouteFactCleared RouteFactState = "cleared"
	RouteFactExpired RouteFactState = "expired"
)

func (s RouteFactState) Valid() bool {
	return s == "" || s == RouteFactActive || s == RouteFactCleared || s == RouteFactExpired
}

// RouteProgress is task-owned projection state persisted inside AMANFlight's
// aggregate JSON. The compatibility identity intentionally includes exact
// manifest/terminal revisions so same-cycle terminal activation resets safely.
// RouteRecovery holds provisional physical evidence separately from accepted
// route progress. Reconciliation of the same observation cannot advance it.
type RouteRecovery struct {
	FlightPlanRevision                uint64
	RunwayGroupID                     RunwayGroupID
	RouteFactID                       string
	GeometryDigest                    string
	LegIndex                          int
	AlongTrackNM                      float64
	LatitudeDegrees, LongitudeDegrees float64
	ObservedAt                        time.Time
	Samples                           uint8
}

// RoutePosition dates actual surveillance independently of inferred progress.
type RoutePosition struct {
	LatitudeDegrees, LongitudeDegrees float64
	ObservedAt                        time.Time
}

type RouteProgress struct {
	PhysicalPosition   *RoutePosition
	GeometryDigest     string
	ManifestRevision   int64
	TerminalDigest     string
	FlightPlanRevision uint64
	RouteFactID        string
	RunwayGroupID      RunwayGroupID
	LegIndex           int
	RejoinLegIndex     int
	AlongTrackNM       float64
	// ObservedAt dates the physical progress anchor, so a gap in prediction
	// updates does not permanently trap the aircraft in a fixed search window.
	ObservedAt *time.Time `json:"ObservedAt,omitempty"`
	// RecoveryCandidateFix and RecoveryCandidateSamples retain the
	// surveillance-derived direct-to candidate across reconciliation cycles.
	// A candidate is not treated as an inferred direct until consecutive
	// observations agree on the same fix.
	RecoveryCandidateFix     string
	RecoveryCandidateSamples uint8
	// RecoveryUnlocated permits a candidate-leg anchor only when recovery
	// began without compatible physical progress. Omitted legacy values keep
	// their existing bounds; a zero along-track value alone proves nothing.
	RecoveryUnlocated bool `json:"RecoveryUnlocated,omitempty"`
	// DescentConfirmed is latched after consecutive surveillance reports show
	// a real descent. It prevents a level-off or small climb later in the
	// arrival from making the predictor project a return to filed cruise.
	DescentConfirmed       bool
	DescentEvidenceSamples uint8
}

// DescentEvidence persists surveillance evidence independently of route geometry.
// A basic STAR join has no accepted route leg on which to store this evidence.
type DescentEvidence struct {
	Confirmed bool
	Samples   uint8
}

// ETAReviewStatus is the durable state of the first-Unstable TETA review.
// A nil AMANFlight.ETAReview has the same meaning as ReviewNone; the explicit
// zero status is retained for wire mappings that cannot represent a nil value.
type ETAReviewStatus string

const (
	ReviewNone                       ETAReviewStatus = "none"
	ReviewPending                    ETAReviewStatus = "pending"
	ReviewAcceptedCalculatedTETA     ETAReviewStatus = "accepted_calculated_teta"
	ReviewKeptInitialFPLETA          ETAReviewStatus = "kept_initial_fpl_eta"
	ReviewManualETA                  ETAReviewStatus = "manual_eta"
	ReviewAutoAcceptedCalculatedTETA ETAReviewStatus = "auto_accepted_calculated_teta"
)

func (s ETAReviewStatus) Valid() bool {
	switch s {
	case ReviewNone, ReviewPending, ReviewAcceptedCalculatedTETA,
		ReviewKeptInitialFPLETA, ReviewManualETA, ReviewAutoAcceptedCalculatedTETA:
		return true
	default:
		return false
	}
}

// ETAReview records both alternatives and the selected operational value so a
// restart never has to reconstruct the controller decision from prediction
// history. Raw TETA remains exclusively inside Prediction.
type ETAReview struct {
	Status                    ETAReviewStatus
	CreatedAt                 time.Time
	DeadlineAt                time.Time
	ResolvedAt                *time.Time
	Actor                     *string
	Note                      *string
	InitialBaselineTETA       time.Time
	CalculatedOperationalTETA time.Time
	SelectedTETA              time.Time
	ManualTETA                *time.Time
}

// OperationalException records an explicit degraded path that is orthogonal
// to lifecycle and ETA discrepancy review state.
type OperationalException struct {
	Reason     OperationalExceptionReason
	DetectedAt time.Time
}

type OperationalExceptionReason string

const (
	OperationalExceptionSuddenInsideFreeze OperationalExceptionReason = "sudden_appearance_inside_freeze_horizon_manual_review"
)

func (r OperationalExceptionReason) Valid() bool {
	return r == OperationalExceptionSuddenInsideFreeze
}

// GoAroundEvidence is one accepted surveillance sample retained by the
// go-around detector. Evidence is persisted oldest-first so replay and restart
// do not need to recover provider history.
type GoAroundEvidence struct {
	ObservedAt         time.Time
	Sequence           *uint64
	LatitudeDegrees    float64
	LongitudeDegrees   float64
	AltitudeFeet       int
	GroundspeedKnots   float64
	TrackTrueDegrees   *float64
	ClimbEvidence      bool
	TrackAwayEvidence  bool
	RunwayExitEvidence bool
}

// GoAroundDetectionState is the complete persisted detector cursor. Episode
// is incremented only when an approach arms; LastEmittedEpisode makes an
// already-confirmed episode idempotent across commit retries and restart.
type GoAroundDetectionState struct {
	PolicyVersion         string
	Evidence              []GoAroundEvidence
	ArmCount              int
	ClimbCount            int
	TrackAwayCount        int
	RunwayExitCount       int
	Armed                 bool
	ArmedAt               *time.Time
	ArmedCorridorID       string
	Episode               uint64
	LastEmittedEpisode    uint64
	LastProcessedAt       *time.Time
	LastProcessedSequence *uint64
	ThresholdCrossed      bool
	// AwaitingReset suppresses a second prompt while the same detected
	// departure from final continues to produce qualifying samples. It is
	// cleared only after the aircraft leaves the final corridor or an explicit
	// detector-reset fact is observed.
	AwaitingReset           bool
	LastControllerCommandID string
}

type GoAroundConfirmationStatus string

const (
	GoAroundConfirmationPending   GoAroundConfirmationStatus = "pending"
	GoAroundConfirmationConfirmed GoAroundConfirmationStatus = "confirmed"
	GoAroundConfirmationRejected  GoAroundConfirmationStatus = "rejected"
)

func (s GoAroundConfirmationStatus) Valid() bool {
	return s == GoAroundConfirmationPending || s == GoAroundConfirmationConfirmed || s == GoAroundConfirmationRejected
}

// GoAroundConfirmation is the durable operator decision record for one
// automatically detected episode. Evidence is copied from the detector so a
// restart never needs to reconstruct the prompt from provider history.
type GoAroundConfirmation struct {
	EpisodeID         string
	Reason            string
	DetectedAt        time.Time
	EvidenceTimes     []time.Time
	Status            GoAroundConfirmationStatus
	DecidedAt         *time.Time
	DecidedBy         *string
	DecisionCommandID *string
	ResultingRevision *SequenceRevision
}

// LifecycleState is the persisted ordering cursor and current-state entry
// metadata owned by the lifecycle reducer. The event fingerprint makes an
// exact retry idempotent; LastEventAt rejects delayed events that would
// otherwise regress the aggregate after a restart.
type LifecycleState struct {
	EnteredAt            time.Time
	Reason               LifecycleReason
	LastEventID          string
	LastEventFingerprint string
	LastEventAt          time.Time
	// ReconciliationPending is set across stale/disconnected periods and is
	// cleared only when a current fresh snapshot explicitly observes or omits
	// the flight. A fresh source-status transition alone cannot resume timers.
	ReconciliationPending bool
	Absence               *AbsenceState
}

// AbsenceState is the persisted disappearance timer. RemovalDueAt is nil
// while source data is unknown. Remaining preserves only the already-earned
// fresh-data delay, so outage time cannot advance removal after restart.
type AbsenceState struct {
	MissingSince time.Time
	RemovalDueAt *time.Time
	Remaining    time.Duration
}

// RunwayGroupPolicy is the airport-state identity for a runway group. The
// sequence component owns the policy's rate and spacing declarations.
type RunwayGroupPolicy struct {
	WakeSpacing *WakeSpacing
	ID          RunwayGroupID
	// Active is the additive persistence marker for ActiveRunwayGroups. Selected
	// remains the single-group compatibility projection during the rollout.
	Active               bool
	Selected             bool
	SelectionSchedule    []RunwayGroupSelectionPoint
	SelectionConflict    *string
	ActiveRatePerHour    uint32
	RateEffectiveAt      *time.Time
	RateSchedule         []RunwayGroupRatePoint
	SameSTARSpacing      *SameSTARSpacingPolicy
	SequenceWarnings     []RunwayGroupSequenceWarning
	Gaps                 []RunwayGap
	Closures             []RunwayClosure
	CapacityReservations []RunwayCapacityReservation
}

// RunwayGroupSequenceWarning is a persisted, message-independent conflict.
// Callsign is the trailing flight and RelatedCallsign is its leader.
type RunwayGroupSequenceWarning struct {
	Code            string
	Callsign        string
	RelatedCallsign string
	STARFamily      string
	ActualSpacing   time.Duration `json:",omitempty"`
	RequiredSpacing time.Duration `json:",omitempty"`
}

type RunwayGroupSelectionPoint struct {
	EffectiveAt     time.Time
	CommandRevision SequenceRevision
	Source          RunwayGroupSelectionSource
}

type RunwayGroupSelectionSource string

const RunwayGroupSelectionSourceFMPCommand RunwayGroupSelectionSource = "fmp_command"

type RunwayGroupRatePoint struct {
	EffectiveAt     time.Time
	ArrivalsPerHour uint32
	// ReplanFromRate is the previous rate when the new rate is already
	// saved but its slot replan has yet to commit.
	ReplanFromRate uint32 `json:",omitempty"`
	// Keep the former rate only for unchanged pairs through the last
	// committed approach. Successive reductions can preserve different rates.
	RetainedSpacing []RetainedRateSpacing `json:",omitempty"`
}

type RetainedRateSpacing struct {
	Leader, Follower      Callsign
	LeadingAt, TrailingAt time.Time
	ArrivalsPerHour       uint32
}

type SameSTARSpacingPolicy struct {
	Enabled               bool
	ActivationRatePerHour uint32
	MinimumEmptySlots     uint32
}

type TMAContainment string

const (
	TMAOutside TMAContainment = "outside"
	TMAInside  TMAContainment = "inside"
)

func (c TMAContainment) Valid() bool {
	return c == TMAOutside || c == TMAInside
}

// TMAEntryState is the persisted observation cursor for one arrival episode.
// Its presence distinguishes a flight with an accepted prior containment
// observation from a legacy or newly observed flight. FreezeTriggered is
// sticky until the owning lifecycle starts a new arrival episode.
type TMAEntryState struct {
	LastContainment TMAContainment
	LastObservedAt  time.Time
	FreezeTriggered bool
	HasBeenInside   bool
}

func (s TMAEntryState) Validate() error {
	if !s.LastContainment.Valid() {
		return invalid("TMA containment is invalid")
	}
	return requireUTCTime("TMA containment observed at", s.LastObservedAt)
}

// ManualSequencePosition retains the local order requested by a controller.
// It constrains relative sequence only; all three targets may move in time.
type ManualSequencePosition struct {
	AfterCallsign  Callsign
	BeforeCallsign Callsign
	// Only Insert behind uses physical readiness for a basic estimate.
	// Older positions and ordinary moves and swaps keep the gain allowance.
	Inserted bool `json:",omitempty"`
	// Preserve the committed relative order with crossed members of the
	// same hold, even when the runway neighbours belong to another stream.
	HoldingPeers []Callsign `json:",omitempty"`
}

// AMANFlight is the persisted aggregate shape. All operational TETA, state,
// freeze, slot, and order changes are backend-owned.
type AMANFlight struct {
	Callsign            string
	State               FlightState
	SequenceDisposition SequenceDisposition
	// Expedited records an FMP admission outside the managed runway sequence.
	// Keep the compatible desequenced disposition, and count the arrival in intake.
	Expedited           bool
	DataStatus          DataStatus
	Prediction          *Prediction
	PredictionFilter    *PredictionFilterState
	RawTETASamples      []RawTETASample
	ArrivalBaseline     *BaselineState
	LatestObservation   *FlightObservation
	SelectedRunwayGroup *RunwayGroupID

	// Climbing records the altitude trend at the latest surveillance timestamp.
	Climbing bool
	// LastGroundedAt is the latest validated ground radar time across providers.
	// Retain it through metadata refreshes and restarts to reject old takeoffs.
	LastGroundedAt *time.Time
	// SelectedFeeder remains the deployed JSON compatibility field. It carries
	// the STAR-family identity until all persisted-state consumers migrate.
	SelectedFeeder     *string
	SelectedSTARFamily *string
	SelectedFeederFix  *string
	SelectedHolding    *string
	FeederETA          *FeederETAState
	// DerivedFeederETA keeps the latest route/holding result while a manual
	// override owns FeederETA. It is additive so legacy persisted JSON remains
	// readable and reset can fall back to nil until the next derivation.
	DerivedFeederETA *FeederETAState
	// InitialTiming retains the first accepted estimates and scheduled times
	// for flight information; live prediction/slot updates must not rewrite it.
	InitialTiming             *FlightInitialTiming
	HoldingClearance          *HoldingClearance
	HoldingStack              *HoldingStackState
	HoldingEpisode            *HoldingEpisode
	HoldingReleaseReservation *HoldingReleaseReservation
	PendingHoldingLevel       *PendingHoldingLevel
	HoldingStackReleaseOrder  *HoldingStackReleaseOrder
	HoldingReleaseBasis       *HoldingReleaseBasis
	ApproachRelease           *ApproachReleaseReservation
	ApproachGuidance          *ApproachGuidancePlan
	// ApproachEntry retains fresh physical workload timing independently of
	// the landing ETA filter. It never changes a slot or holding release.
	ApproachEntry *ApproachEntryEstimate
	// HoldingClearanceCanceledAt retains the last actual cancellation time across blank strip snapshots.
	HoldingClearanceCanceledAt *time.Time
	ActiveRouteFact            *RouteFact
	// ActiveRouteQueryKey identifies the geometry installed at ActiveRouteKey.
	ActiveRouteQueryKey  string
	ActiveRouteKey       *string
	ActiveRouteDatasetID *string
	RouteRecovery        *RouteRecovery
	// RouteRefreshQueryKey scopes the retry deadline independently of the
	// installed route while an amendment cannot be materialized.
	RouteRefreshQueryKey string
	RouteRefreshAfter    *time.Time
	RouteProgress        *RouteProgress
	// ArrivalPathChanged survives temporary prediction outages so reassignment
	// cannot bypass a destination holding queue when navigation recovers.
	ArrivalPathChanged bool
	// RunwayChangePending survives outages until runway-dependent geometry and
	// timing have been rebuilt. It does not release a protected holding slot.
	RunwayChangePending bool
	TMAEntry            *TMAEntryState
	// Fallback progress must not become the physical anchor of a recovered
	// provider route, whose leg indices and digest are different.
	FallbackRouteProgress   *RouteProgress
	FallbackDescent         *DescentEvidence
	STARSelectionRequired   bool
	ControllerSTARFamily    *string
	PredictionFailureReason *string
	// ManualSequenceIncluded is retained for persisted-state compatibility.
	// WTC/L aircraft are automatically sequenceable regardless of engine.
	ManualSequenceIncluded bool
	FreezeReason           FreezeReason
	FrozenAt               *time.Time
	FrozenOperationalTETA  *time.Time
	FrozenSlot             *Slot
	Slot                   *Slot
	Order                  *int
	ManualOrder            *int
	ManualPosition         *ManualSequencePosition
	QueueOffers            []QueueOffer
	ETAReview              *ETAReview
	OperationalException   *OperationalException
	RunwayGapException     *RunwayGapException
	GoAroundDetection      *GoAroundDetectionState
	GoAroundConfirmation   *GoAroundConfirmation
	Lifecycle              *LifecycleState
	UpdatedAt              time.Time
	// LastSlotReviewAt keeps the automatic retry interval across restarts.
	LastSlotReviewAt *time.Time
}

// STARFamilyIdentity returns the explicit sequencing identity when present,
// falling back to the deployed compatibility field for persisted legacy rows.
func (f AMANFlight) STARFamilyIdentity() string {
	if f.SelectedSTARFamily != nil {
		return *f.SelectedSTARFamily
	}
	if f.SelectedFeeder != nil {
		return *f.SelectedFeeder
	}
	return ""
}

// TerminalPathIdentity separates the operational feeder-fix selector from
// the legacy STAR-family selector. Callers should pass both values through to
// trajectory lookup: explicit state must never silently fall back, while a
// row persisted before feeder fixes existed still resolves by SelectedFeeder.
func (f AMANFlight) TerminalPathIdentity() (feederFix, legacySTARFamily string) {
	if f.SelectedFeederFix != nil {
		return *f.SelectedFeederFix, ""
	}
	if f.SelectedFeeder != nil {
		return "", *f.SelectedFeeder
	}
	return "", ""
}

// AirportState is the sole source for one coherent AMAN replacement state.
// Revisions are allocated only when a committed domain result changes it.
type AirportState struct {
	InsertionSTARFamilies map[RunwayGroupID][]string
	SessionID             int32
	Airport               string
	Revision              SequenceRevision
	GeneratedAt           time.Time
	PolicyVersion         string
	Mode                  RolloutMode
	// Nil preserves the deployment feature flag default for existing sessions.
	HoldingEATWritebackEnabled *bool
	Authoritative              bool
	Flights                    []AMANFlight
	RunwayGroups               []RunwayGroupPolicy
	// ActiveRunwayGroups is the canonical active landing-runway set. A nil slice
	// denotes persisted legacy state that is still represented by Selected.
	ActiveRunwayGroups []RunwayGroupID
	ReleaseBuffer      *ReleaseBufferSummary
}

// CommandMetadata is shared by typed command values. It deliberately does not
// use a kind plus nullable fields; each command owner defines a separate type.
type CommandMetadata struct {
	CommandID        string
	ExpectedRevision SequenceRevision
}

type ErrorClass string

const (
	ErrorInvalidArgument              ErrorClass = "invalid_argument"
	ErrorNotFound                     ErrorClass = "not_found"
	ErrorRevisionConflict             ErrorClass = "revision_conflict"
	ErrorUnauthorized                 ErrorClass = "unauthorized"
	ErrorReadOnly                     ErrorClass = "read_only"
	ErrorInvalidTransition            ErrorClass = "invalid_transition"
	ErrorDependencyUnavailable        ErrorClass = "dependency_unavailable"
	ErrorDegradedOrIncompleteGeometry ErrorClass = "degraded_or_incomplete_geometry"
	ErrorUnsupportedLeg               ErrorClass = "unsupported_leg"
	ErrorDatasetMismatch              ErrorClass = "dataset_mismatch"
	ErrorCorruptData                  ErrorClass = "corrupt_data"
	ErrorActiveFlightConflict         ErrorClass = "active_flight_conflict"
)

func (c ErrorClass) Valid() bool {
	switch c {
	case ErrorInvalidArgument, ErrorNotFound, ErrorRevisionConflict, ErrorUnauthorized, ErrorReadOnly,
		ErrorInvalidTransition, ErrorDependencyUnavailable, ErrorDegradedOrIncompleteGeometry,
		ErrorUnsupportedLeg, ErrorDatasetMismatch, ErrorCorruptData, ErrorActiveFlightConflict:
		return true
	default:
		return false
	}
}

// DomainError provides a stable, provider-independent error class for a
// transport adapter to map once at its boundary.
type DomainError struct {
	Class   ErrorClass
	Message string
}

func (e *DomainError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Message == "" {
		return string(e.Class)
	}
	return fmt.Sprintf("%s: %s", e.Class, e.Message)
}

// Validate checks the unit and nullability rules that can be established at
// the neutral observation boundary without imposing a source implementation.
func (o FlightObservation) Validate() error {
	if strings.TrimSpace(o.Callsign) == "" ||
		strings.TrimSpace(o.Origin) == "" || strings.TrimSpace(o.Destination) == "" {
		return invalid("flight observation identity is incomplete")
	}
	if !o.SourceStatus.Valid() {
		return invalid("source status is invalid")
	}
	if !o.SurveillanceSource.Valid() {
		return invalid("surveillance source is invalid")
	}
	if !o.Provider.Valid() {
		return invalid("observation source is invalid")
	}
	if err := requireUTCTime("reconciled at", o.ReconciledAt); err != nil {
		return err
	}
	if o.FlightPlan.ObservedAt != nil {
		if err := requireUTCTime("flight plan observed at", *o.FlightPlan.ObservedAt); err != nil {
			return err
		}
	}
	if o.TakeoffDetected != nil {
		if err := requireUTCTime("takeoff detected at", *o.TakeoffDetected); err != nil {
			return err
		}
	}
	if o.Surveillance != nil {
		if err := o.Surveillance.validate(); err != nil {
			return err
		}
	}
	if o.HoldingClearance != nil {
		if err := requireUTCTime("holding clearance observation", o.HoldingClearance.ObservedAt); err != nil {
			return err
		}
	}
	return nil
}

func (s SurveillanceFact) validate() error {
	if s.LatitudeDegrees < -90 || s.LatitudeDegrees > 90 || s.LongitudeDegrees < -180 || s.LongitudeDegrees > 180 {
		return invalid("surveillance coordinates are invalid")
	}
	if s.GroundspeedKnots != nil && *s.GroundspeedKnots < 0 {
		return invalid("ground speed cannot be negative")
	}
	if s.TrackTrueDegrees != nil && (*s.TrackTrueDegrees < 0 || *s.TrackTrueDegrees >= 360) {
		return invalid("track must be true degrees in [0,360)")
	}
	if s.ObservedAt == nil {
		return invalid("surveillance observed at is required")
	}
	return requireUTCTime("surveillance observed at", *s.ObservedAt)
}

func (p Prediction) Validate() error {
	if p.HoldingToFeederTransit != nil && *p.HoldingToFeederTransit < 0 {
		return invalid("holding-to-feeder transit cannot be negative")
	}
	if err := requireUTCTime("raw TETA", p.RawTETA); err != nil {
		return err
	}
	if err := requireUTCTime("operational TETA", p.OperationalTETA); err != nil {
		return err
	}
	if p.RawRETA != nil {
		if err := requireUTCTime("raw RETA", *p.RawRETA); err != nil {
			return err
		}
	}
	if !p.OperationalReason.Valid() {
		return invalid("operational reason is invalid")
	}
	if err := requireUTCTime("generated at", p.GeneratedAt); err != nil {
		return err
	}
	if err := requireUTCTime("input observed at", p.InputObservedAt); err != nil {
		return err
	}
	if !p.Confidence.Valid() {
		return invalid("confidence is invalid")
	}
	if strings.TrimSpace(p.DatasetVersion) == "" || strings.TrimSpace(p.GeometryDigest) == "" ||
		strings.TrimSpace(p.ModelVersion) == "" || strings.TrimSpace(p.ConfigVersion) == "" {
		return invalid("prediction provenance is incomplete")
	}
	if !p.Basis.Valid() {
		return invalid("prediction basis is invalid")
	}
	if p.DistanceToGoNM != nil && *p.DistanceToGoNM < 0 {
		return invalid("distance to go cannot be negative")
	}
	if p.HoldingFixETA != nil {
		if err := requireUTCTime("holding fix ETA", *p.HoldingFixETA); err != nil {
			return err
		}
	}
	if feeder := p.RouteFeederETA; feeder != nil {
		if feeder.Source != FeederETASourceRoute && feeder.Source != FeederETASourcePassed {
			return invalid("prediction feeder ETA requires route provenance")
		}
		if err := feeder.Validate(); err != nil {
			return err
		}
	}
	if p.HoldingPlan != nil {
		if err := p.HoldingPlan.Validate(); err != nil {
			return err
		}
	}
	if p.Sources == nil {
		return invalid("prediction sources must be explicit")
	}
	if p.Calculation != nil {
		if err := p.Calculation.Validate(); err != nil {
			return err
		}
	}
	for _, leg := range p.RouteEstimate {
		if err := leg.Validate(); err != nil {
			return err
		}
	}
	return nil
}

func (c PredictionCalculation) Validate() error {
	if c.NoWindDuration <= 0 || c.Duration <= 0 || len(c.Legs) == 0 {
		return invalid("prediction calculation is incomplete")
	}
	total, noWindTotal := time.Duration(0), time.Duration(0)
	hasNoWindLegDuration, missingNoWindLegDuration := false, false
	for _, leg := range c.Legs {
		if err := leg.Validate(); err != nil {
			return err
		}
		total += leg.Duration
		noWindTotal += leg.NoWindDuration
		hasNoWindLegDuration = hasNoWindLegDuration || leg.NoWindDuration > 0
		missingNoWindLegDuration = missingNoWindLegDuration || leg.NoWindDuration == 0
	}
	if total != c.Duration {
		return invalid("prediction calculation duration does not match its legs")
	}
	if hasNoWindLegDuration && missingNoWindLegDuration {
		return invalid("prediction no-wind leg durations must be complete")
	}
	if hasNoWindLegDuration && noWindTotal != c.NoWindDuration {
		return invalid("prediction no-wind calculation duration does not match its legs")
	}
	if len(c.Segments) > 0 {
		segmentTotal, segmentNoWindTotal := time.Duration(0), time.Duration(0)
		for _, segment := range c.Segments {
			if err := segment.Validate(len(c.Legs)); err != nil {
				return err
			}
			segmentTotal += segment.Duration
			segmentNoWindTotal += segment.NoWindDuration
		}
		if segmentTotal != c.Duration || segmentNoWindTotal != c.NoWindDuration {
			return invalid("prediction calculation duration does not match its segments")
		}
	}
	return nil
}

func (l PredictionLeg) Validate() error {
	if !isTrimmedNonEmpty(l.ID) || !isTrimmedNonEmpty(l.From) || !isTrimmedNonEmpty(l.To) ||
		l.DistanceNM <= 0 || math.IsNaN(l.DistanceNM) || math.IsInf(l.DistanceNM, 0) ||
		l.CourseTrueDegrees < 0 || l.CourseTrueDegrees >= 360 || math.IsNaN(l.CourseTrueDegrees) || math.IsInf(l.CourseTrueDegrees, 0) ||
		l.NoWindDuration < 0 || l.Duration <= 0 {
		return invalid("prediction leg is invalid")
	}
	for _, coordinate := range []struct{ latitude, longitude float64 }{
		{l.StartLatitude, l.StartLongitude}, {l.EndLatitude, l.EndLongitude},
	} {
		if math.IsNaN(coordinate.latitude) || math.IsInf(coordinate.latitude, 0) || coordinate.latitude < -90 || coordinate.latitude > 90 ||
			math.IsNaN(coordinate.longitude) || math.IsInf(coordinate.longitude, 0) || coordinate.longitude < -180 || coordinate.longitude > 180 {
			return invalid("prediction leg coordinate is invalid")
		}
	}
	return nil
}

func (s PredictionSegment) Validate(legCount int) error {
	if s.RouteLegIndex < 0 || s.RouteLegIndex >= legCount || s.DistanceNM <= 0 || s.CourseTrueDegrees < 0 || s.CourseTrueDegrees >= 360 ||
		s.StartAltitudeFeet < 0 || s.EndAltitudeFeet < 0 || s.AltitudeFeet < 0 || s.NoWindGroundspeedKnots <= 0 || s.GroundspeedKnots <= 0 ||
		s.NoWindDuration <= 0 || s.Duration <= 0 {
		return invalid("prediction segment is invalid")
	}
	if (s.PhaseID != "" || s.PhaseName != "" || s.PhaseFormula != "") && (!isTrimmedNonEmpty(s.PhaseID) || !isTrimmedNonEmpty(s.PhaseName) || !isTrimmedNonEmpty(s.PhaseFormula)) {
		return invalid("prediction segment phase is invalid")
	}
	for _, value := range []float64{s.DistanceNM, s.CourseTrueDegrees, s.StartAltitudeFeet, s.EndAltitudeFeet, s.AltitudeFeet, s.NoWindGroundspeedKnots, s.GroundspeedKnots} {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return invalid("prediction segment is invalid")
		}
	}
	for _, value := range []*float64{s.IndicatedAirspeedKnots, s.TailwindKnots} {
		if value != nil && (math.IsNaN(*value) || math.IsInf(*value, 0)) {
			return invalid("prediction segment is invalid")
		}
	}
	return nil
}

func (b BaselineState) Validate() error {
	if err := requireUTCTime("baseline arrival", b.ArrivalAt); err != nil {
		return err
	}
	if err := requireUTCTime("baseline airborne sensed at", b.AirborneSensedAt); err != nil {
		return err
	}
	if !b.ArrivalAt.After(b.AirborneSensedAt) {
		return invalid("baseline arrival must be after airborne sensed at")
	}
	if err := requireUTCTime("baseline flight plan observed at", b.FlightPlanObservedAt); err != nil {
		return err
	}
	if !b.Source.Valid() || !b.Source.holdsAirborneBaseline() || !b.Confidence.Valid() {
		return invalid("baseline provenance is invalid")
	}
	if strings.TrimSpace(b.ModelVersion) == "" || strings.TrimSpace(b.ConfigVersion) == "" {
		return invalid("baseline model and config versions are required")
	}
	switch b.Source {
	case BaselineSourceAirborneFiledEET:
		if b.DegradationReason != nil || b.SpeedDefaultsVersion != "" {
			return invalid("filed airborne baseline must not claim degradation or speed defaults")
		}
	case BaselineSourceAirborneAPIEstimatedFlightTime:
		if b.DegradationReason == nil || *b.DegradationReason != BaselineDegradationFiledEETMissingAPIUsed || b.SpeedDefaultsVersion != "" {
			return invalid("API airborne baseline provenance is invalid")
		}
	case BaselineSourceAirborneGreatCircle:
		if b.DegradationReason == nil || *b.DegradationReason != BaselineDegradationGreatCircleUsed || strings.TrimSpace(b.SpeedDefaultsVersion) == "" {
			return invalid("great-circle airborne baseline provenance is invalid")
		}
	}
	return nil
}

func (s BaselineSource) holdsAirborneBaseline() bool {
	return s == BaselineSourceAirborneFiledEET ||
		s == BaselineSourceAirborneAPIEstimatedFlightTime ||
		s == BaselineSourceAirborneGreatCircle
}

func (f AMANFlight) Validate() error {
	if f.LastGroundedAt != nil {
		if err := requireUTCTime("last grounded at", *f.LastGroundedAt); err != nil {
			return err
		}
	}
	if f.InitialTiming != nil {
		if err := f.InitialTiming.Validate(); err != nil {
			return err
		}
	}
	if strings.TrimSpace(f.Callsign) == "" {
		return invalid("flight callsign is required")
	}
	if !f.State.Valid() || !f.DataStatus.Valid() || !f.FreezeReason.Valid() {
		return invalid("flight has an invalid state")
	}
	if !f.SequenceDisposition.OrDefault().Valid() {
		return invalid("flight has an invalid sequence disposition")
	}
	if !isTrimmedNonEmpty(f.Callsign) {
		return invalid("flight requires callsign")
	}
	if f.SelectedSTARFamily != nil {
		if !isTrimmedNonEmpty(*f.SelectedSTARFamily) {
			return invalid("selected STAR family is invalid")
		}
		if f.SelectedFeeder == nil || *f.SelectedFeeder != *f.SelectedSTARFamily {
			return invalid("selected legacy feeder must match selected STAR family")
		}
	}
	if f.SelectedFeederFix != nil && (f.SelectedSTARFamily == nil || !isTrimmedNonEmpty(*f.SelectedFeederFix)) {
		return invalid("selected feeder fix requires a valid selected STAR family")
	}
	if f.FeederETA != nil {
		if f.SelectedFeederFix == nil {
			return invalid("feeder ETA requires a selected feeder fix")
		}
		if err := f.FeederETA.Validate(); err != nil {
			return err
		}
	}
	if f.DerivedFeederETA != nil {
		if f.SelectedFeederFix == nil || f.DerivedFeederETA.Source == FeederETASourceManual {
			return invalid("derived feeder ETA requires a feeder fix and non-manual provenance")
		}
		if err := f.DerivedFeederETA.Validate(); err != nil {
			return err
		}
		if f.FeederETA == nil || f.FeederETA.Source != FeederETASourceManual && !sameFeederETA(f.FeederETA, f.DerivedFeederETA) {
			return invalid("effective and derived feeder ETA provenance is inconsistent")
		}
	}
	if f.Prediction != nil {
		if err := f.Prediction.Validate(); err != nil {
			return err
		}
	}
	if f.PredictionFilter != nil {
		if err := f.PredictionFilter.Validate(); err != nil {
			return err
		}
	}
	if f.LatestObservation != nil {
		if err := f.LatestObservation.Validate(); err != nil {
			return err
		}
		if f.LatestObservation.Callsign != f.Callsign {
			return invalid("latest observation identity does not match flight")
		}
	}
	if len(f.RawTETASamples) > 3 {
		return invalid("raw TETA smoothing window exceeds three samples")
	}
	for index, sample := range f.RawTETASamples {
		if err := sample.Validate(); err != nil {
			return err
		}
		if index > 0 && !sample.GeneratedAt.After(f.RawTETASamples[index-1].GeneratedAt) {
			return invalid("raw TETA smoothing samples must be ordered by generation time")
		}
	}
	if f.ArrivalBaseline != nil {
		if err := f.ArrivalBaseline.Validate(); err != nil {
			return err
		}
	}
	if f.ManualOrder != nil && *f.ManualOrder < 1 {
		return invalid("manual sequence order must be positive")
	}
	if f.ETAReview != nil {
		if err := f.ETAReview.Validate(); err != nil {
			return err
		}
		if f.ETAReview.Status != ReviewNone && (f.ArrivalBaseline == nil || !f.ArrivalBaseline.ArrivalAt.Equal(f.ETAReview.InitialBaselineTETA)) {
			return invalid("ETA review initial baseline does not match the flight baseline")
		}
	}
	if f.ActiveRouteFact != nil && !f.ActiveRouteFact.State.Valid() {
		return invalid("route fact state is invalid")
	}
	if f.HoldingClearance != nil {
		if err := requireUTCTime("holding clearance observation", f.HoldingClearance.ObservedAt); err != nil {
			return err
		}
		if f.HoldingClearance.Hold != strings.ToUpper(strings.TrimSpace(f.HoldingClearance.Hold)) ||
			f.HoldingClearance.HoldEAT != strings.TrimSpace(f.HoldingClearance.HoldEAT) {
			return invalid("holding clearance is not normalized")
		}
		if f.HoldingClearance.Hold == "" && f.HoldingClearance.HoldType != "" {
			return invalid("cleared holding clearance cannot retain a type")
		}
		if f.HoldingClearance.Hold != "" && f.HoldingClearance.HoldType != HoldingClearanceEnroute && f.HoldingClearance.HoldType != HoldingClearanceTSA {
			return invalid("holding clearance type is invalid")
		}
	}
	if f.HoldingClearanceCanceledAt != nil {
		if err := requireUTCTime("holding clearance canceled at", *f.HoldingClearanceCanceledAt); err != nil {
			return err
		}
	}
	if f.ActiveRouteKey != nil && strings.TrimSpace(*f.ActiveRouteKey) == "" {
		return invalid("active route key cannot be empty")
	}
	if f.ActiveRouteDatasetID != nil && strings.TrimSpace(*f.ActiveRouteDatasetID) == "" {
		return invalid("active route dataset ID cannot be empty")
	}
	if f.RouteRefreshAfter != nil {
		if err := requireUTCTime("route refresh after", *f.RouteRefreshAfter); err != nil {
			return err
		}
	}
	if r := f.RouteRecovery; r != nil {
		if err := requireUTCTime("route recovery observation", r.ObservedAt); err != nil {
			return err
		}
		if r.GeometryDigest == "" || r.LegIndex < 0 || !finiteRouteRecovery(r) {
			return invalid("route recovery is invalid")
		}
	}
	if f.RouteProgress != nil {
		if p := f.RouteProgress.PhysicalPosition; p != nil {
			if err := requireUTCTime("physical route position", p.ObservedAt); err != nil {
				return err
			}
			if !finite(p.LatitudeDegrees) || !finite(p.LongitudeDegrees) || math.Abs(p.LatitudeDegrees) > 90 || math.Abs(p.LongitudeDegrees) > 180 {
				return invalid("physical route position is invalid")
			}
		}
		if f.RouteProgress.ObservedAt != nil {
			if err := requireUTCTime("route progress observed at", *f.RouteProgress.ObservedAt); err != nil {
				return err
			}
		}
		if strings.TrimSpace(f.RouteProgress.GeometryDigest) == "" || f.RouteProgress.ManifestRevision < 1 || f.RouteProgress.LegIndex < 0 || f.RouteProgress.RejoinLegIndex < 0 || f.RouteProgress.AlongTrackNM < 0 || math.IsNaN(f.RouteProgress.AlongTrackNM) || math.IsInf(f.RouteProgress.AlongTrackNM, 0) {
			return invalid("route progress is invalid")
		}
		if (strings.TrimSpace(f.RouteProgress.RecoveryCandidateFix) == "") != (f.RouteProgress.RecoveryCandidateSamples == 0) {
			return invalid("route recovery candidate state is invalid")
		}
		if f.RouteProgress.RecoveryUnlocated && f.RouteProgress.RecoveryCandidateSamples == 0 {
			return invalid("unlocated route recovery requires a candidate")
		}
		if f.RouteProgress.DescentConfirmed && f.RouteProgress.DescentEvidenceSamples == 0 {
			return invalid("confirmed route descent requires surveillance evidence")
		}
	}
	if f.FallbackDescent != nil && f.FallbackDescent.Confirmed && f.FallbackDescent.Samples == 0 {
		return invalid("confirmed fallback descent requires surveillance evidence")
	}
	if f.TMAEntry != nil {
		if err := f.TMAEntry.Validate(); err != nil {
			return err
		}
	}
	if f.HoldingEpisode != nil {
		if err := f.HoldingEpisode.Validate(); err != nil {
			return err
		}
	}
	if r := f.HoldingReleaseReservation; r != nil && (r.CommandID == "" || r.EpisodeID == "" || r.HoldingID == "" || r.Level < 0 || r.Rank < 1) {
		return invalid("invalid rebuilt holding release reservation")
	}
	if pending := f.PendingHoldingLevel; pending != nil {
		if err := requireUTCTime("pending holding level change", pending.ChangedAt); err != nil {
			return err
		}
	}
	if order := f.HoldingStackReleaseOrder; order != nil && (order.EpisodeID == "" || order.Rank < 1) {
		return invalid("invalid holding stack release order")
	}
	if f.HoldingStack != nil {
		if !isTrimmedNonEmpty(f.HoldingStack.HoldingID) || f.HoldingStack.Confirmed && f.HoldingStack.ConsecutiveObservations == 0 {
			return invalid("holding stack state is invalid")
		}
		if err := requireUTCTime("holding stack observation", f.HoldingStack.CandidateObservedAt); err != nil {
			return err
		}
		if !f.HoldingStack.FirstObservedAt.IsZero() {
			if err := requireUTCTime("holding stack entry", f.HoldingStack.FirstObservedAt); err != nil {
				return err
			}
			if f.HoldingStack.FirstObservedAt.After(f.HoldingStack.CandidateObservedAt) {
				return invalid("holding stack entry follows latest observation")
			}
		}
	}
	if f.Lifecycle != nil {
		if err := f.Lifecycle.Validate(); err != nil {
			return err
		}
		if f.Lifecycle.EnteredAt.After(f.Lifecycle.LastEventAt) {
			return invalid("lifecycle state entry cannot follow its event cursor")
		}
		if !f.lifecycleReasonMatchesState() {
			return invalid("lifecycle reason does not match flight state")
		}
		if f.Lifecycle.Absence != nil {
			if err := f.Lifecycle.Absence.Validate(); err != nil {
				return err
			}
			if f.Lifecycle.ReconciliationPending && f.Lifecycle.Absence.RemovalDueAt != nil {
				return invalid("pending source reconciliation cannot run an absence timer")
			}
		}
	}
	if f.OperationalException != nil {
		if !f.OperationalException.Reason.Valid() {
			return invalid("operational exception reason is invalid")
		}
		if err := requireUTCTime("operational exception detected at", f.OperationalException.DetectedAt); err != nil {
			return err
		}
	}
	if f.RunwayGapException != nil {
		if err := f.RunwayGapException.Validate(); err != nil {
			return err
		}
		if f.RunwayGapException.Callsign != f.Callsign || f.Slot == nil ||
			f.RunwayGapException.RunwayGroupID != f.Slot.RunwayGroupID ||
			!f.RunwayGapException.Opportunity.Equal(f.Slot.Time) {
			return invalid("runway gap exception does not match its flight slot")
		}
	}
	if f.ApproachRelease != nil {
		if err := f.ApproachRelease.Validate(); err != nil {
			return err
		}
	}
	if f.ApproachGuidance != nil {
		if err := f.ApproachGuidance.Validate(); err != nil {
			return err
		}
	}
	if f.ApproachEntry != nil {
		if err := f.ApproachEntry.Validate(); err != nil {
			return err
		}
	}
	if f.HoldingReleaseBasis != nil {
		if err := f.HoldingReleaseBasis.Validate(); err != nil {
			return err
		}
	}
	if f.GoAroundDetection != nil {
		if err := f.GoAroundDetection.Validate(); err != nil {
			return err
		}
	}
	if f.GoAroundConfirmation != nil {
		if err := f.GoAroundConfirmation.Validate(); err != nil {
			return err
		}
	}
	if err := f.validateFreeze(); err != nil {
		return err
	}
	if f.Slot != nil {
		if err := f.Slot.validate(); err != nil {
			return err
		}
	}
	seenOffers := make(map[int]struct{}, len(f.QueueOffers))
	for index, offer := range f.QueueOffers {
		if err := offer.validate(); err != nil {
			return err
		}
		if offer.Callsign != f.Callsign {
			return invalid("queue offer flight does not match its aggregate")
		}
		if f.Slot == nil || offer.RunwayGroupID != f.Slot.RunwayGroupID || offer.CandidateSlot.RunwayGroupID != f.Slot.RunwayGroupID || offer.CandidateSlot.Sequence >= f.Slot.Sequence || !offer.CandidateSlot.Time.Before(f.Slot.Time) {
			return invalid("queue offer candidate is not earlier than the assigned slot")
		}
		if _, duplicate := seenOffers[offer.CandidateSlot.Sequence]; duplicate {
			return invalid("flight contains duplicate queue offer candidate")
		}
		seenOffers[offer.CandidateSlot.Sequence] = struct{}{}
		if index > 0 {
			previous := f.QueueOffers[index-1]
			if offer.CandidateSlot.Sequence < previous.CandidateSlot.Sequence ||
				(offer.CandidateSlot.Sequence == previous.CandidateSlot.Sequence && offer.QueuePosition < previous.QueuePosition) {
				return invalid("queue offers are not in canonical order")
			}
		}
	}
	return requireUTCTime("updated at", f.UpdatedAt)
}

func sameFeederETA(left, right *FeederETAState) bool {
	if left == nil || right == nil || left.Source != right.Source || left.Passed != right.Passed || (left.ETA == nil) != (right.ETA == nil) {
		return false
	}
	return left.ETA == nil || left.ETA.Equal(*right.ETA)
}

func (s GoAroundDetectionState) Validate() error {
	if s.empty() {
		return nil
	}
	if !isTrimmedNonEmpty(s.PolicyVersion) {
		return invalid("go-around detector policy version is required")
	}
	if len(s.Evidence) > 64 {
		return invalid("go-around detector evidence exceeds the durable bound")
	}
	for index, evidence := range s.Evidence {
		if err := evidence.Validate(); err != nil {
			return err
		}
		if index > 0 && !evidence.ObservedAt.After(s.Evidence[index-1].ObservedAt) {
			return invalid("go-around detector evidence must be ordered oldest-first")
		}
		if index > 0 && evidence.Sequence != nil && s.Evidence[index-1].Sequence != nil && *evidence.Sequence <= *s.Evidence[index-1].Sequence {
			return invalid("go-around detector evidence sequence must increase")
		}
	}
	for _, count := range []int{s.ArmCount, s.ClimbCount, s.TrackAwayCount, s.RunwayExitCount} {
		if count < 0 || count > len(s.Evidence) {
			return invalid("go-around detector counter is invalid")
		}
	}
	if s.LastEmittedEpisode > s.Episode {
		return invalid("go-around emitted episode exceeds the current episode")
	}
	if s.LastProcessedAt != nil {
		if err := requireUTCTime("go-around last processed at", *s.LastProcessedAt); err != nil {
			return err
		}
	}
	if s.LastProcessedSequence != nil && s.LastProcessedAt == nil {
		return invalid("go-around sequence cursor requires an observation time")
	}
	if s.LastControllerCommandID != "" && !isTrimmedNonEmpty(s.LastControllerCommandID) {
		return invalid("go-around controller command identity is invalid")
	}
	if len(s.Evidence) > 0 && (s.LastProcessedAt == nil || s.Evidence[len(s.Evidence)-1].ObservedAt.After(*s.LastProcessedAt)) {
		return invalid("go-around evidence exceeds the processed observation cursor")
	}
	if len(s.Evidence) > 0 && s.Evidence[len(s.Evidence)-1].Sequence != nil && s.LastProcessedSequence != nil && *s.Evidence[len(s.Evidence)-1].Sequence > *s.LastProcessedSequence {
		return invalid("go-around evidence exceeds the processed sequence cursor")
	}
	if s.Armed {
		if s.ArmedAt == nil || !isTrimmedNonEmpty(s.ArmedCorridorID) || s.Episode == 0 || s.Episode <= s.LastEmittedEpisode {
			return invalid("armed go-around detector requires episode metadata")
		}
		if err := requireUTCTime("go-around armed at", *s.ArmedAt); err != nil {
			return err
		}
		if s.LastProcessedAt == nil || s.ArmedAt.After(*s.LastProcessedAt) {
			return invalid("go-around armed time exceeds the processed observation cursor")
		}
	} else if s.ArmedAt != nil || s.ArmedCorridorID != "" || s.ThresholdCrossed {
		return invalid("disarmed go-around detector retains arming state")
	}
	return nil
}

func (s GoAroundDetectionState) empty() bool {
	return s.PolicyVersion == "" && len(s.Evidence) == 0 && s.ArmCount == 0 && s.ClimbCount == 0 && s.TrackAwayCount == 0 && s.RunwayExitCount == 0 && !s.Armed && s.ArmedAt == nil && s.ArmedCorridorID == "" && s.Episode == 0 && s.LastEmittedEpisode == 0 && s.LastProcessedAt == nil && s.LastProcessedSequence == nil && !s.ThresholdCrossed && !s.AwaitingReset && s.LastControllerCommandID == ""
}

func (c GoAroundConfirmation) Validate() error {
	if !isTrimmedNonEmpty(c.EpisodeID) || !isTrimmedNonEmpty(c.Reason) || !c.Status.Valid() {
		return invalid("go-around confirmation identity, reason, and status are required")
	}
	if err := requireUTCTime("go-around confirmation detected at", c.DetectedAt); err != nil {
		return err
	}
	if len(c.EvidenceTimes) == 0 {
		return invalid("go-around confirmation requires detection evidence")
	}
	for index, value := range c.EvidenceTimes {
		if err := requireUTCTime("go-around confirmation evidence", value); err != nil {
			return err
		}
		if value.After(c.DetectedAt) || index > 0 && !value.After(c.EvidenceTimes[index-1]) {
			return invalid("go-around confirmation evidence must be ordered and not follow detection")
		}
	}
	resolved := c.Status != GoAroundConfirmationPending
	if resolved != (c.DecidedAt != nil && c.DecidedBy != nil && c.DecisionCommandID != nil) {
		return invalid("go-around confirmation decision metadata is inconsistent")
	}
	if c.Status == GoAroundConfirmationPending && c.ResultingRevision != nil {
		return invalid("pending go-around confirmation cannot have a resulting revision")
	}
	if resolved {
		if err := requireUTCTime("go-around confirmation decided at", *c.DecidedAt); err != nil {
			return err
		}
		if c.DecidedAt.Before(c.DetectedAt) || !isTrimmedNonEmpty(*c.DecidedBy) || !isTrimmedNonEmpty(*c.DecisionCommandID) || c.ResultingRevision == nil || *c.ResultingRevision == 0 {
			return invalid("go-around confirmation decision metadata is invalid")
		}
	}
	return nil
}

func (e GoAroundEvidence) Validate() error {
	if err := requireUTCTime("go-around evidence observed at", e.ObservedAt); err != nil {
		return err
	}
	if !finite(e.LatitudeDegrees) || !finite(e.LongitudeDegrees) || e.LatitudeDegrees < -90 || e.LatitudeDegrees > 90 || e.LongitudeDegrees < -180 || e.LongitudeDegrees > 180 {
		return invalid("go-around evidence coordinate is invalid")
	}
	if e.AltitudeFeet < -2000 || !finite(e.GroundspeedKnots) || e.GroundspeedKnots < 0 {
		return invalid("go-around evidence surveillance values are invalid")
	}
	if e.TrackTrueDegrees != nil && (!finite(*e.TrackTrueDegrees) || *e.TrackTrueDegrees < 0 || *e.TrackTrueDegrees >= 360) {
		return invalid("go-around evidence track is invalid")
	}
	return nil
}

func (r ETAReview) Validate() error {
	if !r.Status.Valid() {
		return invalid("ETA review status is invalid")
	}
	if r.Status == ReviewNone {
		if !r.CreatedAt.IsZero() || !r.DeadlineAt.IsZero() || r.ResolvedAt != nil || r.Actor != nil || r.Note != nil ||
			!r.InitialBaselineTETA.IsZero() || !r.CalculatedOperationalTETA.IsZero() || !r.SelectedTETA.IsZero() || r.ManualTETA != nil {
			return invalid("empty ETA review cannot retain review values")
		}
		return nil
	}
	for _, field := range []struct {
		label string
		value time.Time
	}{
		{label: "ETA review created at", value: r.CreatedAt},
		{label: "ETA review deadline at", value: r.DeadlineAt},
		{label: "ETA review initial baseline", value: r.InitialBaselineTETA},
		{label: "ETA review calculated operational TETA", value: r.CalculatedOperationalTETA},
		{label: "ETA review selected TETA", value: r.SelectedTETA},
	} {
		if err := requireUTCTime(field.label, field.value); err != nil {
			return err
		}
	}
	if !r.DeadlineAt.After(r.CreatedAt) {
		return invalid("ETA review deadline must follow creation")
	}
	if r.Note != nil && !isTrimmedNonEmpty(*r.Note) {
		return invalid("ETA review note must be trimmed and non-empty")
	}
	if r.Status == ReviewPending {
		if r.ResolvedAt != nil || r.Actor != nil || r.Note != nil || r.ManualTETA != nil || !r.SelectedTETA.Equal(r.CalculatedOperationalTETA) {
			return invalid("pending ETA review has resolved values")
		}
		return nil
	}
	if r.ResolvedAt == nil {
		return invalid("resolved ETA review requires resolution time")
	}
	if err := requireUTCTime("ETA review resolved at", *r.ResolvedAt); err != nil {
		return err
	}
	if r.ResolvedAt.Before(r.CreatedAt) {
		return invalid("ETA review resolution cannot predate creation")
	}

	switch r.Status {
	case ReviewAcceptedCalculatedTETA:
		if !validReviewActor(r.Actor) || r.ManualTETA != nil || !r.SelectedTETA.Equal(r.CalculatedOperationalTETA) || !r.ResolvedAt.Before(r.DeadlineAt) {
			return invalid("accepted calculated ETA review is inconsistent")
		}
	case ReviewKeptInitialFPLETA:
		if !validReviewActor(r.Actor) || r.ManualTETA != nil || !r.SelectedTETA.Equal(r.InitialBaselineTETA) || !r.ResolvedAt.Before(r.DeadlineAt) {
			return invalid("kept initial ETA review is inconsistent")
		}
	case ReviewManualETA:
		if !validReviewActor(r.Actor) || r.ManualTETA == nil || !r.SelectedTETA.Equal(*r.ManualTETA) || !r.ResolvedAt.Before(r.DeadlineAt) {
			return invalid("manual ETA review is inconsistent")
		}
		if err := requireUTCTime("ETA review manual TETA", *r.ManualTETA); err != nil {
			return err
		}
	case ReviewAutoAcceptedCalculatedTETA:
		if r.Actor != nil || r.Note != nil || r.ManualTETA != nil || !r.SelectedTETA.Equal(r.CalculatedOperationalTETA) || !r.ResolvedAt.Equal(r.DeadlineAt) {
			return invalid("auto-accepted ETA review is inconsistent")
		}
	}
	return nil
}

func validReviewActor(actor *string) bool {
	return actor != nil && isTrimmedNonEmpty(*actor)
}
func (s LifecycleState) Validate() error {
	if !s.Reason.Valid() {
		return invalid("lifecycle reason is invalid")
	}
	if err := requireUTCTime("lifecycle entered at", s.EnteredAt); err != nil {
		return err
	}
	if err := requireUTCTime("lifecycle last event at", s.LastEventAt); err != nil {
		return err
	}
	if !isTrimmedNonEmpty(s.LastEventID) || !isTrimmedNonEmpty(s.LastEventFingerprint) {
		return invalid("lifecycle last event identity is required")
	}
	return nil
}

func (s AbsenceState) Validate() error {
	if err := requireUTCTime("absence missing since", s.MissingSince); err != nil {
		return err
	}
	if s.Remaining < 0 {
		return invalid("absence remaining duration cannot be negative")
	}
	if s.RemovalDueAt == nil {
		return nil
	}
	if s.Remaining != 0 {
		return invalid("running absence timer cannot retain a paused duration")
	}
	if err := requireUTCTime("absence removal due at", *s.RemovalDueAt); err != nil {
		return err
	}
	if s.RemovalDueAt.Before(s.MissingSince) {
		return invalid("absence removal deadline cannot predate disappearance")
	}
	return nil
}

func (f AMANFlight) lifecycleReasonMatchesState() bool {
	switch f.Lifecycle.Reason {
	case LifecycleReasonInitial:
		return true
	case LifecycleReasonAirborneDetected:
		return f.State == StateAirborne
	case LifecycleReasonUnstableHorizon:
		return f.State == StateUnstable
	case LifecycleReasonStableHorizon:
		return f.State == StateStable
	case LifecycleReasonGoAroundConfirmed:
		return f.State == StateGoAround
	case LifecycleReasonLandingConfirmed:
		return f.State == StateLanded
	case LifecycleReasonSuddenAppearance:
		return f.State == StateAirborne || f.State == StateUnstable || f.State == StateStable
	case LifecycleReasonManualRemoval, LifecycleReasonDiverted, LifecycleReasonLandedTimeout, LifecycleReasonPlannedCancellation:
		return f.State == StateRemoved
	case LifecycleReasonSourceDisappearance:
		return f.State == StateRemoved
	default:
		return false
	}
}

func (f AMANFlight) validateFreeze() error {
	if f.FreezeReason == FreezeNone {
		if f.FrozenAt != nil || f.FrozenOperationalTETA != nil || f.FrozenSlot != nil {
			return invalid("unfrozen flight cannot retain freeze values")
		}
		return nil
	}
	if f.FrozenAt == nil || f.FrozenOperationalTETA == nil {
		return invalid("frozen flight requires timestamp and operational TETA")
	}
	if err := requireUTCTime("frozen at", *f.FrozenAt); err != nil {
		return err
	}
	if err := requireUTCTime("frozen operational TETA", *f.FrozenOperationalTETA); err != nil {
		return err
	}
	if f.FreezeReason == FreezeSuperstable {
		if f.Slot == nil || f.FrozenSlot == nil {
			return invalid("Superstable freeze requires a captured slot")
		}
		if err := f.FrozenSlot.validate(); err != nil {
			return err
		}
	}
	if f.FreezeReason == FreezeTMA && f.FrozenSlot != nil {
		if err := f.FrozenSlot.validate(); err != nil {
			return err
		}
	}
	return nil
}

func (s RawTETASample) Validate() error {
	if !s.ObservedAt.IsZero() {
		if err := requireUTCTime("raw TETA sample observed at", s.ObservedAt); err != nil {
			return err
		}
		if s.ObservedAt.After(s.GeneratedAt) {
			return invalid("raw TETA sample observation is in the future")
		}
	}
	if err := requireUTCTime("raw TETA sample", s.TETA); err != nil {
		return err
	}
	return requireUTCTime("raw TETA sample generated at", s.GeneratedAt)
}

func (s PredictionFilterState) Validate() error {
	if err := requireUTCTime("prediction filter observed at", s.LastObservedAt); err != nil {
		return err
	}
	if s.Unreliable && s.Pending == nil {
		return invalid("unreliable prediction requires a pending candidate")
	}
	if s.Pending == nil {
		return nil
	}
	p := s.Pending
	if p.Samples == 0 || p.FirstObservedAt.After(s.LastObservedAt) {
		return invalid("prediction filter candidate has invalid observation evidence")
	}
	for _, at := range []time.Time{p.TETA, p.FirstObservedAt, p.Since} {
		if err := requireUTCTime("prediction filter candidate", at); err != nil {
			return err
		}
	}
	if p.FeederETA != nil {
		return requireUTCTime("prediction filter feeder ETA", *p.FeederETA)
	}
	return nil
}

func (s Slot) validate() error {
	if err := requireUTCTime("slot time", s.Time); err != nil {
		return err
	}
	if strings.TrimSpace(string(s.RunwayGroupID)) == "" || s.Sequence < 1 || strings.TrimSpace(s.Reason) == "" {
		return invalid("slot is incomplete")
	}
	return nil
}

func (o QueueOffer) validate() error {
	if strings.TrimSpace(o.Callsign) == "" || strings.TrimSpace(string(o.RunwayGroupID)) == "" || o.QueuePosition < 1 || o.AirportRevision == 0 || !o.Reason.Valid() {
		return invalid("queue offer is incomplete")
	}
	if err := o.CandidateSlot.validate(); err != nil {
		return err
	}
	if o.CandidateSlot.RunwayGroupID != o.RunwayGroupID || o.CandidateSlot.Revision != o.AirportRevision {
		return invalid("queue offer candidate revision or runway group does not match")
	}
	if err := requireUTCTime("queue offer expiry", o.ExpiresAt); err != nil {
		return err
	}
	if o.ExpiresAt.After(o.CandidateSlot.Time) {
		return invalid("queue offer cannot outlive its candidate slot")
	}
	return nil
}

func (s AirportState) Validate() error {
	if s.ReleaseBuffer != nil {
		if err := s.ReleaseBuffer.Validate(); err != nil {
			return err
		}
	}
	if strings.TrimSpace(s.Airport) == "" || strings.TrimSpace(s.PolicyVersion) == "" || !s.Mode.Valid() {
		return invalid("airport state is incomplete")
	}
	if err := requireUTCTime("generated at", s.GeneratedAt); err != nil {
		return err
	}
	callsigns := make(map[string]struct{}, len(s.Flights))
	for _, flight := range s.Flights {
		if err := flight.Validate(); err != nil {
			return err
		}
		if _, exists := callsigns[flight.Callsign]; exists {
			return invalid("airport state contains duplicate callsign")
		}
		callsigns[flight.Callsign] = struct{}{}
		if flight.Slot != nil && flight.Slot.Revision != s.Revision {
			return invalid("slot revision must match airport state revision")
		}
		for _, offer := range flight.QueueOffers {
			if offer.AirportRevision != s.Revision || offer.CandidateSlot.Revision != s.Revision {
				return invalid("queue offer revision must match airport state revision")
			}
			if !offer.ExpiresAt.After(s.GeneratedAt) {
				return invalid("queue offer must be unexpired when its airport revision is generated")
			}
		}
	}
	groupIDs := make(map[RunwayGroupID]struct{}, len(s.RunwayGroups))
	type gapOwner struct {
		group RunwayGroupID
		gap   RunwayGap
	}
	gapIDs := make(map[RunwayGapID]gapOwner)
	closureIDs := make(map[RunwayClosureID]struct{})
	reservationIDs := make(map[RunwayCapacityReservationID]struct{})
	selectedGroups := 0
	var selectedGroup RunwayGroupID
	for _, group := range s.RunwayGroups {
		if strings.TrimSpace(string(group.ID)) == "" {
			return invalid("runway group ID is required")
		}
		if _, exists := groupIDs[group.ID]; exists {
			return invalid("airport state contains duplicate runway group")
		}
		groupIDs[group.ID] = struct{}{}
		if group.Selected {
			selectedGroups++
			selectedGroup = group.ID
			if selectedGroups > 1 {
				return invalid("airport state cannot select more than one runway group")
			}
		}
		for index, selection := range group.SelectionSchedule {
			if err := requireUTCTime("runway group selection effective at", selection.EffectiveAt); err != nil {
				return err
			}
			if index > 0 && !selection.EffectiveAt.After(group.SelectionSchedule[index-1].EffectiveAt) {
				return invalid("runway group selection schedule must be strictly ordered")
			}
			if selection.Source != "" && selection.Source != RunwayGroupSelectionSourceFMPCommand {
				return invalid("runway group selection source is invalid")
			}
		}
		if group.SelectionConflict != nil && strings.TrimSpace(*group.SelectionConflict) == "" {
			return invalid("runway group selection conflict cannot be empty")
		}
		if group.RateEffectiveAt != nil {
			if group.ActiveRatePerHour == 0 {
				return invalid("runway group active rate must be greater than zero")
			}
			if err := requireUTCTime("runway group rate effective at", *group.RateEffectiveAt); err != nil {
				return err
			}
		}
		for index, rate := range group.RateSchedule {
			if rate.ArrivalsPerHour == 0 {
				return invalid("runway group scheduled rate must be greater than zero")
			}
			if err := requireUTCTime("runway group scheduled rate effective at", rate.EffectiveAt); err != nil {
				return err
			}
			for _, retained := range rate.RetainedSpacing {
				if retained.ArrivalsPerHour <= rate.ArrivalsPerHour || retained.TrailingAt.Before(rate.EffectiveAt) ||
					retained.Leader == "" || retained.Follower == "" || retained.Leader == retained.Follower || !retained.TrailingAt.After(retained.LeadingAt) {
					return invalid("retained spacing requires an ordered pair and a higher prior rate")
				}
				if err := requireUTCTime("retained leading slot", retained.LeadingAt); err != nil {
					return err
				}
				if err := requireUTCTime("retained trailing slot", retained.TrailingAt); err != nil {
					return err
				}
			}
			if index > 0 && !rate.EffectiveAt.After(group.RateSchedule[index-1].EffectiveAt) {
				return invalid("runway group rate schedule must be strictly ordered")
			}
		}
		if spacing := group.SameSTARSpacing; spacing != nil && spacing.Enabled && (spacing.ActivationRatePerHour == 0 || spacing.MinimumEmptySlots == 0) {
			return invalid("runway group same-STAR spacing is invalid")
		}
		for index, warning := range group.SequenceWarnings {
			knownCode := warning.Code == "protected_spacing_conflict" || warning.Code == ExposedTMASpacingWarningCode ||
				warning.Code == "protected_same_star_spacing" && isTrimmedNonEmpty(warning.STARFamily)
			if !knownCode || !isTrimmedNonEmpty(warning.Callsign) ||
				!isTrimmedNonEmpty(warning.RelatedCallsign) || warning.Callsign == warning.RelatedCallsign {
				return invalid("runway group sequence warning is invalid")
			}
			if index > 0 && !runwayGroupWarningLess(group.SequenceWarnings[index-1], warning) {
				return invalid("runway group sequence warnings must be unique and strictly ordered")
			}
		}
		for index, gap := range group.Gaps {
			if err := gap.Validate(); err != nil {
				return err
			}
			if _, exists := gapIDs[gap.ID]; exists {
				return invalid("airport state contains duplicate runway gap ID")
			}
			gapIDs[gap.ID] = gapOwner{group: group.ID, gap: gap}
			if index > 0 && !runwayGapLess(group.Gaps[index-1], gap) {
				return invalid("runway group gaps must be unique and strictly ordered")
			}
			if index > 0 && !group.Gaps[index-1].End.Before(gap.Start) {
				return invalid("runway group gaps must not overlap or touch")
			}
		}
		for index, closure := range group.Closures {
			if err := closure.Validate(); err != nil {
				return err
			}
			if _, exists := closureIDs[closure.ID]; exists {
				return invalid("airport state contains duplicate runway closure ID")
			}
			closureIDs[closure.ID] = struct{}{}
			if index > 0 && !runwayClosureLess(group.Closures[index-1], closure) {
				return invalid("runway group closures must be unique and strictly ordered")
			}
		}
		for index, reservation := range group.CapacityReservations {
			if err := reservation.Validate(); err != nil {
				return err
			}
			if _, exists := reservationIDs[reservation.ID]; exists {
				return invalid("airport state contains duplicate capacity reservation ID")
			}
			reservationIDs[reservation.ID] = struct{}{}
			if index > 0 && !runwayCapacityReservationLess(group.CapacityReservations[index-1], reservation) {
				return invalid("runway group capacity reservations must be unique and strictly ordered")
			}
		}
	}
	for _, flight := range s.Flights {
		if exception := flight.RunwayGapException; exception != nil {
			owner, exists := gapIDs[exception.GapID]
			if !exists || owner.group != exception.RunwayGroupID || exception.Opportunity.Before(owner.gap.Start) || !exception.Opportunity.Before(owner.gap.End) {
				return invalid("runway gap exception does not match an active gap")
			}
		}
	}
	if s.ActiveRunwayGroups != nil {
		if len(s.ActiveRunwayGroups) == 0 {
			return invalid("airport state active runway groups cannot be empty")
		}
		active := make(map[RunwayGroupID]struct{}, len(s.ActiveRunwayGroups))
		for _, id := range s.ActiveRunwayGroups {
			if strings.TrimSpace(string(id)) == "" {
				return invalid("airport state active runway group ID is required")
			}
			if _, exists := groupIDs[id]; !exists {
				return invalid("airport state active runway group is not configured")
			}
			if _, exists := active[id]; exists {
				return invalid("airport state contains duplicate active runway group")
			}
			active[id] = struct{}{}
		}
		if selectedGroups != 1 {
			return invalid("airport state with active runway groups requires one legacy selected runway group")
		}
		if _, exists := active[selectedGroup]; !exists {
			return invalid("legacy selected runway group must be active")
		}
	}
	return nil
}

func runwayGroupWarningLess(left, right RunwayGroupSequenceWarning) bool {
	if left.Callsign != right.Callsign {
		return left.Callsign < right.Callsign
	}
	if left.RelatedCallsign != right.RelatedCallsign {
		return left.RelatedCallsign < right.RelatedCallsign
	}
	return left.STARFamily < right.STARFamily
}

func requireUTCTime(name string, value time.Time) error {
	if value.IsZero() {
		return invalid(name + " is required")
	}
	if value.Location() != time.UTC {
		return invalid(name + " must be UTC")
	}
	return nil
}

func invalid(message string) error {
	return &DomainError{Class: ErrorInvalidArgument, Message: message}
}

func isTrimmedNonEmpty(value string) bool {
	return value != "" && strings.TrimSpace(value) == value
}

func finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func finiteRouteRecovery(r *RouteRecovery) bool {
	return finite(r.AlongTrackNM) && r.AlongTrackNM >= 0 && finite(r.LatitudeDegrees) && finite(r.LongitudeDegrees) && math.Abs(r.LatitudeDegrees) <= 90 && math.Abs(r.LongitudeDegrees) <= 180
}
