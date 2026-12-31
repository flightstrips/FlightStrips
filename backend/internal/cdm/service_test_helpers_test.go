package cdm

import (
	"FlightStrips/internal/models"
	"FlightStrips/internal/repository"
	"FlightStrips/internal/shared"
	"FlightStrips/internal/testutil"
	euroscopeEvents "FlightStrips/pkg/events/euroscope"
	frontendEvents "FlightStrips/pkg/events/frontend"
	"context"
)

type testCdmPublisher struct{}

func (testCdmPublisher) SendCdmUpdate(int32, frontendEvents.CdmDataEvent)                   {}
func (testCdmPublisher) SendCdmUpdates(int32, []frontendEvents.CdmDataEvent)                {}
func (testCdmPublisher) SendCdmWait(int32, string)                                          {}
func (testCdmPublisher) SendInboundDepartures(int32, frontendEvents.InboundDeparturesEvent) {}

type testCdmEuroscope struct{}

func (testCdmEuroscope) BroadcastCdmUpdates(int32, []euroscopeEvents.CdmUpdateEvent) {}

type testCdmValidationReevaluator struct{}

func (testCdmValidationReevaluator) ReevaluateCtotValidation(context.Context, int32, string, bool, bool) error {
	return nil
}

func (testCdmValidationReevaluator) ReevaluateCtotValidationsForSession(context.Context, int32, bool) error {
	return nil
}

func newTestCdmService(client *Client, stripRepo CdmStripStore, sessionRepo repository.SessionRepository, _ repository.ControllerRepository) *Service {
	if mock, ok := stripRepo.(*testutil.MockStripRepository); ok {
		listDeparturesFromCdmRows(mock)
	}
	return newCdmService(
		client,
		stripRepo,
		sessionRepo,
		testCdmPublisher{},
		testCdmEuroscope{},
		testCdmValidationReevaluator{},
	)
}

// listDeparturesFromCdmRows lets sync tests that only describe CDM rows serve
// the same data to the periodic EOBT check, which reads the airport's departures.
func listDeparturesFromCdmRows(mock *testutil.MockStripRepository) {
	if mock.ListByOriginFn != nil || mock.GetCdmDataFn == nil {
		return
	}
	mock.ListByOriginFn = func(ctx context.Context, session int32, origin string) ([]*models.Strip, error) {
		rows, err := mock.GetCdmDataFn(ctx, session)
		if err != nil {
			return nil, err
		}
		strips := make([]*models.Strip, 0, len(rows))
		for _, row := range rows {
			strips = append(strips, &models.Strip{Callsign: row.Callsign, Session: session, Origin: origin, CdmData: row.Data})
		}
		return strips, nil
	}
}

func newTestSequenceService(stripRepo CdmSequenceStripStore, sessionRepo repository.SessionRepository, configProvider ConfigProvider, frontend shared.CdmEventPublisher, euroscope CdmEuroscope) *SequenceService {
	if frontend == nil {
		frontend = testCdmPublisher{}
	}
	if euroscope == nil {
		euroscope = testCdmEuroscope{}
	}
	return newSequenceService(stripRepo, sessionRepo, configProvider, frontend, euroscope)
}

func setTestCdmFrontend(service *Service, publisher shared.CdmEventPublisher) {
	service.publisher = publisher
}

func setTestCdmEuroscope(service *Service, euroscope CdmEuroscope) {
	service.euroscopeHub = euroscope
}

func setTestCdmValidation(service *Service, reevaluator StripValidationReevaluator) {
	service.validationReevaluator = reevaluator
}
