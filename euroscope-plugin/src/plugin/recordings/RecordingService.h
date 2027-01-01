#pragma once
#include "CaptureSpool.h"
#include "RecordingChoice.h"
#include "RecordingQuestion.h"
#include "RecordingSession.h"
#include "RetrySchedule.h"
#include "UnsavedSessions.h"
#include "euroscope/EuroScopePlugIn.h"
#include "plugin/IFlightStripsPlugin.h"
#include "authentication/IAuthenticationService.h"
#include "handlers/TimedEventHandler.h"
#include "handlers/RadarTargetEventHandler.h"
#include "handlers/FlightPlanEventHandler.h"
#include <atomic>
#include <condition_variable>
#include <deque>
#include <functional>
#include <memory>
#include <mutex>
#include <optional>
#include <thread>
#include <unordered_map>
#include <unordered_set>

namespace FlightStrips { class FlightStripsPlugin; }
namespace FlightStrips::recordings {
    // The API's address for the configured websocket address; empty if that is not safe to send a token to.
    std::string ApiOrigin(std::string websocketUrl);
    bool CanRecordController(int connection, const ConnectionState& state, int facility);
    // Connected to the network, in any role. Playback and simulations are not.
    bool IsOnNetwork(int connection);

    class RecordingService final : public handlers::TimedEventHandler,
        public handlers::RadarTargetEventHandler, public handlers::FlightPlanEventHandler {
    public:
        RecordingService(std::weak_ptr<FlightStripsPlugin> plugin,
            std::shared_ptr<authentication::IAuthenticationService> authentication,
            std::string websocketUrl, std::filesystem::path spoolRoot, std::filesystem::path audioRoot, bool enabled);
        ~RecordingService() override;
        void Stop();
        // UI thread only. What the controller is told.
        [[nodiscard]] RecordingState State() const;
        // UI thread only. What to ask the controller now.
        [[nodiscard]] const std::optional<RecordingQuestion>& Question() const {return questions.Current();}
        // Called on the UI thread when the state or the question changed, at
        // once after an answer.
        void OnStateChange(std::function<void()> changed) {onStateChange=std::move(changed);}
        // UI thread only. Uploads the running session and those before it in
        // this time online from their start, and the rest as it is captured. If
        // it answers a question, those it did not mention stay unsaved and are
        // asked about later.
        // Without a session, a new one starts within a second.
        void StartRecording();
        // UI thread only. Answers to the current question.
        void DeclineRecording();
        void DecideEnded(bool save);
        void AskAboutEndedLater();
        // UI thread only. Ends the recording; what it has is kept. Nothing more
        // is captured until StartRecording or the next time online.
        void StopRecording();
        void OnTimer(int counter) override;
        // EuroScope's UI thread only.
        [[nodiscard]] std::optional<RecordingSession> CurrentSession() const;
        void RadarTargetPositionEvent(EuroScopePlugIn::CRadarTarget target, bool isRangeOnly) override;
        void RadarTargetOutOfRangeEvent(EuroScopePlugIn::CRadarTarget target) override;
        void FlightPlanEvent(EuroScopePlugIn::CFlightPlan plan) override;
        void ControllerFlightPlanDataEvent(EuroScopePlugIn::CFlightPlan plan, int dataType) override;
        void FlightPlanDisconnectEvent(EuroScopePlugIn::CFlightPlan plan) override;
    private:
        std::weak_ptr<FlightStripsPlugin> plugin;
        std::shared_ptr<authentication::IAuthenticationService> authentication;
        CaptureSpool spool;
        // Sessions nobody saved yet. Outside the spool, because earlier plugin
        // versions upload everything they find there.
        CaptureSpool unsavedSpool;
        std::filesystem::path audioRoot;
        std::string apiOrigin;
        bool enabled;
        // The session/event buffer belongs exclusively to EuroScope's UI thread.
        std::string recordingId, sessionOwner, controllerCallsign, sessionToken;
        // Whether the running session is unsaved.
        bool held=false;
        // The last session that was unsaved. Kept when it ends, so that an
        // answer about it that arrives just then still counts.
        std::string heldSession;
        RecordingChoice choice;
        RecordingQuestions questions;
        // Set after the controller started recording: earlier sessions of this
        // time online are saved too, but none that started before this, because
        // the question did not mention those. The server can confirm an earlier
        // session only after the answer.
        std::optional<long long> saveFrom;
        // Ended sessions the controller answered about. The server's list of
        // undecided ones can be from before that.
        std::unordered_set<std::string> decidedSessions;
        // Whether there is a session that could be recorded.
        bool available=false;
        RecordingState toldState=RecordingState::Unavailable;
        std::function<void()> onStateChange;
        std::size_t bufferedBytes=0;
        long long startedAt=0, sequence=0, lastFlush=0;
        long long lastSweep=0, lastStamp=0;
        std::unordered_set<std::string> knownTargets;
        // The flight plan last sent per callsign in this recording; a position
        // report repeats it only when it changes.
        std::unordered_map<std::string,nlohmann::json> sentPlans;
        // Server clock minus local clock, learned from HTTP Date headers.
        std::atomic<long long> serverOffset=0;
        nlohmann::json events=nlohmann::json::array();
        std::mutex mutex;
        std::condition_variable changed;
        struct PendingWrite {PendingBatch batch;bool held;};
        std::deque<PendingWrite> pendingWrites;
        // About unsaved sessions. Written before any batch: a full disk can hold
        // those up, and must not hold up an answer.
        struct Decision {std::string owner, recordingId;bool save;};
        std::deque<Decision> decisions;
        // Ended sessions that nobody decided about, by the server's last answer.
        std::vector<SessionSummary> undecidedSessions;
        // A decision is on disk and has to be carried out.
        bool decisionMade=false;
        // The running session if it is unsaved, and the id of the current or
        // last session if it uploads.
        std::optional<SessionSummary> unsavedSession;
        std::string uploadingSession;
        // The running session if it was saved, but could not be moved yet. The
        // server must still hear of it to keep its strip boards.
        std::string unmovedSession;
        // The server's last answer about an unsaved running session.
        std::string answeredSession;
        SessionStatus answer=SessionStatus::Unknown;
        std::string uploadToken, uploadOwner, workerError;
        bool diskReady=false, unsavedReady=false, drainRequested=false, drainDone=false;
        std::atomic_bool stopping=false;
        std::thread diskWorker, uploadWorker;
        void TellState();
        void Changed();
        bool UpdateQuestion(const std::string& owner, bool offline);
        // Uploads the running session from its start, and the rest of it as it
        // is captured.
        void SaveSession();
        void Decide(const std::vector<SessionSummary>& sessions, bool save);
        // Saves the sessions before the running one in this time online. Returns
        // whether there were any.
        bool SaveEarlier();
        // The signed-in controller's, as far as the server answered.
        std::vector<SessionSummary> Undecided(const std::string& owner);
        void Flush(bool end=false, bool interrupted=false);
        void Add(const char* type, const std::string& callsign, nlohmann::json data);
        void PersistLoop();
        void UploadLoop();
        // Upload thread only.
        RetrySchedule waitingUploads;
        // Returns true when the queue should back off and retry. more is set
        // when a full pass succeeded, so there may be more to upload.
        bool UploadPending(const std::string& token, const std::string& owner, const std::string& first,
                           bool& reportedRefusal, bool reportDelay, bool draining, bool& more);
        void SyncUnsaved(UnsavedSessions& sessions, const std::string& token, const std::string& owner, bool force);
        void LearnServerClock(long long serverSeconds, long long sentAt, long long receivedAt);
        long long Stamp();
        void ReportError(const char* message);
        static long long Now();
        static nlohmann::json PlanData(EuroScopePlugIn::CFlightPlan plan);
    };
}
