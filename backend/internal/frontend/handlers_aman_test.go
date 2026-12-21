package frontend

import (
	"context"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/coordinationrequest"
	"FlightStrips/internal/shared"
	"FlightStrips/internal/testutil"
	"FlightStrips/pkg/events"
	frontendEvents "FlightStrips/pkg/events/frontend"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

func TestAMANHandlersMapEveryTypedCommandWithServerDerivedContext(t *testing.T) {
	now := time.Date(2026, 7, 22, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name      string
		eventType frontendEvents.EventType
		payload   string
		operation string
	}{
		{"insert_after", frontendEvents.AMANInsertFlightAfterType, `{"type":"aman.insert_flight_after","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"TARGET","after_callsign":"ANCHOR","star_family":"TESPI"}}`, "insert_after"},
		{"swap", frontendEvents.AMANSwapFlightsType, `{"type":"aman.swap_flights","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1","other_callsign":"flight-2"}}`, "swap"},
		{"move", frontendEvents.AMANMoveFlightType, `{"type":"aman.move_flight","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1","runway_group_id":"A","before_callsign":"flight-2"}}`, "move"},
		{"lock", frontendEvents.AMANLockFlightType, `{"type":"aman.lock_flight","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1"}}`, "lock"},
		{"unlock", frontendEvents.AMANUnlockFlightType, `{"type":"aman.unlock_flight","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1"}}`, "unlock"},
		{"expedite", frontendEvents.AMANExpediteFlightType, `{"type":"aman.expedite_flight","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1"}}`, "expedite"},
		{"desequence", frontendEvents.AMANDesequenceFlightType, `{"type":"aman.desequence_flight","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1"}}`, "desequence"},
		{"resume", frontendEvents.AMANResumeFlightType, `{"type":"aman.resume_flight","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1"}}`, "resume"},
		{"remove", frontendEvents.AMANRemoveFlightType, `{"type":"aman.remove_flight","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1"}}`, "remove"},
		{"holding EAT writeback", frontendEvents.AMANSetHoldingEATWritebackType, `{"type":"aman.set_holding_eat_writeback","version":1,"data":{"command_id":"command-1","expected_revision":7,"enabled":false}}`, "holding_eat_writeback"},
		{"wake_spacing", frontendEvents.AMANSetWakeSpacingType, `{"type":"aman.set_wake_spacing","version":1,"data":{"command_id":"command-1","expected_revision":7,"changes":[{"leader":"H","follower":"M","seconds":135}]}}`, "wake_spacing"},
		{"rate", frontendEvents.AMANSetRateType, `{"type":"aman.set_rate","version":1,"data":{"command_id":"command-1","expected_revision":7,"runway_group_id":"A","arrivals_per_hour":30,"effective_at":"2026-07-22T12:05:00Z"}}`, "rate"},
		{"runway selection", frontendEvents.AMANSelectRunwayGroupType, `{"type":"aman.select_runway_group","version":1,"data":{"command_id":"command-1","expected_revision":7,"runway_group_id":"A","effective_at":"2026-07-22T12:05:00Z"}}`, "runway_selection"},
		{"active runway set", frontendEvents.AMANSetActiveRunwayGroupsType, `{"type":"aman.set_active_runway_groups","version":1,"data":{"command_id":"command-1","expected_revision":7,"runway_group_ids":["A","B"]}}`, "set_active_runway_groups"},
		{"accept", frontendEvents.AMANAcceptTETAType, `{"type":"aman.accept_teta","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1"}}`, "accept"},
		{"keep", frontendEvents.AMANKeepFPLETAType, `{"type":"aman.keep_fpl_eta","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1"}}`, "keep"},
		{"manual", frontendEvents.AMANSetManualETAType, `{"type":"aman.set_manual_eta","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1","manual_eta":"2026-07-22T12:10:00Z"}}`, "manual"},
		{"reset", frontendEvents.AMANResetTETAOverrideType, `{"type":"aman.reset_teta_override","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1"}}`, "reset"},
		{"manual feeder", frontendEvents.AMANSetManualFeederETAType, `{"type":"aman.set_manual_feeder_eta","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1","feeder_eta":"2026-07-22T12:10:00Z"}}`, "manual_feeder"},
		{"reset manual feeder", frontendEvents.AMANResetManualFeederETAType, `{"type":"aman.reset_manual_feeder_eta","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1"}}`, "reset_manual_feeder"},
		{"recompute", frontendEvents.AMANRecomputeFlightType, `{"type":"aman.recompute_flight","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1"}}`, "recompute"},
		{"change runway", frontendEvents.AMANChangeRunwayType, `{"type":"aman.change_runway","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1","runway_group_id":"B"}}`, "change_runway"},
		{"go around", frontendEvents.AMANReportGoAroundType, `{"type":"aman.report_go_around","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1","detected_at":"2026-07-22T11:59:00Z"}}`, "go_around"},
		{"confirm go around", frontendEvents.AMANConfirmGoAroundType, `{"type":"aman.confirm_go_around","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1","episode_id":"flight-1/go-around/1"}}`, "confirm_go_around"},
		{"reject go around", frontendEvents.AMANRejectGoAroundType, `{"type":"aman.reject_go_around","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1","episode_id":"flight-1/go-around/1"}}`, "reject_go_around"},
		{"create GAP", frontendEvents.AMANCreateGapType, `{"type":"aman.create_gap","version":1,"data":{"command_id":"command-1","expected_revision":7,"runway_group_id":"A","start":"2026-07-22T12:05:00Z","slot_count":2,"label":"approach stop"}}`, "create_runway_gap"},
		{"remove GAP", frontendEvents.AMANRemoveGapType, `{"type":"aman.remove_gap","version":1,"data":{"command_id":"command-1","expected_revision":7,"runway_group_id":"A","gap_id":"gap-1"}}`, "remove_runway_gap"},
		{"create closure", frontendEvents.AMANCreateRunwayClosureType, `{"type":"aman.create_runway_closure","version":1,"data":{"command_id":"command-1","expected_revision":7,"runway_group_id":"A","after_callsign":"flight-1","reason":"inspection"}}`, "create_runway_closure"},
		{"remove closure", frontendEvents.AMANRemoveRunwayClosureType, `{"type":"aman.remove_runway_closure","version":1,"data":{"command_id":"command-1","expected_revision":7,"runway_group_id":"A","closure_id":"closure-1","reason":"inspection complete"}}`, "remove_runway_closure"},
		{"create capacity", frontendEvents.AMANCreateCapacityReservationType, `{"type":"aman.create_capacity_reservation","version":1,"data":{"command_id":"command-1","expected_revision":7,"runway_group_id":"A","after_callsign":"flight-1","reason":"medevac"}}`, "create_capacity_reservation"},
		{"remove capacity", frontendEvents.AMANRemoveCapacityReservationType, `{"type":"aman.remove_capacity_reservation","version":1,"data":{"command_id":"command-1","expected_revision":7,"runway_group_id":"A","reservation_id":"extra-1","reason":"released"}}`, "remove_capacity_reservation"},
		{"place at time", frontendEvents.AMANPlaceFlightAtTimeType, `{"type":"aman.place_flight_at_time","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1","runway_group_id":"A","slot_time":"2026-07-22T12:10:00Z","allow_gap":true}}`, "place_at_time"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service := &recordingAMANCommandService{}
			hub, client := newAMANCommandTestClient(service, now)
			err := hub.handlers.Handle(context.Background(), client, Message{Type: test.eventType, Message: []byte(test.payload)})
			require.NoError(t, err)
			require.Equal(t, test.operation, service.operation)
			if test.operation == "swap" {
				require.Equal(t, aman.Callsign("flight-1"), service.swap.Callsign)
				require.Equal(t, aman.Callsign("flight-2"), service.swap.OtherCallsign)
			}
			require.Equal(t, aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}, service.auth)
			require.Equal(t, "command-1", service.metadata.CommandID)
			require.Equal(t, aman.SequenceRevision(7), service.metadata.ExpectedRevision)
			require.Empty(t, client.send)
		})
	}
}

func TestAMANCoordinationTransportKeepsKindsDistinctAndReturnsFMPProjection(t *testing.T) {
	now := time.Date(2026, 7, 22, 12, 0, 0, 0, time.UTC)
	for _, payload := range []string{
		`{"type":"aman.submit_coordination_request","version":1,"data":{"command_id":"route","expected_revision":0,"callsign":"flight-1","kind":"route_direct","direct_to":"TUDLO"}}`,
		`{"type":"aman.submit_coordination_request","version":1,"data":{"command_id":"speed","expected_revision":0,"callsign":"flight-1","kind":"speed","requested":"220 KT"}}`,
	} {
		repository := &coordinationRecorder{}
		service := coordinationrequest.NewService(repository, coordinationOwner{})
		hub, client := newAMANCommandTestClient(&recordingAMANCommandService{}, now)
		hub.amanCoordination = service
		hub.handlers.Add(frontendEvents.AMANSubmitCoordinationType, handleAMANSubmitCoordination)
		require.NoError(t, hub.handlers.Handle(context.Background(), client, Message{Type: frontendEvents.AMANSubmitCoordinationType, Message: []byte(payload)}))
		require.Equal(t, "1234567", repository.request.SubmittedBy)
		event := (<-client.send).(frontendEvents.AMANCoordinationStateEvent)
		require.Equal(t, []coordinationrequest.Request{repository.request}, event.Requests)
	}
}

func TestAMANCoordinationDecisionUsesAuthoritativeControllerContext(t *testing.T) {
	now := time.Date(2026, 7, 22, 12, 0, 0, 0, time.UTC)
	request, err := coordinationrequest.New("submit", "EKCH", "flight-1", "EKCH_APP", "7654321", "EKDK_FMP", coordinationrequest.KindSpeed, coordinationrequest.Payload{Speed: &coordinationrequest.SpeedPayload{Requested: "220 KT"}}, now.Add(-time.Minute))
	require.NoError(t, err)
	repository := &coordinationRecorder{request: request}
	service := coordinationrequest.NewService(repository, coordinationOwner{})
	hub, client := newAMANCommandTestClient(&recordingAMANCommandService{}, now)
	hub.amanCoordination = service
	hub.amanRoleForPosition = func(string) string { return "EKCH_APP" }
	hub.handlers.Add(frontendEvents.AMANAcceptCoordinationType, handleAMANAcceptCoordination)
	payload := `{"type":"aman.accept_coordination_request","version":1,"data":{"command_id":"accept-1","expected_revision":1,"request_id":"coordination-request/submit"}}`

	require.NoError(t, hub.handlers.Handle(context.Background(), client, Message{Type: frontendEvents.AMANAcceptCoordinationType, Message: []byte(payload)}))
	require.Equal(t, "1234567", repository.decision.Actor)
	require.Equal(t, "EKCH_APP", repository.decision.Role)
	require.Equal(t, coordinationrequest.StateAccepted, repository.decision.AfterState)
	require.Empty(t, (<-client.send).(frontendEvents.AMANCoordinationStateEvent).Requests)
}

func TestAMANCoordinationSnapshotAuthorizesConfiguredFMPFrequency(t *testing.T) {
	now := time.Date(2026, 9, 13, 18, 51, 37, 0, time.UTC)
	request, err := coordinationrequest.New(
		"submit", "EKCH", "flight-1", "EKCH_W_APP", "7654321", "EKDK_FMP",
		coordinationrequest.KindSpeed,
		coordinationrequest.Payload{Speed: &coordinationrequest.SpeedPayload{Requested: "220 KT"}},
		now.Add(-time.Minute),
	)
	require.NoError(t, err)
	repository := &coordinationRecorder{request: request}
	hub, client := newAMANCommandTestClient(&recordingAMANCommandService{}, now)
	hub.amanCoordination = coordinationrequest.NewService(repository, coordinationOwner{})
	hub.amanRoleForPosition = nil
	hub.airports = loadEKCHSequencingConfig(t)
	client.position = "122.800"
	client.callsign = "EKDK_FMP"
	client.session = 42

	hub.sendAMANCoordinationSnapshot(context.Background(), client)
	event := (<-client.send).(frontendEvents.AMANCoordinationStateEvent)
	require.Empty(t, event.Requests)
	require.False(t, hub.hasAMANFMPAuthority(client))

	client.position = "131.04"
	client.callsign = "ALTERNATE_APP"
	hub.sendAMANCoordinationSnapshot(context.Background(), client)
	event = (<-client.send).(frontendEvents.AMANCoordinationStateEvent)
	require.Equal(t, []coordinationrequest.Request{request}, event.Requests)
	require.Equal(t, client.session, repository.snapshotSession)
	require.True(t, hub.hasAMANFMPAuthority(client))
}

type coordinationOwner struct{}

func (coordinationOwner) TrackingController(context.Context, string, coordinationrequest.Callsign) (coordinationrequest.ControllerID, error) {
	return "EKCH_APP", nil
}

type coordinationRecorder struct {
	request         coordinationrequest.Request
	decision        coordinationrequest.Decision
	snapshotSession int32
}

func (r *coordinationRecorder) Submit(_ context.Context, request coordinationrequest.Request, revision uint64) (coordinationrequest.CommitResult, error) {
	r.request = request
	return coordinationrequest.CommitResult{Request: request, Revision: revision + 1}, nil
}
func (r *coordinationRecorder) Get(context.Context, string, coordinationrequest.RequestID) (coordinationrequest.Request, error) {
	return r.request, nil
}
func (r *coordinationRecorder) Decide(_ context.Context, _ coordinationrequest.RequestID, decision coordinationrequest.Decision, revision uint64) (coordinationrequest.CommitResult, error) {
	r.decision = decision
	resolved, err := r.request.Decide(decision.CommandID, decision.Actor, decision.Role, decision.AuthoritativeRecipient, decision.AfterState, decision.Reason, decision.ReceivedAt)
	if err == nil {
		r.request = resolved
	}
	return coordinationrequest.CommitResult{Request: resolved, Revision: revision + 1}, err
}
func (r *coordinationRecorder) TransferPending(context.Context, coordinationrequest.OwnershipFact) (coordinationrequest.TransferResult, error) {
	return coordinationrequest.TransferResult{}, nil
}
func (r *coordinationRecorder) ReplayAirport(ctx context.Context, _ string) ([]coordinationrequest.Request, error) {
	r.snapshotSession = aman.SessionID(ctx)
	return []coordinationrequest.Request{r.request}, nil
}

func TestAMANActiveRunwayTransportPreservesCompleteSet(t *testing.T) {
	service := &recordingAMANCommandService{}
	hub, client := newAMANCommandTestClient(service, time.Date(2026, 7, 22, 12, 0, 0, 0, time.UTC))
	payload := `{"type":"aman.set_active_runway_groups","version":1,"data":{"command_id":"runways","expected_revision":7,"runway_group_ids":["A","B"]}}`
	require.NoError(t, hub.handlers.Handle(context.Background(), client, Message{Type: frontendEvents.AMANSetActiveRunwayGroupsType, Message: []byte(payload)}))
	require.Equal(t, []aman.RunwayGroupID{"A", "B"}, service.activeRunways.RunwayGroupIDs)
}

func TestAMANGapTransportMapsOperationalFields(t *testing.T) {
	now := time.Date(2026, 7, 22, 12, 0, 0, 0, time.UTC)
	service := &recordingAMANCommandService{}
	hub, client := newAMANCommandTestClient(service, now)
	messages := []struct {
		type_   frontendEvents.EventType
		payload string
	}{
		{frontendEvents.AMANCreateGapType, `{"type":"aman.create_gap","version":1,"data":{"command_id":"gap-create","expected_revision":7,"runway_group_id":"A","start":"2026-07-22T12:05:00Z","end":"2026-07-22T12:11:00Z","label":"approach stop"}}`},
		{frontendEvents.AMANRemoveGapType, `{"type":"aman.remove_gap","version":1,"data":{"command_id":"gap-remove","expected_revision":8,"runway_group_id":"A","gap_id":"gap-create"}}`},
		{frontendEvents.AMANPlaceFlightAtTimeType, `{"type":"aman.place_flight_at_time","version":1,"data":{"command_id":"place","expected_revision":9,"callsign":"flight-1","runway_group_id":"A","slot_time":"2026-07-22T12:08:00Z","allow_gap":true}}`},
	}
	for _, message := range messages {
		require.NoError(t, hub.handlers.Handle(context.Background(), client, Message{Type: message.type_, Message: []byte(message.payload)}))
	}
	require.Equal(t, now.Add(5*time.Minute), service.createGap.Interval.Start)
	require.Equal(t, now.Add(11*time.Minute), *service.createGap.Interval.End)
	require.Nil(t, service.createGap.Interval.SlotCount)
	require.Equal(t, "approach stop", service.createGap.Label)
	require.Equal(t, aman.RunwayGapID("gap-create"), service.removeGap.GapID)
	require.Equal(t, now.Add(8*time.Minute), service.placeAtTime.SlotTime)
	require.True(t, service.placeAtTime.AllowGap)
}

func TestAMANCapacityTransportMapsOnlyReservationFields(t *testing.T) {
	service := &recordingAMANCommandService{}
	hub, client := newAMANCommandTestClient(service, time.Date(2026, 7, 22, 12, 0, 0, 0, time.UTC))
	require.NoError(t, hub.handlers.Handle(context.Background(), client, Message{Type: frontendEvents.AMANCreateCapacityReservationType, Message: []byte(`{"type":"aman.create_capacity_reservation","version":1,"data":{"command_id":"extra-1","expected_revision":7,"runway_group_id":"A","after_callsign":"flight-1","label":"VIP","reason":"medevac"}}`)}))
	require.Equal(t, aman.CreateCapacityReservationCommand{Metadata: aman.CommandMetadata{CommandID: "extra-1", ExpectedRevision: 7}, RunwayGroupID: "A", AfterCallsign: "flight-1", Label: "VIP", Reason: "medevac"}, service.createCapacity)
	require.NoError(t, hub.handlers.Handle(context.Background(), client, Message{Type: frontendEvents.AMANRemoveCapacityReservationType, Message: []byte(`{"type":"aman.remove_capacity_reservation","version":1,"data":{"command_id":"remove-1","expected_revision":8,"runway_group_id":"A","reservation_id":"extra-1","reason":"released"}}`)}))
	require.Equal(t, aman.RemoveCapacityReservationCommand{Metadata: aman.CommandMetadata{CommandID: "remove-1", ExpectedRevision: 8}, RunwayGroupID: "A", ReservationID: "extra-1", Reason: "released"}, service.removeCapacity)
}

func TestAMANGapTransportRejectsAmbiguousMalformedAndSpoofedFields(t *testing.T) {
	now := time.Date(2026, 7, 22, 12, 0, 0, 0, time.UTC)
	payloads := []string{
		`{"type":"aman.create_gap","version":1,"data":{"command_id":"bad","expected_revision":7,"runway_group_id":"A","start":"2026-07-22T12:05:00Z","label":"stop"}}`,
		`{"type":"aman.create_gap","version":1,"data":{"command_id":"bad","expected_revision":7,"runway_group_id":"A","start":"2026-07-22T12:05:00Z","end":"2026-07-22T12:11:00Z","slot_count":2,"label":"stop"}}`,
		`{"type":"aman.create_gap","version":1,"data":{"command_id":"bad","expected_revision":7,"runway_group_id":"A","start":"2026-07-22T14:05:00+02:00","slot_count":2,"label":"stop"}}`,
		`{"type":"aman.create_gap","version":1,"data":{"command_id":"bad","expected_revision":7,"runway_group_id":"A","start":"2026-07-22T12:05:00Z","slot_count":2,"label":"stop","actor":"spoof","role":"ADMIN","airport":"ZZZZ","received_at":"2026-07-22T12:00:00Z"}}`,
	}
	for _, payload := range payloads {
		service := &recordingAMANCommandService{}
		hub, client := newAMANCommandTestClient(service, now)
		require.NoError(t, hub.handlers.Handle(context.Background(), client, Message{Type: frontendEvents.AMANCreateGapType, Message: []byte(payload)}))
		require.Empty(t, service.operation)
		require.Equal(t, string(aman.ErrorInvalidArgument), (<-client.send).(frontendEvents.AMANCommandRejectedEvent).Data.Code)
	}
}

func TestAMANPlacementTransportRequiresExplicitAllowGap(t *testing.T) {
	service := &recordingAMANCommandService{}
	hub, client := newAMANCommandTestClient(service, time.Date(2026, 7, 22, 12, 0, 0, 0, time.UTC))
	payload := `{"type":"aman.place_flight_at_time","version":1,"data":{"command_id":"bad","expected_revision":7,"callsign":"flight-1","runway_group_id":"A","slot_time":"2026-07-22T12:10:00Z"}}`
	require.NoError(t, hub.handlers.Handle(context.Background(), client, Message{Type: frontendEvents.AMANPlaceFlightAtTimeType, Message: []byte(payload)}))
	require.Empty(t, service.operation)
	require.Equal(t, string(aman.ErrorInvalidArgument), (<-client.send).(frontendEvents.AMANCommandRejectedEvent).Data.Code)
}

func TestAMANGapTransportPreservesRetryIDAndStaleRevision(t *testing.T) {
	service := &recordingAMANCommandService{execution: aman.CommandExecution{CurrentRevision: 12}, err: &aman.DomainError{Class: aman.ErrorRevisionConflict, Message: "revision changed"}}
	hub, client := newAMANCommandTestClient(service, time.Date(2026, 7, 22, 12, 0, 0, 0, time.UTC))
	payload := `{"type":"aman.place_flight_at_time","version":1,"data":{"command_id":"stable-retry-id","expected_revision":7,"callsign":"flight-1","runway_group_id":"A","slot_time":"2026-07-22T12:10:00Z","allow_gap":false}}`
	for range 2 {
		require.NoError(t, hub.handlers.Handle(context.Background(), client, Message{Type: frontendEvents.AMANPlaceFlightAtTimeType, Message: []byte(payload)}))
		rejection := (<-client.send).(frontendEvents.AMANCommandRejectedEvent)
		require.Equal(t, "stable-retry-id", rejection.Data.CommandID)
		require.Equal(t, uint64(12), rejection.Data.CurrentRevision)
		require.True(t, rejection.Data.Retryable)
	}
	require.Equal(t, 2, service.calls)
	require.Equal(t, "stable-retry-id", service.metadata.CommandID)
	require.Equal(t, aman.SequenceRevision(7), service.metadata.ExpectedRevision)
}

func TestAMANDispositionCommandsRejectClientOwnedResults(t *testing.T) {
	for _, eventType := range []frontendEvents.EventType{frontendEvents.AMANExpediteFlightType, frontendEvents.AMANDesequenceFlightType, frontendEvents.AMANResumeFlightType, frontendEvents.AMANRemoveFlightType} {
		service := &recordingAMANCommandService{}
		hub, client := newAMANCommandTestClient(service, time.Date(2026, 7, 22, 12, 0, 0, 0, time.UTC))
		payload := `{"type":"` + string(eventType) + `","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1","slot":{"time":"2026-07-22T12:10:00Z"}}}`

		require.NoError(t, hub.handlers.Handle(context.Background(), client, Message{Type: eventType, Message: []byte(payload)}))
		require.Empty(t, service.operation)
		require.Equal(t, string(aman.ErrorInvalidArgument), (<-client.send).(frontendEvents.AMANCommandRejectedEvent).Data.Code)
	}
}

func TestAMANChangeRunwayRejectsSpoofedServerContextStrictly(t *testing.T) {
	service := &recordingAMANCommandService{}
	hub, client := newAMANCommandTestClient(service, time.Date(2026, 7, 22, 12, 0, 0, 0, time.UTC))
	payload := `{"type":"aman.change_runway","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1","runway_group_id":"B","airport":"ZZZZ","actor":"spoof","role":"ADMIN","received_at":"2026-07-22T12:00:00Z"}}`
	require.NoError(t, hub.handlers.Handle(context.Background(), client, Message{Type: frontendEvents.AMANChangeRunwayType, Message: []byte(payload)}))
	require.Empty(t, service.operation)
	rejection := (<-client.send).(frontendEvents.AMANCommandRejectedEvent)
	require.Equal(t, string(aman.ErrorInvalidArgument), rejection.Data.Code)
}

func TestAMANRecomputeRejectsSpoofedContextAndClientResultsStrictly(t *testing.T) {
	for _, extra := range []string{
		`,"airport":"ZZZZ","actor":"spoof","role":"ADMIN","received_at":"2026-07-22T12:00:00Z"`,
		`,"teta":"2026-07-22T12:10:00Z"`, `,"result":{"raw_teta":"2026-07-22T12:10:00Z"}`,
		`,"before_callsign":"flight-2"`,
	} {
		service := &recordingAMANCommandService{}
		hub, client := newAMANCommandTestClient(service, time.Date(2026, 7, 22, 12, 0, 0, 0, time.UTC))
		payload := `{"type":"aman.recompute_flight","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1"` + extra + `}}`
		require.NoError(t, hub.handlers.Handle(context.Background(), client, Message{Type: frontendEvents.AMANRecomputeFlightType, Message: []byte(payload)}))
		require.Empty(t, service.operation)
		rejection := (<-client.send).(frontendEvents.AMANCommandRejectedEvent)
		require.Equal(t, string(aman.ErrorInvalidArgument), rejection.Data.Code)
		require.Equal(t, uint64(7), rejection.Data.CurrentRevision)
		require.False(t, rejection.Data.Retryable)
	}
}

func TestAMANSetManualFeederETARejectsNonUTCTimestamp(t *testing.T) {
	service := &recordingAMANCommandService{}
	hub, client := newAMANCommandTestClient(service, time.Date(2026, 7, 22, 12, 0, 0, 0, time.UTC))
	payload := `{"type":"aman.set_manual_feeder_eta","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1","feeder_eta":"2026-07-22T14:10:00+02:00"}}`

	require.NoError(t, hub.handlers.Handle(context.Background(), client, Message{Type: frontendEvents.AMANSetManualFeederETAType, Message: []byte(payload)}))
	require.Empty(t, service.operation)
	rejection := (<-client.send).(frontendEvents.AMANCommandRejectedEvent)
	require.Equal(t, string(aman.ErrorInvalidArgument), rejection.Data.Code)
	require.Contains(t, rejection.Data.Message, "RFC3339 UTC")
}

func TestAMANHandlerRejectsObserverFMPAndReadOnlyBeforeCommandService(t *testing.T) {
	tests := []struct {
		name      string
		configure func(*Hub, *Client)
		code      aman.ErrorClass
	}{
		{"unauthenticated", func(_ *Hub, client *Client) { client.user = shared.AuthenticatedUser{} }, aman.ErrorUnauthorized},
		{"observer", func(_ *Hub, client *Client) { client.readOnly = true }, aman.ErrorUnauthorized},
		{"non FMP", func(hub *Hub, _ *Client) { hub.amanRoleForPosition = func(string) string { return "EKCH_APP" } }, aman.ErrorUnauthorized},
		{"rollout read only", func(hub *Hub, _ *Client) { hub.amanMutations = false }, aman.ErrorReadOnly},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service := &recordingAMANCommandService{}
			hub, client := newAMANCommandTestClient(service, time.Date(2026, 7, 22, 12, 0, 0, 0, time.UTC))
			test.configure(hub, client)
			payload := `{"type":"aman.change_runway","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1","runway_group_id":"B"}}`
			require.NoError(t, hub.handlers.Handle(context.Background(), client, Message{Type: frontendEvents.AMANChangeRunwayType, Message: []byte(payload)}))
			require.Empty(t, service.operation)
			rejection := (<-client.send).(frontendEvents.AMANCommandRejectedEvent)
			require.Equal(t, string(test.code), rejection.Data.Code)
		})
	}
}

func TestAMANRevisionConflictUsesCommandRejectionContract(t *testing.T) {
	service := &recordingAMANCommandService{execution: aman.CommandExecution{CurrentRevision: 12}, err: &aman.DomainError{Class: aman.ErrorRevisionConflict, Message: "revision changed"}}
	hub, client := newAMANCommandTestClient(service, time.Date(2026, 7, 22, 12, 0, 0, 0, time.UTC))
	payload := `{"type":"aman.set_manual_feeder_eta","version":1,"data":{"command_id":"command-1","expected_revision":7,"callsign":"flight-1","feeder_eta":"2026-07-22T12:10:00Z"}}`

	require.NoError(t, hub.handlers.Handle(context.Background(), client, Message{Type: frontendEvents.AMANSetManualFeederETAType, Message: []byte(payload)}))
	rejection := (<-client.send).(frontendEvents.AMANCommandRejectedEvent)
	require.Equal(t, uint64(12), rejection.Data.CurrentRevision)
	require.Equal(t, string(aman.ErrorRevisionConflict), rejection.Data.Code)
	require.True(t, rejection.Data.Retryable)
}

func newAMANCommandTestClient(service aman.CommandService, now time.Time) (*Hub, *Client) {
	handlers := shared.NewMessageHandlers[frontendEvents.EventType, *Client]()
	registerAMANCommandHandlers(&handlers)
	hub := &Hub{
		server:   &testutil.MockServer{},
		handlers: handlers, amanCommandService: service,
		amanMutations: true, amanNow: func() time.Time { return now }, amanRoleForPosition: func(string) string { return "EKDK_FMP" },
	}
	token := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{"exp": float64(time.Now().Add(time.Hour).Unix())})
	client := &Client{
		hub: hub, airport: "EKCH", position: "131.040", send: make(chan events.OutgoingMessage, 4),
		closed: make(chan struct{}), user: shared.NewAuthenticatedUser("1234567", 0, token),
	}
	return hub, client
}

type recordingAMANCommandService struct {
	operation      string
	auth           aman.CommandContext
	metadata       aman.CommandMetadata
	execution      aman.CommandExecution
	err            error
	calls          int
	createGap      aman.CreateRunwayGapCommand
	removeGap      aman.RemoveRunwayGapCommand
	placeAtTime    aman.PlaceFlightAtTimeCommand
	activeRunways  aman.SetActiveRunwayGroupsCommand
	createCapacity aman.CreateCapacityReservationCommand
	removeCapacity aman.RemoveCapacityReservationCommand
	swap           aman.SwapFlightsCommand
}

func (*recordingAMANCommandService) Name() string { return "recording AMAN command service" }
func (*recordingAMANCommandService) CurrentRevision(context.Context, string) (aman.SequenceRevision, error) {
	return 7, nil
}
func (s *recordingAMANCommandService) record(operation string, auth aman.CommandContext, metadata aman.CommandMetadata) (aman.CommandExecution, error) {
	s.operation, s.auth, s.metadata = operation, auth, metadata
	s.calls++
	if s.execution.CurrentRevision == 0 && s.err == nil {
		s.execution.CurrentRevision = metadata.ExpectedRevision + 1
	}
	return s.execution, s.err
}
func (s *recordingAMANCommandService) InsertFlightAfter(_ context.Context, auth aman.CommandContext, command aman.InsertFlightAfterCommand) (aman.CommandExecution, error) {
	return s.record("insert_after", auth, command.Metadata)
}

func (s *recordingAMANCommandService) MoveFlight(_ context.Context, auth aman.CommandContext, command aman.MoveFlightCommand) (aman.CommandExecution, error) {
	return s.record("move", auth, command.Metadata)
}

func (s *recordingAMANCommandService) SwapFlights(_ context.Context, auth aman.CommandContext, command aman.SwapFlightsCommand) (aman.CommandExecution, error) {
	s.swap = command
	return s.record("swap", auth, command.Metadata)
}
func (s *recordingAMANCommandService) PlaceFlightAtTime(_ context.Context, auth aman.CommandContext, command aman.PlaceFlightAtTimeCommand) (aman.CommandExecution, error) {
	s.placeAtTime = command
	return s.record("place_at_time", auth, command.Metadata)
}
func (s *recordingAMANCommandService) LockFlight(_ context.Context, auth aman.CommandContext, command aman.LockFlightCommand) (aman.CommandExecution, error) {
	return s.record("lock", auth, command.Metadata)
}
func (s *recordingAMANCommandService) UnlockFlight(_ context.Context, auth aman.CommandContext, command aman.UnlockFlightCommand) (aman.CommandExecution, error) {
	return s.record("unlock", auth, command.Metadata)
}
func (s *recordingAMANCommandService) ExpediteFlight(_ context.Context, auth aman.CommandContext, command aman.ExpediteFlightCommand) (aman.CommandExecution, error) {
	return s.record("expedite", auth, command.Metadata)
}
func (s *recordingAMANCommandService) DesequenceFlight(_ context.Context, auth aman.CommandContext, command aman.DesequenceFlightCommand) (aman.CommandExecution, error) {
	return s.record("desequence", auth, command.Metadata)
}
func (s *recordingAMANCommandService) ResumeFlight(_ context.Context, auth aman.CommandContext, command aman.ResumeFlightCommand) (aman.CommandExecution, error) {
	return s.record("resume", auth, command.Metadata)
}
func (s *recordingAMANCommandService) RemoveFlight(_ context.Context, auth aman.CommandContext, command aman.RemoveFlightCommand) (aman.CommandExecution, error) {
	return s.record("remove", auth, command.Metadata)
}
func (s *recordingAMANCommandService) SetHoldingEATWriteback(_ context.Context, auth aman.CommandContext, command aman.SetHoldingEATWritebackCommand) (aman.CommandExecution, error) {
	return s.record("holding_eat_writeback", auth, command.Metadata)
}
func (s *recordingAMANCommandService) SetWakeSpacing(_ context.Context, auth aman.CommandContext, command aman.SetWakeSpacingCommand) (aman.CommandExecution, error) {
	return s.record("wake_spacing", auth, command.Metadata)
}

func (s *recordingAMANCommandService) SetRate(_ context.Context, auth aman.CommandContext, command aman.SetRateCommand) (aman.CommandExecution, error) {
	return s.record("rate", auth, command.Metadata)
}
func (s *recordingAMANCommandService) SelectRunwayGroup(_ context.Context, auth aman.CommandContext, command aman.SelectRunwayGroupCommand) (aman.CommandExecution, error) {
	return s.record("runway_selection", auth, command.Metadata)
}
func (s *recordingAMANCommandService) SetActiveRunwayGroups(_ context.Context, auth aman.CommandContext, command aman.SetActiveRunwayGroupsCommand) (aman.CommandExecution, error) {
	s.activeRunways = command
	return s.record("set_active_runway_groups", auth, command.Metadata)
}
func (s *recordingAMANCommandService) CreateRunwayGap(_ context.Context, auth aman.CommandContext, command aman.CreateRunwayGapCommand) (aman.CommandExecution, error) {
	s.createGap = command
	return s.record("create_runway_gap", auth, command.Metadata)
}
func (s *recordingAMANCommandService) RemoveRunwayGap(_ context.Context, auth aman.CommandContext, command aman.RemoveRunwayGapCommand) (aman.CommandExecution, error) {
	s.removeGap = command
	return s.record("remove_runway_gap", auth, command.Metadata)
}
func (s *recordingAMANCommandService) CreateRunwayClosure(_ context.Context, auth aman.CommandContext, command aman.CreateRunwayClosureCommand) (aman.CommandExecution, error) {
	return s.record("create_runway_closure", auth, command.Metadata)
}
func (s *recordingAMANCommandService) RemoveRunwayClosure(_ context.Context, auth aman.CommandContext, command aman.RemoveRunwayClosureCommand) (aman.CommandExecution, error) {
	return s.record("remove_runway_closure", auth, command.Metadata)
}
func (s *recordingAMANCommandService) CreateCapacityReservation(_ context.Context, auth aman.CommandContext, command aman.CreateCapacityReservationCommand) (aman.CommandExecution, error) {
	s.createCapacity = command
	return s.record("create_capacity_reservation", auth, command.Metadata)
}
func (s *recordingAMANCommandService) RemoveCapacityReservation(_ context.Context, auth aman.CommandContext, command aman.RemoveCapacityReservationCommand) (aman.CommandExecution, error) {
	s.removeCapacity = command
	return s.record("remove_capacity_reservation", auth, command.Metadata)
}
func (s *recordingAMANCommandService) AcceptTETA(_ context.Context, auth aman.CommandContext, command aman.AcceptTETACommand) (aman.CommandExecution, error) {
	return s.record("accept", auth, command.Metadata)
}
func (s *recordingAMANCommandService) KeepFPLETA(_ context.Context, auth aman.CommandContext, command aman.KeepFPLETACommand) (aman.CommandExecution, error) {
	return s.record("keep", auth, command.Metadata)
}
func (s *recordingAMANCommandService) SetManualETA(_ context.Context, auth aman.CommandContext, command aman.SetManualETACommand) (aman.CommandExecution, error) {
	return s.record("manual", auth, command.Metadata)
}
func (s *recordingAMANCommandService) ResetTETAOverride(_ context.Context, auth aman.CommandContext, command aman.ResetTETAOverrideCommand) (aman.CommandExecution, error) {
	return s.record("reset", auth, command.Metadata)
}
func (s *recordingAMANCommandService) SetManualFeederETA(_ context.Context, auth aman.CommandContext, command aman.SetManualFeederETACommand) (aman.CommandExecution, error) {
	return s.record("manual_feeder", auth, command.Metadata)
}
func (s *recordingAMANCommandService) ResetManualFeederETA(_ context.Context, auth aman.CommandContext, command aman.ResetManualFeederETACommand) (aman.CommandExecution, error) {
	return s.record("reset_manual_feeder", auth, command.Metadata)
}
func (s *recordingAMANCommandService) RecomputeFlight(_ context.Context, auth aman.CommandContext, command aman.RecomputeFlightCommand) (aman.CommandExecution, error) {
	return s.record("recompute", auth, command.Metadata)
}
func (s *recordingAMANCommandService) ChangeRunway(_ context.Context, auth aman.CommandContext, command aman.ChangeRunwayCommand) (aman.CommandExecution, error) {
	return s.record("change_runway", auth, command.Metadata)
}
func (s *recordingAMANCommandService) ReportGoAround(_ context.Context, auth aman.CommandContext, command aman.ReportGoAroundCommand) (aman.CommandExecution, error) {
	return s.record("go_around", auth, command.Metadata)
}
func (s *recordingAMANCommandService) ConfirmGoAround(_ context.Context, auth aman.CommandContext, command aman.ConfirmGoAroundCommand) (aman.CommandExecution, error) {
	return s.record("confirm_go_around", auth, command.Metadata)
}
func (s *recordingAMANCommandService) RejectGoAround(_ context.Context, auth aman.CommandContext, command aman.RejectGoAroundCommand) (aman.CommandExecution, error) {
	return s.record("reject_go_around", auth, command.Metadata)
}

func TestAMANHoldingEATWritebackRequiresExplicitBoolean(t *testing.T) {
	now := time.Date(2026, time.July, 22, 12, 0, 0, 0, time.UTC)
	for _, enabled := range []string{"", ",\"enabled\":null", ",\"enabled\":\"true\""} {
		t.Run(enabled, func(t *testing.T) {
			service := &recordingAMANCommandService{}
			hub, client := newAMANCommandTestClient(service, now)
			payload := "{\"type\":\"aman.set_holding_eat_writeback\",\"version\":1,\"data\":{\"command_id\":\"command-1\",\"expected_revision\":7" + enabled + "}}"
			require.NoError(t, hub.handlers.Handle(context.Background(), client, Message{Type: frontendEvents.AMANSetHoldingEATWritebackType, Message: []byte(payload)}))
			require.Empty(t, service.operation)
		})
	}
}

func (s *recordingAMANCommandService) RebuildArrivalSequence(_ context.Context, auth aman.CommandContext, command aman.RebuildArrivalSequenceCommand) (aman.CommandExecution, error) {
	return s.record("rebuild", auth, command.Metadata)
}

func TestAMANRebuildReturnsCorrelatedNoOpAndRejectsSpoofedEvidence(t *testing.T) {
	now := time.Date(2026, 10, 13, 12, 0, 0, 0, time.UTC)
	service := &recordingAMANCommandService{execution: aman.CommandExecution{CurrentRevision: 7, Outcome: aman.CommandOutcome{Revision: 7, Payload: []byte("{\"release_order\":[],\"diagnostics\":[]}")}}}
	hub, client := newAMANCommandTestClient(service, now)
	payload := []byte("{\"type\":\"aman.rebuild_arrival_sequence\",\"version\":1,\"data\":{\"command_id\":\"rebuild\",\"expected_revision\":7}}")
	require.NoError(t, hub.handlers.Handle(context.Background(), client, Message{Type: frontendEvents.AMANRebuildArrivalSequenceType, Message: payload}))
	require.Equal(t, "rebuild", service.operation)
	response := <-client.send
	require.IsType(t, frontendEvents.AMANArrivalSequenceRebuiltEvent{}, response)
	result := response.(frontendEvents.AMANArrivalSequenceRebuiltEvent)
	require.Equal(t, "rebuild", result.Data.CommandID)
	require.False(t, result.Data.Changed)
	require.Equal(t, uint64(7), result.Data.Revision)
	payload = []byte("{\"type\":\"aman.rebuild_arrival_sequence\",\"version\":1,\"data\":{\"command_id\":\"bad\",\"expected_revision\":7,\"holding_duration\":999}}")
	require.NoError(t, hub.handlers.Handle(context.Background(), client, Message{Type: frontendEvents.AMANRebuildArrivalSequenceType, Message: payload}))
	require.Equal(t, 1, service.calls)
	require.IsType(t, frontendEvents.AMANCommandRejectedEvent{}, <-client.send)
}
