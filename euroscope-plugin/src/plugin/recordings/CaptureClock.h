#pragma once
#include "RadioTransmission.h"
#include <vector>

namespace FlightStrips::recordings {
    struct CapturedPacket {
        // When the driver says that the first sample was captured.
        Micros start = 0;
        long long frames = 0;
        // False when the driver says that start is wrong.
        bool timed = true;
    };

    // Audio is normally at most this old when it is read.
    inline constexpr Micros kMaxCaptureDelay = 50'000;

    // Decides when captured audio was recorded. Push-to-talk is cut by this time,
    // so a wrong one could save speech from outside a press. The driver's time is
    // used when it agrees with when the audio was read. When it is much older,
    // either can be wrong, the driver's or, after a stall, ours, and both are
    // passed on.
    //
    // packets is everything that was waiting, oldest first, and now a time just
    // before it was found that nothing more was.
    inline std::vector<CaptureTime> TimesOf(const std::vector<CapturedPacket>& packets, const Micros now) {
        constexpr Micros maxAhead = 10'000;
        std::vector<CaptureTime> times(packets.size());
        long long waiting = 0;
        for (auto i = packets.size(); i-- > 0;) {
            const auto& packet = packets[i];
            waiting += packet.frames;
            const auto read = now - FramesToMicros(waiting);
            const auto delay = read - packet.start;
            // A time in the future is as useless as one the driver calls wrong.
            if (!packet.timed || delay < -maxAhead) times[i] = {read - kMaxCaptureDelay, read};
            // Slightly ahead, which cannot be right either: it was read before then.
            else if (delay < 0) times[i] = {read, packet.start};
            else if (delay <= kMaxCaptureDelay) times[i] = {packet.start, packet.start};
            else times[i] = {packet.start, read};
        }
        return times;
    }
}
