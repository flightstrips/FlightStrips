package frontend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
	"FlightStrips/internal/coordinationrequest"
	"FlightStrips/internal/shared"
	events "FlightStrips/pkg/events/frontend"

	"github.com/google/uuid"
)

func registerAMANCommandHandlers(handlers *shared.MessageHandlers[events.EventType, *Client]) {
	handlers.Add(events.AMANRebuildArrivalSequenceType, handleAMANRebuildArrivalSequence)
	handlers.Add(events.AMANInsertFlightAfterType, handleAMANInsertFlightAfter)
	handlers.Add(events.AMANMoveFlightType, handleAMANMoveFlight)
	handlers.Add(events.AMANSwapFlightsType, handleAMANSwapFlights)
	handlers.Add(events.AMANForceFMPType, handleAMANForceFMP)
	handlers.Add(events.AMANReleaseForcedFMPType, handleAMANReleaseForcedFMP)
	handlers.Add(events.AMANLockFlightType, handleAMANLockFlight)
	handlers.Add(events.AMANUnlockFlightType, handleAMANUnlockFlight)
	handlers.Add(events.AMANExpediteFlightType, handleAMANExpediteFlight)
	handlers.Add(events.AMANDesequenceFlightType, handleAMANDesequenceFlight)
	handlers.Add(events.AMANResumeFlightType, handleAMANResumeFlight)
	handlers.Add(events.AMANRemoveFlightType, handleAMANRemoveFlight)
	handlers.Add(events.AMANSetHoldingEATWritebackType, handleAMANSetHoldingEATWriteback)
	handlers.Add(events.AMANSetWakeSpacingType, handleAMANSetWakeSpacing)
	handlers.Add(events.AMANSetRateType, handleAMANSetRate)
	handlers.Add(events.AMANSelectRunwayGroupType, handleAMANSelectRunwayGroup)
	handlers.Add(events.AMANSetActiveRunwayGroupsType, handleAMANSetActiveRunwayGroups)
	handlers.Add(events.AMANAcceptTETAType, handleAMANAcceptTETA)
	handlers.Add(events.AMANKeepFPLETAType, handleAMANKeepFPLETA)
	handlers.Add(events.AMANSetManualETAType, handleAMANSetManualETA)
	handlers.Add(events.AMANResetTETAOverrideType, handleAMANResetTETAOverride)
	handlers.Add(events.AMANSetManualFeederETAType, handleAMANSetManualFeederETA)
	handlers.Add(events.AMANResetManualFeederETAType, handleAMANResetManualFeederETA)
	handlers.Add(events.AMANRecomputeFlightType, handleAMANRecomputeFlight)
	handlers.Add(events.AMANChangeRunwayType, handleAMANChangeRunway)
	handlers.Add(events.AMANReportGoAroundType, handleAMANReportGoAround)
	handlers.Add(events.AMANConfirmGoAroundType, handleAMANConfirmGoAround)
	handlers.Add(events.AMANRejectGoAroundType, handleAMANRejectGoAround)
	handlers.Add(events.AMANCreateGapType, handleAMANCreateGap)
	handlers.Add(events.AMANRemoveGapType, handleAMANRemoveGap)
	handlers.Add(events.AMANCreateRunwayClosureType, handleAMANCreateRunwayClosure)
	handlers.Add(events.AMANRemoveRunwayClosureType, handleAMANRemoveRunwayClosure)
	handlers.Add(events.AMANCreateCapacityReservationType, handleAMANCreateCapacityReservation)
	handlers.Add(events.AMANRemoveCapacityReservationType, handleAMANRemoveCapacityReservation)
	handlers.Add(events.AMANPlaceFlightAtTimeType, handleAMANPlaceFlightAtTime)
}

func handleAMANSubmitCoordination(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var wire events.AMANSubmitCoordinationMessage
	if err := decodeAMANMessage(message, events.AMANSubmitCoordinationType, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	auth, err := client.hub.amanMessageContext(ctx, client)
	if err != nil {
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, err)
	}
	payload := coordinationrequest.Payload{}
	switch coordinationrequest.Kind(wire.Data.Kind) {
	case coordinationrequest.KindRouteDirect:
		if wire.Data.Requested != "" {
			return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, invalidAMANPayload(errors.New("route/direct request cannot contain speed")))
		}
		payload.RouteDirect = &coordinationrequest.RouteDirectPayload{Route: wire.Data.Route, DirectTo: wire.Data.DirectTo}
	case coordinationrequest.KindSpeed:
		if wire.Data.Route != "" || wire.Data.DirectTo != "" {
			return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, invalidAMANPayload(errors.New("speed request cannot contain route/direct")))
		}
		payload.Speed = &coordinationrequest.SpeedPayload{Requested: wire.Data.Requested}
	default:
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, invalidAMANPayload(errors.New("unknown coordination request kind")))
	}
	result, err := client.hub.amanCoordination.Submit(ctx, coordinationrequest.CommandContext{SessionID: identity.session, Airport: auth.Airport, Actor: auth.Actor, Role: auth.Role, ReceivedAt: auth.ReceivedAt, FMPAuthority: auth.FMPAuthority}, coordinationrequest.SubmitCommand{
		CommandID: wire.Data.CommandID, ExpectedRevision: wire.Data.ExpectedRevision, Callsign: coordinationrequest.Callsign(wire.Data.Callsign), Kind: coordinationrequest.Kind(wire.Data.Kind), Payload: payload,
	})
	if err != nil {
		return rejectAMAN(ctx, client, wire.Data.CommandID, aman.SequenceRevision(result.Revision), err)
	}
	client.hub.sendAMANCoordinationSnapshot(ctx, client)
	client.hub.refreshAMANCoordination(auth.Airport)
	return nil
}

func handleAMANAcceptCoordination(ctx context.Context, client *Client, message Message) error {
	return handleAMANCoordinationDecision(ctx, client, message, events.AMANAcceptCoordinationType, true)
}

func handleAMANRejectCoordination(ctx context.Context, client *Client, message Message) error {
	return handleAMANCoordinationDecision(ctx, client, message, events.AMANRejectCoordinationType, false)
}

func handleAMANCoordinationDecision(ctx context.Context, client *Client, message Message, eventType events.EventType, accept bool) error {
	var wire events.AMANCoordinationDecisionMessage
	if err := decodeAMANMessage(message, eventType, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	auth, err := client.hub.coordinationMessageContext(ctx, client)
	if err != nil {
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, err)
	}
	command := coordinationrequest.DecisionCommand{CommandID: wire.Data.CommandID, ExpectedRevision: wire.Data.ExpectedRevision, RequestID: coordinationrequest.RequestID(wire.Data.RequestID), Reason: wire.Data.Reason}
	var result coordinationrequest.CommitResult
	if accept {
		result, err = client.hub.amanCoordination.Accept(ctx, auth, command)
	} else {
		result, err = client.hub.amanCoordination.Reject(ctx, auth, command)
	}
	if err != nil {
		return rejectAMAN(ctx, client, wire.Data.CommandID, aman.SequenceRevision(result.Revision), err)
	}
	client.hub.sendAMANCoordinationSnapshot(ctx, client)
	client.hub.refreshAMANCoordination(auth.Airport)
	return nil
}

func handleAMANCreateGap(ctx context.Context, client *Client, message Message) error {
	var wire events.AMANCreateGapMessage
	if err := decodeAMANMessage(message, events.AMANCreateGapType, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	if (wire.Data.End == nil) == (wire.Data.SlotCount == nil) {
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, invalidAMANPayload(errors.New("create GAP requires exactly one end or slot_count")))
	}
	start, err := parseAMANTime(wire.Data.Start)
	if err != nil {
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, err)
	}
	interval := aman.RunwayGapIntervalInput{Start: start, SlotCount: wire.Data.SlotCount}
	if wire.Data.End != nil {
		end, parseErr := parseAMANTime(*wire.Data.End)
		if parseErr != nil {
			return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, parseErr)
		}
		interval.End = &end
	}
	command := aman.CreateRunwayGapCommand{Metadata: commandMetadata(wire.Data.AMANCommandMeta), RunwayGroupID: aman.RunwayGroupID(wire.Data.RunwayGroupID), Interval: interval, Label: wire.Data.Label}
	return runAMANCommand(ctx, client, command.Metadata.CommandID, func(auth aman.CommandContext) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.CreateRunwayGap(ctx, auth, command)
	})
}

func handleAMANRemoveGap(ctx context.Context, client *Client, message Message) error {
	var wire events.AMANRemoveGapMessage
	if err := decodeAMANMessage(message, events.AMANRemoveGapType, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	command := aman.RemoveRunwayGapCommand{Metadata: commandMetadata(wire.Data.AMANCommandMeta), RunwayGroupID: aman.RunwayGroupID(wire.Data.RunwayGroupID), GapID: aman.RunwayGapID(wire.Data.GapID)}
	return runAMANCommand(ctx, client, command.Metadata.CommandID, func(auth aman.CommandContext) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.RemoveRunwayGap(ctx, auth, command)
	})
}

func handleAMANCreateRunwayClosure(ctx context.Context, client *Client, message Message) error {
	var wire events.AMANCreateRunwayClosureMessage
	if err := decodeAMANMessage(message, events.AMANCreateRunwayClosureType, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	if (wire.Data.Start == nil) == (wire.Data.AfterCallsign == nil) {
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, invalidAMANPayload(errors.New("closure requires exactly one start or after_callsign")))
	}
	interval := aman.RunwayClosureIntervalInput{RunwayGroupID: aman.RunwayGroupID(wire.Data.RunwayGroupID)}
	if wire.Data.Start != nil {
		value, err := parseAMANTime(*wire.Data.Start)
		if err != nil {
			return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, err)
		}
		interval.Start = &value
	}
	if wire.Data.AfterCallsign != nil {
		value := aman.Callsign(*wire.Data.AfterCallsign)
		interval.AfterCallsign = &value
	}
	if wire.Data.End != nil {
		value, err := parseAMANTime(*wire.Data.End)
		if err != nil {
			return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, err)
		}
		interval.End = &value
	}
	command := aman.CreateRunwayClosureCommand{Metadata: commandMetadata(wire.Data.AMANCommandMeta), Interval: interval, Reason: wire.Data.Reason}
	return runAMANCommand(ctx, client, command.Metadata.CommandID, func(auth aman.CommandContext) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.CreateRunwayClosure(ctx, auth, command)
	})
}

func handleAMANRemoveRunwayClosure(ctx context.Context, client *Client, message Message) error {
	var wire events.AMANRemoveRunwayClosureMessage
	if err := decodeAMANMessage(message, events.AMANRemoveRunwayClosureType, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	command := aman.RemoveRunwayClosureCommand{Metadata: commandMetadata(wire.Data.AMANCommandMeta), RunwayGroupID: aman.RunwayGroupID(wire.Data.RunwayGroupID), ClosureID: aman.RunwayClosureID(wire.Data.ClosureID), Reason: wire.Data.Reason}
	return runAMANCommand(ctx, client, command.Metadata.CommandID, func(auth aman.CommandContext) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.RemoveRunwayClosure(ctx, auth, command)
	})
}

func handleAMANCreateCapacityReservation(ctx context.Context, client *Client, message Message) error {
	var wire events.AMANCreateCapacityReservationMessage
	if err := decodeAMANMessage(message, events.AMANCreateCapacityReservationType, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	command := aman.CreateCapacityReservationCommand{Metadata: commandMetadata(wire.Data.AMANCommandMeta), RunwayGroupID: aman.RunwayGroupID(wire.Data.RunwayGroupID), AfterCallsign: aman.Callsign(wire.Data.AfterCallsign), Label: wire.Data.Label, Reason: wire.Data.Reason}
	return runAMANCommand(ctx, client, command.Metadata.CommandID, func(auth aman.CommandContext) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.CreateCapacityReservation(ctx, auth, command)
	})
}

func handleAMANRemoveCapacityReservation(ctx context.Context, client *Client, message Message) error {
	var wire events.AMANRemoveCapacityReservationMessage
	if err := decodeAMANMessage(message, events.AMANRemoveCapacityReservationType, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	command := aman.RemoveCapacityReservationCommand{Metadata: commandMetadata(wire.Data.AMANCommandMeta), RunwayGroupID: aman.RunwayGroupID(wire.Data.RunwayGroupID), ReservationID: aman.RunwayCapacityReservationID(wire.Data.ReservationID), Reason: wire.Data.Reason}
	return runAMANCommand(ctx, client, command.Metadata.CommandID, func(auth aman.CommandContext) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.RemoveCapacityReservation(ctx, auth, command)
	})
}

func handleAMANPlaceFlightAtTime(ctx context.Context, client *Client, message Message) error {
	var wire events.AMANPlaceFlightAtTimeMessage
	if err := decodeAMANMessage(message, events.AMANPlaceFlightAtTimeType, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	if wire.Data.AllowGap == nil {
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, invalidAMANPayload(errors.New("manual placement requires explicit allow_gap")))
	}
	slotTime, err := parseAMANTime(wire.Data.SlotTime)
	if err != nil {
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, err)
	}
	command := aman.PlaceFlightAtTimeCommand{Metadata: commandMetadata(wire.Data.AMANCommandMeta), Callsign: aman.Callsign(wire.Data.Callsign), RunwayGroupID: aman.RunwayGroupID(wire.Data.RunwayGroupID), SlotTime: slotTime, AllowGap: *wire.Data.AllowGap}
	return runAMANSequenceCommand(ctx, client, command.Metadata, []aman.Callsign{command.Callsign}, nil, func(auth aman.CommandContext) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.PlaceFlightAtTime(ctx, auth, command)
	})
}

func handleAMANInsertFlightAfter(ctx context.Context, client *Client, message Message) error {
	var wire events.AMANInsertFlightAfterMessage
	if err := decodeAMANMessage(message, events.AMANInsertFlightAfterType, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	command := aman.InsertFlightAfterCommand{Metadata: commandMetadata(wire.Data.AMANCommandMeta), Callsign: aman.Callsign(wire.Data.Callsign), AfterCallsign: aman.Callsign(wire.Data.AfterCallsign), STARFamily: wire.Data.STARFamily}
	return runAMANSequenceCommand(ctx, client, command.Metadata, []aman.Callsign{command.Callsign, command.AfterCallsign}, command.STARFamily, func(auth aman.CommandContext) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.InsertFlightAfter(ctx, auth, command)
	})
}

func handleAMANMoveFlight(ctx context.Context, client *Client, message Message) error {
	var wire events.AMANMoveFlightMessage
	if err := decodeAMANMessage(message, events.AMANMoveFlightType, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	command := aman.MoveFlightCommand{
		Metadata: commandMetadata(wire.Data.AMANCommandMeta), Callsign: aman.Callsign(wire.Data.Callsign),
		RunwayGroupID:  aman.RunwayGroupID(wire.Data.RunwayGroupID),
		BeforeCallsign: callsignPointer(wire.Data.BeforeCallsign), AfterCallsign: callsignPointer(wire.Data.AfterCallsign),
	}
	for _, next := range wire.Data.AdditionalMoves {
		command.AdditionalMoves = append(command.AdditionalMoves, aman.FlightMove{
			Callsign:       aman.Callsign(next.Callsign),
			BeforeCallsign: callsignPointer(next.BeforeCallsign), AfterCallsign: callsignPointer(next.AfterCallsign),
		})
	}
	var named []aman.Callsign
	for _, move := range command.Moves() {
		named = append(named, move.Callsign)
		for _, anchor := range []*aman.Callsign{move.BeforeCallsign, move.AfterCallsign} {
			if anchor != nil {
				named = append(named, *anchor)
			}
		}
	}
	return runAMANSequenceCommand(ctx, client, command.Metadata, named, nil, func(auth aman.CommandContext) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.MoveFlight(ctx, auth, command)
	})
}

func handleAMANSwapFlights(ctx context.Context, client *Client, message Message) error {
	var wire events.AMANSwapFlightsMessage
	if err := decodeAMANMessage(message, events.AMANSwapFlightsType, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	command := aman.SwapFlightsCommand{Metadata: commandMetadata(wire.Data.AMANCommandMeta), Callsign: aman.Callsign(wire.Data.Callsign), OtherCallsign: aman.Callsign(wire.Data.OtherCallsign)}
	return runAMANSequenceCommand(ctx, client, command.Metadata, []aman.Callsign{command.Callsign, command.OtherCallsign}, nil, func(auth aman.CommandContext) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.SwapFlights(ctx, auth, command)
	})
}

// handleAMANSequenceFlightCommand runs a single-flight sequence-order command
// that controllers may also use on their own STAR families.
func handleAMANSequenceFlightCommand(ctx context.Context, client *Client, message Message, expected events.EventType, execute func(aman.CommandContext, events.AMANFlightRequest) (aman.CommandExecution, error)) error {
	var wire events.AMANFlightMessage
	if err := decodeAMANMessage(message, expected, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	return runAMANSequenceCommand(ctx, client, commandMetadata(wire.Data.AMANCommandMeta), []aman.Callsign{aman.Callsign(wire.Data.Callsign)}, nil, func(auth aman.CommandContext) (aman.CommandExecution, error) {
		return execute(auth, wire.Data)
	})
}

func handleAMANLockFlight(ctx context.Context, client *Client, message Message) error {
	return handleAMANSequenceFlightCommand(ctx, client, message, events.AMANLockFlightType, func(auth aman.CommandContext, data events.AMANFlightRequest) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.LockFlight(ctx, auth, aman.LockFlightCommand{Metadata: commandMetadata(data.AMANCommandMeta), Callsign: aman.Callsign(data.Callsign)})
	})
}

func handleAMANUnlockFlight(ctx context.Context, client *Client, message Message) error {
	return handleAMANSequenceFlightCommand(ctx, client, message, events.AMANUnlockFlightType, func(auth aman.CommandContext, data events.AMANFlightRequest) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.UnlockFlight(ctx, auth, aman.UnlockFlightCommand{Metadata: commandMetadata(data.AMANCommandMeta), Callsign: aman.Callsign(data.Callsign)})
	})
}

func handleAMANExpediteFlight(ctx context.Context, client *Client, message Message) error {
	return handleAMANFlightCommand(ctx, client, message, events.AMANExpediteFlightType, func(auth aman.CommandContext, data events.AMANFlightRequest) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.ExpediteFlight(ctx, auth, aman.ExpediteFlightCommand{Metadata: commandMetadata(data.AMANCommandMeta), Callsign: aman.Callsign(data.Callsign)})
	})
}

func handleAMANDesequenceFlight(ctx context.Context, client *Client, message Message) error {
	return handleAMANFlightCommand(ctx, client, message, events.AMANDesequenceFlightType, func(auth aman.CommandContext, data events.AMANFlightRequest) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.DesequenceFlight(ctx, auth, aman.DesequenceFlightCommand{Metadata: commandMetadata(data.AMANCommandMeta), Callsign: aman.Callsign(data.Callsign)})
	})
}

func handleAMANResumeFlight(ctx context.Context, client *Client, message Message) error {
	return handleAMANFlightCommand(ctx, client, message, events.AMANResumeFlightType, func(auth aman.CommandContext, data events.AMANFlightRequest) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.ResumeFlight(ctx, auth, aman.ResumeFlightCommand{Metadata: commandMetadata(data.AMANCommandMeta), Callsign: aman.Callsign(data.Callsign)})
	})
}

func handleAMANRemoveFlight(ctx context.Context, client *Client, message Message) error {
	return handleAMANFlightCommand(ctx, client, message, events.AMANRemoveFlightType, func(auth aman.CommandContext, data events.AMANFlightRequest) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.RemoveFlight(ctx, auth, aman.RemoveFlightCommand{Metadata: commandMetadata(data.AMANCommandMeta), Callsign: aman.Callsign(data.Callsign)})
	})
}

func handleAMANAcceptTETA(ctx context.Context, client *Client, message Message) error {
	return handleAMANFlightCommand(ctx, client, message, events.AMANAcceptTETAType, func(auth aman.CommandContext, data events.AMANFlightRequest) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.AcceptTETA(ctx, auth, aman.AcceptTETACommand{Metadata: commandMetadata(data.AMANCommandMeta), Callsign: aman.Callsign(data.Callsign)})
	})
}

func handleAMANKeepFPLETA(ctx context.Context, client *Client, message Message) error {
	return handleAMANFlightCommand(ctx, client, message, events.AMANKeepFPLETAType, func(auth aman.CommandContext, data events.AMANFlightRequest) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.KeepFPLETA(ctx, auth, aman.KeepFPLETACommand{Metadata: commandMetadata(data.AMANCommandMeta), Callsign: aman.Callsign(data.Callsign)})
	})
}

func handleAMANResetTETAOverride(ctx context.Context, client *Client, message Message) error {
	return handleAMANFlightCommand(ctx, client, message, events.AMANResetTETAOverrideType, func(auth aman.CommandContext, data events.AMANFlightRequest) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.ResetTETAOverride(ctx, auth, aman.ResetTETAOverrideCommand{Metadata: commandMetadata(data.AMANCommandMeta), Callsign: aman.Callsign(data.Callsign)})
	})
}

func handleAMANSetHoldingEATWriteback(ctx context.Context, client *Client, message Message) error {
	var wire events.AMANSetHoldingEATWritebackMessage
	if err := decodeAMANMessage(message, events.AMANSetHoldingEATWritebackType, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	if wire.Data.Enabled == nil {
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, &aman.DomainError{Class: aman.ErrorInvalidArgument, Message: "enabled is required"})
	}
	command := aman.SetHoldingEATWritebackCommand{Metadata: commandMetadata(wire.Data.AMANCommandMeta), Enabled: *wire.Data.Enabled}
	return runAMANCommand(ctx, client, command.Metadata.CommandID, func(auth aman.CommandContext) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.SetHoldingEATWriteback(ctx, auth, command)
	})
}

func handleAMANSetWakeSpacing(ctx context.Context, client *Client, message Message) error {
	var wire events.AMANSetWakeSpacingMessage
	if err := decodeAMANMessage(message, events.AMANSetWakeSpacingType, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	command := aman.SetWakeSpacingCommand{Metadata: commandMetadata(wire.Data.AMANCommandMeta)}
	for _, change := range wire.Data.Changes {
		command.Changes = append(command.Changes, aman.WakeSpacingChange(change))
	}
	return runAMANCommand(ctx, client, command.Metadata.CommandID, func(auth aman.CommandContext) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.SetWakeSpacing(ctx, auth, command)
	})
}

func handleAMANSetRate(ctx context.Context, client *Client, message Message) error {
	var wire events.AMANSetRateMessage
	if err := decodeAMANMessage(message, events.AMANSetRateType, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	effectiveAt, err := parseAMANTime(wire.Data.EffectiveAt)
	if err != nil {
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, err)
	}
	command := aman.SetRateCommand{
		Metadata: commandMetadata(wire.Data.AMANCommandMeta), RunwayGroupID: aman.RunwayGroupID(wire.Data.RunwayGroupID),
		ArrivalsPerHour: wire.Data.ArrivalsPerHour, EffectiveAt: effectiveAt,
	}
	return runAMANCommand(ctx, client, command.Metadata.CommandID, func(auth aman.CommandContext) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.SetRate(ctx, auth, command)
	})
}

func handleAMANSelectRunwayGroup(ctx context.Context, client *Client, message Message) error {
	var wire events.AMANSelectRunwayGroupMessage
	if err := decodeAMANMessage(message, events.AMANSelectRunwayGroupType, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	effectiveAt, err := parseAMANTime(wire.Data.EffectiveAt)
	if err != nil {
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, err)
	}
	command := aman.SelectRunwayGroupCommand{
		Metadata: commandMetadata(wire.Data.AMANCommandMeta), RunwayGroupID: aman.RunwayGroupID(wire.Data.RunwayGroupID), EffectiveAt: effectiveAt,
	}
	return runAMANCommand(ctx, client, command.Metadata.CommandID, func(auth aman.CommandContext) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.SelectRunwayGroup(ctx, auth, command)
	})
}

func handleAMANSetActiveRunwayGroups(ctx context.Context, client *Client, message Message) error {
	var wire events.AMANSetActiveRunwayGroupsMessage
	if err := decodeAMANMessage(message, events.AMANSetActiveRunwayGroupsType, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	ids := make([]aman.RunwayGroupID, len(wire.Data.RunwayGroupIDs))
	for index, id := range wire.Data.RunwayGroupIDs {
		ids[index] = aman.RunwayGroupID(id)
	}
	command := aman.SetActiveRunwayGroupsCommand{Metadata: commandMetadata(wire.Data.AMANCommandMeta), RunwayGroupIDs: ids}
	return runAMANCommand(ctx, client, command.Metadata.CommandID, func(auth aman.CommandContext) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.SetActiveRunwayGroups(ctx, auth, command)
	})
}

func handleAMANSetManualETA(ctx context.Context, client *Client, message Message) error {
	var wire events.AMANSetManualETAMessage
	if err := decodeAMANMessage(message, events.AMANSetManualETAType, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	manualETA, err := parseAMANTime(wire.Data.ManualETA)
	if err != nil {
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, err)
	}
	command := aman.SetManualETACommand{Metadata: commandMetadata(wire.Data.AMANCommandMeta), Callsign: aman.Callsign(wire.Data.Callsign), ManualETA: manualETA}
	return runAMANCommand(ctx, client, command.Metadata.CommandID, func(auth aman.CommandContext) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.SetManualETA(ctx, auth, command)
	})
}

func handleAMANSetManualFeederETA(ctx context.Context, client *Client, message Message) error {
	var wire events.AMANSetManualFeederETAMessage
	if err := decodeAMANMessage(message, events.AMANSetManualFeederETAType, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	feederETA, err := parseAMANTime(wire.Data.FeederETA)
	if err != nil {
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, err)
	}
	command := aman.SetManualFeederETACommand{Metadata: commandMetadata(wire.Data.AMANCommandMeta), Callsign: aman.Callsign(wire.Data.Callsign), FeederETA: feederETA}
	return runAMANCommand(ctx, client, command.Metadata.CommandID, func(auth aman.CommandContext) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.SetManualFeederETA(ctx, auth, command)
	})
}

func handleAMANResetManualFeederETA(ctx context.Context, client *Client, message Message) error {
	return handleAMANFlightCommand(ctx, client, message, events.AMANResetManualFeederETAType, func(auth aman.CommandContext, data events.AMANFlightRequest) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.ResetManualFeederETA(ctx, auth, aman.ResetManualFeederETACommand{Metadata: commandMetadata(data.AMANCommandMeta), Callsign: aman.Callsign(data.Callsign)})
	})
}

func handleAMANRecomputeFlight(ctx context.Context, client *Client, message Message) error {
	return handleAMANFlightCommand(ctx, client, message, events.AMANRecomputeFlightType, func(auth aman.CommandContext, data events.AMANFlightRequest) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.RecomputeFlight(ctx, auth, aman.RecomputeFlightCommand{Metadata: commandMetadata(data.AMANCommandMeta), Callsign: aman.Callsign(data.Callsign)})
	})
}

func handleAMANChangeRunway(ctx context.Context, client *Client, message Message) error {
	var wire events.AMANChangeRunwayMessage
	if err := decodeAMANMessage(message, events.AMANChangeRunwayType, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	command := aman.ChangeRunwayCommand{Metadata: commandMetadata(wire.Data.AMANCommandMeta), Callsign: aman.Callsign(wire.Data.Callsign), RunwayGroupID: aman.RunwayGroupID(wire.Data.RunwayGroupID)}
	return runAMANCommand(ctx, client, command.Metadata.CommandID, func(auth aman.CommandContext) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.ChangeRunway(ctx, auth, command)
	})
}

// A successful MissedApproach has already verified ownership and the arrival
// bay. Only that strip action can report without the direct command's FMP role.
func (hub *Hub) reportStripGoAround(ctx context.Context, client *Client, identity clientIdentity, callsign string) error {
	if hub.amanCommandService == nil || !hub.amanMutations || identity.session <= 0 {
		return nil
	}
	controller, err := hub.coordinationContextForIdentity(client, identity)
	if err != nil {
		return err
	}
	auth := aman.CommandContext{
		SessionID: identity.session, Airport: controller.Airport, Actor: controller.Actor,
		Role: controller.Role, ReceivedAt: controller.ReceivedAt,
	}
	ctx = aman.WithSession(ctx, auth.SessionID)
	command := aman.ReportGoAroundCommand{
		Metadata: aman.CommandMetadata{CommandID: "strip-go-around:" + uuid.NewString()},
		Callsign: aman.Callsign(callsign), DetectedAt: auth.ReceivedAt,
	}
	// A surveillance update can advance the revision between the read and
	// commit. Retry once with the same report ID and detection time.
	for attempt := 0; attempt < 2; attempt++ {
		command.Metadata.ExpectedRevision, err = hub.amanCommandService.CurrentRevision(ctx, auth.Airport)
		if err != nil {
			return err
		}
		_, err = hub.amanCommandService.ReportGoAround(ctx, auth, command)
		if err == nil || stableAMANError(err).Class != aman.ErrorRevisionConflict {
			return err
		}
	}
	return err
}

func handleAMANReportGoAround(ctx context.Context, client *Client, message Message) error {
	var wire events.AMANReportGoAroundMessage
	if err := decodeAMANMessage(message, events.AMANReportGoAroundType, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	detectedAt, err := parseAMANTime(wire.Data.DetectedAt)
	if err != nil {
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, err)
	}
	command := aman.ReportGoAroundCommand{Metadata: commandMetadata(wire.Data.AMANCommandMeta), Callsign: aman.Callsign(wire.Data.Callsign), DetectedAt: detectedAt}
	return runAMANCommand(ctx, client, command.Metadata.CommandID, func(auth aman.CommandContext) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.ReportGoAround(ctx, auth, command)
	})
}

func handleAMANConfirmGoAround(ctx context.Context, client *Client, message Message) error {
	return handleAMANGoAroundDecision(ctx, client, message, events.AMANConfirmGoAroundType, func(auth aman.CommandContext, data events.AMANGoAroundDecisionRequest) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.ConfirmGoAround(ctx, auth, aman.ConfirmGoAroundCommand{Metadata: commandMetadata(data.AMANCommandMeta), Callsign: aman.Callsign(data.Callsign), EpisodeID: data.EpisodeID})
	})
}

func handleAMANRejectGoAround(ctx context.Context, client *Client, message Message) error {
	return handleAMANGoAroundDecision(ctx, client, message, events.AMANRejectGoAroundType, func(auth aman.CommandContext, data events.AMANGoAroundDecisionRequest) (aman.CommandExecution, error) {
		return client.hub.amanCommandService.RejectGoAround(ctx, auth, aman.RejectGoAroundCommand{Metadata: commandMetadata(data.AMANCommandMeta), Callsign: aman.Callsign(data.Callsign), EpisodeID: data.EpisodeID})
	})
}

func handleAMANGoAroundDecision(ctx context.Context, client *Client, message Message, expected events.EventType, execute func(aman.CommandContext, events.AMANGoAroundDecisionRequest) (aman.CommandExecution, error)) error {
	var wire events.AMANGoAroundDecisionMessage
	if err := decodeAMANMessage(message, expected, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	return runAMANCommand(ctx, client, wire.Data.CommandID, func(auth aman.CommandContext) (aman.CommandExecution, error) { return execute(auth, wire.Data) })
}

func handleAMANFlightCommand(ctx context.Context, client *Client, message Message, expected events.EventType, execute func(aman.CommandContext, events.AMANFlightRequest) (aman.CommandExecution, error)) error {
	var wire events.AMANFlightMessage
	if err := decodeAMANMessage(message, expected, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	return runAMANCommand(ctx, client, wire.Data.CommandID, func(auth aman.CommandContext) (aman.CommandExecution, error) {
		return execute(auth, wire.Data)
	})
}

func runAMANCommand(ctx context.Context, client *Client, commandID string, execute func(aman.CommandContext) (aman.CommandExecution, error)) error {
	auth, err := client.hub.amanMessageContext(ctx, client)
	if err != nil {
		return rejectDecodedAMAN(ctx, client, commandID, err)
	}
	return executeAMANCommand(ctx, client, commandID, auth, execute)
}

func executeAMANCommand(ctx context.Context, client *Client, commandID string, auth aman.CommandContext, execute func(aman.CommandContext) (aman.CommandExecution, error)) error {
	execution, err := execute(auth)
	if err != nil {
		return rejectAMAN(ctx, client, commandID, execution.CurrentRevision, err)
	}
	slog.InfoContext(ctx, "AMAN command accepted", slog.String("command_id", commandID), slog.String("airport", auth.Airport), slog.String("actor", auth.Actor), slog.String("role", auth.Role), slog.Uint64("revision", uint64(execution.CurrentRevision)), slog.Bool("duplicate", execution.Duplicate))
	return nil
}

// The wrappers serve hub-owned metadata publication and direct tests. Request
// handlers pass their captured identity through the message-context variants.
func (hub *Hub) amanContext(client *Client) (aman.CommandContext, error) {
	return hub.amanContextForIdentity(client, client.identitySnapshot())
}
func (hub *Hub) amanMessageContext(ctx context.Context, client *Client) (aman.CommandContext, error) {
	return hub.amanContextForIdentity(client, client.messageIdentity(ctx))
}
func (hub *Hub) amanContextForIdentity(client *Client, identity clientIdentity) (aman.CommandContext, error) {
	auth, err := hub.coordinationContextForIdentity(client, identity)
	if err != nil {
		return aman.CommandContext{}, err
	}
	if identity.session == WaitingForEuroscopeConnectionSessionId || !auth.HasFMPAuthority() {
		return aman.CommandContext{}, &aman.DomainError{Class: aman.ErrorUnauthorized, Message: "AMAN command requires an FMP role"}
	}
	return aman.CommandContext{SessionID: identity.session, Airport: auth.Airport, Actor: auth.Actor, Role: auth.Role, ReceivedAt: auth.ReceivedAt, FMPAuthority: auth.FMPAuthority}, nil
}
func (hub *Hub) coordinationContext(client *Client) (coordinationrequest.CommandContext, error) {
	return hub.coordinationContextForIdentity(client, client.identitySnapshot())
}
func (hub *Hub) coordinationMessageContext(ctx context.Context, client *Client) (coordinationrequest.CommandContext, error) {
	return hub.coordinationContextForIdentity(client, client.messageIdentity(ctx))
}
func (hub *Hub) coordinationContextForIdentity(client *Client, identity clientIdentity) (coordinationrequest.CommandContext, error) {
	if client == nil || !client.IsAuthenticated() {
		return coordinationrequest.CommandContext{}, &aman.DomainError{Class: aman.ErrorUnauthorized, Message: "AMAN command requires an authenticated session"}
	}
	if identity.readOnly {
		return coordinationrequest.CommandContext{}, &aman.DomainError{Class: aman.ErrorUnauthorized, Message: "observer clients cannot mutate AMAN state"}
	}
	if !hub.amanMutations {
		return coordinationrequest.CommandContext{}, &aman.DomainError{Class: aman.ErrorReadOnly, Message: "AMAN controller mutations are read-only in the current rollout mode"}
	}
	now := time.Now
	if hub.amanNow != nil {
		now = hub.amanNow
	}
	return coordinationrequest.CommandContext{
		SessionID: identity.session, Airport: identity.airport, Actor: client.GetCid(), Role: hub.amanRoleForIdentity(identity),
		Controller: coordinationrequest.ControllerID(strings.TrimSpace(identity.callsign)), ReceivedAt: now().UTC(), FMPAuthority: hub.holdsForcedFMP(identity, client.GetCid()),
	}, nil
}
func (hub *Hub) amanRole(client *Client) string {
	if client == nil {
		return ""
	}
	return hub.amanRoleForIdentity(client.identitySnapshot())
}
func (hub *Hub) amanRoleForIdentity(identity clientIdentity) string {
	if hub.amanRoleForPosition != nil {
		return hub.amanRoleForPosition(identity.position)
	}
	definition, _ := hub.airports.Lookup(identity.airport)
	return definition.PositionForFrequency(identity.position).Name
}
func (hub *Hub) hasAMANFMPAuthority(client *Client) bool {
	return hub.hasAMANFMPAuthorityForIdentity(client, client.identitySnapshot())
}
func (hub *Hub) hasAMANFMPAuthorityForIdentity(client *Client, identity clientIdentity) bool {
	if client == nil || !client.IsAuthenticated() || identity.readOnly || identity.session == WaitingForEuroscopeConnectionSessionId {
		return false
	}
	return aman.IsFMPRole(hub.amanRoleForIdentity(identity)) || hub.holdsForcedFMP(identity, client.GetCid())
}

func rejectDecodedAMAN(ctx context.Context, client *Client, commandID string, err error) error {
	identity := client.messageIdentity(ctx)
	if commandID == "" {
		return err
	}
	revision := aman.SequenceRevision(0)
	if client != nil && client.hub != nil && client.hub.amanCommandService != nil && identity.airport != "" {
		if current, currentErr := client.hub.amanCommandService.CurrentRevision(aman.WithSession(ctx, identity.session), identity.airport); currentErr == nil {
			revision = current
		}
	}
	return rejectAMAN(ctx, client, commandID, revision, err)
}

func rejectAMAN(ctx context.Context, client *Client, commandID string, revision aman.SequenceRevision, err error) error {
	identity := client.messageIdentity(ctx)
	domain := stableAMANError(err)
	event, mapErr := events.NewAMANCommandRejectedEvent(commandID, revision, domain, retryableAMANError(domain.Class))
	if mapErr != nil {
		return mapErr
	}
	client.Enqueue(event)
	slog.WarnContext(ctx, "AMAN command rejected", slog.String("command_id", commandID), slog.String("airport", identity.airport), slog.Int("session", int(identity.session)),
		slog.String("actor", client.GetCid()), slog.String("code", string(domain.Class)), slog.String("reason", domain.Message), slog.Uint64("revision", uint64(revision)))
	return nil
}

func stableAMANError(err error) *aman.DomainError {
	var domain *aman.DomainError
	if errors.As(err, &domain) && domain != nil && domain.Class.Valid() {
		return domain
	}
	if errors.Is(err, coordinationrequest.ErrRevisionConflict) {
		return &aman.DomainError{Class: aman.ErrorRevisionConflict, Message: err.Error()}
	}
	if errors.Is(err, coordinationrequest.ErrUnauthorized) || errors.Is(err, coordinationrequest.ErrWrongRecipient) {
		return &aman.DomainError{Class: aman.ErrorUnauthorized, Message: err.Error()}
	}
	return &aman.DomainError{Class: aman.ErrorDependencyUnavailable, Message: "AMAN command could not be completed"}
}

func retryableAMANError(class aman.ErrorClass) bool {
	return class == aman.ErrorRevisionConflict || class == aman.ErrorDependencyUnavailable
}

func decodeAMANMessage(message Message, expected events.EventType, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(message.Message))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return invalidAMANPayload(err)
	}
	if err := ensureAMANEOF(decoder); err != nil {
		return err
	}
	var header struct {
		Type    events.EventType `json:"type"`
		Version int              `json:"version"`
	}
	if err := json.Unmarshal(message.Message, &header); err != nil {
		return invalidAMANPayload(err)
	}
	if header.Type != expected || header.Version != events.AMANWireVersion {
		return invalidAMANPayload(fmt.Errorf("expected %s version %d", expected, events.AMANWireVersion))
	}
	return nil
}

func ensureAMANEOF(decoder *json.Decoder) error {
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return invalidAMANPayload(errors.New("trailing JSON value"))
		}
		return invalidAMANPayload(err)
	}
	return nil
}

func invalidAMANPayload(err error) error {
	return &aman.DomainError{Class: aman.ErrorInvalidArgument, Message: "invalid AMAN command payload: " + err.Error()}
}

func parseAMANTime(value string) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil || parsed.Location() != time.UTC {
		return time.Time{}, invalidAMANPayload(errors.New("timestamp must be RFC3339 UTC"))
	}
	return parsed, nil
}

func commandMetadata(value events.AMANCommandMeta) aman.CommandMetadata {
	return aman.CommandMetadata{CommandID: value.CommandID, ExpectedRevision: aman.SequenceRevision(value.ExpectedRevision)}
}

func callsignPointer(value *string) *aman.Callsign {
	if value == nil {
		return nil
	}
	converted := aman.Callsign(*value)
	return &converted
}

func commandIDFromMessage(message Message) string {
	var value struct {
		Data struct {
			CommandID string `json:"command_id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(message.Message, &value)
	return value.Data.CommandID
}

func handleAMANRebuildArrivalSequence(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var wire events.AMANRebuildArrivalSequenceMessage
	if err := decodeAMANMessage(message, events.AMANRebuildArrivalSequenceType, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	auth, err := client.hub.amanMessageContext(ctx, client)
	if err != nil {
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, err)
	}
	execution, err := client.hub.amanCommandService.RebuildArrivalSequence(ctx, auth, aman.RebuildArrivalSequenceCommand{Metadata: commandMetadata(wire.Data)})
	publication := "published"
	if err != nil {
		var publicationErr *sequence.PublicationError
		if !errors.As(err, &publicationErr) {
			return rejectAMAN(ctx, client, wire.Data.CommandID, execution.CurrentRevision, err)
		}
		publication = "recovery_required"
	}
	outcome := aman.ArrivalSequenceRebuildOutcome{ReleaseOrder: []aman.Callsign{}, Diagnostics: []aman.RebuildDiagnostic{}}
	if err := json.Unmarshal(execution.Outcome.Payload, &outcome); err != nil {
		return err
	}
	if !execution.Changed || execution.Duplicate {
		publication = "snapshot_required"
	}
	if (publication != "published") && client.hub.amanStateProvider != nil {
		snapshot, snapshotErr := client.hub.amanStateProvider.CurrentAMANState(aman.WithSession(ctx, identity.session), auth.Airport)
		if snapshotErr == nil {
			client.Enqueue(snapshot)
			publication = "published"
		}
	}
	client.Enqueue(events.AMANArrivalSequenceRebuiltEvent{Version: events.AMANWireVersion, Data: events.AMANArrivalSequenceRebuiltResult{CommandID: wire.Data.CommandID, Revision: uint64(execution.Outcome.Revision), Changed: execution.Changed, Duplicate: execution.Duplicate, PublicationStatus: publication, ArrivalSequenceRebuildOutcome: outcome}})
	return nil
}
