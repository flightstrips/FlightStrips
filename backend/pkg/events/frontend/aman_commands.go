package frontend

import "FlightStrips/internal/coordinationrequest"

const (
	AMANInsertFlightAfterType         EventType = "aman.insert_flight_after"
	AMANMoveFlightType                EventType = "aman.move_flight"
	AMANSwapFlightsType               EventType = "aman.swap_flights"
	AMANLockFlightType                EventType = "aman.lock_flight"
	AMANUnlockFlightType              EventType = "aman.unlock_flight"
	AMANExpediteFlightType            EventType = "aman.expedite_flight"
	AMANDesequenceFlightType          EventType = "aman.desequence_flight"
	AMANResumeFlightType              EventType = "aman.resume_flight"
	AMANRemoveFlightType              EventType = "aman.remove_flight"
	AMANSetHoldingEATWritebackType    EventType = "aman.set_holding_eat_writeback"
	AMANSetWakeSpacingType            EventType = "aman.set_wake_spacing"
	AMANSetRateType                   EventType = "aman.set_rate"
	AMANSelectRunwayGroupType         EventType = "aman.select_runway_group"
	AMANSetActiveRunwayGroupsType     EventType = "aman.set_active_runway_groups"
	AMANAcceptTETAType                EventType = "aman.accept_teta"
	AMANKeepFPLETAType                EventType = "aman.keep_fpl_eta"
	AMANSetManualETAType              EventType = "aman.set_manual_eta"
	AMANResetTETAOverrideType         EventType = "aman.reset_teta_override"
	AMANSetManualFeederETAType        EventType = "aman.set_manual_feeder_eta"
	AMANResetManualFeederETAType      EventType = "aman.reset_manual_feeder_eta"
	AMANRecomputeFlightType           EventType = "aman.recompute_flight"
	AMANChangeRunwayType              EventType = "aman.change_runway"
	AMANReportGoAroundType            EventType = "aman.report_go_around"
	AMANConfirmGoAroundType           EventType = "aman.confirm_go_around"
	AMANRejectGoAroundType            EventType = "aman.reject_go_around"
	AMANCreateGapType                 EventType = "aman.create_gap"
	AMANRemoveGapType                 EventType = "aman.remove_gap"
	AMANCreateRunwayClosureType       EventType = "aman.create_runway_closure"
	AMANRemoveRunwayClosureType       EventType = "aman.remove_runway_closure"
	AMANCreateCapacityReservationType EventType = "aman.create_capacity_reservation"
	AMANRemoveCapacityReservationType EventType = "aman.remove_capacity_reservation"
	AMANPlaceFlightAtTimeType         EventType = "aman.place_flight_at_time"
	AMANSubmitCoordinationType        EventType = "aman.submit_coordination_request"
	AMANAcceptCoordinationType        EventType = "aman.accept_coordination_request"
	AMANRejectCoordinationType        EventType = "aman.reject_coordination_request"
	AMANCoordinationStateType         EventType = "aman.coordination_state"
)

type AMANCommandMeta struct {
	CommandID        string `json:"command_id"`
	ExpectedRevision uint64 `json:"expected_revision"`
}

type AMANInsertFlightAfterRequest struct {
	AMANCommandMeta
	Callsign      string  `json:"callsign"`
	AfterCallsign string  `json:"after_callsign"`
	STARFamily    *string `json:"star_family,omitempty"`
}

type AMANInsertFlightAfterMessage struct {
	Type    EventType                    `json:"type"`
	Version int                          `json:"version"`
	Data    AMANInsertFlightAfterRequest `json:"data"`
}

type AMANMoveFlightRequest struct {
	AMANCommandMeta
	Callsign        string             `json:"callsign"`
	RunwayGroupID   string             `json:"runway_group_id"`
	BeforeCallsign  *string            `json:"before_callsign,omitempty"`
	AfterCallsign   *string            `json:"after_callsign,omitempty"`
	AdditionalMoves []AMANRelativeMove `json:"additional_moves,omitempty"`
}

type AMANRelativeMove struct {
	Callsign       string  `json:"callsign"`
	BeforeCallsign *string `json:"before_callsign,omitempty"`
	AfterCallsign  *string `json:"after_callsign,omitempty"`
}

type AMANSwapFlightsRequest struct {
	AMANCommandMeta
	Callsign      string `json:"callsign"`
	OtherCallsign string `json:"other_callsign"`
}

type AMANSwapFlightsMessage struct {
	Type    EventType              `json:"type"`
	Version int                    `json:"version"`
	Data    AMANSwapFlightsRequest `json:"data"`
}

type AMANFlightRequest struct {
	AMANCommandMeta
	Callsign string `json:"callsign"`
}

type AMANChangeRunwayRequest struct {
	AMANCommandMeta
	Callsign      string `json:"callsign"`
	RunwayGroupID string `json:"runway_group_id"`
}

type AMANSetHoldingEATWritebackRequest struct {
	AMANCommandMeta
	Enabled *bool `json:"enabled"`
}

type AMANSetHoldingEATWritebackMessage struct {
	Type    EventType                         `json:"type"`
	Version int                               `json:"version"`
	Data    AMANSetHoldingEATWritebackRequest `json:"data"`
}

type AMANSetRateRequest struct {
	AMANCommandMeta
	RunwayGroupID   string `json:"runway_group_id"`
	ArrivalsPerHour uint32 `json:"arrivals_per_hour"`
	EffectiveAt     string `json:"effective_at"`
}

type AMANSelectRunwayGroupRequest struct {
	AMANCommandMeta
	RunwayGroupID string `json:"runway_group_id"`
	EffectiveAt   string `json:"effective_at"`
}

type AMANSetActiveRunwayGroupsRequest struct {
	AMANCommandMeta
	RunwayGroupIDs []string `json:"runway_group_ids"`
}

type AMANSetManualETARequest struct {
	AMANCommandMeta
	Callsign  string `json:"callsign"`
	ManualETA string `json:"manual_eta"`
}

type AMANSetManualFeederETARequest struct {
	AMANCommandMeta
	Callsign  string `json:"callsign"`
	FeederETA string `json:"feeder_eta"`
}

type AMANReportGoAroundRequest struct {
	AMANCommandMeta
	Callsign   string `json:"callsign"`
	DetectedAt string `json:"detected_at"`
}

type AMANGoAroundDecisionRequest struct {
	AMANCommandMeta
	Callsign  string `json:"callsign"`
	EpisodeID string `json:"episode_id"`
}

type AMANCreateGapRequest struct {
	AMANCommandMeta
	RunwayGroupID string  `json:"runway_group_id"`
	Start         string  `json:"start"`
	End           *string `json:"end,omitempty"`
	SlotCount     *uint32 `json:"slot_count,omitempty"`
	Label         string  `json:"label"`
}

type AMANRemoveGapRequest struct {
	AMANCommandMeta
	RunwayGroupID string `json:"runway_group_id"`
	GapID         string `json:"gap_id"`
}

type AMANCreateRunwayClosureRequest struct {
	AMANCommandMeta
	RunwayGroupID string  `json:"runway_group_id"`
	Start         *string `json:"start,omitempty"`
	AfterCallsign *string `json:"after_callsign,omitempty"`
	End           *string `json:"end,omitempty"`
	Reason        string  `json:"reason"`
}

type AMANRemoveRunwayClosureRequest struct {
	AMANCommandMeta
	RunwayGroupID string `json:"runway_group_id"`
	ClosureID     string `json:"closure_id"`
	Reason        string `json:"reason"`
}

type AMANCreateCapacityReservationRequest struct {
	AMANCommandMeta
	RunwayGroupID string `json:"runway_group_id"`
	AfterCallsign string `json:"after_callsign"`
	Label         string `json:"label,omitempty"`
	Reason        string `json:"reason"`
}

type AMANRemoveCapacityReservationRequest struct {
	AMANCommandMeta
	RunwayGroupID string `json:"runway_group_id"`
	ReservationID string `json:"reservation_id"`
	Reason        string `json:"reason"`
}

type AMANPlaceFlightAtTimeRequest struct {
	AMANCommandMeta
	Callsign      string `json:"callsign"`
	RunwayGroupID string `json:"runway_group_id"`
	SlotTime      string `json:"slot_time"`
	AllowGap      *bool  `json:"allow_gap"`
}

type AMANSubmitCoordinationRequest struct {
	AMANCommandMeta
	Callsign  string `json:"callsign"`
	Kind      string `json:"kind"`
	Route     string `json:"route,omitempty"`
	DirectTo  string `json:"direct_to,omitempty"`
	Requested string `json:"requested,omitempty"`
}

type AMANSubmitCoordinationMessage struct {
	Type    EventType                     `json:"type"`
	Version int                           `json:"version"`
	Data    AMANSubmitCoordinationRequest `json:"data"`
}

type AMANCoordinationDecisionRequest struct {
	AMANCommandMeta
	RequestID string `json:"request_id"`
	Reason    string `json:"reason,omitempty"`
}

type AMANCoordinationDecisionMessage struct {
	Type    EventType                       `json:"type"`
	Version int                             `json:"version"`
	Data    AMANCoordinationDecisionRequest `json:"data"`
}

type AMANCoordinationStateEvent struct {
	Type     EventType                     `json:"type"`
	Version  int                           `json:"version"`
	Revision uint64                        `json:"revision"`
	Requests []coordinationrequest.Request `json:"requests"`
}

func (e AMANCoordinationStateEvent) Marshal() ([]byte, error) { return marshall(e) }
func (AMANCoordinationStateEvent) GetType() EventType         { return AMANCoordinationStateType }

type AMANMoveFlightMessage struct {
	Type    EventType             `json:"type"`
	Version int                   `json:"version"`
	Data    AMANMoveFlightRequest `json:"data"`
}

type AMANFlightMessage struct {
	Type    EventType         `json:"type"`
	Version int               `json:"version"`
	Data    AMANFlightRequest `json:"data"`
}

type AMANChangeRunwayMessage struct {
	Type    EventType               `json:"type"`
	Version int                     `json:"version"`
	Data    AMANChangeRunwayRequest `json:"data"`
}

type AMANWakeSpacingChange struct {
	Leader   string `json:"leader"`
	Follower string `json:"follower"`
	Seconds  *int   `json:"seconds"`
}

type AMANSetWakeSpacingMessage struct {
	Type    EventType `json:"type"`
	Version int       `json:"version"`
	Data    struct {
		AMANCommandMeta
		Changes []AMANWakeSpacingChange `json:"changes"`
	} `json:"data"`
}

type AMANSetRateMessage struct {
	Type    EventType          `json:"type"`
	Version int                `json:"version"`
	Data    AMANSetRateRequest `json:"data"`
}

type AMANSelectRunwayGroupMessage struct {
	Type    EventType                    `json:"type"`
	Version int                          `json:"version"`
	Data    AMANSelectRunwayGroupRequest `json:"data"`
}

type AMANSetActiveRunwayGroupsMessage struct {
	Type    EventType                        `json:"type"`
	Version int                              `json:"version"`
	Data    AMANSetActiveRunwayGroupsRequest `json:"data"`
}

type AMANSetManualETAMessage struct {
	Type    EventType               `json:"type"`
	Version int                     `json:"version"`
	Data    AMANSetManualETARequest `json:"data"`
}

type AMANSetManualFeederETAMessage struct {
	Type    EventType                     `json:"type"`
	Version int                           `json:"version"`
	Data    AMANSetManualFeederETARequest `json:"data"`
}

type AMANReportGoAroundMessage struct {
	Type    EventType                 `json:"type"`
	Version int                       `json:"version"`
	Data    AMANReportGoAroundRequest `json:"data"`
}

type AMANGoAroundDecisionMessage struct {
	Type    EventType                   `json:"type"`
	Version int                         `json:"version"`
	Data    AMANGoAroundDecisionRequest `json:"data"`
}

type AMANCreateGapMessage struct {
	Type    EventType            `json:"type"`
	Version int                  `json:"version"`
	Data    AMANCreateGapRequest `json:"data"`
}

type AMANRemoveGapMessage struct {
	Type    EventType            `json:"type"`
	Version int                  `json:"version"`
	Data    AMANRemoveGapRequest `json:"data"`
}

type AMANCreateRunwayClosureMessage struct {
	Type    EventType                      `json:"type"`
	Version int                            `json:"version"`
	Data    AMANCreateRunwayClosureRequest `json:"data"`
}
type AMANRemoveRunwayClosureMessage struct {
	Type    EventType                      `json:"type"`
	Version int                            `json:"version"`
	Data    AMANRemoveRunwayClosureRequest `json:"data"`
}

type AMANCreateCapacityReservationMessage struct {
	Type    EventType                            `json:"type"`
	Version int                                  `json:"version"`
	Data    AMANCreateCapacityReservationRequest `json:"data"`
}
type AMANRemoveCapacityReservationMessage struct {
	Type    EventType                            `json:"type"`
	Version int                                  `json:"version"`
	Data    AMANRemoveCapacityReservationRequest `json:"data"`
}

type AMANPlaceFlightAtTimeMessage struct {
	Type    EventType                    `json:"type"`
	Version int                          `json:"version"`
	Data    AMANPlaceFlightAtTimeRequest `json:"data"`
}
