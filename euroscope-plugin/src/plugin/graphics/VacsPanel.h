#pragma once
#include "Colors.h"
#include "Graphics.h"
#include "vacs/VacsClient.h"
#include "euroscope/EuroScopePlugIn.h"

namespace FlightStrips::graphics {
    inline constexpr int PanelWidth = 190;
    inline constexpr int PanelHeaderHeight = 15;

    struct VacsButton { RECT rect; int objectId; std::string label; };
    struct VacsLayout {
        RECT dot, status, enabled;
        std::vector<VacsButton> buttons;
    };
    [[nodiscard]] VacsLayout CalculateVacsLayout(int left, int top, bool mini, const vacs::View& view);
    // In the expanded panel: only the heading while VACS is off.
    [[nodiscard]] int CalculateVacsSectionHeight(const vacs::View& view);
    [[nodiscard]] int CalculateVacsMiniHeight(const vacs::View& view);
    void DrawVacsPanel(EuroScopePlugIn::CRadarScreen* screen, Graphics& graphics, const Colors& colors,
                       int left, int top, bool mini, bool enabled, const vacs::View& view);
}
