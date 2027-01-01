#include "InitializePlugin.h"
#include "recordings/RadioAudioService.h"
#include "recordings/RadioAudioUploader.h"
#include "recordings/RecordingService.h"
#include "vacs/VacsService.h"
#include "vacs/VacsRelay.h"

#include "ExceptionHandling.h"
#include "Logger.hpp"
#include "authentication/AuthenticationService.h"
#include "aman/AMANGainLossStore.h"
#include "tag_items/AMANGainLossHandler.h"
#include "tag_items/VacsNextSectorHandler.h"
#include "configuration/AppConfig.h"
#include "configuration/UserConfig.h"
#include "plugin/FlightStripsPlugin.h"
#include "filesystem/FileSystem.h"
#include "stands/StandsBootstrapper.h"
#include "euroscope/EuroScopePlugIn.h"
#include "handlers/ControllerEventHandlers.h"
#include "handlers/TimedEventHandlers.h"
#include "handlers/AirportRunwaysChangedEventHandlers.h"
#include "configuration/ConfigurationBootstrapper.h"
#include "controller/ControllerService.h"
#include "flightplan/FlightPlanBootstrapper.h"
#include "flightplan/RouteService.h"
#include "handlers/ConnectionEventHandlers.h"
#include "handlers/EkytApproachTrackingHandler.h"
#include "handlers/GroundTagReleaseHandler.h"
#include "handlers/AircraftSelectionHandler.h"
#include "messages/MessageService.h"
#include "runway/RunwayService.h"
#include "tag_items/CdmStateHandler.h"
#include "tag_items/SharedFieldHandler.h"
#include "tag_items/DeIceHandler.h"
#include "tag_items/ClearanceStatusHandler.h"
#include "graphics/PdcClearancePopupState.h"
#include "graphics/RecordingWindow.h"
#include "websocket/WebSocketService.h"

namespace FlightStrips {
    auto InitializePlugin::GetPlugin() -> EuroScopePlugIn::CPlugIn * {
        return this->container->plugin.get();
    }

    void InitializePlugin::PostInit(HINSTANCE dllInstance) {
        this->container = std::make_shared<Container>();
        this->container->filesystem = std::make_unique<filesystem::FileSystem>(dllInstance);
        FilghtStrips::configuration::ConfigurationBootstrapper::Bootstrap(*this->container);
        const auto logLevel = Logger::GetLevelFromString(this->container->appConfig->GetLogLevel());
        const auto logPath = this->container->filesystem->GetLocalFilePath("flightstrips.log").string();
        Logger::Init(logPath, logLevel);
        exceptions::InstallCrashHandlers("FlightStripsPluginCore");
        Logger::Debug("Logger initialized and loaded configuration!");

        this->container->pdcPopup = std::make_shared<graphics::PdcClearancePopupState>();
        this->container->recordingWindow = std::make_shared<graphics::RecordingWindowState>();
        this->container->vacsService = std::make_shared<vacs::VacsService>(this->container->userConfig);

        this->container->connectionEventHandlers = std::make_shared<handlers::ConnectionEventHandlers>();
        this->container->controllerEventHandlers = std::make_shared<handlers::ControllerEventHandlers>();
        this->container->flightPlanEventHandlers = std::make_shared<handlers::FlightPlanEventHandlers>();
        this->container->unfilteredFlightPlanEventHandlers = std::make_shared<handlers::FlightPlanEventHandlers>();
        this->container->radarTargetEventHandlers = std::make_shared<handlers::RadarTargetEventHandlers>();
        this->container->unfilteredRadarTargetEventHandlers = std::make_shared<handlers::RadarTargetEventHandlers>();
        this->container->timedEventHandlers = std::make_shared<handlers::TimedEventHandlers>();
        this->container->messageHandlers = std::make_shared<handlers::MessageHandlers>();
        this->container->authenticationEventHandlers = std::make_shared<handlers::AuthenticationEventHandlers>();
        this->container->airportRunwaysChangedEventHandlers = std::make_shared<
            handlers::AirportRunwaysChangedEventHandlers>();
        this->container->tagItemHandlers = std::make_shared<TagItems::TagItemHandlers>();
		this->container->amanGainLossStore = std::make_shared<aman::AMANGainLossStore>();
		this->container->messageHandlers->RegisterHandler(this->container->amanGainLossStore);
		this->container->connectionEventHandlers->RegisterHandler(this->container->amanGainLossStore);
        stands::StandsBootstrapper::Bootstrap(*this->container);

        // Tag items
        this->container->deIceHandler = std::make_shared<TagItems::DeIceHandler>(this->container->standService, this->container->appConfig);
        this->container->tagItemHandlers->RegisterHandler(this->container->deIceHandler, TAG_ITEM_DEICING_DESIGNATOR);
        this->container->flightPlanEventHandlers->RegisterHandler(this->container->deIceHandler);

        this->container->authenticationService = std::make_shared<authentication::AuthenticationService>(
            this->container->appConfig, this->container->userConfig, this->container->authenticationEventHandlers);
        this->container->timedEventHandlers->RegisterHandler(this->container->authenticationService);
        this->container->plugin = std::make_shared<FlightStripsPlugin>(this->container->flightPlanEventHandlers,
                                                                       this->container->unfilteredFlightPlanEventHandlers,
                                                                       this->container->radarTargetEventHandlers,
                                                                       this->container->unfilteredRadarTargetEventHandlers,
                                                                       this->container->controllerEventHandlers,
                                                                       this->container->timedEventHandlers,
                                                                       this->container->
                                                                       airportRunwaysChangedEventHandlers,
                                                                       this->container,
                                                                       this->container->appConfig,
                                                                       this->container->tagItemHandlers);
        this->container->webSocketService = std::make_shared<websocket::WebSocketService>(
            this->container->appConfig->GetBaseUrl(), this->container->appConfig->GetApiEnabled(),
            this->container->authenticationService, this->container->plugin,
            this->container->connectionEventHandlers, this->container->messageHandlers);
        this->container->recordingService = std::make_shared<recordings::RecordingService>(
            this->container->plugin, this->container->authenticationService,
            this->container->appConfig->GetBaseUrl(),
            this->container->filesystem->GetLocalFilePath("session-recordings"),
            this->container->filesystem->GetLocalFilePath("session-audio"),
            this->container->appConfig->GetApiEnabled());
        this->container->timedEventHandlers->RegisterHandler(this->container->recordingService);
        const auto weakWebSocket = std::weak_ptr<websocket::WebSocketService>(this->container->webSocketService);
        this->container->messageHandlers->RegisterHandler(std::make_shared<vacs::VacsRelay>(this->container->vacsService, weakWebSocket));
        const auto weakPlugin = std::weak_ptr<FlightStripsPlugin>(this->container->plugin);
        // After the recording service, so that both see the same session in a timer tick.
        this->container->radioAudioService = std::make_shared<recordings::RadioAudioService>(
            this->container->filesystem->GetLocalFilePath("session-audio"),
            recordings::CreateWindowsRadioAudio(),
            [](message_callback onMessage, on_connected_callback onConnected) {
                // TrackAudio's port is fixed.
                return std::make_unique<websocket::WebSocket>("ws://127.0.0.1:49080/ws", std::move(onMessage), std::move(onConnected), true);
            },
            [config = this->container->userConfig] { return config->GetRadioAudioRecording(); },
            [weakRecording = std::weak_ptr<recordings::RecordingService>(this->container->recordingService)] {
                const auto recording = weakRecording.lock();
                return recording ? recording->CurrentSession() : std::nullopt;
            },
            [weakPlugin](const std::string& message) {
                if (const auto plugin = weakPlugin.lock()) plugin->Information(message);
            });
        this->container->timedEventHandlers->RegisterHandler(this->container->radioAudioService);
        this->container->recordingService->OnStateChange(
            [window = this->container->recordingWindow,
             weakAudio = std::weak_ptr<recordings::RadioAudioService>(this->container->radioAudioService)] {
                if (const auto audio = weakAudio.lock()) audio->Update();
                window->Refresh();
            });
        this->container->radioAudioUploader = std::make_shared<recordings::RadioAudioUploader>(
            this->container->filesystem->GetLocalFilePath("session-audio"),
            this->container->appConfig->GetApiEnabled() ? recordings::ApiOrigin(this->container->appConfig->GetBaseUrl()) : std::string{},
            [config = this->container->userConfig] { return config->GetRadioAudioUpload(); },
            [weakAuthentication = std::weak_ptr<authentication::AuthenticationService>(this->container->authenticationService)] {
                recordings::RadioAudioUploader::Account account;
                const auto authentication = weakAuthentication.lock();
                if (!authentication) return account;
                const auto state = authentication->GetAuthenticationState();
                if (state != authentication::AUTHENTICATED && state != authentication::REFRESH) return account;
                account.token = authentication->GetAccessToken();
                const auto claims = authentication::AuthenticationService::GetTokenPayload(account.token);
                if (claims && claims->contains("vatsim/cid") && (*claims)["vatsim/cid"].is_string())
                    account.cid = (*claims)["vatsim/cid"].get<std::string>();
                return account;
            },
            [weakRecording = std::weak_ptr<recordings::RecordingService>(this->container->recordingService)] {
                const auto recording = weakRecording.lock();
                return recording ? recording->CurrentSession() : std::nullopt;
            },
            [weakPlugin](const std::string& message) {
                if (const auto plugin = weakPlugin.lock()) plugin->Information(message);
            },
            &http::Http::PutBytes);
        this->container->timedEventHandlers->RegisterHandler(this->container->radioAudioUploader);
        this->container->amanGainLossHandler = std::make_shared<TagItems::AMANGainLossHandler>(
            this->container->amanGainLossStore,
            [weakWebSocket](const std::string& airport) -> std::optional<std::string> {
                const auto webSocket = weakWebSocket.lock();
                if (!webSocket || !webSocket->IsConnected()) return std::nullopt;
                return webSocket->Memberships().IdForAirport(airport);
            },
            [weakPlugin] {
                const auto plugin = weakPlugin.lock();
                return plugin ? plugin->GetConnectionState().relevant_airport : std::string{};
            },
            [weakPlugin] {
                const auto plugin = weakPlugin.lock();
                if (!plugin) return std::string{};
                const auto controller = plugin->ControllerMyself();
                return controller.IsValid() ? std::string(controller.GetCallsign()) : std::string{};
            },
            this->container->appConfig->GetAMANGainLossCallsigns(),
            [config = this->container->userConfig] { return config->GetContinuousHoldGuidance(); });
        this->container->tagItemHandlers->RegisterHandler(
            this->container->amanGainLossHandler, TAG_ITEM_AMAN_GAIN_LOSS);
        const auto weakVacsService = std::weak_ptr<vacs::VacsService>(this->container->vacsService);
        this->container->vacsNextSectorHandler = std::make_shared<TagItems::VacsNextSectorHandler>(
            [weakPlugin] {
                const auto plugin = weakPlugin.lock();
                if (!plugin) return std::string{};
                const auto controller = plugin->ControllerMyself();
                return controller.IsValid() ? std::string(controller.GetCallsign()) : std::string{};
            },
            [weakPlugin](const std::string& callsign) {
                const auto plugin = weakPlugin.lock();
                if (!plugin) return std::string{};
                const auto controller = plugin->ControllerSelect(callsign.c_str());
                return controller.IsValid() ? std::string(controller.GetPositionId()) : std::string{};
            },
            [weakPlugin](const std::string& positionId) {
                const auto plugin = weakPlugin.lock();
                if (!plugin) return std::string{};
                const auto controller = plugin->ControllerSelectByPositionId(positionId.c_str());
                return controller.IsValid() ? std::string(controller.GetCallsign()) : std::string{};
            },
            [weakVacsService] {
                const auto service = weakVacsService.lock();
                if (!service) return false;
                const auto view = service->GetView();
                return view.state == vacs::State::Idle && view.actionable;
            },
            [weakVacsService] {
                const auto service = weakVacsService.lock();
                return service ? service->GetClients() : std::vector<vacs::Client>{};
            });
        this->container->tagItemHandlers->RegisterHandler(
            this->container->vacsNextSectorHandler, TAG_ITEM_VACS_NEXT_SECTOR);
        this->container->unfilteredRadarTargetEventHandlers->RegisterHandler(
            std::make_shared<handlers::EkytApproachTrackingHandler>(this->container->plugin));
        this->container->unfilteredFlightPlanEventHandlers->RegisterHandler(
            std::make_shared<handlers::GroundTagReleaseHandler>(this->container->plugin));
        // Recording observes the same unfiltered traffic, after the handlers that act on it.
        this->container->unfilteredRadarTargetEventHandlers->RegisterHandler(this->container->recordingService);
        this->container->unfilteredFlightPlanEventHandlers->RegisterHandler(this->container->recordingService);
        flightplan::FlightPlanBootstrapper::Bootstrap(*this->container);
        this->container->deIceHandler->SetFlightPlanService(this->container->flightPlanService);
        this->container->tagItemHandlers->RegisterHandler(
            std::make_shared<TagItems::SharedFieldHandler>(
                this->container->flightPlanService, TagItems::SharedFieldHandler::Field::Eat,
                this->container->amanGainLossStore, [weakWebSocket](const std::string& airport) {
                    const auto webSocket = weakWebSocket.lock();
                    return webSocket && webSocket->IsConnected()
                        ? webSocket->Memberships().IdForAirport(airport) : std::string{};
                }), TAG_ITEM_EAT);
        this->container->tagItemHandlers->RegisterHandler(
            std::make_shared<TagItems::SharedFieldHandler>(this->container->flightPlanService, TagItems::SharedFieldHandler::Field::ScratchPad), TAG_ITEM_FS_SCRATCH_PAD);
        this->container->tagItemHandlers->RegisterHandler(
            std::make_shared<TagItems::CdmStateHandler>(this->container->flightPlanService, TagItems::CdmStateHandler::Field::Eobt),
            TAG_ITEM_CDM_EOBT
        );
        this->container->tagItemHandlers->RegisterHandler(
            std::make_shared<TagItems::CdmStateHandler>(this->container->flightPlanService, TagItems::CdmStateHandler::Field::EobtTobt),
            TAG_ITEM_CDM_E_TOBT
        );
        this->container->tagItemHandlers->RegisterHandler(
            std::make_shared<TagItems::CdmStateHandler>(this->container->flightPlanService, TagItems::CdmStateHandler::Field::Phase),
            TAG_ITEM_CDM_PHASE
        );
        this->container->tagItemHandlers->RegisterHandler(
            std::make_shared<TagItems::CdmStateHandler>(this->container->flightPlanService, TagItems::CdmStateHandler::Field::Tobt),
            TAG_ITEM_CDM_TOBT
        );
        this->container->tagItemHandlers->RegisterHandler(
            std::make_shared<TagItems::CdmStateHandler>(this->container->flightPlanService, TagItems::CdmStateHandler::Field::Tsat),
            TAG_ITEM_CDM_TSAT
        );
        this->container->tagItemHandlers->RegisterHandler(
            std::make_shared<TagItems::CdmStateHandler>(this->container->flightPlanService, TagItems::CdmStateHandler::Field::TsatTobtDiff),
            TAG_ITEM_CDM_TSAT_TOBT_DIFF
        );
        this->container->tagItemHandlers->RegisterHandler(
            std::make_shared<TagItems::CdmStateHandler>(this->container->flightPlanService, TagItems::CdmStateHandler::Field::Ttg),
            TAG_ITEM_CDM_TTG
        );
        this->container->tagItemHandlers->RegisterHandler(
            std::make_shared<TagItems::CdmStateHandler>(this->container->flightPlanService, TagItems::CdmStateHandler::Field::Ttot),
            TAG_ITEM_CDM_TTOT
        );
        this->container->tagItemHandlers->RegisterHandler(
            std::make_shared<TagItems::CdmStateHandler>(this->container->flightPlanService, TagItems::CdmStateHandler::Field::Ctot),
            TAG_ITEM_CDM_CTOT
        );
        this->container->tagItemHandlers->RegisterHandler(
            std::make_shared<TagItems::CdmStateHandler>(this->container->flightPlanService, TagItems::CdmStateHandler::Field::FlowMessage),
            TAG_ITEM_CDM_FLOW_MESSAGE
        );
        this->container->tagItemHandlers->RegisterHandler(
            std::make_shared<TagItems::CdmStateHandler>(this->container->flightPlanService, TagItems::CdmStateHandler::Field::Status),
            TAG_ITEM_CDM_STATUS
        );
        this->container->tagItemHandlers->RegisterHandler(
            std::make_shared<TagItems::CdmStateHandler>(this->container->flightPlanService, TagItems::CdmStateHandler::Field::Status),
            TAG_ITEM_CDM_NETWORK_STATUS
        );
        this->container->tagItemHandlers->RegisterHandler(
            std::make_shared<TagItems::CdmStateHandler>(this->container->flightPlanService, TagItems::CdmStateHandler::Field::TobtConfirmedBy),
            TAG_ITEM_CDM_TOBT_CONFIRMED_BY
        );
        this->container->tagItemHandlers->RegisterHandler(
            std::make_shared<TagItems::CdmStateHandler>(this->container->flightPlanService, TagItems::CdmStateHandler::Field::Asrt),
            TAG_ITEM_CDM_ASRT
        );
        this->container->tagItemHandlers->RegisterHandler(
            std::make_shared<TagItems::CdmStateHandler>(this->container->flightPlanService, TagItems::CdmStateHandler::Field::ReadyStartup),
            TAG_ITEM_CDM_READY_STARTUP
        );
        this->container->tagItemHandlers->RegisterHandler(
            std::make_shared<TagItems::CdmStateHandler>(this->container->flightPlanService, TagItems::CdmStateHandler::Field::Tsac),
            TAG_ITEM_CDM_TSAC
        );
        this->container->tagItemHandlers->RegisterHandler(
            std::make_shared<TagItems::CdmStateHandler>(this->container->flightPlanService, TagItems::CdmStateHandler::Field::Asat),
            TAG_ITEM_CDM_ASAT
        );
        this->container->tagItemHandlers->RegisterHandler(
            std::make_shared<TagItems::ClearanceStatusHandler>(this->container->flightPlanService),
            TAG_ITEM_CLEARANCE_STATUS
        );
        this->container->controllerService = std::make_shared<controller::ControllerService>(
            this->container->webSocketService);
        this->container->controllerEventHandlers->RegisterHandler(this->container->controllerService);
        this->container->runwayService = std::make_shared<runway::RunwayService>(
            this->container->webSocketService, this->container->plugin);
        this->container->timedEventHandlers->RegisterHandler(this->container->webSocketService);
        this->container->connectionEventHandlers->RegisterHandler(this->container->runwayService);
        this->container->airportRunwaysChangedEventHandlers->RegisterHandler(this->container->runwayService);
        this->container->routeService = std::make_shared<flightplan::RouteService>(this->container->plugin);
        this->container->messageService = std::make_shared<messages::MessageService>(
            this->container->plugin, this->container->webSocketService, this->container->flightPlanService,
            this->container->standService, this->container->routeService, this->container->runwayService);
        this->container->messageHandlers->RegisterHandler(this->container->messageService);
        this->container->timedEventHandlers->RegisterHandler(this->container->messageService);
        this->container->authenticationEventHandlers->RegisterHandler(this->container->webSocketService);
        this->container->timedEventHandlers->RegisterHandler(
            std::make_shared<handlers::AircraftSelectionHandler>(this->container->plugin, this->container->webSocketService));

        this->container->plugin->Information(std::format("Loaded plugin version {}.", PLUGIN_VERSION));
        Logger::Info(std::format("Loaded plugin version {}.", PLUGIN_VERSION));
    }

    void InitializePlugin::EuroScopeCleanup() {
        this->container->radioAudioUploader->Stop();
        this->container->radioAudioUploader.reset();
        this->container->radioAudioService->Stop();
        this->container->radioAudioService.reset();
        this->container->recordingService->Stop();
        this->container->recordingService.reset();
        this->container->vacsService->Stop();
        this->container->vacsService.reset();
        this->container->controllerEventHandlers->Clear();
        this->container->controllerEventHandlers.reset();
        this->container->flightPlanEventHandlers->Clear();
        this->container->flightPlanEventHandlers.reset();
        this->container->unfilteredFlightPlanEventHandlers->Clear();
        this->container->unfilteredFlightPlanEventHandlers.reset();
        this->container->radarTargetEventHandlers->Clear();
        this->container->radarTargetEventHandlers.reset();
        this->container->unfilteredRadarTargetEventHandlers->Clear();
        this->container->unfilteredRadarTargetEventHandlers.reset();
        this->container->airportRunwaysChangedEventHandlers->Clear();
        this->container->connectionEventHandlers->Clear();
        this->container->connectionEventHandlers.reset();
        this->container->airportRunwaysChangedEventHandlers.reset();
        this->container->timedEventHandlers->Clear();
        this->container->timedEventHandlers.reset();
        this->container->authenticationEventHandlers->Clear();
        this->container->authenticationEventHandlers.reset();
        this->container->messageHandlers->Clear();
        this->container->messageHandlers.reset();
        this->container->tagItemHandlers->Clear();
        this->container->tagItemHandlers.reset();
        this->container->deIceHandler.reset();
        this->container->messageService.reset();
        this->container->filesystem.reset();
        this->container->webSocketService.reset();
        this->container->runwayService.reset();
        this->container->authenticationService.reset();
        this->container->plugin.reset();
        this->container->standService.reset();
        this->container->flightPlanService.reset();
        this->container->routeService.reset();
        this->container.reset();

        Logger::Info("Unloaded!");
    }
}
