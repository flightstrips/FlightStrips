#pragma once
namespace FlightStrips::recordings { class RecordingService; class RadioAudioService; class RadioAudioUploader; }
namespace FlightStrips::vacs { class VacsService; }

namespace FlightStrips::messages { class MessageService; }

namespace FlightStrips::controller {
    class ControllerService;
}

namespace FlightStrips::runway {
    class RunwayService;
}

namespace FlightStrips::websocket {
    class WebSocketService;
}

namespace FlightStrips {
	namespace aman { class AMANGainLossStore; }
	namespace TagItems { class AMANGainLossHandler; }
    class FlightStripsPlugin;
    namespace authentication {
        class AuthenticationService;
    }
    namespace filesystem {
        class FileSystem;
    }
    namespace stands {
        class StandService;
    }
    namespace configuration {
        class AppConfig;
        class UserConfig;
    }
    namespace handlers {
        class AuthenticationEventHandlers;
        class MessageHandlers;
        class ConnectionEventHandlers;
        class FlightPlanEventHandlers;
        class ControllerEventHandlers;
        class TimedEventHandlers;
        class AirportRunwaysChangedEventHandlers;
        class RadarTargetEventHandlers;
    }
    namespace flightplan {
        class RouteService;
        class FlightPlanService;
    }
    namespace TagItems {
        class TagItemHandlers;
        class DeIceHandler;
        class VacsNextSectorHandler;
    }
    namespace graphics {
        struct PdcClearancePopupState;
        struct RecordingWindowState;
    }
}

namespace EuroScopePlugIn {
    class CFlightPlan;
}

namespace FlightStrips {
    using Container = struct Container {
        Container();
        ~Container();
        Container(const Container&) = delete;
        Container(Container&&) noexcept;
        auto operator=(const Container&) -> Container& = delete;
        auto operator=(Container&&) noexcept -> Container&;

        // The plugin
        std::shared_ptr<FlightStripsPlugin> plugin;

        // Authentication
        std::shared_ptr<authentication::AuthenticationService> authenticationService;
        std::shared_ptr<recordings::RecordingService> recordingService;
        std::shared_ptr<recordings::RadioAudioService> radioAudioService;
        std::shared_ptr<recordings::RadioAudioUploader> radioAudioUploader;

        // FileSystem
        std::unique_ptr<filesystem::FileSystem> filesystem;

        // Config
        std::shared_ptr<configuration::AppConfig> appConfig;
        std::shared_ptr<configuration::UserConfig> userConfig;

        // event collections
        std::shared_ptr<handlers::ControllerEventHandlers> controllerEventHandlers;
        std::shared_ptr<handlers::FlightPlanEventHandlers> flightPlanEventHandlers;
        std::shared_ptr<handlers::FlightPlanEventHandlers> unfilteredFlightPlanEventHandlers;
        std::shared_ptr<handlers::RadarTargetEventHandlers> radarTargetEventHandlers;
        std::shared_ptr<handlers::RadarTargetEventHandlers> unfilteredRadarTargetEventHandlers;
        std::shared_ptr<handlers::TimedEventHandlers> timedEventHandlers;
        std::shared_ptr<handlers::AirportRunwaysChangedEventHandlers> airportRunwaysChangedEventHandlers;
        std::shared_ptr<handlers::ConnectionEventHandlers> connectionEventHandlers;
        std::shared_ptr<handlers::MessageHandlers> messageHandlers;
        std::shared_ptr<handlers::AuthenticationEventHandlers> authenticationEventHandlers;
        std::shared_ptr<TagItems::TagItemHandlers> tagItemHandlers;
		std::shared_ptr<aman::AMANGainLossStore> amanGainLossStore;

        // tag items
        std::shared_ptr<TagItems::DeIceHandler> deIceHandler;
        std::shared_ptr<TagItems::AMANGainLossHandler> amanGainLossHandler;
        std::shared_ptr<TagItems::VacsNextSectorHandler> vacsNextSectorHandler;

        // PDC clearance popup shared state
        std::shared_ptr<graphics::PdcClearancePopupState> pdcPopup;
        std::shared_ptr<graphics::RecordingWindowState> recordingWindow;

        // flight plan
        std::shared_ptr<flightplan::FlightPlanService> flightPlanService;
        std::shared_ptr<flightplan::RouteService> routeService;

        // controller
        std::shared_ptr<controller::ControllerService> controllerService;

        // Stands
        std::shared_ptr<stands::StandService> standService;

        // Websocket
        std::shared_ptr<websocket::WebSocketService> webSocketService;
        std::shared_ptr<vacs::VacsService> vacsService;

        // Runway
        std::shared_ptr<runway::RunwayService> runwayService;

        // Messages
        std::shared_ptr<messages::MessageService> messageService;
    };

}

