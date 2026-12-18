#include "SharedFieldHandler.h"
#include <cstdio>
#include <ctime>
#include <format>

namespace FlightStrips::TagItems {
    std::string SharedFieldHandler::Resolve(const flightplan::FlightPlan* plan, const Field field) {
        if (plan == nullptr) return {};
        if (field == Field::ScratchPad) return plan->fs_scratch_pad;
        if (plan->published_hold_eat) return *plan->published_hold_eat;
        if (plan->backend_hold_eat_replay) return plan->backend_hold_eat_replay->eat;
        return plan->hold.empty() ? std::string{} : plan->hold_eat;
    }

    std::string SharedFieldHandler::ValueFor(const std::string& callsign, const std::string& destination) const {
        // AMAN can plan a release before a TopSky hold exists, even with writeback off.
        if (field_ == Field::Eat && store_ && membershipForAirport_) {
            if (const auto eat = store_->CurrentHoldingEat(callsign, destination, membershipForAirport_(destination))) {
                const std::time_t release = *eat;
                std::tm utc{};
                if (gmtime_s(&utc, &release) == 0) return std::format("{:02}{:02}", utc.tm_hour, utc.tm_min);
            }
        }
        return Resolve(service_->GetFlightPlan(callsign), field_);
    }

    void SharedFieldHandler::Handle(EuroScopePlugIn::CFlightPlan flightPlan, EuroScopePlugIn::CRadarTarget,
                                   int, int, char text[16], int*, COLORREF*, double*) {
        text[0] = '\0';
        if (!flightPlan.IsValid() || !service_) return;
        const auto value = ValueFor(flightPlan.GetCallsign(),
            field_ == Field::Eat ? flightPlan.GetFlightPlanData().GetDestination() : "");
        std::snprintf(text, 16, "%s", value.c_str());
    }
}
