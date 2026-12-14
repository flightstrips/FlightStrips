package frontend

import (
	pkg "FlightStrips/pkg/models"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"FlightStrips/internal/models"
	"FlightStrips/internal/testutil"
	frontendEvents "FlightStrips/pkg/events/frontend"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type offBlockCdmService struct {
	recordingCdmService
	steps *[]string
}

func (s *offBlockCdmService) ClearAobt(_ context.Context, _ int32, callsign string) error {
	*s.steps = append(*s.steps, "clear aobt "+callsign)
	return nil
}

type offBlockStripService struct {
	noOpStripService
	steps *[]string
}

func (s *offBlockStripService) AuthorizeOffBlock(_ context.Context, _ int32, _, _, _, _ string, revision pkg.StripRevision) error {
	if revision.Version != 7 {
		return errors.New("stale revision")
	}
	return nil
}

func (s *offBlockStripService) SetOffBlockGroundState(_ context.Context, session int32, callsign, cid, airport string, offBlock bool) error {
	state := "undo push"
	if offBlock {
		state = "push"
	}
	*s.steps = append(*s.steps, state+" "+callsign+" "+cid+" "+airport)
	return nil
}

// The RADIS EOBT box: off-block stamps AOBT (sent to vIFF) and sets PUSH in
// EuroScope; the reverse clears AOBT and takes the PUSH back.
func TestHandleCdmOffBlockStampsAobtAndPush(t *testing.T) {
	steps := []string{}
	cdm := &offBlockCdmService{steps: &steps}
	cdm.recordAobtForTransferFn = func(_ context.Context, session int32, callsign string) error {
		assert.EqualValues(t, 37, session)
		steps = append(steps, "stamp aobt "+callsign)
		return nil
	}
	server := &testutil.MockServer{
		StripRepoVal: &testutil.MockStripRepository{GetByCallsignFn: func(context.Context, int32, string) (*models.Strip, error) {
			return &models.Strip{Callsign: "DLH459", Origin: "EKBI"}, nil
		}},
		CdmServiceVal: cdm,
	}
	client := &Client{session: 37, airport: "EKBI", position: "EKBI_TWR", user: validFrontendUser("1234567"), hub: &Hub{server: server, stripService: &offBlockStripService{steps: &steps}}}
	send := func(offBlock bool) {
		payload, err := json.Marshal(frontendEvents.CdmOffBlockEvent{Callsign: "DLH459", OffBlock: offBlock, Revision: pkg.StripRevision{Version: 7}})
		require.NoError(t, err)
		require.NoError(t, handleCdmOffBlock(context.Background(), client, Message{Type: frontendEvents.CdmOffBlock, Message: payload}))
	}

	stale, err := json.Marshal(frontendEvents.CdmOffBlockEvent{Callsign: "DLH459", OffBlock: true})
	require.NoError(t, err)
	require.Error(t, handleCdmOffBlock(context.Background(), client, Message{Type: frontendEvents.CdmOffBlock, Message: stale}))
	require.Empty(t, steps)
	send(true)
	assert.Equal(t, []string{"stamp aobt DLH459", "push DLH459 1234567 EKBI"}, steps)

	steps = steps[:0]
	send(false)
	assert.Equal(t, []string{"clear aobt DLH459", "undo push DLH459 1234567 EKBI"}, steps)

	payload, err := json.Marshal(frontendEvents.CdmOffBlockEvent{OffBlock: true})
	require.NoError(t, err)
	require.Error(t, handleCdmOffBlock(context.Background(), client, Message{Type: frontendEvents.CdmOffBlock, Message: payload}), "a callsign is required")
}
