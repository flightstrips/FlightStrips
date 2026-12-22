// Package sequence generates deterministic, uncommitted AMAN runway-group
// slot candidates. Persistence, revision allocation, and command policy live
// outside this package.
package sequence

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/navdata"
)

// WakeCategory is an airport-policy category used for directional spacing.
// Values are normalized to upper case. Categories absent from a runway-group
// policy are sequenced with that policy's conservative unknown separation.
type WakeCategory string

const WakeUnknown WakeCategory = "UNKNOWN"

// RatePoint changes a runway group's slot interval at EffectiveAt. Each point
// starts a new grid at its exact effective instant.
type RatePoint = aman.RunwayGroupRatePoint

// Gap is an accepted absolute [Start, End) runway-capacity interval. It carries
// neither an arrival rate nor a slot count, so later rate changes cannot resize it.
type Gap struct {
	Start time.Time
	End   time.Time
}

// SeparationRule is the minimum directional spacing from a leading category
// to a trailing category. A policy must provide the complete matrix for every
// category named by its rules.
type SeparationRule struct {
	Leading  WakeCategory
	Trailing WakeCategory
	Minimum  time.Duration
}

// Policy contains all runway-group-local inputs needed by the pure engine.
type Policy struct {
	RunwayGroupID aman.RunwayGroupID
	// ContinuousSpacing applies the arrival rate as minimum time between
	// landings. Wake spacing must not be rounded to an additional rate step.
	// The nominal rate grid remains available for explicit grid commands.
	ContinuousSpacing bool
	// AllowCrossFeederOvertake lets independent holds use capacity that earlier
	// holding traffic cannot use, and lets arrivals fill gaps behind the holds.
	AllowCrossFeederOvertake bool
	Rates                    []RatePoint
	Gaps                     []Gap
	Closures                 []aman.RunwayClosure
	EarlyTolerance           time.Duration
	SeparationRules          []SeparationRule
	UnknownSeparation        time.Duration
	SameSTARSpacing          SameSTARSpacing
	retainRankedReleases     bool
	BalanceHoldsAt           time.Time `json:"-"`
}

// SameSTARSpacing applies an additional grid gap between flights using the
// same canonical STAR entry family when predicted demand reaches the configured
// threshold or that family has confirmed active holding.
type SameSTARSpacing struct {
	Enabled               bool
	ActivationRatePerHour uint32
	MinimumEmptySlots     uint32
}

// STARFamilyPolicy contains terminal-entry-family policy independently from
// the runway group eventually selected by a flight. STARFamilyPolicies on Input
// must be ordered by STARFamily so pure-policy snapshots and replay payloads
// remain deterministic. Terminal conversion supplies that canonical order.
type STARFamilyPolicy struct {
	STARFamily            string
	SameSTARSpacing       SameSTARSpacing
	HoldingSequencePolicy navdata.HoldingSequencePolicy
}

// Flight is the narrow sequencing view of an AMAN flight. CapturedSlot is a
// protected slot reference supplied by freeze/manual policy; CurrentSlot also
// retains committed same-STAR order when physical progress is incomparable.
type Flight struct {
	// Operations is diagnostic provenance within a single calculation only.
	Operations    []string
	Callsign      aman.Callsign
	RunwayGroupID aman.RunwayGroupID
	State         aman.FlightState
	// DemandArrivalAt is prediction timing captured before allocation, never a slot.
	// Nil excludes the flight from demand counts.
	DemandArrivalAt     *time.Time
	OperationalTETA     time.Time
	InitialBaselineTETA *time.Time
	// PromotionNotBefore is a physical lower bound for opportunistic earlier
	// slots. Normal candidate generation continues to use OperationalTETA.
	PromotionNotBefore *time.Time
	// UsePhysicalTimeForGaps permits a current physical prediction to supersede
	// delay in the operational ETA when filling an open interval.
	UsePhysicalTimeForGaps bool
	WakeCategory           WakeCategory
	STARFamily             string
	// SelectedSTARFamily is the explicit terminal-path family identity used
	// for holding-sequence policy. It deliberately remains separate from
	// STARFamily, which may contain a legacy compatibility identity for
	// same-STAR spacing during migration.
	SelectedSTARFamily    string
	STARProgress          *STARProgress
	ManualOrder           *int
	ManualPosition        *aman.ManualSequencePosition
	FreezeReason          aman.FreezeReason
	FrozenAt              *time.Time
	FrozenOperationalTETA *time.Time
	CapturedSlot          *aman.Slot
	CurrentSlot           *aman.Slot
	// Candidate validation can use tentative slots while retaining the
	// original reservation, including an explicit absence of one.
	priorCommittedSlot    *aman.Slot
	usePriorCommittedSlot bool
	reorderTarget         time.Time
	// Server-authorized automatic recapture during an FMP move or swap.
	AllowSuperstableRespace bool `json:"-"`
	TMAContainment          aman.TMAContainment
	ExitedTMA               bool
	PreserveTMASlot         bool
	respaceCommitted        bool
	respaceHoldingTarget    bool
	// ReportedTMASpacingLeader keeps an exposed pair visible on later revisions.
	ReportedTMASpacingLeader aman.Callsign `json:",omitempty"`
	HoldingStackID           string
	HoldingAltitudeFeet      *int
	// HoldingQueueTime is the first observed or predicted entry into the
	// selected hold. HoldingQueueID also covers flights still approaching it.
	// HoldingTransit is the current physical time from that hold to landing.
	HoldingQueueID   string
	HoldingQueueTime *time.Time
	HoldingTransit   time.Duration
	// ActiveHoldingSince reserves runway priority for traffic already holding,
	// even when later arrivals use another holding fix on the same runway.
	ActiveHoldingSince *time.Time
	ArrivalQueueTime   *time.Time
	// HoldingSlotProtected retains a controller's holding reservation even
	// when a position update temporarily loses the confirmed stack footprint.
	HoldingSlotProtected bool
	// HoldingPriorityExchange permits fresh automatic reservations to exchange
	// slots in order of confirmed holding, cleared inbound, then ordinary traffic.
	// Operational preparation excludes unavailable timing and approach commitments.
	HoldingPriorityExchange bool
	// RepairHoldingOrder releases the old landing order for an automatic
	// reservation that must move to satisfy the holding release order.
	RepairHoldingOrder bool
	// SlotNotBefore is an operational lower bound on landing time.
	SlotNotBefore *time.Time
	// ProtectCurrentSlot is an operational policy constraint used for stable
	// flights. It does not create a persisted freeze.
	ProtectCurrentSlot bool
	ReleaseRank        *int
	HoldingStackRank   *int
	HoldingReleaseAt   *time.Time
	RebuildTMA         bool
	HoldingStartedAt   *time.Time
}

// STARProgress carries physical order evidence at a common terminal fix.
// It is independent of the committed slot and operational landing estimate.
type STARProgress struct {
	Fix            string
	ETA            *time.Time
	Passed         bool
	DistanceToGoNM float64
	RemainingFixes []string
	TerminalDigest string
}

// Input is a complete, point-in-time pure sequence calculation.
type Input struct {
	Revision           aman.SequenceRevision
	Policies           []Policy
	STARFamilyPolicies []STARFamilyPolicy
	Flights            []Flight
}

// CandidateReason explains how a candidate slot was selected.
type CandidateReason string

const (
	ReasonRateWTC             CandidateReason = "rate_wtc"
	ReasonFreezeSuperstable   CandidateReason = "freeze_superstable"
	ReasonFreezeTMA           CandidateReason = "freeze_tma"
	ReasonRebuildTMA          CandidateReason = "rebuild_tma"
	ReasonFreezeManual        CandidateReason = "freeze_manual"
	ReasonStable              CandidateReason = "stable"
	ReasonQueuePromotion      CandidateReason = "queue_promotion"
	ReasonHoldingStackReorder CandidateReason = "holding_stack_resequence"
	ReasonGoAround            CandidateReason = "go_around"
	ReasonGoAroundCascade     CandidateReason = "go_around_cascade"
)

// CandidateEntry is an uncommitted slot candidate. It deliberately contains
// no sequence revision; the transaction coordinator owns revision allocation.
type CandidateEntry struct {
	Callsign        aman.Callsign
	RunwayGroupID   aman.RunwayGroupID
	Sequence        int
	Time            time.Time
	OperationalTETA time.Time
	WakeCategory    WakeCategory
	FreezeReason    aman.FreezeReason
	Protected       bool
	Reason          CandidateReason
}

// SlotMovement describes a candidate difference from the supplied current
// slot. Nil From values mean this is a new assignment.
type SlotMovement struct {
	Callsign      aman.Callsign
	RunwayGroupID aman.RunwayGroupID
	FromTime      *time.Time
	FromSequence  *int
	ToTime        time.Time
	ToSequence    int
}

// WarningSeverity distinguishes degraded but usable output from a policy
// conflict that a caller must not commit without explicit policy resolution.
type WarningSeverity string

const (
	SeverityDegraded WarningSeverity = "degraded"
	SeverityConflict WarningSeverity = "conflict"
)

// WarningCode is stable, machine-readable sequence output.
type WarningCode string

const (
	WarningUnknownWakeCategory  WarningCode = "unknown_wake_category"
	WarningProtectedSlotMissing WarningCode = "protected_slot_missing"
	WarningProtectedSlotInvalid WarningCode = "protected_slot_invalid"
	WarningProtectedSpacing     WarningCode = "protected_spacing_conflict"
	WarningProtectedSameSTAR    WarningCode = "protected_same_star_spacing"
	WarningExposedTMASpacing    WarningCode = aman.ExposedTMASpacingWarningCode
	WarningUnknownSTARFamily    WarningCode = "unknown_star_family"
)

// Warning reports degraded input or an unsatisfied protected constraint.
type Warning struct {
	Severity        WarningSeverity
	Code            WarningCode
	RunwayGroupID   aman.RunwayGroupID
	Callsign        aman.Callsign
	RelatedCallsign *aman.Callsign
	STARFamily      string
	Spacing         *SpacingConflictDetails `json:",omitempty"`
}

// Result is ordered canonically by runway group, slot, and callsign. It uses
// slices rather than maps so equivalent inputs marshal to byte-identical JSON.
type Result struct {
	Operations []Operation
	Entries    []CandidateEntry
	Movements  []SlotMovement
	Warnings   []Warning

	DistantHoldingRepairs []aman.Callsign `json:"-"`
	retainedSpacing       RetainedSpacing
}

// HasConflicts reports whether the result contains a blocking policy conflict.
func (r Result) HasConflicts() bool {
	return !RetainedSpacing{}.Allows(r)
}

// CanCommit includes any retained spacing explicitly validated for the
// proposal. Warnings remain available for diagnostics and repair.
func (r Result) CanCommit() bool {
	return r.retainedSpacing.Allows(r)
}

type preparedPolicy struct {
	Policy
	reorderFiller         aman.Callsign
	firstVacancy          int
	rates                 []RatePoint
	spacing               map[categoryPair]time.Duration
	categories            map[WakeCategory]struct{}
	fallback              time.Duration
	starFamilies          preparedSTARFamilyPolicies
	demandTimes           []time.Time
	activeHoldingFamilies map[string]bool
}

type categoryPair struct{ leading, trailing WakeCategory }

type spacingRequirements struct {
	base, wake, sameSTAR time.Duration
}

func (r spacingRequirements) minimum() time.Duration {
	return max(r.base, r.wake, r.sameSTAR)
}

// preparedSTARFamilyPolicies distinguishes an omitted policy collection from
// an explicit collection that does not contain a flight's family. Omission
// retains compatibility with runway-group policy during configuration
// migration; an explicit collection is authoritative, including disabled or
// absent family entries.
type preparedSTARFamilyPolicies struct {
	byFamily      map[string]preparedSTARFamilyPolicy
	authoritative bool
}

type preparedSTARFamilyPolicy struct {
	sameSTARSpacing       SameSTARSpacing
	holdingSequencePolicy navdata.HoldingSequencePolicy
}

func (p preparedSTARFamilyPolicies) spacingFor(family string, fallback SameSTARSpacing) (SameSTARSpacing, bool) {
	if !p.authoritative {
		return fallback, true
	}
	policy, configured := p.byFamily[family]
	return policy.sameSTARSpacing, configured
}

// holdingSequencePolicyFor resolves only an explicit STAR-family identity.
// An absent identity or family entry is disabled so legacy/replayed flights
// cannot acquire holding priority from a runway, feeder fix, or holding name.
func (p preparedSTARFamilyPolicies) holdingSequencePolicyFor(selectedSTARFamily string) navdata.HoldingSequencePolicy {
	if selectedSTARFamily == "" {
		return navdata.HoldingSequenceDisabled
	}
	policy, configured := p.byFamily[selectedSTARFamily]
	if !configured {
		return navdata.HoldingSequenceDisabled
	}
	return policy.holdingSequencePolicy
}

type preparedFlight struct {
	Flight
	manualInsertion       bool
	category              WakeCategory
	known                 bool
	stableOrder           *int
	positionPredecessors  map[aman.Callsign]bool
	orderPredecessors     map[aman.Callsign]bool
	holdingSequencePolicy navdata.HoldingSequencePolicy
}

type allocatedEntry struct {
	flight preparedFlight
	time   time.Time
	reason CandidateReason
}

// Generate calculates a candidate sequence without mutating input or
// allocating a committed revision.
func Generate(input Input) (Result, error) {
	return generate(input, nil)
}

func IsGridOpportunity(input Input, groupID aman.RunwayGroupID, at time.Time) (bool, error) {
	policies, err := preparePolicies(input.Policies)
	if err != nil {
		return false, err
	}
	policy, exists := policies[groupID]
	if !exists {
		return false, nil
	}
	candidate, ok := nextRateGridAtOrAfter(policy, at)
	return ok && candidate.Equal(at), nil
}

func generate(input Input, promotions map[aman.Callsign]aman.Slot) (Result, error) {
	policies, flights, err := prepareInput(input)
	if err != nil {
		return Result{}, err
	}

	result := Result{Entries: []CandidateEntry{}, Movements: []SlotMovement{}, Warnings: []Warning{}}
	groupIDs := make([]aman.RunwayGroupID, 0, len(policies))
	for groupID := range policies {
		groupIDs = append(groupIDs, groupID)
	}
	sort.Slice(groupIDs, func(i, j int) bool { return groupIDs[i] < groupIDs[j] })

	for _, groupID := range groupIDs {
		groupFlights := slices.Clone(flights[groupID])
		entries, warnings, err := generateGroup(policies[groupID], groupFlights, promotions)
		if err != nil {
			return Result{}, err
		}
		result.Warnings = append(result.Warnings, warnings...)
		for index, entry := range entries {
			sequence := index + 1
			candidate := CandidateEntry{
				Callsign: entry.flight.Callsign, RunwayGroupID: groupID, Sequence: sequence,
				Time: entry.time, OperationalTETA: entry.flight.OperationalTETA,
				WakeCategory: entry.flight.category, FreezeReason: entry.flight.FreezeReason,
				Protected: entry.flight.FreezeReason != aman.FreezeNone || entry.flight.ProtectCurrentSlot, Reason: entry.reason,
			}
			if f := entry.flight; f.RepairHoldingOrder && f.SlotNotBefore != nil {
				if slot := f.committedReservation(); slot != nil && entry.time.After(slot.Time) &&
					entry.time.After(policies[groupID].holdingRepairLimit(entries[:index], f)) {
					result.DistantHoldingRepairs = append(result.DistantHoldingRepairs, f.Callsign)
				}
			}
			result.Entries = append(result.Entries, candidate)
			for _, kind := range entry.flight.Operations {
				result.Operations = append(result.Operations, Operation{Callsign: entry.flight.Callsign, Kind: kind})
			}
			if movement := movementFor(entry.flight, candidate); movement != nil {
				result.Movements = append(result.Movements, *movement)
			}
		}
	}

	sortWarnings(result.Warnings)
	return result, nil
}

func prepareSTARFamilyPolicies(input []STARFamilyPolicy) (preparedSTARFamilyPolicies, error) {
	result := preparedSTARFamilyPolicies{byFamily: make(map[string]preparedSTARFamilyPolicy, len(input)), authoritative: len(input) > 0}
	seen := make(map[string]struct{}, len(input))
	previous := ""
	for _, policy := range input {
		family := strings.TrimSpace(policy.STARFamily)
		if family == "" {
			return preparedSTARFamilyPolicies{}, fmt.Errorf("STAR-family policy identity is required")
		}
		if family != policy.STARFamily {
			return preparedSTARFamilyPolicies{}, fmt.Errorf("STAR-family policy %q is not canonical", policy.STARFamily)
		}
		if _, duplicate := seen[family]; duplicate {
			return preparedSTARFamilyPolicies{}, fmt.Errorf("duplicate STAR-family policy %q", family)
		}
		if previous != "" && family < previous {
			return preparedSTARFamilyPolicies{}, fmt.Errorf("STAR-family policies must be ordered canonically")
		}
		seen[family] = struct{}{}
		previous = family

		spacing := policy.SameSTARSpacing
		if spacing.Enabled && (spacing.ActivationRatePerHour == 0 || spacing.MinimumEmptySlots == 0) {
			return preparedSTARFamilyPolicies{}, fmt.Errorf("STAR-family policy %q has invalid same-STAR spacing", family)
		}
		holdingSequencePolicy := policy.HoldingSequencePolicy.Effective()
		if !holdingSequencePolicy.Valid() {
			return preparedSTARFamilyPolicies{}, fmt.Errorf("STAR-family policy %q has invalid holding-sequence policy", family)
		}
		result.byFamily[family] = preparedSTARFamilyPolicy{
			sameSTARSpacing:       spacing,
			holdingSequencePolicy: holdingSequencePolicy,
		}
	}
	return result, nil
}

func preparePolicies(input []Policy) (map[aman.RunwayGroupID]preparedPolicy, error) {
	return preparePoliciesWithSTARFamilies(input, preparedSTARFamilyPolicies{})
}

func preparePoliciesWithSTARFamilies(input []Policy, starFamilies preparedSTARFamilyPolicies) (map[aman.RunwayGroupID]preparedPolicy, error) {
	if len(input) == 0 {
		return nil, fmt.Errorf("sequence requires at least one runway-group policy")
	}
	result := make(map[aman.RunwayGroupID]preparedPolicy, len(input))
	for _, raw := range input {
		if strings.TrimSpace(string(raw.RunwayGroupID)) == "" {
			return nil, fmt.Errorf("runway-group policy ID is required")
		}
		if _, duplicate := result[raw.RunwayGroupID]; duplicate {
			return nil, fmt.Errorf("duplicate runway-group policy %q", raw.RunwayGroupID)
		}
		if raw.EarlyTolerance < 0 {
			return nil, fmt.Errorf("runway group %q has negative early tolerance", raw.RunwayGroupID)
		}
		if raw.UnknownSeparation <= 0 {
			return nil, fmt.Errorf("runway group %q requires positive unknown-category separation", raw.RunwayGroupID)
		}
		if raw.SameSTARSpacing.Enabled && (raw.SameSTARSpacing.ActivationRatePerHour == 0 || raw.SameSTARSpacing.MinimumEmptySlots == 0) {
			return nil, fmt.Errorf("runway group %q has invalid same-STAR spacing", raw.RunwayGroupID)
		}

		prepared := preparedPolicy{
			Policy: raw, rates: slices.Clone(raw.Rates), spacing: map[categoryPair]time.Duration{},
			categories: map[WakeCategory]struct{}{}, fallback: raw.UnknownSeparation,
			starFamilies: starFamilies,
		}
		prepared.Gaps = slices.Clone(raw.Gaps)
		prepared.Closures = slices.Clone(raw.Closures)
		if len(prepared.rates) == 0 {
			return nil, fmt.Errorf("runway group %q requires at least one rate", raw.RunwayGroupID)
		}
		sort.Slice(prepared.rates, func(i, j int) bool { return prepared.rates[i].EffectiveAt.Before(prepared.rates[j].EffectiveAt) })
		for index, rate := range prepared.rates {
			if !validUTC(rate.EffectiveAt) || rate.ArrivalsPerHour == 0 {
				return nil, fmt.Errorf("runway group %q has invalid rate point", raw.RunwayGroupID)
			}
			if index > 0 && rate.EffectiveAt.Equal(prepared.rates[index-1].EffectiveAt) {
				return nil, fmt.Errorf("runway group %q has duplicate rate effective time", raw.RunwayGroupID)
			}
		}
		sort.Slice(prepared.Gaps, func(i, j int) bool {
			if !prepared.Gaps[i].Start.Equal(prepared.Gaps[j].Start) {
				return prepared.Gaps[i].Start.Before(prepared.Gaps[j].Start)
			}
			return prepared.Gaps[i].End.Before(prepared.Gaps[j].End)
		})
		for index, gap := range prepared.Gaps {
			if !validUTC(gap.Start) || !validUTC(gap.End) || !gap.Start.Before(gap.End) {
				return nil, fmt.Errorf("runway group %q has invalid absolute gap", raw.RunwayGroupID)
			}
			if index > 0 && !prepared.Gaps[index-1].End.Before(gap.Start) {
				return nil, fmt.Errorf("runway group %q has overlapping or touching gaps", raw.RunwayGroupID)
			}
		}
		sort.Slice(prepared.Closures, func(i, j int) bool { return prepared.Closures[i].Start.Before(prepared.Closures[j].Start) })
		for _, closure := range prepared.Closures {
			if !validUTC(closure.Start) || (closure.End != nil && (!validUTC(*closure.End) || !closure.Start.Before(*closure.End))) {
				return nil, fmt.Errorf("runway group %q has invalid closure", raw.RunwayGroupID)
			}
		}

		if len(raw.SeparationRules) == 0 {
			return nil, fmt.Errorf("runway group %q requires WTC separation rules", raw.RunwayGroupID)
		}
		for _, rule := range raw.SeparationRules {
			leading, trailing := normalizeCategory(rule.Leading), normalizeCategory(rule.Trailing)
			if leading == WakeUnknown || trailing == WakeUnknown || rule.Minimum < 0 {
				return nil, fmt.Errorf("runway group %q has invalid WTC separation rule", raw.RunwayGroupID)
			}
			pair := categoryPair{leading, trailing}
			if _, duplicate := prepared.spacing[pair]; duplicate {
				return nil, fmt.Errorf("runway group %q has duplicate WTC separation rule", raw.RunwayGroupID)
			}
			prepared.spacing[pair] = rule.Minimum
			prepared.categories[leading] = struct{}{}
			prepared.categories[trailing] = struct{}{}
			if rule.Minimum > prepared.fallback {
				prepared.fallback = rule.Minimum
			}
		}
		for leading := range prepared.categories {
			for trailing := range prepared.categories {
				if _, ok := prepared.spacing[categoryPair{leading, trailing}]; !ok {
					return nil, fmt.Errorf("runway group %q has incomplete WTC separation matrix", raw.RunwayGroupID)
				}
			}
		}
		result[raw.RunwayGroupID] = prepared
	}
	return result, nil
}

func prepareFlights(input []Flight, policies map[aman.RunwayGroupID]preparedPolicy) (map[aman.RunwayGroupID][]preparedFlight, error) {
	result := make(map[aman.RunwayGroupID][]preparedFlight, len(policies))
	seen := make(map[aman.Callsign]struct{}, len(input))
	for _, raw := range input {
		if strings.TrimSpace(string(raw.Callsign)) == "" {
			return nil, fmt.Errorf("sequence callsign is required")
		}
		if _, duplicate := seen[raw.Callsign]; duplicate {
			return nil, fmt.Errorf("duplicate sequence flight %q", raw.Callsign)
		}
		seen[raw.Callsign] = struct{}{}
		policy, ok := policies[raw.RunwayGroupID]
		if !ok {
			return nil, fmt.Errorf("flight %q references unknown runway group %q", raw.Callsign, raw.RunwayGroupID)
		}
		if !raw.State.Valid() || !raw.FreezeReason.Valid() || !validUTC(raw.OperationalTETA) {
			return nil, fmt.Errorf("flight %q has invalid sequencing state", raw.Callsign)
		}
		if raw.DemandArrivalAt != nil && !validUTC(*raw.DemandArrivalAt) {
			return nil, fmt.Errorf("flight %q has invalid demand arrival time", raw.Callsign)
		}
		if raw.InitialBaselineTETA != nil && !validUTC(*raw.InitialBaselineTETA) {
			return nil, fmt.Errorf("flight %q has invalid initial baseline TETA", raw.Callsign)
		}
		if raw.PromotionNotBefore != nil && !validUTC(*raw.PromotionNotBefore) {
			return nil, fmt.Errorf("flight %q has invalid promotion lower bound", raw.Callsign)
		}
		if raw.ManualOrder != nil && *raw.ManualOrder < 1 {
			return nil, fmt.Errorf("flight %q has invalid manual order", raw.Callsign)
		}
		if raw.CurrentSlot != nil {
			if !validUTC(raw.CurrentSlot.Time) || raw.CurrentSlot.Sequence < 1 || raw.CurrentSlot.RunwayGroupID != raw.RunwayGroupID {
				return nil, fmt.Errorf("flight %q has invalid current slot", raw.Callsign)
			}
		}
		// A confirmed stack remains valid when the current CFL is unavailable.
		// The comparator treats nil as non-comparable and preserves normal order.
		if raw.HoldingStartedAt != nil && !validUTC(*raw.HoldingStartedAt) || raw.ReleaseRank != nil && *raw.ReleaseRank < 1 {
			return nil, fmt.Errorf("flight %q has invalid rebuilt holding evidence", raw.Callsign)
		}
		if raw.HoldingStackRank != nil && (*raw.HoldingStackRank < 1 || raw.HoldingStackID == "") {
			return nil, fmt.Errorf("invalid holding stack rank for flight %q", raw.Callsign)
		}
		if raw.HoldingReleaseAt != nil && !validUTC(*raw.HoldingReleaseAt) {
			return nil, fmt.Errorf("invalid holding release time for flight %q", raw.Callsign)
		}
		if raw.HoldingAltitudeFeet != nil && *raw.HoldingAltitudeFeet < 0 {
			return nil, fmt.Errorf("flight %q has invalid holding stack altitude", raw.Callsign)
		}
		if raw.HoldingQueueTime != nil && (!validUTC(*raw.HoldingQueueTime) || raw.HoldingQueueID == "" || raw.HoldingTransit < 0) {
			return nil, fmt.Errorf("flight %q has invalid holding queue evidence", raw.Callsign)
		}
		if raw.ActiveHoldingSince != nil && !validUTC(*raw.ActiveHoldingSince) || raw.ArrivalQueueTime != nil && !validUTC(*raw.ArrivalQueueTime) {
			return nil, fmt.Errorf("flight %q has invalid runway holding priority evidence", raw.Callsign)
		}
		if raw.SlotNotBefore != nil && !validUTC(*raw.SlotNotBefore) {
			return nil, fmt.Errorf("flight %q has invalid slot lower bound", raw.Callsign)
		}
		if raw.ProtectCurrentSlot && raw.CurrentSlot == nil {
			return nil, fmt.Errorf("flight %q protects a missing current slot", raw.Callsign)
		}
		if raw.FreezeReason == aman.FreezeNone && raw.CapturedSlot != nil {
			return nil, fmt.Errorf("flight %q has captured slot without freeze reason", raw.Callsign)
		}
		if raw.FreezeReason == aman.FreezeNone && (raw.FrozenAt != nil || raw.FrozenOperationalTETA != nil) {
			return nil, fmt.Errorf("flight %q has freeze values without freeze reason", raw.Callsign)
		}
		if raw.FrozenAt != nil || raw.FrozenOperationalTETA != nil {
			if raw.FrozenAt == nil || raw.FrozenOperationalTETA == nil || !validUTC(*raw.FrozenAt) || !validUTC(*raw.FrozenOperationalTETA) {
				return nil, fmt.Errorf("flight %q has incomplete freeze values", raw.Callsign)
			}
		}
		category := normalizeCategory(raw.WakeCategory)
		_, known := policy.categories[category]
		if !known {
			category = WakeUnknown
		}
		raw.STARFamily = canonicalSTARFamily(raw.STARFamily)
		raw.SelectedSTARFamily = canonicalSTARFamily(raw.SelectedSTARFamily)
		prepared := preparedFlight{
			Flight: raw, category: category, known: known,
			holdingSequencePolicy: policy.starFamilies.holdingSequencePolicyFor(raw.SelectedSTARFamily),
		}
		if !raw.RepairHoldingOrder && (raw.State == aman.StateStable || raw.HoldingSlotProtected) && raw.ManualOrder == nil && raw.CurrentSlot != nil {
			order := raw.CurrentSlot.Sequence
			prepared.stableOrder = &order
		}
		result[raw.RunwayGroupID] = append(result[raw.RunwayGroupID], prepared)
	}
	for _, flights := range result {
		if err := prepareManualPositions(flights); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func canonicalSTARFamily(value string) string {
	return strings.ToUpper(strings.TrimSpace(value))
}

func generateGroup(policy preparedPolicy, flights []preparedFlight, promotions map[aman.Callsign]aman.Slot) ([]allocatedEntry, []Warning, error) {
	warnings := []Warning{}
	protected := []preparedFlight{}
	movable := []preparedFlight{}
	for _, flight := range flights {
		if !flight.known {
			warnings = append(warnings, Warning{Severity: SeverityDegraded, Code: WarningUnknownWakeCategory, RunwayGroupID: policy.RunwayGroupID, Callsign: flight.Callsign})
		}
		if policy.SameSTARSpacing.Enabled && flight.STARFamily == "" {
			warnings = append(warnings, Warning{Severity: SeverityDegraded, Code: WarningUnknownSTARFamily, RunwayGroupID: policy.RunwayGroupID, Callsign: flight.Callsign})
		}
		if flight.State == aman.StateLanded || flight.State == aman.StateRemoved {
			continue
		}
		_, promoted := promotions[flight.Callsign]
		if flight.FreezeReason == aman.FreezeNone && !flight.ProtectCurrentSlot && !promoted {
			movable = append(movable, flight)
		} else {
			protected = append(protected, flight)
		}
	}

	sort.Slice(protected, func(i, j int) bool { return flightLess(protected[i], protected[j]) })
	entries := []allocatedEntry{}
	for _, flight := range protected {
		slot := protectedReservation(flight.Flight)
		if promoted, ok := promotions[flight.Callsign]; ok {
			slot = &promoted
		}
		if slot == nil {
			warnings = append(warnings, Warning{Severity: SeverityConflict, Code: WarningProtectedSlotMissing, RunwayGroupID: policy.RunwayGroupID, Callsign: flight.Callsign})
			continue
		}
		_, closed, _ := policy.blockingClosure(slot.Time)
		if !validUTC(slot.Time) || slot.RunwayGroupID != policy.RunwayGroupID || slot.Sequence < 1 || policy.intervalAt(slot.Time) == 0 || closed {
			warnings = append(warnings, Warning{Severity: SeverityConflict, Code: WarningProtectedSlotInvalid, RunwayGroupID: policy.RunwayGroupID, Callsign: flight.Callsign})
			continue
		}
		reason := ReasonFreezeManual
		if flight.FreezeReason == aman.FreezeSuperstable {
			reason = ReasonFreezeSuperstable
		} else if flight.FreezeReason == aman.FreezeTMA {
			reason = ReasonFreezeTMA
		} else if _, ok := promotions[flight.Callsign]; ok {
			reason = ReasonQueuePromotion
		} else if flight.ProtectCurrentSlot {
			reason = ReasonStable
		}
		entries = append(entries, allocatedEntry{flight: flight, time: slot.Time, reason: reason})
	}
	sortEntries(entries)

	ordered, err := orderFlightsByPrecedence(movable, true, policy.holdingOrderPrecedes)
	if err != nil {
		return nil, nil, err
	}
	allocated, err := allocateMovableFlights(policy, entries, ordered)
	if err != nil {
		return nil, nil, err
	}
	allocated = optimizeMovableOrder(policy, entries, ordered, allocated)
	allocated = optimizeStableSameSTAR(policy, allocated)
	allocated = prioritizeHeldAircraft(policy, allocated)
	// The automatic refresh supplies a time and completes vacancy planning
	// first. Never spend the controller interleaving delay allowance here.
	if promotions != nil && !policy.BalanceHoldsAt.IsZero() && policy.AllowCrossFeederOvertake {
		balanceOccupiedHolds(policy, allocated)
	}
	// Validate protected spacing against the final slot order: a Stable
	// exchange can resolve a conflict present in the captured reservations.
	previousProtected := -1
	for index, trailing := range allocated {
		if trailing.reason == ReasonRateWTC {
			continue
		}
		previous := previousProtected
		previousProtected = index
		if previous < 0 {
			continue
		}
		leading := allocated[previous]
		if previous != index-1 && committedTMATarget(leading) && committedTMATarget(trailing) {
			// These TMA targets still have an interleaver in the candidate.
			continue
		}
		warning, conflict := checkAdjacentSpacing(policy, leading, trailing)
		if !conflict {
			continue
		}
		warnings = append(warnings, warning)
	}

	return allocated, warnings, nil
}

func allocateMovableFlights(policy preparedPolicy, protected []allocatedEntry, ordered []preparedFlight) ([]allocatedEntry, error) {
	entries := slices.Clone(protected)
	for _, flight := range ordered {
		candidate, err := findCandidate(policy, entries, flight)
		if err != nil {
			return nil, err
		}
		entries = append(entries, allocatedEntry{flight: flight, time: candidate, reason: ReasonRateWTC})
		sortEntries(entries)
	}
	return entries, nil
}

// Allocate earlier holding traffic before later entrants on the same runway,
// so placement can enforce holding priority against its assigned slot and
// assess any cross-feeder gap without displacing it.
func orderFlightsByPrecedence(flights []preparedFlight, includeAutomaticSTAR bool, holdingPrecedes func(Flight, Flight) bool) ([]preparedFlight, error) {
	remaining := slices.Clone(flights)
	sort.Slice(remaining, func(i, j int) bool { return flightLess(remaining[i], remaining[j]) })
	ordered := make([]preparedFlight, 0, len(remaining))
	for len(remaining) > 0 {
		pending := len(remaining)
		for i, flight := range remaining {
			olderPending := false
			for _, other := range remaining {
				if orderPrecedes(other, flight) ||
					(includeAutomaticSTAR && automaticSTARReservationPrecedes(&other, &flight)) {
					olderPending = true
					break
				}
				if holdingPrecedes(other.Flight, flight.Flight) {
					// Explicit manual or committed Stable order retains its
					// existing precedence over the automatic hold queue.
					if orderPrecedes(flight, other) || (flight.ManualOrder != nil && (other.ManualOrder == nil || *flight.ManualOrder < *other.ManualOrder)) {
						continue
					}
					if !sameRankedHoldingStack(other.Flight, flight.Flight) &&
						flight.stableOrder != nil && other.stableOrder != nil && *flight.stableOrder < *other.stableOrder {
						continue
					}
					olderPending = true
					break
				}
			}
			if olderPending {
				continue
			}
			ordered = append(ordered, flight)
			remaining = slices.Delete(remaining, i, i+1)
			break
		}
		if len(remaining) == pending {
			// Release ranks can conflict with admission times across holds.
			// Never spin or silently discard a constraint when no flight can
			// be allocated; let the caller retain the committed sequence.
			blocked := make([]string, len(remaining))
			for i, flight := range remaining {
				blocked[i] = string(flight.Callsign)
			}
			sort.Strings(blocked)
			return nil, invalidTransition(fmt.Sprintf("runway group %q has a holding precedence cycle blocking flights %s", remaining[0].RunwayGroupID, strings.Join(blocked, ", ")))
		}
	}
	return ordered, nil
}

type allocationError struct {
	group  aman.RunwayGroupID
	flight aman.Callsign
}

func (e allocationError) Error() string {
	return fmt.Sprintf("runway group %q could not allocate flight %q", e.group, e.flight)
}

type noSlotGridError allocationError

func (e noSlotGridError) Error() string {
	return fmt.Sprintf("runway group %q has no slot grid at or after flight %q TETA", e.group, e.flight)
}

func findCandidate(policy preparedPolicy, entries []allocatedEntry, flight preparedFlight) (time.Time, error) {
	if !flight.reorderTarget.IsZero() {
		// Start at the requested position without changing the prediction
		// carried by the allocated entry or the committed flight.
		flight.OperationalTETA = flight.reorderTarget
		if flight.SlotNotBefore == nil || flight.reorderTarget.After(*flight.SlotNotBefore) {
			flight.SlotNotBefore = &flight.reorderTarget
		}
	}
	lower := flight.OperationalTETA.Add(-policy.EarlyTolerance)
	if flight.SlotNotBefore != nil && lower.Before(*flight.SlotNotBefore) {
		lower = *flight.SlotNotBefore
	}
	if candidate, ok := previousGridAtOrBefore(policy, flight.OperationalTETA); ok && candidate.Before(flight.OperationalTETA) {
		for !candidate.Before(lower) {
			valid, earlier, _ := placement(policy, entries, flight, candidate)
			if valid {
				return candidate, nil
			}
			nextTarget := candidate.Add(-time.Nanosecond)
			if earlier.Before(nextTarget) {
				nextTarget = earlier
			}
			candidate, ok = previousGridAtOrBefore(policy, nextTarget)
			if !ok {
				break
			}
		}
	}

	target := flight.OperationalTETA
	if target.Before(lower) {
		target = lower
	}
	candidate, ok := nextGridAtOrAfter(policy, target)
	if !ok {
		return time.Time{}, noSlotGridError{policy.RunwayGroupID, flight.Callsign}
	}
	for attempts := 0; attempts <= len(entries)+len(policy.Gaps)+len(policy.Closures)+1; attempts++ {
		valid, _, later := placement(policy, entries, flight, candidate)
		if valid {
			return candidate, nil
		}
		nextTarget := candidate.Add(time.Nanosecond)
		if later.After(nextTarget) {
			nextTarget = later
		}
		candidate, ok = nextGridAtOrAfter(policy, nextTarget)
		if !ok {
			break
		}
	}
	return time.Time{}, allocationError{policy.RunwayGroupID, flight.Callsign}
}

// placement returns whether candidate is valid plus safe bounds for the next
// earlier/later attempt. Crossing an adjacent entry recomputes both directional
// WTC boundaries, so allocation never validates only one side of an insertion.
func placement(policy preparedPolicy, entries []allocatedEntry, flight preparedFlight, candidate time.Time) (bool, time.Time, time.Time) {
	return placementWithStableOrder(policy, entries, flight, candidate, true)
}

// queuePlacement evaluates a possible queue offer while retaining Stable
// relative order. A Stable flight may move into a vacancy, but never ahead of
// another Stable flight that remains in the sequence.
func queuePlacement(policy preparedPolicy, entries []allocatedEntry, flight preparedFlight, candidate time.Time) (bool, time.Time, time.Time) {
	return placementWithStableOrder(policy, entries, flight, candidate, true)
}

func placementWithStableOrder(policy preparedPolicy, entries []allocatedEntry, flight preparedFlight, candidate time.Time, preserveStableOrder bool) (bool, time.Time, time.Time) {
	if flight.SlotNotBefore != nil && candidate.Before(*flight.SlotNotBefore) {
		return false, candidate.Add(-time.Nanosecond), *flight.SlotNotBefore
	}
	if gap, blocked := policy.blockingGap(candidate); blocked {
		return false, gap.Start.Add(-time.Nanosecond), gap.End
	}
	index := sort.Search(len(entries), func(i int) bool { return !entries[i].time.Before(candidate) })
	placed := allocatedEntry{flight: flight, time: candidate}
	valid := true
	earlier, later := candidate.Add(-time.Nanosecond), candidate.Add(time.Nanosecond)
	for i := range entries {
		entry := &entries[i]
		// A free gap before an earlier same-STAR reservation is not permission
		// to overtake it. This also covers initial insertion around Stable slots,
		// before any optimizer or vacancy-promotion pass runs.
		// Ordering can reject a placement only on the corresponding side of
		// this reservation. Check time before copying/comparing flight policy.
		if !candidate.After(entry.time) && automaticSTARPrecedes(&entry.flight, &flight) {
			valid = false
			if bound := entry.time.Add(requiredGap(policy, entry.flight, flight, candidate)); bound.After(later) {
				later = bound
			}
		}
		// Unranked reservations can separate two ranked arrivals. Enforce
		// their relative order here, leaving spacing to the actual neighbours.
		if orderAfter(flight.ManualOrder, entry.flight.ManualOrder) && !candidate.Before(entry.time) {
			valid = false
			if bound := entry.time.Add(-time.Nanosecond); bound.Before(earlier) {
				earlier = bound
			}
		}
		if orderBefore(flight.ManualOrder, entry.flight.ManualOrder) && !candidate.After(entry.time) {
			valid = false
			if bound := entry.time.Add(time.Nanosecond); bound.After(later) {
				later = bound
			}
		}
		if !candidate.Before(entry.time) && positionPrecedes(flight, entry.flight) {
			valid = false
			if bound := entry.time.Add(-requiredGap(policy, flight, entry.flight, entry.time)); bound.Before(earlier) {
				earlier = bound
			}
		}
		if !candidate.After(entry.time) && positionPrecedes(entry.flight, flight) {
			valid = false
			if bound := entry.time.Add(requiredGap(policy, entry.flight, flight, candidate)); bound.After(later) {
				later = bound
			}
		}
	}
	if index > 0 {
		leading := entries[index-1]
		if preserveStableOrder && !sameRankedHoldingStack(flight.Flight, leading.flight.Flight) && orderAfter(flight.stableOrder, leading.flight.stableOrder) {
			valid = false
			boundEarlier := leading.time.Add(-requiredGap(policy, flight, leading.flight, leading.time))
			if boundEarlier.Before(earlier) {
				earlier = boundEarlier
			}
		}
		required := requiredGap(policy, leading.flight, flight, candidate)
		if !adjacentValid(policy, leading, placed) {
			valid = false
			boundEarlier := leading.time.Add(-requiredGap(policy, flight, leading.flight, leading.time))
			if boundEarlier.Before(earlier) {
				earlier = boundEarlier
			}
			boundLater := leading.time.Add(required)
			if boundLater.After(later) {
				later = boundLater
			}
		}
	}
	if index < len(entries) {
		trailing := entries[index]
		if preserveStableOrder && !sameRankedHoldingStack(flight.Flight, trailing.flight.Flight) && orderBefore(flight.stableOrder, trailing.flight.stableOrder) {
			valid = false
			boundLater := trailing.time.Add(requiredGap(policy, trailing.flight, flight, trailing.time))
			if boundLater.After(later) {
				later = boundLater
			}
		}
		required := requiredGap(policy, flight, trailing.flight, trailing.time)
		if !adjacentValid(policy, placed, trailing) {
			valid = false
			boundEarlier := trailing.time.Add(-required)
			if boundEarlier.Before(earlier) {
				earlier = boundEarlier
			}
			boundLater := trailing.time.Add(requiredGap(policy, trailing.flight, flight, trailing.time))
			if boundLater.After(later) {
				later = boundLater
			}
		}
	}
	if minimum := holdingPlacementNotBefore(policy, entries, &flight, candidate, -1); candidate.Before(minimum) {
		valid = false
		if minimum.After(later) {
			later = minimum
		}
	}
	return valid, earlier, later
}

// Retiming a committed landing ahead of a later hold on another feeder
// preserves the order. Treating it as a new inbound would discard all
// available capacity before that hold. Explicit release order still wins.
func keepsPositionBeforeHold(flight *preparedFlight, held *allocatedEntry, candidate time.Time) bool {
	other := &held.flight
	if flight.STARFamily == "" || other.STARFamily == "" || flight.STARFamily == other.STARFamily ||
		flight.HoldingQueueID == other.HoldingQueueID || sameRankedHoldingStack(flight.Flight, other.Flight) ||
		flight.ReleaseRank != nil && other.ReleaseRank != nil {
		return false
	}
	a, b := flight.CurrentSlot, other.CurrentSlot
	return a != nil && b != nil && a.Sequence < b.Sequence && a.Time.Before(b.Time) && candidate.Before(held.time)
}

// holdingPlacementNotBefore includes separation from every priority hold.
// candidateIndex identifies an exchange candidate already present in entries,
// or is -1 when the candidate is being inserted.
func holdingPlacementNotBefore(policy preparedPolicy, entries []allocatedEntry, flight *preparedFlight, candidate time.Time, candidateIndex int) time.Time {
	bound := candidate
	if flight.HoldingQueueTime == nil && flight.ArrivalQueueTime == nil && flight.ReleaseRank == nil && flight.HoldingStackRank == nil {
		return bound
	}
	for i := range entries {
		entry := &entries[i]
		older := &entry.flight
		// In the same hold the controller's new leader still needs a
		// distinct release minute, even when it joined the queue later.
		manualLeader := older.HoldingQueueID != "" && older.HoldingQueueID == flight.HoldingQueueID &&
			older.HoldingQueueTime != nil && flight.HoldingQueueTime != nil &&
			(older.manualInsertion || flight.manualInsertion || positionPrecedes(*older, *flight) || orderBefore(flight.ManualOrder, older.ManualOrder))
		if (!manualLeader && !policy.holdingOrderPrecedes(older.Flight, flight.Flight)) ||
			canFillHoldingGap(policy, entries, *entry, *flight, candidate, candidateIndex) {
			continue
		}
		// Holding admission can be discovered after both targets have been
		// committed. An earlier vacancy keeps that established order; do not
		// impose the opposite holding order retroactively and deadlock both
		// aircraft. Fresh automatic inbound timing must follow the occupied
		// hold rather than turn its earlier reservation into a queue jump.
		// Different transit times can reverse landing order without reversing
		// an explicit release order. Always check that order below.
		ranked := flight.ReleaseRank != nil && older.ReleaseRank != nil || sameRankedHoldingStack(flight.Flight, older.Flight)
		if !ranked && !manualLeader && !flight.HoldingPriorityExchange && flight.stableOrder != nil && flight.CurrentSlot != nil && older.CurrentSlot != nil &&
			candidate.Before(flight.CurrentSlot.Time) && flight.CurrentSlot.Time.Before(older.CurrentSlot.Time) &&
			flight.CurrentSlot.Sequence < older.CurrentSlot.Sequence {
			continue
		}
		if flight.respaceCommitted && policy.AllowCrossFeederOvertake && keepsPositionBeforeHold(flight, entry, candidate) {
			if flight.CurrentSlot.Time.After(bound) {
				bound = flight.CurrentSlot.Time
			}
			continue
		}
		// An explicit controller order overrides automatic holding priority;
		// the protected slot and runway separation checks still apply.
		if !manualLeader && (flight.ReleaseRank == nil || older.ReleaseRank == nil) &&
			(orderPrecedes(*flight, *older) || (flight.ManualOrder != nil && (older.ManualOrder == nil || *flight.ManualOrder < *older.ManualOrder))) {
			continue
		}
		// A new aircraft cannot pass one already in this hold. Different
		// physical transit times also require more than runway separation
		// when the later slot would otherwise yield an earlier release.
		minimum := entry.time
		if !retainedTMAPair(*entry, allocatedEntry{flight: *flight, time: candidate}) {
			minimum = minimum.Add(requiredGap(policy, *older, *flight, candidate))
		}
		if older.HoldingTransit > 0 && flight.HoldingTransit > 0 {
			if sameRankedHoldingStack(older.Flight, flight.Flight) {
				release := entry.time.Add(-older.HoldingTransit)
				if older.HoldingReleaseAt != nil {
					release = *older.HoldingReleaseAt
				}
				// A fixed approach admission can have an EAT earlier than
				// slot minus transit. Its published minute sets the bound.
				nextRelease := release.Truncate(time.Minute).Add(time.Minute)
				minimum = nextRelease.Add(flight.HoldingTransit)
				if flight.HoldingReleaseAt != nil && !flight.HoldingReleaseAt.Before(nextRelease) {
					minimum = candidate
				}
			} else {
				if older.ReleaseRank != nil && flight.ReleaseRank != nil {
					minimum = entry.time.Add(flight.HoldingTransit - older.HoldingTransit)
				}
				if older.HoldingQueueID == flight.HoldingQueueID {
					// EAT is published as HHMM, so successive releases need a
					// visible minute of separation.
					releaseMinimum := entry.time.Add(flight.HoldingTransit - older.HoldingTransit + time.Minute)
					if releaseMinimum.After(minimum) {
						minimum = releaseMinimum
					}
				}
			}
		}
		if minimum.After(bound) {
			bound = minimum
		}
	}
	return bound
}

func (p preparedPolicy) holdingOrderPrecedes(older, later Flight) bool {
	// During a reduction an unranked flight at another fix cannot interpose
	// itself into the committed release order by holding age alone. Preserve
	// the physical order within each stack and all explicit sequencing rules.
	if p.retainRankedReleases && older.HoldingQueueID != later.HoldingQueueID &&
		!sameRankedHoldingStack(older, later) && older.ReleaseRank == nil && later.ReleaseRank != nil {
		return false
	}
	return HoldingPrecedes(older, later)
}

// HoldingPrecedes prevents later arrivals from passing traffic already holding
// on the same runway, including traffic at a different holding fix.
func HoldingPrecedes(older, later Flight) bool {
	if sameRankedHoldingStack(older, later) {
		return *older.HoldingStackRank < *later.HoldingStackRank
	}
	if older.ReleaseRank != nil && later.ReleaseRank != nil {
		return *older.ReleaseRank < *later.ReleaseRank
	}
	if occupiedHoldPrecedesInbound(older, later) {
		return true
	}
	if occupiedHoldPrecedesInbound(later, older) {
		return false
	}
	if older.HoldingQueueTime != nil && later.HoldingQueueTime != nil && older.HoldingQueueID == later.HoldingQueueID && older.HoldingQueueTime.Before(*later.HoldingQueueTime) {
		return true
	}
	return older.RunwayGroupID == later.RunwayGroupID && older.HoldingQueueID != later.HoldingQueueID &&
		older.ActiveHoldingSince != nil && later.ArrivalQueueTime != nil && older.ActiveHoldingSince.Before(*later.ArrivalQueueTime)
}

// Forecast entry timing cannot place an inbound ahead of an occupied hold.
func occupiedHoldPrecedesInbound(held, inbound Flight) bool {
	return held.RunwayGroupID == inbound.RunwayGroupID && held.ActiveHoldingSince != nil && inbound.ActiveHoldingSince == nil &&
		inbound.ArrivalQueueTime != nil && !inbound.committedToApproach() && inbound.State != aman.StateGoAround
}

func sameRankedHoldingStack(a, b Flight) bool {
	return a.HoldingStackRank != nil && b.HoldingStackRank != nil && a.HoldingStackID != "" && a.HoldingStackID == b.HoldingStackID
}

func orderAfter(candidate, existing *int) bool {
	return candidate != nil && existing != nil && *candidate < *existing
}

func orderBefore(candidate, existing *int) bool {
	return candidate != nil && existing != nil && *candidate > *existing
}

func adjacentValid(policy preparedPolicy, leading, trailing allocatedEntry) bool {
	return committedTMAPair(leading, trailing) || !spacingBetween(policy, leading, trailing).violated()
}

const rebuildTMAInterval = 90 * time.Second

func rebuiltTMAFlight(f preparedFlight) bool {
	return f.committedToApproach() && f.FreezeReason == aman.FreezeTMA && f.CapturedSlot != nil && f.CapturedSlot.Reason == string(ReasonRebuildTMA)
}

func requiredGap(policy preparedPolicy, leading, trailing preparedFlight, trailingAt time.Time) time.Duration {
	return requiredSpacing(policy, leading, trailing, trailingAt).minimum()
}

func requiredSpacing(policy preparedPolicy, leading, trailing preparedFlight, trailingAt time.Time) spacingRequirements {
	required := spacingRequirements{
		base:     policy.intervalAt(trailingAt),
		wake:     policy.wakeGap(leading.category, trailing.category),
		sameSTAR: sameSTARGap(policy, leading, trailing, trailingAt),
	}
	if rebuiltTMAFlight(leading) && rebuiltTMAFlight(trailing) {
		// Preserve an explicit rebuild's immediate TMA queue during routine
		// reconciliation; holding demand and the intake rate govern outsiders.
		required.base, required.sameSTAR = rebuildTMAInterval, 0
	}
	return required
}

func (p preparedPolicy) wakeGap(leading, trailing WakeCategory) time.Duration {
	if gap, known := p.spacing[categoryPair{leading, trailing}]; known {
		return gap
	}
	return p.fallback
}

func sameSTARGap(policy preparedPolicy, leading, trailing preparedFlight, trailingAt time.Time) time.Duration {
	if leading.STARFamily == "" || trailing.STARFamily == "" || leading.STARFamily != trailing.STARFamily {
		return 0
	}
	spacing, configured := policy.starFamilies.spacingFor(leading.STARFamily, policy.SameSTARSpacing)
	if !configured || !spacing.Enabled {
		return 0
	}
	rate := policy.rateAt(trailingAt)
	if rate == 0 {
		return 0
	}
	if !policy.activeHoldingFamilies[leading.STARFamily] && !policy.demandBusy(trailing.DemandArrivalAt, spacing.ActivationRatePerHour) {
		return 0
	}
	return time.Duration(spacing.MinimumEmptySlots+1) * rateInterval(rate)
}

func (p preparedPolicy) intervalAt(at time.Time) time.Duration {
	rate := p.rateAt(at)
	if rate == 0 {
		return 0
	}
	return rateInterval(rate)
}

// Allow one interval of capacity wait after release order and mandatory
// spacing. Unrelated traffic occupying the runway must not extend the limit.
func (p preparedPolicy) holdingRepairLimit(prior []allocatedEntry, follower preparedFlight) time.Time {
	earliest := *follower.SlotNotBefore
	for {
		bound := earliest
		for _, entry := range prior {
			leader := entry.flight
			if leader.HoldingQueueTime == nil || !p.holdingOrderPrecedes(leader.Flight, follower.Flight) ||
				p.AllowCrossFeederOvertake && leader.HoldingQueueID != follower.HoldingQueueID ||
				orderPrecedes(follower, leader) {
				continue
			}
			if minimum := entry.time.Add(requiredGap(p, leader, follower, earliest)); minimum.After(bound) {
				bound = minimum
			}
		}
		if bound.Equal(earliest) {
			break
		}
		earliest = p.limitToNextRateChange(earliest, bound)
	}
	return earliest.Add(p.intervalAt(earliest) + time.Second - time.Nanosecond).Truncate(time.Second)
}

func (p preparedPolicy) rateAt(at time.Time) uint32 {
	return p.ratePointAt(at).ArrivalsPerHour
}

func (p preparedPolicy) ratePointAt(at time.Time) RatePoint {
	index := sort.Search(len(p.rates), func(i int) bool { return p.rates[i].EffectiveAt.After(at) }) - 1
	if index < 0 {
		return RatePoint{}
	}
	return p.rates[index]
}

// Recheck spacing at a rate change before using a bound derived at the old rate.
func (p preparedPolicy) limitToNextRateChange(from, bound time.Time) time.Time {
	index := sort.Search(len(p.rates), func(i int) bool { return p.rates[i].EffectiveAt.After(from) })
	if index < len(p.rates) && p.rates[index].EffectiveAt.Before(bound) {
		return p.rates[index].EffectiveAt
	}
	return bound
}

func rateInterval(rate uint32) time.Duration {
	nanoseconds := uint64(time.Hour)
	return time.Duration((nanoseconds + uint64(rate) - 1) / uint64(rate))
}

func nextGridAtOrAfter(policy preparedPolicy, target time.Time) (time.Time, bool) {
	for {
		candidate, ok := nextRateGridAtOrAfter(policy, target)
		if policy.ContinuousSpacing {
			if target.Before(policy.rates[0].EffectiveAt) {
				target = policy.rates[0].EffectiveAt
			}
			// Publish whole-second targets without rounding up to a rate cell.
			candidate, ok = target.Truncate(time.Second), true
			if candidate.Before(target) {
				candidate = candidate.Add(time.Second)
			}
		}
		if !ok {
			return time.Time{}, false
		}
		if end, closed, indefinite := policy.blockingClosure(candidate); closed {
			if indefinite {
				return time.Time{}, false
			}
			target = end
			continue
		}
		gap, blocked := policy.blockingGap(candidate)
		if !blocked {
			return candidate, true
		}
		target = gap.End
	}
}

func nextRateGridAtOrAfter(policy preparedPolicy, target time.Time) (time.Time, bool) {
	for index, rate := range policy.rates {
		if index+1 < len(policy.rates) && !target.Before(policy.rates[index+1].EffectiveAt) {
			continue
		}
		start := rate.EffectiveAt
		if target.Before(start) {
			return start, true
		}
		interval := rateInterval(rate.ArrivalsPerHour)
		delta := target.Sub(start)
		steps := delta / interval
		if delta%interval != 0 {
			steps++
		}
		candidate := start.Add(steps * interval)
		if index+1 == len(policy.rates) || candidate.Before(policy.rates[index+1].EffectiveAt) {
			return candidate, true
		}
	}
	return time.Time{}, false
}

func previousGridAtOrBefore(policy preparedPolicy, target time.Time) (time.Time, bool) {
	for {
		candidate, ok := previousRateGridAtOrBefore(policy, target)
		if policy.ContinuousSpacing {
			candidate = target.Truncate(time.Second)
			ok = !candidate.Before(policy.rates[0].EffectiveAt)
		}
		if !ok {
			return time.Time{}, false
		}
		if _, closed, _ := policy.blockingClosure(candidate); closed {
			for _, closure := range policy.Closures {
				if !candidate.Before(closure.Start) && (closure.End == nil || candidate.Before(*closure.End)) {
					target = closure.Start.Add(-time.Nanosecond)
					break
				}
			}
			continue
		}
		gap, blocked := policy.blockingGap(candidate)
		if !blocked {
			return candidate, true
		}
		target = gap.Start.Add(-time.Nanosecond)
	}
}

func previousRateGridAtOrBefore(policy preparedPolicy, target time.Time) (time.Time, bool) {
	index := sort.Search(len(policy.rates), func(i int) bool { return policy.rates[i].EffectiveAt.After(target) }) - 1
	if index < 0 {
		return time.Time{}, false
	}
	rate := policy.rates[index]
	interval := rateInterval(rate.ArrivalsPerHour)
	return rate.EffectiveAt.Add((target.Sub(rate.EffectiveAt) / interval) * interval), true
}

// blockingGap applies persisted runway capacity exactly as [Start, End).
// Canonical ordering lets the search stop at the first interval ending after
// the candidate without deriving or resizing any interval from current rates.
func (p preparedPolicy) blockingGap(candidate time.Time) (Gap, bool) {
	index := sort.Search(len(p.Gaps), func(i int) bool { return p.Gaps[i].End.After(candidate) })
	if index == len(p.Gaps) {
		return Gap{}, false
	}
	gap := p.Gaps[index]
	return gap, !candidate.Before(gap.Start) && candidate.Before(gap.End)
}

func (p preparedPolicy) blockingClosure(candidate time.Time) (time.Time, bool, bool) {
	for _, closure := range p.Closures {
		if candidate.Before(closure.Start) {
			break
		}
		if closure.End == nil || candidate.Before(*closure.End) {
			if closure.End == nil {
				return time.Time{}, true, true
			}
			return *closure.End, true, false
		}
	}
	return time.Time{}, false, false
}

func flightLess(a, b preparedFlight) bool {
	aProtected, bProtected := a.FreezeReason != aman.FreezeNone || a.ProtectCurrentSlot, b.FreezeReason != aman.FreezeNone || b.ProtectCurrentSlot
	if aProtected != bProtected {
		return aProtected
	}
	if a.ManualOrder != nil || b.ManualOrder != nil {
		if a.ManualOrder == nil {
			return false
		}
		if b.ManualOrder == nil {
			return true
		}
		if *a.ManualOrder != *b.ManualOrder {
			return *a.ManualOrder < *b.ManualOrder
		}
	}
	// Stable order is retained from the last committed sequence. A stable
	// aircraft may move into a legal vacancy, but recalculation never sorts two
	// stable aircraft back by their changing TETAs or holding altitudes.
	if a.stableOrder != nil && b.stableOrder != nil {
		if *a.stableOrder != *b.stableOrder {
			return *a.stableOrder < *b.stableOrder
		}
		if !a.CurrentSlot.Time.Equal(b.CurrentSlot.Time) {
			return a.CurrentSlot.Time.Before(b.CurrentSlot.Time)
		}
	}
	// Physical stack order is deliberately a narrow tie-breaker. Both flights
	// must independently resolve the enabled policy from the same explicit STAR
	// family, occupy the same confirmed stack, and carry usable fresh altitude.
	// Missing or ambiguous evidence falls through to normal lifecycle/TETA order.
	if less, comparable := holdingAltitudeLess(a, b); comparable {
		return less
	}
	if aPriority, bPriority := lifecyclePriority(a.State), lifecyclePriority(b.State); aPriority != bPriority {
		return aPriority < bPriority
	}
	if !a.OperationalTETA.Equal(b.OperationalTETA) {
		return a.OperationalTETA.Before(b.OperationalTETA)
	}
	if a.InitialBaselineTETA != nil || b.InitialBaselineTETA != nil {
		if a.InitialBaselineTETA == nil {
			return false
		}
		if b.InitialBaselineTETA == nil {
			return true
		}
		if !a.InitialBaselineTETA.Equal(*b.InitialBaselineTETA) {
			return a.InitialBaselineTETA.Before(*b.InitialBaselineTETA)
		}
	}
	return a.Callsign < b.Callsign
}

func holdingAltitudeLess(a, b preparedFlight) (less, comparable bool) {
	if a.holdingSequencePolicy != navdata.HoldingSequenceLowestAltitudeFirst ||
		b.holdingSequencePolicy != navdata.HoldingSequenceLowestAltitudeFirst {
		return false, false
	}
	if a.SelectedSTARFamily == "" || a.SelectedSTARFamily != b.SelectedSTARFamily {
		return false, false
	}
	if a.HoldingStackID == "" || a.HoldingStackID != b.HoldingStackID {
		return false, false
	}
	if a.HoldingAltitudeFeet == nil || b.HoldingAltitudeFeet == nil ||
		*a.HoldingAltitudeFeet == *b.HoldingAltitudeFeet {
		return false, false
	}
	return *a.HoldingAltitudeFeet < *b.HoldingAltitudeFeet, true
}

func lifecyclePriority(state aman.FlightState) int {
	switch state {
	case aman.StateStable:
		return 0
	case aman.StateUnstable:
		return 1
	case aman.StateAirborne:
		return 2
	case aman.StatePlanned:
		return 3
	case aman.StateGoAround:
		return 4
	default:
		return 5
	}
}

func sortEntries(entries []allocatedEntry) {
	sort.Slice(entries, func(i, j int) bool {
		if !entries[i].time.Equal(entries[j].time) {
			return entries[i].time.Before(entries[j].time)
		}
		// A tied reservation still has a published order. A tentative slot
		// cannot displace it in the tie by changing its prediction or rank.
		first, second := committedSlotAt(entries[i]), committedSlotAt(entries[j])
		if (first == nil) != (second == nil) {
			return first != nil
		}
		if first != nil && first.Sequence != second.Sequence {
			return first.Sequence < second.Sequence
		}
		return flightLess(entries[i].flight, entries[j].flight)
	})
}

func movementFor(flight preparedFlight, candidate CandidateEntry) *SlotMovement {
	if flight.CurrentSlot != nil && flight.CurrentSlot.Time.Equal(candidate.Time) && flight.CurrentSlot.Sequence == candidate.Sequence {
		return nil
	}
	movement := &SlotMovement{Callsign: flight.Callsign, RunwayGroupID: candidate.RunwayGroupID, ToTime: candidate.Time, ToSequence: candidate.Sequence}
	if flight.CurrentSlot != nil {
		fromTime, fromSequence := flight.CurrentSlot.Time, flight.CurrentSlot.Sequence
		movement.FromTime, movement.FromSequence = &fromTime, &fromSequence
	}
	return movement
}

func sortWarnings(warnings []Warning) {
	sort.Slice(warnings, func(i, j int) bool {
		a, b := warnings[i], warnings[j]
		if a.RunwayGroupID != b.RunwayGroupID {
			return a.RunwayGroupID < b.RunwayGroupID
		}
		if a.Callsign != b.Callsign {
			return a.Callsign < b.Callsign
		}
		if a.Severity != b.Severity {
			return a.Severity < b.Severity
		}
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		if relatedID(a.RelatedCallsign) != relatedID(b.RelatedCallsign) {
			return relatedID(a.RelatedCallsign) < relatedID(b.RelatedCallsign)
		}
		return a.STARFamily < b.STARFamily
	})
}

func relatedID(id *aman.Callsign) aman.Callsign {
	if id == nil {
		return ""
	}
	return *id
}

func normalizeCategory(category WakeCategory) WakeCategory {
	normalized := WakeCategory(strings.ToUpper(strings.TrimSpace(string(category))))
	if normalized == "" || normalized == WakeUnknown {
		return WakeUnknown
	}
	return normalized
}

func validUTC(value time.Time) bool {
	return !value.IsZero() && value.Location() == time.UTC
}
