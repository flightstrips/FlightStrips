package frontend

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"FlightStrips/internal/aman"
	internalModels "FlightStrips/internal/models"
	events "FlightStrips/pkg/events/frontend"
)

func (hub *Hub) controllerSequencingFamilies(identity clientIdentity, online, available map[string]bool) []string {
	definition, _ := hub.airports.Lookup(identity.airport)
	families := make([]string, 0)
	for _, family := range definition.ControllerSequencingFamilies(hub.amanRoleForIdentity(identity), online) {
		if available[family] && !slices.Contains(families, family) {
			families = append(families, family)
		}
	}
	slices.Sort(families)
	return families
}

func availableSTARFamilies(state events.AMANState) map[string]bool {
	families := map[string]bool{}
	if state.TimelineConfig == nil {
		return families
	}
	for _, mapping := range state.TimelineConfig.Mappings {
		for _, side := range []*string{mapping.Left, mapping.Right} {
			if side != nil && *side != "" {
				families[strings.ToUpper(strings.TrimSpace(*side))] = true
			}
		}
	}
	return families
}

// A timeline publication can change which of the configured families may
// sequence. Refresh client permissions only when the available set changes.
func (hub *Hub) refreshAMANAuthorityOnTimelineChange(session int32, state events.AMANState) {
	if hub.amanCommandService == nil || session <= 0 {
		return
	}
	families := availableSTARFamilies(state)
	hub.amanTimelineMu.Lock()
	defer hub.amanTimelineMu.Unlock()
	previous, known := hub.amanTimelineFamilies[session]
	if hub.sessionRemoved(session) || (known && maps.Equal(previous, families)) {
		return
	}
	if hub.amanTimelineFamilies == nil {
		hub.amanTimelineFamilies = make(map[int32]map[string]bool)
	}
	hub.amanTimelineFamilies[session] = families
	hub.refreshAMANFMPAuthority(session)
}

// amanOnlinePositions looks up staffed positions by configured frequency.
// An unavailable lookup must not widen permissions for unstaffed positions.
func (hub *Hub) amanOnlinePositions(ctx context.Context, session int32, airport string) (map[string]bool, error) {
	controllers, err := hub.amanControllers(ctx, session)
	if err != nil {
		return nil, err
	}
	return hub.amanPositions(airport, controllers), nil
}

func (hub *Hub) amanControllers(ctx context.Context, session int32) ([]*internalModels.Controller, error) {
	if hub.server == nil || hub.server.GetControllerRepository() == nil {
		return nil, errControllerPresenceUnavailable
	}
	controllers, err := hub.server.GetControllerRepository().ListBySession(ctx, session)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errControllerPresenceUnavailable, err)
	}
	return controllers, nil
}

func (hub *Hub) amanPositions(airport string, controllers []*internalModels.Controller) map[string]bool {
	online := map[string]bool{}
	for _, controller := range controllers {
		if controller == nil || controller.Observer {
			continue
		}
		if role := hub.amanRoleForIdentity(clientIdentity{airport: airport, position: controller.Position}); role != "" {
			online[role] = true
		}
	}
	return online
}

var errNoSequencingState = errors.New("AMAN state is unavailable for controller sequencing")

// authorizeControllerSequencing checks that every flight a sequence-order
// command names, and any STAR family it assigns, belongs to the controller's
// own STAR families.
func (hub *Hub) authorizeControllerSequencing(ctx context.Context, identity clientIdentity, revision aman.SequenceRevision, callsigns []aman.Callsign, starFamily *string) error {
	if hub.amanStateProvider == nil {
		return errNoSequencingState
	}
	event, err := hub.amanStateProvider.CurrentAMANState(aman.WithSession(ctx, identity.session), identity.airport)
	if err != nil {
		return fmt.Errorf("%w: %v", errNoSequencingState, err)
	}
	if uint64(revision) != event.Data.Revision {
		return &aman.DomainError{Class: aman.ErrorRevisionConflict, Message: fmt.Sprintf("expected revision %d does not match current revision %d", revision, event.Data.Revision)}
	}
	position := hub.amanRoleForIdentity(identity)
	online, err := hub.amanOnlinePositions(ctx, identity.session, identity.airport)
	if err != nil {
		return err
	}
	families := hub.controllerSequencingFamilies(identity, online, availableSTARFamilies(event.Data))
	if len(families) == 0 {
		return &aman.DomainError{Class: aman.ErrorUnauthorized, Message: fmt.Sprintf("%s has no STAR families to sequence; FMP authority is required", position)}
	}
	outside := func(what string) error {
		return &aman.DomainError{Class: aman.ErrorUnauthorized, Message: fmt.Sprintf("%s is not on your STAR families (%s)", what, strings.Join(families, ", "))}
	}
	if starFamily != nil && !slices.Contains(families, strings.ToUpper(strings.TrimSpace(*starFamily))) {
		return outside("STAR family " + *starFamily)
	}
	byCallsign := make(map[string]events.AMANFlight, len(event.Data.Flights))
	for _, flight := range event.Data.Flights {
		byCallsign[strings.ToUpper(flight.Callsign)] = flight
	}
	for _, callsign := range callsigns {
		flight, ok := byCallsign[strings.ToUpper(string(callsign))]
		if !ok || flight.STARFamily == nil || !slices.Contains(families, strings.ToUpper(*flight.STARFamily)) {
			return outside(string(callsign))
		}
	}
	return nil
}

// amanSequenceContext authorizes a sequence-order command. FMP authority
// allows any flight; other controllers are limited to their STAR families.
func (hub *Hub) amanSequenceContext(ctx context.Context, client *Client, revision aman.SequenceRevision, callsigns []aman.Callsign, starFamily *string) (aman.CommandContext, error) {
	identity := client.messageIdentity(ctx)
	auth, err := hub.coordinationContextForIdentity(client, identity)
	if err != nil {
		return aman.CommandContext{}, err
	}
	if identity.session == WaitingForEuroscopeConnectionSessionId {
		return aman.CommandContext{}, &aman.DomainError{Class: aman.ErrorUnauthorized, Message: "AMAN sequencing requires a EuroScope session"}
	}
	commandContext := aman.CommandContext{
		SessionID: identity.session, Airport: auth.Airport, Actor: auth.Actor,
		Role: auth.Role, ReceivedAt: auth.ReceivedAt, FMPAuthority: auth.FMPAuthority,
	}
	if commandContext.HasFMPAuthority() {
		return commandContext, nil
	}
	if err := hub.authorizeControllerSequencing(ctx, identity, revision, callsigns, starFamily); err != nil {
		var domain *aman.DomainError
		if errors.As(err, &domain) {
			return aman.CommandContext{}, err
		}
		return aman.CommandContext{}, &aman.DomainError{Class: aman.ErrorDependencyUnavailable, Message: "AMAN state is unavailable; try again"}
	}
	commandContext.ControllerSequencing = true
	return commandContext, nil
}

func runAMANSequenceCommand(ctx context.Context, client *Client, metadata aman.CommandMetadata, callsigns []aman.Callsign, starFamily *string, execute func(aman.CommandContext) (aman.CommandExecution, error)) error {
	auth, err := client.hub.amanSequenceContext(ctx, client, metadata.ExpectedRevision, callsigns, starFamily)
	if err != nil {
		return rejectDecodedAMAN(ctx, client, metadata.CommandID, err)
	}
	return executeAMANCommand(ctx, client, metadata.CommandID, auth, execute)
}
