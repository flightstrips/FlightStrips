package frontend

import (
	"context"
	"errors"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/testutil"
	frontendEvents "FlightStrips/pkg/events/frontend"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type spyMissedApproachStripService struct {
	noOpStripService
	session  int32
	callsign string
	position string
	called   bool
	err      error
}

func (s *spyMissedApproachStripService) MissedApproach(_ context.Context, session int32, callsign string, position string) error {
	s.called = true
	s.session = session
	s.callsign = callsign
	s.position = position
	return s.err
}

type stripGoAroundCommands struct {
	recordingAMANCommandService
	revisionSessions []int32
	reports          []aman.ReportGoAroundCommand
}

func (s *stripGoAroundCommands) CurrentRevision(ctx context.Context, _ string) (aman.SequenceRevision, error) {
	s.revisionSessions = append(s.revisionSessions, aman.SessionID(ctx))
	return aman.SequenceRevision(6 + len(s.revisionSessions)), nil
}

func (s *stripGoAroundCommands) ReportGoAround(_ context.Context, auth aman.CommandContext, command aman.ReportGoAroundCommand) (aman.CommandExecution, error) {
	s.reports = append(s.reports, command)
	return s.record("go_around", auth, command.Metadata)
}

func TestHandleMissedApproachReportsToAMAN(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name                            string
		rejectStrip, readOnly, observer bool
		commandErr                      error
		wantReports                     int
	}{
		{name: "tower owner", wantReports: 1},
		{name: "strip rejected", rejectStrip: true},
		{name: "AMAN read only", readOnly: true},
		{name: "observer", observer: true},
		{name: "unknown flight", commandErr: &aman.DomainError{Class: aman.ErrorNotFound}, wantReports: 1},
		{name: "revision conflict", commandErr: &aman.DomainError{Class: aman.ErrorRevisionConflict}, wantReports: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			commands := &stripGoAroundCommands{}
			commands.err = tc.commandErr
			hub, client := newAMANCommandTestClient(commands, now)
			hub.send = make(chan internalMessage, 2)
			hub.amanMutations = !tc.readOnly
			hub.amanRoleForPosition = func(string) string { return "EKCH_A_TWR" }
			client.setIdentity(17, "LIVE", "118.105", "EKCH", "EKCH_A_TWR", tc.observer)
			strips := &spyMissedApproachStripService{}
			if tc.rejectStrip {
				strips.err = errors.New("strip not owned")
			}
			hub.stripService = strips
			msg := marshalMessage(t, frontendEvents.MissedApproachRequestEvent{
				Type: frontendEvents.MissedApproachRequestType, Callsign: "SAS123",
			})
			err := handleMissedApproach(t.Context(), client, msg)
			if tc.rejectStrip {
				require.ErrorIs(t, err, strips.err)
				require.Empty(t, hub.send)
			} else {
				require.NoError(t, err)
				require.Len(t, hub.send, 1)
				require.IsType(t, frontendEvents.GoAroundEvent{}, (<-hub.send).message)
			}
			require.Len(t, commands.reports, tc.wantReports)
			require.Len(t, commands.revisionSessions, tc.wantReports)
			for i, report := range commands.reports {
				require.Equal(t, int32(17), commands.revisionSessions[i])
				require.Equal(t, aman.CommandContext{SessionID: 17, Airport: "EKCH", Actor: "1234567", Role: "EKCH_A_TWR", ReceivedAt: now}, commands.auth)
				require.NoError(t, report.Validate(now))
				require.Equal(t, aman.Callsign("SAS123"), report.Callsign)
				require.Equal(t, now, report.DetectedAt)
				require.Equal(t, aman.SequenceRevision(7+i), report.Metadata.ExpectedRevision)
				require.Equal(t, commands.reports[0].Metadata.CommandID, report.Metadata.CommandID)
			}
		})
	}
}

func TestTowerCannotReportGoAroundDirectlyThroughAMAN(t *testing.T) {
	commands := &recordingAMANCommandService{}
	hub, client := newAMANCommandTestClient(commands, time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC))
	hub.amanRoleForPosition = func(string) string { return "EKCH_A_TWR" }
	client.setIdentity(17, "LIVE", "118.105", "EKCH", "EKCH_A_TWR", false)
	payload := `{"type":"aman.report_go_around","version":1,"data":{"command_id":"direct","expected_revision":7,"callsign":"SAS123","detected_at":"2026-12-21T12:00:00Z"}}`
	require.NoError(t, hub.handlers.Handle(t.Context(), client, Message{Type: frontendEvents.AMANReportGoAroundType, Message: []byte(payload)}))
	require.Zero(t, commands.calls)
	rejection := waitForOutgoingMessage(t, client.send).(frontendEvents.AMANCommandRejectedEvent)
	require.Equal(t, string(aman.ErrorUnauthorized), rejection.Data.Code)
}

func TestHandleMissedApproach_BroadcastsGoAroundEvent(t *testing.T) {
	const session = int32(17)
	const callsign = "SAS123"
	const position = "118.105"

	stripService := &spyMissedApproachStripService{}
	hub := buildFrontendTestHub(&testutil.MockServer{}, stripService)
	hub.send = make(chan internalMessage, 1)

	client := buildFrontendTestClient(hub, session, "EKCH")
	client.position = position

	msg := marshalMessage(t, frontendEvents.MissedApproachRequestEvent{
		Type:     frontendEvents.MissedApproachRequestType,
		Callsign: callsign,
	})

	err := handleMissedApproach(context.Background(), client, msg)
	require.NoError(t, err)

	require.True(t, stripService.called)
	assert.Equal(t, session, stripService.session)
	assert.Equal(t, callsign, stripService.callsign)
	assert.Equal(t, position, stripService.position)

	select {
	case broadcast := <-hub.send:
		assert.Equal(t, session, broadcast.session)
		assert.Nil(t, broadcast.cid)

		event, ok := broadcast.message.(frontendEvents.GoAroundEvent)
		require.True(t, ok)
		assert.Equal(t, callsign, event.Callsign)
	default:
		t.Fatal("expected go around broadcast")
	}
}
