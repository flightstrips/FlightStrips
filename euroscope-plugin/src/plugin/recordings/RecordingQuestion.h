#pragma once
#include "CaptureSpool.h"
#include <optional>
#include <set>
#include <string>
#include <vector>

namespace FlightStrips::recordings {
    struct RecordingQuestion {
        enum class Kind {
            Record, // Whether to record the session that is running.
            Save,   // Whether to save sessions that have ended.
        };
        Kind kind=Kind::Record;
        // Save: the sessions of one time online. Record: the unsaved ones before
        // the running session, which an answer to record also saves. Oldest first.
        std::vector<SessionSummary> sessions;
        // Differs between questions, so that an answer to one that was replaced
        // just before the click is not taken for an answer to the new one.
        int number=0;
    };

    // Sessions less than a short break apart are one time online, for example
    // after a change of position. Returns those that the session started at
    // runningSince continues, oldest first, without any that started before from.
    std::vector<SessionSummary> EarlierInTimeOnline(std::vector<SessionSummary> ended, long long runningSince, long long from=0);

    // Decides what to ask the controller, one question at a time.
    class RecordingQuestions {
    public:
        // A session that ended for a moment is not worth a question yet.
        static constexpr long long EndedForMs=15'000;
        // Between one question and the next, so that a click meant for the first
        // does not answer both or the wrong one.
        static constexpr long long PauseMs=3'000;

        struct Running {
            std::string id;
            // Unsaved, and the controller did not answer yet.
            bool undecided=false;
            long long startedAt=0;
        };
        struct Situation {
            // Without a session, questions wait until the controller is offline:
            // not as an observer, on a proxy instance, in SWEATBOX or in playback.
            bool offline=false;
            // Recorded or not. Only live controllers have one.
            std::optional<Running> running;
            // The session of which the server last said that nobody decided.
            std::string confirmed;
            // Ended sessions of the signed-in controller that nobody decided about.
            std::vector<SessionSummary> ended;
            // From a clock that is never set back.
            long long nowMs=0;
        };
        // Call regularly. Returns whether the question changed.
        bool Update(const Situation& situation);
        [[nodiscard]] const std::optional<RecordingQuestion>& Current() const {return question;}
        // Ends the current question. The caller leaves the sessions it was about
        // out of later situations.
        void Answered();
        // Not asked again until EuroScope restarts, except together with a newer
        // session of the same time online.
        void Later();
    private:
        std::optional<RecordingQuestion> question;
        std::set<std::string> postponed;
        std::optional<long long> lastRunning;
        long long now=0, pauseUntil=0;
        int asked=0;

        [[nodiscard]] std::optional<RecordingQuestion> Next(const Situation& situation) const;
    };
}
