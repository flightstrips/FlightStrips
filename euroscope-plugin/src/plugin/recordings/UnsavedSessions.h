#pragma once
#include "CaptureSpool.h"
#include <atomic>
#include <functional>
#include <map>
#include <optional>
#include <string>

namespace FlightStrips::recordings {
    // What the server says to do with a session this computer has not uploaded.
    enum class SessionStatus {
        Unknown,   // No usable answer: keep the session and ask again.
        Keep,      // Nobody saved it yet.
        Save,      // The controller saved it, here or elsewhere.
        Discarded, // Discarded, expired, or recording is turned off.
    };

    // Writes a batch of a session that uploads, moving the session out of the
    // unsaved folder first if it is still there. If it cannot be moved now, the
    // batch joins it there, so it is on disk, and this returns false. The next
    // batch, or Sync once the session has ended, tries the move again.
    bool PersistSaved(const CaptureSpool& unsaved, const CaptureSpool& uploads, const PendingBatch& batch);

    // What the server's answer to a discard means. Not every 404 is the API's:
    // a proxy or an older server does not know the address, and the session is
    // still there.
    SessionStatus DiscardAnswer(int httpStatus, const std::string& body);

    // Keeps the server informed of the sessions whose radar waits on this
    // computer, and carries out what the controller decided about them. No
    // EuroScope or HTTP dependencies. Used by one thread.
    class UnsavedSessions {
    public:
        // Both return the answer's JSON body, or nothing if the request failed.
        struct Server {
            std::function<std::optional<nlohmann::json>(const std::string& recordingId, const nlohmann::json& session)> put;
            std::function<std::optional<nlohmann::json>()> list;
            // Discarded once the server has nothing left of the session, also if
            // it never knew it; Save if it is a recording already.
            std::function<SessionStatus(const std::string& recordingId)> discard;
        };
        // The server takes strip boards only of sessions reported within its
        // last two minutes.
        static constexpr long long IntervalMs=30'000;

        // removeAudio deletes what else this computer has of a session that the
        // controller discarded here.
        UnsavedSessions(const CaptureSpool& unsaved, const CaptureSpool& uploads,
                        std::function<void(const std::string& owner, const std::string& recordingId)> removeAudio={},
                        const std::atomic_bool* stop=nullptr)
            : unsaved(unsaved),uploads(uploads),removeAudio(std::move(removeAudio)),stop(stop) {}

        // Returns the status of the running session, which is left out if it is
        // not owner's; its files are in use, so the caller acts on it. Ended sessions are moved to the upload queue
        // or deleted here. Does nothing until IntervalMs passed since the last
        // call that did, unless the owner or the running session changed or
        // now is forced.
        SessionStatus Sync(const std::string& owner, const std::optional<SessionSummary>& running,
                           long long nowMs, bool force, const Server& server);
        // The ended sessions that nobody decided about, by the server's last answer.
        [[nodiscard]] std::vector<SessionSummary> Undecided() const;
    private:
        const CaptureSpool& unsaved;
        const CaptureSpool& uploads;
        std::optional<long long> lastSync;
        std::string lastOwner, lastRunning;
        // Ended sessions never change, so each is read from disk once.
        struct EndedSession {SessionSummary session;bool undecided=false;};
        std::map<std::string,EndedSession> ended;
        std::function<void(const std::string&, const std::string&)> removeAudio;
        const std::atomic_bool* stop;

        static SessionStatus Report(const SessionSummary& session, const Server& server);
    };
}
