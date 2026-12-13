// Package routefact owns authenticated EuroScope direct-to facts. It resolves
// identity, tracking authority, and navigation data on the backend before one
// atomic AMAN aggregate replacement is committed.
package routefact

import (
	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/navdata"
	"FlightStrips/internal/aman/sequence"
	"FlightStrips/internal/aman/trajectory"
	"FlightStrips/internal/coordinationrequest"
	internalModels "FlightStrips/internal/models"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	maxCommitAttempts      = 3
	maximumFutureClockSkew = 30 * time.Second
)

type Repository interface {
	aman.AirportStateReader
	aman.StateCommitter
}

type transactionalRepository interface {
	LoadRouteFactState(context.Context, string, string, string) (context.Context, aman.AirportState, error)
	CommitRouteFact(context.Context, aman.StateCommit, string, string) (aman.CommitResult, error)
	ValidateRouteFact(context.Context, aman.SequenceRevision, string, string, string) error
}

type StripReader interface {
	GetByCallsign(context.Context, int32, string) (*internalModels.Strip, error)
}

type GeometryReader interface {
	navdata.GeometrySnapshotReader
	Route(context.Context, navdata.RouteKey) (navdata.RouteGeometry, error)
}

// Reconciler re-runs backend-owned route projection and prediction after the
// durable fact replacement. It deliberately accepts no client geometry or
// timing input.
type Reconciler interface {
	Reconcile(context.Context)
}

type ClearanceCorrelator interface {
	ObserveClearance(context.Context, coordinationrequest.ClearanceFact) (coordinationrequest.CommitResult, error)
}

type Dependencies struct {
	Repository            Repository
	Strips                StripReader
	Geometry              GeometryReader
	Publisher             sequence.FullStatePublisher
	Reconciler            Reconciler
	RequestReconciliation func(context.Context, string)
	Now                   func() time.Time
	NewID                 func() string
	Correlator            ClearanceCorrelator
}

type Service struct{ deps Dependencies }

type Report struct {
	Session            int32
	Airport            string
	Callsign           string
	ControllerCallsign string
	DirectToFix        *string
	ObservedAt         time.Time
}

func New(deps Dependencies) (*Service, error) {
	if deps.Repository == nil || deps.Strips == nil || deps.Geometry == nil || deps.Publisher == nil || deps.Reconciler == nil {
		return nil, errors.New("AMAN route facts require repository, strips, geometry, publisher, and reconciler")
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.NewID == nil {
		deps.NewID = uuid.NewString
	}
	return &Service{deps: deps}, nil
}

func (s *Service) ReportDirectTo(ctx context.Context, session int32, airport, callsign, controllerCallsign string, directToFix *string, observedAt time.Time) error {
	ctx = aman.WithSession(ctx, session)
	report := Report{Session: session, Airport: airport, Callsign: callsign, ControllerCallsign: controllerCallsign, DirectToFix: directToFix, ObservedAt: observedAt}
	report.Airport = strings.ToUpper(strings.TrimSpace(report.Airport))
	report.Callsign = strings.ToUpper(strings.TrimSpace(report.Callsign))
	report.ControllerCallsign = strings.ToUpper(strings.TrimSpace(report.ControllerCallsign))
	if report.Session <= 0 || len(report.Airport) != 4 || report.Callsign == "" || report.ControllerCallsign == "" ||
		report.ObservedAt.IsZero() || report.ObservedAt.Location() != time.UTC {
		return domain(aman.ErrorInvalidArgument, "direct-to report is incomplete")
	}
	now := s.deps.Now().UTC()
	if report.ObservedAt.After(now.Add(maximumFutureClockSkew)) {
		return domain(aman.ErrorInvalidArgument, "direct-to observation cannot be in the future")
	}
	if report.ObservedAt.After(now) {
		report.ObservedAt = now
	}
	var fix *string
	if report.DirectToFix != nil {
		normalized := strings.ToUpper(strings.TrimSpace(*report.DirectToFix))
		if normalized != "" {
			fix = &normalized
		}
	}

	for attempt := 0; attempt < maxCommitAttempts; attempt++ {
		attemptCtx := ctx
		var state aman.AirportState
		var err error
		transactional, guarded := s.deps.Repository.(transactionalRepository)
		if guarded {
			attemptCtx, state, err = transactional.LoadRouteFactState(ctx, report.Airport, report.Callsign, report.ControllerCallsign)
		} else {
			if _, err = s.authorize(ctx, report); err == nil {
				state, err = s.deps.Repository.LoadAirportState(ctx, report.Airport)
			}
		}
		if err != nil {
			return err
		}
		flightIndex := -1
		for index := range state.Flights {
			if matchesFlight(state.Flights[index], report.Callsign) &&
				state.Flights[index].State != aman.StateLanded && state.Flights[index].State != aman.StateRemoved {
				if flightIndex >= 0 {
					return domain(aman.ErrorActiveFlightConflict, "callsign resolves to multiple active AMAN flights")
				}
				flightIndex = index
			}
		}
		if flightIndex < 0 {
			return domain(aman.ErrorNotFound, "active AMAN flight was not found")
		}
		// Each attempt gets a fresh manifest view. The worker loads the
		// other flights' routes when it takes the scheduled replan.
		if geometry, ok := s.deps.Geometry.(navdata.GeometryReadScoper); ok {
			flights := state.Flights
			if s.deps.RequestReconciliation != nil {
				flights = flights[flightIndex : flightIndex+1]
			}
			keys := make([]navdata.RouteKey, 0, len(flights))
			for _, flight := range flights {
				if flight.ActiveRouteKey != nil {
					keys = append(keys, navdata.RouteKey(*flight.ActiveRouteKey))
				}
			}
			attemptCtx, err = geometry.WithGeometryReadScope(attemptCtx, navdata.AirportID(report.Airport), keys)
			if err != nil {
				return err
			}
		}

		snapshot, err := s.deps.Geometry.ActiveGeometrySnapshot(attemptCtx, navdata.AirportID(report.Airport))
		if err != nil {
			return err
		}
		dataset := datasetVersion(snapshot.Manifest.Version)
		if fix != nil && !containsCompleteFix(snapshot, *fix) {
			return domain(aman.ErrorDegradedOrIncompleteGeometry, "direct-to fix is unknown or incomplete in active navigation data")
		}
		flight := state.Flights[flightIndex]
		if fix != nil {
			feederFix, legacySTARFamily := flight.TerminalPathIdentity()
			if (feederFix == "" && legacySTARFamily == "") || flight.SelectedRunwayGroup == nil {
				return domain(aman.ErrorDegradedOrIncompleteGeometry, "flight has no active route geometry for direct-to validation")
			}
			fallback := flight.Prediction != nil && flight.Prediction.Basis == aman.PredictionBasisFallback
			prior, alternate := flight.RouteProgress, flight.FallbackRouteProgress
			if fallback {
				// Retained filed-route metadata may predate an amendment. The
				// current fallback cursor owns its geometry and plan revision.
				prior, alternate = flight.FallbackRouteProgress, flight.RouteProgress
				if prior != nil && prior.RunwayGroupID != *flight.SelectedRunwayGroup {
					return domain(aman.ErrorDegradedOrIncompleteGeometry, "fallback progress does not match the selected runway")
				}
			}
			flightPlanRevision := uint64(0)
			if prior != nil {
				flightPlanRevision = prior.FlightPlanRevision
			} else if flight.LatestObservation != nil && flight.LatestObservation.FlightPlan.Revision != nil {
				flightPlanRevision = *flight.LatestObservation.FlightPlan.Revision
			}
			input := trajectory.Input{Airport: navdata.AirportID(report.Airport), FeederFix: navdata.FixID(feederFix), Feeder: navdata.FeederID(legacySTARFamily), RunwayGroup: *flight.SelectedRunwayGroup, FlightPlanRevision: flightPlanRevision, Prior: prior}
			var route navdata.RouteGeometry
			if fallback {
				digest := flight.Prediction.GeometryDigest
				if prior != nil {
					digest = prior.GeometryDigest
				}
				terminalSnapshot, terminal, terminalErr := trajectory.TerminalFallbackRoute(snapshot, input, digest)
				if terminalErr == nil {
					snapshot, route = terminalSnapshot, terminal
				} else {
					if flight.ActiveRouteKey == nil {
						return domain(aman.ErrorDegradedOrIncompleteGeometry, "accepted fallback geometry is unavailable")
					}
					route, err = s.deps.Geometry.Route(attemptCtx, navdata.RouteKey(*flight.ActiveRouteKey))
					if err != nil {
						return err
					}
					if route.Digest != digest {
						return domain(aman.ErrorDegradedOrIncompleteGeometry, "retained filed route does not match the accepted fallback geometry")
					}
				}
				// Do not silently drop a terminal progress floor after a
				// snapshot change; prediction must first accept the new path.
				compatibleInput := input
				compatibleInput.Prior = nil
				if prior != nil && trajectory.NewestCompatibleProgress(snapshot, route, compatibleInput, prior) == nil {
					return domain(aman.ErrorDegradedOrIncompleteGeometry, "fallback progress does not match the active navigation snapshot")
				}
			} else {
				if flight.ActiveRouteKey == nil {
					return domain(aman.ErrorDegradedOrIncompleteGeometry, "flight has no active route geometry for direct-to validation")
				}
				route, err = s.deps.Geometry.Route(attemptCtx, navdata.RouteKey(*flight.ActiveRouteKey))
				if err != nil {
					return err
				}
			}
			input.Prior = trajectory.NewestCompatibleProgress(snapshot, route, input, alternate)
			if !trajectory.DirectToTargetOnForwardPath(snapshot, route, input, navdata.FixID(*fix)) {
				return domain(aman.ErrorDegradedOrIncompleteGeometry, "direct-to fix is not on the flight's forward route")
			}
		}
		// Persistent adapters check tracking authority atomically in the write.
		// Other adapters retain the explicit check after navigation validation.
		if !guarded {
			if _, err := s.authorize(ctx, report); err != nil {
				return err
			}
		}

		current := state.Flights[flightIndex].ActiveRouteFact
		if sameFact(current, fix) {
			if guarded {
				err := transactional.ValidateRouteFact(attemptCtx, state.Revision, report.Airport, report.Callsign, report.ControllerCallsign)
				if err != nil {
					var domainErr *aman.DomainError
					if errors.As(err, &domainErr) && domainErr.Class == aman.ErrorRevisionConflict {
						if err := waitForFactRetry(ctx, attempt); err != nil {
							return err
						}
						continue
					}
					return err
				}
			}
			if fix != nil && s.deps.Correlator != nil {
				return s.correlateDirect(context.WithoutCancel(ctx), report.Airport, state.Flights[flightIndex].Callsign, current.ID, *fix, current.Issuer, current.ObservedAt)
			}
			return nil
		}
		state.Flights = append([]aman.AMANFlight(nil), state.Flights...)
		factState, factFix := aman.RouteFactCleared, ""
		if fix != nil {
			factState, factFix = aman.RouteFactActive, *fix
		} else if current != nil && (current.State == "" || current.State == aman.RouteFactActive) {
			// Preserve the last accepted target as evidence after EuroScope clears
			// the direct. Trajectory ignores it while the aircraft projects onto
			// its route, but can use it as a conservative vectors fallback.
			factFix = current.Fix
		}
		state.Flights[flightIndex].ActiveRouteFact = &aman.RouteFact{
			ID: s.deps.NewID(), Callsign: state.Flights[flightIndex].Callsign, Fix: factFix, Issuer: report.ControllerCallsign,
			ObservedAt: report.ObservedAt, ReceivedAt: now, DatasetVersion: dataset, State: factState,
		}
		if prediction := state.Flights[flightIndex].Prediction; prediction != nil {
			pending := prediction.WithoutRouteProjection()
			state.Flights[flightIndex].Prediction = &pending
		}
		state.Revision++
		for index := range state.Flights {
			if slot := state.Flights[index].Slot; slot != nil {
				copy := *slot
				copy.Revision = state.Revision
				state.Flights[index].Slot = &copy
			}
			// Offers belong to the prior aggregate revision and are recalculated
			// by the operational reconciliation triggered after this commit.
			state.Flights[index].QueueOffers = nil
		}
		state.GeneratedAt = now
		commit := aman.StateCommit{ExpectedRevision: state.Revision - 1, State: state}
		var committed aman.CommitResult
		if guarded {
			committed, err = transactional.CommitRouteFact(attemptCtx, commit, report.Callsign, report.ControllerCallsign)
		} else {
			committed, err = s.deps.Repository.Commit(attemptCtx, commit)
		}
		if err != nil {
			var domainErr *aman.DomainError
			if errors.As(err, &domainErr) && domainErr.Class == aman.ErrorRevisionConflict {
				if err := waitForFactRetry(ctx, attempt); err != nil {
					return err
				}
				continue
			}
			return err
		}
		publishCtx := context.WithoutCancel(attemptCtx)
		if s.deps.RequestReconciliation != nil {
			// Publish the accepted controller fact before waking the worker.
			// The worker will also see it if immediate publication fails.
			defer s.deps.RequestReconciliation(ctx, report.Airport)
		} else if fix != nil && s.deps.Correlator != nil {
			fact := state.Flights[flightIndex].ActiveRouteFact
			publishCtx = coordinationrequest.WithAggregateClearance(publishCtx, coordinationrequest.ClearanceFact{Airport: report.Airport,
				Callsign: coordinationrequest.Callsign(state.Flights[flightIndex].Callsign), FactID: fact.ID, Kind: coordinationrequest.KindRouteDirect,
				Value: *fix, Issuer: report.ControllerCallsign, ObservedAt: report.ObservedAt})
		}
		if err := s.deps.Publisher.PublishAMANState(publishCtx, committed.State); err != nil {
			return err
		}
		if s.deps.RequestReconciliation == nil {
			if scoped, ok := s.deps.Reconciler.(interface{ ReconcileSession(context.Context, string) }); ok {
				scoped.ReconcileSession(publishCtx, report.Airport)
			} else {
				s.deps.Reconciler.Reconcile(publishCtx)
			}
		}
		if fix != nil && s.deps.Correlator != nil {
			return s.correlateDirect(publishCtx, report.Airport, state.Flights[flightIndex].Callsign, state.Flights[flightIndex].ActiveRouteFact.ID, *fix, report.ControllerCallsign, report.ObservedAt)
		}
		return nil
	}
	return domain(aman.ErrorRevisionConflict, "direct-to fact conflicted with concurrent AMAN updates")
}

func waitForFactRetry(ctx context.Context, attempt int) error {
	if attempt+1 >= maxCommitAttempts {
		return nil
	}
	timer := time.NewTimer(5 * time.Millisecond << attempt)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (s *Service) correlateDirect(ctx context.Context, airport string, callsign aman.Callsign, factID, fix, issuer string, observedAt time.Time) error {
	_, err := s.deps.Correlator.ObserveClearance(ctx, coordinationrequest.ClearanceFact{Airport: airport,
		Callsign: coordinationrequest.Callsign(callsign), FactID: factID, Kind: coordinationrequest.KindRouteDirect,
		Value: fix, Issuer: issuer, ObservedAt: observedAt})
	if err != nil {
		return fmt.Errorf("correlate direct-to clearance: %w", err)
	}
	return nil
}

// ReportSpeed correlates a controller-assigned EuroScope speed without using
// agreement as, or introducing the value into, a prediction input.
func (s *Service) ReportSpeed(ctx context.Context, session int32, airport, callsign, controllerCallsign, value string, observedAt time.Time) error {
	ctx = aman.WithSession(ctx, session)
	report := Report{Session: session, Airport: strings.ToUpper(strings.TrimSpace(airport)), Callsign: strings.ToUpper(strings.TrimSpace(callsign)),
		ControllerCallsign: strings.ToUpper(strings.TrimSpace(controllerCallsign)), ObservedAt: observedAt}
	value = strings.ToUpper(strings.TrimSpace(value))
	now := s.deps.Now().UTC()
	if report.Session <= 0 || len(report.Airport) != 4 || report.Callsign == "" || report.ControllerCallsign == "" || value == "" || !utcObservation(observedAt, now) {
		return domain(aman.ErrorInvalidArgument, "speed report is incomplete")
	}
	if observedAt.After(now) {
		observedAt, report.ObservedAt = now, now
	}
	if _, err := s.authorize(ctx, report); err != nil {
		return err
	}
	if reader, ok := s.deps.Repository.(aman.FactFlightReader); ok {
		id, err := reader.FindActiveFactFlight(ctx, report.Airport, report.Callsign)
		if err != nil {
			return err
		}
		if s.deps.Correlator == nil {
			return nil
		}
		_, err = s.deps.Correlator.ObserveClearance(context.WithoutCancel(ctx), coordinationrequest.ClearanceFact{
			Airport: report.Airport, Callsign: coordinationrequest.Callsign(id), FactID: s.deps.NewID(), Kind: coordinationrequest.KindSpeed,
			Value: value, Issuer: report.ControllerCallsign, ObservedAt: observedAt,
		})
		return err
	}
	state, err := s.deps.Repository.LoadAirportState(ctx, report.Airport)
	if err != nil {
		return err
	}
	for _, flight := range state.Flights {
		if matchesFlight(flight, report.Callsign) && flight.State != aman.StateLanded && flight.State != aman.StateRemoved {
			if s.deps.Correlator == nil {
				return nil
			}
			_, err = s.deps.Correlator.ObserveClearance(context.WithoutCancel(ctx), coordinationrequest.ClearanceFact{
				Airport: report.Airport, Callsign: coordinationrequest.Callsign(flight.Callsign), FactID: s.deps.NewID(), Kind: coordinationrequest.KindSpeed,
				Value: value, Issuer: report.ControllerCallsign, ObservedAt: observedAt,
			})
			return err
		}
	}
	return domain(aman.ErrorNotFound, "active AMAN flight was not found")
}

func utcObservation(value, now time.Time) bool {
	return !value.IsZero() && value.Location() == time.UTC && !value.After(now.Add(maximumFutureClockSkew))
}

func (s *Service) authorize(ctx context.Context, report Report) (*internalModels.Strip, error) {
	strip, err := s.deps.Strips.GetByCallsign(ctx, report.Session, report.Callsign)
	if err != nil {
		return nil, domain(aman.ErrorUnauthorized, "flight is not bound to the authenticated session")
	}
	if strip == nil || !strings.EqualFold(strings.TrimSpace(strip.TrackingController), report.ControllerCallsign) {
		return nil, domain(aman.ErrorUnauthorized, "only the current tracking controller may report a direct-to fact")
	}
	return strip, nil
}

func matchesFlight(flight aman.AMANFlight, callsign string) bool {
	return strings.EqualFold(strings.TrimSpace(flight.Callsign), strings.TrimSpace(callsign))
}

func containsCompleteFix(snapshot navdata.ActiveGeometrySnapshot, identifier string) bool {
	for _, fix := range snapshot.Fixes {
		if strings.EqualFold(string(fix.ID), identifier) && fix.Validate() == nil {
			return true
		}
	}
	return false
}

func sameFact(current *aman.RouteFact, fix *string) bool {
	if fix == nil {
		return current == nil || current.State == aman.RouteFactCleared
	}
	return current != nil && (current.State == "" || current.State == aman.RouteFactActive) && strings.EqualFold(current.Fix, *fix)
}

func datasetVersion(version navdata.DatasetVersion) string {
	return strings.Join([]string{
		version.Cycle,
		version.SourceRevision,
		version.EffectiveFrom.UTC().Format(time.RFC3339Nano),
		version.EffectiveUntil.UTC().Format(time.RFC3339Nano),
	}, "|")
}

func domain(class aman.ErrorClass, message string) error {
	return &aman.DomainError{Class: class, Message: fmt.Sprintf("AMAN route fact: %s", message)}
}
