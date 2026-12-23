package frontend

import (
	"context"
	"testing"

	"FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	"FlightStrips/internal/testutil"
	frontendEvents "FlightStrips/pkg/events/frontend"
	pkgModels "FlightStrips/pkg/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type recordingStripUpdatePublisher struct {
	session  int32
	callsign string
	calls    int
}

func (p *recordingStripUpdatePublisher) SendStripUpdate(session int32, callsign string) {
	p.session = session
	p.callsign = callsign
	p.calls++
}

type stripUpdateStoreFake struct {
	getByCallsignFn                 func(ctx context.Context, session int32, callsign string) (*models.Strip, error)
	appendControllerModifiedFieldFn func(ctx context.Context, session int32, callsign string, fieldName string) error
	updateRunwayFn                  func(ctx context.Context, session int32, callsign string, runway *string, version *int32) (int64, error)
}

func (f *stripUpdateStoreFake) GetByCallsign(ctx context.Context, session int32, callsign string) (*models.Strip, error) {
	if f.getByCallsignFn == nil {
		panic("unexpected call to stripUpdateStoreFake.GetByCallsign")
	}
	return f.getByCallsignFn(ctx, session, callsign)
}

func (f *stripUpdateStoreFake) AppendControllerModifiedField(ctx context.Context, session int32, callsign string, fieldName string) error {
	if f.appendControllerModifiedFieldFn == nil {
		panic("unexpected call to stripUpdateStoreFake.AppendControllerModifiedField")
	}
	return f.appendControllerModifiedFieldFn(ctx, session, callsign, fieldName)
}

func (f *stripUpdateStoreFake) UpdateRunway(ctx context.Context, session int32, callsign string, runway *string, version *int32) (int64, error) {
	if f.updateRunwayFn == nil {
		panic("unexpected call to stripUpdateStoreFake.UpdateRunway")
	}
	return f.updateRunwayFn(ctx, session, callsign, runway, version)
}

type recordingStripUpdateEuroscopeSender struct {
	runways          []string
	clearedAltitudes []int32
	headings         []int32
}

func (s *recordingStripUpdateEuroscopeSender) SendRoute(_ int32, _ string, _ string, _ string) {}
func (s *recordingStripUpdateEuroscopeSender) SendAircraftInfoAndRemarks(_ int32, _ string, _ string, _ string, _ string) {
}
func (s *recordingStripUpdateEuroscopeSender) SendAircraftInfo(_ int32, _ string, _ string, _ string) {
}
func (s *recordingStripUpdateEuroscopeSender) SendRemarks(_ int32, _ string, _ string, _ string) {}
func (s *recordingStripUpdateEuroscopeSender) SendSid(_ int32, _ string, _ string, _ string)     {}
func (s *recordingStripUpdateEuroscopeSender) SendStand(_ int32, _ string, _ string, _ string)   {}
func (s *recordingStripUpdateEuroscopeSender) SendRunway(_ int32, _ string, _ string, runway string) {
	s.runways = append(s.runways, runway)
}
func (s *recordingStripUpdateEuroscopeSender) SendEobt(_ int32, _ string, _ string, _ string) {}
func (s *recordingStripUpdateEuroscopeSender) SendClearedAltitude(_ int32, _ string, _ string, altitude int32) {
	s.clearedAltitudes = append(s.clearedAltitudes, altitude)
}
func (s *recordingStripUpdateEuroscopeSender) SendHeading(_ int32, _ string, _ string, heading int32) {
	s.headings = append(s.headings, heading)
}

func TestFrontendStripUpdateService_RunwayChangePersistsSelectedRunway(t *testing.T) {
	ctx := context.Background()
	const session = int32(7)
	const callsign = "SAS123"
	currentRunway := "22L"
	selectedRunway := "22R"
	publisher := &recordingStripUpdatePublisher{}

	var updatedRunway *string
	var markedField string

	stripRepo := &stripUpdateStoreFake{
		getByCallsignFn: func(_ context.Context, gotSession int32, gotCallsign string) (*models.Strip, error) {
			assert.Equal(t, session, gotSession)
			assert.Equal(t, callsign, gotCallsign)
			return &models.Strip{
				Callsign: callsign,
				Session:  session,
				Bay:      shared.BAY_RWY_ARR,
				Runway:   &currentRunway,
			}, nil
		},
		updateRunwayFn: func(_ context.Context, gotSession int32, gotCallsign string, runway *string, version *int32) (int64, error) {
			assert.Equal(t, session, gotSession)
			assert.Equal(t, callsign, gotCallsign)
			assert.Nil(t, version)
			updatedRunway = runway
			return 1, nil
		},
		appendControllerModifiedFieldFn: func(_ context.Context, gotSession int32, gotCallsign string, field string) error {
			assert.Equal(t, session, gotSession)
			assert.Equal(t, callsign, gotCallsign)
			markedField = field
			return nil
		},
	}

	service := NewFrontendStripUpdateService(
		stripRepo,
		nil,
		&testutil.MockEuroscopeHub{},
		nil,
		nil,
		nil,
		nil,
		publisher,
		nil,
	)

	err := service.UpdateStrip(ctx, FrontendStripUpdateRequest{
		Session:  session,
		Cid:      "123456",
		Position: "EKCH_CL_DEL",
		Event: frontendEvents.UpdateStripDataEvent{
			Callsign: callsign,
			Runway:   &selectedRunway,
		},
	})
	require.NoError(t, err)

	require.NotNil(t, updatedRunway)
	assert.Equal(t, selectedRunway, *updatedRunway)
	assert.Equal(t, "runway", markedField)
	assert.Equal(t, 1, publisher.calls)
	assert.Equal(t, callsign, publisher.callsign)
}

func TestFrontendStripUpdateService_EobtChangeTriggersCdmRecalculation(t *testing.T) {
	ctx := context.Background()
	const session = int32(7)
	const callsign = "SAS123"
	currentEobt := "1000"
	updatedEobt := "1015"
	tobt := "1020"
	tsat := "1030"
	ctot := "1040"

	var handledEobt string

	stripRepo := &stripUpdateStoreFake{
		getByCallsignFn: func(_ context.Context, gotSession int32, gotCallsign string) (*models.Strip, error) {
			assert.Equal(t, session, gotSession)
			assert.Equal(t, callsign, gotCallsign)
			return &models.Strip{
				Callsign: callsign,
				Session:  session,
				Origin:   "EKCH",
				CdmData: &models.CdmData{
					Eobt: &currentEobt,
					Tobt: &tobt,
					Tsat: &tsat,
					Ctot: &ctot,
				},
			}, nil
		},
	}

	cdmService := &recordingCdmService{
		handleEobtUpdateFn: func(_ context.Context, gotSession int32, gotCallsign string, eobt string, sourcePosition string, sourceRole string) error {
			assert.Equal(t, session, gotSession)
			assert.Equal(t, callsign, gotCallsign)
			assert.Equal(t, "EKCH_CL_DEL", sourcePosition)
			assert.Equal(t, "ATC", sourceRole)
			handledEobt = eobt
			return nil
		},
	}
	euroscopeHub := &testutil.MockEuroscopeHub{}
	publisher := &recordingStripUpdatePublisher{}

	service := NewFrontendStripUpdateService(
		stripRepo,
		nil,
		euroscopeHub,
		cdmService,
		nil,
		nil,
		nil,
		publisher,
		nil,
	)

	err := service.UpdateStrip(ctx, FrontendStripUpdateRequest{
		Session:  session,
		Cid:      "123456",
		Position: "EKCH_CL_DEL",
		Event: frontendEvents.UpdateStripDataEvent{
			Callsign: callsign,
			Eobt:     &updatedEobt,
		},
	})
	require.NoError(t, err)

	assert.Equal(t, updatedEobt, handledEobt)
	require.Len(t, euroscopeHub.Eobts, 1)
	assert.Equal(t, session, euroscopeHub.Eobts[0].Session)
	assert.Equal(t, "123456", euroscopeHub.Eobts[0].Cid)
	assert.Equal(t, callsign, euroscopeHub.Eobts[0].Callsign)
	assert.Equal(t, updatedEobt, euroscopeHub.Eobts[0].Eobt)
	assert.Equal(t, 1, publisher.calls)
	assert.Equal(t, session, publisher.session)
	assert.Equal(t, callsign, publisher.callsign)
}

func TestFrontendStripUpdateService_OwnerCanUpdateRemarksAndAircraftInfo(t *testing.T) {
	ctx := context.Background()
	const session = int32(7)
	const callsign = "SAS123"
	const owner = "EKCH_CL_DEL"
	currentRemarks := "REG/OYABC PBN/A1"
	currentAircraftInfo := "B738/M-SDE2FGHIWY/LB1"
	updatedRemarks := "REG/OYABC PBN/A1B1C1D1S1S2"
	updatedAircraftInfo := "B738/M-SDE2FGHIWYR/LB1"

	stripRepo := &stripUpdateStoreFake{
		getByCallsignFn: func(_ context.Context, gotSession int32, gotCallsign string) (*models.Strip, error) {
			assert.Equal(t, session, gotSession)
			assert.Equal(t, callsign, gotCallsign)
			return &models.Strip{
				Callsign:     callsign,
				Session:      session,
				Owner:        ptr(owner),
				Remarks:      &currentRemarks,
				AircraftType: &currentAircraftInfo,
			}, nil
		},
	}

	euroscopeHub := &testutil.MockEuroscopeHub{}
	service := NewFrontendStripUpdateService(
		stripRepo,
		nil,
		euroscopeHub,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
	)

	err := service.UpdateStrip(ctx, FrontendStripUpdateRequest{
		Session:  session,
		Cid:      "123456",
		Position: owner,
		Event: frontendEvents.UpdateStripDataEvent{
			Callsign: callsign,
			Remarks:  &updatedRemarks,
			Aircraft: &updatedAircraftInfo,
		},
	})
	require.NoError(t, err)

	assert.Empty(t, euroscopeHub.RemarksUpdates)
	assert.Empty(t, euroscopeHub.AircraftInfoUpdates)
	require.Len(t, euroscopeHub.AircraftInfoRemarks, 1)
	assert.Equal(t, updatedRemarks, euroscopeHub.AircraftInfoRemarks[0].Remarks)
	assert.Equal(t, updatedAircraftInfo, euroscopeHub.AircraftInfoRemarks[0].AircraftType)
	assert.Equal(t, []string{"aircraft_info_remarks"}, euroscopeHub.FlightPlanUpdateOrder)
}

func TestFrontendStripUpdateService_NonOwnerCannotUpdateRemarksOrAircraftInfo(t *testing.T) {
	ctx := context.Background()
	const session = int32(7)
	const callsign = "SAS123"
	owner := "EKCH_TWR"
	updatedRemarks := "PBN/A1"
	updatedAircraftInfo := "B738/M-SR"

	stripRepo := &stripUpdateStoreFake{
		getByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return &models.Strip{
				Callsign: callsign,
				Session:  session,
				Owner:    &owner,
			}, nil
		},
	}

	service := NewFrontendStripUpdateService(
		stripRepo,
		nil,
		&testutil.MockEuroscopeHub{},
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
	)

	err := service.UpdateStrip(ctx, FrontendStripUpdateRequest{
		Session:  session,
		Cid:      "123456",
		Position: "EKCH_CL_DEL",
		Event: frontendEvents.UpdateStripDataEvent{
			Callsign: callsign,
			Remarks:  &updatedRemarks,
			Aircraft: &updatedAircraftInfo,
		},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "non-owner")
}

func TestFrontendStripUpdateService_RunwayChangeReevaluatesDepartureValidation(t *testing.T) {
	ctx := context.Background()
	const session = int32(9)
	const callsign = "SAS123"
	currentRunway := "22L"
	selectedRunway := "04R"

	var reevaluatedCallsign string
	var reevaluatedPublish bool
	var reevaluatedForce bool

	stripRepo := &stripUpdateStoreFake{
		getByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return &models.Strip{
				Callsign: callsign,
				Session:  session,
				Runway:   &currentRunway,
			}, nil
		},
		updateRunwayFn: func(_ context.Context, _ int32, _ string, _ *string, _ *int32) (int64, error) {
			return 1, nil
		},
		appendControllerModifiedFieldFn: func(_ context.Context, _ int32, _ string, _ string) error {
			return nil
		},
	}

	service := NewFrontendStripUpdateService(
		stripRepo,
		nil,
		&testutil.MockEuroscopeHub{},
		nil,
		nil,
		nil,
		&stripUpdateValidationReevaluator{
			reevaluateDepartureFn: func(_ context.Context, gotSession int32, gotCallsign string, publish bool, forceReactivate bool) error {
				assert.Equal(t, session, gotSession)
				reevaluatedCallsign = gotCallsign
				reevaluatedPublish = publish
				reevaluatedForce = forceReactivate
				return nil
			},
		},
		nil,
		nil,
	)

	err := service.UpdateStrip(ctx, FrontendStripUpdateRequest{
		Session:  session,
		Cid:      "123456",
		Position: "EKCH_AA_GND",
		Event: frontendEvents.UpdateStripDataEvent{
			Callsign: callsign,
			Runway:   &selectedRunway,
		},
	})
	require.NoError(t, err)
	assert.Equal(t, callsign, reevaluatedCallsign)
	assert.True(t, reevaluatedPublish)
	assert.False(t, reevaluatedForce)
}

func TestFrontendStripUpdateService_SidChangeReevaluatesPdcInvalidValidationUsingSelectedSid(t *testing.T) {
	ctx := context.Background()
	const session = int32(8)
	const callsign = "SAS123"
	currentSid := "MIKRO"
	selectedSid := "BETUD"
	owner := "EKCH_CL_DEL"

	var markedField string
	var reevaluatedSid *string
	var reevaluatedRunways []string
	var reevaluatedPublish bool
	var reevaluatedForce bool

	stripRepo := &stripUpdateStoreFake{
		getByCallsignFn: func(_ context.Context, gotSession int32, gotCallsign string) (*models.Strip, error) {
			assert.Equal(t, session, gotSession)
			assert.Equal(t, callsign, gotCallsign)
			return &models.Strip{
				Callsign: callsign,
				Session:  session,
				Owner:    &owner,
				Sid:      &currentSid,
				PdcState: "REQUESTED_WITH_FAULTS",
			}, nil
		},
		appendControllerModifiedFieldFn: func(_ context.Context, gotSession int32, gotCallsign string, field string) error {
			assert.Equal(t, session, gotSession)
			assert.Equal(t, callsign, gotCallsign)
			markedField = field
			return nil
		},
	}

	service := NewFrontendStripUpdateService(
		stripRepo,
		&testutil.MockSessionRepository{
			GetByIDFn: func(_ context.Context, id int32) (*models.Session, error) {
				assert.Equal(t, session, id)
				return &models.Session{
					ID: id,
					ActiveRunways: pkgModels.ActiveRunways{
						DepartureRunways: []string{"22R"},
					},
				}, nil
			},
		},
		&testutil.MockEuroscopeHub{},
		nil,
		nil,
		&stripUpdateValidationReevaluator{
			reevaluateForStripFn: func(_ context.Context, gotSession int32, strip *models.Strip, activeDepartureRunways []string, publish bool, forceReactivate bool) error {
				assert.Equal(t, session, gotSession)
				reevaluatedSid = strip.Sid
				reevaluatedRunways = activeDepartureRunways
				reevaluatedPublish = publish
				reevaluatedForce = forceReactivate
				return nil
			},
		},
		nil,
		nil,
		nil,
	)

	err := service.UpdateStrip(ctx, FrontendStripUpdateRequest{
		Session:  session,
		Cid:      "123456",
		Position: owner,
		Event: frontendEvents.UpdateStripDataEvent{
			Callsign: callsign,
			Sid:      &selectedSid,
		},
	})
	require.NoError(t, err)

	assert.Equal(t, "sid", markedField)
	require.NotNil(t, reevaluatedSid)
	assert.Equal(t, selectedSid, *reevaluatedSid)
	assert.Equal(t, []string{"22R"}, reevaluatedRunways)
	assert.True(t, reevaluatedPublish)
	assert.False(t, reevaluatedForce)
}

func TestFrontendStripUpdateService_StandChangeTriggersUpdateStand(t *testing.T) {
	ctx := context.Background()
	const session = int32(11)
	const callsign = "SAS123"
	const owner = "EKCH_AA_GND"
	currentStand := ""
	selectedStand := "B12"

	var updateStandCallsign string
	var updateStandValue string
	var markedField string

	stripRepo := &stripUpdateStoreFake{
		getByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return &models.Strip{
				Callsign: callsign,
				Session:  session,
				Owner:    ptr(owner),
				Stand:    &currentStand,
			}, nil
		},
		appendControllerModifiedFieldFn: func(_ context.Context, _ int32, _ string, field string) error {
			markedField = field
			return nil
		},
	}

	stripService := &standUpdateStripService{
		updateStandFn: func(_ context.Context, _ int32, cs string, stand string) error {
			updateStandCallsign = cs
			updateStandValue = stand
			return nil
		},
	}

	service := NewFrontendStripUpdateService(
		stripRepo,
		nil,
		&testutil.MockEuroscopeHub{},
		nil,
		stripService,
		nil,
		nil,
		nil,
		nil,
	)

	err := service.UpdateStrip(ctx, FrontendStripUpdateRequest{
		Session:  session,
		Cid:      "123456",
		Position: owner,
		Event: frontendEvents.UpdateStripDataEvent{
			Callsign: callsign,
			Stand:    &selectedStand,
		},
	})
	require.NoError(t, err)

	assert.Equal(t, "stand", markedField)
	assert.Equal(t, callsign, updateStandCallsign)
	assert.Equal(t, selectedStand, updateStandValue)
}

func TestFrontendStripUpdateService_ValueMatchedRunwayAltitudeAndHeadingAreNoOps(t *testing.T) {
	ctx := context.Background()
	const session = int32(5)
	const callsign = "SAS123"
	runway := "22L"
	altitude := int32(5000)
	heading := int32(220)

	stripRepo := &stripUpdateStoreFake{
		getByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return &models.Strip{
				Callsign:        callsign,
				Session:         session,
				Runway:          ptr(runway),
				ClearedAltitude: &altitude,
				Heading:         &heading,
			}, nil
		},
	}
	sender := &recordingStripUpdateEuroscopeSender{}

	sameRunway := "22L"
	sameAltitude := int32(5000)
	sameHeading := int32(220)

	service := NewFrontendStripUpdateService(
		stripRepo,
		nil,
		sender,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
	)

	err := service.UpdateStrip(ctx, FrontendStripUpdateRequest{
		Session:  session,
		Cid:      "123456",
		Position: "EKCH_CL_DEL",
		Event: frontendEvents.UpdateStripDataEvent{
			Callsign: callsign,
			Runway:   &sameRunway,
			Altitude: &sameAltitude,
			Heading:  &sameHeading,
		},
	})
	require.NoError(t, err)
	assert.Empty(t, sender.runways)
	assert.Empty(t, sender.clearedAltitudes)
	assert.Empty(t, sender.headings)
}

func TestFrontendStripUpdateService_NilStoredAltitudeAndHeadingStillForwardExplicitZero(t *testing.T) {
	ctx := context.Background()
	const session = int32(6)
	const callsign = "SAS321"
	zero := int32(0)

	var markedFields []string

	stripRepo := &stripUpdateStoreFake{
		getByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return &models.Strip{
				Callsign: callsign,
				Session:  session,
			}, nil
		},
		appendControllerModifiedFieldFn: func(_ context.Context, _ int32, _ string, fieldName string) error {
			markedFields = append(markedFields, fieldName)
			return nil
		},
	}
	sender := &recordingStripUpdateEuroscopeSender{}

	service := NewFrontendStripUpdateService(
		stripRepo,
		nil,
		sender,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
	)

	err := service.UpdateStrip(ctx, FrontendStripUpdateRequest{
		Session:  session,
		Cid:      "123456",
		Position: "EKCH_CL_DEL",
		Event: frontendEvents.UpdateStripDataEvent{
			Callsign: callsign,
			Altitude: &zero,
			Heading:  &zero,
		},
	})
	require.NoError(t, err)
	assert.Equal(t, []int32{0}, sender.clearedAltitudes)
	assert.Equal(t, []int32{0}, sender.headings)
	assert.Equal(t, []string{"cleared_altitude", "heading"}, markedFields)
}

type routeRecalculatorFunc func(ctx context.Context, callsign string, session int32, sendUpdate bool) error

func (f routeRecalculatorFunc) UpdateRouteForStripContext(ctx context.Context, callsign string, session int32, sendUpdate bool) error {
	return f(ctx, callsign, session, sendUpdate)
}

func TestFrontendStripUpdateService_RunwayChangeRecalculatesRouteWithNewRunway(t *testing.T) {
	const session = int32(7)
	const callsign = "SAS123"
	storedRunway := "22L"
	selectedRunway := "22R"
	cachedRunway := "22L"
	state := &shared.WebsocketMessageState{ExistingStrips: map[string]*models.Strip{
		callsign: {Callsign: callsign, Session: session, Runway: &cachedRunway},
	}}
	ctx := shared.WithWebsocketMessageState(context.Background(), state)

	stripRepo := &stripUpdateStoreFake{
		getByCallsignFn: func(context.Context, int32, string) (*models.Strip, error) {
			runway := storedRunway
			return &models.Strip{Callsign: callsign, Session: session, Destination: "EKCH", Runway: &runway}, nil
		},
		updateRunwayFn: func(_ context.Context, _ int32, _ string, runway *string, _ *int32) (int64, error) {
			storedRunway = *runway
			return 1, nil
		},
		appendControllerModifiedFieldFn: func(context.Context, int32, string, string) error { return nil },
	}
	recalculations := 0
	service := NewFrontendStripUpdateService(stripRepo, nil, &testutil.MockEuroscopeHub{}, nil, nil, nil, nil, nil,
		routeRecalculatorFunc(func(ctx context.Context, gotCallsign string, gotSession int32, sendUpdate bool) error {
			recalculations++
			assert.Equal(t, callsign, gotCallsign)
			assert.Equal(t, session, gotSession)
			assert.True(t, sendUpdate, "all clients must receive the new next owner")
			assert.Equal(t, selectedRunway, storedRunway, "the runway must be stored before the route is recalculated")
			assert.Equal(t, selectedRunway, *shared.GetWebsocketMessageState(ctx).ExistingStrips[callsign].Runway)
			return nil
		}))
	update := FrontendStripUpdateRequest{
		Session: session, Cid: "123456", Position: "EKCH_A_TWR",
		Event: frontendEvents.UpdateStripDataEvent{Callsign: callsign, Runway: &selectedRunway},
	}

	require.NoError(t, service.UpdateStrip(ctx, update))
	assert.Equal(t, 1, recalculations)

	require.NoError(t, service.UpdateStrip(ctx, update))
	assert.Equal(t, 1, recalculations, "an unchanged runway must not recalculate the route")
}
