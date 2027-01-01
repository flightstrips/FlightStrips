#include "InfoPanel.h"

#include "InfoScreenObjectIds.h"
#include "RecordingWindow.h"

namespace FlightStrips::graphics {
    namespace {
        constexpr int SettingHeight = 18;

        std::string FormatCount(const int n) {
            if (n < 1000) return std::to_string(n);
            if (n < 1000000) return std::format("{:.1f}K", n / 1000.0);
            return std::format("{:.1f}M", n / 1000000.0);
        }
    }

    int CalculateInfoPanelContentHeight(const InfoPanelData& data) {
        int contentHeight = 83 + (data.sessionSelectable ? 28 : 16) + 25 + 5 + 16 + 66 + 2 * SettingHeight;
        if (data.showStats) {
            if (data.connected) {
                contentHeight += 39;
            }
            contentHeight += 16;
        }

        return contentHeight;
    }

    int CalculateVacsSectionTop(const InfoPanelData& data, const RECT& menubar) {
        return menubar.bottom + 58 + 9 + (data.sessionSelectable ? 28 : 16) + 19 + 16 + 8;
    }

    AuthenticationButtonLayout CalculateAuthenticationButtonLayout(const InfoPanelData& data, const int left, const int right, const int y) {
        if (data.authenticationState != authentication::AUTHENTICATED) {
            return {
                .authenticationButtonRect = {left + 5, y + 38, right - 70, y + 54},
                .openAppButtonRect = std::nullopt,
            };
        }

        return {
            .authenticationButtonRect = {left + 5, y + 38, left + 73, y + 54},
            .openAppButtonRect = RECT{left + 77, y + 38, right - 5, y + 54},
        };
    }

    std::string GetInfoPanelRoleLabel(const websocket::ClientState role) {
        switch (role) {
            case websocket::STATE_MASTER:
                return "MASTER";
            case websocket::STATE_SLAVE:
                return "SLAVE";
            case websocket::STATE_OBSERVER:
                return "OBS";
            default:
                return "SYNC";
        }
    }

    std::string GetInfoPanelMasterLabel(const InfoPanelData& data) {
        if (!data.connected) {
            return "Master: Unknown";
        }

        return data.stats.masterCallsign.empty() ? "Master: None" : std::format("Master: {}", data.stats.masterCallsign);
    }

    RECT ClampRectToBounds(const RECT& rect, const RECT& bounds) {
        const int boundsWidth = bounds.right - bounds.left;
        const int boundsHeight = bounds.bottom - bounds.top;
        if (boundsWidth <= 0 || boundsHeight <= 0) {
            return rect;
        }

        const int width = std::max(0L, rect.right - rect.left);
        const int height = std::max(0L, rect.bottom - rect.top);
        const int left = boundsWidth >= width
                             ? std::clamp(rect.left, bounds.left, bounds.right - width)
                             : bounds.left;
        const int top = boundsHeight >= height
                            ? std::clamp(rect.top, bounds.top, bounds.bottom - height)
                            : bounds.top;
        return {left, top, left + width, top + height};
    }

    void DrawInfoPanel(EuroScopePlugIn::CRadarScreen* screen,
                       Graphics& graphics,
                       const Colors& colors,
                       const RECT& menubar,
                       const InfoPanelData& data,
                       const bool isMinimized) {
        if (screen) screen->AddScreenObject(InfoScreenObjectIds::Window, "", menubar, true, nullptr);

        const RECT closeButton = {menubar.right - 12, menubar.top + 3, menubar.right - 3, menubar.bottom - 3};
        if (screen) screen->AddScreenObject(InfoScreenObjectIds::CloseButton, "", closeButton, false, nullptr);
        const RECT minimizeButton = {menubar.right - 30, menubar.top + 3, menubar.right - 18, menubar.bottom - 3};
        if (screen) screen->AddScreenObject(InfoScreenObjectIds::MinimizeButton, "", minimizeButton, false, nullptr);

        if (!isMinimized) {
            const RECT windowRect = {menubar.left, menubar.top, menubar.right, menubar.bottom + CalculateInfoPanelContentHeight(data)};
            graphics.FillRect(colors.backgroundBrush.get(), windowRect);
            graphics.DrawRect(colors.backgroundPen.get(), windowRect);
        }

        const Gdiplus::Brush* dotBrush = data.connected ? colors.greenBrush.get()
                                       : data.backingOff ? colors.redBrush.get()
                                       : data.pending    ? colors.orangeBrush.get()
                                                         : colors.redBrush.get();

        graphics.FillRect(colors.headerBrush.get(), menubar);
        graphics.DrawString("FlightStrips", menubar, colors.whiteBrush.get(), Gdiplus::StringAlignmentNear);
        graphics.DrawXButton(colors.buttonPen.get(), closeButton);
        graphics.DrawLineButton(colors.buttonPen.get(), minimizeButton);
        const RECT headerDot = {menubar.right - 44, menubar.top + 4, menubar.right - 36, menubar.top + 12};
        graphics.FillEllipse(dotBrush, headerDot);
        DrawRecordingIcon(screen, graphics, colors, menubar, data.recordingState);

        if (isMinimized) {
            if (data.vacsEnabled && data.vacsMiniPreference) DrawVacsPanel(screen, graphics, colors, menubar.left, menubar.top, true, true, true, data.vacsView);
            return;
        }

        const int left = menubar.left + 5;
        const int right = menubar.right - 5;
        int y = menubar.bottom;

        const RECT authTextRect = {left, y + 4, right, y + 34};
        std::string buttonText;
        switch (data.authenticationState) {
            case authentication::LOGIN:
                graphics.DrawString("Logging in...", authTextRect, colors.whiteBrush.get(), Gdiplus::StringAlignmentNear);
                buttonText = "Cancel";
                break;
            case authentication::REFRESH:
                graphics.DrawString("Refreshing token...", authTextRect, colors.whiteBrush.get(), Gdiplus::StringAlignmentNear);
                buttonText = "No action";
                break;
            case authentication::AUTHENTICATED:
                graphics.DrawString(std::format("Logged in as:\n{}", data.authenticatedName),
                                    authTextRect,
                                    colors.whiteBrush.get(),
                                    Gdiplus::StringAlignmentNear);
                buttonText = "Logout";
                break;
            case authentication::NONE:
            default:
                graphics.DrawString("Logged out.", authTextRect, colors.whiteBrush.get(), Gdiplus::StringAlignmentNear);
                buttonText = "Login";
                break;
        }

        const auto authButtonLayout = CalculateAuthenticationButtonLayout(data, left, right, y);
        graphics.FillRect(colors.headerBrush.get(), authButtonLayout.authenticationButtonRect);
        graphics.DrawString(buttonText,
                            authButtonLayout.authenticationButtonRect,
                            colors.whiteBrush.get(),
                            Gdiplus::StringAlignmentCenter);
        if (screen) screen->AddScreenObject(InfoScreenObjectIds::AuthenticationButton, "", authButtonLayout.authenticationButtonRect, false, nullptr);
        if (authButtonLayout.openAppButtonRect.has_value()) {
            graphics.FillRect(colors.headerBrush.get(), authButtonLayout.openAppButtonRect.value());
            graphics.DrawString("Open App",
                                authButtonLayout.openAppButtonRect.value(),
                                colors.whiteBrush.get(),
                                Gdiplus::StringAlignmentCenter);
            if (screen) screen->AddScreenObject(InfoScreenObjectIds::OpenAppButton, "", authButtonLayout.openAppButtonRect.value(), false, nullptr);
        }

        y += 58;
        graphics.DrawHLine(colors.separatorPen.get(), menubar.left + 3, y + 4, menubar.right - 3);
        y += 9;

        if (data.sessionSelectable) {
            const RECT sessionLabelRect = {left, y, right, y + 12};
            graphics.DrawString("Session mode", sessionLabelRect, colors.whiteBrush.get(), Gdiplus::StringAlignmentNear);
            y += 12;

            const RECT liveButtonRect = {left, y, left + 70, y + 16};
            const RECT sweatboxButtonRect = {left + 74, y, right, y + 16};
            const bool liveSelected = !data.connectionState.prefer_sweatbox;
            const bool sweatboxSelected = data.connectionState.prefer_sweatbox;

            const auto drawModeButton = [&](const RECT& rect, const char* text, const bool selected) {
                graphics.FillRect(selected ? colors.greenBrush.get() : colors.backgroundBrush.get(), rect);
                graphics.DrawRect(colors.buttonPen.get(), rect);
                graphics.DrawString(text,
                                    rect,
                                    selected ? colors.backgroundBrush.get() : colors.whiteBrush.get(),
                                    Gdiplus::StringAlignmentCenter);
            };

            drawModeButton(liveButtonRect, "LIVE", liveSelected);
            drawModeButton(sweatboxButtonRect, "SWEATBOX", sweatboxSelected);
            if (screen) screen->AddScreenObject(InfoScreenObjectIds::SessionLiveButton, "", liveButtonRect, false, nullptr);
            if (screen) screen->AddScreenObject(InfoScreenObjectIds::SessionSweatboxButton, "", sweatboxButtonRect, false, nullptr);
            y += 16;
        } else {
            const RECT sessionRect = {left, y, right, y + 16};
            graphics.DrawString(std::format("Session  {}", data.effectiveSession),
                                sessionRect,
                                colors.whiteBrush.get(),
                                Gdiplus::StringAlignmentNear);
            y += 16;
        }

        const std::string statusText = data.connected ? "Connected"
                                     : data.backingOff ? (data.delaySeconds.has_value() ? std::format("Retry in {}s", data.delaySeconds.value()) : "Retrying...")
                                     : data.pending    ? (data.delaySeconds.has_value() ? std::format("Syncing  ({}s)", data.delaySeconds.value()) : "Connecting...")
                                                       : "Disconnected";

        const RECT dotRect = {left, y + 4, left + 8, y + 12};
        graphics.FillEllipse(dotBrush, dotRect);
        const RECT statusLabelRect = {left + 13, y, right, y + 16};
        graphics.DrawString(statusText, statusLabelRect, colors.whiteBrush.get(), Gdiplus::StringAlignmentNear);
        y += 19;

        const RECT masterRect = {left, y, right, y + 16};
        graphics.DrawString(GetInfoPanelMasterLabel(data), masterRect, colors.whiteBrush.get(), Gdiplus::StringAlignmentNear);
        y += 16;

        graphics.DrawHLine(colors.separatorPen.get(), menubar.left + 3, y + 3, menubar.right - 3);
        y += 8;

        DrawVacsPanel(screen, graphics, colors, menubar.left, y, false, data.vacsEnabled, data.vacsMiniPreference, data.vacsView);
        y += 66;

        const auto drawSetting = [&](const int objectId, const char* label, const char* help, const bool enabled) {
            const RECT row = {left, y, right, y + SettingHeight};
            const RECT checkbox = {left, y + 4, left + 9, y + 13};
            graphics.DrawRect(colors.buttonPen.get(), checkbox);
            if (enabled) graphics.DrawXButton(colors.buttonPen.get(), checkbox);
            graphics.DrawString(label, {left + 14, y, right, row.bottom}, colors.whiteBrush.get(), Gdiplus::StringAlignmentNear);
            if (screen) screen->AddScreenObject(objectId, "", row, false, help);
            y += SettingHeight;
        };
        drawSetting(InfoScreenObjectIds::ContinuousHoldGuidance, "G/L throughout hold",
                    "Show AMAN G/L even when holding loss exceeds four minutes.", data.continuousHoldGuidance);
        drawSetting(InfoScreenObjectIds::RadioAudioRecording, "Record radio audio",
                    "Save TrackAudio sound, and your microphone during push-to-talk, on this PC while your session is recorded.",
                    data.radioAudioRecording);

        const RECT vacsStatsToggleRect = {left, y, right, y + 14};
        if (screen) screen->AddScreenObject(InfoScreenObjectIds::StatsToggle, "", vacsStatsToggleRect, false, nullptr);
        graphics.DrawString(data.showStats ? "Stats  [-]" : "Stats  [+]",
                            vacsStatsToggleRect,
                            colors.whiteBrush.get(),
                            Gdiplus::StringAlignmentNear);
        y += 14;

        if (!data.showStats) {
            return;
        }

        if (data.connected) {
            const std::string connectionType = GetEffectiveSessionShortName(data.connectionState);
            const std::string role = GetInfoPanelRoleLabel(data.stats.role);

            const RECT infoRow1 = {left + 2, y, right, y + 13};
            graphics.DrawString(data.connectionState.callsign, infoRow1, colors.whiteBrush.get(), Gdiplus::StringAlignmentNear);
            y += 13;

            const RECT infoRow2 = {left + 2, y, right, y + 13};
            graphics.DrawString(std::format("{}  {}", data.connectionState.primary_frequency, data.connectionState.relevant_airport),
                                infoRow2,
                                colors.whiteBrush.get(),
                                Gdiplus::StringAlignmentNear);
            y += 13;

            const RECT infoRow3 = {left + 2, y, right, y + 13};
            graphics.DrawString(std::format("{}  {}", role, connectionType),
                                infoRow3,
                                colors.whiteBrush.get(),
                                Gdiplus::StringAlignmentNear);
            y += 13;
        }

        y += 3;
        const RECT statsRect = {left + 2, y, right, y + 13};
        graphics.DrawString(std::format("TX {}   RX {}   Q {}",
                                        FormatCount(data.stats.tx),
                                        FormatCount(data.stats.rx),
                                        FormatCount(data.stats.queued)),
                            statsRect,
                            colors.whiteBrush.get(),
                            Gdiplus::StringAlignmentNear);
    }
}
