package euroscope

import (
	"FlightStrips/internal/aman"
	"FlightStrips/internal/config"
	"FlightStrips/internal/metrics"
	"FlightStrips/internal/shared"
	"FlightStrips/pkg/events/euroscope"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	gorilla "github.com/gorilla/websocket"
)

func handleAMANRouteFact(ctx context.Context, client *Client, message Message) error {
	if client.hub.amanRouteFacts == nil {
		return &aman.DomainError{Class: aman.ErrorReadOnly, Message: "AMAN route facts are disabled"}
	}
	var event euroscope.AMANRouteFactEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	if event.Version != 1 || event.Data == nil || (event.Data.Kind != "direct_to" && event.Data.Kind != "speed") ||
		len(event.ProtoReflect().GetUnknown()) != 0 || len(event.Data.ProtoReflect().GetUnknown()) != 0 {
		return &aman.DomainError{Class: aman.ErrorInvalidArgument, Message: "invalid AMAN route fact contract"}
	}
	observedAt, err := time.Parse(time.RFC3339Nano, event.Data.ObservedAt)
	if err != nil {
		return &aman.DomainError{Class: aman.ErrorInvalidArgument, Message: "invalid AMAN route fact observation time"}
	}
	if event.Data.Kind == "speed" {
		if event.Data.DirectToFix != nil || event.Data.AssignedSpeed == nil || len(event.Data.AssignedSpeed.ProtoReflect().GetUnknown()) != 0 {
			return &aman.DomainError{Class: aman.ErrorInvalidArgument, Message: "invalid AMAN speed fact contract"}
		}
		value, valid := assignedSpeedValue(event.Data.AssignedSpeed)
		if !valid {
			return &aman.DomainError{Class: aman.ErrorInvalidArgument, Message: "invalid AMAN assigned speed"}
		}
		return client.hub.amanRouteFacts.ReportSpeed(ctx, client.session, client.airport, event.Data.Callsign, client.GetCallsign(), value, observedAt.UTC())
	}
	if event.Data.AssignedSpeed != nil {
		return &aman.DomainError{Class: aman.ErrorInvalidArgument, Message: "invalid AMAN direct-to fact contract"}
	}
	return client.hub.amanRouteFacts.ReportDirectTo(ctx, client.session, client.airport, event.Data.Callsign, client.GetCallsign(), event.Data.DirectToFix, observedAt.UTC())
}

func assignedSpeedValue(speed *euroscope.AssignedSpeed) (string, bool) {
	switch value := speed.Value.(type) {
	case *euroscope.AssignedSpeed_Knots:
		return fmt.Sprintf("%d KT", value.Knots), value.Knots > 0
	case *euroscope.AssignedSpeed_MachThousandths:
		if value.MachThousandths == 0 {
			return "", false
		}
		formatted := strings.TrimRight(fmt.Sprintf("%.3f", float64(value.MachThousandths)/1000), "0")
		return "M" + strings.TrimSuffix(formatted, "."), true
	default:
		return "", false
	}
}

type Message = shared.Message[euroscope.EventType]

func handleLoginEvent(ctx context.Context, client *Client, message Message) error {
	previousIdentity := client.identitySnapshot()
	previousAirport := client.airport

	event, _, err := client.hub.handleLogin(message.Message, client.userSnapshot())
	if err != nil {
		return err
	}

	client.updateIdentity(event.Position, event.Callsign, event.Observer, event.LocalIp)
	client.hub.setObserverCid(client.GetCid(), event.Observer)
	client.hub.setClientLocalIP(client.session, client.GetCid(), event.LocalIp)
	client.hub.reconsiderMasterAfterLogin(client)

	if !event.Observer {
		client.hub.markPendingOnlineOrchestration(client.session, event.Callsign)
		if layoutErr := client.hub.server.UpdateLayouts(client.session); layoutErr != nil {
			slog.ErrorContext(ctx, "Failed to update layouts after ES re-login", slog.String("cid", client.GetCid()), slog.Any("error", layoutErr))
		}
	} else if previousIdentity.position != event.Position || previousIdentity.callsign != event.Callsign || previousAirport != client.airport {
		client.hub.server.GetFrontendHub().CidOnline(client.session, client.GetCid())
	}

	return nil
}

var hhmmPattern = regexp.MustCompile(`^(?:[01]\d|2[0-3])[0-5]\d$`)

func handleTokenEvent(ctx context.Context, client *Client, message Message) error {
	var event euroscope.TokenEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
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
		return shared.RejectAction("transport token cannot change authenticated CID")
	}
	client.SetUser(user)
	client.frequencyMessages.Store(event.FrequencyMessages)
	client.privateMessageResults.Store(event.PrivateMessageResults)
	client.vacsRelay.Store(event.VacsRelay)
	if client.transport != nil {
		for _, member := range client.transport.snapshot() {
			member.SetUser(user)
			member.frequencyMessages.Store(event.FrequencyMessages)
			member.privateMessageResults.Store(event.PrivateMessageResults)
			member.vacsRelay.Store(event.VacsRelay)
		}
	}
	if version := strings.TrimSpace(event.Version); version != "" {
		client.version = version
	}
	return nil
}

func handleControllerOnline(ctx context.Context, client *Client, message Message) error {
	var event euroscope.ControllerOnlineEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	session := client.session

	// Resolve the position name for the timer key.
	positionName := ""
	if posConfig, configErr := config.GetPositionBasedOnFrequency(event.Position); configErr == nil {
		positionName = posConfig.Name
	}

	// Cancel any pending offline timer for this position.
	if positionName != "" {
		client.hub.cancelOfflineTimer(session, positionName)
	}

	result, err := client.hub.controllerService.ControllerOnlineWithOptions(
		ctx,
		session,
		event.Callsign,
		event.Position,
		positionName,
		shared.ControllerOnlineOptions{
			ForceOrchestration: client.hub.consumePendingOnlineOrchestration(session, event.Callsign),
		},
	)
	if err != nil {
		return err
	}

	slog.DebugContext(ctx, "Controller online result",
		slog.String("callsign", event.Callsign),
		slog.String("position", event.Position),
		slog.String("positionName", positionName),
		slog.Bool("notifyOnline", result.NotifyOnline),
		slog.Bool("singleOnPosition", result.SingleOnPosition),
		slog.Int("sectorChanges", len(result.SectorChanges)))

	if result.NotifyOnline {
		client.hub.server.GetFrontendHub().SendControllerOnline(session, event.Callsign, event.Position, "", nil)
	}

	if result.SingleOnPosition && positionName != "" {
		slog.InfoContext(ctx, "Scheduling online broadcast",
			slog.String("position", positionName),
			slog.String("callsign", event.Callsign),
			slog.Int("session", int(session)))
		client.hub.scheduleOnlineBroadcast(session, positionName, result.SectorChanges)
	}

	return nil
}

func handleControllerOffline(ctx context.Context, client *Client, message Message) error {
	var event euroscope.ControllerOfflineEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	session := client.session

	result, err := client.hub.controllerService.ControllerOffline(ctx, session, event.Callsign)
	if err != nil {
		return err
	}

	slog.DebugContext(ctx, "Controller offline result",
		slog.String("callsign", event.Callsign),
		slog.Bool("shouldScheduleTimer", result.ShouldScheduleTimer),
		slog.String("positionName", result.PositionName),
		slog.Int("session", int(session)))

	if result.ShouldScheduleTimer {
		slog.InfoContext(ctx, "Scheduling offline grace period timer",
			slog.String("callsign", event.Callsign),
			slog.String("position", result.PositionName),
			slog.Int("session", int(session)))
		client.hub.scheduleOfflineActions(session, event.Callsign, result.PositionFrequency, result.PositionName, controllerOfflineGracePeriod)
	}

	return nil
}

func handleAssignedSquawk(ctx context.Context, client *Client, message Message) error {
	var event euroscope.AssignedSquawkEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	if ctx.Value(executionResultKey{}) != true && client.hasCachedAssignedSquawk(event.Callsign, event.Squawk) {
		return nil
	}
	if err := client.hub.stripService.UpdateAssignedSquawk(ctx, client.session, event.Callsign, event.Squawk); err != nil {
		return err
	}
	client.rememberAssignedSquawk(event.Callsign, event.Squawk)
	return nil
}

func handleSquawk(ctx context.Context, client *Client, message Message) error {
	var event euroscope.SquawkEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	return client.hub.stripService.UpdateSquawk(ctx, client.session, event.Callsign, event.Squawk)
}

func handleRequestedAltitude(ctx context.Context, client *Client, message Message) error {
	var event euroscope.RequestedAltitudeEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	return client.hub.stripService.UpdateRequestedAltitude(ctx, client.session, event.Callsign, event.Altitude)
}

func handleClearedAltitude(ctx context.Context, client *Client, message Message) error {
	var event euroscope.ClearedAltitudeEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	strip, err := client.hub.server.GetStripRepository().GetByCallsign(ctx, client.session, event.Callsign)
	if err != nil {
		return err
	}
	if client.identitySnapshot().observer || strip == nil {
		return &aman.DomainError{Class: aman.ErrorUnauthorized, Message: "cleared altitude requires an operational controller and existing strip"}
	}
	isTracker := shared.IsTrackingController(client.GetCallsign(), strip.TrackingController)
	isMaster := client.hub.getMasterClient(client.session) == client
	// Holding levels belong to the tracking controller, like the holding
	// clearance itself. Another master's local CFL may be stale or unset.
	masterMayReport := isMaster && (strings.TrimSpace(strip.Hold) == "" || strings.TrimSpace(strip.TrackingController) == "")
	if !isTracker && !masterMayReport && !hasHumanExecution(ctx, client) {
		return &aman.DomainError{Class: aman.ErrorUnauthorized, Message: "cleared altitude must come from the tracking controller or eligible session master"}
	}
	return client.hub.stripService.UpdateClearedAltitude(ctx, client.session, event.Callsign, event.Altitude)
}

func handleCommunicationType(ctx context.Context, client *Client, message Message) error {
	var event euroscope.CommunicationTypeEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	return client.hub.stripService.UpdateCommunicationType(ctx, client.session, event.Callsign, event.CommunicationType)
}

func handleGroundState(ctx context.Context, client *Client, message Message) error {
	var event euroscope.GroundStateEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	return client.hub.stripService.UpdateGroundState(ctx, client.session, event.Callsign, event.GroundState, client.airport)
}

func handleClearedFlag(ctx context.Context, client *Client, message Message) error {
	var event euroscope.ClearedFlagEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	return client.hub.stripService.UpdateClearedFlag(ctx, client.session, event.Callsign, event.Cleared)
}

func handleSetHeading(ctx context.Context, client *Client, message Message) error {
	var event euroscope.HeadingEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	return client.hub.stripService.UpdateHeading(ctx, client.session, event.Callsign, event.Heading)
}

func handleAircraftDisconnected(ctx context.Context, client *Client, message Message) error {
	var event euroscope.AircraftDisconnectEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	client.forgetFlightPlanCache(event.Callsign)
	client.hub.scheduleAircraftDisconnect(client.session, event.Callsign, offlineGracePeriod)
	return nil
}

func handleStand(ctx context.Context, client *Client, message Message) error {
	var event euroscope.StandEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	return client.hub.stripService.UpdateStand(ctx, client.session, event.Callsign, event.Stand)
}

func handleHold(ctx context.Context, client *Client, message Message) error {
	var event euroscope.HoldEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	strip, err := client.hub.server.GetStripRepository().GetByCallsign(ctx, client.session, event.Callsign)
	if err != nil {
		return err
	}
	isMaster := client.hub.getMasterClient(client.session) == client
	if client.identitySnapshot().observer || strip == nil ||
		(!isMaster && !shared.IsTrackingController(client.GetCallsign(), strip.TrackingController) && !hasHumanExecution(ctx, client)) {
		return &aman.DomainError{Class: aman.ErrorUnauthorized, Message: "only the session master or current tracking controller may report a hold"}
	}
	return client.hub.stripService.UpdateHold(ctx, client.session, event.Callsign, event.Hold, event.HoldType, event.HoldEat)
}

func handleCdmTobtUpdate(ctx context.Context, client *Client, message Message) error {
	var event euroscope.CdmTobtUpdateEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	if !hhmmPattern.MatchString(event.Tobt) {
		return nil
	}
	return client.hub.server.GetCdmService().HandleTobtUpdate(ctx, client.session, event.Callsign, event.Tobt, client.GetCallsign(), clientRole(client))
}

func handleCdmDeiceUpdate(ctx context.Context, client *Client, message Message) error {
	var event euroscope.CdmDeiceUpdateEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	switch event.DeiceType {
	case "", "L", "M", "H", "J":
	default:
		return nil
	}
	return client.hub.server.GetCdmService().HandleDeiceUpdate(ctx, client.session, event.Callsign, event.DeiceType)
}

func handleCdmAsrtToggle(ctx context.Context, client *Client, message Message) error {
	var event euroscope.CdmAsrtToggleEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	return client.hub.server.GetCdmService().HandleAsrtToggle(ctx, client.session, event.Callsign, event.Asrt)
}

func handleCdmTsacUpdate(ctx context.Context, client *Client, message Message) error {
	var event euroscope.CdmTsacUpdateEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	return client.hub.server.GetCdmService().HandleTsacUpdate(ctx, client.session, event.Callsign, event.Tsac)
}

func handleCdmManualCtot(ctx context.Context, client *Client, message Message) error {
	var event euroscope.CdmManualCtotEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	if !hhmmPattern.MatchString(event.Ctot) {
		return nil
	}
	return client.hub.server.GetCdmService().HandleManualCtot(ctx, client.session, event.Callsign, event.Ctot)
}

func handleCdmCtotRemove(ctx context.Context, client *Client, message Message) error {
	var event euroscope.CdmCtotRemoveEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	return client.hub.server.GetCdmService().HandleCtotRemove(ctx, client.session, event.Callsign)
}

func handleCdmReady(ctx context.Context, client *Client, message Message) error {
	var event euroscope.CdmReadyEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	return client.hub.server.GetCdmService().HandleReadyRequest(ctx, client.session, event.Callsign, client.GetCallsign(), clientRole(client))
}

func handlePositionUpdate(ctx context.Context, client *Client, message Message) error {
	var event euroscope.AircraftPositionUpdateEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	position := cachedAircraftPosition{
		lat: event.Lat, lon: event.Lon, altitude: int32(event.Altitude),
	}
	ctx = shared.WithPositionMotion(ctx, shared.PositionMotion{
		GroundspeedKnots: event.GroundspeedKnots, PositionAgeMS: event.PositionAgeMs,
	})
	if err := client.processAircraftPosition(ctx, event.Callsign, position); err != nil {
		return err
	}
	return nil
}

func handleTrackingControllerChanged(ctx context.Context, client *Client, message Message) error {
	var event euroscope.TrackingControllerChangedEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	if err := client.hub.stripService.HandleTrackingControllerChanged(ctx, client.session, event.Callsign, event.TrackingController); err != nil {
		return err
	}
	// A tracking client's clearance can arrive before the master's ownership
	// update. Confirm persistence so that client can replay its current hold.
	client.hub.Broadcast(client.session, event)
	return nil
}

func handleCoordinationReceived(ctx context.Context, client *Client, message Message) error {
	var event euroscope.CoordinationReceivedEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	if !strings.EqualFold(event.ControllerCallsign, client.GetCallsign()) {
		return shared.RejectAction("coordination receiver does not match membership controller")
	}
	return client.hub.stripService.HandleCoordinationReceived(
		ctx,
		client.session,
		event.Callsign,
		event.SourceControllerCallsign,
		event.ControllerCallsign,
	)
}

func handleSync(ctx context.Context, client *Client, message Message) error {
	startedAt := time.Now()

	var event euroscope.SyncEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}

	service := newEuroscopeSyncServiceForClient(client)
	result, err := service.ApplySync(ctx, newEuroscopeSyncRequest(client, event))
	if err != nil {
		return err
	}

	if result.MarkSessionSynced {
		client.hub.markSessionSynced(client.session)
		client.hub.server.GetFrontendHub().SessionSynced(client.session)
	}
	if result.WakeFrontendCID != "" {
		client.hub.server.GetFrontendHub().CidOnline(client.session, result.WakeFrontendCID)
	}
	// A reconnecting slave may have reported before the master's snapshot
	// created the strip or restored its owner. Confirm those owners as well;
	// the master's polling cache need not change during a backend reconnect.
	for _, strip := range event.Strips {
		if strip != nil && strings.TrimSpace(strip.TrackingController) != "" {
			client.hub.Broadcast(client.session, euroscope.TrackingControllerChangedEvent{
				Callsign: strip.Callsign, TrackingController: strip.TrackingController,
			})
		}
	}

	metrics.RecordEuroscopeSync(
		ctx,
		result.Metrics.SessionName,
		result.Metrics.Airport,
		client.version,
		result.Metrics.StripCount,
		result.Metrics.ControllerCount,
		result.Metrics.ChangedStrips,
		result.Metrics.ChangedControllers,
		result.Metrics.DBOperations,
		time.Since(startedAt),
	)

	return nil
}

// stripAdmissionSyncer is implemented by strip services that report whether the
// airport workflow admitted a synced strip.
type stripAdmissionSyncer interface {
	SyncStripAdmission(ctx context.Context, session int32, cid string, strip interface{}, airport string) (bool, error)
}

func handleStripUpdateEvent(ctx context.Context, client *Client, message Message) error {
	ctx = shared.WithStripSyncController(ctx, client.GetCallsign())
	var event euroscope.StripUpdateEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	strip := event.GetStrip()
	if strip == nil {
		return errors.New("strip update contains no strip")
	}
	if client.hasCachedOperationalStrip(*strip) {
		if client.hub.getMasterClient(client.session) != client {
			return nil
		}
		recoveredFromDisconnect := client.hub.cancelAircraftDisconnect(client.session, strip.Callsign)
		client.queuePositionOnlyUpdate(ctx, *strip)
		if recoveredFromDisconnect && client.hub.server != nil && client.hub.server.GetFrontendHub() != nil {
			client.hub.server.GetFrontendHub().SendStripUpdate(client.session, strip.Callsign)
		}
		return nil
	}
	recoveredFromDisconnect := client.hub.cancelAircraftDisconnect(client.session, strip.Callsign)
	processLock := client.positionProcessLock(strip.Callsign)
	processLock.Lock()
	admitted := true
	var err error
	if syncer, ok := client.hub.stripService.(stripAdmissionSyncer); ok {
		admitted, err = syncer.SyncStripAdmission(ctx, client.session, client.GetCid(), *strip, client.airport)
	} else {
		err = client.hub.stripService.SyncStrip(ctx, client.session, client.GetCid(), *strip, client.airport)
	}
	// Caching a declined strip would route its later updates down the
	// position-only path, which never re-runs admission: an arrival first seen
	// outside the admission range would never reach the board.
	if err == nil {
		client.recordAdmission(*strip, admitted)
		if admitted {
			client.rememberOperationalStrip(*strip)
		}
	}
	processLock.Unlock()
	if err != nil {
		return err
	}
	if recoveredFromDisconnect && client.hub.server != nil && client.hub.server.GetFrontendHub() != nil {
		client.hub.server.GetFrontendHub().SendStripUpdate(client.session, strip.Callsign)
	}
	return nil
}

func handleRunways(ctx context.Context, client *Client, message Message) error {
	var event euroscope.RunwayEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}

	slog.DebugContext(ctx, "Received runway configuration change", slog.Int("session", int(client.session)), slog.Any("event", event))

	_, err := applyOrValidateRunways(ctx, client, runwayValues(event.Runways))
	return err
}

func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func clientRole(client *Client) string {
	if master := client.hub.getMasterClient(client.session); master == client {
		return "master"
	}
	return "slave"
}

func handleIssuePdcClearance(ctx context.Context, client *Client, message Message) error {
	var event euroscope.IssuePdcClearanceEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	return client.hub.pdcService.IssueClearance(ctx, event.Callsign, event.Remarks, client.GetCid(), client.session)
}

func handlePdcRevertToVoice(ctx context.Context, client *Client, message Message) error {
	var event euroscope.PdcRevertToVoiceEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	return client.hub.pdcService.RevertToVoice(ctx, event.Callsign, client.session, client.GetCid())
}

func handleSendPrivateMessage(ctx context.Context, client *Client, message Message) error {
	var event euroscope.SendPrivateMessageEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	return shared.DispatchCommand(ctx, client.session, event, nil)
}

func hasHumanExecution(ctx context.Context, client *Client) bool {
	binding, ok := shared.HumanCommand(ctx)
	return ok && binding.Session() == client.session && binding.CID() == client.GetCid() && binding.Validate() == nil
}
