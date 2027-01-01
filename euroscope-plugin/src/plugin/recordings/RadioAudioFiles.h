#pragma once
#include "RadioTransmission.h"
#include <filesystem>
#include <fstream>
#include <functional>
#include <memory>
#include <nlohmann/json.hpp>
#include <span>

namespace FlightStrips::recordings {
    // Writes one session's radio audio to its own folder:
    //   received-<time>.wav     what TrackAudio played, without the silence between
    //   transmitted-<time>.wav  one push-to-talk press
    //   index.jsonl             one line per file and per transmission
    // Times are epoch milliseconds on the same clock as the session's radar data.
    // Every function throws when the disk cannot be written.
    class RadioAudioFiles {
    public:
        using Epoch = std::function<long long(Micros)>;
        static constexpr Micros kMaxPause = 2'000'000, kMaxLength = 300'000'000;
        static constexpr std::chrono::hours kKeepFor{24*30};

        RadioAudioFiles(std::filesystem::path directory, const nlohmann::json& session, Epoch epoch);
        ~RadioAudioFiles();
        void Received(Micros start, std::span<const std::int16_t> samples);
        void Add(const RadioTransmission& transmission);
        // Makes the audio so far readable, also if EuroScope crashes.
        void Flush();
        void Close();

        // Deletes audio last written before the limit. Only touches files this
        // class writes, and folders they leave empty.
        static void RemoveBefore(const std::filesystem::path& root, std::filesystem::file_time_type limit);
    private:
        class Wav {
        public:
            explicit Wav(const std::filesystem::path& path);
            void Write(std::span<const std::int16_t> samples);
            void Silence(long long frames);
            void UpdateHeader();
            [[nodiscard]] long long Frames() const { return frames_; }
        private:
            std::ofstream file_;
            long long frames_ = 0;
        };
        std::filesystem::path directory_;
        Epoch epoch_;
        std::ofstream index_;
        std::unique_ptr<Wav> received_;
        std::filesystem::path receivedPath_;
        Micros receivedStart_ = 0;
        long long receivedStartedAt_ = 0, quietFrames_ = 0;
        void Line(const nlohmann::json& line);
        void EndReceived();
        [[nodiscard]] std::filesystem::path Name(const char* stream, long long startedAt) const;
        void Listed(const char* stream, const std::filesystem::path& path, long long startedAt, long long frames);
    };
}
