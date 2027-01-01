#pragma once
#include <algorithm>
#include <map>
#include <string>
#include <vector>

namespace FlightStrips::recordings {
    // Recordings the server does not accept yet. Each waits on its own, up to a
    // minute, so it holds up neither the other recordings nor their pace.
    class RetrySchedule {
    public:
        // Returns whether the recording was not waiting already.
        bool Wait(const std::string& recordingId, long long nowMs) {
            auto& entry=entries[recordingId];
            const bool first=entry.seconds==0;
            entry.seconds=first ? 1 : std::min(entry.seconds*2,60);
            entry.until=nowMs+entry.seconds*1000LL;
            return first;
        }
        void Done(const std::string& recordingId) {entries.erase(recordingId);}
        std::vector<std::string> Waiting(long long nowMs) const {
            std::vector<std::string> ids;
            for (const auto& [id,entry] : entries) if (nowMs<entry.until) ids.push_back(id);
            return ids;
        }
    private:
        struct Entry {int seconds=0;long long until=0;};
        std::map<std::string,Entry> entries;
    };
}
