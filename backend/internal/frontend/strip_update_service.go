package frontend

import (
	"FlightStrips/pkg/events/euroscope"
	frontendEvents "FlightStrips/pkg/events/frontend"
	"context"
	"errors"
	"log/slog"
	"regexp"
	"strings"

	internalModels "FlightStrips/internal/models"
	"FlightStrips/internal/repository"
	"FlightStrips/internal/shared"
)

type frontendStripUpdateUseCase interface {
	UpdateStrip(ctx context.Context, req FrontendStripUpdateRequest) error
}

type FrontendStripUpdateRequest struct {
	Session  int32
	Cid      string
	Position string
	Event    frontendEvents.UpdateStripDataEvent
}

type frontendStripUpdatePublisher interface {
	SendStripUpdate(session int32, callsign string)
}

type frontendStripUpdateStandUpdater interface {
	UpdateStand(ctx context.Context, session int32, callsign string, stand string) error
}

type frontendStripUpdateRouteRecalculator interface {
	UpdateRouteForStripContext(ctx context.Context, callsign string, session int32, sendUpdate bool) error
}

type frontendStripUpdateEuroscopeSender interface {
	SendRoute(session int32, cid string, callsign string, route string)
	SendAircraftInfoAndRemarks(session int32, cid string, callsign string, aircraftType string, remarks string)
	SendAircraftInfo(session int32, cid string, callsign string, aircraftType string)
	SendRemarks(session int32, cid string, callsign string, remarks string)
	SendSid(session int32, cid string, callsign string, sid string)
	SendStand(session int32, cid string, callsign string, stand string)
	SendRunway(session int32, cid string, callsign string, runway string)
	SendEobt(session int32, cid string, callsign string, eobt string)
	SendClearedAltitude(session int32, cid string, callsign string, altitude int32)
	SendHeading(session int32, cid string, callsign string, heading int32)
}

type FrontendStripUpdateService struct {
	stripRepo            FrontendStripUpdateStore
	sessionRepo          repository.SessionRepository
	euroscopeSender      frontendStripUpdateEuroscopeSender
	cdmService           shared.CdmService
	standUpdater         frontendStripUpdateStandUpdater
	pdcReevaluator       pdcInvalidValidationStripReevaluator
	departureReevaluator departureValidationStripReevaluator
	stripUpdatePublisher frontendStripUpdatePublisher
	routeRecalculator    frontendStripUpdateRouteRecalculator
}

func NewFrontendStripUpdateService(
	stripRepo FrontendStripUpdateStore,
	sessionRepo repository.SessionRepository,
	euroscopeSender frontendStripUpdateEuroscopeSender,
	cdmService shared.CdmService,
	standUpdater frontendStripUpdateStandUpdater,
	pdcReevaluator pdcInvalidValidationStripReevaluator,
	departureReevaluator departureValidationStripReevaluator,
	stripUpdatePublisher frontendStripUpdatePublisher,
	routeRecalculator frontendStripUpdateRouteRecalculator,
) *FrontendStripUpdateService {
	return &FrontendStripUpdateService{
		stripRepo:            stripRepo,
		sessionRepo:          sessionRepo,
		euroscopeSender:      euroscopeSender,
		cdmService:           cdmService,
		standUpdater:         standUpdater,
		pdcReevaluator:       pdcReevaluator,
		departureReevaluator: departureReevaluator,
		stripUpdatePublisher: stripUpdatePublisher,
		routeRecalculator:    routeRecalculator,
	}
}

func (s *FrontendStripUpdateService) UpdateStrip(ctx context.Context, req FrontendStripUpdateRequest) error {
	var authorityErr error
	ctx, authorityErr = shared.EnsureHumanCommand(ctx, s.euroscopeSender, req.Session, req.Cid)
	if authorityErr != nil {
		return authorityErr
	}
	if req.Event.Route != nil && req.Event.Sid != nil {
		return errors.New("cannot update both route and sid at the same time")
	}

	strip, err := s.stripRepo.GetByCallsign(ctx, req.Session, req.Event.Callsign)
	if err != nil {
		return err
	}

	if strip.BoardState != nil {
		r := req.Event.Revision
		if r == nil || r.StripID != strip.ID || r.Version != strip.Version || r.Definition == "" {
			return shared.RejectAction(shared.StripChangedReason)
		}
		if strip.BoardState.RemovedAt != nil || strip.EuroscopeSeenAt == nil || !strip.HasFP {
			return shared.RejectAction("an associated active EuroScope flight is required")
		}
		if req.Event.Altitude != nil && (*req.Event.Altitude < 0 || *req.Event.Altitude > 60000) {
			return shared.RejectAction("invalid cleared altitude in feet")
		}
		if req.Event.Heading != nil && (*req.Event.Heading < 0 || *req.Event.Heading > 360) {
			return shared.RejectAction("invalid heading")
		}
	}
	if req.Event.Squawk != nil && strip.BoardState == nil {
		return shared.RejectAction("explicit squawk edit requires RADIS")
	}
	if req.Event.Squawk != nil && !regexp.MustCompile(`^[0-7]{4}$`).MatchString(*req.Event.Squawk) {
		return shared.RejectAction("squawk must contain four octal digits")
	}
	if strip.BoardState != nil {
		store, ok := s.stripRepo.(interface {
			UpdateStripBoardState(context.Context, int32, int32, int32, *internalModels.StripBoardState) (bool, error)
		})
		if !ok {
			return shared.RejectAction("revisioned strip persistence unavailable")
		}
		accepted, err := store.UpdateStripBoardState(ctx, req.Session, strip.ID, req.Event.Revision.Version, strip.BoardState.WithEditVersions(req.Event.Revision.Version+1, requestedStripFields(req.Event)...))
		if err != nil {
			return err
		}
		if !accepted {
			return shared.RejectAction(shared.StripChangedReason)
		}
		if s.stripUpdatePublisher != nil {
			s.stripUpdatePublisher.SendStripUpdate(req.Session, req.Event.Callsign)
		}
	}
	if req.Event.Squawk != nil {
		if err := shared.DispatchCommand(ctx, req.Session, euroscope.AssignedSquawkEvent{Callsign: req.Event.Callsign, Squawk: *req.Event.Squawk}, nil); err != nil {
			return err
		}
	}
	isOwner := strip.Owner == nil || *strip.Owner == "" || *strip.Owner == req.Position
	if !isOwner {
		if req.Event.Sid != nil || req.Event.Route != nil || req.Event.Stand != nil || req.Event.Runway != nil || req.Event.Altitude != nil || req.Event.Heading != nil || req.Event.Remarks != nil || req.Event.Aircraft != nil {
			return errors.New("non-owner cannot modify strip fields")
		}
		return nil
	}

	if err := s.handleRouteUpdate(ctx, req, strip); err != nil {
		return err
	}
	if err := s.handleAircraftAndRemarksUpdate(ctx, req, strip); err != nil {
		return err
	}
	if err := s.handleSidUpdate(ctx, req, strip); err != nil {
		return err
	}
	if err := s.handleStandUpdate(ctx, req, strip); err != nil {
		return err
	}
	if err := s.handleRunwayUpdate(ctx, req, strip); err != nil {
		return err
	}
	if err := s.handleEobtUpdate(ctx, req, strip); err != nil {
		return err
	}
	if err := s.handleAltitudeUpdate(ctx, req, strip); err != nil {
		return err
	}
	if err := s.handleHeadingUpdate(ctx, req, strip); err != nil {
		return err
	}
	// Reserve the observed revision before dispatch, but retire a VA/CA
	// override only after every requested field command has succeeded.
	if req.Event.Heading != nil && strip.BoardState != nil && strip.BoardState.Annotations.HeadingMark != "" {
		current, err := s.stripRepo.GetByCallsign(ctx, req.Session, req.Event.Callsign)
		if err != nil {
			return err
		}
		if current.ID != strip.ID || current.BoardState == nil ||
			current.BoardState.Annotations.HeadingMark != strip.BoardState.Annotations.HeadingMark ||
			(current.Version != req.Event.Revision.Version+1 && !int32PointerEquals(current.Heading, req.Event.Heading)) {
			return shared.RejectAction("RADIS heading changed; refresh the strip")
		}
		state := *current.BoardState
		state.Annotations.HeadingMark = ""
		store := s.stripRepo.(interface {
			UpdateStripBoardState(context.Context, int32, int32, int32, *internalModels.StripBoardState) (bool, error)
		})
		updated, err := store.UpdateStripBoardState(ctx, req.Session, current.ID, current.Version, &state)
		if err != nil {
			return err
		}
		if !updated {
			return shared.RejectAction("RADIS heading changed; refresh the strip")
		}
		if s.stripUpdatePublisher != nil {
			s.stripUpdatePublisher.SendStripUpdate(req.Session, current.Callsign)
		}
	}

	return nil
}

// requestedStripFields names the fields in an edit as clients send them.
func requestedStripFields(event frontendEvents.UpdateStripDataEvent) []string {
	var fields []string
	for _, field := range []struct {
		name      string
		requested bool
	}{
		{"route", event.Route != nil},
		{"sid", event.Sid != nil},
		{"heading", event.Heading != nil},
		{"altitude", event.Altitude != nil},
		{"assigned_squawk", event.Squawk != nil},
		{"aircraft_type", event.Aircraft != nil},
		{"remarks", event.Remarks != nil},
		{"stand", event.Stand != nil},
		{"runway", event.Runway != nil},
		{"eobt", event.Eobt != nil},
	} {
		if field.requested {
			fields = append(fields, field.name)
		}
	}
	return fields
}

func (s *FrontendStripUpdateService) handleRouteUpdate(ctx context.Context, req FrontendStripUpdateRequest, strip *internalModels.Strip) error {
	if req.Event.Route == nil || stringPtrValue(strip.Route) == *req.Event.Route {
		return nil
	}

	if err := shared.DispatchEuroscopeCommand(ctx, s.euroscopeSender, req.Session, req.Cid, euroscope.RouteEvent{Callsign: req.Event.Callsign, Route: *req.Event.Route}, func() { s.euroscopeSender.SendRoute(req.Session, req.Cid, req.Event.Callsign, *req.Event.Route) }); err != nil {
		return err
	}
	return nil
}

func (s *FrontendStripUpdateService) handleAircraftAndRemarksUpdate(ctx context.Context, req FrontendStripUpdateRequest, strip *internalModels.Strip) error {
	aircraftChanged := req.Event.Aircraft != nil && stringPtrValue(strip.AircraftType) != *req.Event.Aircraft
	remarksChanged := req.Event.Remarks != nil && stringPtrValue(strip.Remarks) != *req.Event.Remarks

	switch {
	case aircraftChanged && remarksChanged:
		if err := shared.DispatchEuroscopeCommand(ctx, s.euroscopeSender, req.Session, req.Cid, euroscope.AircraftInfoRemarksEvent{Callsign: req.Event.Callsign, AircraftType: *req.Event.Aircraft, Remarks: *req.Event.Remarks}, func() {
			s.euroscopeSender.SendAircraftInfoAndRemarks(req.Session, req.Cid, req.Event.Callsign, *req.Event.Aircraft, *req.Event.Remarks)
		}); err != nil {
			return err
		}
	case aircraftChanged:
		if err := shared.DispatchEuroscopeCommand(ctx, s.euroscopeSender, req.Session, req.Cid, euroscope.AircraftInfoEvent{Callsign: req.Event.Callsign, AircraftType: *req.Event.Aircraft}, func() {
			s.euroscopeSender.SendAircraftInfo(req.Session, req.Cid, req.Event.Callsign, *req.Event.Aircraft)
		}); err != nil {
			return err
		}
	case remarksChanged:
		if err := shared.DispatchEuroscopeCommand(ctx, s.euroscopeSender, req.Session, req.Cid, euroscope.RemarksEvent{Callsign: req.Event.Callsign, Remarks: *req.Event.Remarks}, func() { s.euroscopeSender.SendRemarks(req.Session, req.Cid, req.Event.Callsign, *req.Event.Remarks) }); err != nil {
			return err
		}
	}

	return nil
}

func (s *FrontendStripUpdateService) handleSidUpdate(ctx context.Context, req FrontendStripUpdateRequest, strip *internalModels.Strip) error {
	if req.Event.Sid == nil || stringPtrValue(strip.Sid) == *req.Event.Sid {
		return nil
	}

	if err := shared.DispatchEuroscopeCommand(ctx, s.euroscopeSender, req.Session, req.Cid, euroscope.SidEvent{Callsign: req.Event.Callsign, Sid: *req.Event.Sid}, func() { s.euroscopeSender.SendSid(req.Session, req.Cid, req.Event.Callsign, *req.Event.Sid) }); err != nil {
		return err
	}
	if err := s.stripRepo.AppendControllerModifiedField(ctx, req.Session, req.Event.Callsign, "sid"); err != nil {
		return err
	}
	if s.pdcReevaluator == nil {
		return nil
	}

	sessionData, err := s.sessionRepo.GetByID(ctx, req.Session)
	if err != nil {
		return err
	}
	updatedStrip := *strip
	updatedStrip.Sid = req.Event.Sid

	return s.pdcReevaluator.ReevaluatePdcInvalidValidationForStrip(ctx, req.Session, &updatedStrip, sessionData.ActiveRunways.DepartureRunways, true, false)
}

func (s *FrontendStripUpdateService) handleStandUpdate(ctx context.Context, req FrontendStripUpdateRequest, strip *internalModels.Strip) error {
	if req.Event.Stand == nil || stringPtrValue(strip.Stand) == *req.Event.Stand {
		return nil
	}

	if err := shared.DispatchEuroscopeCommand(ctx, s.euroscopeSender, req.Session, req.Cid, euroscope.StandEvent{Callsign: req.Event.Callsign, Stand: *req.Event.Stand}, func() { s.euroscopeSender.SendStand(req.Session, req.Cid, req.Event.Callsign, *req.Event.Stand) }); err != nil {
		return err
	}
	if err := s.stripRepo.AppendControllerModifiedField(ctx, req.Session, req.Event.Callsign, "stand"); err != nil {
		return err
	}
	if s.standUpdater != nil {
		return s.standUpdater.UpdateStand(ctx, req.Session, req.Event.Callsign, *req.Event.Stand)
	}

	return nil
}

func (s *FrontendStripUpdateService) handleRunwayUpdate(ctx context.Context, req FrontendStripUpdateRequest, strip *internalModels.Strip) error {
	if req.Event.Runway == nil || stringPtrValue(strip.Runway) == *req.Event.Runway {
		return nil
	}

	if err := shared.DispatchEuroscopeCommand(ctx, s.euroscopeSender, req.Session, req.Cid, euroscope.AircraftRunwayEvent{Callsign: req.Event.Callsign, Runway: *req.Event.Runway}, func() { s.euroscopeSender.SendRunway(req.Session, req.Cid, req.Event.Callsign, *req.Event.Runway) }); err != nil {
		return err
	}
	affected, err := s.stripRepo.UpdateRunway(ctx, req.Session, req.Event.Callsign, req.Event.Runway, nil)
	if err != nil || affected == 0 {
		return err
	}
	if err := s.stripRepo.AppendControllerModifiedField(ctx, req.Session, req.Event.Callsign, "runway"); err != nil {
		return err
	}
	if s.routeRecalculator != nil {
		// An earlier field in this message may have cached the strip with its old runway.
		if state := shared.GetWebsocketMessageState(ctx); state != nil {
			if cached := state.ExistingStrips[strings.ToUpper(strings.TrimSpace(req.Event.Callsign))]; cached != nil {
				runway := *req.Event.Runway
				cached.Runway = &runway
			}
		}
		if err := s.routeRecalculator.UpdateRouteForStripContext(ctx, req.Event.Callsign, req.Session, true); err != nil {
			slog.ErrorContext(ctx, "Error updating route after runway assignment", slog.String("callsign", req.Event.Callsign), slog.Any("error", err))
		}
	}
	if shared.IsRunwayBay(strip.Bay) {
		shared.PublishStripUpdate(ctx, s.stripUpdatePublisher, req.Session, req.Event.Callsign)
	}
	if s.pdcReevaluator != nil {
		if err := s.pdcReevaluator.ReevaluatePdcInvalidValidation(ctx, req.Session, req.Event.Callsign, true, false); err != nil {
			return err
		}
	}
	if s.departureReevaluator != nil {
		return s.departureReevaluator.ReevaluateDepartureValidation(ctx, req.Session, req.Event.Callsign, true, false)
	}

	return nil
}

func (s *FrontendStripUpdateService) handleEobtUpdate(ctx context.Context, req FrontendStripUpdateRequest, strip *internalModels.Strip) error {
	if req.Event.Eobt == nil {
		return nil
	}

	eobt := strings.TrimSpace(*req.Event.Eobt)
	if stringPtrValue(strip.EffectiveEobt()) == eobt {
		return nil
	}
	if !isValidFrontendClockValue(eobt) {
		return errors.New("invalid eobt: expected HHMM")
	}

	if err := shared.DispatchEuroscopeCommand(ctx, s.euroscopeSender, req.Session, req.Cid, euroscope.EobtEvent{Callsign: req.Event.Callsign, Eobt: eobt}, func() { s.euroscopeSender.SendEobt(req.Session, req.Cid, req.Event.Callsign, eobt) }); err != nil {
		return err
	}
	if s.cdmService == nil {
		return errors.New("CDM service not available")
	}
	if err := s.cdmService.HandleEobtUpdate(ctx, req.Session, req.Event.Callsign, eobt, req.Position, "ATC"); err != nil {
		return err
	}
	if s.stripUpdatePublisher != nil {
		s.stripUpdatePublisher.SendStripUpdate(req.Session, req.Event.Callsign)
	}

	return nil
}

func (s *FrontendStripUpdateService) handleAltitudeUpdate(ctx context.Context, req FrontendStripUpdateRequest, strip *internalModels.Strip) error {
	if req.Event.Altitude == nil || int32PointerEquals(strip.ClearedAltitude, req.Event.Altitude) {
		return nil
	}

	if err := shared.DispatchEuroscopeCommand(ctx, s.euroscopeSender, req.Session, req.Cid, euroscope.ClearedAltitudeEvent{Callsign: req.Event.Callsign, Altitude: *req.Event.Altitude}, func() {
		s.euroscopeSender.SendClearedAltitude(req.Session, req.Cid, req.Event.Callsign, *req.Event.Altitude)
	}); err != nil {
		return err
	}
	return s.stripRepo.AppendControllerModifiedField(ctx, req.Session, req.Event.Callsign, "cleared_altitude")
}

func (s *FrontendStripUpdateService) handleHeadingUpdate(ctx context.Context, req FrontendStripUpdateRequest, strip *internalModels.Strip) error {
	if req.Event.Heading == nil || int32PointerEquals(strip.Heading, req.Event.Heading) {
		return nil
	}

	if err := shared.DispatchEuroscopeCommand(ctx, s.euroscopeSender, req.Session, req.Cid, euroscope.HeadingEvent{Callsign: req.Event.Callsign, Heading: *req.Event.Heading}, func() { s.euroscopeSender.SendHeading(req.Session, req.Cid, req.Event.Callsign, *req.Event.Heading) }); err != nil {
		return err
	}
	return s.stripRepo.AppendControllerModifiedField(ctx, req.Session, req.Event.Callsign, "heading")
}

func int32PointerEquals(left *int32, right *int32) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}
