#include "InfoPanel.h"

#include "InfoScreenObjectIds.h"
#include "RecordingWindow.h"

namespace FlightStrips::graphics {
    namespace {
        constexpr int Margin = 6;
        constexpr int RowHeight = 16;
        constexpr int ButtonGap = 4;
        constexpr int SeparatorHeight = 9;

        std::string FormatCount(const int n) {
            if (n < 1000) return std::to_string(n);
            if (n < 1000000) return std::format("{:.1f}K", n / 1000.0);
            return std::format("{:.1f}M", n / 1000000.0);
        }
    }

    InfoPanelLayout CalculateInfoPanelLayout(const InfoPanelData& data, const RECT& menubar) {
        using Kind = InfoPanelItem::Kind;
        InfoPanelLayout layout;
        const int left = menubar.left + Margin;
        const int right = menubar.right - Margin;
        const int middle = (left + right) / 2;
        int y = menubar.bottom + 4;

        const auto add = [&](const Kind kind, const RECT& rect, std::string text = {}, const int objectId = 0,
                             const bool on = false, const char* help = nullptr) {
            layout.items.push_back({kind, rect, std::move(text), objectId, on, help});
        };
        const auto addSeparator = [&] {
            add(Kind::Separator, {left, y, right, y + SeparatorHeight});
            y += SeparatorHeight;
        };
        const auto addPair = [&](const char* name, std::string value) {
            const int split = left + 72;
            add(Kind::Name, {left, y, split, y + RowHeight}, name);
            add(Kind::Value, {split, y, right, y + RowHeight}, std::move(value));
            y += RowHeight;
        };
        const auto addHeading = [&](const char* text, const int objectId, const bool open) {
            add(Kind::Heading, {left, y, right, y + RowHeight}, text, objectId, open);
            y += RowHeight;
        };
        const auto addCheckbox = [&](const char* text, const int objectId, const bool on, const char* help) {
            add(Kind::Checkbox, {left, y, right, y + RowHeight}, text, objectId, on, help);
            y += RowHeight;
        };

        const auto addAccount = [&] {
            const bool refreshing = data.authenticationState == authentication::REFRESH;
            if (refreshing || data.authenticationState == authentication::AUTHENTICATED) {
                add(Kind::Label, {left, y, right, y + RowHeight}, refreshing ? "Refreshing login..." : data.authenticatedName);
                y += RowHeight + 1;
                add(Kind::Button, {left, y, middle - ButtonGap / 2, y + RowHeight}, "Open App", InfoScreenObjectIds::OpenAppButton);
                // A login that is being refreshed cannot be ended.
                if (!refreshing) add(Kind::Button, {middle + ButtonGap / 2, y, right, y + RowHeight}, "Logout", InfoScreenObjectIds::AuthenticationButton);
                y += RowHeight;
                return;
            }
            const bool loggingIn = data.authenticationState == authentication::LOGIN;
            add(Kind::Label, {left, y, right, y + RowHeight}, loggingIn ? "Logging in..." : "Not logged in");
            y += RowHeight + 1;
            add(Kind::Button, {left, y, right, y + RowHeight}, loggingIn ? "Cancel" : "Login", InfoScreenObjectIds::AuthenticationButton);
            y += RowHeight;
        };

        // Nothing works without a login, so until then it comes first.
        const bool accountFirst = data.authenticationState == authentication::NONE || data.authenticationState == authentication::LOGIN;
        if (accountFirst) {
            addAccount();
            addSeparator();
        }

        add(Kind::Dot, {left, y + 4, left + 8, y + 12});
        const bool showCallsign = data.connected && !data.connectionState.callsign.empty();
        const int statusRight = showCallsign ? left + 82 : right;
        add(Kind::Label, {left + 13, y, statusRight, y + RowHeight}, GetInfoPanelStatus(data));
        if (showCallsign) add(Kind::Value, {statusRight, y, right, y + RowHeight}, data.connectionState.callsign);
        y += RowHeight;
        addPair("Master", GetInfoPanelMaster(data));
        if (data.sessionSelectable) {
            y += 1;
            const bool sweatbox = data.connectionState.prefer_sweatbox;
            add(Kind::Choice, {left, y, middle - ButtonGap / 2, y + RowHeight}, "LIVE", InfoScreenObjectIds::SessionLiveButton, !sweatbox);
            add(Kind::Choice, {middle + ButtonGap / 2, y, right, y + RowHeight}, "SWEATBOX", InfoScreenObjectIds::SessionSweatboxButton, sweatbox);
            y += RowHeight;
        } else {
            addPair("Session", data.effectiveSession);
        }

        addSeparator();
        layout.vacs = {menubar.left, y, menubar.right, y + CalculateVacsSectionHeight(data.vacsView)};
        y = layout.vacs.bottom;

        addSeparator();
        addHeading("Settings", InfoScreenObjectIds::SettingsToggle, data.showSettings);
        if (data.showSettings) {
            addCheckbox("G/L throughout hold", InfoScreenObjectIds::ContinuousHoldGuidance, data.continuousHoldGuidance,
                        "Show AMAN G/L even when holding loss exceeds four minutes.");
            addCheckbox("Record radio audio", InfoScreenObjectIds::RadioAudioRecording, data.radioAudioRecording,
                        "Save TrackAudio sound, and your microphone during push-to-talk, on this PC, also for a session you chose not to record.");
            addCheckbox("Upload radio audio", InfoScreenObjectIds::RadioAudioUpload, data.radioAudioUpload,
                        "Upload recorded radio audio with your session, so that you can play it in Playback. Nobody else can hear it.");
            addCheckbox("VACS when minimized", InfoScreenObjectIds::VacsMiniPreference, data.vacsMiniPreference,
                        "Keep the VACS call controls while the panel is minimized. Does not change a call.");
        }

        addSeparator();
        addHeading("Statistics", InfoScreenObjectIds::StatsToggle, data.showStats);
        if (data.showStats) {
            if (data.connected) {
                addPair("Frequency", data.connectionState.primary_frequency);
                addPair("Airport", data.connectionState.relevant_airport);
                addPair("Role", GetInfoPanelRoleLabel(data.stats.role) + " " + GetEffectiveSessionShortName(data.connectionState));
            }
            addPair("Sent", FormatCount(data.stats.tx));
            addPair("Received", FormatCount(data.stats.rx));
            addPair("Queued", FormatCount(data.stats.queued));
        }

        if (!accountFirst) {
            addSeparator();
            addAccount();
        }
        layout.height = y + 5 - menubar.bottom;
        return layout;
    }

    int CalculateInfoPanelContentHeight(const InfoPanelData& data) {
        return CalculateInfoPanelLayout(data, {0, 0, PanelWidth, PanelHeaderHeight}).height;
    }

    std::string GetInfoPanelStatus(const InfoPanelData& data) {
        if (data.connected) return "Connected";
        if (data.backingOff) return data.delaySeconds ? std::format("Retry in {}s", *data.delaySeconds) : "Retrying...";
        if (data.pending) return data.delaySeconds ? std::format("Syncing ({}s)", *data.delaySeconds) : "Connecting...";
        return "Disconnected";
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

    std::string GetInfoPanelMaster(const InfoPanelData& data) {
        if (!data.connected) {
            return "Unknown";
        }

        return data.stats.masterCallsign.empty() ? "None" : data.stats.masterCallsign;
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

    RECT PlaceInfoPanel(const POINT placed, const int heightBelow, const RECT& radarArea) {
        const auto panel = ClampRectToBounds(
            {placed.x, placed.y, placed.x + PanelWidth, placed.y + PanelHeaderHeight + heightBelow}, radarArea);
        return {panel.left, panel.top, panel.right, panel.top + PanelHeaderHeight};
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

        const auto layout = CalculateInfoPanelLayout(data, menubar);
        if (!isMinimized) {
            const RECT windowRect = {menubar.left, menubar.top, menubar.right, menubar.bottom + layout.height};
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
            if (data.vacsEnabled && data.vacsMiniPreference) DrawVacsPanel(screen, graphics, colors, menubar.left, menubar.top, true, true, data.vacsView);
            return;
        }

        const auto drawText = [&](const std::string& text, const RECT& rect, const Gdiplus::Brush* brush, const Gdiplus::StringAlignment alignment) {
            graphics.DrawString(graphics.FitStringToWidth(text, rect, true), rect, brush, alignment, true);
        };
        DrawVacsPanel(screen, graphics, colors, layout.vacs.left, layout.vacs.top, false, data.vacsEnabled, data.vacsView);
        for (const auto& item : layout.items) {
            const auto& rect = item.rect;
            const auto* white = colors.whiteBrush.get();
            switch (item.kind) {
                case InfoPanelItem::Kind::Label:
                    drawText(item.text, rect, white, Gdiplus::StringAlignmentNear);
                    break;
                case InfoPanelItem::Kind::Name:
                    drawText(item.text, rect, colors.mutedBrush.get(), Gdiplus::StringAlignmentNear);
                    break;
                case InfoPanelItem::Kind::Value:
                    drawText(item.text, rect, white, Gdiplus::StringAlignmentFar);
                    break;
                case InfoPanelItem::Kind::Dot:
                    graphics.FillEllipse(dotBrush, rect);
                    break;
                case InfoPanelItem::Kind::Separator:
                    graphics.DrawHLine(colors.separatorPen.get(), rect.left, (rect.top + rect.bottom) / 2, rect.right);
                    break;
                case InfoPanelItem::Kind::Heading:
                    drawText(item.text, {rect.left, rect.top, rect.right - 12, rect.bottom}, white, Gdiplus::StringAlignmentNear);
                    drawText(item.on ? "-" : "+", {rect.right - 12, rect.top, rect.right, rect.bottom}, white, Gdiplus::StringAlignmentFar);
                    break;
                case InfoPanelItem::Kind::Button:
                    graphics.FillRect(colors.headerBrush.get(), rect);
                    graphics.DrawRect(colors.separatorPen.get(), rect);
                    drawText(item.text, rect, white, Gdiplus::StringAlignmentCenter);
                    break;
                case InfoPanelItem::Kind::Choice:
                    graphics.FillRect(item.on ? colors.greenBrush.get() : colors.headerBrush.get(), rect);
                    graphics.DrawRect(colors.separatorPen.get(), rect);
                    drawText(item.text, rect, item.on ? colors.headerBrush.get() : white, Gdiplus::StringAlignmentCenter);
                    break;
                case InfoPanelItem::Kind::Checkbox: {
                    const RECT box = {rect.left, rect.top + 4, rect.left + 9, rect.top + 13};
                    graphics.DrawRect(colors.buttonPen.get(), box);
                    if (item.on) graphics.DrawXButton(colors.buttonPen.get(), box);
                    drawText(item.text, {rect.left + 15, rect.top, rect.right, rect.bottom}, white, Gdiplus::StringAlignmentNear);
                    break;
                }
            }
            if (screen && item.objectId != 0) screen->AddScreenObject(item.objectId, "", rect, false, item.help);
        }
    }
}
