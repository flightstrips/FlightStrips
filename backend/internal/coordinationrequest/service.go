package coordinationrequest

import (
	"FlightStrips/internal/aman"
	"context"
	"errors"
	"strings"
	"time"
)

var (
	ErrUnauthorized   = errors.New("coordination request command is unauthorized")
	ErrWrongRecipient = errors.New("coordination request is not assigned to the authoritative controller")
)

// CommandContext contains only server-derived authentication and receipt
// facts. Transports must never populate it from request payload data.
type CommandContext struct {
	SessionID  int32
	Airport    string
	Actor      string
	Role       string
	Controller ControllerID
	ReceivedAt time.Time
	// FMPAuthority grants FMP coordination rights to a non-FMP role: a
	// controller who forced FMP while no FMP position is online.
	FMPAuthority bool
}

// HasFMPAuthority reports whether the actor may act as the FMP.
func (c CommandContext) HasFMPAuthority() bool {
	return c.FMPAuthority || aman.IsFMPRole(c.Role)
}

type SubmitCommand struct {
	CommandID        string
	ExpectedRevision uint64
	Callsign         Callsign
	Kind             Kind
	Payload          Payload
}

type DecisionCommand struct {
	CommandID        string
	ExpectedRevision uint64
	RequestID        RequestID
	Reason           string
}

type submitRepository interface {
	Submit(context.Context, Request, uint64) (CommitResult, error)
	Get(context.Context, string, RequestID) (Request, error)
	Decide(context.Context, RequestID, Decision, uint64) (CommitResult, error)
	TransferPending(context.Context, OwnershipFact) (TransferResult, error)
}

type clearanceRepository interface {
	CorrelateAccepted(context.Context, ClearanceFact) (CommitResult, error)
}

func (s *Service) ObserveClearance(ctx context.Context, fact ClearanceFact) (CommitResult, error) {
	if s == nil || s.repository == nil {
		return CommitResult{}, errors.New("coordination request service is not configured")
	}
	repository, ok := s.repository.(clearanceRepository)
	if !ok {
		return CommitResult{}, errors.New("coordination clearance correlation is not configured")
	}
	result, err := repository.CorrelateAccepted(ctx, fact)
	if err == nil && result.Request.ID != "" && !result.Duplicate && s.notify != nil {
		s.notify(fact.Airport)
	}
	return result, err
}

func (s *Service) SetClearanceNotifier(notify func(string)) { s.notify = notify }

type replayRepository interface {
	ReplayAirport(context.Context, string) ([]Request, error)
}

// Snapshot returns the complete authoritative replacement visible to the caller.
func (s *Service) Snapshot(ctx context.Context, auth CommandContext) (TransferResult, error) {
	ctx = aman.WithSession(ctx, auth.SessionID)
	if err := s.validateContext(auth); err != nil {
		return TransferResult{}, err
	}
	replay, ok := s.repository.(replayRepository)
	if !ok {
		return TransferResult{}, errors.New("coordination request projection is not configured")
	}
	requests, err := replay.ReplayAirport(ctx, auth.Airport)
	if err != nil {
		return TransferResult{}, err
	}
	projected, err := Project(requests, Audience{Controller: auth.Controller, Role: auth.Role, FMPAuthority: auth.FMPAuthority})
	return TransferResult{Requests: projected, Revision: coordinationRevision(requests)}, err
}

// ObserveOwnership applies a trusted authoritative tracking-controller fact.
func (s *Service) ObserveOwnership(ctx context.Context, fact OwnershipFact) (TransferResult, error) {
	if s == nil || s.repository == nil {
		return TransferResult{}, errors.New("coordination request service is not configured")
	}
	return s.repository.TransferPending(ctx, fact)
}

func (s *Service) Accept(ctx context.Context, auth CommandContext, command DecisionCommand) (CommitResult, error) {
	return s.decide(ctx, auth, command, StateAccepted)
}
func (s *Service) Reject(ctx context.Context, auth CommandContext, command DecisionCommand) (CommitResult, error) {
	return s.decide(ctx, auth, command, StateRejected)
}

func (s *Service) decide(ctx context.Context, auth CommandContext, command DecisionCommand, state State) (CommitResult, error) {
	ctx = aman.WithSession(ctx, auth.SessionID)
	if err := s.validateContext(auth); err != nil {
		return CommitResult{}, err
	}
	request, err := s.repository.Get(ctx, auth.Airport, command.RequestID)
	if err != nil {
		return CommitResult{}, err
	}
	recipient, err := s.owners.TrackingController(ctx, auth.Airport, request.Callsign)
	if err != nil {
		return CommitResult{}, err
	}
	if recipient == "" || recipient != request.RecipientController {
		return CommitResult{}, ErrWrongRecipient
	}
	if !matchesRecipient(recipient, auth.Controller, auth.Role) {
		return CommitResult{}, ErrUnauthorized
	}
	role := auth.Role
	if role == "" {
		role = string(auth.Controller)
	}
	decision := Decision{CommandID: command.CommandID, Airport: auth.Airport, Actor: auth.Actor, Role: role,
		AuthoritativeRecipient: recipient, RequestID: request.ID, RequestKind: request.Kind,
		BeforeState: StatePending, AfterState: state, Reason: command.Reason, ReceivedAt: auth.ReceivedAt}
	return s.repository.Decide(ctx, request.ID, decision, command.ExpectedRevision)
}

func (s *Service) validateContext(auth CommandContext) error {
	if s == nil || s.repository == nil || s.owners == nil {
		return errors.New("coordination request service is not configured")
	}
	if auth.Airport == "" || auth.Airport != strings.TrimSpace(auth.Airport) || auth.Actor == "" || auth.Actor != strings.TrimSpace(auth.Actor) ||
		(auth.Role == "" && auth.Controller == "") || auth.Role != strings.TrimSpace(auth.Role) ||
		string(auth.Controller) != strings.TrimSpace(string(auth.Controller)) || auth.ReceivedAt.IsZero() || auth.ReceivedAt.Location() != time.UTC {
		return errors.New("server-derived airport, actor, controller identity, and UTC receipt time are required")
	}
	return nil
}

// TrackingControllerResolver reads the flight's current authoritative owner.
// An empty controller with no error means that the flight is unassigned.
type TrackingControllerResolver interface {
	TrackingController(context.Context, string, Callsign) (ControllerID, error)
}

type Service struct {
	repository submitRepository
	owners     TrackingControllerResolver
	notify     func(string)
}

func NewService(repository submitRepository, owners TrackingControllerResolver) *Service {
	return &Service{repository: repository, owners: owners}
}

func (s *Service) Submit(ctx context.Context, auth CommandContext, command SubmitCommand) (CommitResult, error) {
	ctx = aman.WithSession(ctx, auth.SessionID)
	if err := s.validateContext(auth); err != nil {
		return CommitResult{}, err
	}
	if !auth.HasFMPAuthority() {
		return CommitResult{}, ErrUnauthorized
	}
	recipient, err := s.owners.TrackingController(ctx, auth.Airport, command.Callsign)
	if err != nil {
		return CommitResult{}, err
	}
	if recipient != "" && string(recipient) != strings.TrimSpace(string(recipient)) {
		return CommitResult{}, errors.New("authoritative tracking controller is invalid")
	}
	request, err := New(command.CommandID, auth.Airport, command.Callsign, recipient,
		auth.Actor, auth.Role, command.Kind, command.Payload, auth.ReceivedAt)
	if err != nil {
		return CommitResult{}, err
	}
	return s.repository.Submit(ctx, request, command.ExpectedRevision)
}
