#pragma once
#include "CaptureSpool.h"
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

    // The controller whose running session was discarded: nothing more is
    // captured until they disconnect, change callsign or someone else signs in.
    // Being signed out for a while is none of these.
    struct DiscardedSession {
        std::string owner, callsign;
        bool Blocks(bool connected, const std::string& currentOwner, const std::string& currentCallsign) {
            if (!connected || currentCallsign!=callsign || (!currentOwner.empty() && currentOwner!=owner)) owner.clear();
            return !owner.empty();
        }
    };

    // Writes a batch of a session that uploads, moving the session out of the
    // unsaved folder first if it is still there. If it cannot be moved now, the
    // batch joins it there, so it is on disk, and this returns false. The next
    // batch, or Sync once the session has ended, tries the move again.
    bool PersistSaved(const CaptureSpool& unsaved, const CaptureSpool& uploads, const PendingBatch& batch);

    // Keeps the server informed of the sessions whose radar waits on this
    // computer, and carries out what the controller decided about them. No
    // EuroScope or HTTP dependencies. Used by one thread.
    class UnsavedSessions {
    public:
        // Both return the answer's JSON body, or nothing if the request failed.
        struct Server {
            std::function<std::optional<nlohmann::json>(const std::string& recordingId, const nlohmann::json& session)> put;
            std::function<std::optional<nlohmann::json>()> list;
        };
        // The server takes strip boards only of sessions reported within its
        // last two minutes.
        static constexpr long long IntervalMs=30'000;

        UnsavedSessions(const CaptureSpool& unsaved, const CaptureSpool& uploads) : unsaved(unsaved),uploads(uploads) {}

        // Returns the status of the running session, which is left out if it is
        // not owner's; its files are in use, so the caller acts on it. Ended sessions are moved to the upload queue
        // or deleted here. Does nothing until IntervalMs passed since the last
        // call that did, unless the owner or the running session changed or
        // now is forced.
        SessionStatus Sync(const std::string& owner, const std::optional<SessionSummary>& running,
                           long long nowMs, bool force, const Server& server);
    private:
        const CaptureSpool& unsaved;
        const CaptureSpool& uploads;
        std::optional<long long> lastSync;
        std::string lastOwner, lastRunning;
        // Ended sessions never change, so each is read from disk once.
        std::map<std::string,SessionSummary> ended;

        static SessionStatus Report(const SessionSummary& session, const Server& server);
    };
}
