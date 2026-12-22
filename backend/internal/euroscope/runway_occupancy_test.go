package euroscope

import (
	"bytes"
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"FlightStrips/internal/airportworkflow"
	"FlightStrips/internal/config"
	"FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	"FlightStrips/internal/testutil"
	"FlightStrips/pkg/events"
	es "FlightStrips/pkg/events/euroscope"
	pkg "FlightStrips/pkg/models"

	"github.com/stretchr/testify/require"
)

// runwayStrips is a strip table that tests change while the hub reads it.
type runwayStrips struct {
	mu    sync.Mutex
	rows  map[string]models.Strip
	err   error
	lists int
}

func (s *runwayStrips) list(context.Context, int32) ([]*models.Strip, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lists++
	if s.err != nil {
		return nil, s.err
	}
	strips := make([]*models.Strip, 0, len(s.rows))
	for _, row := range s.rows {
		strips = append(strips, &row)
	}
	return strips, nil
}

func (s *runwayStrips) put(callsign, bay, runway, atd string) *models.Strip {
	s.mu.Lock()
	defer s.mu.Unlock()
	row := models.Strip{Session: 42, Callsign: callsign, Origin: "EKBI", Destination: "EKCH", Bay: bay, BoardState: &models.StripBoardState{Annotations: pkg.StripAnnotations{ATD: atd}}}
	if runway != "" {
		row.Runway = &runway
	}
	s.rows[callsign] = row
	return &row
}

func (s *runwayStrips) setError(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.err = err
}

func (s *runwayStrips) reads() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lists
}

func runwayOccupancyHub(t *testing.T) (*Hub, *runwayStrips, func(cid string) *Client) {
	t.Helper()
	data, err := os.ReadFile("../config/testdata/radis-ekbi.yaml")
	require.NoError(t, err)
	definitions, err := config.NewAirportRegistry(config.ProductionAirportCatalog(), []config.AirportInput{{Source: "synthetic-only", Reader: bytes.NewReader(data)}})
	require.NoError(t, err)
	definition, _ := definitions.Lookup("EKBI")
	bound, err := airportworkflow.Bind(definition, airportworkflow.RADISDescriptor())
	require.NoError(t, err)
	strips := &runwayStrips{rows: map[string]models.Strip{}}
	hub := &Hub{server: &testutil.MockServer{StripRepoVal: &testutil.MockStripRepository{ListFn: strips.list}}, clients: map[*Client]bool{}, done: make(chan struct{})}
	connect := func(cid string) *Client {
		client := startQueuedTestClient(&Client{send: make(chan events.OutgoingMessage, 32), closed: make(chan struct{}), workflow: bound, session: 42, airport: "EKBI", user: shared.NewAuthenticatedUser(cid, 0, nil)})
		hub.clientsMu.Lock()
		hub.clients[client] = true
		hub.clientsMu.Unlock()
		return client
	}
	return hub, strips, connect
}

// nextOccupancy waits for the next event and returns callsign and runway pairs.
func nextOccupancy(t *testing.T, client *Client) map[string]string {
	t.Helper()
	select {
	case message := <-client.send:
		event, ok := message.(*es.RunwayOccupancyEvent)
		require.True(t, ok, "unexpected %T", message)
		require.Equal(t, "EKBI", event.Airport)
		occupants := map[string]string{}
		for _, occupant := range event.Occupants {
			occupants[occupant.Callsign] = occupant.Runway
		}
		return occupants
	case <-time.After(5 * time.Second):
		t.Fatal("no runway occupancy received")
		return nil
	}
}

func TestRunwayOccupancyFollowsStripsForEveryClient(t *testing.T) {
	hub, strips, connect := runwayOccupancyHub(t)
	tower, approach := connect("tower"), connect("approach")
	hub.sendInitialRunwayOccupancy(tower)
	// The first read is a change for the whole session.
	require.Empty(t, nextOccupancy(t, tower))
	require.Empty(t, nextOccupancy(t, approach))

	expect := func(want map[string]string) {
		t.Helper()
		require.Equal(t, want, nextOccupancy(t, tower))
		require.Equal(t, want, nextOccupancy(t, approach))
	}
	change := func(callsign, bay, runway, atd string) {
		hub.StripRunwayOccupancyChanged(42, callsign, strips.put(callsign, bay, runway, atd))
	}
	change("SAS1", "RUNWAY", "09", "")
	expect(map[string]string{"SAS1": "09"})
	change("SAS2", "RUNWAY", "", "")
	expect(map[string]string{"SAS1": "09", "SAS2": ""})
	change("SAS2", "RUNWAY", "27", "")
	expect(map[string]string{"SAS1": "09", "SAS2": "27"})
	change("SAS1", "RUNWAY", "09", "1015")
	expect(map[string]string{"SAS2": "27"})
	change("SAS2", "ACTIVE", "27", "")
	expect(map[string]string{})
}

func TestRunwayOccupancyIgnoresUnrelatedStripChanges(t *testing.T) {
	hub, strips, connect := runwayOccupancyHub(t)
	client := connect("tower")
	strips.put("SAS1", "RUNWAY", "09", "")
	hub.sendInitialRunwayOccupancy(client)
	require.Equal(t, map[string]string{"SAS1": "09"}, nextOccupancy(t, client))
	reads := strips.reads()

	hub.StripRunwayOccupancyChanged(42, "SAS1", strips.put("SAS1", "RUNWAY", "09", ""))
	hub.StripRunwayOccupancyChanged(42, "SAS2", strips.put("SAS2", "ACTIVE", "09", ""))
	hub.StripRunwayOccupancyChanged(42, "GONE", nil)
	hub.StripRunwayOccupancyChanged(7, "SAS3", strips.put("SAS3", "ACTIVE", "09", ""))
	require.Never(t, func() bool { return len(client.send) > 0 || strips.reads() != reads }, 200*time.Millisecond, 10*time.Millisecond)
}

func TestRunwayOccupancySettlesOnTheLatestStripState(t *testing.T) {
	hub, strips, connect := runwayOccupancyHub(t)
	client := connect("tower")
	hub.sendInitialRunwayOccupancy(client)
	for range 20 {
		hub.StripRunwayOccupancyChanged(42, "SAS1", strips.put("SAS1", "RUNWAY", "09", ""))
		hub.StripRunwayOccupancyChanged(42, "SAS1", strips.put("SAS1", "ACTIVE", "09", ""))
	}
	hub.StripRunwayOccupancyChanged(42, "SAS1", strips.put("SAS1", "RUNWAY", "27", ""))
	last := map[string]string{}
	require.Eventually(t, func() bool {
		for len(client.send) > 0 {
			last = nextOccupancy(t, client)
		}
		return last["SAS1"] == "27"
	}, 5*time.Second, 5*time.Millisecond)
}

func TestRunwayOccupancyReachesReconnectingClientOnly(t *testing.T) {
	hub, strips, connect := runwayOccupancyHub(t)
	first := connect("tower")
	strips.put("SAS1", "RUNWAY", "09", "")
	hub.sendInitialRunwayOccupancy(first)
	require.Equal(t, map[string]string{"SAS1": "09"}, nextOccupancy(t, first))

	second := connect("approach")
	hub.sendInitialRunwayOccupancy(second)
	require.Equal(t, map[string]string{"SAS1": "09"}, nextOccupancy(t, second))
	require.Empty(t, first.send, "nothing changed for the others")
}

func TestRunwayOccupancyRetriesUntilTheStripsCanBeRead(t *testing.T) {
	hub, strips, connect := runwayOccupancyHub(t)
	client := connect("tower")
	strips.setError(errors.New("database unavailable"))
	done := make(chan struct{})
	go func() { hub.sendInitialRunwayOccupancy(client); close(done) }()
	require.Eventually(t, func() bool { return strips.reads() == 1 }, 5*time.Second, 5*time.Millisecond)
	strips.setError(nil)
	require.Empty(t, nextOccupancy(t, client))
	<-done
}

func TestRunwayOccupancyRetriesAStripThatLeftTheRunway(t *testing.T) {
	hub, strips, connect := runwayOccupancyHub(t)
	client := connect("tower")
	strips.put("SAS1", "RUNWAY", "09", "")
	hub.sendInitialRunwayOccupancy(client)
	nextOccupancy(t, client)
	reads := strips.reads()

	left := strips.put("SAS1", "ACTIVE", "09", "")
	strips.setError(errors.New("database unavailable"))
	hub.StripRunwayOccupancyChanged(42, "SAS1", left)
	require.Eventually(t, func() bool { return strips.reads() == reads+1 }, 5*time.Second, 5*time.Millisecond)
	strips.setError(nil)
	require.Empty(t, nextOccupancy(t, client))
}

func TestRegisteringSendsCurrentRunwayOccupancyOnly(t *testing.T) {
	hub, strips, connect := runwayOccupancyHub(t)
	first := connect("tower")
	strips.put("SAS1", "RUNWAY", "09", "")
	hub.sendInitialRunwayOccupancy(first)
	nextOccupancy(t, first)

	// Nobody is told of a change while no plugin is connected.
	hub.clientsMu.Lock()
	delete(hub.clients, first)
	hub.clientsMu.Unlock()
	hub.StripRunwayOccupancyChanged(42, "SAS1", strips.put("SAS1", "ACTIVE", "09", ""))
	hub.StripRunwayOccupancyChanged(42, "SAS2", strips.put("SAS2", "RUNWAY", "27", ""))

	second := connect("approach")
	second.observer = true
	hub.OnRegister(second)
	deadline := time.After(5 * time.Second)
	for {
		select {
		case message := <-second.send:
			event, ok := message.(*es.RunwayOccupancyEvent)
			if !ok {
				continue
			}
			require.Len(t, event.Occupants, 1)
			require.Equal(t, "SAS2", event.Occupants[0].Callsign)
			return
		case <-deadline:
			t.Fatal("no runway occupancy received after registering")
		}
	}
}

func TestRunwayOccupancyIsRepeatedAfterMasterInfo(t *testing.T) {
	hub, strips, connect := runwayOccupancyHub(t)
	client := connect("tower")
	strips.put("SAS1", "RUNWAY", "09", "")
	hub.sendInitialRunwayOccupancy(client)
	nextOccupancy(t, client)

	hub.broadcastMasterInfo(42)
	require.IsType(t, es.MasterInfoEvent{}, <-client.send)
	require.Equal(t, map[string]string{"SAS1": "09"}, nextOccupancy(t, client))
}

func TestRunwayOccupancyIsNotSentWithoutAWorkflowThatTracksIt(t *testing.T) {
	strips := &runwayStrips{rows: map[string]models.Strip{}}
	hub := &Hub{server: &testutil.MockServer{StripRepoVal: &testutil.MockStripRepository{ListFn: strips.list}}, clients: map[*Client]bool{}}
	client := masterTestClient(42, "EKCH_A_TWR", "tower")
	hub.clients[client] = true
	hub.sendInitialRunwayOccupancy(client)
	hub.StripRunwayOccupancyChanged(42, "SAS1", strips.put("SAS1", "RUNWAY", "22L", ""))
	hub.broadcastMasterInfo(42)
	require.IsType(t, es.MasterInfoEvent{}, <-client.send)
	require.Empty(t, client.send)
	require.Zero(t, strips.reads())
}
