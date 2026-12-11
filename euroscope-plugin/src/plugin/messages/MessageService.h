#pragma once
#include "flightplan/FlightPlanService.h"
#include "flightplan/RouteService.h"
#include "handlers/MessageHandler.h"
#include "handlers/TimedEventHandler.h"
#include "PrivateMessageSender.h"
#include "plugin/FlightStripsPlugin.h"
#include "websocket/WebSocketService.h"
#include "stands/StandService.h"
#include "runway/RunwayService.h"

#include <chrono>
#include <optional>
#include <unordered_map>

namespace FlightStrips::messages {
    struct PendingHandoff {
        using Clock = std::chrono::steady_clock;

        std::string receiver;
        websocket::CommandAuthority authority;
        Clock::time_point deadline;
        bool acquiredTracking = false;
        bool initiated = false;
        bool sawTransfer = false;

        bool ShouldStop(Clock::time_point now, bool transferActive, std::optional<int> altitude) const;
    };

    class MessageService final : public handlers::MessageHandler, public handlers::TimedEventHandler {
    public:
        MessageService(const std::shared_ptr<FlightStripsPlugin> &m_plugin,
            const std::shared_ptr<websocket::WebSocketService> &m_web_socket_service,
            const std::shared_ptr<flightplan::FlightPlanService> &m_flight_plan_service,
            const std::shared_ptr<stands::StandService> &m_stand_service,
            const std::shared_ptr<flightplan::RouteService> &m_route_service,
            const std::shared_ptr<runway::RunwayService> &m_runway_service)
            : m_plugin(m_plugin),
              m_webSocketService(m_web_socket_service),
              m_flightPlanService(m_flight_plan_service),
              m_standService(m_stand_service),
              m_routeService(m_route_service),
              m_runwayService(m_runway_service) {
        }

        void OnTimer(int time) override;
        void OnMessages(const std::vector<std::string> &messages) override;
        bool SendFsScratchPad(const std::string& callsign, const std::string& text) const;
        void HandleFsScratchPad(const FsScratchPadEvent& event) const;
        bool SendCdmTobtUpdate(const std::string& callsign, const std::string& tobt) const;
        bool SendCdmAsrtToggle(const std::string& callsign, const std::string& asrt) const;
        bool SendCdmTsacUpdate(const std::string& callsign, const std::string& tsac) const;
        bool SendCdmDeiceUpdate(const std::string& callsign, const std::string& deiceType) const;
        bool SendCdmManualCtot(const std::string& callsign, const std::string& ctot) const;
        bool SendCdmCtotRemove(const std::string& callsign) const;
		bool SendCdmReady(const std::string& callsign) const;
    private:
        struct PendingFrequencyMessage {
            PendingFrequencySubmission submission;
            FrequencyMessageResultEvent result;
            websocket::protobuf::wire::MembershipContext context;
        };
        mutable std::optional<PendingFrequencyMessage> m_pendingFrequencyMessage;
        mutable std::optional<SyncEvent> m_sourceSnapshot;
        mutable uint64_t m_sourceSnapshotBatch=0;
        std::shared_ptr<FlightStripsPlugin> m_plugin;
        std::shared_ptr<websocket::WebSocketService> m_webSocketService;
        std::shared_ptr<flightplan::FlightPlanService> m_flightPlanService;
        std::shared_ptr<stands::StandService> m_standService;
        std::shared_ptr<flightplan::RouteService> m_routeService;
        std::shared_ptr<runway::RunwayService> m_runwayService;
        std::unordered_map<std::string, PendingHandoff> m_pendingHandoffs;

        void PollFrequencyMessage() const;
        void ProcessPendingHandoffs();
        bool AdvanceHandoff(const std::string& callsign, PendingHandoff& handoff, PendingHandoff::Clock::time_point now);
        void HandleMessage(const std::string &message);
        void HandleCdmUpdateEvent(const CdmUpdateEvent& event) const;
        void HandleCdmUpdateBatchEvent(const CdmUpdateBatchEvent& event) const;
        void HandleSessionInfoEvent(const SessionInfoEvent& event) const;
        void HandleMasterInfoEvent(const MasterInfoEvent& event) const;
        void HandleRunwayMismatchAlertEvent(const RunwayMismatchAlertEvent& event) const;
        void HandleAssignedSquawkEvent(const AssignedSquawkEvent& event) const;
        void HandleRequestedAltitudeEvent(const RequestedAltitudeEvent& event) const;
        void HandleClearedAltitudeEvent(const ClearedAltitudeEvent& event) const;
        void HandleCommunicationTypeEvent(const CommunicationTypeEvent& event) const;
        void HandleGroundStateEvent(const GroundStateEvent& event) const;
        void HandleClearedFlagEvent(const ClearedFlagEvent& event) const;
        void HandleHeadingEvent(const HeadingEvent& event) const;
        void HandleStandEvent(const StandEvent& event) const;
        void HandleEobtEvent(const EobtEvent& event) const;
        void HandleGenerateSquawkEvent(const GenerateSquawkEvent& event) const;
        void HandleRouteEvent(const RouteEvent& event) const;
        void HandleRemarksEvent(const RemarksEvent& event) const;
        void HandleAircraftInfoEvent(const AircraftInfoEvent& event) const;
        void HandleAircraftInfoRemarksEvent(const AircraftInfoRemarksEvent& event) const;
        void HandleSidEvent(const SidEvent& event) const;
        void HandleAircraftRunwayEvent(const AircraftRunwayEvent& event) const;
        void HandleCoordinationHandoverEvent(const CoordinationHandoverEvent& event);
        void HandleEsAssumeOnlyEvent(const AssumeOnlyEvent& event) const;
        void HandleEsAssumeAndDropEvent(const AssumeAndDropEvent& event);
        void HandleEsDropTrackingEvent(const DropTrackingEvent& event);
        void HandleBackendSyncEvent(const BackendSyncEvent& event) const;
        void HandleCreateFPLEvent(const CreateFPLEvent& event) const;
        void HandlePdcStateChangeEvent(const PdcStateChangeEvent& event) const;
        void HandleSendPrivateMessageEvent(const SendPrivateMessageEvent& event) const;
        void HandleSendFrequencyMessageEvent(const SendFrequencyMessageEvent& event) const;
        void HandleHoldEvent(const HoldEvent& event) const;
        void HandleTrackingControllerChangedEvent(const TrackingControllerChangedEvent& event) const;
        void WriteTopSkyHoldEat(EuroScopePlugIn::CFlightPlan flightPlan, const HoldEvent& event) const;
    };

}
