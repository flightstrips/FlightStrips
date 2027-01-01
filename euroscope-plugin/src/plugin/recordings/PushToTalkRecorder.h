#pragma once
#include "RadioTransmission.h"
#include <deque>
#include <span>

namespace FlightStrips::recordings {
    // Decides which microphone audio may be kept. Audio is kept only between a
    // push-to-talk press reported by TrackAudio and its end. Everything else is
    // dropped on arrival, and a press is handed out for writing only once it has
    // ended and is cut to its exact end, so nothing outside it reaches the disk.
    //
    // A press ends when TrackAudio reports the release, and also whenever the
    // release could be missed: lost link, lost voice, an unreadable message, or a
    // press longer than kMaxPress. Only a new press starts recording again.
    //
    // Not thread-safe, and takes every time as an argument.
    class PushToTalkRecorder {
    public:
        static constexpr Micros kMaxPress = 120'000'000;
        // How long after its end a press waits for audio captured before it.
        static constexpr Micros kTail = 250'000;

        void Start();
        void Stop(Micros now);
        void LinkUp(Micros now);
        void LinkLost(Micros now);
        void Voice(bool connected, Micros now);
        void Unreadable(Micros now);
        void Press(Micros now, std::vector<long long> frequencies);
        void Release(Micros now);
        void Expire(Micros now);
        // start is when the first sample was captured.
        void Push(Micros start, std::span<const std::int16_t> samples);
        // Presses that are complete; all also returns those still in their tail.
        std::vector<RadioTransmission> Take(Micros now, bool all = false);
        [[nodiscard]] bool Pressed() const { return pressed_; }
    private:
        // Where a stored packet begins: in the samples, and in frames after the
        // press by capture time. These drift apart by the jitter that is ignored.
        struct Stored { long long index, position, count; };
        void End(Micros now, const char* reason);
        bool active_ = false, linked_ = false, voice_ = false;
        // True when the last entry of presses_ has not ended yet.
        bool pressed_ = false;
        std::deque<RadioTransmission> presses_;
        // For the press that has not ended yet.
        std::vector<Stored> stored_;
    };
}
