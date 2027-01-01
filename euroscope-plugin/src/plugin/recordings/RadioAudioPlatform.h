#pragma once
#include "RadioTransmission.h"
#include <functional>
#include <memory>
#include <optional>
#include <span>

namespace FlightStrips::recordings {
    // Called on the capture's own thread. start is when the first sample was captured.
    using AudioSink = std::function<void(Micros start, std::span<const std::int16_t> samples)>;

    // A running capture. Destroying it stops it; its sink is not called after that.
    class AudioCapture {
    public:
        virtual ~AudioCapture() = default;
        // True once the capture has stopped by itself, for example because the
        // device was unplugged. It must then be replaced.
        [[nodiscard]] virtual bool Failed() const = 0;
    };

    struct TrackAudioProcess {
        unsigned long id = 0;
        // Tells a restarted TrackAudio from the old one when Windows reuses the id.
        unsigned long long createdAt = 0;
        bool operator==(const TrackAudioProcess&) const = default;
    };

    // What radio audio recording needs from Windows.
    class RadioAudioPlatform {
    public:
        virtual ~RadioAudioPlatform() = default;
        // Whether one program's sound can be captured without the others'.
        [[nodiscard]] virtual bool Supported() const = 0;
        virtual std::optional<TrackAudioProcess> FindTrackAudio() = 0;
        // The microphone TrackAudio has open, or empty.
        virtual std::wstring FindMicrophone(const TrackAudioProcess& process) = 0;
        // Captures start in the background and never block the caller.
        virtual std::unique_ptr<AudioCapture> CaptureOutput(const TrackAudioProcess& process, AudioSink sink) = 0;
        virtual std::unique_ptr<AudioCapture> CaptureMicrophone(const std::wstring& microphone, AudioSink sink) = 0;
    };

    std::shared_ptr<RadioAudioPlatform> CreateWindowsRadioAudio();
}
