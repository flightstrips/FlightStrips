package frontend

import (
	"FlightStrips/internal/config"
	internalModels "FlightStrips/internal/models"
	"FlightStrips/internal/services"
	"FlightStrips/internal/shared"
	"FlightStrips/pkg/events"
	euroscope "FlightStrips/pkg/events/euroscope"
	"FlightStrips/pkg/events/frontend"
	boardModels "FlightStrips/pkg/models"
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	gorilla "github.com/gorilla/websocket"
)

type Message = shared.Message[frontend.EventType]

type pdcInvalidValidationStripReevaluator interface {
	ReevaluatePdcInvalidValidationForStrip(ctx context.Context, session int32, strip *internalModels.Strip, activeDepartureRunways []string, publish bool, forceReactivate bool) error
	ReevaluatePdcInvalidValidation(ctx context.Context, session int32, callsign string, publish bool, forceReactivate bool) error
}

type departureValidationStripReevaluator interface {
	ReevaluateDepartureValidation(ctx context.Context, session int32, callsign string, publish bool, forceReactivate bool) error
}

// validBays is the set of bay values that the frontend is permitted to move a strip to.
// Any move event carrying a bay outside this set is rejected.
var validBays = map[string]bool{
	shared.BAY_NOT_CLEARED: true,
	shared.BAY_CLEARED:     true,
	shared.BAY_PUSH:        true,
	shared.BAY_TAXI:        true,
	shared.BAY_TAXI_LWR:    true,
	shared.BAY_TAXI_TWR:    true,
	shared.BAY_DEPART:      true,
	shared.BAY_AIRBORNE:    true,
	shared.BAY_FINAL:       true,
	shared.BAY_RWY_ARR:     true,
	shared.BAY_TWY_ARR:     true,
	shared.BAY_STAND:       true,
	shared.BAY_HIDDEN:      true,
	shared.BAY_ARR_HIDDEN:  true,
	shared.BAY_CONTROLZONE: true,
}

func handleTokenEvent(ctx context.Context, client *Client, message Message) error {
	var event events.AuthenticationEvent
	if err := message.JsonUnmarshal(&event); err != nil {
		return err
	}

	user, err := client.hub.authenticationService.Validate(event.Token)
	if err != nil {
		slog.InfoContext(ctx, "Token re-validation failed, disconnecting client", slog.String("cid", client.GetCid()), slog.Any("error", err))
		_ = client.GetConnection().WriteMessage(gorilla.CloseMessage,
			gorilla.FormatCloseMessage(gorilla.CloseNormalClosure, "token invalid"))
		client.GetConnection().Close()
		return err
	}

	if user.GetCid() != client.GetCid() {
		return shared.RejectAction("frontend token cannot change authenticated CID")
	}
	client.SetUser(user)
	if version := strings.TrimSpace(event.Version); version != "" {
		client.version = version
	}
	return nil
}

func handleGenerateSquawk(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var generateSquawk frontend.GenerateSquawkRequest
	err := message.JsonUnmarshal(&generateSquawk)
	if err != nil {
		return err
	}

	if err := shared.DispatchCommand(ctx, identity.session, euroscope.GenerateSquawkEvent{Callsign: generateSquawk.Callsign}, func() {
		client.hub.server.GetEuroscopeHub().SendGenerateSquawk(identity.session, client.GetCid(), generateSquawk.Callsign)
	}); err != nil {
		return err
	}
	return nil
}

func handleMove(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var move frontend.MoveEvent
	err := message.JsonUnmarshal(&move)
	if err != nil {
		return err
	}

	orderingVersion := int32(0)
	if move.Revision != nil {
		before, err := client.hub.server.GetStripRepository().GetByCallsign(ctx, identity.session, move.Callsign)
		if err != nil {
			return err
		}
		orderingVersion = move.Revision.Version
		if before.Bay != move.Bay {
			orderingVersion += 2
			if before.Bay == "RUNWAY" && before.BoardState != nil && before.BoardState.Annotations.RunwayMark != "" {
				// Retiring a runway mark consumes one additional board revision.
				orderingVersion++
			}
		}
		ctx = services.WithWorkflowRevision(ctx, services.WorkflowRevision{StripID: move.Revision.StripID, Version: move.Revision.Version, Definition: move.Revision.Definition})
	}
	ctx = services.WithManualStripPlacement(ctx, move.ManualPlacement)
	ctx = shared.WithAssumeOnClear(ctx, move.AssumeOnClear)
	if err := client.hub.stripService.MoveFrontendStrip(ctx, identity.session, move.Callsign, move.Bay, client.GetCid(), identity.airport, identity.position, move.Clearance, move.ConfirmedRemoval); err != nil {
		return err
	}

	if !move.Ordered {
		return nil
	}

	strip, err := client.hub.server.GetStripRepository().GetByCallsign(ctx, identity.session, move.Callsign)
	if err != nil {
		return err
	}
	if strip.Bay != move.Bay {
		return nil
	}
	if move.Revision != nil {
		ctx = services.WithWorkflowRevision(ctx, services.WorkflowRevision{StripID: move.Revision.StripID, Version: orderingVersion, Definition: move.Revision.Definition})
	}
	return client.hub.stripService.MoveStripBetween(ctx, identity.session, move.Callsign, move.InsertAfter, move.Bay)
}

func handleStripUpdate(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var event frontend.UpdateStripDataEvent
	err := message.JsonUnmarshal(&event)
	if err != nil {
		return err
	}

	if event.Revision != nil && client.selection.board != nil && event.Revision.Definition != client.selection.board.DefinitionRevision {
		return shared.RejectAction("stale definition revision")
	}
	if event.Altitude != nil {
		if err := validateClimbFlightLevel(int(*event.Altitude), airportTransitionAltitude(client.hub.airports, identity.airport)); err != nil {
			return shared.RejectAction(err.Error())
		}
	}
	service := client.hub.getStripUpdateService()
	if service == nil {
		return errors.New("strip update service not available")
	}

	return service.UpdateStrip(ctx, FrontendStripUpdateRequest{
		Session:  identity.session,
		Cid:      client.GetCid(),
		Position: identity.position,
		Event:    event,
	})
}

func stringPtrValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func stringPtrsEqual(left, right *string) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func int32PtrsEqual(left, right *int32) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func handleNextControllerSelect(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.NextControllerSelectEvent
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}
	if strings.TrimSpace(req.Callsign) == "" {
		return errors.New("callsign is required")
	}
	return client.hub.server.SelectNextControllerContext(ctx, identity.session, req.Callsign, identity.position, req.Sector)
}

func handleCoordinationTransferRequest(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.CoordinationTransferRequestEvent
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}
	position := identity.position
	s := client.hub.server
	stripRepo := s.GetStripRepository()

	strip, err := stripRepo.GetByCallsign(ctx, identity.session, req.Callsign)
	if err != nil {
		return err
	}

	if strip.IsValidationLocked() {
		return errors.New("strip is locked by an active validation")
	}

	if strip.Owner == nil || *strip.Owner != position {
		return errors.New("cannot transfer strip which is not assumed")
	}

	target := req.To
	if target == "" {
		if len(strip.NextOwners) == 0 {
			return errors.New("cannot transfer strip without a next controller")
		}
		target = strip.NextOwners[0]
	}
	if err := client.hub.stripService.CreateCoordinationTransfer(ctx, identity.session, req.Callsign, position, target); err != nil {
		return err
	}
	if req.StartReqTransfer {
		rollback := func(cause error) error {
			if err := client.hub.stripService.CancelCoordinationTransfer(ctx, identity.session, req.Callsign, position); err != nil {
				return errors.Join(cause, err)
			}
			return cause
		}
		allowOverride := strip.ValidationStatus != nil &&
			strip.ValidationStatus.IssueType == internalModels.ValidationIssueTypeReadyTransferTsat &&
			!strip.ValidationStatus.Active &&
			strip.ValidationStatus.ContextKey == readyTransferTsatContext(strip)
		cdmService, ok := any(s.GetCdmService()).(interface {
			HandleReadyTransfer(context.Context, int32, string, string, string, bool) error
		})
		if !ok {
			return rollback(errors.New("ready-transfer CDM service is not configured"))
		}
		if err := cdmService.HandleReadyTransfer(ctx, identity.session, req.Callsign, position, "ATC", allowOverride); err != nil {
			if errors.Is(err, shared.ErrReadyTransferTsatOutsideWindow) {
				validationSetter, ok := any(client.hub.stripService).(interface {
					SetReadyTransferValidation(context.Context, int32, string, string) error
				})
				if !ok {
					return rollback(errors.Join(err, errors.New("ready-transfer validation is not configured")))
				}
				if setErr := validationSetter.SetReadyTransferValidation(ctx, identity.session, req.Callsign, position); setErr != nil {
					return rollback(errors.Join(err, setErr))
				}
			}
			return rollback(err)
		}
		if err := client.hub.stripService.UpdateStartReq(ctx, identity.session, req.Callsign, true); err != nil {
			return rollback(err)
		}
		if strip.Bay == shared.BAY_STAND {
			if err := client.hub.stripService.UpdateStartReq(ctx, identity.session, req.Callsign, false); err != nil {
				return rollback(err)
			}
		}
		if service, ok := any(s.GetCdmService()).(interface {
			RecordAobtForTransfer(context.Context, int32, string) error
		}); ok {
			if err := service.RecordAobtForTransfer(ctx, identity.session, req.Callsign); err != nil {
				return rollback(err)
			}
		}
	}

	if strip.Marked {
		if err := client.hub.stripService.UpdateMarked(ctx, identity.session, req.Callsign, false); err != nil {
			slog.WarnContext(ctx, "handleCoordinationTransferRequest: transfer succeeded but failed to clear mark",
				slog.String("callsign", req.Callsign),
				slog.Int("session", int(identity.session)),
				slog.Any("error", err),
			)
		}
	}

	return nil
}

func readyTransferTsatContext(strip *internalModels.Strip) string {
	if strip == nil || strip.EffectiveTsat() == nil {
		return ""
	}
	return strings.TrimSpace(*strip.EffectiveTsat())
}

func handleCoordinationAssumeRequest(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.CoordinationAssumeRequestEvent
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}
	return client.hub.stripService.AssumeStripCoordination(ctx, identity.session, req.Callsign, identity.position)
}

func handleCoordinationRejectRequest(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.CoordinationRejectRequestEvent
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}
	return client.hub.stripService.RejectCoordination(ctx, identity.session, req.Callsign, identity.position)
}

func handleCoordinationFreeRequest(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.CoordinationFreeRequestEvent
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}
	strip, err := client.hub.server.GetStripRepository().GetByCallsign(ctx, identity.session, req.Callsign)
	if err != nil {
		return err
	}
	if strip.IsValidationLocked() {
		return errors.New("strip is locked by an active validation")
	}
	return client.hub.stripService.FreeStrip(ctx, identity.session, req.Callsign, identity.position)
}

func handleCoordinationCancelTransferRequest(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.CoordinationCancelTransferRequestEvent
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}
	return client.hub.stripService.CancelCoordinationTransfer(ctx, identity.session, req.Callsign, identity.position)
}

func handleCoordinationForceAssumeRequest(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.CoordinationForceAssumeRequestEvent
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}
	if err := client.hub.stripService.ForceAssumeStrip(ctx, identity.session, req.Callsign, identity.position); err != nil {
		return err
	}

	if req.RequestID == "" {
		return nil
	}

	strip, err := client.hub.server.GetStripRepository().GetByCallsign(ctx, identity.session, req.Callsign)
	if err != nil {
		return err
	}

	owner := ""
	if strip.Owner != nil {
		owner = *strip.Owner
	}
	client.Enqueue(frontend.CoordinationForceAssumeResultEvent{
		Callsign:   req.Callsign,
		RequestID:  req.RequestID,
		Owner:      owner,
		NextOwners: strip.NextOwners,
	})
	return nil
}

func handleCoordinationTagRequest(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.CoordinationTagRequestEvent
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}
	strip, err := client.hub.server.GetStripRepository().GetByCallsign(ctx, identity.session, req.Callsign)
	if err != nil {
		return err
	}
	if strip.IsValidationLocked() {
		return errors.New("strip is locked by an active validation")
	}
	return client.hub.stripService.CreateTagRequest(ctx, identity.session, req.Callsign, identity.position)
}

func handleCoordinationAcceptTagRequest(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.CoordinationAcceptTagRequestEvent
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}
	strip, err := client.hub.server.GetStripRepository().GetByCallsign(ctx, identity.session, req.Callsign)
	if err != nil {
		return err
	}
	if strip.IsValidationLocked() {
		return errors.New("strip is locked by an active validation")
	}
	return client.hub.stripService.AcceptTagRequest(ctx, identity.session, req.Callsign, identity.position)
}

func handleUpdateOrder(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var event frontend.UpdateOrderEvent
	err := message.JsonUnmarshal(&event)
	if err != nil {
		return err
	}

	s := client.hub.server
	stripRepo := s.GetStripRepository()

	strip, err := stripRepo.GetByCallsign(ctx, identity.session, event.Callsign)
	if err != nil {
		return err
	}

	if strip.IsValidationLocked() {
		return errors.New("strip is locked by an active validation")
	}

	if strip.Bay == "" {
		return errors.New("cannot update order of a strip which is not in a bay")
	}

	if strip.Owner != nil && *strip.Owner != "" && *strip.Owner != identity.position {
		return shared.RejectAction("not authorized: strip is owned by another controller")
	}

	return client.hub.stripService.MoveStripBetween(ctx, identity.session, event.Callsign, event.InsertAfter, strip.Bay)
}

func handleSendMessage(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.SendMessageEvent
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}
	if req.Format != "" && req.Format != "AUTO" && req.Format != "SMALL" && req.Format != "LARGE" {
		return errors.New("invalid message format")
	}

	recipients := req.Recipients
	if recipients == nil {
		recipients = []string{}
	}
	if len(req.RecipientPositions) > 0 && len(req.RecipientPositions) != len(recipients) {
		return errors.New("recipient positions must match configured recipients")
	}

	msg := frontend.MessageReceivedEvent{
		ID:          client.hub.NextMessageID(),
		Sender:      identity.position,
		Text:        req.Text,
		IsBroadcast: len(recipients) == 0,
		Recipients:  recipients,
		Format:      req.Format,
	}

	client.hub.storeMessage(identity.session, msg)
	if err := client.hub.dispatchMessageToPositions(identity.session, msg, client.GetCid(), req.RecipientPositions); err != nil {
		client.hub.removeStoredMessage(identity.session, msg.ID)
		return err
	}
	return nil
}

func handleAcknowledgeMessage(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.AcknowledgeMessageEvent
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}
	if req.ID <= 0 {
		return shared.RejectAction("message ID must be positive")
	}
	return client.hub.acknowledgeMessage(identity.session, req.ID, identity.position)
}

func handleCdmReady(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var event frontend.CdmReadyEvent
	if err := message.JsonUnmarshal(&event); err != nil {
		return err
	}

	cdmService := client.hub.server.GetCdmService()
	if event.Rea {
		reaService, ok := cdmService.(interface {
			HandleReaRequest(context.Context, int32, string, string, string) error
		})
		if !ok {
			return errors.New("CDM REA service not available")
		}
		return reaService.HandleReaRequest(ctx, identity.session, event.Callsign, identity.position, "ATC")
	}
	return cdmService.HandleReadyRequest(ctx, identity.session, event.Callsign, identity.position, "ATC")
}

// handleCdmOffBlock is the RADIS EOBT box: off-block stamps AOBT now, sends it
// to vIFF and sets PUSH in EuroScope; the reverse clears AOBT and the PUSH.
func handleCdmOffBlock(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var event frontend.CdmOffBlockEvent
	if err := message.JsonUnmarshal(&event); err != nil {
		return err
	}
	if event.Callsign == "" {
		return errors.New("callsign is required")
	}
	strips, ok := client.hub.stripService.(interface {
		AuthorizeOffBlock(context.Context, int32, string, string, string, string, boardModels.StripRevision) error
		SetOffBlockGroundState(context.Context, int32, string, string, string, bool) error
	})
	if !ok {
		return errors.New("regional strip service not available")
	}
	if err := strips.AuthorizeOffBlock(ctx, identity.session, event.Callsign, client.GetCid(), identity.airport, identity.position, event.Revision); err != nil {
		return err
	}
	service, ok := any(client.hub.server.GetCdmService()).(interface {
		RecordAobtForTransfer(context.Context, int32, string) error
		ClearAobt(context.Context, int32, string) error
	})
	if !ok {
		return errors.New("CDM AOBT service not available")
	}
	var err error
	if event.OffBlock {
		err = service.RecordAobtForTransfer(ctx, identity.session, event.Callsign)
	} else {
		err = service.ClearAobt(ctx, identity.session, event.Callsign)
	}
	if err != nil {
		return err
	}
	if err := strips.SetOffBlockGroundState(ctx, identity.session, event.Callsign, client.GetCid(), identity.airport, event.OffBlock); err != nil {
		return err
	}
	// A cleared AOBT is omitted from CDM events; the full strip carries the reset.
	client.hub.SendStripUpdate(identity.session, event.Callsign)
	return nil
}

func handleCdmDeicePlatformUpdate(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var event frontend.CdmDeicePlatformUpdateEvent
	if err := message.JsonUnmarshal(&event); err != nil {
		return err
	}

	return client.hub.server.GetCdmService().HandleDeicePlatformUpdate(
		ctx,
		identity.session,
		event.Callsign,
		event.Platform,
	)
}

func handleClxOverrideValidation(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var event frontend.ClxOverrideValidationAction
	if err := message.JsonUnmarshal(&event); err != nil {
		return err
	}
	if event.Callsign == "" || event.OverrideKey == "" {
		return errors.New("callsign and override_key are required")
	}

	client.hub.setClxOverride(identity.session, event.OverrideKey)
	client.hub.SendStripUpdate(identity.session, event.Callsign)
	return nil
}

func handleClxUpdateTobt(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var event frontend.ClxUpdateTobtAction
	if err := message.JsonUnmarshal(&event); err != nil {
		return err
	}
	if event.Callsign == "" {
		return errors.New("callsign is required")
	}

	cdmService := client.hub.server.GetCdmService()
	if cdmService == nil {
		return errors.New("CDM service not available")
	}

	tobt := roundedClxTobt(time.Now().UTC())
	if manual := strings.ReplaceAll(strings.TrimSpace(event.Tobt), ":", ""); manual != "" {
		if len(manual) != 4 || !isDigits(manual) || manual[:2] > "23" || manual[2:] > "59" {
			client.hub.SendStripUpdate(identity.session, event.Callsign)
			return nil
		}
		tobt = manual
	}
	if err := cdmService.HandleClxTobtUpdate(ctx, identity.session, event.Callsign, tobt, identity.position, "ATC"); err != nil {
		return err
	}
	client.hub.SendStripUpdate(identity.session, event.Callsign)
	return nil
}

func isDigits(value string) bool {
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func roundedClxTobt(now time.Time) string {
	target := now.Add(15 * time.Minute)
	if remainder := target.Minute() % 5; remainder != 0 {
		target = target.Add(time.Duration(5-remainder) * time.Minute)
	}
	return time.Date(target.Year(), target.Month(), target.Day(), target.Hour(), target.Minute(), 0, 0, time.UTC).Format("1504")
}

func isValidFrontendClockValue(value string) bool {
	if len(value) != 4 {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	hour := int(value[0]-'0')*10 + int(value[1]-'0')
	minute := int(value[2]-'0')*10 + int(value[3]-'0')
	return hour <= 23 && minute <= 59
}

func handleReleasePoint(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var event frontend.ReleasePointEvent
	if err := message.JsonUnmarshal(&event); err != nil {
		return err
	}
	strip, err := client.hub.server.GetStripRepository().GetByCallsign(ctx, identity.session, event.Callsign)
	if err != nil {
		return err
	}
	if err := client.hub.stripService.ApplyReleasePoint(ctx, identity.session, event.Callsign, event.ReleasePoint, identity.position); err != nil {
		return err
	}
	isOwner := strip.Owner == nil || *strip.Owner == "" || *strip.Owner == identity.position
	if !isOwner {
		return nil
	}
	return client.hub.server.GetStripRepository().AppendControllerModifiedField(ctx, identity.session, event.Callsign, "release_point")
}

func handleAcknowledgeUnexpectedChange(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var event frontend.AcknowledgeUnexpectedChangeEvent
	if err := message.JsonUnmarshal(&event); err != nil {
		return err
	}

	s := client.hub.server
	stripRepo := s.GetStripRepository()
	if err := stripRepo.RemoveUnexpectedChangeField(ctx, identity.session, event.Callsign, event.FieldName); err != nil {
		return err
	}
	if err := stripRepo.AppendControllerModifiedField(ctx, identity.session, event.Callsign, event.FieldName); err != nil {
		return err
	}
	client.hub.SendStripUpdate(identity.session, event.Callsign)
	return nil
}

func handleStartReq(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var event frontend.StartReqEvent
	if err := message.JsonUnmarshal(&event); err != nil {
		return err
	}
	if event.StartReq {
		cdmService := client.hub.server.GetCdmService()
		if err := cdmService.HandleReadyRequest(ctx, identity.session, event.Callsign, identity.position, "ATC"); err != nil {
			return err
		}
	}
	return client.hub.stripService.UpdateStartReq(ctx, identity.session, event.Callsign, event.StartReq)
}

func handleMarked(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var event frontend.MarkedEvent
	if err := message.JsonUnmarshal(&event); err != nil {
		return err
	}
	return client.hub.stripService.UpdateMarked(ctx, identity.session, event.Callsign, event.Marked)
}

func handleRunwayClearance(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var event frontend.RunwayClearanceEvent
	if err := message.JsonUnmarshal(&event); err != nil {
		return err
	}
	return client.hub.stripService.RunwayClearance(ctx, identity.session, event.Callsign, client.GetCid(), identity.airport)
}

func handleRunwayConfirmation(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var event frontend.RunwayConfirmationEvent
	if err := message.JsonUnmarshal(&event); err != nil {
		return err
	}
	return client.hub.stripService.RunwayConfirmation(ctx, identity.session, event.Callsign, identity.position)
}

func handleResetRunwayClearance(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var event frontend.ResetRunwayClearanceEvent
	if err := message.JsonUnmarshal(&event); err != nil {
		return err
	}
	return client.hub.stripService.ResetRunwayClearance(ctx, identity.session, event.Callsign, identity.position)
}

func handleIssuePdcClearance(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.IssuePdcClearanceRequest
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}

	ctx = shared.WithAssumeOnClear(ctx, req.AssumeOnClear)
	if err := client.hub.pdcService.IssueClearance(ctx, req.Callsign, req.Remarks, client.GetCid(), identity.session); err != nil {
		return err
	}
	if service, ok := any(client.hub.server.GetCdmService()).(interface {
		HandleClearanceTobt(context.Context, int32, string) error
	}); ok {
		return service.HandleClearanceTobt(ctx, identity.session, req.Callsign)
	}
	return nil
}

func handlePdcManualStateChange(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.PdcManualStateChangeRequest
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}

	return client.hub.pdcService.ManualStateChange(ctx, req.Callsign, identity.session, req.State)
}

func handleRevertToVoice(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.RevertToVoiceRequest
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}

	return client.hub.pdcService.RevertToVoice(ctx, req.Callsign, identity.session, client.GetCid())
}

func handleCreateTacticalStrip(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.CreateTacticalStripAction
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}

	validTypes := map[string]bool{"MEMAID": true, "CROSSING": true, "START": true, "LAND": true}
	if !validTypes[req.StripType] {
		return errors.New("invalid tactical strip type: " + req.StripType)
	}
	if req.Bay == "" {
		return errors.New("bay is required")
	}
	if !validBays[req.Bay] {
		return errors.New("invalid bay: " + req.Bay)
	}
	if req.StripType == "MEMAID" && req.Label == "" {
		return errors.New("label is required for MEMAID strips")
	}
	if req.StripType == "START" || req.StripType == "LAND" {
		switch req.Bay {
		case shared.BAY_TWY_ARR, shared.BAY_TAXI, shared.BAY_TAXI_LWR:
			if req.Label == "" {
				return errors.New("runway label is required for START and LAND strips in taxiway bays")
			}
			validRunways := config.GetRunways()
			isValid := false
			for _, rwy := range validRunways {
				if rwy == req.Label {
					isValid = true
					break
				}
			}
			if !isValid {
				return errors.New("invalid runway: " + req.Label)
			}
		case shared.BAY_RWY_ARR, shared.BAY_DEPART:
			if req.Label != "" {
				return errors.New("runway label is not allowed for START and LAND strips in this bay")
			}
		default:
			return errors.New("START and LAND strips are not valid in bay: " + req.Bay)
		}
	}

	tacticalRepo := client.hub.server.GetTacticalStripRepository()
	if tacticalRepo == nil {
		return errors.New("tactical strip repository not available")
	}

	var aircraft *string
	if req.Aircraft != "" {
		a := req.Aircraft
		aircraft = &a
	}

	var ts *internalModels.TacticalStrip
	var err error
	if appender, ok := tacticalRepo.(interface {
		CreateAtEndOfBay(context.Context, int32, string, string, string, *string, string, int32) (*internalModels.TacticalStrip, error)
	}); ok {
		ts, err = appender.CreateAtEndOfBay(ctx, identity.session, req.StripType, req.Bay, req.Label, aircraft, identity.position, 1000)
	} else {
		var maxSeq int32
		maxSeq, err = tacticalRepo.GetMaxSequenceInBayUnified(ctx, identity.session, req.Bay)
		if err == nil {
			ts, err = tacticalRepo.Create(ctx, identity.session, req.StripType, req.Bay, req.Label, aircraft, identity.position, maxSeq+1000)
		}
	}
	if err != nil {
		return err
	}

	client.hub.SendTacticalStripCreated(identity.session, MapTacticalStripToPayload(ts))
	return nil
}

func handleDeleteTacticalStrip(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.DeleteTacticalStripAction
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}

	tacticalRepo := client.hub.server.GetTacticalStripRepository()
	if tacticalRepo == nil {
		return errors.New("tactical strip repository not available")
	}

	ts, err := tacticalRepo.GetByID(ctx, req.ID, identity.session)
	if err != nil {
		return err
	}
	if ts.Owner != identity.position {
		return errors.New("only the tactical strip owner can delete it")
	}

	if err := tacticalRepo.Delete(ctx, req.ID, identity.session); err != nil {
		return err
	}

	client.hub.SendTacticalStripDeleted(identity.session, req.ID, ts.Bay)
	return nil
}

func handleConfirmTacticalStrip(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.ConfirmTacticalStripAction
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}

	tacticalRepo := client.hub.server.GetTacticalStripRepository()
	if tacticalRepo == nil {
		return errors.New("tactical strip repository not available")
	}

	ts, err := tacticalRepo.GetByID(ctx, req.ID, identity.session)
	if err != nil {
		return err
	}

	if ts.Type != internalModels.TacticalStripTypeMemaid && ts.Type != internalModels.TacticalStripTypeCrossing {
		return errors.New("confirm is only valid for MEMAID and CROSSING strips")
	}
	if ts.Owner == identity.position {
		return errors.New("owner cannot confirm their own " + ts.Type + " strip")
	}

	ts, err = tacticalRepo.Confirm(ctx, req.ID, identity.session, identity.position)
	if err != nil {
		return err
	}

	client.hub.SendTacticalStripUpdated(identity.session, MapTacticalStripToPayload(ts))
	return nil
}

func handleForceAssumeTacticalStrip(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.ForceAssumeTacticalStripAction
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}

	tacticalRepo := client.hub.server.GetTacticalStripRepository()
	if tacticalRepo == nil {
		return errors.New("tactical strip repository not available")
	}

	ts, err := tacticalRepo.ForceAssume(ctx, req.ID, identity.session, identity.position)
	if err != nil {
		return err
	}

	client.hub.SendTacticalStripUpdated(identity.session, MapTacticalStripToPayload(ts))
	return nil
}

func handleMarkTacticalStrip(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.MarkTacticalStripAction
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}

	tacticalRepo := client.hub.server.GetTacticalStripRepository()
	if tacticalRepo == nil {
		return errors.New("tactical strip repository not available")
	}

	ts, err := tacticalRepo.GetByID(ctx, req.ID, identity.session)
	if err != nil {
		return err
	}
	if ts.Owner != identity.position {
		return errors.New("only the tactical strip owner can mark it")
	}

	ts, err = tacticalRepo.UpdateMarked(ctx, req.ID, identity.session, req.Marked)
	if err != nil {
		return err
	}
	client.hub.SendTacticalStripUpdated(identity.session, MapTacticalStripToPayload(ts))
	return nil
}

func handleStartTacticalTimer(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.StartTacticalTimerAction
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}

	tacticalRepo := client.hub.server.GetTacticalStripRepository()
	if tacticalRepo == nil {
		return errors.New("tactical strip repository not available")
	}

	ts, err := tacticalRepo.GetByID(ctx, req.ID, identity.session)
	if err != nil {
		return err
	}
	if ts.Type != internalModels.TacticalStripTypeStart && ts.Type != internalModels.TacticalStripTypeLand {
		return errors.New("timer is only valid for START and LAND strips")
	}
	if ts.Owner != identity.position {
		return errors.New("only the tactical strip owner can start its timer")
	}
	if ts.TimerStart != nil {
		return errors.New("tactical strip timer has already started")
	}

	ts, err = tacticalRepo.StartTimer(ctx, req.ID, identity.session, identity.position)
	if err != nil {
		return err
	}
	client.hub.SendTacticalStripUpdated(identity.session, MapTacticalStripToPayload(ts))
	return nil
}

func handleMoveTacticalStrip(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.MoveTacticalStripAction
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}

	tacticalRepo := client.hub.server.GetTacticalStripRepository()
	if tacticalRepo == nil {
		return errors.New("tactical strip repository not available")
	}

	ts, err := tacticalRepo.GetByID(ctx, req.ID, identity.session)
	if err != nil {
		return err
	}
	if ts.Owner != identity.position {
		return errors.New("only the tactical strip owner can move it")
	}

	bay := req.Bay
	if bay != "" {
		if bay == shared.BAY_NOT_CLEARED {
			return errors.New("tactical strips cannot be moved to the not-cleared bay")
		}
		if !validBays[bay] {
			slog.WarnContext(ctx, "handleMoveTacticalStrip: rejecting move event with invalid bay",
				slog.Int64("id", req.ID),
				slog.String("bay", bay))
			return errors.New("invalid bay: " + bay)
		}
	} else {
		bay = ts.Bay
	}

	return client.hub.stripService.MoveTacticalStripBetween(ctx, identity.session, req.ID, req.InsertAfter, bay)
}

func handleMissedApproach(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.MissedApproachRequestEvent
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}
	if err := client.hub.stripService.MissedApproach(ctx, identity.session, req.Callsign, identity.position); err != nil {
		return err
	}

	client.hub.SendGoAround(identity.session, req.Callsign)
	if err := client.hub.reportStripGoAround(ctx, client, identity, req.Callsign); err != nil {
		// The strip move and transfer have already succeeded.
		slog.WarnContext(ctx, "missed approach: AMAN go-around report failed",
			slog.Int("session", int(identity.session)), slog.String("airport", identity.airport),
			slog.String("callsign", req.Callsign), slog.Any("error", err))
	}
	return nil
}

func handleCreateManualFPL(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.CreateManualFPLAction
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}
	return client.hub.stripService.CreateManualFPL(ctx, identity.session, req, client.GetCid(), identity.airport)
}

func handleCreateVFRFPL(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.CreateVFRFPLAction
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}
	return client.hub.stripService.CreateVFRFPL(ctx, identity.session, req, client.GetCid())
}

func handleUpdateRunwayStatus(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var event frontend.UpdateRunwayStatusAction
	if err := message.JsonUnmarshal(&event); err != nil {
		return err
	}

	validStatuses := map[string]bool{"OPEN": true, "LOW_VIS": true, "CLOSED": true}
	if !validStatuses[event.Status] {
		return errors.New("invalid runway status")
	}

	sessionRepo := client.hub.server.GetSessionRepository()
	session, err := sessionRepo.GetByID(ctx, identity.session)
	if err != nil {
		return err
	}

	if session.ActiveRunways.RunwayStatus == nil {
		session.ActiveRunways.RunwayStatus = make(map[string]string)
	}
	session.ActiveRunways.RunwayStatus[event.Pair] = event.Status

	if err = sessionRepo.UpdateActiveRunways(ctx, identity.session, session.ActiveRunways); err != nil {
		return err
	}

	client.hub.server.GetCdmService().SyncAirportLvoFromRunwayStatus(ctx, session.Airport, session.ActiveRunways.RunwayStatus)

	client.hub.SendRunwayConfiguration(
		identity.session,
		session.ActiveRunways.DepartureRunways,
		session.ActiveRunways.ArrivalRunways,
		session.ActiveRunways.RunwayStatus,
	)
	return nil
}

func handleAcknowledgeValidationStatus(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.AcknowledgeValidationStatusAction
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}
	if client.hub.validationService == nil {
		return errors.New("acknowledge_validation_status: validation service is not configured")
	}
	return client.hub.validationService.AcknowledgeValidationStatus(ctx, identity.session, req.Callsign, req.ActivationKey, identity.position)
}

func handleSendPrivateMessage(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var req frontend.SendPrivateMessageEvent
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}
	event := euroscope.SendPrivateMessageEvent{
		Callsign: req.Callsign,
		Message:  req.Message,
	}
	euroscopeHub := client.hub.server.GetEuroscopeHub()
	if err := shared.DispatchCommand(ctx, identity.session, event, func() { euroscopeHub.Send(identity.session, client.GetCid(), event) }); err != nil {
		return err
	}
	return nil
}

func handleStandOccupy(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var action frontend.StandOccupyAction
	if err := message.JsonUnmarshal(&action); err != nil {
		return err
	}

	block, err := client.hub.standActionService.CreateBlock(ctx, identity.session, identity.airport, identity.position, action.Stand, action.Reason)
	if err != nil {
		return rejectStandAction(client, message.Type, action.Stand, "", nil, err)
	}

	client.hub.SendStandBlockBroadcast(identity.session, action.Stand, &frontend.StandBlockEntry{
		Stand:     block.Stand,
		ID:        block.ID,
		BlockType: block.BlockType,
		Blocks:    standBlockNeighbors(identity.airport, block.Stand),
		Reason:    block.Reason,
		CreatedBy: block.CreatedBy,
		Version:   block.Version,
	})

	return nil
}

func handleStandVacate(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var action frontend.StandVacateAction
	if err := message.JsonUnmarshal(&action); err != nil {
		return err
	}

	block, err := client.hub.standActionService.RemoveBlock(ctx, identity.session, identity.position, action.BlockID, action.Version)
	if err != nil {
		return rejectStandAction(client, message.Type, action.Stand, "", &action.Version, err)
	}
	client.hub.SendStandBlockBroadcast(identity.session, block.Stand, nil, block.ID)
	return nil
}

func handleStandAutomaticRequest(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var action frontend.StandAutomaticRequestAction
	if err := message.JsonUnmarshal(&action); err != nil {
		return err
	}
	result, err := client.hub.standActionService.Allocate(ctx, identity.session, identity.airport, identity.position, action.Callsign, action.Version, action.AssignmentID)
	return publishStandAction(client, message.Type, action.Callsign, "", &action.Version, result, err)
}

func handleStandManualRequest(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var action frontend.StandManualRequestAction
	if err := message.JsonUnmarshal(&action); err != nil {
		return err
	}
	result, err := client.hub.standActionService.AssignManually(ctx, identity.session, identity.airport, identity.position, action.Callsign, action.Stand, action.Version, action.AssignmentID)
	return publishStandAction(client, message.Type, action.Callsign, action.Stand, &action.Version, result, err)
}

func handleStandConfirmedOverride(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var action frontend.StandConfirmedOverrideAction
	if err := message.JsonUnmarshal(&action); err != nil {
		return err
	}
	result, err := client.hub.standActionService.Override(ctx, identity.session, identity.airport, identity.position, action.Callsign, action.Stand, action.Reason, action.Version, action.AssignmentID)
	return publishStandAction(client, message.Type, action.Callsign, action.Stand, &action.Version, result, err)
}

func handleStandAcknowledge(ctx context.Context, client *Client, message Message) error {
	identity := client.messageIdentity(ctx)
	var action frontend.StandAcknowledgeAction
	if err := message.JsonUnmarshal(&action); err != nil {
		return err
	}
	assignment, err := client.hub.standActionService.Acknowledge(ctx, identity.session, identity.position, action.Callsign, action.Version)
	if err != nil {
		return rejectStandAction(client, message.Type, "", action.Callsign, &action.Version, err)
	}
	client.hub.SendStandAssignmentBroadcast(identity.session, client.hub.enrichedStandAssignmentEntry(identity.session, assignment))
	return nil
}

func publishStandAction(client *Client, action frontend.EventType, callsign, stand string, version *int32, result *services.StandAllocationResult, err error) error {
	if err != nil {
		return rejectStandAction(client, action, stand, callsign, version, err)
	}
	return nil
}

func rejectStandAction(client *Client, action frontend.EventType, stand, callsign string, version *int32, err error) error {
	code := "internal_error"
	switch {
	case errors.Is(err, services.ErrStandActionUnauthorized):
		code = "unauthorized"
	case errors.Is(err, services.ErrStandActionStaleVersion):
		code = "stale_version"
	case errors.Is(err, services.ErrNoAvailableStand):
		code = "no_automatic_candidate"
	case errors.Is(err, services.ErrIncompatibleManualAssignment):
		code = "incompatible_or_occupied"
	case errors.Is(err, services.ErrUnknownManualOverrideStand):
		code = "invalid_stand"
	case errors.Is(err, services.ErrStandBlockNotOwned):
		code = "not_block_owner"
	}
	client.Enqueue(frontend.ActionRejectedEvent{Action: string(action), Code: code, Reason: err.Error(), Callsign: callsign, Stand: stand, Version: version})
	return nil
}
