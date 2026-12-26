#include "MessageService.h"
#include "flightplan/TopSkyHold.h"
#include "PrivateMessageSender.h"
#include "websocket/ProtoCodec.h"
#include "websocket/generated/proto/euroscope.pb.h"

#include "Logger.hpp"

namespace FlightStrips::messages {
    namespace {
        bool HasActiveHandoff(const EuroScopePlugIn::CFlightPlan& flightPlan) {
            using namespace EuroScopePlugIn;
            const auto target = flightPlan.GetHandoffTargetControllerCallsign();
            const auto state = flightPlan.GetState();
            return (target && *target) || state == FLIGHT_PLAN_STATE_TRANSFER_FROM_ME_INITIATED ||
                state == FLIGHT_PLAN_STATE_TRANSFER_TO_ME_INITIATED;
        }

        std::optional<int> ReadPressureAltitude(FlightStripsPlugin& plugin, const std::string& callsign) {
            const auto target = plugin.RadarTargetSelect(callsign.c_str());
            if (!target.IsValid()) return std::nullopt;
            const auto position = target.GetPosition();
            if (!position.IsValid()) return std::nullopt;
            return position.GetPressureAltitude();
        }

        bool IsAirborneCapablePosition(const std::string &callsign) {
            size_t segmentStart = 0;
            while (segmentStart <= callsign.length()) {
                const auto separatorIndex = callsign.find('_', segmentStart);
                const auto segment = callsign.substr(
                    segmentStart,
                    separatorIndex == std::string::npos ? std::string::npos : separatorIndex - segmentStart
                );
                if (_stricmp(segment.c_str(), "APP") == 0 ||
                    _stricmp(segment.c_str(), "DEP") == 0 ||
                    _stricmp(segment.c_str(), "CTR") == 0) {
                    return true;
                }
                if (separatorIndex == std::string::npos) return false;
                segmentStart = separatorIndex + 1;
            }

            return false;
        }

        bool ShouldMirrorClearedFlagToEuroScope(const flightplan::FlightPlan* plan, const bool cleared) {
            if (!cleared || plan == nullptr) {
                return true;
            }

            return !plan->KeepsEuroScopeStripUncleared();
        }

        std::string JoinRunways(const std::vector<std::string> &runways) {
            if (runways.empty()) {
                return "none";
            }

            std::string joined;
            for (size_t index = 0; index < runways.size(); ++index) {
                if (index > 0) {
                    joined += ", ";
                }
                joined += runways[index];
            }
            return joined;
        }
    }

    bool PendingHandoff::ShouldStop(const Clock::time_point now, const bool transferActive,
                                   const std::optional<int> altitude) const {
        return (!initiated && now >= deadline) ||
            (initiated && sawTransfer && !transferActive) ||
            (authority.automatic && altitude && *altitude >= 5000);
    }

    void MessageService::OnTimer(int) {
        PollFrequencyMessage();
        ProcessPendingHandoffs();
    }

    void MessageService::ProcessPendingHandoffs() {
        const auto now = PendingHandoff::Clock::now();
        for (auto it = m_pendingHandoffs.begin(); it != m_pendingHandoffs.end();) {
            if (AdvanceHandoff(it->first, it->second, now)) ++it;
            else it = m_pendingHandoffs.erase(it);
        }
    }

    bool MessageService::AdvanceHandoff(const std::string& callsign, PendingHandoff& handoff,
                                       const PendingHandoff::Clock::time_point now) {
        if (!m_webSocketService->HasCommandAuthority(handoff.authority)) return false;

        auto flightPlan = m_plugin->FlightPlanSelect(callsign.c_str());
        if (!flightPlan.IsValid()) return false;
        bool trackingLocally = flightPlan.GetTrackingControllerIsMe();
        const auto tracker = flightPlan.GetTrackingControllerCallsign();
        const bool hasTracker = tracker && *tracker;
        if (!trackingLocally && (handoff.initiated ||
            (hasTracker && _stricmp(tracker, m_plugin->GetConnectionState().callsign.c_str()) != 0))) return false;

        const bool transferActive = HasActiveHandoff(flightPlan);
        if (!handoff.initiated && transferActive) return false;

        const auto altitude = handoff.authority.automatic ? ReadPressureAltitude(*m_plugin, callsign) : std::nullopt;
        // Tracking is checked first. If acceptance and the cutoff are observed
        // on the same tick, the receiver already owns the tag.
        if (handoff.ShouldStop(now, transferActive, altitude)) {
            if (handoff.acquiredTracking && trackingLocally && !flightPlan.EndTracking()) {
                const auto warning = "Could not release tracking for " + callsign + " after handoff";
                Logger::Warning("{}", warning);
                m_plugin->Error(warning);
            }
            return false;
        }

        if (handoff.initiated) {
            handoff.sawTransfer = handoff.sawTransfer || transferActive;
            return true;
        }

        const auto receiver = m_plugin->ControllerSelect(handoff.receiver.c_str());
        if (!receiver.IsValid() || !receiver.IsController()) return true;

        if (!trackingLocally && !hasTracker && !handoff.acquiredTracking) {
            handoff.acquiredTracking = flightPlan.StartTracking();
            if (!handoff.acquiredTracking) return true;
            flightPlan = m_plugin->FlightPlanSelect(callsign.c_str());
            if (!flightPlan.IsValid() || HasActiveHandoff(flightPlan)) return false;
            trackingLocally = flightPlan.GetTrackingControllerIsMe();
        }
        if (trackingLocally && flightPlan.InitiateHandoff(handoff.receiver.c_str())) {
            handoff.initiated = true;
            if (!handoff.acquiredTracking) return false;
            flightPlan = m_plugin->FlightPlanSelect(callsign.c_str());
            if (!flightPlan.IsValid()) return false;
            handoff.sawTransfer = HasActiveHandoff(flightPlan);
        }
        return true;
    }

    void MessageService::PollFrequencyMessage() const {
        if (!m_pendingFrequencyMessage) return;
        const auto outcome = PrivateMessageSender::PollFrequencySubmission(m_pendingFrequencyMessage->submission);
        if (!outcome) return;
        auto result = m_pendingFrequencyMessage->result;
        const auto context=m_pendingFrequencyMessage->context;
        m_pendingFrequencyMessage.reset();
        result.error = *outcome;
        result.submitted = result.error.empty();
        m_webSocketService->SendCaptured(result,context);
    }

    void MessageService::OnMessages(const std::vector<std::string> &messages) {
        for (const auto &message: messages) {
            HandleMessage(message);
        }
    }

    void MessageService::HandleMessage(const std::string &message) {
        try {
            websocket::protobuf::wire::Envelope envelope;
            if (!websocket::protobuf::ParseEnvelope(message, envelope)) {
                Logger::Warning("Invalid protobuf message ({} bytes)", message.size());
                return;
            }

#define HANDLE_PROTO(caseName, accessor, domainType, handler, typeName) \
            case websocket::protobuf::wire::Envelope::caseName: { \
                if (!m_webSocketService->ShouldProcessServerMessageType(typeName)) return; \
                domainType event; \
                websocket::protobuf::Decode(envelope.accessor(), event); \
                handler(event); \
                break; \
            }

            Logger::Info("Received protobuf event type {}", static_cast<int>(envelope.event_case()));
            switch (envelope.event_case()) {
            HANDLE_PROTO(kSessionInfo, session_info, SessionInfoEvent, HandleSessionInfoEvent, EVENT_SESSION_INFO_NAME)
            HANDLE_PROTO(kMasterInfo, master_info, MasterInfoEvent, HandleMasterInfoEvent, EVENT_MASTER_INFO_NAME)
            HANDLE_PROTO(kRunwayMismatchAlert, runway_mismatch_alert, RunwayMismatchAlertEvent, HandleRunwayMismatchAlertEvent, EVENT_RUNWAY_MISMATCH_ALERT_NAME)
            HANDLE_PROTO(kCdmUpdate, cdm_update, CdmUpdateEvent, HandleCdmUpdateEvent, EVENT_CDM_UPDATE_NAME)
            HANDLE_PROTO(kCdmUpdateBatch, cdm_update_batch, CdmUpdateBatchEvent, HandleCdmUpdateBatchEvent, EVENT_CDM_UPDATE_BATCH_NAME)
            HANDLE_PROTO(kAssignedSquawk, assigned_squawk, AssignedSquawkEvent, HandleAssignedSquawkEvent, EVENT_ASSIGNED_SQUAWK_NAME)
            HANDLE_PROTO(kRequestedAltitude, requested_altitude, RequestedAltitudeEvent, HandleRequestedAltitudeEvent, EVENT_REQUESTED_ALTITUDE_NAME)
            HANDLE_PROTO(kClearedAltitude, cleared_altitude, ClearedAltitudeEvent, HandleClearedAltitudeEvent, EVENT_CLEARED_ALTITUDE_NAME)
            HANDLE_PROTO(kCommunicationType, communication_type, CommunicationTypeEvent, HandleCommunicationTypeEvent, EVENT_COMMUNICATION_TYPE_NAME)
            HANDLE_PROTO(kGroundState, ground_state, GroundStateEvent, HandleGroundStateEvent, EVENT_GROUND_STATE_NAME)
            HANDLE_PROTO(kClearedFlag, cleared_flag, ClearedFlagEvent, HandleClearedFlagEvent, EVENT_CLEARED_FLAG_NAME)
            HANDLE_PROTO(kHeading, heading, HeadingEvent, HandleHeadingEvent, EVENT_HEADING_NAME)
            HANDLE_PROTO(kStand, stand, StandEvent, HandleStandEvent, EVENT_STAND_NAME)
            HANDLE_PROTO(kEobt, eobt, EobtEvent, HandleEobtEvent, EVENT_EOBT_NAME)
            HANDLE_PROTO(kGenerateSquawk, generate_squawk, GenerateSquawkEvent, HandleGenerateSquawkEvent, EVENT_GENERATE_SQUAWK_NAME)
            HANDLE_PROTO(kRoute, route, RouteEvent, HandleRouteEvent, EVENT_ROUTE_NAME)
            HANDLE_PROTO(kRemarks, remarks, RemarksEvent, HandleRemarksEvent, EVENT_REMARKS_NAME)
            HANDLE_PROTO(kAircraftInfo, aircraft_info, AircraftInfoEvent, HandleAircraftInfoEvent, EVENT_AIRCRAFT_INFO_NAME)
            HANDLE_PROTO(kAircraftInfoRemarks, aircraft_info_remarks, AircraftInfoRemarksEvent, HandleAircraftInfoRemarksEvent, EVENT_AIRCRAFT_INFO_REMARKS_NAME)
            HANDLE_PROTO(kSid, sid, SidEvent, HandleSidEvent, EVENT_SID_NAME)
            HANDLE_PROTO(kAircraftRunway, aircraft_runway, AircraftRunwayEvent, HandleAircraftRunwayEvent, EVENT_AIRCRAFT_RUNWAY_NAME)
            HANDLE_PROTO(kCoordinationHandover, coordination_handover, CoordinationHandoverEvent, HandleCoordinationHandoverEvent, EVENT_COORDINATION_HANDOVER_NAME)
            HANDLE_PROTO(kAssumeOnly, assume_only, AssumeOnlyEvent, HandleEsAssumeOnlyEvent, EVENT_ASSUME_ONLY_NAME)
            HANDLE_PROTO(kAssumeAndDrop, assume_and_drop, AssumeAndDropEvent, HandleEsAssumeAndDropEvent, EVENT_ASSUME_AND_DROP_NAME)
            HANDLE_PROTO(kDropTracking, drop_tracking, DropTrackingEvent, HandleEsDropTrackingEvent, EVENT_DROP_TRACKING_NAME)
            HANDLE_PROTO(kBackendSync, backend_sync, BackendSyncEvent, HandleBackendSyncEvent, EVENT_BACKEND_SYNC_NAME)
            HANDLE_PROTO(kCreateFpl, create_fpl, CreateFPLEvent, HandleCreateFPLEvent, EVENT_CREATE_FPL_NAME)
            HANDLE_PROTO(kPdcStateChange, pdc_state_change, PdcStateChangeEvent, HandlePdcStateChangeEvent, EVENT_PDC_STATE_CHANGE_NAME)
            HANDLE_PROTO(kSendPrivateMessage, send_private_message, SendPrivateMessageEvent, HandleSendPrivateMessageEvent, EVENT_SEND_PRIVATE_MESSAGE_NAME)
            HANDLE_PROTO(kSendFrequencyMessage, send_frequency_message, SendFrequencyMessageEvent, HandleSendFrequencyMessageEvent, EVENT_SEND_FREQUENCY_MESSAGE_NAME)
            HANDLE_PROTO(kHold, hold, HoldEvent, HandleHoldEvent, EVENT_HOLD_NAME)
            HANDLE_PROTO(kFsScratchPad, fs_scratch_pad, FsScratchPadEvent, HandleFsScratchPad, EVENT_FS_SCRATCH_PAD_NAME)
            HANDLE_PROTO(kTrackingControllerChanged, tracking_controller_changed, TrackingControllerChangedEvent, HandleTrackingControllerChangedEvent, EVENT_TRACKING_CONTROLLER_CHANGED_NAME)
            case websocket::protobuf::wire::Envelope::kAmanGainLoss:
                // Consumed by AMANGainLossStore, which is registered separately.
                break;
            case websocket::protobuf::wire::Envelope::kRunwayOccupancy:
                // Consumed by RunwayOccupancyShare, which is registered separately.
                break;
            default:
                Logger::Warning("Unsupported server protobuf event type {}", static_cast<int>(envelope.event_case()));
                break;
            }
#undef HANDLE_PROTO

        } catch (const std::exception &e) {
            Logger::Error("Exception handling message: {}", e.what());
        } catch (...) {
            Logger::Error("Unknown exception handling message");
        }
    }

    void MessageService::HandleCdmUpdateEvent(const CdmUpdateEvent &event) const {
        m_flightPlanService->ApplyCdmUpdate(event);
    }

    void MessageService::HandleCdmUpdateBatchEvent(const CdmUpdateBatchEvent &event) const {
        for (const auto& update : event.updates) {
            m_flightPlanService->ApplyCdmUpdate(update);
        }
    }

    void MessageService::HandleSessionInfoEvent(const SessionInfoEvent &event) const {
        auto state = websocket::STATE_SLAVE;
        if (event.role == "master") {
            state = websocket::STATE_MASTER;
        } else if (event.role == "observer") {
            state = websocket::STATE_OBSERVER;
        }
        m_webSocketService->SetSessionState(state);

        // A tracking client may reconcile an active annotation after reconnect.
        // Missing local annotation state is never inferred as a cancellation;
        // an explicitly cached XHOLD remains authoritative and is replayed.
        if (state != websocket::STATE_MASTER) {
            for (auto it = m_plugin->FlightPlanSelectFirst(); it.IsValid(); it = m_plugin->FlightPlanSelectNext(it)) {
                if (m_plugin->IsRelevant(it)) m_flightPlanService->ReplayTrackedHold(it);
            }
        }

        Logger::Debug("Is master: {}", state == websocket::STATE_MASTER);

        if (state != websocket::STATE_MASTER) {
            // Send our runway config so the backend can detect conflicts with the master
            const auto airport = m_webSocketService->CurrentAirport();
            if (!airport.empty()) {
                const auto runwayEvent = RunwayEvent(m_runwayService->GetActiveRunways(airport.c_str()));
                m_webSocketService->SendEvent(runwayEvent);
            }
            return;
        }

        if(m_sourceSnapshot && m_sourceSnapshotBatch==m_webSocketService->DispatchBatch()) {
            auto snapshot=*m_sourceSnapshot;
            const auto airport=m_webSocketService->CurrentAirport();
            snapshot.runways=m_runwayService->GetActiveRunways(airport.c_str());snapshot.sids.clear();
            for(const auto& sid:m_plugin->GetSids(airport)) snapshot.sids.push_back({sid.name,sid.runway});
            m_webSocketService->SendEvent(snapshot);
            m_flightPlanService->ReplayPendingHoldCommands();
            return;
        }
        // Collect physical sources independently of the admitted airport set so
        // later memberships in this batch can safely reuse the same snapshot.
        // SendEvent builds and filters each membership inventory.
        std::vector<Controller> controllers;
        std::vector<Strip> strips;

        for (auto it = m_plugin->ControllerSelectFirst(); it.IsValid(); it = m_plugin->ControllerSelectNext(it)) {
            if (!it.IsController()) continue;
            const auto primaryFrequency = std::format("{:.3f}", it.GetPrimaryFrequency());
            controllers.emplace_back(primaryFrequency, std::string(it.GetCallsign()));
        }

        const auto relevantAirport = m_webSocketService->CurrentAirport();
        for (auto it = m_plugin->FlightPlanSelectFirst(); it.IsValid(); it = m_plugin->FlightPlanSelectNext(it)) {
            if (it.GetSimulated()) continue;;
            const auto flightPlanData = it.GetFlightPlanData();
            m_webSocketService->RememberRunways(it.GetCallsign(),flightPlanData.GetDepartureRwy(),flightPlanData.GetArrivalRwy());

            const auto callsign = std::string(it.GetCallsign());
            const auto remarks = std::string(flightPlanData.GetRemarks());
            const auto radarTarget = m_plugin->RadarTargetSelect(callsign.c_str());
            // Airport filtering happens during fan-out, but a flight plan alone
            // must not introduce a strip with fabricated surveillance data.
            if (!radarTarget.IsValid()) continue;
            const auto radarPosition = radarTarget.GetPosition();
            if (!radarPosition.IsValid()) continue;
            const auto position = radarPosition.GetPosition();
            const auto latitude = position.m_Latitude;
            const auto longitude = position.m_Longitude;
            const auto altitude = radarPosition.GetPressureAltitude();
            const auto squawk = std::string(radarPosition.GetSquawk());
            const auto isArrival = strcmp(it.GetFlightPlanData().GetDestination(), relevantAirport.c_str()) == 0;
            const auto runway = std::string(isArrival
                                                ? it.GetFlightPlanData().GetArrivalRwy()
                                                : it.GetFlightPlanData().GetDepartureRwy());
            const auto controllerAssignedData = it.GetControllerAssignedData();
            const auto holdAnnotation = controllerAssignedData.GetFlightStripAnnotation(flightplan::TOPSKY_HOLD_ANNOTATION);
            const auto hold = flightplan::ParseTopSkyHoldAnnotation(holdAnnotation == nullptr ? "" : holdAnnotation);
            m_flightPlanService->CacheTrackedHold(callsign, hold);
            const auto info = m_flightPlanService->GetSourceFlightPlan(callsign);
            std::string holdEat;
            if (info != nullptr && info->hold == hold.point && info->hold_type == hold.TypeName()) {
                holdEat = info->hold_eat;
            }
            std::string stand;
            if (info != nullptr) {
                stand = info->stand;
            }

            if (stand.empty() && altitude < 1000) {
                if (const auto standPtr = m_standService->GetStandFromFlightPlan(it, radarTarget); standPtr != nullptr) {
                    stand = standPtr->GetName();
                    m_flightPlanService->SetStand(callsign, stand);
                }
            }

            strips.push_back({
                callsign,
                std::string(flightPlanData.GetOrigin()),
                std::string(flightPlanData.GetDestination()),
                std::string(flightPlanData.GetAlternate()),
                std::string(flightPlanData.GetRoute()),
                remarks,
                runway,
                squawk,
                std::string(controllerAssignedData.GetSquawk()),
                std::string(flightPlanData.GetSidName()),
                std::string(flightPlanData.GetStarName()),
                it.GetClearenceFlag(),
                std::string(it.GetGroundState()),
                controllerAssignedData.GetClearedAltitude(),
                flightPlanData.GetFinalAltitude(),
                controllerAssignedData.GetAssignedHeading(),
                std::string(flightPlanData.GetAircraftInfo()),
                {flightPlanData.GetAircraftWtc()},
                m_flightPlanService->ResolveSpokenCallsign(callsign, remarks),
                Position{
                    latitude, longitude, altitude
                },
                stand,
                flightplan::FlightPlanService::ResolveCommunicationType(flightPlanData.GetCommunicationType(), controllerAssignedData.GetCommunicationType()),
                flightPlanData.GetCapibilities() == 0 ? "?" : std::string {flightPlanData.GetCapibilities()},
                std::string(flightPlanData.GetEstimatedDepartureTime()),
                flightplan::FlightPlanService::GetEstimatedLandingTime(it),
                std::string(it.GetTrackingControllerCallsign()),
                {flightPlanData.GetEngineType()},
                true,
                it.GetTrackingControllerIsMe() ? hold.point : "",
                it.GetTrackingControllerIsMe() ? hold.TypeName() : "",
                it.GetTrackingControllerIsMe() ? holdEat : "",
                it.GetTrackingControllerIsMe(),
                flightplan::FlightPlanService::FiledEnrouteDuration(flightPlanData.GetEnrouteHours(), flightPlanData.GetEnrouteMinutes()),
                std::string(flightPlanData.GetPlanType())
            });
        }

        // Include no-FP (VFR) aircraft in range. FlightPlanSelectFirst only yields aircraft with a
        // correlated flight plan, so no-FP radar targets must be iterated separately. Without this,
        // the backend never receives a strip_update for them and every subsequent position event
        // is silently dropped with "strip does not exist".
        for (auto rt = m_plugin->RadarTargetSelectFirst(); rt.IsValid(); rt = m_plugin->RadarTargetSelectNext(rt)) {
            const auto callsign = std::string(rt.GetCallsign());
            // Skip any aircraft with a live FP — those are handled by the FlightPlanSelectFirst loop above.
            const auto rtFp = m_plugin->FlightPlanSelect(callsign.c_str());
            if (rtFp.IsValid()) continue;

            const auto position = rt.GetPosition();
            if (!position.IsValid()) continue;

            const auto pos = position.GetPosition();
            const auto info = m_flightPlanService->GetSourceFlightPlan(callsign);
            std::string stand;
            if (info != nullptr && !info->stand.empty()) {
                stand = info->stand;
            } else if (position.GetPressureAltitude() < 1000) {
                if (const auto s = m_standService->GetStand(pos); s != nullptr) {
                    stand = s->GetName();
                    m_flightPlanService->SetStand(callsign, stand);
                }
            }

            strips.push_back({
                callsign,
                "", "",  // origin, destination — unknown for VFR
                "", "", "", "",  // alternate, route, remarks, runway
                std::string(position.GetSquawk()), "", "", "",  // squawk, assigned_squawk, sid, star
                false, "",   // cleared, ground_state
                0, 0, 0,    // cleared_altitude, requested_altitude, heading
                "", "", "", // aircraft_type, aircraft_category, spoken_callsign
                Position{pos.m_Latitude, pos.m_Longitude, position.GetPressureAltitude()},
                stand,
                "", "", "",  // communication_type, capabilities, eobt
                "",          // eldt
                "",          // tracking_controller
                "",          // engine_type
                false        // has_fp — no flight plan received
            });
        }

        const auto syncEvent = SyncEvent(strips, controllers, m_runwayService->GetActiveRunways(relevantAirport.c_str()), [&] {
            std::vector<SidEntry> sidEntries;
            for (const auto& sid : m_plugin->GetSids(relevantAirport)) {
                sidEntries.push_back(SidEntry{sid.name, sid.runway});
            }
            return sidEntries;
        }());
        m_sourceSnapshot=syncEvent;m_sourceSnapshotBatch=m_webSocketService->DispatchBatch();
        m_webSocketService->SendEvent(syncEvent);
        // Create/update strips before replaying holds: a reconnect may attach
        // to a new session whose backend has no aircraft records yet. The
        // master reports known holds even when nobody owns playback traffic.
        m_flightPlanService->ReplayPendingHoldCommands();
    }

    void MessageService::HandleAssignedSquawkEvent(const AssignedSquawkEvent &event) const {
        const auto fp = m_plugin->FlightPlanSelect(event.callsign.c_str());
        if (!fp.IsValid()) return;
        if (!fp.GetControllerAssignedData().SetSquawk(event.squawk.c_str())) {
            Logger::Warning("Failed to set squawk {} for {}", event.squawk, event.callsign);
        }
    }

    void MessageService::HandleMasterInfoEvent(const MasterInfoEvent &event) const {
        m_webSocketService->SetMasterCallsign(event.master_callsign);
    }

    void MessageService::HandleRunwayMismatchAlertEvent(const RunwayMismatchAlertEvent &event) const {
        m_plugin->Error(std::format(
            "Runway mismatch vs FS Master {}. Reconfigure EuroScope. Expected DEP {} / ARR {}; current DEP {} / ARR {}.",
            event.master_callsign.empty() ? "(unknown)" : event.master_callsign,
            JoinRunways(event.expected_departure),
            JoinRunways(event.expected_arrival),
            JoinRunways(event.current_departure),
            JoinRunways(event.current_arrival)
        ));
    }

    void MessageService::HandleRequestedAltitudeEvent(const RequestedAltitudeEvent &event) const {
        const auto fp = m_plugin->FlightPlanSelect(event.callsign.c_str());
        if (!fp.IsValid()) return;
        if (!fp.GetControllerAssignedData().SetFinalAltitude(event.altitude)) {
            Logger::Warning("Failed to set request altitude {} for {}", event.altitude, event.callsign);
        }
    }

    void MessageService::HandleClearedAltitudeEvent(const ClearedAltitudeEvent &event) const {
        const auto fp = m_plugin->FlightPlanSelect(event.callsign.c_str());
        if (!fp.IsValid()) return;
        if (!fp.GetControllerAssignedData().SetClearedAltitude(event.altitude)) {
            Logger::Warning("Failed to set cleared altitude {} for {}", event.altitude, event.callsign);
        }
    }

    void MessageService::HandleCommunicationTypeEvent(const CommunicationTypeEvent &event) const {
        const auto fp = m_plugin->FlightPlanSelect(event.callsign.c_str());
        if (!fp.IsValid()) return;
        if (event.communication_type.empty()) return;
        if (!fp.GetControllerAssignedData().SetCommunicationType(event.communication_type[0])) {
            Logger::Warning("Failed to set communication type {} for {}", event.communication_type, event.callsign);
        }
    }

    void MessageService::HandleGroundStateEvent(const GroundStateEvent &event) const {
        m_plugin->UpdateViaScratchPad(event.callsign.c_str(), event.ground_state.c_str());
    }

    void MessageService::HandleClearedFlagEvent(const ClearedFlagEvent &event) const {
        const auto* trackedPlan = m_flightPlanService->GetFlightPlan(event.callsign);
        if (!ShouldMirrorClearedFlagToEuroScope(trackedPlan, event.cleared)) {
            return;
        }
        m_plugin->SetClearenceFlag(event.callsign, event.cleared);
    }

    void MessageService::HandleHeadingEvent(const HeadingEvent &event) const {
        const auto fp = m_plugin->FlightPlanSelect(event.callsign.c_str());
        if (!fp.IsValid()) return;
        if (!fp.GetControllerAssignedData().SetAssignedHeading(event.heading)) {
            Logger::Warning("Failed to set assigned heading {} for {}", event.heading, event.callsign);
        }
    }

    void MessageService::HandleStandEvent(const StandEvent &event) const {
        m_plugin->SetArrivalStand(event.callsign.c_str(), event.stand);
    }

    void MessageService::HandleEobtEvent(const EobtEvent &event) const {
        const auto fp = m_plugin->FlightPlanSelect(event.callsign.c_str());
        if (!fp.IsValid()) return;
        if (!fp.GetFlightPlanData().SetEstimatedDepartureTime(event.eobt.c_str())) {
            Logger::Warning("Failed to set EOBT {} for {}", event.eobt, event.callsign);
            return;
        }
        if (!fp.GetFlightPlanData().AmendFlightPlan()) {
            Logger::Warning("Failed to amend flight plan {} after EOBT update", event.callsign);
        }
    }

    void MessageService::HandleGenerateSquawkEvent(const GenerateSquawkEvent &event) const {
        const auto fp = m_plugin->FlightPlanSelect(event.callsign.c_str());
        // Automatic requests are routed to the active Delivery client, which
        // can have the flight plan before it has a radar target in range.
        // TopSky generates the squawk from the callsign, so a valid flight plan
        // is sufficient and avoids dropping the one-shot request on spawn.
        if (!fp.IsValid()) return;
        m_plugin->AddNeedsSquawk(std::string(fp.GetCallsign()));
    }

    void MessageService::HandleRouteEvent(const RouteEvent &event) const {
        const auto fp = m_plugin->FlightPlanSelect(event.callsign.c_str());
        if (!fp.IsValid()) return;
        if (!fp.GetFlightPlanData().SetRoute(event.route.c_str())) {
            Logger::Warning("Failed to set route '{}' for {}", event.route, event.callsign);
        }
        if (!fp.GetFlightPlanData().AmendFlightPlan()) {
            Logger::Warning("Failed to amend flight plan {}", event.callsign);
        }
    }

    void MessageService::HandleRemarksEvent(const RemarksEvent &event) const {
        const auto fp = m_plugin->FlightPlanSelect(event.callsign.c_str());
        if (!fp.IsValid()) return;
        if (!fp.GetFlightPlanData().SetRemarks(event.remarks.c_str())) {
            Logger::Warning("Failed to set remarks '{}' for {}", event.remarks, event.callsign);
        }
        if (!fp.GetFlightPlanData().AmendFlightPlan()) {
            Logger::Warning("Failed to amend flight plan {}", event.callsign);
        }
    }

    void MessageService::HandleAircraftInfoEvent(const AircraftInfoEvent &event) const {
        const auto fp = m_plugin->FlightPlanSelect(event.callsign.c_str());
        if (!fp.IsValid()) return;
        if (!fp.GetFlightPlanData().SetAircraftInfo(event.aircraft_type.c_str())) {
            Logger::Warning("Failed to set aircraft info '{}' for {}", event.aircraft_type, event.callsign);
        }
        if (!fp.GetFlightPlanData().AmendFlightPlan()) {
            Logger::Warning("Failed to amend flight plan {}", event.callsign);
        }
    }

    void MessageService::HandleAircraftInfoRemarksEvent(const AircraftInfoRemarksEvent &event) const {
        const auto fp = m_plugin->FlightPlanSelect(event.callsign.c_str());
        if (!fp.IsValid()) return;
        if (!fp.GetFlightPlanData().SetAircraftInfo(event.aircraft_type.c_str())) {
            Logger::Warning("Failed to set aircraft info '{}' for {}", event.aircraft_type, event.callsign);
        }
        if (!fp.GetFlightPlanData().SetRemarks(event.remarks.c_str())) {
            Logger::Warning("Failed to set remarks '{}' for {}", event.remarks, event.callsign);
        }
        if (!fp.GetFlightPlanData().AmendFlightPlan()) {
            Logger::Warning("Failed to amend flight plan {}", event.callsign);
        }
    }

    void MessageService::HandleSidEvent(const SidEvent &event) const {
        const auto fp = m_plugin->FlightPlanSelect(event.callsign.c_str());
        if (!fp.IsValid()) return;
        auto route = std::string(fp.GetFlightPlanData().GetRoute());
        m_routeService->SetSid(route, event.sid, m_webSocketService->CurrentAirport());
        if (route.empty()) return;
        if (!fp.GetFlightPlanData().SetRoute(route.c_str())) {
            Logger::Warning("Failed to set route '{}' for {}", route, event.callsign);
        }
        if (!fp.GetFlightPlanData().AmendFlightPlan()) {
            Logger::Warning("Failed to amend flight plan {}", event.callsign);
        }
    }

    void MessageService::HandleAircraftRunwayEvent(const AircraftRunwayEvent &event) const {
        const auto fp = m_plugin->FlightPlanSelect(event.callsign.c_str());
        if (!fp.IsValid()) return;
        // TODO: We only handle departures for now
        const auto airport = m_webSocketService->CurrentAirport();
        if (_stricmp(fp.GetFlightPlanData().GetOrigin(), airport.c_str()) != 0) return;
        auto route = std::string(fp.GetFlightPlanData().GetRoute());
        m_routeService->SetDepartureRunway(route, event.runway, airport);
        if (route.empty()) return;
        if (!fp.GetFlightPlanData().SetRoute(route.c_str())) {
            Logger::Warning("Failed to set route '{}' for {}", route, event.callsign);
        }
        if (!fp.GetFlightPlanData().AmendFlightPlan()) {
            Logger::Warning("Failed to amend flight plan {}", event.callsign);
        }

    }

    void MessageService::HandleEsAssumeOnlyEvent(const AssumeOnlyEvent &event) const {
        auto fp = m_plugin->FlightPlanSelect(event.callsign.c_str());
        if (!fp.IsValid()) {
            Logger::Warning("Failed to find flight plan {} for assume_only", event.callsign);
            return;
        }

        if (fp.GetState() != EuroScopePlugIn::FLIGHT_PLAN_STATE_TRANSFER_TO_ME_INITIATED) {
            Logger::Warning("Flight plan {} is not in state TRANSFER_TO_ME_INITIATED for assume_only", event.callsign);
        }

        fp.AcceptHandoff();
    }

    void MessageService::HandleEsAssumeAndDropEvent(const AssumeAndDropEvent &event) {
        HandleEsAssumeOnlyEvent(AssumeOnlyEvent{event.callsign});
        HandleEsDropTrackingEvent(DropTrackingEvent{event.callsign});
    }

    void MessageService::HandleEsDropTrackingEvent(const DropTrackingEvent &event) {
        auto fp = m_plugin->FlightPlanSelect(event.callsign.c_str());
        if (!fp.IsValid()) {
            Logger::Warning("Failed to find flight plan {} for drop_tracking", event.callsign);
            return;
        }

        if (fp.EndTracking()) {
            m_pendingHandoffs.erase(event.callsign);
        } else {
            Logger::Warning("Failed to end tracking {} for drop_tracking", event.callsign);
        }
    }

    void MessageService::HandleCoordinationHandoverEvent(const CoordinationHandoverEvent &event) {
        if (event.callsign.empty() || event.target_callsign.empty() || m_pendingHandoffs.contains(event.callsign)) return;

        const auto authority = m_webSocketService->CaptureCommandAuthority();
        if (!authority) return;

        const auto flightPlan = m_plugin->FlightPlanSelect(event.callsign.c_str());
        if (!flightPlan.IsValid() || HasActiveHandoff(flightPlan)) return;

        m_pendingHandoffs.emplace(event.callsign, PendingHandoff{
            event.target_callsign, *authority, PendingHandoff::Clock::now() + std::chrono::seconds(10)
        });
    }

    void MessageService::HandleBackendSyncEvent(const BackendSyncEvent &event) const {
        // Geography belongs to this membership; source filtering has already been
        // updated by WebSocketService immediately before dispatch.
        for (const auto& strip : event.strips) {
            m_flightPlanService->ApplyFsScratchPad(strip.callsign, strip.fs_scratch_pad);
        }


        const auto relevantAirport = m_webSocketService->CurrentAirport();
        for (const auto &strip : event.strips) {
            const auto fp = m_plugin->FlightPlanSelect(strip.callsign.c_str());
            if (!fp.IsValid()) {
                Logger::Warning("BackendSync: flight plan not found for {}", strip.callsign);
                continue;
            }

            if (!strip.assigned_squawk.empty()) {
                if (!fp.GetControllerAssignedData().SetSquawk(strip.assigned_squawk.c_str())) {
                    Logger::Warning("BackendSync: failed to set squawk {} for {}", strip.assigned_squawk, strip.callsign);
                }
            }

            if (!strip.pdc_state.empty() || !strip.pdc_request_remarks.empty()) {
                m_flightPlanService->ApplyPdcStateChange(strip.callsign, strip.pdc_state, strip.pdc_request_remarks);
            }

            const auto* trackedPlan = m_flightPlanService->GetFlightPlan(strip.callsign);
            if (ShouldMirrorClearedFlagToEuroScope(trackedPlan, strip.cleared)) {
                m_plugin->SetClearenceFlag(strip.callsign, strip.cleared);
            } else if (fp.GetClearenceFlag()) {
                m_plugin->SetClearenceFlag(strip.callsign, false);
            }

            if (!strip.ground_state.empty()) {
                m_plugin->UpdateViaScratchPad(strip.callsign.c_str(), strip.ground_state.c_str());
            }

            if (!strip.stand.empty()) {
                const auto destination = std::string(fp.GetFlightPlanData().GetDestination());
                if (destination == relevantAirport) {
                    m_plugin->SetArrivalStand(strip.callsign.c_str(), strip.stand);
                }
            }

            m_flightPlanService->ApplyBackendSyncCdm(strip.callsign, strip.cdm);
            m_flightPlanService->ApplyBackendSyncHold(
                strip.callsign, strip.hold, strip.hold_type, strip.hold_eat);
        }
    }

void MessageService::HandlePdcStateChangeEvent(const PdcStateChangeEvent &event) const {
        Logger::Info("PDC state change for {}: {}", event.callsign, event.state);
        m_flightPlanService->ApplyPdcStateChange(event.callsign, event.state, event.pdc_request_remarks);
    }

    void MessageService::HandleSendPrivateMessageEvent(const SendPrivateMessageEvent &event) const {
        // Settle any frequency command before another message can reuse the input.
        PollFrequencyMessage();
        PrivateMessageResultEvent result;
        result.request_id = event.request_id;
        result.callsign = event.callsign;
        result.error = PrivateMessageSender::QueuePrivateMessage(event.callsign, event.message);
        if (event.request_id.empty()) {
            if (!result.error.empty()) Logger::Warning("Private message to {} failed: {}", event.callsign, result.error);
            return;
        }
        result.queued = result.error.empty();
        m_webSocketService->SendCaptured(result, m_webSocketService->CaptureContext());
    }

    void MessageService::HandleSendFrequencyMessageEvent(const SendFrequencyMessageEvent& event) const {
        FrequencyMessageResultEvent result;
        result.request_id = event.request_id;
        result.callsign = event.callsign;
        result.applied_actions = event.applied_actions;
        if (m_pendingFrequencyMessage) {
            result.error = "Another frequency message is awaiting EuroScope confirmation";
            m_webSocketService->SendEvent(result);
            return;
        }
        PendingFrequencySubmission submission;
        result.error = PrivateMessageSender::SendFrequencyMessage(*m_plugin, event.callsign, event.message, m_plugin->GetFrequencyMessageKey(), event.primary_frequency, submission);
        if (!result.error.empty()) {
            m_webSocketService->SendEvent(result);
            return;
        }
        m_pendingFrequencyMessage = PendingFrequencyMessage{submission, result,m_webSocketService->CaptureContext()};
    }

    void MessageService::HandleTrackingControllerChangedEvent(const TrackingControllerChangedEvent& event) const {
        auto flightPlan = m_plugin->FlightPlanSelect(event.callsign.c_str());
        if (!flightPlan.IsValid() || !m_plugin->IsRelevant(flightPlan)) return;
        // Never replay against a confirmation of another controller's ownership.
        if (_stricmp(flightPlan.GetTrackingControllerCallsign(), event.tracking_controller.c_str()) != 0) return;
        m_flightPlanService->ReplayTrackedHold(flightPlan);

        // All operational clients retain the last authoritative EAT. Apply it
        // now that this client has become the tracker; HOLD_EAT is transient
        // and is not carried into this local TopSky holding list by ownership.
        const auto cached = m_flightPlanService->GetFlightPlan(event.callsign);
        if (cached != nullptr && cached->backend_hold_eat_replay.has_value()) {
            const auto& replay = *cached->backend_hold_eat_replay;
            WriteTopSkyHoldEat(flightPlan, HoldEvent{event.callsign, replay.hold, replay.hold_type, replay.eat});
        }
    }

    void MessageService::HandleHoldEvent(const HoldEvent &event) const {
        // Retain the authoritative value on every operational client. The
        // client that later becomes tracker can then populate its own TopSky
        // holding list without waiting for another AMAN calculation change.
        m_flightPlanService->CacheBackendHoldEatReplay(event.callsign, event.hold, event.hold_type, event.hold_eat);

        auto flightPlan = m_plugin->FlightPlanSelect(event.callsign.c_str());
        if (!flightPlan.IsValid()) return;
        WriteTopSkyHoldEat(flightPlan, event);
    }

    void MessageService::WriteTopSkyHoldEat(EuroScopePlugIn::CFlightPlan flightPlan, const HoldEvent& event) const {
        if (!flightPlan.IsValid() || !flightPlan.GetTrackingControllerIsMe()) return;

        auto controllerData = flightPlan.GetControllerAssignedData();
        const auto annotation = controllerData.GetFlightStripAnnotation(flightplan::TOPSKY_HOLD_ANNOTATION);
        const auto current = m_flightPlanService->ResolveHoldForEat(
            event.callsign, flightplan::ParseTopSkyHoldAnnotation(annotation == nullptr ? "" : annotation));
        const auto command = flightplan::BuildTopSkyHoldEatCommand(
            current, event.hold, event.hold_type, event.hold_eat);
        if (command.empty()) return;

        // Observed backend/TopSky state does not prove that this local TopSky
        // instance received the transient command. Always apply a server replay
        // after validating the live hold.
        Logger::Debug("Writing TopSky EAT for {}: {}", event.callsign, command);
        m_plugin->UpdateViaScratchPad(event.callsign.c_str(), command.c_str());
    }

    void MessageService::HandleFsScratchPad(const FsScratchPadEvent& event) const {
        m_flightPlanService->ApplyFsScratchPad(event.callsign, event.text);
    }

    bool MessageService::SendFsScratchPad(const std::string& callsign, const std::string& text) const {
        if (!m_webSocketService->IsConnected() || m_plugin->GetConnectionState().observer || text.size() > 15 ||
            text.find_first_of("\r\n") != std::string::npos) return false;
        m_webSocketService->SendEvent(FsScratchPadEvent(callsign, text));
        return true;
    }

    bool MessageService::SendCdmTobtUpdate(const std::string& callsign, const std::string& tobt) const {
        if (!m_webSocketService->IsConnected()) return false;
        m_webSocketService->SendEvent(CdmTobtUpdateEvent(callsign, tobt));
        return true;
    }

    bool MessageService::SendCdmAsrtToggle(const std::string& callsign, const std::string& asrt) const {
        if (!m_webSocketService->IsConnected()) return false;
        m_webSocketService->SendEvent(CdmAsrtToggleEvent(callsign, asrt));
        return true;
    }

    bool MessageService::SendCdmTsacUpdate(const std::string& callsign, const std::string& tsac) const {
        if (!m_webSocketService->IsConnected()) return false;
        m_webSocketService->SendEvent(CdmTsacUpdateEvent(callsign, tsac));
        return true;
    }

    bool MessageService::SendCdmDeiceUpdate(const std::string& callsign, const std::string& deiceType) const {
        if (!m_webSocketService->IsConnected()) return false;
        m_webSocketService->SendEvent(CdmDeiceUpdateEvent(callsign, deiceType));
        return true;
    }

    bool MessageService::SendCdmManualCtot(const std::string& callsign, const std::string& ctot) const {
        if (!m_webSocketService->IsConnected()) return false;
        m_webSocketService->SendEvent(CdmManualCtotEvent(callsign, ctot));
        return true;
    }

    bool MessageService::SendCdmCtotRemove(const std::string& callsign) const {
        if (!m_webSocketService->IsConnected()) return false;
        m_webSocketService->SendEvent(CdmCtotRemoveEvent(callsign));
        return true;
    }

    bool MessageService::SendCdmReady(const std::string& callsign) const {
        if (!m_webSocketService->IsConnected()) return false;
        m_webSocketService->SendEvent(CdmReadyEvent(callsign));
        return true;
    }

    void MessageService::HandleCreateFPLEvent(const CreateFPLEvent &event) const {
        const auto fp = m_plugin->FlightPlanSelect(event.callsign.c_str());
        if (!fp.IsValid()) {
            Logger::Warning("create_fpl: flight plan not found for {}", event.callsign);
            return;
        }

        const auto airport = m_webSocketService->CurrentAirport();
        auto fpData = fp.GetFlightPlanData();

        if (!event.origin.empty()) {
            if (!fpData.SetOrigin(event.origin.c_str())) {
                Logger::Warning("create_fpl: failed to set origin {} for {}", event.origin, event.callsign);
            }
        }

        // Set flight rules: "I" for IFR (fpl_type empty), "V" for VFR
        const auto planType = event.fpl_type.empty() ? "I" : "V";
        if (!fpData.SetPlanType(planType)) {
            Logger::Warning("create_fpl: failed to set plan type {} for {}", planType, event.callsign);
        }

        if (!event.destination.empty()) {
            if (!fpData.SetDestination(event.destination.c_str())) {
                Logger::Warning("create_fpl: failed to set destination {} for {}", event.destination, event.callsign);
            }
        }

        if (!event.eobt.empty()) {
            if (!fpData.SetEstimatedDepartureTime(event.eobt.c_str())) {
                Logger::Warning("create_fpl: failed to set EOBT {} for {}", event.eobt, event.callsign);
            }
        }

        if (!event.aircraft_type.empty()) {
            if (!fpData.SetAircraftInfo(event.aircraft_type.c_str())) {
                Logger::Warning("create_fpl: failed to set aircraft type {} for {}", event.aircraft_type, event.callsign);
            }
        }

        if (!event.remarks.empty()) {
            if (!fpData.SetRemarks(event.remarks.c_str())) {
                Logger::Warning("create_fpl: failed to set remarks for {}", event.callsign);
            }
        }

        // Build route: start from the event route, then inject SID and departure runway
        auto route = event.route.empty() ? std::string(fpData.GetRoute()) : event.route;

        if (!event.sid.empty()) {
            m_routeService->SetSid(route, event.sid, airport);
        }

        if (!event.runway.empty()) {
            m_routeService->SetDepartureRunway(route, event.runway, airport);
        }

        if (!route.empty()) {
            if (!fpData.SetRoute(route.c_str())) {
                Logger::Warning("create_fpl: failed to set route for {}", event.callsign);
            }
        }

        if (!fpData.AmendFlightPlan()) {
            Logger::Warning("create_fpl: failed to amend flight plan for {}", event.callsign);
        }

        // Set controller-assigned data after amending the flight plan
        if (!event.assigned_squawk.empty()) {
            if (!fp.GetControllerAssignedData().SetSquawk(event.assigned_squawk.c_str())) {
                Logger::Warning("create_fpl: failed to set squawk {} for {}", event.assigned_squawk, event.callsign);
            }
        }

        if (event.requested_altitude > 0) {
            if (!fp.GetControllerAssignedData().SetFinalAltitude(event.requested_altitude)) {
                Logger::Warning("create_fpl: failed to set requested altitude {} for {}", event.requested_altitude, event.callsign);
            }
        }
    }
}
