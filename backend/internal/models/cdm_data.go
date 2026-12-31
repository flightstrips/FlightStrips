package models

import "strings"

const (
	CtotSourceManual = "Manual"
	CtotSourceEvent  = "EVENT"
	CtotSourceATFCM  = "ATFCM"

	TobtConfirmedByATC   = "ATC"
	TobtConfirmedByPilot = "Pilot"

	CdmCalculationBaseTobt = "TOBT"
	CdmCalculationBaseEobt = "EOBT"

	CdmInvalidReasonStaleTobt = "STALE_TOBT"
	CdmInvalidReasonStaleTsat = "STALE_TSAT"

	CdmRecalculationRequired    = "required"
	CdmRecalculationImproveOnly = "improve_only"
)

// CdmCalculation captures the last local sequencing snapshot used to derive
// TSAT/TTOT and invalidation state. It is internal persistence, not a wire DTO.
type CdmCalculation struct {
	BaseTime         *string           `json:"baseTime,omitempty"`
	BaseSource       *string           `json:"baseSource,omitempty"`
	TaxiMinutes      *int              `json:"taxiMinutes,omitempty"`
	TaxiRunway       *string           `json:"taxiRunway,omitempty"`
	InvalidReason    *string           `json:"invalidReason,omitempty"`
	SequencePosition *int              `json:"sequencePosition,omitempty"`
	LeaderCallsign   *string           `json:"leaderCallsign,omitempty"`
	LeaderTtot       *string           `json:"leaderTtot,omitempty"`
	ReasonMarkers    []CdmReasonMarker `json:"reasonMarkers,omitempty"`
}

type CdmReasonMarker struct {
	Kind                   string   `json:"kind,omitempty"`
	Message                string   `json:"message,omitempty"`
	AgainstCallsign        *string  `json:"againstCallsign,omitempty"`
	AgainstRunway          *string  `json:"againstRunway,omitempty"`
	AgainstTtot            *string  `json:"againstTtot,omitempty"`
	FromTtot               *string  `json:"fromTtot,omitempty"`
	ToTtot                 *string  `json:"toTtot,omitempty"`
	RequiredSpacingMinutes *float64 `json:"requiredSpacingMinutes,omitempty"`
}

type EcfmpRestriction struct {
	MeasureID   int64    `json:"measure_id,omitempty"`
	Ident       string   `json:"ident,omitempty"`
	Type        string   `json:"type"`
	Reason      string   `json:"reason,omitempty"`
	Routes      []string `json:"routes,omitempty"`
	Destination string   `json:"destination,omitempty"`
	MaxLevel    *int     `json:"max_level,omitempty"`
	MinLevel    *int     `json:"min_level,omitempty"`
	ExactLevels []int    `json:"exact_levels,omitempty"`
	HasCtot     bool     `json:"has_ctot,omitempty"`
}

type CdmData struct {
	ViffAuthority string `json:"viffAuthority,omitempty"`
	// Authority tokens are internal source fences for existing pending exports.
	AobtViffAuthority     string  `json:"aobtViffAuthority,omitempty"`
	AtotViffAuthority     string  `json:"atotViffAuthority,omitempty"`
	ReadyViffAuthority    string  `json:"readyViffAuthority,omitempty"`
	Tobt                  *string `json:"tobt,omitempty"`
	TobtSetBy             *string `json:"tobtSetBy,omitempty"`
	TobtConfirmedBy       *string `json:"tobtConfirmedBy,omitempty"`
	TobtAutoSynced        bool    `json:"tobtAutoSynced,omitempty"`
	TobtAutoAdjusted      bool    `json:"tobtAutoAdjusted,omitempty"`
	TobtManuallyConfirmed bool    `json:"tobtManuallyConfirmed,omitempty"`
	Tsat                  *string `json:"tsat,omitempty"`
	ExpiredTsat           *string `json:"expiredTsat,omitempty"`
	ViffProposalTsat      *string `json:"viffProposalTsat,omitempty"`
	ViffProposalTtot      *string `json:"viffProposalTtot,omitempty"`
	Ttot                  *string `json:"ttot,omitempty"`
	Ctot                  *string `json:"ctot,omitempty"`
	CtotSource            *string `json:"ctotSource,omitempty"`
	// Retain network provenance after cancellation so a CDM echo cannot restore the slot.
	LastViffAtfcmCtot string  `json:"lastViffAtfcmCtot,omitempty"`
	Aobt              *string `json:"aobt,omitempty"`
	// StartupGiven is set when startup was given by a START REQ transfer. A pushback also
	// records AOBT, so AOBT alone does not tell whether startup was given.
	StartupGiven    bool    `json:"startupGiven,omitempty"`
	AobtViffPending bool    `json:"aobtViffPending,omitempty"`
	Atot            *string `json:"atot,omitempty"`
	AtotViffPending bool    `json:"atotViffPending,omitempty"`
	Asat            *string `json:"asat,omitempty"`
	Asrt            *string `json:"asrt,omitempty"`
	Tsac            *string `json:"tsac,omitempty"`
	Eobt            *string `json:"eobt,omitempty"`
	// FiledEobt is the network flight-plan EOBT that Eobt was last derived from.
	// Automatic adjustments only change Eobt, so the two can differ.
	FiledEobt                 *string            `json:"filedEobt,omitempty"`
	Aldt                      *string            `json:"aldt,omitempty"`
	Status                    *string            `json:"status,omitempty"`
	DeIce                     *string            `json:"deIce,omitempty"`
	DeicePlatform             *string            `json:"deicePlatform,omitempty"`
	DeicePlatformAcknowledged bool               `json:"deicePlatformAcknowledged,omitempty"`
	MostPenalizingAirspace    *string            `json:"mostPenalizingAirspace,omitempty"`
	EcfmpID                   *string            `json:"ecfmpId,omitempty"`
	Phase                     *string            `json:"phase,omitempty"`
	EcfmpRestrictions         []EcfmpRestriction `json:"ecfmpRestrictions,omitempty"`
	Calculation               *CdmCalculation    `json:"calculation,omitempty"`
	Recalculate               bool               `json:"recalculate,omitempty"`
	RecalculationMode         string             `json:"recalculationMode,omitempty"`
	PushbackRecalculate       bool               `json:"pushbackRecalculate,omitempty"`
	CtotRecalculate           bool               `json:"ctotRecalculate,omitempty"`
	ReadySyncPending          bool               `json:"readySyncPending,omitempty"`
	ViffRequestSyncPending    bool               `json:"viffRequestSyncPending,omitempty"`
}

type CdmDataRow struct {
	Callsign string
	Data     *CdmData
}

// NewLegacyCdmData creates CdmData with basic fields. Kept for test convenience.
func NewLegacyCdmData(tobt, tsat, ttot, ctot, aobt, asat, eobt, status *string) *CdmData {
	return &CdmData{
		Tobt:   tobt,
		Tsat:   tsat,
		Ttot:   ttot,
		Ctot:   ctot,
		Aobt:   aobt,
		Asat:   asat,
		Eobt:   eobt,
		Status: status,
	}
}

func (d *CdmData) Clone() *CdmData {
	if d == nil {
		return &CdmData{}
	}
	clone := *d
	clone.Tobt = cloneStringPointer(d.Tobt)
	clone.TobtSetBy = cloneStringPointer(d.TobtSetBy)
	clone.TobtConfirmedBy = cloneStringPointer(d.TobtConfirmedBy)
	clone.Tsat = cloneStringPointer(d.Tsat)
	clone.ExpiredTsat = cloneStringPointer(d.ExpiredTsat)
	clone.ViffProposalTsat = cloneStringPointer(d.ViffProposalTsat)
	clone.ViffProposalTtot = cloneStringPointer(d.ViffProposalTtot)
	clone.Ttot = cloneStringPointer(d.Ttot)
	clone.Ctot = cloneStringPointer(d.Ctot)
	clone.CtotSource = cloneStringPointer(d.CtotSource)
	clone.Aobt = cloneStringPointer(d.Aobt)
	clone.Atot = cloneStringPointer(d.Atot)
	clone.Asat = cloneStringPointer(d.Asat)
	clone.Asrt = cloneStringPointer(d.Asrt)
	clone.Tsac = cloneStringPointer(d.Tsac)
	clone.Eobt = cloneStringPointer(d.Eobt)
	clone.FiledEobt = cloneStringPointer(d.FiledEobt)
	clone.Aldt = cloneStringPointer(d.Aldt)
	clone.Status = cloneStringPointer(d.Status)
	clone.DeIce = cloneStringPointer(d.DeIce)
	clone.DeicePlatform = cloneStringPointer(d.DeicePlatform)
	clone.MostPenalizingAirspace = cloneStringPointer(d.MostPenalizingAirspace)
	clone.EcfmpID = cloneStringPointer(d.EcfmpID)
	clone.Phase = cloneStringPointer(d.Phase)
	clone.Calculation = d.Calculation.Clone()
	if len(d.EcfmpRestrictions) > 0 {
		clone.EcfmpRestrictions = make([]EcfmpRestriction, len(d.EcfmpRestrictions))
		copy(clone.EcfmpRestrictions, d.EcfmpRestrictions)
		for i := range d.EcfmpRestrictions {
			if len(d.EcfmpRestrictions[i].Routes) > 0 {
				clone.EcfmpRestrictions[i].Routes = make([]string, len(d.EcfmpRestrictions[i].Routes))
				copy(clone.EcfmpRestrictions[i].Routes, d.EcfmpRestrictions[i].Routes)
			}
			if len(d.EcfmpRestrictions[i].ExactLevels) > 0 {
				clone.EcfmpRestrictions[i].ExactLevels = make([]int, len(d.EcfmpRestrictions[i].ExactLevels))
				copy(clone.EcfmpRestrictions[i].ExactLevels, d.EcfmpRestrictions[i].ExactLevels)
			}
			if d.EcfmpRestrictions[i].MaxLevel != nil {
				clone.EcfmpRestrictions[i].MaxLevel = cloneIntPointer(d.EcfmpRestrictions[i].MaxLevel)
			}
			if d.EcfmpRestrictions[i].MinLevel != nil {
				clone.EcfmpRestrictions[i].MinLevel = cloneIntPointer(d.EcfmpRestrictions[i].MinLevel)
			}
		}
	}
	return &clone
}

func (c *CdmCalculation) Clone() *CdmCalculation {
	if c == nil {
		return nil
	}
	clone := *c
	clone.BaseTime = cloneStringPointer(c.BaseTime)
	clone.BaseSource = cloneStringPointer(c.BaseSource)
	clone.TaxiMinutes = cloneIntPointer(c.TaxiMinutes)
	clone.TaxiRunway = cloneStringPointer(c.TaxiRunway)
	clone.InvalidReason = cloneStringPointer(c.InvalidReason)
	clone.SequencePosition = cloneIntPointer(c.SequencePosition)
	clone.LeaderCallsign = cloneStringPointer(c.LeaderCallsign)
	clone.LeaderTtot = cloneStringPointer(c.LeaderTtot)
	if len(c.ReasonMarkers) > 0 {
		clone.ReasonMarkers = cloneReasonMarkers(c.ReasonMarkers)
	}
	return &clone
}

// Normalize trims empty nested calculation snapshots from persisted state.
func (d *CdmData) Normalize() *CdmData {
	if d == nil {
		return &CdmData{}
	}

	if calculationIsEmpty(d.Calculation) {
		d.Calculation = nil
	}

	return d
}

func (d *CdmData) EffectiveTobt() *string {
	if d == nil {
		return nil
	}
	return d.Tobt
}

func (d *CdmData) EffectiveTsat() *string {
	if d == nil {
		return nil
	}
	return d.Tsat
}

func (d *CdmData) EffectiveTtot() *string {
	if d == nil {
		return nil
	}
	return d.Ttot
}

func (d *CdmData) EffectiveCtot() *string {
	if d == nil {
		return nil
	}
	return d.Ctot
}

func (d *CdmData) EffectiveAobt() *string {
	if d == nil {
		return nil
	}
	return d.Aobt
}

func (d *CdmData) EffectiveAsat() *string {
	if d == nil {
		return nil
	}
	return d.Asat
}

func (d *CdmData) EffectiveEobt() *string {
	if d == nil {
		return nil
	}
	return d.Eobt
}

func (d *CdmData) EffectiveStatus() *string {
	if d == nil {
		return nil
	}
	return d.Status
}

func (d *CdmData) EffectiveAldt() *string {
	if d == nil {
		return nil
	}
	return d.Aldt
}

func (d *CdmData) NeedsLocalRecalculation() bool {
	return d != nil && d.Recalculate
}

func (d *CdmData) MarkLocalRecalculationPending() {
	if d == nil {
		return
	}
	d.Recalculate = true
	d.RecalculationMode = CdmRecalculationRequired

}

func (d *CdmData) MarkLocalImprovementPending() {
	if d == nil {
		return
	}
	d.Recalculate = true
	d.RecalculationMode = CdmRecalculationImproveOnly
}

// CTOT updates must refresh operational timing even after startup or off-block.
func (d *CdmData) MarkCtotRecalculationPending() {
	if d == nil {
		return
	}
	d.MarkLocalRecalculationPending()
	d.CtotRecalculate = true
}

func (d *CdmData) ClearLocalRecalculationPending() {
	if d == nil {
		return
	}
	d.Recalculate = false
	d.RecalculationMode = ""
	d.PushbackRecalculate = false
	d.CtotRecalculate = false
}

func (d *CdmData) IsImprovementOnlyRecalculation() bool {
	return d != nil && d.Recalculate && d.RecalculationMode == CdmRecalculationImproveOnly
}

func (d *CdmData) HasManualCtot() bool {
	if d == nil {
		return false
	}
	return d.CtotSource != nil && *d.CtotSource == CtotSourceManual && d.Ctot != nil && *d.Ctot != ""
}

func (d *CdmData) EffectivePhase() *string {
	if d == nil {
		return nil
	}
	return d.Phase
}

func (d *CdmData) EffectiveCalculation() *CdmCalculation {
	if d == nil {
		return nil
	}
	return d.Normalize().Calculation
}

func (d *CdmData) EffectiveTaxiMinutesForRunway(runway string) *int {
	if d == nil {
		return nil
	}

	calculation := d.EffectiveCalculation()
	if calculation == nil || calculation.TaxiMinutes == nil {
		return nil
	}

	storedRunway := strings.TrimSpace(stringValue(calculation.TaxiRunway))
	if storedRunway == "" || runway == "" || strings.EqualFold(storedRunway, strings.TrimSpace(runway)) {
		return calculation.TaxiMinutes
	}

	return nil
}

func stringPointer(value string) *string {
	return &value
}

func cloneStringPointer(value *string) *string {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func cloneIntPointer(value *int) *int {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func cloneReasonMarkers(markers []CdmReasonMarker) []CdmReasonMarker {
	cloned := make([]CdmReasonMarker, len(markers))
	for index, marker := range markers {
		cloned[index] = CdmReasonMarker{
			Kind:                   marker.Kind,
			Message:                marker.Message,
			AgainstCallsign:        cloneStringPointer(marker.AgainstCallsign),
			AgainstRunway:          cloneStringPointer(marker.AgainstRunway),
			AgainstTtot:            cloneStringPointer(marker.AgainstTtot),
			FromTtot:               cloneStringPointer(marker.FromTtot),
			ToTtot:                 cloneStringPointer(marker.ToTtot),
			RequiredSpacingMinutes: cloneFloatPointer(marker.RequiredSpacingMinutes),
		}
	}
	return cloned
}

func cloneFloatPointer(value *float64) *float64 {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func calculationIsEmpty(calculation *CdmCalculation) bool {
	return calculation == nil ||
		(calculation.BaseTime == nil &&
			calculation.BaseSource == nil &&
			calculation.TaxiMinutes == nil &&
			calculation.TaxiRunway == nil &&
			calculation.InvalidReason == nil &&
			calculation.SequencePosition == nil &&
			calculation.LeaderCallsign == nil &&
			calculation.LeaderTtot == nil &&
			len(calculation.ReasonMarkers) == 0)
}
