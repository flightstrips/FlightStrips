#pragma once
#include <string>

namespace FlightStrips::recordings {
    // The session recording that is running now.
    struct RecordingSession {
        std::string id, owner, controllerCallsign;
        // Epoch milliseconds, and what was added to this PC's clock to get them.
        long long startedAt = 0, clockOffset = 0;
    };
}
