#include "Container.h"
#include "recordings/RadioAudioService.h"
#include "recordings/RecordingService.h"
#include "vacs/VacsService.h"
#include "plugin/FlightStripsPlugin.h"
#include "filesystem/FileSystem.h"
#include "stands/StandService.h"
#include "handlers/FlightPlanEventHandlers.h"
#include "handlers/ControllerEventHandlers.h"
#include "handlers/TimedEventHandlers.h"
#include "handlers/RadarTargetEventHandlers.h"
#include "handlers/ConnectionEventHandlers.h"
#include"flightplan/FlightPlanService.h"
#include "configuration/AppConfig.h"
#include "configuration/UserConfig.h"
#include "authentication/AuthenticationService.h"
#include "websocket/WebSocketService.h"
#include "runway/RunwayService.h"
#include "controller/ControllerService.h"
#include "handlers/MessageHandlers.h"
#include "messages/MessageService.h"
#include "flightplan/RouteService.h"
#include "handlers/AuthenticationEventHandlers.h"
#include "tag_items/TagItemHandlers.h"
#include "tag_items/DeIceHandler.h"

namespace FlightStrips {
    Container::Container() = default;
    Container::~Container() = default;
    Container::Container(Container&&) noexcept = default;
    auto Container::operator=(Container&&) noexcept -> Container& = default;
}

