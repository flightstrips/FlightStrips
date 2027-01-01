#include <format>
#include <cctype>
#include "FlightStripsPlugin.h"
#include "AirportResolution.h"
#include "VisibleControllers.h"

#include "Logger.hpp"
#include "bootstrap/Container.h"
#include "graphics/InfoScreen.h"
#include "vacs/VacsService.h"
#include "tag_items/VacsNextSectorHandler.h"
#include "handlers/FlightPlanEventHandlers.h"
#include "messages/MessageService.h"
#include "runway/RunwayService.h"
#include "websocket/Events.h"
#include "websocket/WebSocketService.h"

using namespace EuroScopePlugIn;

namespace FlightStrips {
    namespace {
        constexpr int kWindowProbeMaxAttempts = 20;
        constexpr int kWindowProbeMaxDepth = 8;
        constexpr int kWindowProbeMaxNodes = 512;

        auto QuoteWindowText(std::string text) -> std::string {
            for (char& ch : text) {
                if (ch == '\r' || ch == '\n' || ch == '\t') {
                    ch = ' ';
                }
            }

            if (text.size() > 120) {
                text.resize(117);
                text += "...";
            }

            return text;
        }

        auto ReadWindowText(HWND hwnd) -> std::string {
            const int textLength = GetWindowTextLengthA(hwnd);
            if (textLength <= 0) {
                return "";
            }

            std::string text(static_cast<size_t>(textLength) + 1, '\0');
            const int copied = GetWindowTextA(hwnd, text.data(), textLength + 1);
            if (copied <= 0) {
                return "";
            }

            text.resize(static_cast<size_t>(copied));
            return QuoteWindowText(text);
        }

        auto ReadWindowClass(HWND hwnd) -> std::string {
            char className[256] = {};
            const int copied = GetClassNameA(hwnd, className, static_cast<int>(std::size(className)));
            if (copied <= 0) {
                return "";
            }

            return {className, static_cast<size_t>(copied)};
        }

        void LogWindowTree(HWND hwnd, const int depth, int& visitedCount) {
            if (hwnd == nullptr || visitedCount >= kWindowProbeMaxNodes || depth > kWindowProbeMaxDepth) {
                return;
            }

            ++visitedCount;

            RECT rect = {};
            GetWindowRect(hwnd, &rect);

            Logger::Info(
                "WindowProbe depth={} hwnd=0x{:08X} parent=0x{:08X} class='{}' text='{}' id={} visible={} enabled={} style=0x{:08X} exStyle=0x{:08X} rect=[{},{},{},{}]",
                depth,
                static_cast<unsigned int>(reinterpret_cast<uintptr_t>(hwnd)),
                static_cast<unsigned int>(reinterpret_cast<uintptr_t>(GetParent(hwnd))),
                ReadWindowClass(hwnd),
                ReadWindowText(hwnd),
                GetDlgCtrlID(hwnd),
                IsWindowVisible(hwnd) ? 1 : 0,
                IsWindowEnabled(hwnd) ? 1 : 0,
                static_cast<unsigned int>(GetWindowLongPtr(hwnd, GWL_STYLE)),
                static_cast<unsigned int>(GetWindowLongPtr(hwnd, GWL_EXSTYLE)),
                rect.left,
                rect.top,
                rect.right,
                rect.bottom
            );

            HWND child = FindWindowExA(hwnd, nullptr, nullptr, nullptr);
            while (child != nullptr && visitedCount < kWindowProbeMaxNodes) {
                LogWindowTree(child, depth + 1, visitedCount);
                child = FindWindowExA(hwnd, child, nullptr, nullptr);
            }
        }

        struct WindowProbeContext {
            DWORD processId;
            int matchedTopLevelWindows = 0;
            int visitedWindows = 0;
        };

        BOOL CALLBACK LogProcessWindowsProc(HWND hwnd, LPARAM lParam) {
            auto* context = reinterpret_cast<WindowProbeContext*>(lParam);

            DWORD windowProcessId = 0;
            GetWindowThreadProcessId(hwnd, &windowProcessId);
            if (windowProcessId != context->processId) {
                return TRUE;
            }

            ++context->matchedTopLevelWindows;
            LogWindowTree(hwnd, 0, context->visitedWindows);
            return context->visitedWindows < kWindowProbeMaxNodes ? TRUE : FALSE;
        }

        auto CurrentUtcHHMM() -> std::string {
            time_t rawtime;
            tm ptm;
            time(&rawtime);
            gmtime_s(&ptm, &rawtime);
            return std::format("{:0>2}{:0>2}", ptm.tm_hour, ptm.tm_min);
        }

        bool EqualsIgnoreCase(const std::string& lhs, const char* rhs) {
            return _stricmp(lhs.c_str(), rhs) == 0;
        }

        auto UppercaseCopy(std::string value) -> std::string {
            for (char& c : value) {
                c = static_cast<char>(std::toupper(static_cast<unsigned char>(c)));
            }
            return value;
        }

        auto DescribeAirportFallbackPoints(const std::vector<configuration::AirportFallbackPoint>& airports) -> std::string {
            if (airports.empty()) {
                return "none";
            }

            std::string summary;
            for (size_t i = 0; i < airports.size(); i++) {
                if (i > 0) {
                    summary += ", ";
                }

                summary += std::format("{}({:.4f},{:.4f})", airports[i].airport, airports[i].latitude, airports[i].longitude);
            }

            return summary;
        }
    }

    FlightStripsPlugin::FlightStripsPlugin(
        const std::shared_ptr<handlers::FlightPlanEventHandlers> &mFlightPlanEventHandlerCollection,
        const std::shared_ptr<handlers::FlightPlanEventHandlers> &mUnfilteredFlightPlanEventHandlers,
        const std::shared_ptr<handlers::RadarTargetEventHandlers> &mRadarTargetEventHandlers,
        const std::shared_ptr<handlers::RadarTargetEventHandlers> &mUnfilteredRadarTargetEventHandlers,
        const std::shared_ptr<handlers::ControllerEventHandlers> &mControllerEventHandlers,
        const std::shared_ptr<handlers::TimedEventHandlers> &mTimedEventHandlers,
        const std::shared_ptr<handlers::AirportRunwaysChangedEventHandlers> &mAirportRunwaysChangedEventHandlers,
        const std::weak_ptr<Container> &mContainer,
        const std::shared_ptr<configuration::AppConfig> &mAppConfig,
        const std::shared_ptr<TagItems::TagItemHandlers> &mTagItemHandlers)
        : CPlugIn(COMPATIBILITY_CODE, PLUGIN_NAME, PLUGIN_VERSION, PLUGIN_AUTHOR, PLUGIN_COPYRIGHT),
          m_flightPlanEventHandlerCollection(mFlightPlanEventHandlerCollection),
          m_unfilteredFlightPlanEventHandlers(mUnfilteredFlightPlanEventHandlers),
          m_radarTargetEventHandlers(mRadarTargetEventHandlers),
          m_unfilteredRadarTargetEventHandlers(mUnfilteredRadarTargetEventHandlers),
          m_controllerEventHandlerCollection(mControllerEventHandlers),
          m_timedEventHandlers(mTimedEventHandlers),
          m_airportRunwayChangedEventHandlers(mAirportRunwaysChangedEventHandlers),
          m_appConfig(mAppConfig),
          m_tagItemHandlers(mTagItemHandlers),
          m_container(mContainer) {
        if (const auto container = m_container.lock(); container && container->userConfig) {
            m_connectionState.prefer_sweatbox = container->userConfig->GetPreferSweatboxSession();
        }

        RegisterTagItemType("DE-ICE", TAG_ITEM_DEICING_DESIGNATOR);
        RegisterTagItemType("EOBT", TAG_ITEM_CDM_EOBT);
        RegisterTagItemType("E/TOBT", TAG_ITEM_CDM_E_TOBT);
        RegisterTagItemType("E", TAG_ITEM_CDM_PHASE);
        RegisterTagItemType("TOBT", TAG_ITEM_CDM_TOBT);
        RegisterTagItemType("TSAT", TAG_ITEM_CDM_TSAT);
        RegisterTagItemType("TSAT/TOBT-DIFF", TAG_ITEM_CDM_TSAT_TOBT_DIFF);
        RegisterTagItemType("TTG", TAG_ITEM_CDM_TTG);
        RegisterTagItemType("TTOT", TAG_ITEM_CDM_TTOT);
        RegisterTagItemType("CTOT", TAG_ITEM_CDM_CTOT);
        RegisterTagItemType("Flow Message", TAG_ITEM_CDM_FLOW_MESSAGE);
        RegisterTagItemType("Network Sts", TAG_ITEM_CDM_NETWORK_STATUS);
        RegisterTagItemType("STATUS", TAG_ITEM_CDM_STATUS);
        RegisterTagItemType("TOBT Confirmed by", TAG_ITEM_CDM_TOBT_CONFIRMED_BY);
        RegisterTagItemType("ASRT", TAG_ITEM_CDM_ASRT);
        RegisterTagItemType("RDY", TAG_ITEM_CDM_READY_STARTUP);
        RegisterTagItemType("TSAC", TAG_ITEM_CDM_TSAC);
        RegisterTagItemType("ASAT", TAG_ITEM_CDM_ASAT);
        RegisterTagItemType("AMAN G/L", TAG_ITEM_AMAN_GAIN_LOSS);
        RegisterTagItemType("EAT", TAG_ITEM_EAT);
        RegisterTagItemType("FS scratch pad", TAG_ITEM_FS_SCRATCH_PAD);
        RegisterTagItemFunction("Edit FS scratch pad", TAG_FUNC_EDIT_FS_SCRATCH_PAD);
        RegisterTagItemType("VACS next sector", TAG_ITEM_VACS_NEXT_SECTOR);
        RegisterTagItemFunction("VACS call next sector", TAG_FUNC_VACS_NEXT_SECTOR_CALL);
        RegisterTagItemFunction("VACS call...", TAG_FUNC_VACS_NEXT_SECTOR_PICKER);

        RegisterTagItemFunction("Edit EOBT", TAG_FUNC_CDM_EOBT_ACTION);
        RegisterTagItemFunction("E/TOBT Options", TAG_FUNC_CDM_E_TOBT_OPTIONS);
        RegisterTagItemFunction("EOBT to TOBT", TAG_FUNC_CDM_EOBT_TO_TOBT);
        RegisterTagItemFunction("Edit TOBT", TAG_FUNC_CDM_EDIT_TOBT);
        RegisterTagItemFunction("Ready TOBT", TAG_FUNC_CDM_READY_TOBT);
        RegisterTagItemFunction("TOBT Options", TAG_FUNC_CDM_TOBT_OPTIONS);
        RegisterTagItemFunction("Set TOBT", TAG_FUNC_CDM_SET_TOBT);
        RegisterTagItemFunction("Toggle ASRT", TAG_FUNC_CDM_TOGGLE_ASRT);
        RegisterTagItemFunction("Edit DE-ICE", TAG_FUNC_CDM_EDIT_DEICE);
        RegisterTagItemFunction("DE-ICE Options", TAG_FUNC_CDM_DEICE_OPTIONS);
        RegisterTagItemFunction("Set DE-ICE", TAG_FUNC_CDM_SET_DEICE);
        RegisterTagItemFunction("Edit Manual CTOT", TAG_FUNC_CDM_EDIT_MANUAL_CTOT);
        RegisterTagItemFunction("CTOT Options", TAG_FUNC_CDM_CTOT_OPTIONS);
        RegisterTagItemFunction("Set Manual CTOT", TAG_FUNC_CDM_SET_MANUAL_CTOT);
        RegisterTagItemFunction("Remove Manual CTOT", TAG_FUNC_CDM_REMOVE_MANUAL_CTOT);
        RegisterTagItemFunction("Options", TAG_FUNC_CDM_OPTIONS);
        RegisterTagItemFunction("CDM Options", TAG_FUNC_CDM_OPTIONS);
        RegisterTagItemFunction("Get FM as text", TAG_FUNC_CDM_FLOW_MESSAGE_AS_TEXT);
        RegisterTagItemFunction("Network Sts Options", TAG_FUNC_CDM_NETWORK_STATUS_OPTIONS);
        RegisterTagItemFunction("Remove DE-ICE", TAG_FUNC_CDM_CLEAR_DEICE);
        RegisterTagItemFunction("Set DE-ICE L", TAG_FUNC_CDM_SET_DEICE_LIGHT);
        RegisterTagItemFunction("Set DE-ICE M", TAG_FUNC_CDM_SET_DEICE_MEDIUM);
        RegisterTagItemFunction("Set DE-ICE H", TAG_FUNC_CDM_SET_DEICE_HEAVY);
        RegisterTagItemFunction("Set DE-ICE J", TAG_FUNC_CDM_SET_DEICE_JUMBO);
        RegisterTagItemFunction("TSAC Options", TAG_FUNC_CDM_TSAC_OPTIONS);
        RegisterTagItemFunction("Add TSAT to TSAC", TAG_FUNC_CDM_TOGGLE_TSAC);
        RegisterTagItemFunction("Remove TSAC", TAG_FUNC_CDM_TOGGLE_TSAC);
        RegisterTagItemFunction("Edit TSAC", TAG_FUNC_CDM_EDIT_TSAC);
        RegisterTagItemFunction("Edit Clearance Remarks", TAG_FUNC_CLEARANCE_EDIT_REMARKS);
        RegisterTagItemFunction("Set Clearance Remarks", TAG_FUNC_CLEARANCE_SET_REMARKS);

        RegisterTagItemType("CLR / PDC", TAG_ITEM_CLEARANCE_STATUS);
        RegisterTagItemFunction("CLR / PDC Options", TAG_FUNC_CLEARANCE_OPTIONS);
    }

    void FlightStripsPlugin::Information(const std::string &message) {
        DisplayUserMessage("FlightStrips", PLUGIN_NAME, message.c_str(), true, false, false, false, false);
    }

    void FlightStripsPlugin::Information(const char *message) {
        DisplayUserMessage("FlightStrips", PLUGIN_NAME, message, true, false, false, false, false);
    }

    void FlightStripsPlugin::Error(const std::string &message) {
        DisplayUserMessage("FlightStrips", PLUGIN_NAME, message.c_str(), true, true, true, true, true);
    }

    void FlightStripsPlugin::Error(const char *message) {
        DisplayUserMessage("FlightStrips", PLUGIN_NAME, message, true, true, true, true, true);
    }

    void FlightStripsPlugin::OnFlightPlanDisconnect(EuroScopePlugIn::CFlightPlan FlightPlan) {
        if (!FlightPlan.IsValid()) return;

        SafeCall("OnUnfilteredFlightPlanDisconnect", [this, FlightPlan] {
            this->m_unfilteredFlightPlanEventHandlers->FlightPlanDisconnectEvent(FlightPlan);
        });
        SafeCall("OnFlightPlanDisconnect", [this, FlightPlan] {
            this->m_flightPlanEventHandlerCollection->FlightPlanDisconnectEvent(FlightPlan);
        });
    }

    void FlightStripsPlugin::OnFlightPlanControllerAssignedDataUpdate(EuroScopePlugIn::CFlightPlan FlightPlan,
                                                                      int DataType) {
        if (!FlightPlan.IsValid() || FlightPlan.GetSimulated()) {
            return;
        }

        SafeCall("OnUnfilteredFlightPlanControllerAssignedDataUpdate", [this, FlightPlan, DataType] {
            this->m_unfilteredFlightPlanEventHandlers->ControllerFlightPlanDataEvent(FlightPlan, DataType);
        });

        if (!IsRelevant(FlightPlan)) return;

        SafeCall("OnFlightPlanControllerAssignedDataUpdate", [this, FlightPlan, DataType] {
            this->m_flightPlanEventHandlerCollection->ControllerFlightPlanDataEvent(FlightPlan, DataType);
        });
    }

    void FlightStripsPlugin::OnFlightPlanFlightPlanDataUpdate(EuroScopePlugIn::CFlightPlan FlightPlan) {
        if(!FlightPlan.IsValid() || FlightPlan.GetSimulated()) return;
        SafeCall("OnUnfilteredFlightPlanFlightPlanDataUpdate", [this, FlightPlan] {
            this->m_unfilteredFlightPlanEventHandlers->FlightPlanEvent(FlightPlan);
        });
        if (!IsRelevant(FlightPlan)) {
            const auto container=m_container.lock();
            if(!FlightPlan.IsValid() || !container || !container->webSocketService || !container->webSocketService->KnowsAircraft(FlightPlan.GetCallsign())) return;
        }

        SafeCall("OnFlightPlanFlightPlanDataUpdate", [this, FlightPlan] {
            this->m_flightPlanEventHandlerCollection->FlightPlanEvent(FlightPlan);
        });
    }

    void FlightStripsPlugin::OnTimer(int Counter) {
        SafeCall("OnTimer", [this, Counter] {
            const auto container = m_container.lock();
            if (container && container->vacsService) {
                container->vacsService->Tick();
                const auto error = container->vacsService->TakeError();
                if (!error.empty()) Error(error);
            }
            ExpireNeedsSquawkRequests();
            const auto connectionType = static_cast<ConnectionType>(GetConnectionType());

            if (m_connectionState.connection_type != connectionType) {
                Logger::Info("Connection type changed: {} -> {}", static_cast<int>(m_connectionState.connection_type), static_cast<int>(connectionType));
                m_connectionState.callsign = "";
                m_connectionState.primary_frequency = "";
                m_connectionState.range = 0;
                m_connectionState.relevant_airport = "";
                m_connectionState.relevant_airport_requires_master_exclusion = false;
                m_connectionState.observer = false;
                m_connectionState.connection_type = connectionType;
                m_lastAirportFallbackProbe.reset();
            }

            if (m_connectionState.connection_type == CONNECTION_TYPE_DIRECT || m_connectionState.connection_type ==
                CONNECTION_TYPE_PLAYBACK || m_connectionState.connection_type == CONNECTION_TYPE_SWEATBOX) {
                const auto me = ControllerMyself();
                const auto observer = me.GetFacility() == 0;

                if (m_connectionState.observer != observer) {
                    Logger::Info("Observer mode changed: {} -> {}", m_connectionState.observer, observer);
                    m_connectionState.observer = observer;
                }

                const auto callsignChanged = strcmp(me.GetCallsign(), m_connectionState.callsign.c_str()) != 0;
                if (callsignChanged) {
                    Logger::Info("Callsign changed: '{}' -> '{}'", m_connectionState.callsign, me.GetCallsign());
                    m_connectionState.callsign = {me.GetCallsign()};
                    m_lastAirportFallbackProbe.reset();
                }

                const auto& masterExcludedAirports = m_appConfig->GetMasterExcludedCallsignAirportMap();
                auto resolvedAirport = ResolveCallsignAirportAssociation(
                    m_connectionState.callsign, m_appConfig->GetCallsignAirportMap(),
                    masterExcludedAirports, m_appConfig->GetAMANGainLossCallsigns(), [this, &container](const std::string& airport) {
                        return container && container->webSocketService &&
                            container->webSocketService->ConfirmsMasterExclusion(airport, m_connectionState.callsign);
                    });
                auto resolvedFromPosition = false;
                if (resolvedAirport.empty()) {
                    const auto controllerPosition = me.GetPosition();
                    if (HasSameAirportFallbackProbe(m_lastAirportFallbackProbe, m_connectionState.callsign, controllerPosition)) {
                        resolvedAirport = m_connectionState.relevant_airport;
                    } else {
                        const auto& fallbackPoints = m_appConfig->GetAirportFallbackPoints();
                        Logger::Debug(
                            "Attempting airport fallback for '{}' using controller position lat={:.4f} lon={:.4f} within {:.1f} NM of configured airports: {}",
                            m_connectionState.callsign,
                            controllerPosition.m_Latitude,
                            controllerPosition.m_Longitude,
                            AIRPORT_FALLBACK_RADIUS_NM,
                            DescribeAirportFallbackPoints(fallbackPoints)
                        );

                        if (controllerPosition.m_Latitude == 0.0 && controllerPosition.m_Longitude == 0.0) {
                            Logger::Info("Controller position is 0,0 while trying airport fallback for '{}'", m_connectionState.callsign);
                        }

                        m_lastAirportFallbackProbe = AirportFallbackProbe{
                            .callsign = m_connectionState.callsign,
                            .latitude = controllerPosition.m_Latitude,
                            .longitude = controllerPosition.m_Longitude,
                        };

                        if (const auto airport = ResolveAirportFromPosition(
                            controllerPosition,
                            fallbackPoints
                        ); airport.has_value()) {
                            resolvedAirport = *airport;
                            resolvedFromPosition = true;
                        } else {
                            Logger::Info(
                                "Airport fallback did not resolve a relevant airport for '{}' from lat={:.4f} lon={:.4f} within {:.1f} NM",
                                m_connectionState.callsign,
                                controllerPosition.m_Latitude,
                                controllerPosition.m_Longitude,
                                AIRPORT_FALLBACK_RADIUS_NM
                            );
                        }
                    }
                }

                m_connectionState.relevant_airport_requires_master_exclusion = CallsignRequiresMasterExclusion(
                    m_connectionState.callsign, resolvedAirport, masterExcludedAirports);
                if (resolvedAirport != m_connectionState.relevant_airport) {
                    if (!resolvedAirport.empty()) {
                        if (resolvedFromPosition) {
                            Logger::Info("Resolved relevant airport from controller position: {}", resolvedAirport);
                        } else {
                            Logger::Info("Found relevant airport: {}", resolvedAirport);
                        }
                    } else {
                        Logger::Info("No relevant airport found for callsign '{}'", m_connectionState.callsign);
                    }

                    m_connectionState.relevant_airport = resolvedAirport;
                } else if (callsignChanged && resolvedAirport.empty()) {
                    Logger::Info("No relevant airport found for callsign '{}'", m_connectionState.callsign);
                }

                const auto primaryFrequency = std::format("{:.3f}", me.GetPrimaryFrequency());
                if (strcmp(primaryFrequency.c_str(), m_connectionState.primary_frequency.c_str()) != 0) {
                    Logger::Info("Primary frequency changed: '{}' -> '{}'", m_connectionState.primary_frequency, primaryFrequency);
                    m_connectionState.primary_frequency = primaryFrequency;
                }

                if (me.GetRange() != m_connectionState.range) {
                    Logger::Debug("Range changed: {} -> {}", m_connectionState.range, me.GetRange());
                    m_connectionState.range = me.GetRange();
                }
            }


            m_timedEventHandlers->OnTimer(Counter);
        });
    }

    void FlightStripsPlugin::LogWindowHierarchyProbe() {
        ++m_windowProbeAttempts;

        WindowProbeContext context{};
        context.processId = GetCurrentProcessId();

        Logger::Info(
            "WindowProbe startup attempt {} of {} for pid {}",
            m_windowProbeAttempts,
            kWindowProbeMaxAttempts,
            context.processId
        );

        EnumWindows(LogProcessWindowsProc, reinterpret_cast<LPARAM>(&context));

        Logger::Info(
            "WindowProbe summary: topLevelWindows={} visitedWindows={} maxDepth={} maxNodes={}",
            context.matchedTopLevelWindows,
            context.visitedWindows,
            kWindowProbeMaxDepth,
            kWindowProbeMaxNodes
        );

        if (context.matchedTopLevelWindows > 0) {
            m_windowProbeLogged = true;
            Logger::Info("WindowProbe completed successfully on startup attempt {}", m_windowProbeAttempts);
            return;
        }

        if (m_windowProbeAttempts >= kWindowProbeMaxAttempts) {
            m_windowProbeLogged = true;
            Logger::Warning("WindowProbe did not find any top-level windows for pid {} during startup", context.processId);
        }
    }

    void FlightStripsPlugin::OnFlightPlanFlightStripPushed(EuroScopePlugIn::CFlightPlan FlightPlan,
                                                           const char *sSenderController,
                                                           const char *sTargetController) {
        // Facility 4 = Tower
        if (m_connectionState.observer) return;
        if (ControllerMyself().GetFacility() != 4) return;

        if (!FlightPlan.IsValid()) return;

        const auto me = ControllerMyself();
        const auto sourceControllerCallsign = std::string(sSenderController == nullptr ? "" : sSenderController);
        const auto targetControllerCallsign = std::string(sTargetController == nullptr ? "" : sTargetController);
        if (_stricmp(targetControllerCallsign.c_str(), me.GetCallsign()) != 0) return;

        const auto callsign = std::string(FlightPlan.GetCallsign());
        SafeCall("OnFlightPlanFlightStripPushed", [this, callsign, sourceControllerCallsign, targetControllerCallsign] {
            if (const auto ptr = m_container.lock()) {
                if (ptr->webSocketService->IsConnected()) {
                    ptr->webSocketService->SendEvent(CoordinationReceivedEvent(callsign, sourceControllerCallsign, targetControllerCallsign));
                }
            }
        });
    }

    void FlightStripsPlugin::OnRadarTargetPositionUpdate(EuroScopePlugIn::CRadarTarget RadarTarget) {
        if (!RadarTarget.IsValid()) return;

        SafeCall("OnUnfilteredRadarTargetPositionUpdate", [this, RadarTarget] {
            this->m_unfilteredRadarTargetEventHandlers->RadarTargetPositionEvent(RadarTarget, false);
        });

        const auto callsign = std::string(RadarTarget.GetCallsign());
        const auto flightPlan = FlightPlanSelect(callsign.c_str());

        if (!flightPlan.IsValid()) {
            // No live flight plan found by callsign — treat as VFR/no-FP and use radar target position.
            DispatchRangeCheck(RadarTarget);
            return;
        }

        if (IsValidAirports(flightPlan)) {
            SafeCall("OnRadarTargetPositionUpdate", [this, RadarTarget] {
                this->m_radarTargetEventHandlers->RadarTargetPositionEvent(RadarTarget, false);
            });
            return;
        }

        DispatchRangeCheck(RadarTarget);
    }

    void FlightStripsPlugin::DispatchRangeCheck(const CRadarTarget radarTarget) {
        if (IsWithinRange(radarTarget, 30.0f)) {
            SafeCall("OnRadarTargetPositionUpdate", [this, radarTarget] {
                this->m_radarTargetEventHandlers->RadarTargetPositionEvent(radarTarget, true);
            });
        } else {
            // May be out-of-range for a previously range-tracked aircraft — let the service decide
            SafeCall("OnRadarTargetPositionUpdate", [this, radarTarget] {
                this->m_radarTargetEventHandlers->RadarTargetOutOfRangeEvent(radarTarget);
            });
        }
    }

    FlightStripsPlugin::~FlightStripsPlugin() = default;

    bool FlightStripsPlugin::IsValidAirports(const CFlightPlan flightPlan) const {
        for (const auto& [id,member]:m_membershipAirports) {
            if(member.airport==flightPlan.GetFlightPlanData().GetOrigin() || member.airport==flightPlan.GetFlightPlanData().GetDestination()) return true;
        }
        if(!m_membershipAirports.empty()) return false;
        return (strcmp(flightPlan.GetFlightPlanData().GetDestination(), m_connectionState.relevant_airport.c_str()) == 0
         || strcmp(flightPlan.GetFlightPlanData().GetOrigin(), m_connectionState.relevant_airport.c_str()) == 0);
    }

    bool FlightStripsPlugin::IsRelevant(const CFlightPlan flightPlan) const {
        if (!flightPlan.IsValid() || flightPlan.GetSimulated()) {
            return false;
        }
        const auto radarTarget = RadarTargetSelect(flightPlan.GetCallsign());
        if (!radarTarget.IsValid()) return false;
        if (IsValidAirports(flightPlan)) return true;
        // Reject IFR aircraft with a valid flight plan to/from a non-matching airport.
        // Only VFR or no-FP aircraft are eligible for the range-based fallback.
        const auto fpData = flightPlan.GetFlightPlanData();
        const auto origin = std::string(fpData.GetOrigin());
        const auto destination = std::string(fpData.GetDestination());
        if (!origin.empty() && !destination.empty() && origin != "ZZZZ" && destination != "ZZZZ") {
            return false;
        }
        return IsWithinRange(radarTarget, 30.0f);
    }

    void FlightStripsPlugin::SetAirportCoordinates(const double latitude, const double longitude) {
        m_airportLatitude = latitude;
        m_airportLongitude = longitude;
    }
    void FlightStripsPlugin::SetMembershipAirport(const std::string& id,const std::string& airport,double latitude,double longitude) {
        m_membershipAirports[id]={airport,latitude,longitude};
    }
    void FlightStripsPlugin::RemoveMembershipAirport(const std::string& id) {m_membershipAirports.erase(id);}

    bool FlightStripsPlugin::IsWithinRange(const CRadarTarget radarTarget, const float rangeNM) const {
        if (!radarTarget.IsValid()) return false;

        const auto position = radarTarget.GetPosition().GetPosition();
        for(const auto& [id,member]:m_membershipAirports) {
            EuroScopePlugIn::CPosition airport;airport.m_Latitude=member.latitude;airport.m_Longitude=member.longitude;
            if(position.DistanceTo(airport)<=rangeNM) return true;
        }
        if(!m_membershipAirports.empty()) return false;

        EuroScopePlugIn::CPosition airportPosition;
        airportPosition.m_Latitude  = m_airportLatitude;
        airportPosition.m_Longitude = m_airportLongitude;

        return position.DistanceTo(airportPosition) <= static_cast<double>(rangeNM);
    }

    ConnectionState &FlightStripsPlugin::GetConnectionState() {
        return m_connectionState;
    }

    std::vector<Sid> FlightStripsPlugin::GetSids(const std::string& airport) {
        // Assumption name of the element will be in the format of: <airport-fixed-length> SID <runway> <sid>
        constexpr size_t start = std::string_view("EKCH SID ").length();
        std::vector<Sid> sids;

        for (auto it = SectorFileElementSelectFirst(SECTOR_ELEMENT_SID); it.IsValid(); it = SectorFileElementSelectNext(it, SECTOR_ELEMENT_SID)) {
            const auto sid= it.GetName();
            if (_strnicmp(sid, airport.c_str(), 4) != 0) continue;
            auto str = std::string(sid);

            const auto pos = str.find(' ', start);
            const auto runway = str.substr(start, pos - start);
            const auto name = str.substr(pos + 1);

            sids.emplace_back(name, runway);
        }

        return sids;
    }

    void FlightStripsPlugin::AddNeedsSquawk(const std::string& callsign) {
        if(const auto container=m_container.lock();container && container->webSocketService) container->webSocketService->DeferSquawk(m_needsSquawk,callsign);
    }
    std::optional<std::string> FlightStripsPlugin::GetNeedsSquawk() {
        ExpireNeedsSquawkRequests();
        return m_needsSquawk.TakeReady([&](const std::string& callsign){return RadarTargetSelect(callsign.c_str()).IsValid();});
    }
    bool FlightStripsPlugin::ExecuteNeedsSquawk(const std::string& callsign,const std::function<void()>& action) {return m_needsSquawk.Execute(callsign,action);}
    void FlightStripsPlugin::ExpireNeedsSquawkRequests() {
        for(const auto& callsign:m_needsSquawk.Expire()) Logger::Debug("Dropping expired or unavailable pending squawk request for {}",callsign);
    }

    void FlightStripsPlugin::OnAirportRunwayActivityChanged() {
        SafeCall("OnAirportRunwayActivityChanged", [this] {
            m_airportRunwayChangedEventHandlers->OnAirportRunwayActivityChanged();
        });
    }

    void FlightStripsPlugin::SetClearenceFlag(const std::string &callsign, const bool cleared) const {
        if (cleared) {
            this->UpdateViaScratchPad(callsign.c_str(), CLEARED);
        } else {
            this->UpdateViaScratchPad(callsign.c_str(), NOT_CLEARED);
        }
    }

    void FlightStripsPlugin::SetArrivalStand(const std::string &callsign, std::string stand) const {
        UpdateViaScratchPad(callsign.c_str(), std::format("GRP/S/{}", stand).c_str(), true);
    }

    void FlightStripsPlugin::UpdateViaScratchPad(const char *callsign, const char *message, const bool clearStaleStandCommand) const {
        auto fp = this->FlightPlanSelect(callsign);

        if (!fp.IsValid()) return;

        auto scratch = std::string(fp.GetControllerAssignedData().GetScratchPadString());
        // A previous stand update can still be present when EuroScope delivers
        // multiple controller-data changes in quick succession. Never restore a
        // stale GRP/S command: it is an internal stand-update trigger, not
        // controller scratchpad text.
        if (clearStaleStandCommand && scratch.size() >= 6 && _strnicmp(scratch.c_str(), "GRP/S/", 6) == 0) {
            scratch.clear();
        }
        fp.GetControllerAssignedData().SetScratchPadString(message);
        fp.GetControllerAssignedData().SetScratchPadString(scratch.c_str());
    }


    CRadarScreen *FlightStripsPlugin::OnRadarScreenCreated(const char *sDisplayName,
                                                           bool NeedRadarContent, bool GeoReferenced, bool CanBeSaved,
                                                           bool CanBeCreated) {
        if (!m_appConfig->GetApiEnabled()) {
            return nullptr;
        }

        return exceptions::RunGuardedOr<CRadarScreen*>("OnRadarScreenCreated", nullptr, [this]() -> CRadarScreen* {
            if (const auto ptr = m_container.lock()) {
                return new graphics::InfoScreen(
                    ptr->authenticationService,
                    ptr->userConfig,
                    ptr->webSocketService,
                    ptr->flightPlanService,
                    ptr->runwayService,
                    ptr->pdcPopup,
                    ptr->vacsService,
                    ptr->radioAudioService,
                    ptr->radioAudioUploader,
                    ptr->recordingService,
                    ptr->recordingWindow,
                    this);
            }

            return nullptr;
        }, [this](const exceptions::ExceptionDetails&) noexcept {
            Error("FlightStrips failed to create the radar screen. See the log for details.");
        });
    }

    std::optional<std::vector<VisibleController>> FlightStripsPlugin::GetVisibleControllers() const {
        if (GetConnectionType() == CONNECTION_TYPE_NO) return std::nullopt;
        return ReadVisibleControllers(ControllerMyself(), [this] { return ControllerSelectFirst(); },
            [this](auto controller) { return ControllerSelectNext(controller); });
    }

    void FlightStripsPlugin::OnControllerPositionUpdate(EuroScopePlugIn::CController Controller) {
        if (!Controller.IsValid()) return;
        if (!Controller.GetPositionIdentified()) return;
        if (!Controller.IsController()) return;

        SafeCall("OnControllerPositionUpdate", [this, Controller] {
            this->m_controllerEventHandlerCollection->ControllerPositionUpdateEvent(Controller);
        });
    }

    void FlightStripsPlugin::OnControllerDisconnect(EuroScopePlugIn::CController Controller) {
        SafeCall("OnControllerDisconnect", [this, Controller] {
            this->m_controllerEventHandlerCollection->ControllerDisconnectEvent(Controller);
        });
    }

    void FlightStripsPlugin::OnGetTagItem(EuroScopePlugIn::CFlightPlan FlightPlan,
        EuroScopePlugIn::CRadarTarget RadarTarget, int ItemCode, int TagData, char sItemString[16], int *pColorCode,
        COLORREF *pRGB, double *pFontSize) {
        if (!FlightPlan.IsValid()) return;

        SafeCall("OnGetTagItem", [this, FlightPlan, RadarTarget, ItemCode, TagData, sItemString, pColorCode, pRGB, pFontSize] {
            m_tagItemHandlers->Handle(FlightPlan, RadarTarget, ItemCode, TagData, sItemString, pColorCode, pRGB, pFontSize);
        });
    }

    void FlightStripsPlugin::OnFunctionCall(int FunctionId, const char* ItemString, POINT Pt, RECT Area) {
        const auto container = m_container.lock();
        if (container == nullptr) return;
        if (FunctionId == TAG_FUNC_VACS_DIAL) {
            SafeCall("VACS controller selection", [&] {
                if (container->vacsService && ItemString) container->vacsService->Select(ItemString);
            });
            return;
        }
        if (FunctionId == TAG_FUNC_VACS_NEXT_SECTOR_CALL) {
            // Runs ahead of the messageService/backend gating below: VACS
            // calling must work independently of FlightStrips backend login.
            SafeCall("VACS next-sector call", [&] {
                if (!container->vacsNextSectorHandler || !container->vacsService) return;
                const auto view = container->vacsService->GetView();
                if (view.state != vacs::State::Idle || !view.actionable) {
                    Information("VACS next-sector call: " + view.label + ".");
                    return;
                }
                // Validate the selected aircraft against the recent tag that
                // FlightStrips generated. Custom tag callbacks may supply text
                // other than V:<sector>, so ItemString is diagnostic only.
                const auto flightPlan = FlightPlanSelectASEL();
                if (!flightPlan.IsValid()) return;
                const auto callsign = std::string(flightPlan.GetCallsign());
                const auto clients = container->vacsService->GetClients();
                const auto decision = container->vacsNextSectorHandler->ResolveCallTarget(flightPlan, clients, ItemString);
                if (decision.result == TagItems::VacsCallGuardResult::UnusableTarget) {
                    Information("VACS next-sector call: the destination for " + callsign +
                                " cannot be used for a direct call. Right-click the VACS tag to choose a controller.");
                    Logger::Info("VACS next-sector call: destination unusable for direct calling for {}", callsign);
                    return;
                }
                if (decision.result == TagItems::VacsCallGuardResult::DestinationChanged) {
                    Information("VACS next-sector call: the destination for " + callsign + " is stale or changed. Let the tag refresh and try again.");
                    Logger::Info("VACS next-sector call: rendered target is stale or changed for {}", callsign);
                    return;
                }
                if (decision.result == TagItems::VacsCallGuardResult::NoTarget) {
                    Information("VACS next-sector call: no unique controller available to call for " + callsign + ".");
                    Logger::Info("VACS next-sector call: no unambiguous controller resolved for {}", callsign);
                    return;
                }
                if (!container->vacsService->Execute(vacs::Action::Call, {}, decision.clientId)) {
                    Information("VACS next-sector call: VACS rejected the call attempt for " + callsign + ".");
                    Logger::Info("VACS next-sector call: VACS rejected the call attempt for {}", callsign);
                }
            });
            return;
        }
        if (FunctionId == TAG_FUNC_VACS_NEXT_SECTOR_PICKER) {
            // Same picker the FlightStrips panel's "Call..." button opens;
            // selecting a row calls back through TAG_FUNC_VACS_DIAL above.
            SafeCall("VACS next-sector picker", [&] {
                if (!container->vacsService) return;
                const auto rows = container->vacsService->OpenPicker();
                OpenPopupList(Area, "VACS CALL", 2);
                if (rows.empty()) {
                    const auto view = container->vacsService->GetView();
                    const auto notReady = view.state != vacs::State::Idle || !view.actionable;
                    AddPopupListElement(notReady ? view.label.c_str() : "No controllers on VACS", "", TAG_FUNC_VACS_DIAL, false,
                                        EuroScopePlugIn::POPUP_ELEMENT_NO_CHECKBOX, true);
                }
                for (const auto& row : rows) AddPopupListElement(row.label.c_str(), row.frequency.c_str(), TAG_FUNC_VACS_DIAL);
            });
            return;
        }
        if (container->messageService == nullptr) return;

        const auto fp = FlightPlanSelectASEL();
        auto callsign = fp.IsValid() ? std::string(fp.GetCallsign()) : std::string{};
        if (callsign.empty() &&
            (FunctionId == TAG_FUNC_CLEARANCE_EDIT_REMARKS || FunctionId == TAG_FUNC_CLEARANCE_SET_REMARKS) &&
            container->pdcPopup != nullptr) {
            callsign = container->pdcPopup->callsign;
        }
        if (callsign.empty()) return;

        const auto tracked = container->flightPlanService->GetFlightPlan(callsign);
        const auto currentEobt = tracked == nullptr ? "" : tracked->cdm.eobt;
        const auto currentTobt = tracked == nullptr ? "" : tracked->cdm.tobt;
        const auto currentManualCtot = tracked == nullptr ? "" : tracked->cdm.manual_ctot;
        const auto currentAsrt = tracked == nullptr ? "" : tracked->cdm.asrt;
        const auto currentTsat = tracked == nullptr ? "" : tracked->cdm.tsat;
        const auto currentTsac = tracked == nullptr ? "" : tracked->cdm.tsac;
        const auto currentDeice = tracked == nullptr ? "" : tracked->cdm.deice_type;
        const auto currentFlowMessage = tracked == nullptr ? "" : tracked->cdm.ecfmp_id;
        const auto isCdmFlight = tracked != nullptr && (!currentEobt.empty() || !currentTobt.empty());

        const auto addEobtActions = [&] {
            if (IsValidHhmm(currentEobt)) {
                AddPopupListElement("Copy EOBT to TOBT", "", TAG_FUNC_CDM_EOBT_TO_TOBT, false, 2, false);
            }
            AddPopupListElement("Edit TOBT", "", TAG_FUNC_CDM_EDIT_TOBT, false, 2, false);
        };

        const auto addTobtOptions = [&] {
            AddPopupListElement("Ready TOBT", "", TAG_FUNC_CDM_READY_TOBT, false, 2, false);
            AddPopupListElement("Edit TOBT", "", TAG_FUNC_CDM_EDIT_TOBT, false, 2, false);
        };

        const auto addCtotOptions = [&] {
            AddPopupListElement(currentManualCtot.empty() ? "Set Manual CTOT" : "Edit Manual CTOT", "", TAG_FUNC_CDM_EDIT_MANUAL_CTOT, false, 2, false);
            if (!currentManualCtot.empty()) {
                AddPopupListElement("Remove Manual CTOT", "", TAG_FUNC_CDM_REMOVE_MANUAL_CTOT, false, 2, false);
            }
        };

        const auto addDeiceOptions = [&] {
            AddPopupListElement("Remove DE-ICE", "", TAG_FUNC_CDM_CLEAR_DEICE, false, 2, false);
            AddPopupListElement("Set DE-ICE L", "", TAG_FUNC_CDM_SET_DEICE_LIGHT, false, 2, false);
            AddPopupListElement("Set DE-ICE M", "", TAG_FUNC_CDM_SET_DEICE_MEDIUM, false, 2, false);
            AddPopupListElement("Set DE-ICE H", "", TAG_FUNC_CDM_SET_DEICE_HEAVY, false, 2, false);
            AddPopupListElement("Set DE-ICE J", "", TAG_FUNC_CDM_SET_DEICE_JUMBO, false, 2, false);
        };

        const auto addTsacOptions = [&] {
            AddPopupListElement(currentTsac.empty() ? "Add TSAT to TSAC" : "Remove TSAC", "", TAG_FUNC_CDM_TOGGLE_TSAC, false, 2, false);
            AddPopupListElement("Edit TSAC", "", TAG_FUNC_CDM_EDIT_TSAC, false, 2, false);
        };

        const auto addOptionsSeparator = [&] {
            AddPopupListElement("---", "", TAG_ITEM_FUNCTION_NO, false, 2, true);
        };

        const auto openEobtActions = [&] {
            OpenPopupList(Area, "EOBT Actions", 1);
            addEobtActions();
        };

        const auto openTobtOptions = [&] {
            OpenPopupList(Area, "TOBT Options", 1);
            addTobtOptions();
        };

        const auto openEobtTobtOptions = [&] {
            if (isCdmFlight) {
                openTobtOptions();
            } else {
                openEobtActions();
            }
        };

        const auto openCtotOptions = [&] {
            OpenPopupList(Area, "CTOT Options", 1);
            addCtotOptions();
        };

        const auto openDeiceOptions = [&] {
            OpenPopupList(Area, "DE-ICE Options", 1);
            addDeiceOptions();
        };

        const auto openTsacOptions = [&] {
            OpenPopupList(Area, "TSAC Options", 1);
            addTsacOptions();
        };

        const auto openGlobalOptions = [&] {
            OpenPopupList(Area, "CDM Options", 1);
            addEobtActions();
            addOptionsSeparator();
            addTobtOptions();
            addOptionsSeparator();
            addCtotOptions();
            addOptionsSeparator();
            addTsacOptions();
            addOptionsSeparator();
            addDeiceOptions();
            addOptionsSeparator();
            AddPopupListElement(currentAsrt.empty() ? "Set ASRT" : "Clear ASRT", "", TAG_FUNC_CDM_TOGGLE_ASRT, false, 2, false);
        };

        const auto openClearanceDialog = [&] {
            if (container->pdcPopup == nullptr) {
                return false;
            }

            auto& popup = *container->pdcPopup;
            popup.callsign = callsign;
            popup.clearanceRemarks.clear();
            popup.posX = Pt.x;
            popup.posY = Pt.y;
            popup.isOpen = true;
            return true;
        };

        switch (FunctionId) {
            case TAG_FUNC_EDIT_FS_SCRATCH_PAD:
                if (!GetConnectionState().observer && container->webSocketService->IsConnected()) {
                    OpenPopupEdit(Area, TAG_FUNC_SET_FS_SCRATCH_PAD, tracked == nullptr ? "" : tracked->fs_scratch_pad.c_str());
                }
                break;
            case TAG_FUNC_SET_FS_SCRATCH_PAD:
                if (ItemString != nullptr) container->messageService->SendFsScratchPad(callsign, ItemString);
                break;
            case TAG_FUNC_CDM_EOBT_ACTION:
                openEobtActions();
                break;
            case TAG_FUNC_CDM_E_TOBT_OPTIONS:
                openEobtTobtOptions();
                break;
            case TAG_FUNC_CDM_EOBT_TO_TOBT:
                if (IsValidHhmm(currentEobt)) {
                    container->messageService->SendCdmTobtUpdate(callsign, currentEobt);
                }
                break;
            case TAG_FUNC_CDM_EDIT_TOBT:
                OpenPopupEdit(Area, TAG_FUNC_CDM_SET_TOBT, currentTobt.c_str());
                break;
			case TAG_FUNC_CDM_READY_TOBT:
				container->messageService->SendCdmReady(callsign);
				break;
            case TAG_FUNC_CDM_TOBT_OPTIONS:
                openTobtOptions();
                break;
            case TAG_FUNC_CDM_SET_TOBT:
                if (ItemString != nullptr && IsValidHhmm(ItemString)) {
                    container->messageService->SendCdmTobtUpdate(callsign, ItemString);
                }
                break;
            case TAG_FUNC_CDM_TOGGLE_ASRT: {
                if (currentAsrt.empty()) {
                    container->messageService->SendCdmAsrtToggle(callsign, CurrentUtcHHMM());
                } else {
                    container->messageService->SendCdmAsrtToggle(callsign, "");
                }
                break;
            }
            case TAG_FUNC_CDM_TSAC_OPTIONS:
                openTsacOptions();
                break;
            case TAG_FUNC_CDM_TOGGLE_TSAC:
                if (currentTsac.empty()) {
                    if (IsValidHhmm(currentTsat)) {
                        container->messageService->SendCdmTsacUpdate(callsign, currentTsat);
                    }
                } else {
                    container->messageService->SendCdmTsacUpdate(callsign, "");
                }
                break;
            case TAG_FUNC_CDM_EDIT_TSAC:
                OpenPopupEdit(Area, TAG_FUNC_CDM_SET_TSAC, currentTsac.c_str());
                break;
            case TAG_FUNC_CDM_SET_TSAC:
                if (ItemString != nullptr) {
                    const auto value = std::string(ItemString);
                    if (value.empty() || IsValidHhmm(value)) {
                        container->messageService->SendCdmTsacUpdate(callsign, value);
                    }
                }
                break;
            case TAG_FUNC_CDM_EDIT_DEICE:
                OpenPopupEdit(Area, TAG_FUNC_CDM_SET_DEICE, currentDeice.c_str());
                break;
            case TAG_FUNC_CDM_DEICE_OPTIONS:
                openDeiceOptions();
                break;
            case TAG_FUNC_CDM_CLEAR_DEICE:
                container->messageService->SendCdmDeiceUpdate(callsign, "");
                break;
            case TAG_FUNC_CDM_SET_DEICE_LIGHT:
                container->messageService->SendCdmDeiceUpdate(callsign, "L");
                break;
            case TAG_FUNC_CDM_SET_DEICE_MEDIUM:
                container->messageService->SendCdmDeiceUpdate(callsign, "M");
                break;
            case TAG_FUNC_CDM_SET_DEICE_HEAVY:
                container->messageService->SendCdmDeiceUpdate(callsign, "H");
                break;
            case TAG_FUNC_CDM_SET_DEICE_JUMBO:
                container->messageService->SendCdmDeiceUpdate(callsign, "J");
                break;
            case TAG_FUNC_CDM_SET_DEICE: {
                const auto value = ItemString == nullptr ? std::string{} : std::string(ItemString);
                if (value.empty() || value == "L" || value == "M" || value == "H" || value == "J") {
                    container->messageService->SendCdmDeiceUpdate(callsign, value);
                }
                break;
            }
            case TAG_FUNC_CDM_EDIT_MANUAL_CTOT:
                OpenPopupEdit(Area, TAG_FUNC_CDM_SET_MANUAL_CTOT, currentManualCtot.c_str());
                break;
            case TAG_FUNC_CDM_CTOT_OPTIONS:
                openCtotOptions();
                break;
            case TAG_FUNC_CDM_SET_MANUAL_CTOT:
                if (ItemString != nullptr && IsValidHhmm(ItemString)) {
                    container->messageService->SendCdmManualCtot(callsign, ItemString);
                }
                break;
            case TAG_FUNC_CDM_REMOVE_MANUAL_CTOT:
                container->messageService->SendCdmCtotRemove(callsign);
                break;
            case TAG_FUNC_CDM_OPTIONS:
                openGlobalOptions();
                break;
            case TAG_FUNC_CLEARANCE_OPTIONS: {
                openClearanceDialog();
                break;
            }
            case TAG_FUNC_CLEARANCE_EDIT_REMARKS:
                if (container->pdcPopup != nullptr) {
                    OpenPopupEdit(Area, TAG_FUNC_CLEARANCE_SET_REMARKS, container->pdcPopup->clearanceRemarks.c_str());
                }
                break;
            case TAG_FUNC_CLEARANCE_SET_REMARKS:
                if (container->pdcPopup != nullptr && container->pdcPopup->callsign == callsign) {
                    container->pdcPopup->clearanceRemarks = ItemString == nullptr ? std::string{} : std::string(ItemString);
                }
                break;
            case TAG_FUNC_CDM_FLOW_MESSAGE_AS_TEXT:
                Information(currentFlowMessage.empty() ? "No flow message available." : currentFlowMessage);
                break;
			case TAG_FUNC_CDM_NETWORK_STATUS_OPTIONS:
				Information("Network status is backend-driven.");
				break;
            default:
                break;
        }
    }

    bool FlightStripsPlugin::ControllerIsMe(EuroScopePlugIn::CController controller, EuroScopePlugIn::CController me) {
        return controller.IsValid() && strcmp(controller.GetFullName(), me.GetFullName()) == 0 &&
               controller.GetCallsign() == me.GetCallsign();
    }

    bool FlightStripsPlugin::IsValidHhmm(const std::string& value) {
        if (value.size() != 4) return false;
        for (const char c : value) {
            if (!std::isdigit(static_cast<unsigned char>(c))) return false;
        }
        const auto hour = std::stoi(value.substr(0, 2));
        const auto minute = std::stoi(value.substr(2, 2));
        return hour >= 0 && hour < 24 && minute >= 0 && minute < 60;
    }
}
