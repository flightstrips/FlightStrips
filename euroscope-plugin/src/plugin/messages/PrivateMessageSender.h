#pragma once

#include <string>
#include <array>
#include <optional>
#include "euroscope/EuroScopePlugIn.h"

namespace FlightStrips::messages {
    struct PendingFrequencySubmission {
        HWND input = nullptr;
        ULONGLONG queuedAt = 0;
    };
    class PrivateMessageSender {
    public:
        static std::string SendFrequencyMessage(EuroScopePlugIn::CPlugIn& plugin, const std::string& callsign, const std::string& message, int frequencyKey, const std::string& primaryFrequency, PendingFrequencySubmission& submission);
        static std::array<INPUT, 2> NumpadMultiplyInputs();
        static std::optional<std::string> PollFrequencySubmission(const PendingFrequencySubmission& submission, ULONGLONG now = GetTickCount64());
        // An empty error means the Enter messages were queued for EuroScope.
        static std::string QueuePrivateMessage(const std::string& callsign, const std::string& message);
    };
}
