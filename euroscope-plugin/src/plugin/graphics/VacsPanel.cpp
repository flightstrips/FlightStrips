#include "VacsPanel.h"
#include "InfoScreenObjectIds.h"

namespace FlightStrips::graphics {
    int CalculateVacsMiniHeight(const vacs::View& view) {
        return view.state == vacs::State::Incoming || view.state == vacs::State::Outgoing ||
               view.state == vacs::State::Connecting || view.state == vacs::State::Connected ? 51 : 33;
    }
    int CalculateVacsSectionHeight(const vacs::View& view) {
        return view.state == vacs::State::Disabled ? 15 : 51;
    }
    VacsLayout CalculateVacsLayout(int left, int top, bool mini, const vacs::View& view) {
        const auto rect = [=](int x1, int y1, int x2, int y2) -> RECT { return {left + x1, top + y1, left + x2, top + y2}; };
        VacsLayout result{};
        constexpr int right = PanelWidth - 6, middle = PanelWidth / 2;
        result.enabled = rect(right - 36, 0, right, 15);
        if (!mini && view.state == vacs::State::Disabled) return result;
        result.dot = mini ? rect(6, 21, 12, 27) : rect(6, 22, 12, 28);
        result.status = mini ? rect(17, 16, middle - 2, 32) : rect(17, 17, right, 33);
        const int top1 = mini ? 17 : 35, bottom1 = mini ? 31 : 51;
        const auto wide = rect(6, top1, right, bottom1);
        if (view.state == vacs::State::Incoming) {
            result.buttons.push_back({rect(6, top1, middle - 2, bottom1), InfoScreenObjectIds::VacsAnswer, "Answer"});
            result.buttons.push_back({rect(middle + 2, top1, right, bottom1), InfoScreenObjectIds::VacsReject, "Reject"});
        } else if (view.state == vacs::State::Connected || view.state == vacs::State::Connecting) {
            result.buttons.push_back({wide, InfoScreenObjectIds::VacsEnd, "End call"});
        } else if (view.state == vacs::State::Outgoing) {
            result.buttons.push_back({wide, InfoScreenObjectIds::VacsCancel, "Cancel"});
        } else {
            result.buttons.push_back({mini ? rect(middle + 2, top1, right, bottom1) : wide, InfoScreenObjectIds::VacsCall, "Call..."});
        }
        if (mini && CalculateVacsMiniHeight(view) == 51) {
            result.status = rect(17, 16, right, 32);
            for (auto& button : result.buttons) {
                button.rect.top += 18;
                button.rect.bottom += 18;
            }
        }
        return result;
    }
    void DrawVacsPanel(EuroScopePlugIn::CRadarScreen* screen, Graphics& graphics, const Colors& colors,
                       int left, int top, bool mini, bool enabled, const vacs::View& view) {
        const auto layout = CalculateVacsLayout(left, top, mini, view);
        const auto button = [&](const RECT& rect, const std::string& label, bool active) {
            graphics.FillRect(colors.headerBrush.get(), rect);
            graphics.DrawRect(colors.separatorPen.get(), rect);
            graphics.DrawString(graphics.FitStringToWidth(label, rect, true), rect, active ? colors.whiteBrush.get() : colors.mutedBrush.get(), Gdiplus::StringAlignmentCenter, true);
        };
        if (!mini) {
            graphics.DrawString("VACS", {left + 6, top, layout.enabled.left, top + 15}, colors.whiteBrush.get(), Gdiplus::StringAlignmentNear, true);
            button(layout.enabled, enabled ? "On" : "Off", true);
            if (screen) screen->AddScreenObject(InfoScreenObjectIds::VacsEnabled, "", layout.enabled, false, "Enable/disable remote controls; does not end desktop calls.");
            if (view.state == vacs::State::Disabled) return;
        } else {
            graphics.FillRect(colors.backgroundBrush.get(), {left, top + PanelHeaderHeight, left + PanelWidth, top + CalculateVacsMiniHeight(view)});
        }
        const Gdiplus::Brush* dot = colors.orangeBrush.get();
        if (view.state == vacs::State::Disabled) dot = colors.mutedBrush.get();
        else if (view.state == vacs::State::Unavailable) dot = colors.redBrush.get();
        else if (view.state == vacs::State::Idle || view.state == vacs::State::Connected) dot = colors.greenBrush.get();
        graphics.FillEllipse(dot, layout.dot);
        const auto text = mini ? view.mini : view.label;
        graphics.DrawString(graphics.FitStringToWidth(text, layout.status, true), layout.status, colors.whiteBrush.get(), Gdiplus::StringAlignmentNear, true);
        if (screen) screen->AddScreenObject(InfoScreenObjectIds::VacsStatus, "", layout.status, false, view.tooltip.c_str());
        for (const auto& action : layout.buttons) {
            button(action.rect, view.pending ? (mini && view.state == vacs::State::Incoming ? "Wait" : "Wait...") : action.label, view.actionable);
            if (view.actionable) if (screen) screen->AddScreenObject(action.objectId, view.callId.c_str(), action.rect, false, view.tooltip.c_str());
        }
    }
}
