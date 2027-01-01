#pragma once
#include <chrono>
#include <cstdint>
#include <string>
#include <vector>

namespace FlightStrips::recordings {
    // Microseconds on the steady clock. On Windows this is the performance
    // counter, which is also what WASAPI stamps captured audio with.
    using Micros = long long;
    inline Micros AudioClock() {
        return std::chrono::duration_cast<std::chrono::microseconds>(std::chrono::steady_clock::now().time_since_epoch()).count();
    }

    // All radio audio is 16-bit mono at this rate.
    inline constexpr int kAudioRate = 48000;
    inline constexpr Micros FramesToMicros(const long long frames) { return frames*1'000'000/kAudioRate; }
    inline constexpr long long MicrosToFrames(const Micros time) { return time*kAudioRate/1'000'000; }
    // Rounded up, for how much audio to leave out.
    inline constexpr long long FramesCovering(const Micros time) { return (time*kAudioRate + 999'999)/1'000'000; }

    // When the first sample of some audio was captured. The two differ when that is
    // uncertain.
    struct CaptureTime { Micros earliest = 0, latest = 0; };

    struct RadioTransmission {
        bool received = false;
        std::string callsign;
        std::vector<long long> frequencies;
        Micros begin = 0, end = 0;
        // Why it ended: released, or why the real end is unknown.
        std::string endReason;
        // Microphone audio from begin. Empty for received transmissions, whose
        // sound is part of the mixed received audio.
        std::vector<std::int16_t> samples;
    };
}
