#include <gtest/gtest.h>
#include <algorithm>
#include <functional>
#include "recordings/PushToTalkRecorder.h"

using namespace FlightStrips::recordings;

namespace {
    constexpr Micros kSecond = 1'000'000, kPacket = 10'000;
    // Speech in a press is 1, and speech that must never be kept is 2.
    constexpr std::int16_t kWanted = 1, kPrivate = 2;

    class PushToTalkRecorderTest : public testing::Test {
    protected:
        PushToTalkRecorder recorder;
        void SetUp() override {
            recorder.Start();
            recorder.LinkUp(0);
            recorder.Voice(true, 0);
        }
        // Sends 10 ms packets, where samples in [from, to) are wanted.
        void Speak(const Micros start, const Micros end, const Micros from, const Micros to) {
            for (auto at = start; at < end; at += kPacket) {
                std::vector<std::int16_t> samples(static_cast<std::size_t>(MicrosToFrames(kPacket)));
                for (std::size_t i = 0; i < samples.size(); ++i) {
                    const auto time = at + FramesToMicros(static_cast<long long>(i));
                    samples[i] = time >= from && time < to ? kWanted : kPrivate;
                }
                recorder.Push({at, at}, samples);
            }
        }
        static long long Private(const RadioTransmission& press) { return std::count(press.samples.begin(), press.samples.end(), kPrivate); }
    };
}

TEST_F(PushToTalkRecorderTest, KeepsOnlySpeechDuringThePress) {
    Speak(0, kSecond, 0, 0);
    EXPECT_TRUE(recorder.Take(kSecond, true).empty());
    recorder.Press(kSecond + 3'333, {118'105'000});
    Speak(kSecond, 2*kSecond, kSecond + 3'333, 9*kSecond);
    recorder.Release(2*kSecond - 4'444);
    Speak(2*kSecond, 3*kSecond, 0, 0);

    const auto presses = recorder.Take(3*kSecond);
    ASSERT_EQ(presses.size(), 1U);
    EXPECT_EQ(presses[0].begin, kSecond + 3'333);
    EXPECT_EQ(presses[0].end, 2*kSecond - 4'444);
    EXPECT_EQ(presses[0].endReason, "released");
    EXPECT_EQ(presses[0].frequencies, std::vector<long long>{118'105'000});
    EXPECT_EQ(Private(presses[0]), 0);
    EXPECT_NEAR(static_cast<double>(presses[0].samples.size()), static_cast<double>(MicrosToFrames(kSecond - 7'777)), 2);
}

TEST_F(PushToTalkRecorderTest, AudioArrivingLateIsStillCutToThePress) {
    recorder.Press(kSecond, {});
    recorder.Release(2*kSecond);
    EXPECT_TRUE(recorder.Take(2*kSecond + PushToTalkRecorder::kTail).empty());
    Speak(0, 3*kSecond, kSecond, 2*kSecond);
    const auto presses = recorder.Take(2*kSecond + PushToTalkRecorder::kTail + 1);
    ASSERT_EQ(presses.size(), 1U);
    EXPECT_EQ(Private(presses[0]), 0);
    EXPECT_EQ(presses[0].samples.size(), static_cast<std::size_t>(kAudioRate));
}

TEST_F(PushToTalkRecorderTest, QuickPressesDoNotShareAudio) {
    recorder.Press(kSecond, {});
    Speak(kSecond, kSecond + 100'000, kSecond, 9*kSecond);
    recorder.Release(kSecond + 100'000);
    Speak(kSecond + 100'000, kSecond + 150'000, 0, 0);
    recorder.Press(kSecond + 150'000, {});
    Speak(kSecond + 150'000, kSecond + 250'000, kSecond, 9*kSecond);
    recorder.Release(kSecond + 250'000);
    const auto presses = recorder.Take(3*kSecond);
    ASSERT_EQ(presses.size(), 2U);
    for (const auto& press : presses) {
        EXPECT_EQ(Private(press), 0);
        EXPECT_EQ(press.samples.size(), 4800U);
    }
}

TEST_F(PushToTalkRecorderTest, ASampleJustBeforeThePressIsLeftOut) {
    recorder.Press(kSecond + 21, {});
    // The second sample was said 20.8 microseconds after the first.
    std::vector<std::int16_t> samples(480, kWanted);
    samples[0] = samples[1] = kPrivate;
    recorder.Push({kSecond, kSecond}, samples);
    recorder.Release(2*kSecond);
    const auto presses = recorder.Take(3*kSecond);
    ASSERT_EQ(presses.size(), 1U);
    EXPECT_EQ(Private(presses[0]), 0);
    EXPECT_EQ(presses[0].samples.size(), 478U);
}

TEST_F(PushToTalkRecorderTest, AGapTooSmallToFillDoesNotLetLaterSpeechIn) {
    recorder.Press(0, {});
    // The first 15 ms never arrive, so the samples are stored 15 ms early.
    for (Micros at = 15'000; at < 130'000; at += 5'000) {
        const auto value = at < 100'000 ? kWanted : kPrivate;
        recorder.Push({at, at}, std::vector<std::int16_t>(240, value));
    }
    recorder.Release(100'000);
    const auto presses = recorder.Take(kSecond);
    ASSERT_EQ(presses.size(), 1U);
    EXPECT_EQ(Private(presses[0]), 0);
    EXPECT_EQ(presses[0].samples.size(), static_cast<std::size_t>(MicrosToFrames(85'000)));
}

TEST_F(PushToTalkRecorderTest, MissingAudioBecomesSilenceSoTheRestStaysInPlace) {
    recorder.Press(0, {});
    Speak(0, 100'000, 0, 9*kSecond);
    Speak(500'000, 600'000, 0, 9*kSecond);
    recorder.Release(600'000);
    const auto presses = recorder.Take(kSecond);
    ASSERT_EQ(presses.size(), 1U);
    ASSERT_EQ(presses[0].samples.size(), 28'800U);
    EXPECT_EQ(presses[0].samples[4799], kWanted);
    EXPECT_EQ(presses[0].samples[4800], 0);
    EXPECT_EQ(presses[0].samples[24'000], kWanted);
}

TEST_F(PushToTalkRecorderTest, LosingCertaintyEndsThePressUntilTheNextOne) {
    struct Case { const char* reason; std::function<void(Micros)> lose; };
    const std::vector<Case> cases{
        {"link-lost", [this](const Micros now) { recorder.LinkLost(now); }},
        {"link-lost", [this](const Micros now) { recorder.LinkUp(now); }},
        {"voice-disconnected", [this](const Micros now) { recorder.Voice(false, now); }},
        {"unknown", [this](const Micros now) { recorder.Unreadable(now); }},
        {"recording-stopped", [this](const Micros now) { recorder.Stop(now); }},
    };
    for (const auto& [reason, lose] : cases) {
        recorder.Start();
        recorder.LinkUp(0);
        recorder.Voice(true, 0);
        recorder.Press(kSecond, {});
        Speak(kSecond, 2*kSecond, kSecond, 9*kSecond);
        lose(2*kSecond);
        EXPECT_FALSE(recorder.Pressed()) << reason;
        Speak(2*kSecond, 3*kSecond, 0, 0);
        const auto presses = recorder.Take(3*kSecond);
        ASSERT_EQ(presses.size(), 1U) << reason;
        EXPECT_EQ(presses[0].endReason, reason);
        EXPECT_EQ(presses[0].end, 2*kSecond);
        EXPECT_EQ(Private(presses[0]), 0) << reason;
    }
}

TEST_F(PushToTalkRecorderTest, APressIsIgnoredUnlessLinkAndVoiceAreUp) {
    recorder.LinkLost(0);
    recorder.Press(1, {});
    EXPECT_FALSE(recorder.Pressed());
    recorder.LinkUp(2);
    recorder.Press(3, {});
    EXPECT_FALSE(recorder.Pressed());
    recorder.Voice(true, 4);
    recorder.Press(5, {});
    EXPECT_TRUE(recorder.Pressed());
    recorder.Stop(6);
    recorder.Press(7, {});
    EXPECT_FALSE(recorder.Pressed());
}

TEST_F(PushToTalkRecorderTest, AStuckPressEndsAtTheLimitEvenIfNoticedLate) {
    recorder.Press(0, {});
    const auto limit = PushToTalkRecorder::kMaxPress;
    Speak(limit - 50'000, limit + 50'000, 0, limit);
    recorder.Expire(limit);
    EXPECT_TRUE(recorder.Pressed());
    recorder.Expire(limit + 5*kSecond);
    EXPECT_FALSE(recorder.Pressed());
    const auto presses = recorder.Take(limit + 5*kSecond);
    ASSERT_EQ(presses.size(), 1U);
    EXPECT_EQ(presses[0].end, limit);
    EXPECT_EQ(presses[0].endReason, "too-long");
    EXPECT_EQ(Private(presses[0]), 0);
}

TEST_F(PushToTalkRecorderTest, APressWithoutMicrophoneIsStillListed) {
    recorder.Press(0, {121'500'000});
    recorder.Press(100, {});
    recorder.Release(kSecond);
    recorder.Release(2*kSecond);
    const auto presses = recorder.Take(kSecond, true);
    ASSERT_EQ(presses.size(), 1U);
    EXPECT_TRUE(presses[0].samples.empty());
    EXPECT_EQ(presses[0].end, kSecond);
}

TEST_F(PushToTalkRecorderTest, TakeNeverReturnsAnUnfinishedPress) {
    recorder.Press(0, {});
    EXPECT_TRUE(recorder.Take(kSecond, true).empty());
    EXPECT_TRUE(recorder.Pressed());
}
