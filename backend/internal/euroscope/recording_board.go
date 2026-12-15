package euroscope

import (
	fe "FlightStrips/pkg/events/frontend"
	"fmt"
)

// RecordingBoardDefinition exposes immutable metadata to the archive builder.
// It neither subscribes a browser nor grants a live command binding/readiness.
func (hub *Hub) RecordingBoardDefinition(session int32, cid, callsign string) (fe.BoardDefinition, error) {
	for _, member := range hub.clientsSnapshot() {
		identity := member.identitySnapshot()
		if member.session == session && member.GetCid() == cid && identity.callsign == callsign && member.IsAuthenticated() && !member.isClosed() && member.definition != nil {
			return member.boardDefinition(), nil
		}
	}
	return fe.BoardDefinition{}, fmt.Errorf("recording membership metadata unavailable for session %d", session)
}
