package euroscope

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"FlightStrips/internal/airportworkflow"
	"FlightStrips/internal/models"
	"FlightStrips/pkg/events/euroscope"

	"google.golang.org/protobuf/proto"
)

const (
	runwayOccupancyRetryDelay  = 2 * time.Second
	runwayOccupancyReadTimeout = 10 * time.Second
)

// StripRunwayOccupancyChanged publishes the strips on the runways if this strip's
// part in them changed. A nil strip is gone. It returns at once: callers may hold
// up a hub, and the strips are read from the database.
func (hub *Hub) StripRunwayOccupancyChanged(session int32, callsign string, strip *models.Strip) {
	client := hub.runwayOccupancyClient(session)
	if client == nil {
		return // Plugins get the current state when they connect.
	}
	occupant := runwayOccupantOf(client.workflow, strip)
	go func() {
		// A strip that left the runway may not change again, so keep trying.
		for client != nil {
			err := hub.publishStripRunwayOccupancy(client, callsign, occupant)
			if err == nil {
				return
			}
			slog.Error("Failed to publish runway occupancy", slog.Int("session", int(session)), slog.Any("error", err))
			select {
			case <-hub.done:
				return
			case <-time.After(runwayOccupancyRetryDelay):
			}
			client = hub.runwayOccupancyClient(session)
		}
	}()
}

func (hub *Hub) publishStripRunwayOccupancy(source *Client, callsign string, occupant *euroscope.RunwayOccupant) error {
	election := hub.election(source.session)
	election.occupancyMu.Lock()
	defer election.occupancyMu.Unlock()
	// Compared only now, so that a publication under way counts.
	if hub.publishedRunwayOccupant(election, callsign, occupant) {
		return nil
	}
	return hub.publishRunwayOccupancyLocked(election, source, nil)
}

// sendInitialRunwayOccupancy gives a new connection the current state, retrying
// until it has it or closes.
func (hub *Hub) sendInitialRunwayOccupancy(client *Client) {
	if !client.workflow.ReportsRunwayOccupancy() {
		return
	}
	election := hub.election(client.session)
	for !client.isClosed() {
		election.occupancyMu.Lock()
		err := hub.publishRunwayOccupancyLocked(election, client, client)
		election.occupancyMu.Unlock()
		if err == nil {
			return
		}
		slog.Error("Failed to send initial runway occupancy", slog.Int("session", int(client.session)), slog.Any("error", err))
		select {
		case <-client.closed:
			return
		case <-hub.done:
			return
		case <-time.After(runwayOccupancyRetryDelay):
		}
	}
}

// publishRunwayOccupancyLocked reads the strips and sends them to the session if
// they changed, and to added in any case. The caller holds occupancyMu.
func (hub *Hub) publishRunwayOccupancyLocked(election *sessionElection, source, added *Client) error {
	ctx, cancel := context.WithTimeout(context.Background(), runwayOccupancyReadTimeout)
	defer cancel()
	strips, err := hub.server.GetStripRepository().List(ctx, source.session)
	if err != nil {
		return err
	}
	event := &euroscope.RunwayOccupancyEvent{Airport: source.airport}
	for _, strip := range strips {
		if occupant := runwayOccupantOf(source.workflow, strip); occupant != nil {
			event.Occupants = append(event.Occupants, occupant)
		}
	}
	slices.SortFunc(event.Occupants, func(a, b *euroscope.RunwayOccupant) int {
		return strings.Compare(a.Callsign, b.Callsign)
	})

	election.infoMu.Lock()
	defer election.infoMu.Unlock()
	changed := !proto.Equal(election.occupancy, event)
	election.occupancy = event
	for _, client := range hub.clientsSnapshot() {
		if client.session == source.session && (changed || client == added) {
			client.occupancySent.Store(true)
			client.Enqueue(event)
		}
	}
	return nil
}

func (hub *Hub) publishedRunwayOccupant(election *sessionElection, callsign string, occupant *euroscope.RunwayOccupant) bool {
	election.infoMu.Lock()
	defer election.infoMu.Unlock()
	if election.occupancy == nil {
		return false
	}
	for _, published := range election.occupancy.Occupants {
		if published.Callsign == callsign {
			return proto.Equal(published, occupant)
		}
	}
	return occupant == nil
}

// runwayOccupancyClient returns a connection whose workflow reports runway
// occupancy; all those of a session have the same one.
func (hub *Hub) runwayOccupancyClient(session int32) *Client {
	for _, client := range hub.clientsSnapshot() {
		if client.session == session && client.workflow.ReportsRunwayOccupancy() {
			return client
		}
	}
	return nil
}

func runwayOccupantOf(workflow *airportworkflow.Bound, strip *models.Strip) *euroscope.RunwayOccupant {
	if strip == nil || !workflow.OccupiesRunway(airportworkflow.SnapshotOf(strip)) {
		return nil
	}
	occupant := &euroscope.RunwayOccupant{Callsign: strip.Callsign}
	if strip.Runway != nil {
		occupant.Runway = strings.ToUpper(strings.TrimSpace(*strip.Runway))
	}
	return occupant
}
