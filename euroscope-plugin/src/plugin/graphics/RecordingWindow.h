#pragma once

#include <functional>
#include <map>
#include <optional>
#include <string>
#include <vector>

#include "Colors.h"
#include "Graphics.h"
#include "euroscope/EuroScopePlugIn.h"
#include "recordings/RecordingChoice.h"

namespace FlightStrips::graphics {
    // Shared by all radar screens, so that each shows the same.
    struct RecordingWindowState {
        bool isOpen{false};
        // Empty until the window is first opened.
        std::optional<POINT> position;
        // How to redraw each radar screen.
        std::map<const void*, std::function<void()>> screens;

        void Refresh() const { for (const auto& [screen, refresh] : screens) refresh(); }
    };

    struct RecordingWindowButton {
        int objectId;
        const char* label;
    };
    struct RecordingWindowContent {
        // At most 42 characters each: a longer one wraps over its neighbors.
        std::vector<const char*> lines;
        std::vector<RecordingWindowButton> buttons;
    };
    struct RecordingWindowLayout {
        RECT window{};
        RECT header{};
        std::vector<RECT> lines;
        std::vector<RECT> buttons;
    };

    // Empty when there is nothing to record.
    [[nodiscard]] std::optional<RecordingWindowContent> BuildRecordingWindow(recordings::RecordingState state);
    [[nodiscard]] RecordingWindowLayout CalculateRecordingWindowLayout(const RecordingWindowContent& content, POINT position);
    // Below the title bar, or above or beside it when there is no room, so that
    // a second click on the icon cannot hit a button of the window.
    [[nodiscard]] POINT PlaceRecordingWindow(const RecordingWindowContent& content, const RECT& menubar, const RECT& radarArea);
    // In the title bar, so it also shows while the panel is minimized.
    [[nodiscard]] RECT CalculateRecordingIconRect(const RECT& menubar);

    // A record button: a ring with a red center, or crossed out while off.
    void DrawRecordingIcon(EuroScopePlugIn::CRadarScreen* screen, Graphics& graphics, const Colors& colors,
                           const RECT& menubar, recordings::RecordingState state);
    void DrawRecordingWindow(EuroScopePlugIn::CRadarScreen* screen, Graphics& graphics, const Colors& colors,
                             const RecordingWindowContent& content, POINT position);
}
