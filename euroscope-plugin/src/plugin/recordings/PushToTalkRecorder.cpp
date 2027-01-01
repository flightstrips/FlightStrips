#include "PushToTalkRecorder.h"
#include <algorithm>
#include <utility>

namespace FlightStrips::recordings {
    namespace {
        // Capture timestamps jitter by less than this; a larger hole is missing audio.
        constexpr long long kMaxJitterFrames = kAudioRate/50;
    }
    void PushToTalkRecorder::Start() {
        active_ = true;
        linked_ = voice_ = pressed_ = false;
        presses_.clear();
        stored_.clear();
    }
    void PushToTalkRecorder::Stop(const Micros now) { End(now, "recording-stopped"); active_ = false; }
    void PushToTalkRecorder::LinkUp(const Micros now) { End(now, "link-lost"); linked_ = true; voice_ = false; }
    void PushToTalkRecorder::LinkLost(const Micros now) { End(now, "link-lost"); linked_ = voice_ = false; }
    void PushToTalkRecorder::Voice(const bool connected, const Micros now) {
        if (!connected) End(now, "voice-disconnected");
        voice_ = connected;
    }
    void PushToTalkRecorder::Unreadable(const Micros now) { End(now, "unknown"); }
    void PushToTalkRecorder::Release(const Micros now) { End(now, "released"); }
    void PushToTalkRecorder::Press(const Micros now, std::vector<long long> frequencies) {
        Expire(now);
        if (!active_ || !linked_ || !voice_ || pressed_) return;
        presses_.push_back({.frequencies = std::move(frequencies), .begin = now});
        pressed_ = true;
        stored_.clear();
    }
    void PushToTalkRecorder::Expire(const Micros now) {
        if (pressed_ && now > presses_.back().begin + kMaxPress) End(now, "too-long");
    }
    void PushToTalkRecorder::End(const Micros now, const char* reason) {
        if (!pressed_) return;
        pressed_ = false;
        auto& press = presses_.back();
        press.end = std::clamp(now, press.begin, press.begin + kMaxPress);
        press.endReason = reason;
        // Audio captured after the end may have arrived before it was known. Cut
        // by capture time as well as by length.
        const auto frames = MicrosToFrames(press.end - press.begin);
        auto size = std::min(static_cast<long long>(press.samples.size()), frames);
        for (const auto& packet : stored_)
            if (packet.position + packet.count > frames) size = std::min(size, packet.index + std::max(0LL, frames - packet.position));
        press.samples.resize(static_cast<std::size_t>(size));
        stored_.clear();
    }
    void PushToTalkRecorder::Push(const CaptureTime time, const std::span<const std::int16_t> samples) {
        const auto start = time.earliest;
        // How much later it may have been, rounded up.
        const auto uncertain = MicrosToFrames(time.latest - time.earliest + 999'999/kAudioRate);
        for (auto& press : presses_) {
            const bool open = pressed_ && &press == &presses_.back();
            const auto limit = MicrosToFrames((open ? press.begin + kMaxPress : press.end) - press.begin);
            // Where the first sample belongs, in frames after the press began.
            auto position = start >= press.begin ? MicrosToFrames(start - press.begin)
                                                 : -MicrosToFrames(press.begin - start + 999'999/kAudioRate);
            const long long skip = std::max(0LL, -position);
            position += skip;
            auto size = static_cast<long long>(press.samples.size());
            if (position + uncertain >= limit || skip >= static_cast<long long>(samples.size())) continue;
            if (position > size + kMaxJitterFrames) {
                press.samples.resize(static_cast<std::size_t>(position));
                size = position;
            }
            // Bounded by capture time as well as by length: jitter must not let
            // a packet from after the end fill up a slightly short press.
            const auto count = std::min({static_cast<long long>(samples.size()) - skip, limit - position - uncertain, limit - size});
            if (count <= 0) continue;
            const auto kept = samples.subspan(static_cast<std::size_t>(skip), static_cast<std::size_t>(count));
            press.samples.insert(press.samples.end(), kept.begin(), kept.end());
            if (open) stored_.push_back({size, position + uncertain, count});
        }
    }
    std::vector<RadioTransmission> PushToTalkRecorder::Take(const Micros now, const bool all) {
        std::vector<RadioTransmission> done;
        while (!presses_.empty() && !(pressed_ && presses_.size() == 1) && (all || now > presses_.front().end + kTail)) {
            done.push_back(std::move(presses_.front()));
            presses_.pop_front();
        }
        return done;
    }
}
