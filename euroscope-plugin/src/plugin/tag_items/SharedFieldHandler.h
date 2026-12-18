#pragma once
#include <functional>
#include "TagItemHandler.h"
#include "aman/AMANGainLossStore.h"
#include "flightplan/FlightPlanService.h"

namespace FlightStrips::TagItems {
    // EuroScope invokes the same handler for tag items and flight-list columns.
    class SharedFieldHandler final : public TagItemHandler {
    public:
        enum class Field { Eat, ScratchPad };
        SharedFieldHandler(std::shared_ptr<flightplan::FlightPlanService> service, Field field,
                           std::shared_ptr<const aman::AMANGainLossStore> store = {},
                           std::function<std::string(const std::string&)> membershipForAirport = {})
            : service_(std::move(service)), field_(field), store_(std::move(store)),
              membershipForAirport_(std::move(membershipForAirport)) {}
        std::string ValueFor(const std::string& callsign, const std::string& destination) const;
        static std::string Resolve(const flightplan::FlightPlan* plan, Field field);
        void Handle(EuroScopePlugIn::CFlightPlan flightPlan, EuroScopePlugIn::CRadarTarget,
                    int, int, char text[16], int*, COLORREF*, double*) override;
    private:
        std::shared_ptr<flightplan::FlightPlanService> service_;
        Field field_;
        std::shared_ptr<const aman::AMANGainLossStore> store_;
        std::function<std::string(const std::string&)> membershipForAirport_;
    };
}
