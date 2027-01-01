#pragma once
#include "RadioAudioFiles.h"
#include "RecordingSession.h"
#include "RetrySchedule.h"
#include "handlers/TimedEventHandler.h"
#include "http/Http.h"
#include <atomic>
#include <condition_variable>
#include <mutex>
#include <optional>
#include <set>
#include <thread>

namespace FlightStrips::recordings {
    // Sends a session's recorded radio audio to the server when the controller
    // has turned that on, so that they can hear it in Playback.
    //
    // It works from the files RadioAudioFiles writes, on a thread of its own, so
    // it delays neither EuroScope nor the radar upload. upload.json in a session's
    // folder says that its audio may be sent, from when, and how far it has come.
    // Without that file nothing is sent. The audio files are only read.
    //
    // Several EuroScopes can share these files. Each one sends the sessions it
    // recorded itself, and those that nobody has written to for a while.
    class RadioAudioUploader final : public handlers::TimedEventHandler {
    public:
        struct Account { std::string cid, token; };
        struct Options {
            std::chrono::milliseconds tick{5000};
            // How long a session's files must have been left alone before another
            // EuroScope sends it, and before what a crash left unlisted is sent.
            // Longer than one file can take.
            std::chrono::milliseconds quiet = std::chrono::minutes(10);
        };
        using Enabled = std::function<bool()>;
        // The signed-in controller; both parts are empty when nobody is.
        using SignedIn = std::function<Account()>;
        using CurrentSession = std::function<std::optional<RecordingSession>()>;
        using Notify = std::function<void(const std::string&)>;
        // PUTs a body of a content type to a url with a token.
        using Put = std::function<http::BearerResponse(const std::string&, const std::string&, const std::string&, const std::string&, const std::atomic_bool&)>;

        // All but put are only called from OnTimer and Update.
        RadioAudioUploader(std::filesystem::path root, std::string apiOrigin, Enabled enabled, SignedIn signedIn,
                           CurrentSession session, Notify notify, Put put, Options options);
        RadioAudioUploader(std::filesystem::path root, std::string apiOrigin, Enabled enabled, SignedIn signedIn,
                           CurrentSession session, Notify notify, Put put)
            : RadioAudioUploader(std::move(root), std::move(apiOrigin), std::move(enabled), std::move(signedIn),
                                 std::move(session), std::move(notify), std::move(put), Options{}) {}
        ~RadioAudioUploader() override;
        void OnTimer(int) override { Update(); }
        // Applies a changed setting, account or session. Once it returns, an upload
        // that is no longer wanted is being broken off and no other one starts.
        void Update();
        void Stop();
    private:
        // upload.json
        struct Progress {
            // open, off (the controller turned uploading off) or refused (the
            // server will never take more of this session).
            std::string status;
            // Recorded while uploading was off: audio from before this time, and
            // files that were there but not yet in the index.
            long long from = 0;
            std::vector<std::string> before;
            // Lines of the index that are dealt with, for each kind.
            std::size_t clips = 0, transmissions = 0;
            // Size of the index when everything in it had been, after the session.
            std::uintmax_t finished = 0;
        };
        enum class Result { Nothing, Sent, Failed };

        std::filesystem::path root_;
        std::string apiOrigin_;
        Enabled enabled_;
        SignedIn signedIn_;
        CurrentSession current_;
        Notify notify_;
        Put put_;
        Options options_;

        // Everything below is guarded by mutex_.
        std::mutex mutex_;
        std::condition_variable changed_;
        // Unknown until the first Update.
        std::optional<bool> on_;
        // Uploading was turned off and the worker has not seen it yet.
        bool turnedOff_ = false, stopping_ = false;
        // The worker is not to wait for its next tick.
        bool woken_ = false;
        Account account_;
        std::optional<RecordingSession> session_;
        // A session whose audio may be sent. turnedOnAt is 0 if uploading was on
        // when it started.
        struct Allowed { RecordingSession session; long long turnedOnAt; };
        // Those the worker has not taken yet. It can be busy with a request for
        // longer than a session lasts.
        std::vector<Allowed> allowed_;
        std::vector<std::string> notices_;

        // Breaks off the request in progress. Set with mutex_ held.
        std::atomic_bool cancel_ = true;

        // Worker thread only.
        RetrySchedule waiting_;
        // Sessions are still to be closed since uploading was turned off.
        bool closing_ = false;
        // Sessions that do not have their upload.json yet.
        std::vector<Allowed> beginning_;
        // Sessions this EuroScope recorded.
        std::set<std::string> mine_;
        // The last compressed file, until the server has it.
        std::pair<std::filesystem::path, std::string> compressed_;
        // Sessions the server has said it stores.
        std::set<std::string> stored_;
        // Sizes of indexes that hold nothing new.
        std::map<std::string, std::uintmax_t> seen_;
        std::thread worker_;

        void Run();
        // Returns whether every session is closed.
        bool TurnOff();
        // Gives the sessions of an account their upload.json.
        void BeginAllowed(const std::string& cid);
        // Returns false if no audio of the session is being recorded yet.
        bool Begin(const std::filesystem::path& folder, const Allowed& allowed);
        bool Step(const Account& account, const std::string& current);
        Result Send(const std::filesystem::path& folder, const std::string& id, const Account& account, bool running);
        // Returns whether to go on to the next lines.
        bool Answered(const http::BearerResponse& response, const std::filesystem::path& folder, const std::string& id);
        void Tell(const std::string& message);
        static std::optional<Progress> Load(const std::filesystem::path& folder);
        static void Save(const std::filesystem::path& folder, const Progress& progress);
        // Saves it unless its status was changed in the meantime.
        static void Advance(const std::filesystem::path& folder, const Progress& progress);
    };
}
