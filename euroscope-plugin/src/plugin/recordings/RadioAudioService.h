#pragma once
#include "PushToTalkRecorder.h"
#include "RadioAudioFiles.h"
#include "RadioAudioPlatform.h"
#include "RecordingSession.h"
#include "TrackAudioFeed.h"
#include "handlers/TimedEventHandler.h"
#include "websocket/WebSocket.h"
#include <condition_variable>
#include <mutex>
#include <set>
#include <thread>

namespace FlightStrips::recordings {
    // Records TrackAudio's sound, and the microphone during push-to-talk, next to
    // the session recording when the controller has turned it on.
    //
    // EuroScope's thread only says which session to record. A worker thread finds
    // TrackAudio, owns the captures and the connection, and writes the files. The
    // connection and the captures report on their own threads, so push-to-talk
    // opens and closes the microphone recording without waiting for a timer.
    class RadioAudioService final : public handlers::TimedEventHandler {
    public:
        struct Options {
            std::chrono::milliseconds tick{100};
            // How often TrackAudio and its microphone are looked for.
            Micros look = 2'000'000;
            // How long something may be missing before the controller is told.
            Micros trackAudioMissing = 120'000'000, connectionMissing = 30'000'000, microphoneMissing = 30'000'000;
            // How often written audio is made readable and free disk space is checked.
            Micros flush = 5'000'000;
            std::uintmax_t minimumFreeBytes = 2ULL << 30;
            std::function<std::uintmax_t(const std::filesystem::path&)> freeBytes =
                [](const std::filesystem::path& path) { return std::filesystem::space(path).available; };
        };
        using Enabled = std::function<bool()>;
        using CurrentSession = std::function<std::optional<RecordingSession>()>;
        using Notify = std::function<void(const std::string&)>;
        using Connect = std::function<std::unique_ptr<websocket::WebSocket>(message_callback, on_connected_callback)>;

        // enabled, session and notify are only called from OnTimer and Update.
        RadioAudioService(std::filesystem::path root, std::shared_ptr<RadioAudioPlatform> platform, Connect connect,
                          Enabled enabled, CurrentSession session, Notify notify, Options options);
        RadioAudioService(std::filesystem::path root, std::shared_ptr<RadioAudioPlatform> platform, Connect connect,
                          Enabled enabled, CurrentSession session, Notify notify)
            : RadioAudioService(std::move(root), std::move(platform), std::move(connect), std::move(enabled),
                                std::move(session), std::move(notify), Options{}) {}
        ~RadioAudioService() override;
        void OnTimer(int) override { Update(); }
        // Applies a changed setting or session. Once it returns, nothing said
        // after turning recording off is kept.
        void Update();
        void Stop();
    private:
        // Owned by the worker thread.
        struct Recording {
            std::unique_ptr<RadioAudioFiles> files;
            std::optional<TrackAudioProcess> process;
            std::unique_ptr<AudioCapture> output, microphone;
            std::wstring microphoneId;
            bool requested = false;
            Micros nextLook = 0, nextFlush = 0, processSince = 0, connectedAt = 0, microphoneSeen = 0, microphoneOpened = 0;
        };
        // What to add to audio clock milliseconds to get the session's time, and
        // since when. Kept because the session's clock can be corrected while
        // audio from before that is still being written.
        struct ClockMapping { Micros from; long long offset; };
        struct Chunk { Micros start; std::vector<std::int16_t> samples; };

        std::filesystem::path root_;
        std::shared_ptr<RadioAudioPlatform> platform_;
        Connect connect_;
        Enabled enabled_;
        CurrentSession current_;
        Notify notify_;
        Options options_;

        // Everything below is guarded by mutex_.
        mutable std::mutex mutex_;
        std::condition_variable changed_;
        std::optional<RecordingSession> session_;
        // Counts changes to session_, so that off and on again is noticed.
        std::uint64_t generation_ = 0;
        bool stopping_ = false;
        // False between the end of a session and the worker having started the next.
        bool recording_ = false, voice_ = false;
        std::vector<ClockMapping> clock_;
        PushToTalkRecorder pushToTalk_;
        TrackAudioFeed feed_;
        std::vector<Chunk> received_;
        std::size_t receivedFrames_ = 0;
        std::shared_ptr<websocket::WebSocket> socket_;
        std::vector<std::string> notices_;
        std::set<std::string> noticed_;

        std::thread worker_;

        void Run();
        void Open(Recording& recording, const RecordingSession& session);
        void Close(Recording& recording);
        void Write(Recording& recording, bool all);
        void Look(Recording& recording);
        void Disconnect(Recording& recording);
        void CheckSpace() const;
        void OnMessage(const std::string& message);
        void OnReceived(CaptureTime time, std::span<const std::int16_t> samples);
        void OnMicrophone(CaptureTime time, std::span<const std::int16_t> samples);
        void Tell(const std::string& message);
        [[nodiscard]] long long Epoch(Micros time) const;
        // These need mutex_.
        void EndRecording(Micros now);
        void LinkLost(Micros now);
        void UpdateClock(long long clockOffset);
        void TellLocked(const std::string& message);
    };
}
