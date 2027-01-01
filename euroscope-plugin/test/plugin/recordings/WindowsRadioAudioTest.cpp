#include <gtest/gtest.h>
#include <thread>
#include "recordings/RadioAudioPlatform.h"

using namespace FlightStrips::recordings;

// Build machines have no sound, so these only cover failing and stopping.
namespace {
    bool FailsWithinSeconds(const AudioCapture& capture) {
        for (int i = 0; i < 1000; ++i) {
            if (capture.Failed()) return true;
            std::this_thread::sleep_for(std::chrono::milliseconds(10));
        }
        return false;
    }
}

TEST(WindowsRadioAudioTest, AMissingMicrophoneIsReportedAsFailed) {
    const auto platform = CreateWindowsRadioAudio();
    const auto capture = platform->CaptureMicrophone(L"no such device", [](CaptureTime, std::span<const std::int16_t>) { FAIL(); });
    EXPECT_TRUE(FailsWithinSeconds(*capture));
}

TEST(WindowsRadioAudioTest, CapturesStartAndStopWithoutWaiting) {
    const auto platform = CreateWindowsRadioAudio();
    const auto begin = AudioClock();
    for (int i = 0; i < 3; ++i) platform->CaptureOutput({GetCurrentProcessId()}, [](CaptureTime, std::span<const std::int16_t>) {}).reset();
    EXPECT_LT(AudioClock() - begin, 10'000'000);
}

TEST(WindowsRadioAudioTest, AProcessWithoutAMicrophoneHasNone) {
    EXPECT_TRUE(CreateWindowsRadioAudio()->FindMicrophone({GetCurrentProcessId()}).empty());
}
