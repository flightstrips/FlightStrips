package shared

import (
	internalModels "FlightStrips/internal/models"
	"FlightStrips/pkg/events/frontend"
	pkgModels "FlightStrips/pkg/models"
)

type FrontendHub interface {
	ServerInjectable
	Broadcast(session int32, message frontend.OutgoingMessage)
	Send(session int32, cid string, message frontend.OutgoingMessage)
	GetAtisCodes(session int32) (arr string, dep string)
	CidOnline(session int32, cid string)
	SessionSynced(session int32)
	CidDisconnect(cid string)
	SendStripUpdate(session int32, callsign string)
	SendControllerOnline(session int32, callsign string, position string, identifier string, ownedSectors []string)
	SendControllerUpdate(session int32, callsign string, position string, identifier string, ownedSectors []string)
	SendControllerOffline(session int32, callsign string, position string, identifier string)
	SendAssignedSquawkEvent(session int32, callsign string, squawk string)
	SendSquawkEvent(session int32, callsign string, squawk string)
	SendRequestedAltitudeEvent(session int32, callsign string, altitude int32)
	SendClearedAltitudeEvent(session int32, callsign string, altitude int32)
	SendHoldEvent(session int32, callsign string, hold string, holdType string, holdEat string)
	SendBayEvent(session int32, callsign string, bay string, sequence int32)
	SendBulkBayEvent(session int32, bay string, strips []frontend.BulkBayEntry)
	SendAircraftDisconnect(session int32, callsign string)
	SendStandEvent(session int32, callsign string, stand string)
	SendSetHeadingEvent(session int32, callsign string, heading int32)
	SendCommunicationTypeEvent(session int32, callsign string, communicationType string)
	SendCoordinationTransfer(session int32, callsign, from, to string)
	SendCoordinationAssume(session int32, callsign, position string)
	SendCoordinationReject(session int32, callsign, position string)
	SendCoordinationFree(session int32, callsign string)
	SendCoordinationTagRequest(session int32, callsign, from, to string)
	SendOwnersUpdate(session int32, callsign string, owner string, nextOwners []string, previousOwners []string, nextDisplay *internalModels.NextDisplay)
	SendRouteOwnersUpdate(session int32, callsign string, owner string, nextOwners []string, previousOwners []string, nextDisplay *internalModels.NextDisplay, routeSectors []string)
	SendLayoutUpdates(session int32, layoutMap, resetLayoutMap map[string]string)
	SendCdmUpdate(session int32, event frontend.CdmDataEvent)
	SendCdmUpdates(session int32, events []frontend.CdmDataEvent)
	SendCdmWait(session int32, callsign string)
	SendPdcStateChange(session int32, callsign, state, remarks string)
	SendMessage(session int32, sender, text string, recipients []string)
	SendRunwayConfiguration(session int32, departure, arrival []string, status map[string]string)
	SendTacticalStripCreated(session int32, strip frontend.TacticalStripPayload)
	SendTacticalStripDeleted(session int32, id int64, bay string)
	SendTacticalStripUpdated(session int32, strip frontend.TacticalStripPayload)
	SendTacticalStripMoved(session int32, id int64, bay string, sequence int32)
	SendBroadcast(session int32, message string, from string)
	SendAvailableSids(session int32, sids pkgModels.AvailableSids)
}
