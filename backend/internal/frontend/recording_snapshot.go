package frontend

import (
	"FlightStrips/internal/aman"
	"FlightStrips/internal/coordinationrequest"
	fe "FlightStrips/pkg/events/frontend"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

// BuildRecordingSnapshot shares the actual initial board assembly without an
// open frontend connection. Runtime permissions/private data are removed by the
// archive after this full operational state has been assembled.
func (hub *Hub) BuildRecordingSnapshot(ctx context.Context, request InitialSnapshotRequest) (fe.InitialEvent, []fe.OutgoingMessage, error) {
	request.ReadOnly = true
	state, atis, err := hub.getSnapshotBuilder().BuildForReconciliation(ctx, request)
	if err != nil {
		return fe.InitialEvent{}, nil, err
	}
	provider, ok := hub.server.GetEuroscopeHub().(interface {
		RecordingBoardDefinition(int32, string, string) (fe.BoardDefinition, error)
	})
	if !ok {
		return fe.InitialEvent{}, nil, fmt.Errorf("recording board definition provider unavailable")
	}
	definition, err := provider.RecordingBoardDefinition(request.SessionID, request.UserCID, request.Callsign)
	if err != nil {
		return fe.InitialEvent{}, nil, err
	}
	state.Definition = &definition
	state.TransitionAltitude = definition.TransitionAltitudeFT
	if provider, ok := hub.server.GetCdmService().(interface {
		CurrentInboundDepartures(int32, string) fe.InboundDeparturesEvent
	}); ok {
		inbound := provider.CurrentInboundDepartures(request.SessionID, request.Airport)
		state.InboundDepartures = &inbound
	}
	var auxiliary []fe.OutgoingMessage
	if atis != nil {
		auxiliary = append(auxiliary, *atis)
	}
	if hub.amanStateProvider != nil {
		current, err := hub.amanStateProvider.CurrentAMANState(aman.WithSession(ctx, request.SessionID), request.Airport)
		switch {
		case err == nil:
			auxiliary = append(auxiliary, current)
		case amanNotApplicable(err):
			// Airports outside the AMAN runtime have no AMAN state, exactly as the
			// live initial snapshot omits it. The board is still complete.
		default:
			return fe.InitialEvent{}, nil, fmt.Errorf("recording AMAN snapshot: %w", err)
		}
	}
	if hub.amanCoordination != nil {
		identity := clientIdentity{session: request.SessionID, sessionName: "LIVE", position: request.Position, airport: request.Airport, callsign: request.Callsign}
		projection, err := hub.amanCoordination.Snapshot(ctx, coordinationrequest.CommandContext{
			SessionID: request.SessionID, Airport: request.Airport, Actor: request.UserCID,
			Role: hub.amanRoleForIdentity(identity), ReceivedAt: time.Now().UTC(),
			Controller: coordinationrequest.ControllerID(strings.TrimSpace(request.Callsign)), FMPAuthority: hub.holdsForcedFMP(identity, request.UserCID),
		})
		switch {
		case err == nil:
			auxiliary = append(auxiliary, fe.AMANCoordinationStateEvent{Type: fe.AMANCoordinationStateType, Version: fe.AMANWireVersion, Revision: projection.Revision, Requests: projection.Requests})
		case amanNotApplicable(err):
		default:
			return fe.InitialEvent{}, nil, fmt.Errorf("recording AMAN coordination snapshot: %w", err)
		}
	}
	return state, auxiliary, nil
}

// amanNotApplicable reports the read-only scope refusal AMAN returns for an
// airport outside its runtime. Other AMAN failures stay fatal so the plugin
// retries instead of archiving a board without state that should exist.
func amanNotApplicable(err error) bool {
	var domain *aman.DomainError
	return errors.As(err, &domain) && domain.Class == aman.ErrorReadOnly
}

// SetRecordingSnapshotSink is configured during assembly before publishers.
func (hub *Hub) SetRecordingSnapshotSink(sink func(context.Context, int32, string) error) {
	hub.recordSnapshot = sink
}

func (hub *Hub) recordBoardSnapshot(session int32, cid string) {
	if hub.recordSnapshot != nil {
		if err := hub.recordSnapshot(context.Background(), session, cid); err != nil {
			slog.Error("Failed to archive recording board snapshot", "session", session, "error", err)
		}
	}
}
