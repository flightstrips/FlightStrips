#include <gtest/gtest.h>
#include <nlohmann/json.hpp>
#include "recordings/TrackAudioFeed.h"

using namespace FlightStrips::recordings;
using Event = TrackAudioFeed::Event;

namespace {
    std::string Rx(const char* type, const char* callsign, const long long frequency) {
        return nlohmann::json{{"type", type}, {"value", {{"callsign", callsign}, {"pFrequencyHz", frequency}, {"activeTransmitters", nlohmann::json::array()}}}}.dump();
    }
}

TEST(TrackAudioFeedTest, OnlyEverAsksForState) {
    std::vector<std::string> types;
    for (const auto* request : TrackAudioFeed::kRequests) types.push_back(nlohmann::json::parse(request)["type"]);
    EXPECT_EQ(types, (std::vector<std::string>{"kGetStationStates", "kGetVoiceConnectedState"}));
}

TEST(TrackAudioFeedTest, ReportsPushToTalkAndVoice) {
    TrackAudioFeed feed;
    EXPECT_EQ(feed.Receive(R"({"type":"kTxBegin","value":{}})", 0), Event::Press);
    EXPECT_EQ(feed.Receive(R"({"type":"kTxEnd","value":{}})", 0), Event::Release);
    EXPECT_EQ(feed.Receive(R"({"type":"kTxEnd"})", 0), Event::Release);
    EXPECT_EQ(feed.Receive(R"({"type":"kVoiceConnectedState","value":{"connected":true}})", 0), Event::VoiceConnected);
    EXPECT_EQ(feed.Receive(R"({"type":"kVoiceConnectedState","value":{"connected":false}})", 0), Event::VoiceDisconnected);
    EXPECT_EQ(feed.Receive(R"({"type":"kVoiceConnectedState","value":{}})", 0), Event::VoiceDisconnected);
}

TEST(TrackAudioFeedTest, UnreadableMessagesAreReportedAndUnknownOnesIgnored) {
    TrackAudioFeed feed;
    for (const auto* text : {"", "{", "[]", "3", R"({"value":{}})", R"({"type":4})"}) EXPECT_EQ(feed.Receive(text, 0), Event::Unreadable) << text;
    EXPECT_EQ(feed.Receive(std::string((1U << 20) + 1, ' '), 0), Event::Unreadable);
    for (const auto* text : {R"({"type":"kSomethingNew","value":{}})", R"({"type":"kRxBegin"})", R"({"type":"kRxBegin","value":[]})",
        R"({"type":"kRxBegin","value":{"callsign":5,"pFrequencyHz":"x"}})", R"({"type":"kStationStates","value":{"stations":[3,null,{"value":4}]}})"})
        EXPECT_EQ(feed.Receive(text, 0), Event::None) << text;
    EXPECT_TRUE(feed.Take().empty());
}

TEST(TrackAudioFeedTest, ListsOverlappingReceptionsByCallsignAndFrequency) {
    TrackAudioFeed feed;
    feed.Receive(Rx("kRxBegin", "SAS123", 118'105'000), 10);
    feed.Receive(Rx("kRxBegin", "DLH4AB", 118'105'000), 20);
    feed.Receive(Rx("kRxBegin", "SAS123", 118'105'000), 25);
    feed.Receive(Rx("kRxEnd", "SAS123", 118'105'000), 30);
    feed.Receive(Rx("kRxEnd", "NEVER", 118'105'000), 35);
    auto ended = feed.Take();
    ASSERT_EQ(ended.size(), 1U);
    EXPECT_TRUE(ended[0].received);
    EXPECT_EQ(ended[0].callsign, "SAS123");
    EXPECT_EQ(ended[0].frequencies, std::vector<long long>{118'105'000});
    EXPECT_EQ(ended[0].begin, 10);
    EXPECT_EQ(ended[0].end, 30);
    EXPECT_EQ(ended[0].endReason, "released");

    feed.Reset(40, "link-lost");
    ended = feed.Take();
    ASSERT_EQ(ended.size(), 1U);
    EXPECT_EQ(ended[0].callsign, "DLH4AB");
    EXPECT_EQ(ended[0].endReason, "link-lost");
    EXPECT_TRUE(feed.Take().empty());
}

TEST(TrackAudioFeedTest, VoiceLossEndsReceptions) {
    TrackAudioFeed feed;
    feed.Receive(Rx("kRxBegin", "SAS123", 118'105'000), 10);
    feed.Receive(R"({"type":"kVoiceConnectedState","value":{"connected":false}})", 20);
    const auto ended = feed.Take();
    ASSERT_EQ(ended.size(), 1U);
    EXPECT_EQ(ended[0].endReason, "voice-disconnected");
}

TEST(TrackAudioFeedTest, FollowsWhichFrequenciesTransmit) {
    TrackAudioFeed feed;
    const auto station = [](const long long frequency, const bool tx) {
        return nlohmann::json{{"type", "kStationStateUpdate"}, {"value", {{"callsign", "EKCH_TWR"}, {"frequency", frequency}, {"tx", tx}, {"rx", true}}}};
    };
    feed.Receive(nlohmann::json{{"type", "kStationStates"}, {"value", {{"stations", {station(118'105'000, true), station(121'905'000, false)}}}}}.dump(), 0);
    EXPECT_EQ(feed.TransmitFrequencies(), std::vector<long long>{118'105'000});
    feed.Receive(station(121'905'000, true).dump(), 0);
    EXPECT_EQ(feed.TransmitFrequencies(), (std::vector<long long>{118'105'000, 121'905'000}));
    feed.Receive(R"({"type":"kFrequencyRemoved","value":{"frequency":118105000}})", 0);
    EXPECT_EQ(feed.TransmitFrequencies(), std::vector<long long>{121'905'000});
    // TrackAudio sends this for a station it does not know.
    feed.Receive(R"({"type":"kStationStateUpdate","value":{"callsign":"X","isAvailable":false}})", 0);
    EXPECT_EQ(feed.TransmitFrequencies(), std::vector<long long>{121'905'000});
    feed.Reset(1, "link-lost");
    EXPECT_TRUE(feed.TransmitFrequencies().empty());
}
