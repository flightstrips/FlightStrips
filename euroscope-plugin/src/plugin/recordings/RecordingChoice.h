#pragma once
#include <optional>
#include <string>

namespace FlightStrips::recordings {
    // Whether sessions are recorded now. Unavailable means there is nothing to
    // record, for example as an observer, in SWEATBOX or on a proxy instance.
    enum class RecordingState {Unavailable, Off, Recording};

    // What the controller chose for the time they are online. A new recording
    // starts after a reconnect or a change of position, but it is the same time
    // online, so the choice stays.
    class RecordingChoice {
    public:
        // Disconnected for longer, or someone else signed in: a new time online.
        static constexpr long long ShortBreakMs=10*60*1000;

        // Call regularly. Online means connected to the network, also while
        // signed out of the plugin; owner is empty then. nowMs must come from a
        // clock that is never set back.
        void Update(bool online, const std::string& owner, long long nowMs) {
            if (!online) return;
            if (lastOnline && nowMs-*lastOnline>ShortBreakMs) stopped=false;
            lastOnline=nowMs;
            if (owner.empty()) return;
            if (owner!=lastOwner) stopped=false;
            lastOwner=owner;
        }
        void Start() {stopped=false;}
        // Nothing more is captured until Start or the next time online.
        void Stop() {stopped=true;}
        // A session was discarded elsewhere, for example in the browser. The news
        // can be late: it must not stop the next session or another controller's.
        void Discarded(bool running, const std::string& sessionOwner) {
            if (running && sessionOwner==lastOwner) stopped=true;
        }
        [[nodiscard]] bool Stopped() const {return stopped;}
    private:
        bool stopped=false;
        std::string lastOwner;
        std::optional<long long> lastOnline;
    };
}
