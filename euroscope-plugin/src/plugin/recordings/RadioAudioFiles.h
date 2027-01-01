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
    //   upload.json             how far RadioAudioUploader has come, if it may send it
    // Times are epoch milliseconds on the same clock as the session's radar data.
    // Every function throws when the disk cannot be written.
    class RadioAudioFiles {
    public:
        using Epoch = std::function<long long(Micros)>;
        static constexpr Micros kMaxPause = 2'000'000, kMaxLength = 300'000'000;
        static constexpr std::chrono::hours kKeepFor{24*30};
        static constexpr auto kIndex = "index.jsonl", kUpload = "upload.json", kUploadPart = "upload.json.part";

        RadioAudioFiles(std::filesystem::path directory, const nlohmann::json& session, Epoch epoch);
        ~RadioAudioFiles();
        void Received(Micros start, std::span<const std::int16_t> samples);
        void Add(const RadioTransmission& transmission);
        // Makes the audio so far readable, also if EuroScope crashes.
        void Flush();
        void Close();

        // Whether an account or recording id can name a folder.
        static bool IsFolderName(const std::string& text);
        // Whether a file name is one of the WAV files above.
        static bool IsClip(const std::filesystem::path& path);
        // The complete lines of a session's index. An unreadable one is null, so
        // that the others keep their number.
        static std::vector<nlohmann::json> ReadIndex(const std::filesystem::path& directory);
        // Adds the files that a crash kept out of the index, if they were last
        // written before the limit. Keeps the index's age. Returns whether there were any.
        static bool ListUnlisted(const std::filesystem::path& directory, std::filesystem::file_time_type limit);
        // Deletes audio last written before the limit. Only touches files this
        // class writes, and folders they leave empty.
        static void RemoveBefore(const std::filesystem::path& root, std::filesystem::file_time_type limit);
        // The same for one session, whatever its age.
        static void Remove(const std::filesystem::path& root, const std::string& owner, const std::string& recordingId);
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
