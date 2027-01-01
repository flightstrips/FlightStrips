#include "RecordingWindow.h"

#include "InfoScreenObjectIds.h"

namespace FlightStrips::graphics {
    namespace {
        constexpr int WindowWidth = 320;
        constexpr int HeaderHeight = 17;
        constexpr int LineHeight = 15;
        constexpr int ButtonWidth = 120;
        constexpr int ButtonHeight = 18;
        constexpr int Padding = 8;
    }

    std::optional<RecordingWindowContent> BuildRecordingWindow(const recordings::RecordingState state) {
        switch (state) {
            case recordings::RecordingState::Recording:
                return RecordingWindowContent{
                    {"This session is being recorded.",
                     "If you stop, what was recorded is kept.",
                     "Nothing more is recorded until you start",
                     "again, restart EuroScope or are offline",
                     "for over 10 minutes."},
                    {{InfoScreenObjectIds::RecordingStop, "Stop recording"},
                     {InfoScreenObjectIds::RecordingClose, "Close"}}};
            case recordings::RecordingState::Off:
                return RecordingWindowContent{
                    {"This session is not being recorded.",
                     "Radar and strips are recorded from the",
                     "moment you start."},
                    {{InfoScreenObjectIds::RecordingStart, "Start recording"},
                     {InfoScreenObjectIds::RecordingClose, "Close"}}};
            case recordings::RecordingState::Unavailable:
            default:
                return std::nullopt;
        }
    }

    RecordingWindowLayout CalculateRecordingWindowLayout(const RecordingWindowContent& content, const POINT position) {
        RecordingWindowLayout layout;
        const int right = position.x + WindowWidth;
        layout.header = {position.x, position.y, right, position.y + HeaderHeight};
        int y = layout.header.bottom + Padding;
        for (std::size_t i = 0; i < content.lines.size(); ++i) {
            layout.lines.push_back({position.x + Padding, y, right - Padding, y + LineHeight});
            y += LineHeight;
        }
        y += Padding;
        int x = position.x + Padding;
        for (std::size_t i = 0; i < content.buttons.size(); ++i) {
            layout.buttons.push_back({x, y, x + ButtonWidth, y + ButtonHeight});
            x += ButtonWidth + Padding;
        }
        layout.window = {position.x, position.y, right, y + ButtonHeight + Padding};
        return layout;
    }

    POINT PlaceRecordingWindow(const RecordingWindowContent& content, const RECT& menubar, const RECT& radarArea) {
        constexpr int gap = 2;
        const auto window = CalculateRecordingWindowLayout(content, {menubar.left, menubar.bottom + gap}).window;
        if (window.bottom <= radarArea.bottom) return {window.left, window.top};
        const int above = menubar.top - gap - (window.bottom - window.top);
        if (above >= radarArea.top) return {window.left, above};
        const int right = menubar.right + gap;
        return {right + WindowWidth <= radarArea.right ? right : menubar.left - gap - WindowWidth, menubar.top};
    }

    RECT CalculateRecordingIconRect(const RECT& menubar) {
        return {menubar.right - 89, menubar.top + 2, menubar.right - 78, menubar.top + 13};
    }

    void DrawRecordingIcon(EuroScopePlugIn::CRadarScreen* screen, Graphics& graphics, const Colors& colors,
                           const RECT& menubar, const recordings::RecordingState state) {
        if (state == recordings::RecordingState::Unavailable) return;
        const bool recording = state == recordings::RecordingState::Recording;
        const RECT icon = CalculateRecordingIconRect(menubar);
        graphics.DrawEllipse(colors.buttonPen.get(), icon);
        if (recording) {
            graphics.FillEllipse(colors.redBrush.get(), {icon.left + 3, icon.top + 3, icon.right - 2, icon.bottom - 2});
            graphics.DrawString("REC", {icon.right + 3, menubar.top, icon.right + 28, menubar.bottom}, colors.whiteBrush.get(), Gdiplus::StringAlignmentNear, true);
        } else {
            graphics.DrawLine(colors.buttonPen.get(), icon.left, icon.bottom, icon.right, icon.top);
        }
        if (screen) screen->AddScreenObject(InfoScreenObjectIds::RecordingIcon, "", {icon.left, icon.top, recording ? icon.right + 28 : icon.right, icon.bottom}, false,
            recording ? "This session is being recorded. Click for options." : "This session is not being recorded. Click for options.");
    }

    void DrawRecordingWindow(EuroScopePlugIn::CRadarScreen* screen, Graphics& graphics, const Colors& colors,
                             const RecordingWindowContent& content, const POINT position) {
        const auto layout = CalculateRecordingWindowLayout(content, position);
        graphics.FillRect(colors.backgroundBrush.get(), layout.window);
        graphics.FillRect(colors.headerBrush.get(), layout.header);
        graphics.DrawString("Session recording", layout.header, colors.whiteBrush.get(), Gdiplus::StringAlignmentNear);
        graphics.DrawRect(colors.separatorPen.get(), layout.window);
        // The whole window, so that clicks beside a button do not reach the radar.
        if (screen) screen->AddScreenObject(InfoScreenObjectIds::RecordingWindow, "", layout.window, true, nullptr);
        for (std::size_t i = 0; i < content.lines.size(); ++i) {
            graphics.DrawString(content.lines[i], layout.lines[i], colors.whiteBrush.get(), Gdiplus::StringAlignmentNear, true);
        }
        for (std::size_t i = 0; i < content.buttons.size(); ++i) {
            graphics.FillRect(colors.headerBrush.get(), layout.buttons[i]);
            graphics.DrawRect(colors.separatorPen.get(), layout.buttons[i]);
            graphics.DrawString(content.buttons[i].label, layout.buttons[i], colors.whiteBrush.get(), Gdiplus::StringAlignmentCenter, true);
            if (screen) screen->AddScreenObject(content.buttons[i].objectId, "", layout.buttons[i], false, nullptr);
        }
    }
}
