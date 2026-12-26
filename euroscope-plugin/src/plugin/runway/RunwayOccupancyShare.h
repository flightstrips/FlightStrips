#pragma once

#include <functional>
#include <map>
#include <string>
#include <vector>

#include "handlers/ConnectionEventHandler.h"
#include "handlers/MessageHandler.h"
#include "handlers/TimedEventHandler.h"

namespace FlightStrips::runway {
    // Shares the strips on the runways with other plugins in this EuroScope,
    // through a file mapping named after the process. The README describes its
    // layout; other plugins depend on it. Used on the EuroScope callback thread.
    class RunwayOccupancyShare final : public handlers::MessageHandler,
                                       public handlers::ConnectionEventHandler,
                                       public handlers::TimedEventHandler {
    public:
        explicit RunwayOccupancyShare(std::function<bool()> isConnected);
        ~RunwayOccupancyShare() override;

        RunwayOccupancyShare(const RunwayOccupancyShare&) = delete;
        RunwayOccupancyShare& operator=(const RunwayOccupancyShare&) = delete;

        void OnMessages(const std::vector<std::string>& messages) override;
        void OnTimer(int time) override;
        void Online() override;
        void SessionChanged(const std::string& identity) override;
        void MembershipRemoved(const std::string& airport, const std::string& membershipId) override;

    private:
        struct Airport {
            std::string membershipId;
            std::string lines;
        };

        std::function<bool()> isConnected_;
        std::string sessionIdentity_;
        std::map<std::string, Airport> airports_;
        void* mapping_ = nullptr;
        void* view_ = nullptr;

        void Clear();
        void Write();
    };
}
