package recordings

import (
	fe "FlightStrips/pkg/events/frontend"
	"context"
	"encoding/json"
	"strings"
	"time"
)

// Explicit opt-in list: adding a new transport message never silently makes it
// archival. In particular initial/auth, messages, delivery results and VACS are
// excluded. These are accepted replacement states and broadcasts, not intents.
var operationalTypes = map[fe.EventType]bool{}

func init() {
	for _, kind := range []fe.EventType{
		fe.StripUpdate, fe.ControllerOnline, fe.ControllerUpdate, fe.ControllerOffline,
		fe.AssignedSquawk, fe.Squawk, fe.RequestedAltitude, fe.ClearedAltitude,
		fe.Bay, fe.BulkBay, fe.AircraftDisconnect, fe.Stand, fe.Hold, fe.SetHeading, fe.CommunicationType,
		fe.CoordinationAssumeBroadcastType, fe.CoordinationRejectBroadcastType,
		fe.CoordinationTransferBroadcastType, fe.CoordinationFreeBroadcastType,
		fe.CoordinationTagRequestBroadcastType, fe.OwnersUpdate,
		fe.CdmWait, fe.CdmData, fe.CdmDataBatch, fe.ReleasePoint, fe.StartReq, fe.Marked,
		fe.RunwayClearance, fe.RunwayConfirmation, fe.ResetRunwayClearance, fe.PdcStateChange,
		fe.TacticalStripCreated, fe.TacticalStripDeleted, fe.TacticalStripUpdated, fe.TacticalStripMoved,
		fe.RunWayConfiguration, fe.AirportConfigurationChange, fe.AtisUpdate, fe.AvailableSids,
		fe.InboundDeparturesEvent{}.GetType(),
		fe.StandAssignmentUpdate, fe.StandAssignmentRemoved, fe.StandBlockUpdate, fe.StandStatusSnapshot,
		fe.AMANStateType, fe.AMANFMPAuthorityType, fe.AMANCoordinationStateType, fe.AMANArrivalSequenceRebuiltType,
	} {
		operationalTypes[kind] = true
	}
}
func OperationalEvent(message fe.OutgoingMessage, now time.Time) (Event, bool) {
	if message == nil || !operationalTypes[message.GetType()] {
		return Event{}, false
	}
	raw, err := message.Marshal()
	if err != nil {
		return Event{}, false
	}
	var payload map[string]any
	if json.Unmarshal(raw, &payload) != nil {
		return Event{}, false
	}
	sanitizeOperational(payload)
	kind := string(message.GetType())
	data := map[string]any{"type": kind, "description": strings.ReplaceAll(kind, "_", " "), "state": payload}
	encoded, err := json.Marshal(data)
	if err != nil {
		return Event{}, false
	}
	callsign, _ := payload["callsign"].(string)
	return Event{Time: now.UnixMilli(), Type: "activity", Callsign: callsign, Data: encoded}, true
}
func sanitizeOperational(v any) {
	switch value := v.(type) {
	case map[string]any:
		for key, child := range value {
			lower := strings.ToLower(key)
			identityKey := strings.NewReplacer("_", "", "-", "").Replace(lower)
			// These attribution fields are required by replacement-state schemas.
			// Retain their shape with a constant anonymous value, never a CID.
			if identityKey == "createdby" || identityKey == "updatedby" || identityKey == "requestedby" || identityKey == "tobtsetby" || identityKey == "confirmedby" || identityKey == "actor" {
				switch attribution := child.(type) {
				case nil:
					value[key] = nil
				case string:
					if attribution != "" {
						value[key] = "recorded"
					}
				default:
					delete(value, key)
				}
				continue
			}
			if strings.Contains(lower, "token") || strings.Contains(lower, "secret") || strings.Contains(lower, "password") || strings.Contains(lower, "authorization") || strings.Contains(identityKey, "privatemessage") || strings.HasSuffix(identityKey, "cid") || identityKey == "email" || identityKey == "localip" || strings.Contains(identityKey, "vacs") || identityKey == "messages" || identityKey == "createdby" || identityKey == "updatedby" || identityKey == "requestedby" || identityKey == "tobtsetby" || identityKey == "actor" || identityKey == "attribution" || identityKey == "auth" {
				delete(value, key)
				continue
			}
			sanitizeOperational(child)
		}
	case []any:
		for _, child := range value {
			sanitizeOperational(child)
		}
	}
}

// RecordAccepted archives one accepted public publication synchronously. The
// live hub uses Archiver, which captures the event at publish time and performs
// this write on a background worker so broadcasts never wait on the database.
func (s *Store) RecordAccepted(ctx context.Context, session int32, message fe.OutgoingMessage) error {
	event, ok := OperationalEvent(message, time.Now())
	if !ok {
		return nil
	}
	return s.recordOperational(ctx, session, message.GetType(), event)
}

// recordOperational writes an already captured event to every live member's
// journal. The journal closes the race between accepted activity and delayed
// plugin uploads.
func (s *Store) recordOperational(ctx context.Context, session int32, kind fe.EventType, event Event) error {
	lock := s.sessionLock(session)
	lock.Lock()
	defer lock.Unlock()
	var data map[string]any
	_ = json.Unmarshal(event.Data, &data)
	data["sessionId"] = session
	event.Data, _ = json.Marshal(data)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := s.pool.Exec(ctx, `INSERT INTO controller_activity_journal(owner_cid,controller_callsign,happened_at,data)
        SELECT DISTINCT c.cid,c.callsign,$2::bigint,$3::jsonb
        FROM controllers c JOIN sessions s ON s.id=c.session
        WHERE c.session=$1 AND s.name='LIVE' AND NOT c.observer
          AND c.cid IS NOT NULL AND c.cid<>''
          AND c.last_seen_euroscope > now()-interval '2 minutes'`, session, event.Time, event.Data)
	if err != nil {
		return err
	}
	switch kind {
	case fe.ControllerOnline, fe.ControllerUpdate:
		return s.recordBoardSnapshots(ctx, session, "", event.Callsign)
	case fe.AirportConfigurationChange, fe.RunWayConfiguration:
		return s.recordBoardSnapshots(ctx, session, "", "")
	}
	return nil
}
