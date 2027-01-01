#include <gtest/gtest.h>
#include <algorithm>
#include <cstdlib>
#include "recordings/CaptureClock.h"
#include "recordings/PushToTalkRecorder.h"

using namespace FlightStrips::recordings;

namespace {
    constexpr long long kFrames = 480; // 10 ms
    constexpr Micros kPacket = 10'000;
    constexpr std::int16_t kWanted = 1, kPrivate = 2;
    void ExpectTime(const CaptureTime& time, const Micros earliest, const Micros latest) {
        EXPECT_EQ(time.earliest, earliest);
        EXPECT_EQ(time.latest, latest);
    }
}

TEST(CaptureClockTest, UsesTheDriversTimeWhenItAgreesAlsoAfterAStall) {
    const auto times = TimesOf({{960'000, kFrames}, {970'000, kFrames}, {980'000, kFrames}}, 1'000'000);
    ASSERT_EQ(times.size(), 3U);
    ExpectTime(times[0], 960'000, 960'000);
    ExpectTime(times[2], 980'000, 980'000);
    EXPECT_TRUE(TimesOf({}, 0).empty());
}

TEST(CaptureClockTest, PassesOnBothTimesWhenTheyDisagree) {
    ExpectTime(TimesOf({{800'000, kFrames}}, 1'000'000)[0], 800'000, 990'000);
    ExpectTime(TimesOf({{1'200'000, kFrames}}, 1'000'000)[0], 940'000, 990'000);
    ExpectTime(TimesOf({{1'000'000, kFrames}}, 1'000'000)[0], 990'000, 1'000'000);
}

TEST(CaptureClockTest, CountsBackOverAllWaitingAudioWhenADriverFlagsItsTimes) {
    const auto times = TimesOf({{7, kFrames, false}, {985'000, kFrames}}, 1'000'000);
    ExpectTime(times[0], 930'000, 980'000);
    ExpectTime(times[1], 985'000, 985'000);
}

// A driver that is a little ahead is noticed when its audio is read at once.
TEST(CaptureClockTest, SpeechOutsideAPressIsNotSavedWhenTheDriverIsSlightlyAhead) {
    constexpr Micros begin = 1'000'000, end = 1'100'000;
    for (Micros error = 0; error <= 10'000; error += 1'000) {
        for (const Micros offset : {0, 21, 3'333, 7'000}) {
            PushToTalkRecorder recorder;
            recorder.Start();
            recorder.LinkUp(0);
            recorder.Voice(true, 0);
            recorder.Press(begin, {});
            for (Micros at = 900'000 - offset; at < 1'200'000; at += kPacket) {
                std::vector<std::int16_t> samples(kFrames);
                for (long long i = 0; i < kFrames; ++i) {
                    // In 1/48 microseconds, so that the expectation has no rounding.
                    const auto said = at*48 + i*1000;
                    samples[static_cast<std::size_t>(i)] = said >= begin*48 && said < end*48 ? kWanted : kPrivate;
                }
                recorder.Push(TimesOf({{at + error, kFrames}}, at + kPacket)[0], samples);
            }
            recorder.Release(end);
            const auto presses = recorder.Take(end, true);
            ASSERT_EQ(presses.size(), 1U);
            EXPECT_EQ(std::count(presses[0].samples.begin(), presses[0].samples.end(), kPrivate), 0) << "error " << error << " offset " << offset;
            EXPECT_GE(std::count(presses[0].samples.begin(), presses[0].samples.end(), kWanted), kAudioRate*85/1000) << "error " << error << " offset " << offset;
        }
    }
}

// A press from 1.0 s to 2.0 s with every combination of wrong driver times and
// late reading. Whatever is saved must have been said during the press.
TEST(CaptureClockTest, SpeechOutsideAPressIsNeverSavedWhateverTheDriverSaysOrHowLateItIsRead) {
    constexpr Micros begin = 1'000'000, end = 2'000'000;
    struct Driver { Micros error; bool timed; };
    for (const auto [error, timed] : std::vector<Driver>{{0, true}, {0, false}, {-3'000'000, true}, {-200'000, true}, {-100'000, true}, {60'000, true}, {100'000, true}, {3'000'000, true}}) {
        for (const Micros delay : {0, 20'000, 45'000, 70'000, 200'000}) {
            // Either the driver is right or the audio is read on time.
            if ((!timed || error != 0) && delay > kMaxCaptureDelay) continue;
            for (const int batch : {1, 3, 20}) {
                PushToTalkRecorder recorder;
                recorder.Start();
                recorder.LinkUp(0);
                recorder.Voice(true, 0);
                bool pressed = false, released = false;
                long long wanted = 0;
                for (Micros at = 500'000; at < 2'600'000; at += batch*kPacket) {
                    const auto now = at + batch*kPacket + delay;
                    if (!pressed && now > begin) { recorder.Press(begin, {}); pressed = true; }
                    if (!released && now > end) { recorder.Release(end); released = true; }
                    std::vector<CapturedPacket> packets;
                    for (int i = 0; i < batch; ++i) packets.push_back({at + i*kPacket + error, kFrames, timed});
                    const auto times = TimesOf(packets, now);
                    for (int i = 0; i < batch; ++i) {
                        const auto said = at + i*kPacket;
                        const bool during = said >= begin && said < end;
                        recorder.Push(times[static_cast<std::size_t>(i)], std::vector<std::int16_t>(kFrames, during ? kWanted : kPrivate));
                    }
                }
                for (const auto& press : recorder.Take(9'000'000, true)) {
                    EXPECT_EQ(std::count(press.samples.begin(), press.samples.end(), kPrivate), 0) << "error " << error << " timed " << timed << " delay " << delay << " batch " << batch;
                    wanted += std::count(press.samples.begin(), press.samples.end(), kWanted);
                }
                if (error == 0 && timed && delay <= kMaxCaptureDelay) EXPECT_EQ(wanted, kAudioRate) << "a good driver loses nothing, delay " << delay << " batch " << batch;
                if (std::abs(error) <= 10'000) EXPECT_GE(wanted, kAudioRate*3/4);
            }
        }
    }
}
