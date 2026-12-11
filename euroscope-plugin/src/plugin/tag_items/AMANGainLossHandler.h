#pragma once

#include <chrono>
#include <functional>
#include <memory>
#include <string>

#include "TagItemHandler.h"
#include "aman/AMANGainLossStore.h"
#include "configuration/AppConfig.h"

namespace FlightStrips::TagItems {
    struct AMANGainLossPresentation {
        std::string text;
        COLORREF color = RGB(0, 192, 0);
    };

    class AMANGainLossHandler final : public TagItemHandler {
    public:
        AMANGainLossHandler(std::shared_ptr<aman::AMANGainLossStore> store, std::function<bool()> connected,
                            std::function<std::string()> currentAirport,
                            std::function<std::string()> currentControllerCallsign,
                            CallsignAirportMap allowedCallsigns);

        void Handle(EuroScopePlugIn::CFlightPlan FlightPlan, EuroScopePlugIn::CRadarTarget RadarTarget,
                    int ItemCode, int TagData, char sItemString[16], int* pColorCode,
                    COLORREF* pRGB, double* pFontSize) override;

        [[nodiscard]] static std::string Format(long long seconds);
        [[nodiscard]] static AMANGainLossPresentation Resolve(
            const CallsignAirportMap& allowedCallsigns,
            bool connected, const std::shared_ptr<const aman::GainLossSnapshot>& snapshot,
            const std::string& callsign, const std::string& destination,
            const std::string& currentAirport, bool holding = false, bool trackedByMe = true,
            const std::string& currentControllerCallsign = "",
            std::chrono::system_clock::time_point now = std::chrono::system_clock::now(),
            int sectorEntryMinutes = -1);

    private:
        std::shared_ptr<aman::AMANGainLossStore> store_;
        std::function<bool()> connected_;
        std::function<std::string()> currentAirport_;
        std::function<std::string()> currentControllerCallsign_;
        CallsignAirportMap allowedCallsigns_;
    };
}
