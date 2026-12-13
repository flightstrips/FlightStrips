package operational

import (
	"context"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/navdata"
)

type routeMaterializationCacheKey struct{}

type reconciliationRoutes struct {
	materialized map[routeMaterializationInput]navdata.RouteKey
	readContext  context.Context
}

type routeMaterializationInput struct {
	semanticKey   navdata.RouteKey
	callsign      aman.Callsign
	terminalEntry navdata.FixID
}

// A replan can lose the sequence revision after materializing a route. The
// route has its own durable write and does not have to be rebuilt on retry.
func (s *Service) materializeRoute(ctx context.Context, query navdata.RouteQuery, semanticKey navdata.RouteKey) (navdata.RouteKey, error) {
	routes, _ := ctx.Value(routeMaterializationCacheKey{}).(*reconciliationRoutes)
	if routes == nil {
		return s.deps.Materializer.MaterializeRoute(ctx, query, routeResolverVersion)
	}
	input := routeMaterializationInput{semanticKey: semanticKey, callsign: query.Callsign}
	if query.TerminalEntry != nil {
		input.terminalEntry = *query.TerminalEntry
	}
	if key, found := routes.materialized[input]; found {
		return key, nil
	}
	key, err := s.deps.Materializer.MaterializeRoute(ctx, query, routeResolverVersion)
	if err == nil {
		routes.materialized[input] = key
	}
	return key, err
}

func (s *Service) reconciliationGeometry(ctx context.Context, state aman.AirportState) context.Context {
	routes, _ := ctx.Value(routeMaterializationCacheKey{}).(*reconciliationRoutes)
	geometry, ok := s.deps.Geometry.(navdata.GeometryReadScoper)
	if routes == nil || !ok {
		return ctx
	}
	if routes.readContext == nil {
		keys := make([]navdata.RouteKey, 0, len(state.Flights))
		for _, flight := range state.Flights {
			if flight.ActiveRouteKey != nil {
				keys = append(keys, navdata.RouteKey(*flight.ActiveRouteKey))
			}
		}
		routes.readContext = ctx
		if scoped, err := geometry.WithGeometryReadScope(ctx, navdata.AirportID(state.Airport), keys); err == nil {
			routes.readContext = scoped
		}
	}
	return routes.readContext
}
