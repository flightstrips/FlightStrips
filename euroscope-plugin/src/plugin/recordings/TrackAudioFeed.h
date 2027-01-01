#pragma once
#include "RadioTransmission.h"
#include <map>
#include <utility>

namespace FlightStrips::recordings {
    // Reads the messages TrackAudio sends on its local WebSocket, and lists who
    // was received when. Verified against TrackAudio 1.4.0.
    class TrackAudioFeed {
    public:
        // The only messages ever sent to TrackAudio. Neither changes anything in it.
        static constexpr const char* kRequests[] = {
            R"({"type":"kGetStationStates"})",
            R"({"type":"kGetVoiceConnectedState"})",
        };
        enum class Event { None, Press, Release, VoiceConnected, VoiceDisconnected, Unreadable };

        Event Receive(const std::string& raw, Micros now);
        // Ends every ongoing reception and forgets the stations.
        void Reset(Micros now, const char* reason);
        [[nodiscard]] std::vector<long long> TransmitFrequencies() const;
        // Receptions that have ended since the last call.
        std::vector<RadioTransmission> Take() { return std::exchange(ended_, {}); }
    private:
        using Key = std::pair<std::string, long long>;
        std::map<long long, bool> transmitting_;
        std::map<Key, Micros> receiving_;
        std::vector<RadioTransmission> ended_;
        void End(const Key& key, Micros begin, Micros now, const char* reason);
        void EndAll(Micros now, const char* reason);
    };
}
