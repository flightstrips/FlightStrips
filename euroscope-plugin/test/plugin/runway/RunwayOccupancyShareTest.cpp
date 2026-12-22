#include "runway/RunwayOccupancyShare.h"
#include "websocket/MembershipState.h"
#include "websocket/generated/proto/euroscope.pb.h"

#include <windows.h>

#include <cstdint>
#include <cstring>
#include <optional>
#include <string>
#include <utility>
#include <vector>

#include <gtest/gtest.h>

using FlightStrips::runway::RunwayOccupancyShare;

namespace {
    namespace wire = flightstrips::euroscope::v1;
    using Occupants = std::vector<std::pair<std::string, std::string>>; // Callsign and runway.

    std::string Event(const std::string& airport, const Occupants& occupants, const std::string& membership = "member") {
        wire::Envelope envelope;
        envelope.mutable_context()->set_airport(airport);
        envelope.mutable_context()->set_membership_id(membership);
        auto* event = envelope.mutable_runway_occupancy();
        event->set_airport(airport);
        for (const auto& [callsign, runway] : occupants) {
            auto* occupant = event->add_occupants();
            occupant->set_callsign(callsign);
            occupant->set_runway(runway);
        }
        return envelope.SerializeAsString();
    }

    // Reads the documented layout as another plugin would, without its types.
    std::optional<std::string> Shared() {
        const auto name = L"Local\\FlightStrips.RunwayOccupancy." + std::to_wstring(GetCurrentProcessId());
        const HANDLE mapping = OpenFileMappingW(FILE_MAP_READ, FALSE, name.c_str());
        if (!mapping) return std::nullopt;
        std::optional<std::string> text;
        if (const auto* bytes = static_cast<const char*>(MapViewOfFile(mapping, FILE_MAP_READ, 0, 0, 8192))) {
            std::uint32_t header[3];
            std::memcpy(header, bytes, sizeof(header));
            EXPECT_EQ(header[0], 1u);
            EXPECT_EQ(header[1] % 2, 0u);
            text = std::string(bytes + 12, header[2]);
            UnmapViewOfFile(bytes);
        }
        CloseHandle(mapping);
        return text;
    }
}

TEST(RunwayOccupancyShareTest, SharesEachAirportsStripsUntilThePluginUnloads) {
    EXPECT_FALSE(Shared());
    {
        RunwayOccupancyShare share([] { return true; });
        EXPECT_EQ(Shared(), "");
        share.OnMessages({Event("EKYT", {{"SAS123", "08L"}, {"OYABC", ""}})});
        EXPECT_EQ(Shared(), "EKYT\nEKYT 08L SAS123\nEKYT - OYABC\n");
        share.OnMessages({Event("EKBI", {}, "other")});
        EXPECT_EQ(Shared(), "EKBI\nEKYT\nEKYT 08L SAS123\nEKYT - OYABC\n");
        share.OnMessages({Event("EKYT", {})});
        EXPECT_EQ(Shared(), "EKBI\nEKYT\n");
        share.OnTimer(0);
        EXPECT_EQ(Shared(), "EKBI\nEKYT\n");
    }
    EXPECT_FALSE(Shared());
}

TEST(RunwayOccupancyShareTest, ClearsWhenTheConnectionOrMembershipEnds) {
    bool connected = true;
    RunwayOccupancyShare share([&] { return connected; });
    const auto event = Event("EKYT", {{"SAS123", "08L"}});

    share.OnMessages({event});
    connected = false;
    share.OnTimer(0);
    EXPECT_EQ(Shared(), "");
    connected = true;

    share.OnMessages({event});
    share.Online();
    EXPECT_EQ(Shared(), "");

    share.SessionChanged("LIVE");
    share.OnMessages({event});
    share.SessionChanged("LIVE");
    EXPECT_EQ(Shared(), "EKYT\nEKYT 08L SAS123\n");
    share.SessionChanged("SWEATBOX");
    EXPECT_EQ(Shared(), "");

    share.OnMessages({event});
    share.MembershipRemoved("EKYT", "replaced");
    EXPECT_EQ(Shared(), "EKYT\nEKYT 08L SAS123\n");
    share.MembershipRemoved("EKYT", "member");
    EXPECT_EQ(Shared(), "");
}

// The backend repeats the occupancy after master info for this reason.
TEST(RunwayOccupancyShareTest, IsOnlyAcceptedFromANewElectionAfterItsMasterInfo) {
    FlightStrips::websocket::MembershipState state;
    wire::Envelope master;
    auto* context = master.mutable_context();
    context->set_instance_id("instance");
    context->set_transport_generation(1);
    context->set_membership_id("member");
    context->set_generation(1);
    context->set_session_id(42);
    context->set_airport("EKYT");
    context->set_environment("LIVE");
    context->set_master_epoch(1);
    master.mutable_master_info();
    ASSERT_TRUE(state.Accept(master, "instance", 1, "LIVE"));

    context->set_master_epoch(2);
    wire::Envelope occupancy;
    *occupancy.mutable_context() = *context;
    occupancy.mutable_runway_occupancy()->set_airport("EKYT");
    EXPECT_FALSE(state.Accept(occupancy, "instance", 1, "LIVE"));
    ASSERT_TRUE(state.Accept(master, "instance", 1, "LIVE"));
    EXPECT_TRUE(state.Accept(occupancy, "instance", 1, "LIVE"));
}

TEST(RunwayOccupancyShareTest, IgnoresWhatAReaderCouldMisread) {
    RunwayOccupancyShare share([] { return true; });
    share.OnMessages({Event("EKYT", {{"SAS 1", "08L"}, {"", "08L"}, {"SAS2", "08 L"}}), "not protobuf"});
    EXPECT_EQ(Shared(), "EKYT\nEKYT - SAS2\n");

    wire::Envelope mismatch;
    mismatch.mutable_context()->set_airport("EKBI");
    mismatch.mutable_runway_occupancy()->set_airport("EKYT");
    share.OnMessages({mismatch.SerializeAsString()});
    EXPECT_EQ(Shared(), "EKYT\nEKYT - SAS2\n");

    // An airport that does not fit is left out rather than cut short.
    Occupants many;
    for (int i = 0; i < 1000; ++i) many.emplace_back("SAS" + std::to_string(i), "08L");
    share.OnMessages({Event("EKYT", many), Event("EKBI", {})});
    EXPECT_EQ(Shared(), "EKBI\n");
}
