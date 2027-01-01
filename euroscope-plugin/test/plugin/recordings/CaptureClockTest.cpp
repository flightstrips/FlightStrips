#include <gtest/gtest.h>
#include "recordings/CaptureClock.h"

using namespace FlightStrips::recordings;

namespace {
    constexpr long long kFrames = 480; // 10 ms
    std::vector<Micros> Starts(CaptureClock& clock, std::vector<CapturedPacket> packets, const Micros now) {
        clock.Correct(packets, now);
        std::vector<Micros> starts;
        for (const auto& packet : packets) starts.push_back(packet.start);
        return starts;
    }
}

TEST(CaptureClockTest, KeepsPlausibleTimesAlsoAfterAStall) {
    CaptureClock clock;
    EXPECT_EQ(Starts(clock, {{980'000, kFrames}}, 1'000'000), std::vector<Micros>{980'000});
    EXPECT_EQ(Starts(clock, {{1'000'000, kFrames}, {1'010'000, kFrames}, {1'180'000, kFrames}}, 1'200'000),
              (std::vector<Micros>{1'000'000, 1'010'000, 1'180'000}));
    EXPECT_TRUE(Starts(clock, {}, 0).empty());
}

TEST(CaptureClockTest, CountsBackOverAllWaitingAudioWhenADriverFlagsItsTimes) {
    CaptureClock clock;
    EXPECT_EQ(Starts(clock, {{7, kFrames, false}, {9, kFrames}, {11, kFrames}}, 1'000'000), (std::vector<Micros>{970'000, 980'000, 990'000}));
    // A flagged packet says nothing about the next ones.
    EXPECT_EQ(Starts(clock, {{995'000, kFrames}}, 1'010'000), std::vector<Micros>{995'000});
}

TEST(CaptureClockTest, StopsTrustingADriverWhoseTimesAreTooOldOrInTheFuture) {
    for (const Micros error : {-2'000'000, -100'000, 50'000, 2'000'000}) {
        CaptureClock clock;
        EXPECT_EQ(Starts(clock, {{990'000 + error, kFrames}}, 1'000'000), std::vector<Micros>{990'000}) << error;
        EXPECT_EQ(Starts(clock, {{1'000'000, kFrames}}, 1'011'000), std::vector<Micros>{1'001'000}) << error;
    }
}
