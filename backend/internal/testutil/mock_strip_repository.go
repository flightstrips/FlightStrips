package testutil

import (
	"FlightStrips/internal/models"
	"FlightStrips/internal/repository"
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// MockStripRepository is a configurable mock for repository.StripRepository.
// Set function fields before each test; unset fields panic on call.
type MockStripRepository struct {
	CommitStripAssumptionFn func(context.Context, int32, *models.Strip, *models.Coordination, string, []string, []string) (bool, error)
	UpdateFsScratchPadFn            func(context.Context, int32, string, string) (int64, error)
	CreateFn                        func(ctx context.Context, strip *models.Strip) error
	GetByCallsignFn                 func(ctx context.Context, session int32, callsign string) (*models.Strip, error)
	LockByCallsignFn                func(ctx context.Context, session int32, callsign string) (*models.Strip, error)
	ListFn                          func(ctx context.Context, session int32) ([]*models.Strip, error)
	UpdateFn                        func(ctx context.Context, strip *models.Strip) (int64, error)
	DeleteFn                        func(ctx context.Context, session int32, callsign string) error
	ListByOriginFn                  func(ctx context.Context, session int32, origin string) ([]*models.Strip, error)
	GetBayFn                        func(ctx context.Context, session int32, callsign string) (string, error)
	UpdateSequenceFn                func(ctx context.Context, session int32, callsign string, sequence int32) (int64, error)
	UpdateBayAndSequenceFn          func(ctx context.Context, session int32, callsign string, bay string, sequence int32) (int64, error)
	HideAcceptedAirborneStripFn     func(ctx context.Context, session int32, observed *models.Strip, owner, targetBay string, spacing int32) (*models.Strip, error)
	UpdateSequenceBulkFn            func(ctx context.Context, session int32, callsigns []string, sequences []int32) error
	RecalculateSequencesFn          func(ctx context.Context, session int32, bay string, spacing int32) error
	ListSequencesFn                 func(ctx context.Context, session int32, bay string) ([]*models.StripSequence, error)
	GetSequenceFn                   func(ctx context.Context, session int32, callsign string, bay string) (int32, error)
	GetMaxSequenceInBayFn           func(ctx context.Context, session int32, bay string) (int32, error)
	GetMinSequenceInBayFn           func(ctx context.Context, session int32, bay string) (int32, error)
	GetNextSequenceFn               func(ctx context.Context, session int32, bay string, sequence int32) (int32, error)
	GetPrevSequenceFn               func(ctx context.Context, session int32, bay string, sequence int32, excludeCallsign string) (int32, error)
	UpdateSquawkFn                  func(ctx context.Context, session int32, callsign string, squawk *string, version *int32) (int64, error)
	UpdateAssignedSquawkFn          func(ctx context.Context, session int32, callsign string, assignedSquawk *string, version *int32) (int64, error)
	UpdateClearedAltitudeFn         func(ctx context.Context, session int32, callsign string, altitude *int32, version *int32) (int64, error)
	UpdateHoldFn                    func(ctx context.Context, session int32, callsign string, hold string, holdType string, holdEat string, version *int32) (int64, error)
	UpdateRequestedAltitudeFn       func(ctx context.Context, session int32, callsign string, altitude *int32, version *int32) (int64, error)
	UpdateCommunicationTypeFn       func(ctx context.Context, session int32, callsign string, commType *string, version *int32) (int64, error)
	UpdateGroundStateFn             func(ctx context.Context, session int32, callsign string, state *string, bay string, version *int32) (int64, error)
	UpdateClearedFlagFn             func(ctx context.Context, session int32, callsign string, cleared bool, bay string, version *int32) (int64, error)
	UpdateAircraftPositionFn        func(ctx context.Context, session int32, callsign string, lat *float64, lon *float64, alt *int32, bay string, version *int32) (int64, error)
	UpdateAircraftPositionAndBayFn  func(ctx context.Context, session int32, callsign string, lat *float64, lon *float64, alt *int32, bay string, sequence int32, version int32) (int64, error)
	UpdateBayFn                     func(ctx context.Context, session int32, callsign string, bay string, version *int32) (int64, error)
	UpdateHeadingFn                 func(ctx context.Context, session int32, callsign string, heading *int32, version *int32) (int64, error)
	UpdateStandFn                   func(ctx context.Context, session int32, callsign string, stand *string, version *int32) (int64, error)
	UpdateRunwayFn                  func(ctx context.Context, session int32, callsign string, runway *string, version *int32) (int64, error)
	UpdateStartReqFn                func(ctx context.Context, session int32, callsign string, startReq bool, version *int32) (int64, error)
	UpdateMarkedFn                  func(ctx context.Context, session int32, callsign string, marked bool, version *int32) (int64, error)
	UpdateRunwayClearanceFn         func(ctx context.Context, session int32, callsign string) (int64, error)
	UpdateRunwayConfirmationFn      func(ctx context.Context, session int32, callsign string) (int64, error)
	ArrivalRunwayConfirmationFn     func(ctx context.Context, session int32, callsign string) (int64, error)
	ResetRunwayClearanceFn          func(ctx context.Context, session int32, callsign string) (int64, error)
	SetRwyArrRunwayStatusOnEntryFn  func(ctx context.Context, session int32, callsign string) (int64, error)
	UpdateRegistrationFn            func(ctx context.Context, session int32, callsign string, registration string) error
	UpdateTrackingControllerFn      func(ctx context.Context, session int32, callsign string, trackingController string) (int64, error)
	SetOwnerFn                      func(ctx context.Context, session int32, callsign string, owner *string, version int32) (int64, error)
	SetRouteStateFn                 func(ctx context.Context, session int32, callsign string, nextOwners []string, nextDisplay *models.NextDisplay, routeSectors []string) error
	SetNextControllerSelectionFn    func(ctx context.Context, session int32, callsign, owner, sector string, nextOwners []string, nextDisplay *models.NextDisplay) (int64, error)
	SetPreviousOwnersFn             func(ctx context.Context, session int32, callsign string, previousOwners []string) error
	SetNextAndPreviousOwnersFn      func(ctx context.Context, session int32, callsign string, nextOwners []string, previousOwners []string) error
	GetCdmDataFn                    func(ctx context.Context, session int32) ([]*models.CdmDataRow, error)
	GetCdmDataForCallsignFn         func(ctx context.Context, session int32, callsign string) (*models.CdmData, error)
	SetCdmDataFn                    func(ctx context.Context, session int32, callsign string, data *models.CdmData) (int64, error)
	AcknowledgeCdmMilestoneFn       func(ctx context.Context, session int32, callsign string, milestone string, value string) (int64, error)
	UpdateArrivalETAFn              func(ctx context.Context, session int32, callsign string, eta models.ArrivalETA) (int64, error)
	ClearArrivalETAFn               func(ctx context.Context, session int32, callsign string) (int64, error)
	UpdateReleasePointFn            func(ctx context.Context, session int32, callsign string, releasePoint *string) (int64, error)
	AppendUnexpectedChangeFieldFn   func(ctx context.Context, session int32, callsign string, fieldName string) error
	RemoveUnexpectedChangeFieldFn   func(ctx context.Context, session int32, callsign string, fieldName string) error
	AppendControllerModifiedFieldFn func(ctx context.Context, session int32, callsign string, fieldName string) error
	MarkEuroscopeSeenFn             func(ctx context.Context, session int32, callsign string) error
	ClearEuroscopeSeenFn            func(ctx context.Context, session int32, callsign string) error
	UpdateVatsimSourceFn            func(ctx context.Context, session int32, callsign string, source models.VatsimStripSource) (int64, error)
	SetPdcDataFn                    func(ctx context.Context, session int32, callsign string, data *models.PdcData) error
	SetPdcRequestedFn               func(ctx context.Context, session int32, callsign string, pdcState string, pdcRequestedAt *time.Time, pdcRequestRemarks *string) error
	SetPdcMessageSentFn             func(ctx context.Context, session int32, callsign string, pdcState string, pdcMessageSequence *int32, pdcMessageSent *time.Time) error
	UpdatePdcStatusFn               func(ctx context.Context, session int32, callsign string, pdcState string) error
	UpdateIFRManualFPLFieldsFn      func(ctx context.Context, session int32, callsign string, destination string, sid *string, assignedSquawk *string, eobt *string, aircraftType *string, requestedAltitude *int32, route *string, stand *string, runway *string) (int64, error)
	UpdateVFRManualFPLFieldsFn      func(ctx context.Context, session int32, callsign string, aircraftType *string, personsOnBoard *int32, assignedSquawk string, fplType *string, language *string, remarks *string, bay string) (int64, error)
	SetHasFPFn                      func(ctx context.Context, session int32, callsign string, hasFP bool) error
	SetValidationStatusFn           func(ctx context.Context, session int32, callsign string, status *models.ValidationStatus) error
	AcknowledgeValidationStatusFn   func(ctx context.Context, session int32, callsign string, activationKey, requestingPosition string) (int64, error)
	ClearValidationStatusFn         func(ctx context.Context, session int32, callsign string) error
	WithTxFn                        func(tx pgx.Tx) repository.StripRepository
}

func (m *MockStripRepository) CommitTrackedStripAssumption(ctx context.Context, session int32, strip *models.Strip, coordination *models.Coordination, owner string, next, previous []string) (bool, error) {
	return m.CommitStripAssumption(ctx, session, strip, coordination, owner, next, previous)
}

func (m *MockStripRepository) CommitStripAssumption(ctx context.Context, session int32, strip *models.Strip, coordination *models.Coordination, owner string, next, previous []string) (bool, error) {
	if m.CommitStripAssumptionFn == nil { panic("unexpected call to MockStripRepository.CommitStripAssumption") }
	return m.CommitStripAssumptionFn(ctx, session, strip, coordination, owner, next, previous)
}

// WithTx returns a transaction-bound repository in production. The mock has
// no database state, so callers can either inject a transaction-specific mock
// or continue using this instance.
func (m *MockStripRepository) WithTx(tx pgx.Tx) repository.StripRepository {
	if m.WithTxFn != nil {
		return m.WithTxFn(tx)
	}
	return m
}

func (m *MockStripRepository) Create(ctx context.Context, strip *models.Strip) error {
	if m.CreateFn == nil {
		panic("unexpected call to MockStripRepository.Create")
	}
	return m.CreateFn(ctx, strip)
}

func (m *MockStripRepository) GetByCallsign(ctx context.Context, session int32, callsign string) (*models.Strip, error) {
	if m.GetByCallsignFn == nil {
		panic("unexpected call to MockStripRepository.GetByCallsign")
	}
	return m.GetByCallsignFn(ctx, session, callsign)
}

func (m *MockStripRepository) LockByCallsign(ctx context.Context, session int32, callsign string) (*models.Strip, error) {
	if m.LockByCallsignFn == nil {
		panic("unexpected call to MockStripRepository.LockByCallsign")
	}
	return m.LockByCallsignFn(ctx, session, callsign)
}

func (m *MockStripRepository) List(ctx context.Context, session int32) ([]*models.Strip, error) {
	if m.ListFn == nil {
		panic("unexpected call to MockStripRepository.List")
	}
	return m.ListFn(ctx, session)
}

func (m *MockStripRepository) Update(ctx context.Context, strip *models.Strip) (int64, error) {
	if m.UpdateFn == nil {
		panic("unexpected call to MockStripRepository.Update")
	}
	return m.UpdateFn(ctx, strip)
}

func (m *MockStripRepository) MarkEuroscopeSeen(ctx context.Context, session int32, callsign string) error {
	if m.MarkEuroscopeSeenFn != nil {
		return m.MarkEuroscopeSeenFn(ctx, session, callsign)
	}
	return nil
}

func (m *MockStripRepository) ClearEuroscopeSeen(ctx context.Context, session int32, callsign string) error {
	if m.ClearEuroscopeSeenFn != nil {
		return m.ClearEuroscopeSeenFn(ctx, session, callsign)
	}
	return nil
}

func (m *MockStripRepository) UpdateVatsimSource(ctx context.Context, session int32, callsign string, source models.VatsimStripSource) (int64, error) {
	if m.UpdateVatsimSourceFn == nil {
		panic("unexpected call to MockStripRepository.UpdateVatsimSource")
	}
	return m.UpdateVatsimSourceFn(ctx, session, callsign, source)
}

func (m *MockStripRepository) Delete(ctx context.Context, session int32, callsign string) error {
	if m.DeleteFn == nil {
		panic("unexpected call to MockStripRepository.Delete")
	}
	return m.DeleteFn(ctx, session, callsign)
}

func (m *MockStripRepository) ListByOrigin(ctx context.Context, session int32, origin string) ([]*models.Strip, error) {
	if m.ListByOriginFn == nil {
		panic("unexpected call to MockStripRepository.ListByOrigin")
	}
	strips, err := m.ListByOriginFn(ctx, session, origin)
	if err != nil {
		return nil, err
	}
	// Older CDM fixtures predate strip provenance. Treat provenance-less mock
	// strips as EuroScope observations; tests that model VATSIM records set
	// VatsimSeenAt explicitly and remain unconnected unless they also set
	// EuroscopeSeenAt.
	for _, strip := range strips {
		if strip != nil && strip.VatsimSeenAt == nil && strip.EuroscopeSeenAt == nil {
			seenAt := time.Now()
			strip.EuroscopeSeenAt = &seenAt
		}
	}
	return strips, nil
}

func (m *MockStripRepository) GetBay(ctx context.Context, session int32, callsign string) (string, error) {
	if m.GetBayFn == nil {
		panic("unexpected call to MockStripRepository.GetBay")
	}
	return m.GetBayFn(ctx, session, callsign)
}

func (m *MockStripRepository) UpdateSequence(ctx context.Context, session int32, callsign string, sequence int32) (int64, error) {
	if m.UpdateSequenceFn == nil {
		panic("unexpected call to MockStripRepository.UpdateSequence")
	}
	return m.UpdateSequenceFn(ctx, session, callsign, sequence)
}

func (m *MockStripRepository) HideAcceptedAirborneStrip(ctx context.Context, session int32, observed *models.Strip, owner, targetBay string, spacing int32) (*models.Strip, error) {
	if m.HideAcceptedAirborneStripFn == nil {
		panic("unexpected call to MockStripRepository.HideAcceptedAirborneStrip")
	}
	return m.HideAcceptedAirborneStripFn(ctx, session, observed, owner, targetBay, spacing)
}

func (m *MockStripRepository) UpdateBayAndSequence(ctx context.Context, session int32, callsign string, bay string, sequence int32) (int64, error) {
	if m.UpdateBayAndSequenceFn == nil {
		panic("unexpected call to MockStripRepository.UpdateBayAndSequence")
	}
	return m.UpdateBayAndSequenceFn(ctx, session, callsign, bay, sequence)
}

func (m *MockStripRepository) UpdateSequenceBulk(ctx context.Context, session int32, callsigns []string, sequences []int32) error {
	if m.UpdateSequenceBulkFn == nil {
		panic("unexpected call to MockStripRepository.UpdateSequenceBulk")
	}
	return m.UpdateSequenceBulkFn(ctx, session, callsigns, sequences)
}

func (m *MockStripRepository) RecalculateSequences(ctx context.Context, session int32, bay string, spacing int32) error {
	if m.RecalculateSequencesFn == nil {
		panic("unexpected call to MockStripRepository.RecalculateSequences")
	}
	return m.RecalculateSequencesFn(ctx, session, bay, spacing)
}

func (m *MockStripRepository) ListSequences(ctx context.Context, session int32, bay string) ([]*models.StripSequence, error) {
	if m.ListSequencesFn == nil {
		panic("unexpected call to MockStripRepository.ListSequences")
	}
	return m.ListSequencesFn(ctx, session, bay)
}

func (m *MockStripRepository) GetSequence(ctx context.Context, session int32, callsign string, bay string) (int32, error) {
	if m.GetSequenceFn == nil {
		panic("unexpected call to MockStripRepository.GetSequence")
	}
	return m.GetSequenceFn(ctx, session, callsign, bay)
}

func (m *MockStripRepository) GetMaxSequenceInBay(ctx context.Context, session int32, bay string) (int32, error) {
	if m.GetMaxSequenceInBayFn == nil {
		panic("unexpected call to MockStripRepository.GetMaxSequenceInBay")
	}
	return m.GetMaxSequenceInBayFn(ctx, session, bay)
}

func (m *MockStripRepository) GetMinSequenceInBay(ctx context.Context, session int32, bay string) (int32, error) {
	if m.GetMinSequenceInBayFn == nil {
		panic("unexpected call to MockStripRepository.GetMinSequenceInBay")
	}
	return m.GetMinSequenceInBayFn(ctx, session, bay)
}

func (m *MockStripRepository) GetNextSequence(ctx context.Context, session int32, bay string, sequence int32) (int32, error) {
	if m.GetNextSequenceFn == nil {
		panic("unexpected call to MockStripRepository.GetNextSequence")
	}
	return m.GetNextSequenceFn(ctx, session, bay, sequence)
}

func (m *MockStripRepository) GetPrevSequence(ctx context.Context, session int32, bay string, sequence int32, excludeCallsign string) (int32, error) {
	if m.GetPrevSequenceFn == nil {
		panic("unexpected call to MockStripRepository.GetPrevSequence")
	}
	return m.GetPrevSequenceFn(ctx, session, bay, sequence, excludeCallsign)
}

func (m *MockStripRepository) UpdateSquawk(ctx context.Context, session int32, callsign string, squawk *string, version *int32) (int64, error) {
	if m.UpdateSquawkFn == nil {
		panic("unexpected call to MockStripRepository.UpdateSquawk")
	}
	return m.UpdateSquawkFn(ctx, session, callsign, squawk, version)
}

func (m *MockStripRepository) UpdateAssignedSquawk(ctx context.Context, session int32, callsign string, assignedSquawk *string, version *int32) (int64, error) {
	if m.UpdateAssignedSquawkFn == nil {
		panic("unexpected call to MockStripRepository.UpdateAssignedSquawk")
	}
	return m.UpdateAssignedSquawkFn(ctx, session, callsign, assignedSquawk, version)
}

func (m *MockStripRepository) UpdateHold(ctx context.Context, session int32, callsign string, hold string, holdType string, holdEat string, version *int32) (int64, error) {
	if m.UpdateHoldFn == nil {
		panic("unexpected call to MockStripRepository.UpdateHold")
	}
	return m.UpdateHoldFn(ctx, session, callsign, hold, holdType, holdEat, version)
}

func (m *MockStripRepository) UpdateClearedAltitude(ctx context.Context, session int32, callsign string, altitude *int32, version *int32) (int64, error) {
	if m.UpdateClearedAltitudeFn == nil {
		panic("unexpected call to MockStripRepository.UpdateClearedAltitude")
	}
	return m.UpdateClearedAltitudeFn(ctx, session, callsign, altitude, version)
}

func (m *MockStripRepository) UpdateRequestedAltitude(ctx context.Context, session int32, callsign string, altitude *int32, version *int32) (int64, error) {
	if m.UpdateRequestedAltitudeFn == nil {
		panic("unexpected call to MockStripRepository.UpdateRequestedAltitude")
	}
	return m.UpdateRequestedAltitudeFn(ctx, session, callsign, altitude, version)
}

func (m *MockStripRepository) UpdateCommunicationType(ctx context.Context, session int32, callsign string, commType *string, version *int32) (int64, error) {
	if m.UpdateCommunicationTypeFn == nil {
		panic("unexpected call to MockStripRepository.UpdateCommunicationType")
	}
	return m.UpdateCommunicationTypeFn(ctx, session, callsign, commType, version)
}

func (m *MockStripRepository) UpdateGroundState(ctx context.Context, session int32, callsign string, state *string, bay string, version *int32) (int64, error) {
	if m.UpdateGroundStateFn == nil {
		panic("unexpected call to MockStripRepository.UpdateGroundState")
	}
	return m.UpdateGroundStateFn(ctx, session, callsign, state, bay, version)
}

func (m *MockStripRepository) UpdateClearedFlag(ctx context.Context, session int32, callsign string, cleared bool, bay string, version *int32) (int64, error) {
	if m.UpdateClearedFlagFn == nil {
		panic("unexpected call to MockStripRepository.UpdateClearedFlag")
	}
	return m.UpdateClearedFlagFn(ctx, session, callsign, cleared, bay, version)
}

func (m *MockStripRepository) UpdateAircraftPosition(ctx context.Context, session int32, callsign string, lat *float64, lon *float64, alt *int32, bay string, version *int32) (int64, error) {
	if m.UpdateAircraftPositionFn == nil {
		panic("unexpected call to MockStripRepository.UpdateAircraftPosition")
	}
	return m.UpdateAircraftPositionFn(ctx, session, callsign, lat, lon, alt, bay, version)
}

func (m *MockStripRepository) UpdateAircraftPositionAndBay(ctx context.Context, session int32, callsign string, lat *float64, lon *float64, alt *int32, bay string, sequence int32, version int32) (int64, error) {
	if m.UpdateAircraftPositionAndBayFn != nil {
		return m.UpdateAircraftPositionAndBayFn(ctx, session, callsign, lat, lon, alt, bay, sequence, version)
	}
	if m.UpdateAircraftPositionFn != nil {
		return m.UpdateAircraftPositionFn(ctx, session, callsign, lat, lon, alt, bay, &version)
	}
	panic("unexpected call to MockStripRepository.UpdateAircraftPositionAndBay")
}

func (m *MockStripRepository) UpdateBay(ctx context.Context, session int32, callsign string, bay string, version *int32) (int64, error) {
	if m.UpdateBayFn == nil {
		panic("unexpected call to MockStripRepository.UpdateBay")
	}
	return m.UpdateBayFn(ctx, session, callsign, bay, version)
}

func (m *MockStripRepository) UpdateHeading(ctx context.Context, session int32, callsign string, heading *int32, version *int32) (int64, error) {
	if m.UpdateHeadingFn == nil {
		panic("unexpected call to MockStripRepository.UpdateHeading")
	}
	return m.UpdateHeadingFn(ctx, session, callsign, heading, version)
}

func (m *MockStripRepository) UpdateStand(ctx context.Context, session int32, callsign string, stand *string, version *int32) (int64, error) {
	if m.UpdateStandFn == nil {
		panic("unexpected call to MockStripRepository.UpdateStand")
	}
	return m.UpdateStandFn(ctx, session, callsign, stand, version)
}

func (m *MockStripRepository) UpdateRunway(ctx context.Context, session int32, callsign string, runway *string, version *int32) (int64, error) {
	if m.UpdateRunwayFn == nil {
		panic("unexpected call to MockStripRepository.UpdateRunway")
	}
	return m.UpdateRunwayFn(ctx, session, callsign, runway, version)
}

func (m *MockStripRepository) UpdateStartReq(ctx context.Context, session int32, callsign string, startReq bool, version *int32) (int64, error) {
	if m.UpdateStartReqFn == nil {
		panic("unexpected call to MockStripRepository.UpdateStartReq")
	}
	return m.UpdateStartReqFn(ctx, session, callsign, startReq, version)
}

func (m *MockStripRepository) UpdateMarked(ctx context.Context, session int32, callsign string, marked bool, version *int32) (int64, error) {
	if m.UpdateMarkedFn == nil {
		panic("unexpected call to MockStripRepository.UpdateMarked")
	}
	return m.UpdateMarkedFn(ctx, session, callsign, marked, version)
}

func (m *MockStripRepository) UpdateRunwayClearance(ctx context.Context, session int32, callsign string) (int64, error) {
	if m.UpdateRunwayClearanceFn == nil {
		panic("unexpected call to MockStripRepository.UpdateRunwayClearance")
	}
	return m.UpdateRunwayClearanceFn(ctx, session, callsign)
}

func (m *MockStripRepository) UpdateRunwayConfirmation(ctx context.Context, session int32, callsign string) (int64, error) {
	if m.UpdateRunwayConfirmationFn == nil {
		panic("unexpected call to MockStripRepository.UpdateRunwayConfirmation")
	}
	return m.UpdateRunwayConfirmationFn(ctx, session, callsign)
}

func (m *MockStripRepository) UpdateArrivalRunwayConfirmation(ctx context.Context, session int32, callsign string) (int64, error) {
	if m.ArrivalRunwayConfirmationFn == nil {
		panic("unexpected call to MockStripRepository.UpdateArrivalRunwayConfirmation")
	}
	return m.ArrivalRunwayConfirmationFn(ctx, session, callsign)
}

func (m *MockStripRepository) ResetRunwayClearance(ctx context.Context, session int32, callsign string) (int64, error) {
	if m.ResetRunwayClearanceFn == nil {
		panic("unexpected call to MockStripRepository.ResetRunwayClearance")
	}
	return m.ResetRunwayClearanceFn(ctx, session, callsign)
}

func (m *MockStripRepository) SetRwyArrRunwayStatusOnEntry(ctx context.Context, session int32, callsign string) (int64, error) {
	if m.SetRwyArrRunwayStatusOnEntryFn == nil {
		panic("unexpected call to MockStripRepository.SetRwyArrRunwayStatusOnEntry")
	}
	return m.SetRwyArrRunwayStatusOnEntryFn(ctx, session, callsign)
}

func (m *MockStripRepository) UpdateRegistration(ctx context.Context, session int32, callsign string, registration string) error {
	if m.UpdateRegistrationFn == nil {
		panic("unexpected call to MockStripRepository.UpdateRegistration")
	}
	return m.UpdateRegistrationFn(ctx, session, callsign, registration)
}

func (m *MockStripRepository) UpdateTrackingController(ctx context.Context, session int32, callsign string, trackingController string) (int64, error) {
	if m.UpdateTrackingControllerFn == nil {
		panic("unexpected call to MockStripRepository.UpdateTrackingController")
	}
	return m.UpdateTrackingControllerFn(ctx, session, callsign, trackingController)
}

func (m *MockStripRepository) SetOwner(ctx context.Context, session int32, callsign string, owner *string, version int32) (int64, error) {
	if m.SetOwnerFn == nil {
		panic("unexpected call to MockStripRepository.SetOwner")
	}
	return m.SetOwnerFn(ctx, session, callsign, owner, version)
}

func (m *MockStripRepository) SetRouteState(ctx context.Context, session int32, callsign string, nextOwners []string, nextDisplay *models.NextDisplay, routeSectors []string) error {
	if m.SetRouteStateFn == nil {
		panic("unexpected call to MockStripRepository.SetRouteState")
	}
	return m.SetRouteStateFn(ctx, session, callsign, nextOwners, nextDisplay, routeSectors)
}

func (m *MockStripRepository) SetPreviousOwners(ctx context.Context, session int32, callsign string, previousOwners []string) error {
	if m.SetPreviousOwnersFn == nil {
		panic("unexpected call to MockStripRepository.SetPreviousOwners")
	}
	return m.SetPreviousOwnersFn(ctx, session, callsign, previousOwners)
}

func (m *MockStripRepository) SetNextControllerSelection(ctx context.Context, session int32, callsign, owner, sector string, nextOwners []string, nextDisplay *models.NextDisplay) (int64, error) {
	if m.SetNextControllerSelectionFn == nil {
		panic("unexpected call to MockStripRepository.SetNextControllerSelection")
	}
	return m.SetNextControllerSelectionFn(ctx, session, callsign, owner, sector, nextOwners, nextDisplay)
}

func (m *MockStripRepository) SetNextAndPreviousOwners(ctx context.Context, session int32, callsign string, nextOwners []string, previousOwners []string) error {
	if m.SetNextAndPreviousOwnersFn == nil {
		panic("unexpected call to MockStripRepository.SetNextAndPreviousOwners")
	}
	return m.SetNextAndPreviousOwnersFn(ctx, session, callsign, nextOwners, previousOwners)
}

func (m *MockStripRepository) GetCdmData(ctx context.Context, session int32) ([]*models.CdmDataRow, error) {
	if m.GetCdmDataFn == nil {
		panic("unexpected call to MockStripRepository.GetCdmData")
	}
	return m.GetCdmDataFn(ctx, session)
}

func (m *MockStripRepository) GetCdmDataForCallsign(ctx context.Context, session int32, callsign string) (*models.CdmData, error) {
	if m.GetCdmDataForCallsignFn == nil {
		panic("unexpected call to MockStripRepository.GetCdmDataForCallsign")
	}
	return m.GetCdmDataForCallsignFn(ctx, session, callsign)
}

func (m *MockStripRepository) SetCdmData(ctx context.Context, session int32, callsign string, data *models.CdmData) (int64, error) {
	if m.SetCdmDataFn == nil {
		panic("unexpected call to MockStripRepository.SetCdmData")
	}
	return m.SetCdmDataFn(ctx, session, callsign, data)
}

func (m *MockStripRepository) AcknowledgeCdmMilestone(ctx context.Context, session int32, callsign string, milestone string, value string) (int64, error) {
	if m.AcknowledgeCdmMilestoneFn == nil {
		panic("unexpected call to MockStripRepository.AcknowledgeCdmMilestone")
	}
	return m.AcknowledgeCdmMilestoneFn(ctx, session, callsign, milestone, value)
}

func (m *MockStripRepository) TryLockByCallsign(context.Context, int32, string) (*models.Strip, error) {
	panic("unexpected call to MockStripRepository.TryLockByCallsign")
}

func (m *MockStripRepository) ArrivalETARevision(context.Context, int32) (int64, error) {
	panic("unexpected call to MockStripRepository.ArrivalETARevision")
}

func (m *MockStripRepository) LockArrivalETARevision(context.Context, int32) (int64, error) {
	panic("unexpected call to MockStripRepository.LockArrivalETARevision")
}

func (m *MockStripRepository) UpdateFallbackArrivalETA(context.Context, int32, string, *models.ArrivalETA, time.Time) (*models.ArrivalETA, bool, error) {
	panic("unexpected call to MockStripRepository.UpdateFallbackArrivalETA")
}

func (m *MockStripRepository) UpdateArrivalETA(ctx context.Context, session int32, callsign string, eta models.ArrivalETA) (int64, error) {
	if m.UpdateArrivalETAFn == nil {
		panic("unexpected call to MockStripRepository.UpdateArrivalETA")
	}
	return m.UpdateArrivalETAFn(ctx, session, callsign, eta)
}

func (m *MockStripRepository) ClearArrivalETA(ctx context.Context, session int32, callsign string) (int64, error) {
	if m.ClearArrivalETAFn == nil {
		panic("unexpected call to MockStripRepository.ClearArrivalETA")
	}
	return m.ClearArrivalETAFn(ctx, session, callsign)
}

func (m *MockStripRepository) UpdateReleasePoint(ctx context.Context, session int32, callsign string, releasePoint *string) (int64, error) {
	if m.UpdateReleasePointFn == nil {
		panic("unexpected call to MockStripRepository.UpdateReleasePoint")
	}
	return m.UpdateReleasePointFn(ctx, session, callsign, releasePoint)
}

func (m *MockStripRepository) AppendUnexpectedChangeField(ctx context.Context, session int32, callsign string, fieldName string) error {
	if m.AppendUnexpectedChangeFieldFn == nil {
		panic("unexpected call to MockStripRepository.AppendUnexpectedChangeField")
	}
	return m.AppendUnexpectedChangeFieldFn(ctx, session, callsign, fieldName)
}

func (m *MockStripRepository) RemoveUnexpectedChangeField(ctx context.Context, session int32, callsign string, fieldName string) error {
	if m.RemoveUnexpectedChangeFieldFn == nil {
		panic("unexpected call to MockStripRepository.RemoveUnexpectedChangeField")
	}
	return m.RemoveUnexpectedChangeFieldFn(ctx, session, callsign, fieldName)
}

func (m *MockStripRepository) AppendControllerModifiedField(ctx context.Context, session int32, callsign string, fieldName string) error {
	if m.AppendControllerModifiedFieldFn == nil {
		panic("unexpected call to MockStripRepository.AppendControllerModifiedField")
	}
	return m.AppendControllerModifiedFieldFn(ctx, session, callsign, fieldName)
}

func (m *MockStripRepository) SetPdcRequested(ctx context.Context, session int32, callsign string, pdcState string, pdcRequestedAt *time.Time, pdcRequestRemarks *string) error {
	if m.SetPdcRequestedFn == nil {
		panic("unexpected call to MockStripRepository.SetPdcRequested")
	}
	return m.SetPdcRequestedFn(ctx, session, callsign, pdcState, pdcRequestedAt, pdcRequestRemarks)
}

func (m *MockStripRepository) SetPdcData(ctx context.Context, session int32, callsign string, data *models.PdcData) error {
	if m.SetPdcDataFn == nil {
		panic("unexpected call to MockStripRepository.SetPdcData")
	}
	return m.SetPdcDataFn(ctx, session, callsign, data)
}

func (m *MockStripRepository) SetPdcMessageSent(ctx context.Context, session int32, callsign string, pdcState string, pdcMessageSequence *int32, pdcMessageSent *time.Time) error {
	if m.SetPdcMessageSentFn == nil {
		panic("unexpected call to MockStripRepository.SetPdcMessageSent")
	}
	return m.SetPdcMessageSentFn(ctx, session, callsign, pdcState, pdcMessageSequence, pdcMessageSent)
}

func (m *MockStripRepository) UpdatePdcStatus(ctx context.Context, session int32, callsign string, pdcState string) error {
	if m.UpdatePdcStatusFn == nil {
		panic("unexpected call to MockStripRepository.UpdatePdcStatus")
	}
	return m.UpdatePdcStatusFn(ctx, session, callsign, pdcState)
}

func (m *MockStripRepository) UpdateIFRManualFPLFields(ctx context.Context, session int32, callsign string, destination string, sid *string, assignedSquawk *string, eobt *string, aircraftType *string, requestedAltitude *int32, route *string, stand *string, runway *string) (int64, error) {
	if m.UpdateIFRManualFPLFieldsFn == nil {
		panic("unexpected call to MockStripRepository.UpdateIFRManualFPLFields")
	}
	return m.UpdateIFRManualFPLFieldsFn(ctx, session, callsign, destination, sid, assignedSquawk, eobt, aircraftType, requestedAltitude, route, stand, runway)
}

func (m *MockStripRepository) UpdateVFRManualFPLFields(ctx context.Context, session int32, callsign string, aircraftType *string, personsOnBoard *int32, assignedSquawk string, fplType *string, language *string, remarks *string, bay string) (int64, error) {
	if m.UpdateVFRManualFPLFieldsFn == nil {
		panic("unexpected call to MockStripRepository.UpdateVFRManualFPLFields")
	}
	return m.UpdateVFRManualFPLFieldsFn(ctx, session, callsign, aircraftType, personsOnBoard, assignedSquawk, fplType, language, remarks, bay)
}

func (m *MockStripRepository) SetHasFP(ctx context.Context, session int32, callsign string, hasFP bool) error {
	if m.SetHasFPFn != nil {
		return m.SetHasFPFn(ctx, session, callsign, hasFP)
	}
	return nil
}

func (m *MockStripRepository) SetValidationStatus(ctx context.Context, session int32, callsign string, status *models.ValidationStatus) error {
	if m.SetValidationStatusFn == nil {
		panic("unexpected call to MockStripRepository.SetValidationStatus")
	}
	return m.SetValidationStatusFn(ctx, session, callsign, status)
}

func (m *MockStripRepository) CompareAndSetStandValidation(context.Context, int32, string, models.StandValidationUpdate) (bool, error) {
	panic("unexpected call to MockStripRepository.CompareAndSetStandValidation")
}

func (m *MockStripRepository) AcknowledgeValidationStatus(ctx context.Context, session int32, callsign string, activationKey, requestingPosition string) (int64, error) {
	if m.AcknowledgeValidationStatusFn == nil {
		panic("unexpected call to MockStripRepository.AcknowledgeValidationStatus")
	}
	return m.AcknowledgeValidationStatusFn(ctx, session, callsign, activationKey, requestingPosition)
}

func (m *MockStripRepository) ClearValidationStatus(ctx context.Context, session int32, callsign string) error {
	if m.ClearValidationStatusFn == nil {
		panic("unexpected call to MockStripRepository.ClearValidationStatus")
	}
	return m.ClearValidationStatusFn(ctx, session, callsign)
}

func (m *MockStripRepository) UpdateFsScratchPad(ctx context.Context, session int32, callsign, text string) (int64, error) {
	if m.UpdateFsScratchPadFn == nil {
		panic("unexpected call to MockStripRepository.UpdateFsScratchPad")
	}
	return m.UpdateFsScratchPadFn(ctx, session, callsign, text)
}
