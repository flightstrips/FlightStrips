#include "aman/AMANGainLossStore.h"
#include "tag_items/AMANGainLossHandler.h"

#include <atomic>
#include <thread>

#include <gtest/gtest.h>

using FlightStrips::aman::AMANGainLossStore;

namespace {
    namespace wire = flightstrips::euroscope::v1;

    auto Event(const unsigned long long revision, const std::string& callsign = "SAS123") -> wire::Envelope {
        wire::Envelope envelope;
        auto* event = envelope.mutable_aman_gain_loss();
        event->set_version(1);
        event->set_airport("EKCH");
        event->set_revision(revision);
        event->set_generated_at("2026-09-08T12:00:00Z");
        event->set_authoritative(true);
        auto* value = event->add_values();
        value->set_flight_id("flight-1");
        value->set_callsign(callsign);
        value->set_gain_loss_seconds(90);
        value->set_reference_point("ILS-22L-RUNWAY");
        value->set_target_time("2026-09-08T12:10:00Z");
        value->set_predicted_time("2026-09-08T12:11:30Z");
        value->set_data_status("fresh");
        return envelope;
    }

    auto Bytes(const wire::Envelope& envelope) -> std::string {
        return envelope.SerializeAsString();
    }
}

TEST(AMANGainLossStoreTest, AnotherAirportCannotDisplaceOrdinaryOrHoldingGuidance) {
    AMANGainLossStore store;
    auto ekch = Event(42);
    auto ekbi = Event(1);
    ekch.mutable_context()->set_airport("EKCH");
    ekch.mutable_context()->set_membership_id("member-EKCH");
    ekbi.mutable_context()->set_airport("EKBI");
    ekbi.mutable_context()->set_membership_id("member-EKBI");
    ekbi.mutable_aman_gain_loss()->set_airport("EKBI");
    ekbi.mutable_aman_gain_loss()->mutable_values(0)->set_gain_loss_seconds(-180);
    ekch.mutable_aman_gain_loss()->mutable_values(0)->set_holding_eat_unix_seconds(1794355380);
    ekch.mutable_aman_gain_loss()->mutable_values(0)->set_landing_gain_loss_seconds(-240);
    const auto display = [&](const std::string& airport, bool holding = false) {
        return FlightStrips::TagItems::AMANGainLossHandler::Resolve(
            {{airport, {"EKDK_*"}}}, true, store.Snapshot(airport, "member-" + airport), "SAS123", airport, airport,
            holding, true, "EKDK_CTR").text;
    };

    store.OnMessages({Bytes(ekch)});
    ASSERT_EQ(display("EKCH"), "G02");
    ASSERT_EQ(display("EKCH", true), "L04");
    store.OnMessages({Bytes(ekbi)});
    EXPECT_EQ(display("EKBI"), "L03");
    EXPECT_EQ(display("EKBI", true), "L03"); // Older backend without landing-specific guidance.
    EXPECT_EQ(display("EKCH"), "G02");
    EXPECT_EQ(display("EKCH", true), "L04");
    EXPECT_FALSE(store.Snapshot("EKCH", "")->authoritative);
    EXPECT_FALSE(store.Snapshot("EKCH", "readmitted")->authoritative);
    EXPECT_FALSE(store.FindByCallsign("SAS123"));

    ekch.mutable_aman_gain_loss()->mutable_values(0)->clear_reference_point();
    store.OnMessages({Bytes(ekch)});
    EXPECT_EQ(store.Snapshot("EKCH")->byCallsign.at("SAS123").dataStatus, "stale");
    EXPECT_EQ(store.Snapshot("EKBI")->byCallsign.at("SAS123").dataStatus, "fresh");
}

TEST(AMANGainLossStoreTest, HoldingTagFollowsPositionUpdatesAcrossClientsAndReconnect) {
    AMANGainLossStore first, second;
    auto event = Event(42);
    auto* value = event.mutable_aman_gain_loss()->mutable_values(0);
    value->set_holding_eat_unix_seconds(1794355380);
    const auto tag = [](const AMANGainLossStore& store) {
        return FlightStrips::TagItems::AMANGainLossHandler::Resolve(
            {{"EKCH", {"EKDK_*"}}}, true, store.Snapshot(), "SAS123", "EKCH", "EKCH", true, true, "EKDK_CTR");
    };

    // Position changes can leave both the sequence revision and EAT unchanged.
    for (const auto& [seconds, expected] : std::vector<std::pair<long long, std::string>>{
             {-360, ""}, {-240, "L04"}, {-180, "L03"}}) {
        value->set_landing_gain_loss_seconds(seconds);
        for (auto* store : {&first, &second}) {
            store->OnMessages({Bytes(event)});
            EXPECT_EQ(tag(*store).text, expected);
        }
    }
    second.Online();
    EXPECT_EQ(tag(second).color, RGB(160, 160, 160));
    second.OnMessages({Bytes(event)});
    EXPECT_EQ(tag(second).text, "L03");
    EXPECT_EQ(tag(second).color, tag(first).color);
}

TEST(AMANGainLossStoreTest, LightAircraftLandingGuidanceOnlyAppearsDuringTopSkyHold) {
    AMANGainLossStore store;
    auto event = Event(42, "OYABC");
    auto* value = event.mutable_aman_gain_loss()->mutable_values(0);
    value->clear_gain_loss_seconds();
    value->clear_reference_point();
    value->clear_target_time();
    value->clear_predicted_time();
    value->set_landing_gain_loss_seconds(-180);
    store.OnMessages({Bytes(event)});
    const auto display = [&](bool holding) {
        return FlightStrips::TagItems::AMANGainLossHandler::Resolve(
            {{"EKCH", {"EKDK_*"}}}, true, store.Snapshot(), "OYABC", "EKCH", "EKCH", holding, true, "EKDK_CTR").text;
    };
    EXPECT_EQ(display(true), "L03");
    EXPECT_EQ(display(false), "----");
    value->clear_landing_gain_loss_seconds();
    store.OnMessages({Bytes(event)});
    EXPECT_TRUE(display(true).empty());
}

TEST(AMANGainLossStoreTest, ReconnectRetainsEachAirportUntilReplacedOrSessionChanges) {
    AMANGainLossStore store;
    store.SessionChanged("LIVE");
    auto ekbi = Event(50);
    ekbi.mutable_aman_gain_loss()->set_airport("EKBI");
    store.OnMessages({Bytes(Event(42)), Bytes(ekbi)});
    store.Online();
    for (const auto airport : {"EKCH", "EKBI"}) {
        const auto snapshot = store.Snapshot(airport);
        EXPECT_FALSE(snapshot->hasRevision);
        EXPECT_EQ(snapshot->byCallsign.at("SAS123").dataStatus, "disconnected");
    }

    store.OnMessages({Bytes(Event(1))});
    EXPECT_EQ(store.Snapshot("EKCH")->revision, 1);
    EXPECT_EQ(store.Snapshot("EKCH")->byCallsign.at("SAS123").dataStatus, "fresh");
    EXPECT_EQ(store.Snapshot("EKBI")->byCallsign.at("SAS123").dataStatus, "disconnected");
    store.SessionChanged("SWEATBOX");
    EXPECT_TRUE(store.Snapshot("EKCH")->byCallsign.empty());
    EXPECT_TRUE(store.Snapshot("EKBI")->byCallsign.empty());
}

TEST(AMANGainLossStoreTest, ReadsProtobufReplacement) {
    AMANGainLossStore store;
    auto event = Event(42);
    event.mutable_aman_gain_loss()->mutable_values(0)->set_inside_tma(true);
    store.OnMessages({Bytes(event)});

    const auto snapshot = store.Snapshot();
    EXPECT_EQ(snapshot->version, 1);
    EXPECT_EQ(snapshot->revision, 42);
    ASSERT_TRUE(store.FindByCallsign(" sas123 ").has_value());
    EXPECT_EQ(store.FindByCallsign("SAS123")->seconds, 90);
    EXPECT_EQ(store.FindByCallsign("SAS123")->referencePoint, "ILS-22L-RUNWAY");
    EXPECT_EQ(store.FindByCallsign("SAS123")->targetTime, "2026-09-08T12:10:00Z");
    EXPECT_EQ(store.FindByCallsign("SAS123")->predictedTime, "2026-09-08T12:11:30Z");
    EXPECT_TRUE(store.FindByCallsign("SAS123")->insideTMA);
}

TEST(AMANGainLossStoreTest, ForecastMetadataDoesNotBecomeAHoldingEatAndClearsOnReplacement) {
    AMANGainLossStore store;
    auto event = Event(42);
    event.mutable_aman_gain_loss()->mutable_values(0)->set_approach_release_forecast_unix_seconds(1794762680);
    store.OnMessages({Bytes(event)});
    ASSERT_TRUE(store.FindByCallsign("SAS123").has_value());
    EXPECT_EQ(store.FindByCallsign("SAS123")->approachReleaseForecastUnixSeconds, 1794762680);
    EXPECT_FALSE(store.FindByCallsign("SAS123")->holdingEatUnixSeconds.has_value());
    store.OnMessages({Bytes(Event(43))});
    EXPECT_FALSE(store.FindByCallsign("SAS123")->approachReleaseForecastUnixSeconds.has_value());
}

TEST(AMANGainLossStoreTest, UnavailableAircraftDoesNotRejectHealthyAircraftTimings) {
    AMANGainLossStore store;
    auto replacement = Event(43, "UNRELIABLE");
    auto* affected = replacement.mutable_aman_gain_loss()->mutable_values(0);
    affected->clear_gain_loss_seconds();
    affected->clear_reference_point();
    affected->clear_target_time();
    affected->clear_predicted_time();
    const auto healthy = Event(43, "HEALTHY");
    *replacement.mutable_aman_gain_loss()->add_values() = healthy.aman_gain_loss().values(0);
    auto stale = healthy.aman_gain_loss().values(0);
    stale.set_callsign("STALE");
    stale.set_data_status("stale");
    *replacement.mutable_aman_gain_loss()->add_values() = stale;

    store.OnMessages({Bytes(replacement)});
    EXPECT_EQ(store.Snapshot()->revision, 43);
    EXPECT_EQ(store.Snapshot()->byCallsign.size(), 3);
    ASSERT_TRUE(store.FindByCallsign("UNRELIABLE").has_value());
    EXPECT_FALSE(store.FindByCallsign("UNRELIABLE")->seconds.has_value());
    ASSERT_TRUE(store.FindByCallsign("HEALTHY").has_value());
    EXPECT_EQ(store.FindByCallsign("HEALTHY")->seconds, 90);
    EXPECT_EQ(store.FindByCallsign("HEALTHY")->dataStatus, "fresh");
    ASSERT_TRUE(store.FindByCallsign("STALE").has_value());
    EXPECT_EQ(store.FindByCallsign("STALE")->seconds, 90);
    EXPECT_EQ(store.FindByCallsign("STALE")->dataStatus, "stale");
}

TEST(AMANGainLossStoreTest, ReplacesAndClearsHoldingEatIndependentlyOfLandingGuidance) {
    AMANGainLossStore store;
    auto event = Event(42);
    auto* value = event.mutable_aman_gain_loss()->mutable_values(0);
    value->clear_gain_loss_seconds();
    value->clear_reference_point();
    value->clear_target_time();
    value->clear_predicted_time();
    value->set_holding_eat_unix_seconds(1794355380);
    store.OnMessages({Bytes(event)});
    ASSERT_TRUE(store.FindByCallsign("SAS123").has_value());
    EXPECT_EQ(store.FindByCallsign("SAS123")->holdingEatUnixSeconds, 1794355380);
    EXPECT_FALSE(store.FindByCallsign("SAS123")->seconds.has_value());
    value->set_holding_eat_unix_seconds(1794355440);
    store.OnMessages({Bytes(event)});
    EXPECT_EQ(store.FindByCallsign("SAS123")->holdingEatUnixSeconds, 1794355440);
    value->clear_holding_eat_unix_seconds();
    store.OnMessages({Bytes(event)});
    EXPECT_FALSE(store.FindByCallsign("SAS123")->holdingEatUnixSeconds.has_value());
}

TEST(AMANGainLossStoreTest, CurrentHoldingEatRequiresFreshAuthoritativeDataForTheAirport) {
    AMANGainLossStore store;
    auto event = Event(42);
    event.mutable_context()->set_airport("EKCH");
    event.mutable_context()->set_membership_id("member");
    auto* value = event.mutable_aman_gain_loss()->mutable_values(0);
    value->set_holding_eat_unix_seconds(1794355380);
    store.OnMessages({Bytes(event)});
    EXPECT_EQ(store.CurrentHoldingEat("SAS123", "EKCH", "member"), 1794355380);
    EXPECT_FALSE(store.CurrentHoldingEat("SAS123", "EKBI", "member"));

    value->set_data_status("stale");
    store.OnMessages({Bytes(event)});
    EXPECT_FALSE(store.CurrentHoldingEat("SAS123", "EKCH", "member"));
    value->set_data_status("fresh");
    event.mutable_aman_gain_loss()->set_authoritative(false);
    store.OnMessages({Bytes(event)});
    EXPECT_FALSE(store.CurrentHoldingEat("SAS123", "EKCH", "member"));
}

TEST(AMANGainLossStoreTest, KeepsSameSessionReconnectButClearsDifferentSession) {
    AMANGainLossStore store;
    store.SessionChanged("EKCH/SWEATBOX-A");
    store.OnMessages({Bytes(Event(42))});
    store.SessionChanged("EKCH/SWEATBOX-A");
    store.Online();
    ASSERT_TRUE(store.FindByCallsign("SAS123").has_value());
    store.SessionChanged("EKCH/SWEATBOX-B");
    EXPECT_FALSE(store.FindByCallsign("SAS123").has_value());
    store.OnMessages({Bytes(Event(1, "NEW123"))});
    EXPECT_TRUE(store.FindByCallsign("NEW123").has_value());
    EXPECT_FALSE(store.FindByCallsign("SAS123").has_value());
}

TEST(AMANGainLossStoreTest, MatchesCallsignAcrossReconnectAndBackendIdentityChanges) {
    AMANGainLossStore store;
    store.OnMessages({Bytes(Event(1))});
    auto replacement = Event(2, "sas123");
    replacement.mutable_aman_gain_loss()->mutable_values(0)->set_flight_id("reconnected");
    replacement.mutable_aman_gain_loss()->mutable_values(0)->set_gain_loss_seconds(-120);
    store.OnMessages({Bytes(replacement)});
    ASSERT_TRUE(store.FindByCallsign("SAS123").has_value());
    EXPECT_EQ(store.FindByCallsign("SAS123")->seconds, -120);
    EXPECT_EQ(store.Snapshot()->byCallsign.size(), 1);
}

TEST(AMANGainLossStoreTest, DuplicateCallsignWithUnavailableRowHidesOnlyThatCallsignInEitherOrder) {
    for (const bool historyFirst : {true, false}) {
        AMANGainLossStore store;
        auto replacement = Event(1);
        auto live = replacement.aman_gain_loss().values(0);
        auto history = live;
        history.set_flight_id("old-identity");
        history.clear_gain_loss_seconds();
        history.clear_reference_point();
        history.clear_target_time();
        history.clear_predicted_time();
        auto* event = replacement.mutable_aman_gain_loss();
        event->clear_values();
        *event->add_values() = historyFirst ? history : live;
        *event->add_values() = historyFirst ? live : history;
        auto other = live;
        other.set_callsign("OTHER123");
        // Even repeated backend IDs do not collide across different callsigns.
        *event->add_values() = other;
        store.OnMessages({Bytes(replacement)});
        ASSERT_EQ(store.Snapshot()->byCallsign.size(), 1);
        EXPECT_FALSE(store.FindByCallsign("SAS123").has_value());
        EXPECT_EQ(store.FindByCallsign("OTHER123")->seconds, 90);
    }
}

TEST(AMANGainLossStoreTest, ConflictingGuidanceStaysHiddenUntilAnUnambiguousReplacement) {
    for (const bool reverse : {true, false}) {
        AMANGainLossStore store;
        auto replacement = Event(1);
        auto first = replacement.aman_gain_loss().values(0);
        auto second = first;
        second.set_flight_id("another-identity");
        second.set_callsign("sas123");
        second.set_gain_loss_seconds(-120);
        auto* event = replacement.mutable_aman_gain_loss();
        event->clear_values();
        *event->add_values() = reverse ? second : first;
        *event->add_values() = reverse ? first : second;
        *event->add_values() = first; // A third row must not restore hidden guidance.
        store.OnMessages({Bytes(replacement)});
        EXPECT_FALSE(store.FindByCallsign("SAS123").has_value());

        store.OnMessages({Bytes(Event(2))});
        ASSERT_TRUE(store.FindByCallsign("SAS123").has_value());
        EXPECT_EQ(store.FindByCallsign("SAS123")->seconds, 90);
    }
}

TEST(AMANGainLossStoreTest, AppliesSameRevisionProjectionUpdatesAndIgnoresOlderRevisions) {
    AMANGainLossStore store;
    store.OnMessages({Bytes(Event(2))});
    store.OnMessages({Bytes(Event(2, "DUP2")), Bytes(Event(1, "OLD1"))});
    EXPECT_FALSE(store.FindByCallsign("SAS123").has_value());
    EXPECT_TRUE(store.FindByCallsign("DUP2").has_value());
    EXPECT_FALSE(store.FindByCallsign("OLD1").has_value());

    store.OnMessages({Bytes(Event(3, "NEW123"))});
    EXPECT_FALSE(store.FindByCallsign("SAS123").has_value());
    EXPECT_EQ(store.FindByCallsign("new123")->flightId, "flight-1");
}

TEST(AMANGainLossStoreTest, InvalidReplacementRetainsStaleValuesUntilAValidReplacement) {
    AMANGainLossStore store;
    store.OnMessages({Bytes(Event(2))});
    auto invalid = Event(3);
    invalid.mutable_aman_gain_loss()->mutable_values(0)->set_data_status("unknown");
    store.OnMessages({Bytes(invalid)});
    ASSERT_TRUE(store.FindByCallsign("SAS123").has_value());
    EXPECT_EQ(store.FindByCallsign("SAS123")->seconds, 90);
    EXPECT_EQ(store.FindByCallsign("SAS123")->dataStatus, "stale");
    EXPECT_EQ(store.Snapshot()->revision, 2);

    store.OnMessages({Bytes(Event(2))});
    EXPECT_TRUE(store.FindByCallsign("SAS123").has_value());
}

TEST(AMANGainLossStoreTest, ReadersNeverObservePartialReplacement) {
    AMANGainLossStore store;
    auto first = Event(1);
    auto second = Event(2, "SECOND");
    for (int index = 2; index < 200; ++index) {
        for (auto* envelope : {&first, &second}) {
            auto* value = envelope->mutable_aman_gain_loss()->add_values();
            const auto prefix = envelope == &first ? "old-" : "new-";
            const auto callsignPrefix = envelope == &first ? "OLD" : "NEW";
            value->set_flight_id(prefix + std::to_string(index));
            value->set_callsign(callsignPrefix + std::to_string(index));
            value->set_gain_loss_seconds(index);
            value->set_reference_point("ILS-22L-RUNWAY");
            value->set_target_time("2026-09-08T12:10:00Z");
            value->set_predicted_time("2026-09-08T12:11:30Z");
            value->set_data_status("fresh");
        }
    }
    store.OnMessages({Bytes(first)});

    std::atomic<bool> done = false;
    std::thread writer([&] { store.OnMessages({Bytes(second)}); done = true; });
    while (!done) {
        const auto snapshot = store.Snapshot();
        EXPECT_TRUE(snapshot->revision == 1 || snapshot->revision == 2);
        EXPECT_EQ(snapshot->byCallsign.size(), 199);
    }
    writer.join();
}

TEST(AMANGainLossStoreTest, ReconnectRetainsOldValuesAsDisconnectedAndAcceptsLowerRevision) {
    AMANGainLossStore store;
    store.OnMessages({Bytes(Event(42))});

    store.Online();
    EXPECT_FALSE(store.Snapshot()->hasRevision);
    EXPECT_TRUE(store.Snapshot()->authoritative);
    ASSERT_TRUE(store.FindByCallsign("SAS123").has_value());
    EXPECT_EQ(store.FindByCallsign("SAS123")->seconds, 90);
    EXPECT_EQ(store.FindByCallsign("SAS123")->dataStatus, "disconnected");

    store.OnMessages({Bytes(Event(1, "NEW123"))});
    EXPECT_TRUE(store.Snapshot()->hasRevision);
    EXPECT_TRUE(store.FindByCallsign("NEW123").has_value());
    EXPECT_FALSE(store.FindByCallsign("SAS123").has_value()) << "complete replacement still retires old flights";
}

TEST(AMANGainLossStoreTest, SameRevisionAuthorityTransitionReplacesTheSnapshot) {
    AMANGainLossStore store;
    store.OnMessages({Bytes(Event(42))});

    auto blocked = Event(42);
    blocked.mutable_aman_gain_loss()->set_authoritative(false);
    store.OnMessages({Bytes(blocked)});

    EXPECT_FALSE(store.Snapshot()->authoritative);
    EXPECT_TRUE(store.FindByCallsign("SAS123").has_value());
}

TEST(AMANGainLossStoreTest, RejectsPartialOrUnknownPresentationContract) {
    AMANGainLossStore store;
    auto partial = Event(1);
    partial.mutable_aman_gain_loss()->mutable_values(0)->clear_target_time();
    store.OnMessages({Bytes(partial)});
    EXPECT_TRUE(store.Snapshot()->byCallsign.empty());

    auto unknownVersion = Event(1);
    unknownVersion.mutable_aman_gain_loss()->set_version(2);
    store.OnMessages({Bytes(unknownVersion)});
    EXPECT_TRUE(store.Snapshot()->byCallsign.empty());
}
