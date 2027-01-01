#pragma once
#include "RadioTransmission.h"
#include <vector>

namespace FlightStrips::recordings {
    struct CapturedPacket {
        Micros start = 0;
        long long frames = 0;
        // False when the driver says that start is wrong.
        bool timed = true;
    };

    // Decides when captured audio was recorded. Push-to-talk is cut by this time,
    // so a driver that reports wrong times must not move speech into a press.
    class CaptureClock {
    public:
        // The newest audio is normally a few milliseconds old when it is read.
        static constexpr Micros kMaxAge = 50'000, kMaxAhead = 10'000;

        // packets is everything that was waiting, oldest first, and now a time
        // just before it was found that nothing more was. Wrong times are
        // replaced by counting back from now, however long the audio had waited.
        void Correct(std::vector<CapturedPacket>& packets, const Micros now) {
            if (packets.empty()) return;
            bool timed = true;
            for (const auto& packet : packets) timed = timed && packet.timed;
            const auto age = now - packets.back().start - FramesToMicros(packets.back().frames);
            // Once wrong, always wrong: switching back and forth would tear the audio.
            if (timed && (age > kMaxAge || age < -kMaxAhead)) reliable_ = false;
            if (timed && reliable_) return;
            long long waiting = 0;
            for (auto packet = packets.rbegin(); packet != packets.rend(); ++packet) {
                waiting += packet->frames;
                packet->start = now - FramesToMicros(waiting);
            }
        }
    private:
        bool reliable_ = true;
    };
}
