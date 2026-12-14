package frontend

import (
	"FlightStrips/pkg/events"
	pkgModels "FlightStrips/pkg/models"
	"encoding/json"
	"time"
)

type EventType string

const HeartbeatEventPayload string = "heartbeat"

const (
	GoAround                   EventType = "go_around"
	AirportConfigurationChange EventType = "airport_configuration_change"
	RunWayConfiguration        EventType = "run_way_configuration"
	AtisUpdate                 EventType = "atis_update"

	Token EventType = "token"
	ActionReconciliation EventType = "action_reconciliation"

	AircraftSelectionType EventType = "aircraft_selection"
	Initial            EventType = "initial"
	MasterInfo         EventType = "master_info"
	StripUpdate        EventType = "strip_update"
	ControllerOnline   EventType = "controller_online"
	ControllerUpdate   EventType = "controller_update"
	ControllerOffline  EventType = "controller_offline"
	AssignedSquawk     EventType = "assigned_squawk"
	Squawk             EventType = "squawk"
	RequestedAltitude  EventType = "requested_altitude"
	ClearedAltitude    EventType = "cleared_altitude"
	Bay                EventType = "bay"
	BulkBay            EventType = "bulk_bay"
	Disconnect         EventType = "disconnect"
	AircraftDisconnect EventType = "aircraft_disconnect"
	Stand              EventType = "stand"
	Hold               EventType = "hold"
	SetHeading         EventType = "heading"
	CommunicationType  EventType = "communication_type"

	CoordinationTransferRequestType    EventType = "coordination_transfer_request"
	CoordinationAssumeRequestType      EventType = "coordination_assume_request"
	CoordinationRejectRequestType      EventType = "coordination_reject_request"
	CoordinationFreeRequestType        EventType = "coordination_free_request"
	CoordinationCancelTransferRequest  EventType = "coordination_cancel_transfer_request"
	CoordinationForceAssumeRequestType EventType = "coordination_force_assume_request"
	CoordinationTagRequestType         EventType = "coordination_tag_request"
	CoordinationAcceptTagRequestType   EventType = "coordination_accept_tag_request"

	Move                                EventType = "move"
	GenerateSquawk                      EventType = "generate_squawk"
	UpdateStripData                     EventType = "update_strip_data"
	AcknowledgeUnexpectedChange         EventType = "acknowledge_unexpected_change"
	CoordinationAssumeBroadcastType     EventType = "coordination_assume_broadcast"
	CoordinationRejectBroadcastType     EventType = "coordination_reject_broadcast"
	CoordinationTransferBroadcastType   EventType = "coordination_transfer_broadcast"
	CoordinationFreeBroadcastType       EventType = "coordination_free_broadcast"
	CoordinationTagRequestBroadcastType EventType = "coordination_tag_request_broadcast"
	CoordinationForceAssumeResultType   EventType = "coordination_force_assume_result"

	OwnersUpdate         EventType = "owners_update"
	NextControllerSelect EventType = "next_controller_select"

	UpdateOrder EventType = "update_order"

	LayoutUpdate = "layout_update"

	Broadcast              EventType = "broadcast"
	SendMessage            EventType = "send_message"
	AcknowledgeMessage     EventType = "acknowledge_message"
	SendPrivateMessage     EventType = "send_private_message"
	SubmitPrivateMessage   EventType = "submit_private_message"
	PrivateMessageResult   EventType = "private_message_result"
	SendFrequencyMessage   EventType = "send_frequency_message"
	FrequencyMessageResult EventType = "frequency_message_result"
	MessageReceived        EventType = "message_received"

	CdmWait                EventType = "cdm_wait"
	CdmData                EventType = "cdm_data"
	CdmDataBatch           EventType = "cdm_data_batch"
	CdmReady               EventType = "cdm_ready"
	CdmDeicePlatformUpdate EventType = "cdm_deice_platform_update"
	CdmOffBlock            EventType = "cdm_off_block"

	ReleasePoint EventType = "release_point"

	StartReq EventType = "start_req"

	Marked EventType = "marked"

	RunwayClearance      EventType = "runway_clearance"
	RunwayConfirmation   EventType = "runway_confirmation"
	ResetRunwayClearance EventType = "reset_runway_clearance"

	PdcManualStateChange EventType = "pdc_manual_state_change"
	PdcStateChange       EventType = "pdc_state_change"
	IssuePdcClearance    EventType = "issue_pdc_clearance"
	RevertToVoice        EventType = "revert_to_voice"

	// Tactical strip events (broadcast to frontend)
	TacticalStripCreated EventType = "tactical_strip_created"
	TacticalStripDeleted EventType = "tactical_strip_deleted"
	TacticalStripUpdated EventType = "tactical_strip_updated"
	TacticalStripMoved   EventType = "tactical_strip_moved"

	MissedApproachRequestType EventType = "missed_approach"

	UpdateRunwayStatus EventType = "update_runway_status"

	// Sent to the originating client when a frontend action is rejected by the backend
	ActionRejected EventType = "action_rejected"

	// AvailableSids is broadcast to all frontend clients when the master EuroScope client
	// sends a sync event containing SIDs, and on new frontend connects.
	AvailableSids EventType = "available_sids"

	// AcknowledgeValidationStatus is sent by the frontend to acknowledge an active validation.
	AcknowledgeValidationStatus EventType = "acknowledge_validation_status"
	ClxOverrideValidation       EventType = "clx_override_validation"
	ClxUpdateTobt               EventType = "clx_update_tobt"

	// Stand Status events (broadcast to frontend)
	StandStatusSnapshot    EventType = "stand_status_snapshot"
	StandAssignmentUpdate  EventType = "stand_assignment_update"
	StandAssignmentRemoved EventType = "stand_assignment_removed"
	StandBlockUpdate       EventType = "stand_block_update"

	// Stand action types (sent from frontend to backend)
	ActionStandOccupy            EventType = "stand_block_create"
	ActionStandVacate            EventType = "stand_block_remove"
	ActionStandAutomaticRequest  EventType = "stand_assignment_auto_request"
	ActionStandManualRequest     EventType = "stand_assignment_manual_request"
	ActionStandConfirmedOverride EventType = "stand_assignment_confirmed_override"
	ActionStandAcknowledge       EventType = "stand_assignment_acknowledge"
)

type OutgoingMessage interface {
	events.OutgoingMessage
	GetType() EventType
}

type RunwayConfiguration struct {
	Departure         []string          `json:"departure"`
	Arrival           []string          `json:"arrival"`
	RunwayStatus      map[string]string `json:"runway_status,omitempty"`
	DepartureMismatch bool              `json:"departure_mismatch,omitempty"`
	ArrivalMismatch   bool              `json:"arrival_mismatch,omitempty"`
}

type Strip struct {
	ID                        int32                 `json:"id"`
	BoardState                     *pkgModels.StripBoardState `json:"board_state,omitempty"`
	Callsign                  string                `json:"callsign"`
	Origin                    string                `json:"origin"`
	Destination               string                `json:"destination"`
	Alternate                 string                `json:"alternate"`
	Route                     string                `json:"route"`
	Remarks                   string                `json:"remarks"`
	Runway                    string                `json:"runway"`
	Squawk                    string                `json:"squawk"`
	AssignedSquawk            string                `json:"assigned_squawk"`
	Sid                       string                `json:"sid"`
	Star                      string                `json:"star"`
	ClearedAltitude           int32                 `json:"cleared_altitude"`
	Hold                      string                `json:"hold"`
	HoldType                  string                `json:"hold_type"`
	HoldEat                   string                `json:"hold_eat"`
	RequestedAltitude         int32                 `json:"requested_altitude"`
	Heading                   int32                 `json:"heading"`
	PositionAltitude          int32                 `json:"position_altitude"`
	AircraftType              string                `json:"aircraft_type"`
	AircraftCategory          string                `json:"aircraft_category"`
	SpokenCallsign            string                `json:"spoken_callsign,omitempty"`
	Stand                     string                `json:"stand"`
	Capabilities              string                `json:"capabilities"`
	CommunicationType         string                `json:"communication_type"`
	Eobt                      string                `json:"eobt"`
	FlightPlanEET             string                `json:"flight_plan_eet"`
	Eldt                      string                `json:"eldt"`
	Bay                       string                `json:"bay"`
	ReleasePoint              string                `json:"release_point"`
	Version                   int32                 `json:"version"`
	Sequence                  int32                 `json:"sequence"`
	NextControllers           []string              `json:"next_controllers"`
	PreviousControllers       []string              `json:"previous_controllers"`
	RouteSectors              []string              `json:"route_sectors"`
	NextDisplay               *NextDisplay          `json:"next_display,omitempty"`
	Owner                     string                `json:"owner"`
	Tobt                      string                `json:"tobt"`
	TobtSetBy                 string                `json:"tobt_set_by"`
	Tsat                      string                `json:"tsat"`
	Ttot                      string                `json:"ttot,omitempty"`
	Ctot                      string                `json:"ctot"`
	TaxiMinutes               int                   `json:"taxi_minutes,omitempty"`
	TaxiRunway                string                `json:"taxi_runway,omitempty"`
	Aobt                      string                `json:"aobt,omitempty"`
	StartupGiven              bool                  `json:"startup_given"`
	Asat                      string                `json:"asat,omitempty"`
	Asrt                      string                `json:"asrt,omitempty"`
	Tsac                      string                `json:"tsac,omitempty"`
	Status                    string                `json:"status,omitempty"`
	DeicePlatform             string                `json:"deice_platform"`
	DeicePlatformAcknowledged bool                  `json:"deice_platform_acknowledged"`
	MostPenalizingAirspace    string                `json:"most_penalizing_airspace,omitempty"`
	EcfmpID                   string                `json:"ecfmp_id,omitempty"`
	CtotSource                string                `json:"ctot_source,omitempty"`
	Phase                     string                `json:"phase,omitempty"`
	EcfmpRestrictions         []EcfmpRestrictionDTO `json:"ecfmp_restrictions,omitempty"`
	PdcState                  string                `json:"pdc_state"`
	PdcRequestRemarks         string                `json:"pdc_request_remarks,omitempty"`
	StartReq                  bool                  `json:"start_req"`
	Marked                    bool                  `json:"marked"`
	Registration              string                `json:"registration"`
	TrackingController        string                `json:"tracking_controller"`
	RunwayCleared             bool                  `json:"runway_cleared"`
	RunwayConfirmed           bool                  `json:"runway_confirmed"`
	Aldt                      string                `json:"aldt"`
	UnexpectedChangeFields    []string              `json:"unexpected_change_fields"`
	ControllerModifiedFields  []string              `json:"controller_modified_fields"`
	IsManual                  bool                  `json:"is_manual"`
	PersonsOnBoard            int32                 `json:"persons_on_board"`
	FplType                   string                `json:"fpl_type"`
	Language                  string                `json:"language"`
	HasFP                     bool                  `json:"has_fp"`
	FlightRules               string                `json:"flight_rules"`
	ValidationStatus          *ValidationStatus     `json:"validation_status,omitempty"`
	ClxValidation             *ClxValidation        `json:"clx_validation,omitempty"`
	StandAssignment           *StandAssignmentEntry `json:"stand_assignment,omitempty"`
}

type NextDisplay struct {
	Label     string `json:"label"`
	Frequency string `json:"frequency"`
}

// ClxValidation contains non-blocking field-level CLX dialogue validation faults.
type ClxValidation struct {
	Faults []ClxValidationFault `json:"faults"`
}

type ClxValidationFault struct {
	Code        string   `json:"code"`
	Message     string   `json:"message"`
	NitosRemark string   `json:"nitos_remark"`
	Fields      []string `json:"fields"`
	OverrideKey string   `json:"override_key,omitempty"`
}

// ValidationStatus is the frontend DTO for a strip's active validation issue.
type ValidationStatus struct {
	IssueType      string            `json:"issue_type"`
	Message        string            `json:"message"`
	OwningPosition string            `json:"owning_position"`
	Active         bool              `json:"active"`
	ActivationKey  string            `json:"activation_key"`
	CustomAction   *ValidationAction `json:"custom_action,omitempty"`
}

// ValidationAction describes an optional corrective action button in the validation dialog.
type ValidationAction struct {
	Label      string          `json:"label"`
	ActionKind string          `json:"action_kind"`
	Payload    json.RawMessage `json:"payload,omitempty"`
}

// AcknowledgeValidationStatusAction is sent by the frontend to acknowledge a validation.
type AcknowledgeValidationStatusAction struct {
	Callsign      string `json:"callsign"`
	ActivationKey string `json:"activation_key"`
}

type ClxOverrideValidationAction struct {
	Callsign    string `json:"callsign"`
	OverrideKey string `json:"override_key"`
}

type ClxUpdateTobtAction struct {
	Callsign string `json:"callsign"`
	// Tobt is an optional manually entered HHMM time; when empty the TOBT is set from the current time.
	Tobt string `json:"tobt,omitempty"`
}

type Controller struct {
	Callsign     string   `json:"callsign"`
	Position     string   `json:"position"`
	Identifier   string   `json:"identifier"`
	Section      string   `json:"section"`
	OwnedSectors []string `json:"owned_sectors"`
	Observer     bool     `json:"observer,omitempty"`
}

type SyncCoordination struct {
	Callsign     string `json:"callsign"`
	From         string `json:"from"`
	To           string `json:"to"`
	IsTagRequest bool   `json:"is_tag_request"`
}

// AircraftSelection is transient own-instance presentation state.
type AircraftSelection struct {
	Callsign *string `json:"callsign"`
	Revision uint64  `json:"revision"`
}
type AircraftSelectionEvent struct{ AircraftSelection }

func (e AircraftSelectionEvent) GetType() EventType       { return AircraftSelectionType }
func (e AircraftSelectionEvent) Marshal() ([]byte, error) { return marshall(e) }

type InitialEvent struct {
	AircraftSelection      *AircraftSelection         `json:"aircraft_selection,omitempty"`
	OwnPluginReady         bool                       `json:"own_plugin_ready"`
	Observer               bool                       `json:"observer"`
	Definition             *BoardDefinition           `json:"definition,omitempty"`
	TextPilot              *pkgModels.TextPilotInputs `json:"text_pilot,omitempty"`
	MasterCallsign         string                     `json:"master_callsign"`
	InboundDepartures      *InboundDeparturesEvent    `json:"inbound_departures,omitempty"`
	SessionID              int32                      `json:"session_id,omitempty"`
	Contsollers            []Controller               `json:"controllers"`
	Strips                 []Strip                    `json:"strips"`
	TacticalStrips         []TacticalStripPayload     `json:"tactical_strips"`
	Me                     Controller                 `json:"me"`
	Layout                 string                     `json:"layout"`
	ResetLayout            string                     `json:"reset_layout"`
	Airport                string                     `json:"airport"`
	Callsign               string                     `json:"callsign"`
	RunwaySetup            RunwayConfiguration        `json:"runway_setup"`
	Coordinations          []SyncCoordination         `json:"coordinations"`
	Messages               []MessageReceivedEvent     `json:"messages"`
	AvailableSids          pkgModels.AvailableSids    `json:"available_sids"`
	InitialCFLByRunway     map[string]int32           `json:"initial_cfl_by_runway"`
	TransitionAltitude     int32                      `json:"transition_altitude"`
	ReadOnly               bool                       `json:"read_only"`
	PositionAvailable      bool                       `json:"position_available"`
	LocalIP                string                     `json:"local_ip,omitempty"`
	StandAssignmentEnabled bool                       `json:"stand_assignment_enabled"`
	StandAssignments       []StandAssignmentEntry     `json:"stand_assignments"`
	StandBlocks            []StandBlockEntry          `json:"stand_blocks"`
	StandArrivalRestrictions []StandArrivalRestrictionEntry `json:"stand_arrival_restrictions,omitempty"`
	Capabilities           FrontendCapabilities       `json:"capabilities"`
}

type MasterInfoEvent struct {
	MasterCallsign string `json:"master_callsign"`
}

func (e MasterInfoEvent) GetType() EventType       { return MasterInfo }
func (e MasterInfoEvent) Marshal() ([]byte, error) { return marshall(e) }

// FrontendCapabilities contains server-derived permissions for the authenticated
// frontend session. These are presentation hints only; command handlers must
// continue to enforce the same policy independently.
type FrontendCapabilities struct {
	AMANFMP bool `json:"aman_fmp"`
}

func (i InitialEvent) Marshal() ([]byte, error) {
	return marshall(i)
}

func (i InitialEvent) GetType() EventType {
	return Initial
}

type StripUpdateEvent struct {
	Strip
}

func (s StripUpdateEvent) Marshal() ([]byte, error) {
	return marshall(s)
}

func (s StripUpdateEvent) GetType() EventType {
	return StripUpdate
}

func marshall[T OutgoingMessage](message T) (result []byte, err error) {
	// This is really hacky
	original, err := json.Marshal(message)
	if err != nil {
		return
	}

	var properties map[string]interface{}
	err = json.Unmarshal(original, &properties)
	if err != nil {
		return
	}

	properties["type"] = message.GetType()
	return json.Marshal(properties)
}

type ControllerOnlineEvent struct {
	Controller
}

func (c ControllerOnlineEvent) Marshal() ([]byte, error) {
	return marshall(c)
}

func (c ControllerOnlineEvent) GetType() EventType {
	return ControllerOnline
}

type ControllerUpdateEvent struct {
	Controller
}

func (c ControllerUpdateEvent) Marshal() ([]byte, error) {
	return marshall(c)
}

func (c ControllerUpdateEvent) GetType() EventType {
	return ControllerUpdate
}

type ControllerOfflineEvent struct {
	Controller
}

func (c ControllerOfflineEvent) Marshal() ([]byte, error) {
	return marshall(c)
}

func (c ControllerOfflineEvent) GetType() EventType {
	return ControllerOffline
}

type AssignedSquawkEvent struct {
	Callsign string `json:"callsign"`
	Squawk   string `json:"squawk"`
}

func (a AssignedSquawkEvent) Marshal() ([]byte, error) {
	return marshall(a)
}

func (a AssignedSquawkEvent) GetType() EventType {
	return AssignedSquawk
}

type SquawkEvent struct {
	Callsign string `json:"callsign"`
	Squawk   string `json:"squawk"`
}

func (s SquawkEvent) Marshal() ([]byte, error) {
	return marshall(s)
}

func (s SquawkEvent) GetType() EventType {
	return Squawk
}

type RequestedAltitudeEvent struct {
	Callsign string `json:"callsign"`
	Altitude int32  `json:"altitude"`
}

func (r RequestedAltitudeEvent) Marshal() ([]byte, error) {
	return marshall(r)
}

func (r RequestedAltitudeEvent) GetType() EventType {
	return RequestedAltitude
}

// An empty Hold means the clearance was cancelled.
type HoldEvent struct {
	Callsign string `json:"callsign"`
	Hold     string `json:"hold"`
	HoldType string `json:"hold_type"`
	HoldEat  string `json:"hold_eat"`
}

func (r HoldEvent) Marshal() ([]byte, error) {
	return marshall(r)
}

func (r HoldEvent) GetType() EventType {
	return Hold
}

type ClearedAltitudeEvent struct {
	Callsign string `json:"callsign"`
	Altitude int32  `json:"altitude"`
}

func (r ClearedAltitudeEvent) Marshal() ([]byte, error) {
	return marshall(r)
}

func (r ClearedAltitudeEvent) GetType() EventType {
	return ClearedAltitude
}

type BayEvent struct {
	Callsign string `json:"callsign"`
	Bay      string `json:"bay"`
	Sequence int32  `json:"sequence"`
}

func (b BayEvent) Marshal() ([]byte, error) {
	return marshall(b)
}

func (b BayEvent) GetType() EventType {
	return Bay
}

// BulkBayEntry holds the sequence update for a single flight strip in a BulkBayEvent.
type BulkBayEntry struct {
	Callsign string `json:"callsign"`
	Sequence int32  `json:"sequence"`
}

// BulkBayEvent broadcasts a batch of sequence updates for strips in a single bay atomically,
// preventing temporary ordering inconsistencies on the frontend when many strips are recalculated.
type BulkBayEvent struct {
	Bay    string         `json:"bay"`
	Strips []BulkBayEntry `json:"strips"`
}

func (b BulkBayEvent) Marshal() ([]byte, error) {
	return marshall(b)
}

func (b BulkBayEvent) GetType() EventType {
	return BulkBay
}

type DisconnectEvent struct {
	ReadOnly bool `json:"read_only,omitempty"`
}

func (d DisconnectEvent) Marshal() ([]byte, error) {
	return marshall(d)
}

func (d DisconnectEvent) GetType() EventType {
	return Disconnect
}

type AircraftDisconnectEvent struct {
	Callsign string `json:"callsign"`
}

func (a AircraftDisconnectEvent) Marshal() ([]byte, error) {
	return marshall(a)
}

func (a AircraftDisconnectEvent) GetType() EventType {
	return AircraftDisconnect
}

type StandEvent struct {
	Callsign string `json:"callsign"`
	Stand    string `json:"stand"`
}

func (s StandEvent) Marshal() ([]byte, error) {
	return marshall(s)
}

func (s StandEvent) GetType() EventType {
	return Stand
}

type SetHeadingEvent struct {
	Callsign      string         `json:"callsign"`
	Heading       int32          `json:"heading"`
	Version       int32          `json:"version,omitempty"`
	ClxValidation *ClxValidation `json:"clx_validation"`
}

func (s SetHeadingEvent) Marshal() ([]byte, error) {
	return marshall(s)
}

func (s SetHeadingEvent) GetType() EventType {
	return SetHeading
}

type CommunicationTypeEvent struct {
	Callsign          string `json:"callsign"`
	CommunicationType string `json:"communication_type"`
}

func (c CommunicationTypeEvent) Marshal() ([]byte, error) {
	return marshall(c)
}

func (c CommunicationTypeEvent) GetType() EventType {
	return CommunicationType
}

type MoveEvent struct {
	Revision         *pkgModels.StripRevision `json:"revision,omitempty"`
	Type             EventType                `json:"type"`
	Callsign         string                   `json:"callsign"`
	Bay              string                   `json:"bay"`
	Clearance        bool                     `json:"clearance,omitempty"`
	ConfirmedRemoval bool                     `json:"confirmed_removal,omitempty"`
	ManualPlacement  bool                     `json:"manual_placement,omitempty"`
	// AssumeOnClear makes a clearing position the owner instead of the
	// configured clearance handover target, so the strip stays in its STARTUP bay.
	AssumeOnClear bool `json:"assume_on_clear,omitempty"`
	// Ordered makes the strip land immediately after InsertAfter (nil = top of bay) in the target bay.
	Ordered     bool      `json:"ordered,omitempty"`
	InsertAfter *StripRef `json:"insert_after,omitempty"`
}

type GenerateSquawkRequest struct {
	Type     EventType `json:"type"`
	Callsign string    `json:"callsign"`
}

type AcknowledgeUnexpectedChangeEvent struct {
	Type      EventType `json:"type"`
	Callsign  string    `json:"callsign"`
	FieldName string    `json:"field_name"`
}

type UpdateStripDataEvent struct {
	Revision *pkgModels.StripRevision `json:"revision,omitempty"`
	Squawk   *string                  `json:"assigned_squawk,omitempty"`
	Type     EventType                `json:"type"`
	Callsign string                   `json:"callsign"`
	Sid      *string                  `json:"sid"`
	Eobt     *string                  `json:"eobt"`
	Route    *string                  `json:"route"`
	Heading  *int32                   `json:"heading"`
	Altitude *int32                   `json:"altitude"`
	Stand    *string                  `json:"stand"`
	Runway   *string                  `json:"runway,omitempty"`
	Remarks  *string                  `json:"remarks,omitempty"`
	Aircraft *string                  `json:"aircraft_type,omitempty"`
}

// ---------- TRANSFER ----------

type CoordinationTransferRequestEvent struct {
	Type             string `json:"type"`
	To               string `json:"to,omitempty"`
	Callsign         string `json:"callsign"`
	StartReqTransfer bool   `json:"start_req_transfer,omitempty"`
}

type NextControllerSelectEvent struct {
	Callsign string `json:"callsign"`
	Sector   string `json:"sector"`
}

type CoordinationTransferBroadcastEvent struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Callsign string `json:"callsign"`
}

func (c CoordinationTransferBroadcastEvent) Marshal() ([]byte, error) {
	return marshall(c)
}

func (c CoordinationTransferBroadcastEvent) GetType() EventType {
	return CoordinationTransferBroadcastType
}

// ---------- ASSUME ----------

type CoordinationAssumeRequestEvent struct {
	Type     string `json:"type"`
	Callsign string `json:"callsign"`
}

type CoordinationAssumeBroadcastEvent struct {
	Position string `json:"position"`
	Callsign string `json:"callsign"`
}

func (c CoordinationAssumeBroadcastEvent) Marshal() ([]byte, error) {
	return marshall(c)
}

func (c CoordinationAssumeBroadcastEvent) GetType() EventType {
	return CoordinationAssumeBroadcastType
}

// ---------- REJECT ----------

type CoordinationRejectRequestEvent struct {
	Type     string `json:"type"`
	Callsign string `json:"callsign"`
}

type CoordinationRejectBroadcastEvent struct {
	Position string `json:"position"`
	Callsign string `json:"callsign"`
}

func (c CoordinationRejectBroadcastEvent) Marshal() ([]byte, error) {
	return marshall(c)
}

func (c CoordinationRejectBroadcastEvent) GetType() EventType {
	return CoordinationRejectBroadcastType
}

// ---------- FREE ------------

type CoordinationFreeRequestEvent struct {
	Type     string `json:"type"`
	Callsign string `json:"callsign"`
}

// ---------- CANCEL TRANSFER ----------

type CoordinationCancelTransferRequestEvent struct {
	Type     string `json:"type"`
	Callsign string `json:"callsign"`
}

type CoordinationForceAssumeRequestEvent struct {
	Type      string `json:"type"`
	Callsign  string `json:"callsign"`
	RequestID string `json:"request_id,omitempty"`
}

type CoordinationForceAssumeResultEvent struct {
	Callsign   string   `json:"callsign"`
	RequestID  string   `json:"request_id"`
	Owner      string   `json:"owner"`
	NextOwners []string `json:"next_owners"`
}

func (c CoordinationForceAssumeResultEvent) Marshal() ([]byte, error) {
	return marshall(c)
}

func (c CoordinationForceAssumeResultEvent) GetType() EventType {
	return CoordinationForceAssumeResultType
}

// ---------- TAG REQUEST ----------

type CoordinationTagRequestEvent struct {
	Type     string `json:"type"`
	Callsign string `json:"callsign"`
}

type CoordinationAcceptTagRequestEvent struct {
	Type     string `json:"type"`
	Callsign string `json:"callsign"`
}

type CoordinationTagRequestBroadcastEvent struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Callsign string `json:"callsign"`
}

func (c CoordinationTagRequestBroadcastEvent) Marshal() ([]byte, error) {
	return marshall(c)
}

func (c CoordinationTagRequestBroadcastEvent) GetType() EventType {
	return CoordinationTagRequestBroadcastType
}

type CoordinationFreeBroadcastEvent struct {
	Callsign string `json:"callsign"`
}

func (c CoordinationFreeBroadcastEvent) Marshal() ([]byte, error) {
	return marshall(c)
}

func (c CoordinationFreeBroadcastEvent) GetType() EventType {
	return CoordinationFreeBroadcastType
}

type OwnersUpdateEvent struct {
	Callsign       string       `json:"callsign"`
	Owner          string       `json:"owner"`
	NextOwners     []string     `json:"next_owners"`
	PreviousOwners []string     `json:"previous_owners"`
	NextDisplay    *NextDisplay `json:"next_display,omitempty"`
	// RouteSectors is set only when the route was recomputed. Absent means the
	// strip's route sectors are unchanged.
	RouteSectors *[]string `json:"route_sectors,omitempty"`
}

func (o OwnersUpdateEvent) Marshal() ([]byte, error) {
	return marshall(o)
}

func (o OwnersUpdateEvent) GetType() EventType {
	return OwnersUpdate
}

type UpdateOrderEvent struct {
	Callsign    string    `json:"callsign"`
	InsertAfter *StripRef `json:"insert_after"`
}

func (o UpdateOrderEvent) Marshal() ([]byte, error) {
	return marshall(o)
}

func (o UpdateOrderEvent) GetType() EventType {
	return UpdateOrder
}

type LayoutUpdateEvent struct {
	Layout      string `json:"layout,omitempty"`
	ResetLayout string `json:"reset_layout,omitempty"`
}

func (l LayoutUpdateEvent) Marshal() ([]byte, error) {
	return marshall(l)
}

func (l LayoutUpdateEvent) GetType() EventType {
	return LayoutUpdate
}

type BroadcastEvent struct {
	Message string `json:"message"`
	From    string `json:"from"`
}

func (l BroadcastEvent) Marshal() ([]byte, error) {
	return marshall(l)
}

func (l BroadcastEvent) GetType() EventType {
	return Broadcast
}

type SendMessageEvent struct {
	Text               string   `json:"text"`
	Recipients         []string `json:"recipients"`
	RecipientPositions []string `json:"recipient_positions,omitempty"`
	Format             string   `json:"format,omitempty"`
}

type AcknowledgeMessageEvent struct {
	ID int64 `json:"id"`
}

type MessageReceivedEvent struct {
	ID               int64    `json:"id"`
	Sender           string   `json:"sender"`
	Text             string   `json:"text"`
	IsBroadcast      bool     `json:"is_broadcast"`
	Recipients       []string `json:"recipients"`
	Format           string   `json:"format,omitempty"`
	ReceiptPositions []string `json:"receipt_positions,omitempty"`
	Acknowledged     bool     `json:"acknowledged,omitempty"`
}

func (m MessageReceivedEvent) Marshal() ([]byte, error) {
	return marshall(m)
}

func (m MessageReceivedEvent) GetType() EventType {
	return MessageReceived
}

type CdmWaitEvent struct {
	Callsign string `json:"callsign"`
}

func (c CdmWaitEvent) Marshal() ([]byte, error) {
	return marshall(c)
}

func (c CdmWaitEvent) GetType() EventType {
	return CdmWait
}

type EcfmpRestrictionDTO struct {
	MeasureID   int64    `json:"measure_id,omitempty"`
	Ident       string   `json:"ident,omitempty"`
	Type        string   `json:"type"`
	Reason      string   `json:"reason,omitempty"`
	Routes      []string `json:"routes,omitempty"`
	Destination string   `json:"destination,omitempty"`
	MaxLevel    *int     `json:"max_level,omitempty"`
	MinLevel    *int     `json:"min_level,omitempty"`
	ExactLevels []int    `json:"exact_levels,omitempty"`
	HasCtot     bool     `json:"has_ctot,omitempty"`
}

type CdmDataEvent struct {
	Callsign                  string                `json:"callsign"`
	Eobt                      string                `json:"eobt"`
	FlightPlanEET             string                `json:"flight_plan_eet"`
	Tobt                      string                `json:"tobt"`
	TobtSetBy                 string                `json:"tobt_set_by"`
	Tsat                      string                `json:"tsat"`
	Ttot                      string                `json:"ttot,omitempty"`
	Ctot                      string                `json:"ctot"`
	TaxiMinutes               int                   `json:"taxi_minutes,omitempty"`
	TaxiRunway                string                `json:"taxi_runway,omitempty"`
	Aobt                      string                `json:"aobt,omitempty"`
	StartupGiven              bool                  `json:"startup_given"`
	Asat                      string                `json:"asat,omitempty"`
	Asrt                      string                `json:"asrt,omitempty"`
	Tsac                      string                `json:"tsac,omitempty"`
	Status                    string                `json:"status,omitempty"`
	DeicePlatform             string                `json:"deice_platform"`
	DeicePlatformAcknowledged bool                  `json:"deice_platform_acknowledged"`
	MostPenalizingAirspace    string                `json:"most_penalizing_airspace,omitempty"`
	EcfmpID                   string                `json:"ecfmp_id,omitempty"`
	CtotSource                string                `json:"ctot_source,omitempty"`
	Phase                     string                `json:"phase"`
	EcfmpRestrictions         []EcfmpRestrictionDTO `json:"ecfmp_restrictions,omitempty"`
}

func (c CdmDataEvent) Marshal() ([]byte, error) {
	return marshall(c)
}

func (c CdmDataEvent) GetType() EventType {
	return CdmData
}

type CdmDataBatchEvent struct {
	Updates []CdmDataEvent `json:"updates"`
}

func (c CdmDataBatchEvent) Marshal() ([]byte, error) {
	return marshall(c)
}

func (c CdmDataBatchEvent) GetType() EventType {
	return CdmDataBatch
}

type CdmReadyEvent struct {
	Callsign string `json:"callsign"`
	Rea      bool   `json:"rea,omitempty"`
}

type CdmOffBlockEvent struct {
	Revision pkgModels.StripRevision `json:"revision"`
	Callsign string                  `json:"callsign"`
	OffBlock bool                    `json:"off_block"`
}

type CdmDeicePlatformUpdateEvent struct {
	Callsign string `json:"callsign"`
	Platform string `json:"platform"`
}

type ReleasePointEvent struct {
	Callsign     string `json:"callsign"`
	ReleasePoint string `json:"release_point"`
}

func (r ReleasePointEvent) Marshal() ([]byte, error) {
	return marshall(r)
}

func (r ReleasePointEvent) GetType() EventType {
	return ReleasePoint
}

type StartReqEvent struct {
	Callsign string `json:"callsign"`
	StartReq bool   `json:"start_req"`
}

type MarkedEvent struct {
	Callsign string `json:"callsign"`
	Marked   bool   `json:"marked"`
}

func (m MarkedEvent) Marshal() ([]byte, error) {
	return marshall(m)
}

func (m MarkedEvent) GetType() EventType {
	return Marked
}

type RunwayClearanceEvent struct {
	Callsign string `json:"callsign"`
}

func (r RunwayClearanceEvent) Marshal() ([]byte, error) {
	return marshall(r)
}

func (r RunwayClearanceEvent) GetType() EventType {
	return RunwayClearance
}

type RunwayConfirmationEvent struct {
	Callsign string `json:"callsign"`
}

func (r RunwayConfirmationEvent) Marshal() ([]byte, error) {
	return marshall(r)
}

func (r RunwayConfirmationEvent) GetType() EventType {
	return RunwayConfirmation
}

type ResetRunwayClearanceEvent struct {
	Callsign string `json:"callsign"`
}

func (r ResetRunwayClearanceEvent) Marshal() ([]byte, error) {
	return marshall(r)
}

func (r ResetRunwayClearanceEvent) GetType() EventType {
	return ResetRunwayClearance
}

type UpdateRunwayStatusAction struct {
	Pair   string `json:"pair"`   // e.g. "04L-22R"
	Status string `json:"status"` // "OPEN" | "LOW_VIS" | "CLOSED"
}

func (e UpdateRunwayStatusAction) Marshal() ([]byte, error) {
	return marshall(e)
}

func (e UpdateRunwayStatusAction) GetType() EventType {
	return UpdateRunwayStatus
}

// PDC Events

type PdcStateChangeEvent struct {
	Callsign          string `json:"callsign"`
	State             string `json:"state"`
	PdcRequestRemarks string `json:"pdc_request_remarks,omitempty"`
}

func (p PdcStateChangeEvent) Marshal() ([]byte, error) {
	return marshall(p)
}

func (p PdcStateChangeEvent) GetType() EventType {
	return PdcStateChange
}

// PDC Incoming Events

type IssuePdcClearanceRequest struct {
	Type     EventType `json:"type"`
	Callsign string    `json:"callsign"`
	Remarks  string    `json:"remarks"`
	// AssumeOnClear makes the issuing position the owner once the pilot acknowledges,
	// instead of the configured clearance handover target.
	AssumeOnClear bool `json:"assume_on_clear,omitempty"`
}

type RevertToVoiceRequest struct {
	Type     EventType `json:"type"`
	Callsign string    `json:"callsign"`
}

type PdcManualStateChangeRequest struct {
	Type     EventType `json:"type"`
	Callsign string    `json:"callsign"`
	State    string    `json:"state"`
}

type RunwayConfigurationEvent struct {
	RunwaySetup RunwayConfiguration `json:"runway_setup"`
}

func (r RunwayConfigurationEvent) Marshal() ([]byte, error) {
	return marshall(r)
}

func (r RunwayConfigurationEvent) GetType() EventType {
	return RunWayConfiguration
}

// ---------- StripRef (shared type for move actions) ----------

// StripRef identifies a single strip of any type, used as a neighbour reference in move actions.
// Exactly one of Callsign or ID must be set depending on Kind.
type StripRef struct {
	Kind     string  `json:"kind"`               // "flight" | "tactical"
	Callsign *string `json:"callsign,omitempty"` // set when Kind = "flight"
	ID       *int64  `json:"id,omitempty"`       // set when Kind = "tactical"
}

// ---------- Tactical strip payload model ----------

type TacticalStripPayload struct {
	ID          int64      `json:"id"`
	SessionID   int32      `json:"session_id"`
	Type        string     `json:"type"`
	Bay         string     `json:"bay"`
	Label       string     `json:"label"`
	Aircraft    string     `json:"aircraft"`
	ProducedBy  string     `json:"produced_by"`
	Owner       string     `json:"owner"`
	Marked      bool       `json:"marked"`
	TimerStart  *time.Time `json:"timer_start"`
	Sequence    int32      `json:"sequence"`
	Confirmed   bool       `json:"confirmed"`
	ConfirmedBy string     `json:"confirmed_by"`
	CreatedAt   time.Time  `json:"created_at"`
}

// ---------- Tactical strip outgoing events ----------

type TacticalStripCreatedEvent struct {
	Strip TacticalStripPayload `json:"strip"`
}

func (e TacticalStripCreatedEvent) Marshal() ([]byte, error) { return marshall(e) }
func (e TacticalStripCreatedEvent) GetType() EventType       { return TacticalStripCreated }

type TacticalStripDeletedEvent struct {
	ID        int64  `json:"id"`
	SessionID int32  `json:"session_id"`
	Bay       string `json:"bay"`
}

func (e TacticalStripDeletedEvent) Marshal() ([]byte, error) { return marshall(e) }
func (e TacticalStripDeletedEvent) GetType() EventType       { return TacticalStripDeleted }

type TacticalStripUpdatedEvent struct {
	Strip TacticalStripPayload `json:"strip"`
}

func (e TacticalStripUpdatedEvent) Marshal() ([]byte, error) { return marshall(e) }
func (e TacticalStripUpdatedEvent) GetType() EventType       { return TacticalStripUpdated }

type TacticalStripMovedEvent struct {
	ID        int64  `json:"id"`
	SessionID int32  `json:"session_id"`
	Bay       string `json:"bay"`
	Sequence  int32  `json:"sequence"`
}

func (e TacticalStripMovedEvent) Marshal() ([]byte, error) { return marshall(e) }
func (e TacticalStripMovedEvent) GetType() EventType       { return TacticalStripMoved }

type AtisUpdateEvent struct {
	Metar       string `json:"metar"`
	ArrAtisCode string `json:"arr_atis_code"`
	DepAtisCode string `json:"dep_atis_code"`
}

func (a AtisUpdateEvent) Marshal() ([]byte, error) { return marshall(a) }
func (a AtisUpdateEvent) GetType() EventType       { return AtisUpdate }

type ActionRejectedEvent struct {
	Action    string `json:"action"` // the action type string that was rejected
	Reason    string `json:"reason"` // human-readable reason
	RequestID string `json:"request_id,omitempty"`
	Code      string `json:"code,omitempty"`
	Callsign  string `json:"callsign,omitempty"`
	Stand     string `json:"stand,omitempty"`
	Version   *int32 `json:"version,omitempty"`
}

func (e ActionRejectedEvent) Marshal() ([]byte, error) { return marshall(e) }
func (e ActionRejectedEvent) GetType() EventType       { return ActionRejected }

type ActionReconciliationEvent struct {
	InitialEvent
	RequestID string `json:"request_id"`
}

func (e ActionReconciliationEvent) Marshal() ([]byte, error) { return marshall(e) }
func (e ActionReconciliationEvent) GetType() EventType       { return ActionReconciliation }

type SendPrivateMessageEvent struct {
	Callsign string `json:"callsign"`
	Message  string `json:"message"`
}

func (e SendPrivateMessageEvent) Marshal() ([]byte, error) { return marshall(e) }
func (e SendPrivateMessageEvent) GetType() EventType       { return SendPrivateMessage }

type SubmitPrivateMessageEvent struct {
	Callsign  string `json:"callsign"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
}

func (e SubmitPrivateMessageEvent) Marshal() ([]byte, error) { return marshall(e) }
func (e SubmitPrivateMessageEvent) GetType() EventType       { return SubmitPrivateMessage }

type PrivateMessageResultEvent struct {
	RequestID string `json:"request_id"`
	Callsign  string `json:"callsign"`
	Queued    bool   `json:"queued"`
	Error     string `json:"error,omitempty"`
}

func (e PrivateMessageResultEvent) Marshal() ([]byte, error) { return marshall(e) }
func (e PrivateMessageResultEvent) GetType() EventType       { return PrivateMessageResult }

type AvailableSidsEvent struct {
	Sids pkgModels.AvailableSids `json:"sids"`
}

func (e AvailableSidsEvent) Marshal() ([]byte, error) { return marshall(e) }
func (e AvailableSidsEvent) GetType() EventType       { return AvailableSids }

type GoAroundEvent struct {
	Callsign string `json:"callsign"`
}

func (e GoAroundEvent) Marshal() ([]byte, error) { return marshall(e) }
func (e GoAroundEvent) GetType() EventType       { return GoAround }

// ---------- MISSED APPROACH ----------

type MissedApproachRequestEvent struct {
	Type     EventType `json:"type"`
	Callsign string    `json:"callsign"`
}

// ---------- STAND STATUS EVENTS ----------

// StandAssignmentEntry represents a single stand assignment for frontend consumption.
type StandAssignmentEntry struct {
	ID                     int64      `json:"id"`
	Callsign               string     `json:"callsign"`
	Stand                  string     `json:"stand"`
	Direction              string     `json:"direction"`
	Stage                  string     `json:"stage"`
	Source                 string     `json:"source"`
	Manual                 bool       `json:"manual"`
	RuleID                 *string    `json:"rule_id,omitempty"`
	Tier                   *int32     `json:"tier,omitempty"`
	MatchedVariant         *string    `json:"matched_variant,omitempty"`
	ConflictReason         *string    `json:"conflict_reason,omitempty"`
	PendingAcknowledgement bool       `json:"pending_acknowledgement"`
	Blocks                 []string   `json:"blocks"`
	BlockedBy              []string   `json:"blocked_by"`
	Version                int32      `json:"version"`
	ETA                    *time.Time `json:"eta,omitempty"`
	ExpiresAt              *time.Time `json:"expires_at,omitempty"`
}

// StandBlockEntry represents a single stand block for frontend consumption.
type StandBlockEntry struct {
	ID        int64      `json:"id"`
	Stand     string     `json:"stand"`
	BlockType string     `json:"block_type"`
	Blocks    []string   `json:"blocks"`
	Reason    *string    `json:"reason,omitempty"`
	Callsign  *string    `json:"callsign,omitempty"`
	CreatedBy *string    `json:"created_by,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	Version   int32      `json:"version"`
}

type StandArrivalRestrictionEntry struct {
	Stand  string `json:"stand"`
	Reason string `json:"reason"`
}

// StandStatusSnapshotEvent is broadcast to a newly connected frontend to seed stand state.
type StandStatusSnapshotEvent struct {
	Assignments []StandAssignmentEntry `json:"assignments"`
	Blocks      []StandBlockEntry      `json:"blocks"`
}

func (e StandStatusSnapshotEvent) Marshal() ([]byte, error) { return marshall(e) }
func (e StandStatusSnapshotEvent) GetType() EventType       { return StandStatusSnapshot }

// StandAssignmentUpdateEvent is broadcast when an assignment changes.
type StandAssignmentUpdateEvent struct {
	Assignment StandAssignmentEntry `json:"assignment"`
}

func (e StandAssignmentUpdateEvent) Marshal() ([]byte, error) { return marshall(e) }
func (e StandAssignmentUpdateEvent) GetType() EventType       { return StandAssignmentUpdate }

// StandAssignmentRemovedEvent removes an assignment without requiring a full
// status reload. It is emitted for lifecycle releases and displaced arrivals.
type StandAssignmentRemovedEvent struct {
	Callsign string `json:"callsign"`
}

func (e StandAssignmentRemovedEvent) Marshal() ([]byte, error) { return marshall(e) }
func (e StandAssignmentRemovedEvent) GetType() EventType       { return StandAssignmentRemoved }

// StandBlockUpdateEvent is broadcast when a manual block changes.
type StandBlockUpdateEvent struct {
	Stand   string           `json:"stand"`
	Block   *StandBlockEntry `json:"block,omitempty"`
	BlockID int64            `json:"block_id,omitempty"`
}

func (e StandBlockUpdateEvent) Marshal() ([]byte, error) { return marshall(e) }
func (e StandBlockUpdateEvent) GetType() EventType       { return StandBlockUpdate }

// ---------- STAND ACTION PAYLOADS ----------

// StandOccupyAction is sent by a frontend controller to manually block a stand.
type StandOccupyAction struct {
	Type   EventType `json:"type"`
	Stand  string    `json:"stand"`
	Reason string    `json:"reason"`
}

// StandVacateAction is sent by a frontend controller to remove a manual block.
type StandVacateAction struct {
	Type    EventType `json:"type"`
	Stand   string    `json:"stand"`
	BlockID int64     `json:"block_id"`
	Version int32     `json:"version"`
}

type StandAutomaticRequestAction struct {
	AssignmentID *int64    `json:"assignment_id,omitempty"`
	Type         EventType `json:"type"`
	Callsign     string    `json:"callsign"`
	Version      int32     `json:"version"`
}

type StandManualRequestAction struct {
	AssignmentID *int64    `json:"assignment_id,omitempty"`
	Type         EventType `json:"type"`
	Callsign     string    `json:"callsign"`
	Stand        string    `json:"stand"`
	Version      int32     `json:"version"`
}

type StandConfirmedOverrideAction struct {
	AssignmentID *int64    `json:"assignment_id,omitempty"`
	Type         EventType `json:"type"`
	Callsign     string    `json:"callsign"`
	Stand        string    `json:"stand"`
	Reason       string    `json:"reason"`
	Version      int32     `json:"version"`
}

type StandAcknowledgeAction struct {
	Type     EventType `json:"type"`
	Callsign string    `json:"callsign"`
	Version  int32     `json:"version"`
}
