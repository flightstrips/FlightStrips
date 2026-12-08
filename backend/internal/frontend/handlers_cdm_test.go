package frontend

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"FlightStrips/internal/models"
	"FlightStrips/internal/services"
	"FlightStrips/internal/testutil"
	frontendEvents "FlightStrips/pkg/events/frontend"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type spyCdmService struct {
	session       int32
	callsign      string
	sourcePos     string
	sourceRole    string
	called        bool
	reaCalled     bool
	clxSession    int32
	clxCallsign   string
	clxTobt       string
	clxCalled     bool
	deicePlatform string
}

type spyReaService struct {
	spyCdmService
	reaCalled bool
}

func (s *spyReaService) HandleReaRequest(_ context.Context, session int32, callsign string, sourcePosition string, sourceRole string) error {
	s.reaCalled = true
	s.session, s.callsign, s.sourcePos, s.sourceRole = session, callsign, sourcePosition, sourceRole
	return nil
}

func TestHandleCdmReadyRoutesFlightPlanReaSeparately(t *testing.T) {
	service := &spyReaService{}
	client := &Client{hub: &Hub{server: &testutil.MockServer{CdmServiceVal: service}}, session: 42, position: "119.905"}
	data, err := json.Marshal(frontendEvents.CdmReadyEvent{Callsign: "SAS123", Rea: true})
	require.NoError(t, err)
	require.NoError(t, handleCdmReady(context.Background(), client, Message{Message: data}))
	assert.True(t, service.reaCalled)
	assert.False(t, service.called)
	assert.Equal(t, "119.905", service.sourcePos)
	assert.Equal(t, "SAS123", service.callsign)
}

func (s *spyCdmService) TriggerRecalculate(_ context.Context, _ int32, _ string) {
	panic("TriggerRecalculate should not be called directly from handleCdmReady")
}

func (s *spyCdmService) SyncAirportLvoFromRunwayStatus(_ context.Context, _ string, _ map[string]string) {
	panic("SyncAirportLvoFromRunwayStatus should not be called in this test")
}

func (s *spyCdmService) DeregisterMasterAirport(context.Context, string) error {
	panic("DeregisterMasterAirport should not be called in this test")
}

func (s *spyCdmService) HandleReadyRequest(_ context.Context, session int32, callsign string, sourcePosition string, sourceRole string) error {
	s.called = true
	s.session = session
	s.callsign = callsign
	s.sourcePos = sourcePosition
	s.sourceRole = sourceRole
	return nil
}

func (s *spyCdmService) HandleReaRequest(_ context.Context, session int32, callsign string, sourcePosition string, sourceRole string) error {
	s.reaCalled = true
	s.session = session
	s.callsign = callsign
	s.sourcePos = sourcePosition
	s.sourceRole = sourceRole
	return nil
}

func (s *spyCdmService) HandleEobtUpdate(_ context.Context, _ int32, _ string, _ string, _ string, _ string) error {
	panic("HandleEobtUpdate should not be called directly from handleCdmReady")
}

func (s *spyCdmService) HandleTobtUpdate(_ context.Context, _ int32, _ string, _ string, _ string, _ string) error {
	panic("HandleTobtUpdate should not be called directly from handleCdmReady")
}

func (s *spyCdmService) HandleClxTobtUpdate(_ context.Context, session int32, callsign string, tobt string, _ string, _ string) error {
	s.clxCalled = true
	s.clxSession = session
	s.clxCallsign = callsign
	s.clxTobt = tobt
	return nil
}

func (s *spyCdmService) HandleDeiceUpdate(_ context.Context, _ int32, _ string, _ string) error {
	panic("HandleDeiceUpdate should not be called directly from handleCdmReady")
}

func (s *spyCdmService) HandleDeicePlatformUpdate(_ context.Context, session int32, callsign string, platform string) error {
	s.session = session
	s.callsign = callsign
	s.deicePlatform = platform
	return nil
}

func (s *spyCdmService) HandleAsrtToggle(_ context.Context, _ int32, _ string, _ string) error {
	panic("HandleAsrtToggle should not be called directly from handleCdmReady")
}

func (s *spyCdmService) HandleTsacUpdate(_ context.Context, _ int32, _ string, _ string) error {
	panic("HandleTsacUpdate should not be called directly from handleCdmReady")
}

func (s *spyCdmService) HandleManualCtot(_ context.Context, _ int32, _ string, _ string) error {
	panic("HandleManualCtot should not be called directly from handleCdmReady")
}

func (s *spyCdmService) HandleCtotRemove(_ context.Context, _ int32, _ string) error {
	panic("HandleCtotRemove should not be called directly from handleCdmReady")
}

func (s *spyCdmService) SyncAsatForGroundState(_ context.Context, _ int32, _ string, _ string) error {
	panic("SyncAsatForGroundState should not be called directly from handleCdmReady")
}

func (s *spyCdmService) RequestBetterTobt(_ context.Context, _ int32, _ string) error {
	panic("RequestBetterTobt should not be called directly from handleCdmReady")
}

func TestHandleCdmReady_UsesOrchestrationMethod(t *testing.T) {
	cdmService := &spyCdmService{}
	server := &testutil.MockServer{
		CdmServiceVal:  cdmService,
		FrontendHubVal: &testutil.MockFrontendHub{},
	}
	hub := &Hub{server: server}
	client := &Client{hub: hub, session: 42, position: "EKCH_CL_DEL"}

	payload, err := json.Marshal(frontendEvents.CdmReadyEvent{Callsign: "SAS321"})
	require.NoError(t, err)

	err = handleCdmReady(context.Background(), client, Message{Message: payload})
	require.NoError(t, err)
	assert.True(t, cdmService.called)
	assert.Equal(t, int32(42), cdmService.session)
	assert.Equal(t, "SAS321", cdmService.callsign)
	assert.Equal(t, "EKCH_CL_DEL", cdmService.sourcePos)
	assert.Equal(t, "ATC", cdmService.sourceRole)
}

func TestHandleCdmReadyRoutesReaSeparately(t *testing.T) {
	cdmService := &spyCdmService{}
	server := &testutil.MockServer{CdmServiceVal: cdmService}
	client := &Client{hub: &Hub{server: server}, session: 42, position: "EKCH_CL_DEL"}

	payload, err := json.Marshal(frontendEvents.CdmReadyEvent{Callsign: "SAS321", Rea: true})
	require.NoError(t, err)
	require.NoError(t, handleCdmReady(context.Background(), client, Message{Message: payload}))

	assert.True(t, cdmService.reaCalled)
	assert.False(t, cdmService.called)
	assert.Equal(t, int32(42), cdmService.session)
	assert.Equal(t, "SAS321", cdmService.callsign)
	assert.Equal(t, "EKCH_CL_DEL", cdmService.sourcePos)
	assert.Equal(t, "ATC", cdmService.sourceRole)
}

func TestHandleCdmDeicePlatformUpdate_UsesOrchestrationMethod(t *testing.T) {
	cdmService := &spyCdmService{}
	server := &testutil.MockServer{
		CdmServiceVal:  cdmService,
		FrontendHubVal: &testutil.MockFrontendHub{},
	}
	hub := &Hub{server: server}
	client := &Client{hub: hub, session: 42}

	payload, err := json.Marshal(frontendEvents.CdmDeicePlatformUpdateEvent{
		Callsign: "SAS321",
		Platform: "B",
	})
	require.NoError(t, err)

	err = handleCdmDeicePlatformUpdate(context.Background(), client, Message{Message: payload})
	require.NoError(t, err)
	assert.Equal(t, int32(42), cdmService.session)
	assert.Equal(t, "SAS321", cdmService.callsign)
	assert.Equal(t, "B", cdmService.deicePlatform)
}

func TestHandleStartReq_ReportsReadyAndPersistsStartRequest(t *testing.T) {
	cdmService := &spyCdmService{}
	frontendHub := &testutil.MockFrontendHub{}
	startReqPersisted := false
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, session int32, callsign string) (*models.Strip, error) {
			assert.Equal(t, int32(42), session)
			assert.Equal(t, "SAS321", callsign)
			return &models.Strip{Session: session, Callsign: callsign}, nil
		},
		UpdateStartReqFn: func(_ context.Context, session int32, callsign string, startReq bool, _ *int32) (int64, error) {
			assert.Equal(t, int32(42), session)
			assert.Equal(t, "SAS321", callsign)
			startReqPersisted = startReq
			return 1, nil
		},
	}
	stripService := services.NewStripService(stripRepo, services.WithStripEventPublisher(frontendHub))
	server := &testutil.MockServer{CdmServiceVal: cdmService, StripRepoVal: stripRepo}
	hub := &Hub{server: server, stripService: stripService}
	client := &Client{hub: hub, session: 42, position: "EKCH_CL_DEL"}

	payload, err := json.Marshal(frontendEvents.StartReqEvent{Callsign: "SAS321", StartReq: true})
	require.NoError(t, err)
	require.NoError(t, handleStartReq(context.Background(), client, Message{Message: payload}))

	assert.True(t, cdmService.called)
	assert.Equal(t, int32(42), cdmService.session)
	assert.Equal(t, "SAS321", cdmService.callsign)
	assert.Equal(t, "EKCH_CL_DEL", cdmService.sourcePos)
	assert.True(t, startReqPersisted)
}

func TestHandleStartReq_ReportsReadyAgainWhenAlreadyActive(t *testing.T) {
	cdmService := &spyCdmService{}
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, session int32, callsign string) (*models.Strip, error) {
			return &models.Strip{Session: session, Callsign: callsign, StartReq: true}, nil
		},
	}
	stripService := services.NewStripService(stripRepo)
	server := &testutil.MockServer{CdmServiceVal: cdmService, StripRepoVal: stripRepo}
	client := &Client{hub: &Hub{server: server, stripService: stripService}, session: 42, position: "EKCH_CL_DEL"}

	payload, err := json.Marshal(frontendEvents.StartReqEvent{Callsign: "SAS321", StartReq: true})
	require.NoError(t, err)
	require.NoError(t, handleStartReq(context.Background(), client, Message{Message: payload}))

	assert.True(t, cdmService.called)
	assert.Equal(t, int32(42), cdmService.session)
	assert.Equal(t, "SAS321", cdmService.callsign)
}

func TestHandleClxUpdateTobt_UsesClxOrchestrationMethod(t *testing.T) {
	cdmService := &spyCdmService{}
	server := &testutil.MockServer{
		CdmServiceVal: cdmService,
		StripRepoVal: &testutil.MockStripRepository{
			GetByCallsignFn: func(_ context.Context, gotSession int32, gotCallsign string) (*models.Strip, error) {
				assert.Equal(t, int32(42), gotSession)
				assert.Equal(t, "SAS321", gotCallsign)
				seenAt := time.Now().UTC()
				return &models.Strip{Session: gotSession, Callsign: gotCallsign, EuroscopeSeenAt: &seenAt}, nil
			},
		},
	}
	hub := &Hub{
		server:       server,
		send:         make(chan internalMessage, 1),
		clxOverrides: make(map[int32]map[string]bool),
	}
	client := &Client{hub: hub, session: 42, position: "EKCH_SP_GND"}

	payload, err := json.Marshal(frontendEvents.ClxUpdateTobtAction{Callsign: "SAS321"})
	require.NoError(t, err)

	err = handleClxUpdateTobt(context.Background(), client, Message{Message: payload})
	require.NoError(t, err)
	assert.True(t, cdmService.clxCalled)
	assert.Equal(t, int32(42), cdmService.clxSession)
	assert.Equal(t, "SAS321", cdmService.clxCallsign)
	assert.Len(t, cdmService.clxTobt, 4)

	select {
	case sent := <-hub.send:
		_, ok := sent.message.(frontendEvents.StripUpdateEvent)
		assert.True(t, ok)
	default:
		t.Fatal("expected strip update to be queued")
	}
}
