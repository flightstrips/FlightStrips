package aman

import (
	"context"
	"strings"
	"time"
)

// CommandContext contains authority and timing facts derived by the server.
// None of these values are accepted from a command payload.
type CommandContext struct {
	SessionID  int32
	Airport    string
	Actor      string
	Role       string
	ReceivedAt time.Time
	// FMPAuthority is set by the server when the actor holds FMP authority
	// without an FMP role: a controller who forced FMP while no FMP position
	// is online.
	FMPAuthority bool
	// ControllerSequencing is set by the server when a controller without
	// FMP authority was cleared to change the order of flights on its own
	// STAR families. It never grants FMP-only commands.
	ControllerSequencing bool
}

// CanChangeSequenceOrder reports whether the actor may run sequence-order
// commands: swap, move, insert behind, place at time and manual freeze.
func (c CommandContext) CanChangeSequenceOrder() bool {
	return c.ControllerSequencing || c.HasFMPAuthority()
}

// HasFMPAuthority reports whether the actor may run FMP-only AMAN commands.
func (c CommandContext) HasFMPAuthority() bool {
	return c.FMPAuthority || IsFMPRole(c.Role)
}

// IsFMPRole reports whether a server-derived controller role is an FMP position.
func IsFMPRole(role string) bool {
	return strings.HasSuffix(strings.ToUpper(strings.TrimSpace(role)), "_FMP")
}

type RebuildArrivalSequenceCommand struct{ Metadata CommandMetadata }

func (c RebuildArrivalSequenceCommand) Validate() error { return validateCommandMetadata(c.Metadata) }

type InsertFlightAfterCommand struct {
	Metadata      CommandMetadata
	Callsign      Callsign
	AfterCallsign Callsign
	STARFamily    *string
}

func (c InsertFlightAfterCommand) Validate() error {
	if err := validateFlightCommand(c.Metadata, c.Callsign); err != nil {
		return err
	}
	if !trimmed(string(c.AfterCallsign)) || c.AfterCallsign == c.Callsign {
		return commandInvalid("insertion requires another anchor flight")
	}
	if c.STARFamily != nil && *c.STARFamily != "" && !trimmed(*c.STARFamily) {
		return commandInvalid("STAR family must be normalized")
	}
	return nil
}

type MoveFlightCommand struct {
	Metadata        CommandMetadata
	Callsign        Callsign
	RunwayGroupID   RunwayGroupID
	BeforeCallsign  *Callsign
	AfterCallsign   *Callsign
	AdditionalMoves []FlightMove
}

type FlightMove struct {
	Callsign       Callsign
	BeforeCallsign *Callsign
	AfterCallsign  *Callsign
}

func (c MoveFlightCommand) Moves() []FlightMove {
	first := FlightMove{Callsign: c.Callsign, BeforeCallsign: c.BeforeCallsign, AfterCallsign: c.AfterCallsign}
	return append([]FlightMove{first}, c.AdditionalMoves...)
}

// SwapFlightsCommand exchanges two sequence positions within one selected STAR
// family and runway group. The server resolves both flights from current state.
type SwapFlightsCommand struct {
	Metadata      CommandMetadata
	Callsign      Callsign
	OtherCallsign Callsign
}

type PlaceFlightAtTimeCommand struct {
	Metadata      CommandMetadata
	Callsign      Callsign
	RunwayGroupID RunwayGroupID
	SlotTime      time.Time
	AllowGap      bool
}

type LockFlightCommand struct {
	Metadata CommandMetadata
	Callsign Callsign
}

type UnlockFlightCommand struct {
	Metadata CommandMetadata
	Callsign Callsign
}

type ExpediteFlightCommand struct {
	Metadata CommandMetadata
	Callsign Callsign
}

type DesequenceFlightCommand struct {
	Metadata CommandMetadata
	Callsign Callsign
}

type ResumeFlightCommand struct {
	Metadata CommandMetadata
	Callsign Callsign
}

type RemoveFlightCommand struct {
	Metadata CommandMetadata
	Callsign Callsign
}

type SetHoldingEATWritebackCommand struct {
	Metadata CommandMetadata
	Enabled  bool
}

func (c SetHoldingEATWritebackCommand) Validate() error { return validateCommandMetadata(c.Metadata) }

type SetRateCommand struct {
	Metadata        CommandMetadata
	RunwayGroupID   RunwayGroupID
	ArrivalsPerHour uint32
	EffectiveAt     time.Time
}

type SelectRunwayGroupCommand struct {
	Metadata      CommandMetadata
	RunwayGroupID RunwayGroupID
	EffectiveAt   time.Time
}

// SetActiveRunwayGroupsCommand replaces the complete active landing-runway
// set. Authority, airport identity, and receipt time belong to CommandContext.
type SetActiveRunwayGroupsCommand struct {
	Metadata       CommandMetadata
	RunwayGroupIDs []RunwayGroupID
}

// CreateRunwayGapCommand carries only operator-selected GAP facts. Airport,
// creator, role, and acceptance time come exclusively from CommandContext.
type CreateRunwayGapCommand struct {
	Metadata      CommandMetadata
	RunwayGroupID RunwayGroupID
	Interval      RunwayGapIntervalInput
	Label         string
}

type RemoveRunwayGapCommand struct {
	Metadata      CommandMetadata
	RunwayGroupID RunwayGroupID
	GapID         RunwayGapID
}

// CreateRunwayClosureCommand carries only operator-selected closure facts.
// Authority, airport identity, creator, and acceptance time are server-owned.
type CreateRunwayClosureCommand struct {
	Metadata CommandMetadata
	Interval RunwayClosureIntervalInput
	Reason   string
}

type RemoveRunwayClosureCommand struct {
	Metadata      CommandMetadata
	RunwayGroupID RunwayGroupID
	ClosureID     RunwayClosureID
	Reason        string
}

// CreateCapacityReservationCommand reserves the first runway opportunity
// strictly after AfterCallsign. The accepted interval is server-normalized.
type CreateCapacityReservationCommand struct {
	Metadata      CommandMetadata
	RunwayGroupID RunwayGroupID
	AfterCallsign Callsign
	Label         string
	Reason        string
}

type RemoveCapacityReservationCommand struct {
	Metadata      CommandMetadata
	RunwayGroupID RunwayGroupID
	ReservationID RunwayCapacityReservationID
	Reason        string
}

type AcceptTETACommand struct {
	Metadata CommandMetadata
	Callsign Callsign
}

type KeepFPLETACommand struct {
	Metadata CommandMetadata
	Callsign Callsign
}

type SetManualETACommand struct {
	Metadata  CommandMetadata
	Callsign  Callsign
	ManualETA time.Time
}

type ResetTETAOverrideCommand struct {
	Metadata CommandMetadata
	Callsign Callsign
}

// SetManualFeederETACommand and ResetManualFeederETACommand are domain
// commands used by the authenticated AMAN transport.
type SetManualFeederETACommand struct {
	Metadata  CommandMetadata
	Callsign  Callsign
	FeederETA time.Time
}

type ResetManualFeederETACommand struct {
	Metadata CommandMetadata
	Callsign Callsign
}

// RecomputeFlightCommand deliberately carries no prediction fields. The
// operational owner rebuilds the physical prediction from its persisted,
// authoritative observation at the revision named by Metadata.
type RecomputeFlightCommand struct {
	Metadata CommandMetadata
	Callsign Callsign
}

// ChangeRunwayCommand assigns one flight to an explicitly requested active
// runway group. Authority and timing remain server-owned CommandContext facts.
type ChangeRunwayCommand struct {
	Metadata      CommandMetadata
	Callsign      Callsign
	RunwayGroupID RunwayGroupID
}

type ReportGoAroundCommand struct {
	Metadata   CommandMetadata
	Callsign   Callsign
	DetectedAt time.Time
}

type ConfirmGoAroundCommand struct {
	Metadata  CommandMetadata
	Callsign  Callsign
	EpisodeID string
}

type RejectGoAroundCommand struct {
	Metadata  CommandMetadata
	Callsign  Callsign
	EpisodeID string
}

// CommandExecution is the transport-safe result of coordinator execution.
// Outcome remains opaque because its schema belongs to the command owner.
type CommandExecution struct {
	CurrentRevision SequenceRevision
	Outcome         CommandOutcome
	Changed         bool
	Duplicate       bool
}

// CommandService is deliberately typed per operation. It prevents a transport
// from constructing a kind plus unrelated nullable fields while preserving the
// coordinator as the sole revision and idempotency owner.
type CommandService interface {
	Component
	CurrentRevision(context.Context, string) (SequenceRevision, error)
	RebuildArrivalSequence(context.Context, CommandContext, RebuildArrivalSequenceCommand) (CommandExecution, error)
	InsertFlightAfter(context.Context, CommandContext, InsertFlightAfterCommand) (CommandExecution, error)
	MoveFlight(context.Context, CommandContext, MoveFlightCommand) (CommandExecution, error)
	SwapFlights(context.Context, CommandContext, SwapFlightsCommand) (CommandExecution, error)
	PlaceFlightAtTime(context.Context, CommandContext, PlaceFlightAtTimeCommand) (CommandExecution, error)
	LockFlight(context.Context, CommandContext, LockFlightCommand) (CommandExecution, error)
	UnlockFlight(context.Context, CommandContext, UnlockFlightCommand) (CommandExecution, error)
	ExpediteFlight(context.Context, CommandContext, ExpediteFlightCommand) (CommandExecution, error)
	DesequenceFlight(context.Context, CommandContext, DesequenceFlightCommand) (CommandExecution, error)
	ResumeFlight(context.Context, CommandContext, ResumeFlightCommand) (CommandExecution, error)
	RemoveFlight(context.Context, CommandContext, RemoveFlightCommand) (CommandExecution, error)
	SetHoldingEATWriteback(context.Context, CommandContext, SetHoldingEATWritebackCommand) (CommandExecution, error)
	SetWakeSpacing(context.Context, CommandContext, SetWakeSpacingCommand) (CommandExecution, error)
	SetRate(context.Context, CommandContext, SetRateCommand) (CommandExecution, error)
	SelectRunwayGroup(context.Context, CommandContext, SelectRunwayGroupCommand) (CommandExecution, error)
	SetActiveRunwayGroups(context.Context, CommandContext, SetActiveRunwayGroupsCommand) (CommandExecution, error)
	CreateRunwayGap(context.Context, CommandContext, CreateRunwayGapCommand) (CommandExecution, error)
	RemoveRunwayGap(context.Context, CommandContext, RemoveRunwayGapCommand) (CommandExecution, error)
	CreateRunwayClosure(context.Context, CommandContext, CreateRunwayClosureCommand) (CommandExecution, error)
	RemoveRunwayClosure(context.Context, CommandContext, RemoveRunwayClosureCommand) (CommandExecution, error)
	CreateCapacityReservation(context.Context, CommandContext, CreateCapacityReservationCommand) (CommandExecution, error)
	RemoveCapacityReservation(context.Context, CommandContext, RemoveCapacityReservationCommand) (CommandExecution, error)
	AcceptTETA(context.Context, CommandContext, AcceptTETACommand) (CommandExecution, error)
	KeepFPLETA(context.Context, CommandContext, KeepFPLETACommand) (CommandExecution, error)
	SetManualETA(context.Context, CommandContext, SetManualETACommand) (CommandExecution, error)
	ResetTETAOverride(context.Context, CommandContext, ResetTETAOverrideCommand) (CommandExecution, error)
	SetManualFeederETA(context.Context, CommandContext, SetManualFeederETACommand) (CommandExecution, error)
	ResetManualFeederETA(context.Context, CommandContext, ResetManualFeederETACommand) (CommandExecution, error)
	RecomputeFlight(context.Context, CommandContext, RecomputeFlightCommand) (CommandExecution, error)
	ChangeRunway(context.Context, CommandContext, ChangeRunwayCommand) (CommandExecution, error)
	ReportGoAround(context.Context, CommandContext, ReportGoAroundCommand) (CommandExecution, error)
	ConfirmGoAround(context.Context, CommandContext, ConfirmGoAroundCommand) (CommandExecution, error)
	RejectGoAround(context.Context, CommandContext, RejectGoAroundCommand) (CommandExecution, error)
}

func (c CommandContext) Validate() error {
	if !trimmed(c.Airport) || !trimmed(c.Actor) || !trimmed(c.Role) {
		return commandInvalid("server-derived airport, actor, and role are required")
	}
	if c.ReceivedAt.IsZero() || c.ReceivedAt.Location() != time.UTC {
		return commandInvalid("server receipt time must be UTC")
	}
	return nil
}

func (c MoveFlightCommand) Validate() error {
	if err := validateCommandMetadata(c.Metadata); err != nil {
		return err
	}
	if !trimmed(string(c.Callsign)) || !trimmed(string(c.RunwayGroupID)) {
		return commandInvalid("move flight and runway group are required")
	}
	for _, move := range c.Moves() {
		if err := move.validate(); err != nil {
			return err
		}
	}
	return nil
}

func (c FlightMove) validate() error {
	if !trimmed(string(c.Callsign)) || (c.BeforeCallsign == nil) == (c.AfterCallsign == nil) {
		return commandInvalid("move requires exactly one before or after anchor")
	}
	anchor := c.BeforeCallsign
	if anchor == nil {
		anchor = c.AfterCallsign
	}
	if !trimmed(string(*anchor)) || *anchor == c.Callsign {
		return commandInvalid("move anchor must identify another flight")
	}
	return nil
}

func (c SwapFlightsCommand) Validate() error {
	if err := validateFlightCommand(c.Metadata, c.Callsign); err != nil {
		return err
	}
	if !trimmed(string(c.OtherCallsign)) || c.OtherCallsign == c.Callsign {
		return commandInvalid("swap requires two different flights")
	}
	return nil
}

func (c PlaceFlightAtTimeCommand) Validate(receivedAt time.Time) error {
	if err := validateFlightCommand(c.Metadata, c.Callsign); err != nil {
		return err
	}
	if !trimmed(string(c.RunwayGroupID)) || !utc(c.SlotTime) || !c.SlotTime.After(receivedAt) {
		return commandInvalid("manual placement requires a runway group and future UTC slot time")
	}
	return nil
}

func (c LockFlightCommand) Validate() error   { return validateFlightCommand(c.Metadata, c.Callsign) }
func (c UnlockFlightCommand) Validate() error { return validateFlightCommand(c.Metadata, c.Callsign) }
func (c ExpediteFlightCommand) Validate() error {
	return validateFlightCommand(c.Metadata, c.Callsign)
}
func (c DesequenceFlightCommand) Validate() error {
	return validateFlightCommand(c.Metadata, c.Callsign)
}
func (c ResumeFlightCommand) Validate() error { return validateFlightCommand(c.Metadata, c.Callsign) }
func (c RemoveFlightCommand) Validate() error { return validateFlightCommand(c.Metadata, c.Callsign) }
func (c AcceptTETACommand) Validate() error   { return validateFlightCommand(c.Metadata, c.Callsign) }
func (c KeepFPLETACommand) Validate() error   { return validateFlightCommand(c.Metadata, c.Callsign) }
func (c ResetTETAOverrideCommand) Validate() error {
	return validateFlightCommand(c.Metadata, c.Callsign)
}

func (c SetManualFeederETACommand) Validate() error {
	if err := validateFlightCommand(c.Metadata, c.Callsign); err != nil {
		return err
	}
	if !utc(c.FeederETA) {
		return commandInvalid("manual feeder ETA must be a UTC value")
	}
	return nil
}

func (c ResetManualFeederETACommand) Validate() error {
	return validateFlightCommand(c.Metadata, c.Callsign)
}

func (c RecomputeFlightCommand) Validate() error {
	return validateFlightCommand(c.Metadata, c.Callsign)
}

func (c ChangeRunwayCommand) Validate() error {
	if err := validateFlightCommand(c.Metadata, c.Callsign); err != nil {
		return err
	}
	if !trimmed(string(c.RunwayGroupID)) {
		return commandInvalid("change runway requires a runway group")
	}
	return nil
}

func (c SetRateCommand) Validate() error {
	if err := validateCommandMetadata(c.Metadata); err != nil {
		return err
	}
	if !trimmed(string(c.RunwayGroupID)) || c.ArrivalsPerHour == 0 || !utc(c.EffectiveAt) {
		return commandInvalid("rate requires a runway group, positive rate, and UTC effective time")
	}
	return nil
}

func (c SelectRunwayGroupCommand) Validate() error {
	if err := validateCommandMetadata(c.Metadata); err != nil {
		return err
	}
	if !trimmed(string(c.RunwayGroupID)) || !utc(c.EffectiveAt) {
		return commandInvalid("runway selection requires a runway group and UTC effective time")
	}
	return nil
}

func (c SetActiveRunwayGroupsCommand) Validate() error {
	if err := validateCommandMetadata(c.Metadata); err != nil {
		return err
	}
	if len(c.RunwayGroupIDs) == 0 {
		return commandInvalid("active runway group set cannot be empty")
	}
	seen := make(map[RunwayGroupID]struct{}, len(c.RunwayGroupIDs))
	for _, id := range c.RunwayGroupIDs {
		if !trimmed(string(id)) {
			return commandInvalid("active runway group ID is required")
		}
		if _, exists := seen[id]; exists {
			return commandInvalid("active runway group IDs must be unique")
		}
		seen[id] = struct{}{}
	}
	return nil
}

func (c CreateRunwayGapCommand) Validate() error {
	if err := validateCommandMetadata(c.Metadata); err != nil {
		return err
	}
	if !trimmed(string(c.RunwayGroupID)) || !trimmed(c.Label) {
		return commandInvalid("runway GAP requires a runway group and canonical label")
	}
	return nil
}

func (c RemoveRunwayGapCommand) Validate() error {
	if err := validateCommandMetadata(c.Metadata); err != nil {
		return err
	}
	if !trimmed(string(c.RunwayGroupID)) || !trimmed(string(c.GapID)) {
		return commandInvalid("runway GAP removal requires a runway group and GAP ID")
	}
	return nil
}

func (c CreateRunwayClosureCommand) Validate() error {
	if err := validateCommandMetadata(c.Metadata); err != nil {
		return err
	}
	if !trimmed(string(c.Interval.RunwayGroupID)) || !trimmed(c.Reason) {
		return commandInvalid("runway closure requires a runway group and canonical reason")
	}
	return nil
}

func (c RemoveRunwayClosureCommand) Validate() error {
	if err := validateCommandMetadata(c.Metadata); err != nil {
		return err
	}
	if !trimmed(string(c.RunwayGroupID)) || !trimmed(string(c.ClosureID)) || !trimmed(c.Reason) {
		return commandInvalid("runway closure removal requires a runway group, closure ID, and canonical reason")
	}
	return nil
}

func (c CreateCapacityReservationCommand) Validate() error {
	if err := validateCommandMetadata(c.Metadata); err != nil {
		return err
	}
	if !trimmed(string(c.RunwayGroupID)) || !trimmed(string(c.AfterCallsign)) || (c.Label != "" && !trimmed(c.Label)) || !trimmed(c.Reason) {
		return commandInvalid("capacity reservation requires a runway group, anchor flight, canonical optional label, and reason")
	}
	return nil
}

func (c RemoveCapacityReservationCommand) Validate() error {
	if err := validateCommandMetadata(c.Metadata); err != nil {
		return err
	}
	if !trimmed(string(c.RunwayGroupID)) || !trimmed(string(c.ReservationID)) || !trimmed(c.Reason) {
		return commandInvalid("capacity reservation removal requires a runway group, reservation ID, and reason")
	}
	return nil
}

func (c SetManualETACommand) Validate(receivedAt time.Time) error {
	if err := validateFlightCommand(c.Metadata, c.Callsign); err != nil {
		return err
	}
	if !utc(c.ManualETA) || !c.ManualETA.After(receivedAt) {
		return commandInvalid("manual ETA must be a future UTC value")
	}
	return nil
}

func (c ReportGoAroundCommand) Validate(receivedAt time.Time) error {
	if err := validateFlightCommand(c.Metadata, c.Callsign); err != nil {
		return err
	}
	if !utc(c.DetectedAt) || c.DetectedAt.After(receivedAt) {
		return commandInvalid("go-around detected time must be UTC and not in the future")
	}
	return nil
}

func (c ConfirmGoAroundCommand) Validate() error {
	return validateGoAroundDecision(c.Metadata, c.Callsign, c.EpisodeID)
}
func (c RejectGoAroundCommand) Validate() error {
	return validateGoAroundDecision(c.Metadata, c.Callsign, c.EpisodeID)
}

func validateGoAroundDecision(metadata CommandMetadata, callsign Callsign, episodeID string) error {
	if err := validateFlightCommand(metadata, callsign); err != nil {
		return err
	}
	if !trimmed(episodeID) {
		return commandInvalid("go-around episode ID is required")
	}
	return nil
}

func validateFlightCommand(metadata CommandMetadata, callsign Callsign) error {
	if err := validateCommandMetadata(metadata); err != nil {
		return err
	}
	if !trimmed(string(callsign)) {
		return commandInvalid("callsign is required")
	}
	return nil
}

func validateCommandMetadata(metadata CommandMetadata) error {
	if !trimmed(metadata.CommandID) {
		return commandInvalid("command ID is required")
	}
	return nil
}

func commandInvalid(message string) error {
	return &DomainError{Class: ErrorInvalidArgument, Message: "AMAN command: " + message}
}

func trimmed(value string) bool { return value != "" && value == strings.TrimSpace(value) }
func utc(value time.Time) bool  { return !value.IsZero() && value.Location() == time.UTC }
