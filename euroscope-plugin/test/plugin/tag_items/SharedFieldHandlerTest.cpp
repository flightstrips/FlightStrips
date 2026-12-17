#include <gtest/gtest.h>
#include "tag_items/SharedFieldHandler.h"

using FlightStrips::TagItems::SharedFieldHandler;
using FlightStrips::flightplan::FlightPlan;

using flightstrips::euroscope::v1::Envelope;

static Envelope HoldingEatEvent() {
    Envelope envelope;
    auto* context = envelope.mutable_context();
    context->set_instance_id("instance");
    context->set_transport_generation(1);
    context->set_environment("LIVE");
    context->set_session_id(42);
    context->set_membership_id("first");
    context->set_generation(1);
    context->set_airport("EKCH");
    auto* event = envelope.mutable_aman_gain_loss();
    event->set_airport("EKCH");
    event->set_revision(42);
    event->set_version(1);
    event->set_generated_at("2026-11-10T23:40:00Z");
    event->set_authoritative(true);
    auto* flight = event->add_values();
    flight->set_callsign("SAS123");
    flight->set_data_status("fresh");
    flight->set_holding_eat_unix_seconds(1794355199); // 23:59:59 UTC
    return envelope;
}

TEST(SharedFieldHandlerTest, RetiringAndReadmittingAnAirportStartsANewEatRevisionStream) {
    auto service = std::make_shared<FlightStrips::flightplan::FlightPlanService>(nullptr, nullptr, nullptr, nullptr, nullptr);
    auto store = std::make_shared<FlightStrips::aman::AMANGainLossStore>();
    FlightStrips::websocket::MembershipState memberships;
    SharedFieldHandler tag(service, SharedFieldHandler::Field::Eat, store,
                           [&](const std::string& airport) { return memberships.IdForAirport(airport); });
    const auto dispatch = [&](const Envelope& message) {
        if (memberships.Accept(message, "instance", 1, "LIVE")) store->OnMessages({message.SerializeAsString()});
    };
    const auto first = HoldingEatEvent();
    dispatch(first);
    ASSERT_EQ(tag.ValueFor("SAS123", "EKCH"), "2359");

    auto removed = first;
    removed.mutable_membership_removed();
    dispatch(removed);
    EXPECT_EQ(tag.ValueFor("SAS123", "EKCH"), "");
    auto next = first;
    next.mutable_context()->set_membership_id("next");
    next.mutable_context()->set_generation(2);
    next.mutable_context()->set_session_id(43);
    auto join = next;
    join.mutable_session_info()->set_role("slave");
    dispatch(join);
    EXPECT_EQ(tag.ValueFor("SAS123", "EKCH"), "");
    next.mutable_aman_gain_loss()->set_revision(1);
    next.mutable_aman_gain_loss()->mutable_values(0)->set_holding_eat_unix_seconds(1794355380);
    dispatch(next);
    dispatch(first);
    EXPECT_EQ(tag.ValueFor("SAS123", "EKCH"), "0003");

    auto other = first;
    other.mutable_context()->set_airport("EKBI");
    other.mutable_context()->set_session_id(44);
    other.mutable_context()->set_membership_id("other");
    other.mutable_aman_gain_loss()->set_airport("EKBI");
    dispatch(other);
    EXPECT_EQ(tag.ValueFor("SAS123", "EKBI"), "2359");
    EXPECT_EQ(tag.ValueFor("SAS123", "EKCH"), "0003");

    other.mutable_aman_gain_loss()->mutable_values(0)->set_data_status("invalid");
    dispatch(other);
    EXPECT_EQ(tag.ValueFor("SAS123", "EKBI"), "");
    EXPECT_EQ(tag.ValueFor("SAS123", "EKCH"), "0003");
}

TEST(SharedFieldHandlerTest, PlannedEatFollowsAmanWithoutTopSkyHoldOrWriteback) {
    auto service = std::make_shared<FlightStrips::flightplan::FlightPlanService>(nullptr, nullptr, nullptr, nullptr, nullptr);
    auto store = std::make_shared<FlightStrips::aman::AMANGainLossStore>();
    auto envelope = HoldingEatEvent();
    auto membershipId = envelope.context().membership_id();
    SharedFieldHandler tag(service, SharedFieldHandler::Field::Eat, store,
                           [&](const std::string&) { return membershipId; });
    auto* flight = envelope.mutable_aman_gain_loss()->mutable_values(0);
    const auto publish = [&] { store->OnMessages({envelope.SerializeAsString()}); };
    publish();
    EXPECT_EQ(tag.ValueFor("SAS123", "EKCH"), "2359");
    EXPECT_EQ(tag.ValueFor("SAS456", "EKCH"), "");
    EXPECT_EQ(tag.ValueFor("SAS123", "EKBI"), "");
    EXPECT_EQ(service->GetFlightPlan("SAS123"), nullptr);

    flight->set_holding_eat_unix_seconds(1794355380); // 00:03 UTC, same sequence revision
    publish();
    EXPECT_EQ(tag.ValueFor(" sas123 ", "EKCH"), "0003");
    membershipId.clear();
    EXPECT_EQ(tag.ValueFor("SAS123", "EKCH"), "");
    membershipId = envelope.context().membership_id();
    store->Online();
    EXPECT_EQ(tag.ValueFor("SAS123", "EKCH"), "");
    publish();
    EXPECT_EQ(tag.ValueFor("SAS123", "EKCH"), "0003");

    service->ApplyBackendSyncHold("SAS123", "MONAK", "enroute", "0015");
    EXPECT_EQ(tag.ValueFor("SAS123", "EKCH"), "0003");
    flight->clear_holding_eat_unix_seconds();
    flight->set_approach_release_forecast_unix_seconds(1794355380);
    publish();
    EXPECT_EQ(tag.ValueFor("SAS123", "EKCH"), "0015");
    service->CacheBackendHoldEatReplay("SAS123", "", "", "");
    EXPECT_EQ(tag.ValueFor("SAS123", "EKCH"), "");
}

TEST(SharedFieldHandlerTest, HoldingReleaseUsesAuthoritativeEatOnNonTrackingClients) {
    FlightPlan plan;
    plan.hold = "MONAK";
    plan.hold_eat = "1200";
    EXPECT_EQ(SharedFieldHandler::Resolve(&plan, SharedFieldHandler::Field::Eat), "1200");
    plan.backend_hold_eat_replay = FlightStrips::flightplan::BackendHoldEatReplay{"MONAK", "enroute", "1215"};
    EXPECT_EQ(SharedFieldHandler::Resolve(&plan, SharedFieldHandler::Field::Eat), "1215");
    FlightStrips::flightplan::ApplyTopSkyHoldCommand(plan, {FlightStrips::flightplan::TopSkyHoldCommandType::Cancel});
    EXPECT_EQ(SharedFieldHandler::Resolve(&plan, SharedFieldHandler::Field::Eat), "");
}

TEST(SharedFieldHandlerTest, SharedScratchPadDoesNotUseEuroScopeScratchCommands) {
    FlightPlan plan;
    plan.fs_scratch_pad = "CALL OPS";
    EXPECT_EQ(SharedFieldHandler::Resolve(&plan, SharedFieldHandler::Field::ScratchPad), "CALL OPS");
    plan.fs_scratch_pad.clear();
    EXPECT_EQ(SharedFieldHandler::Resolve(&plan, SharedFieldHandler::Field::ScratchPad), "");
    EXPECT_EQ(SharedFieldHandler::Resolve(nullptr, SharedFieldHandler::Field::ScratchPad), "");
}

TEST(SharedFieldHandlerTest, ServerClearHidesStaleObservedEat) {
    FlightStrips::flightplan::FlightPlanService service(nullptr, nullptr, nullptr, nullptr, nullptr);
    service.ApplyBackendSyncHold("SAS123", "MONAK", "enroute", "1200");
    service.CacheBackendHoldEatReplay("SAS123", "MONAK", "enroute", "1215");
    EXPECT_EQ(SharedFieldHandler::Resolve(service.GetFlightPlan("SAS123"), SharedFieldHandler::Field::Eat), "1215");
    service.CacheBackendHoldEatReplay("SAS123", "", "", "");
    EXPECT_EQ(SharedFieldHandler::Resolve(service.GetFlightPlan("SAS123"), SharedFieldHandler::Field::Eat), "");
}
