#pragma once

#include <optional>
#include <string>
#include <vector>

#include "Colors.h"
#include "Graphics.h"
#include "VacsPanel.h"
#include "authentication/IAuthenticationService.h"
#include "euroscope/EuroScopePlugIn.h"
#include "plugin/IFlightStripsPlugin.h"
#include "recordings/RecordingChoice.h"
#include "websocket/WebSocketService.h"

namespace FlightStrips::graphics {
    struct InfoPanelData {
        authentication::AuthenticationState authenticationState{authentication::NONE};
        std::string authenticatedName;
        ConnectionState connectionState{};
        bool sessionSelectable{false};
        std::string effectiveSession;
        bool connected{false};
        bool backingOff{false};
        bool pending{false};
        std::optional<int> delaySeconds;
        websocket::Stats stats{};
        bool showSettings{false};
        bool showStats{false};
        bool continuousHoldGuidance{false};
        bool radioAudioRecording{false};
        bool radioAudioUpload{false};
        recordings::RecordingState recordingState{recordings::RecordingState::Unavailable};
        vacs::View vacsView{};
        bool vacsEnabled{false};
        bool vacsMiniPreference{false};
    };

    struct InfoPanelItem {
        enum class Kind {
            Label,     // Near the left edge.
            Name,      // Like Label, but muted: it names the value beside it.
            Value,     // Near the right edge.
            Dot,       // The connection's color.
            Separator,
            Heading,   // Folds what is below it; on while unfolded.
            Button,
            Choice,    // One of a pair; on while chosen.
            Checkbox,
        };
        Kind kind;
        RECT rect;
        std::string text;
        int objectId{0};
        bool on{false};
        const char* help{nullptr};
    };
    struct InfoPanelLayout {
        // Everything below the title bar, except the VACS section.
        std::vector<InfoPanelItem> items;
        RECT vacs{};
        int height{0};
    };

    // The only place that decides what is shown where. Clicks, drawing and the
    // height follow from it.
    [[nodiscard]] InfoPanelLayout CalculateInfoPanelLayout(const InfoPanelData& data, const RECT& menubar);
    [[nodiscard]] int CalculateInfoPanelContentHeight(const InfoPanelData& data);
    [[nodiscard]] std::string GetInfoPanelStatus(const InfoPanelData& data);
    [[nodiscard]] std::string GetInfoPanelRoleLabel(websocket::ClientState role);
    [[nodiscard]] std::string GetInfoPanelMaster(const InfoPanelData& data);
    [[nodiscard]] RECT ClampRectToBounds(const RECT& rect, const RECT& bounds);
    // The title bar of a panel with this much below it, where the controller
    // placed it or as close to that as the whole panel fits.
    [[nodiscard]] RECT PlaceInfoPanel(POINT placed, int heightBelow, const RECT& radarArea);

    void DrawInfoPanel(EuroScopePlugIn::CRadarScreen* screen,
                       Graphics& graphics,
                       const Colors& colors,
                       const RECT& menubar,
                       const InfoPanelData& data,
                       bool isMinimized);
}
