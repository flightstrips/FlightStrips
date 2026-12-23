#pragma once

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
        // A disconnected socket retains grey guidance. A connected socket may have no live membership.
        using MembershipLookup = std::function<std::optional<std::string>(const std::string&)>;
        AMANGainLossHandler(std::shared_ptr<aman::AMANGainLossStore> store, MembershipLookup membershipForAirport,
                            std::function<std::string()> currentAirport,
                            std::function<std::string()> currentControllerCallsign,
                            CallsignAirportMap allowedCallsigns,
                            std::function<bool()> continuousHoldGuidance);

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
            int sectorEntryMinutes = -1, bool continuousHoldGuidance = false);

    private:
        std::shared_ptr<aman::AMANGainLossStore> store_;
        MembershipLookup membershipForAirport_;
        std::function<std::string()> currentAirport_;
        std::function<std::string()> currentControllerCallsign_;
        CallsignAirportMap allowedCallsigns_;
        std::function<bool()> continuousHoldGuidance_;
    };
}
