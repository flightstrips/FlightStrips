#include "AMANGainLossHandler.h"

#include <cctype>
#include <cstdio>
#include <format>

#include "flightplan/TopSkyHold.h"
#include "plugin/AirportResolution.h"

namespace FlightStrips::TagItems {
    namespace {
        constexpr int TagColorRGBDefinedValue = 1;
        constexpr COLORREF ActiveTagColor = RGB(0, 192, 0);
        constexpr COLORREF RetainedTagColor = RGB(160, 160, 160);
        constexpr COLORREF GainOrOnTimeTagColor = RGB(150, 215, 150);
        constexpr COLORREF ShortLossTagColor = RGB(240, 225, 41);
        constexpr COLORREF LongLossTagColor = RGB(156, 0, 0);

        auto Magnitude(const long long seconds) -> unsigned long long {
            return seconds < 0
                ? static_cast<unsigned long long>(-(seconds + 1)) + 1
                : static_cast<unsigned long long>(seconds);
        }

        auto DisplayedMinutes(const long long seconds) -> unsigned long long {
            return (Magnitude(seconds) + 30) / 60;
        }

        auto GuidanceColor(const long long seconds) -> COLORREF {
            if (seconds >= 0 || Magnitude(seconds) < 30) return GainOrOnTimeTagColor;
            return DisplayedMinutes(seconds) >= 4 ? LongLossTagColor : ShortLossTagColor;
        }

        auto Normalize(std::string callsign) -> std::string {
            const auto first = callsign.find_first_not_of(" \t\r\n");
            if (first == std::string::npos) return "";
            callsign.erase(0, first);
            callsign.erase(callsign.find_last_not_of(" \t\r\n") + 1);
            for (auto& character : callsign) {
                character = static_cast<char>(std::toupper(static_cast<unsigned char>(character)));
            }
            return callsign;
        }
    }

    AMANGainLossHandler::AMANGainLossHandler(std::shared_ptr<aman::AMANGainLossStore> store,
                                             MembershipLookup membershipForAirport,
                                             std::function<std::string()> currentAirport,
                                             std::function<std::string()> currentControllerCallsign,
                                             CallsignAirportMap allowedCallsigns)
        : store_(std::move(store)), membershipForAirport_(std::move(membershipForAirport)), currentAirport_(std::move(currentAirport)),
          currentControllerCallsign_(std::move(currentControllerCallsign)), allowedCallsigns_(std::move(allowedCallsigns)) {}

    void AMANGainLossHandler::Handle(EuroScopePlugIn::CFlightPlan flightPlan, EuroScopePlugIn::CRadarTarget,
                                     int, int, char sItemString[16], int* pColorCode,
                                     COLORREF* pRGB, double*) {
        const auto callsign = flightPlan.IsValid() ? std::string(flightPlan.GetCallsign()) : std::string{};
        const auto destination = flightPlan.IsValid()
            ? std::string(flightPlan.GetFlightPlanData().GetDestination())
            : std::string{};
        const auto annotation = flightPlan.IsValid()
            ? flightPlan.GetControllerAssignedData().GetFlightStripAnnotation(flightplan::TOPSKY_HOLD_ANNOTATION)
            : nullptr;
        const auto holding = flightplan::ParseTopSkyHoldAnnotation(annotation == nullptr ? "" : annotation).active;
        const auto currentAirport = currentAirport_ ? Normalize(currentAirport_()) : std::string{};
        const auto membership = membershipForAirport_ ? membershipForAirport_(currentAirport) : std::nullopt;
        const auto snapshot = store_ ? store_->Snapshot(currentAirport, membership) : nullptr;
        const auto presentation = Resolve(
            allowedCallsigns_, membership.has_value(), snapshot, callsign, destination, currentAirport,
            holding, flightPlan.IsValid() && flightPlan.GetTrackingControllerIsMe(),
            currentControllerCallsign_ ? currentControllerCallsign_() : std::string{},
            std::chrono::system_clock::now(),
            flightPlan.IsValid() ? flightPlan.GetSectorEntryMinutes() : -1);
        sItemString[0] = '\0';
        if (presentation.text.empty()) return;
        std::snprintf(sItemString, 16, "%s", presentation.text.c_str());
        if (pColorCode != nullptr) *pColorCode = TagColorRGBDefinedValue;
        if (pRGB != nullptr) *pRGB = presentation.color;
    }

    auto AMANGainLossHandler::Format(const long long seconds) -> std::string {
        const auto magnitude = Magnitude(seconds);
        if (magnitude < 30) return "G00";
        const auto minutes = DisplayedMinutes(seconds);
        const char prefix = seconds < 0 ? 'L' : 'G';
        if (minutes > 99) return std::format("{}99+", prefix);
        return std::format("{}{:02}", prefix, minutes);
    }

    auto AMANGainLossHandler::Resolve(const CallsignAirportMap& allowedCallsigns,
                                      const bool connected,
                                      const std::shared_ptr<const aman::GainLossSnapshot>& snapshot,
                                      const std::string& callsign, const std::string& destination,
                                      const std::string& currentAirport,
                                      const bool holding, const bool trackedByMe,
                                      const std::string& currentControllerCallsign,
                                      const std::chrono::system_clock::time_point now,
                                      const int sectorEntryMinutes) -> AMANGainLossPresentation {
        const auto controllerCallsign = Normalize(currentControllerCallsign);
        const auto normalizedAirport = Normalize(currentAirport);
        if (controllerCallsign.empty() || normalizedAirport.empty() || Normalize(destination) != normalizedAirport) {
            return {"", ActiveTagColor};
        }
        if (!MatchesAirportCallsignPatterns(controllerCallsign, normalizedAirport, allowedCallsigns)) {
            return {"", ActiveTagColor};
        }
        const auto isFmp = controllerCallsign.ends_with("_FMP");
        // EuroScope reports 0 inside our sectors, a positive time before entry,
        // and -1 when the aircraft will never enter. Only concerned aircraft
        // gain visibility before assumption; FMP retains its overview.
        if (!trackedByMe && sectorEntryMinutes < 0 && !isFmp) return {"", ActiveTagColor};
        const auto unavailable = AMANGainLossPresentation{"----", RetainedTagColor};
        if (!snapshot || !snapshot->authoritative ||
            (!snapshot->airport.empty() && Normalize(snapshot->airport) != normalizedAirport)) {
            return holding ? AMANGainLossPresentation{"", ActiveTagColor} : unavailable;
        }
        const auto value = snapshot->byCallsign.find(Normalize(callsign));
        if (value != snapshot->byCallsign.end() && value->second.insideTMA) return {"", ActiveTagColor};
        if (holding) {
            if (value == snapshot->byCallsign.end() || !value->second.holdingEatUnixSeconds) return {"", ActiveTagColor};
            const auto nowSeconds = std::chrono::duration_cast<std::chrono::seconds>(now.time_since_epoch()).count();
            // Compare the actual EAT before rounding the displayed minutes.
            // The absolute UTC timestamp also keeps this working across midnight
            // and between backend replacements.
            const auto seconds = nowSeconds - *value->second.holdingEatUnixSeconds;
            if (seconds < -4 * 60) return {"", ActiveTagColor};
            return {Format(seconds), connected && value->second.dataStatus == "fresh"
                ? GuidanceColor(seconds) : RetainedTagColor};
        }
        if (value == snapshot->byCallsign.end() || !value->second.seconds) {
            return unavailable;
        }
        // Retention alone does not change the colour; only interrupted or
        // stale data does. Current retained predictions use normal guidance.
        return {Format(*value->second.seconds), connected && value->second.dataStatus == "fresh"
            ? GuidanceColor(*value->second.seconds) : RetainedTagColor};
    }
}
