#include "RunwayOccupancyShare.h"

#include "Logger.hpp"
#include "websocket/generated/proto/euroscope.pb.h"

#include <windows.h>

#include <algorithm>
#include <atomic>
#include <cctype>
#include <cstdint>
#include <cstring>
#include <utility>

namespace FlightStrips::runway {
    namespace {
        constexpr std::uint32_t LAYOUT_VERSION = 1;

        struct SharedBlock {
            std::uint32_t version;
            std::uint32_t sequence; // Odd while the text is being written.
            std::uint32_t length;
            char text[8180];
        };
        static_assert(sizeof(SharedBlock) == 8192);

        // Lines are split at spaces, so a value with one would be misread.
        bool IsWord(const std::string& value) {
            return !value.empty() && std::ranges::all_of(value, [](const unsigned char c) { return std::isgraph(c); });
        }
    }

    RunwayOccupancyShare::RunwayOccupancyShare(std::function<bool()> isConnected)
        : isConnected_(std::move(isConnected)) {
        const auto name = L"Local\\FlightStrips.RunwayOccupancy." + std::to_wstring(GetCurrentProcessId());
        mapping_ = CreateFileMappingW(INVALID_HANDLE_VALUE, nullptr, PAGE_READWRITE, 0, sizeof(SharedBlock), name.c_str());
        if (mapping_) view_ = MapViewOfFile(mapping_, FILE_MAP_ALL_ACCESS, 0, 0, sizeof(SharedBlock));
        if (!view_) {
            Logger::Warning("Runway occupancy is not shared with other plugins: error {}", GetLastError());
            return;
        }
        Write();
    }

    RunwayOccupancyShare::~RunwayOccupancyShare() {
        // A reader may still have the mapping open.
        airports_.clear();
        Write();
        if (view_) UnmapViewOfFile(view_);
        if (mapping_) CloseHandle(mapping_);
    }

    void RunwayOccupancyShare::OnMessages(const std::vector<std::string>& messages) {
        for (const auto& bytes : messages) {
            flightstrips::euroscope::v1::Envelope envelope;
            if (!envelope.ParseFromString(bytes) || !envelope.has_runway_occupancy()) continue;
            const auto& event = envelope.runway_occupancy();
            if (!IsWord(event.airport())) continue;
            if (envelope.has_context() && envelope.context().airport() != event.airport()) continue;

            std::string lines = event.airport() + "\n";
            for (const auto& occupant : event.occupants()) {
                if (!IsWord(occupant.callsign())) continue;
                const auto runway = IsWord(occupant.runway()) ? occupant.runway() : std::string("-");
                lines += event.airport() + " " + runway + " " + occupant.callsign() + "\n";
            }
            airports_.insert_or_assign(event.airport(), Airport{envelope.context().membership_id(), std::move(lines)});
            Write();
        }
    }

    void RunwayOccupancyShare::OnTimer(int) {
        if (!airports_.empty() && !isConnected_()) Clear();
    }

    void RunwayOccupancyShare::Online() {
        Clear();
    }

    void RunwayOccupancyShare::SessionChanged(const std::string& identity) {
        if (sessionIdentity_ == identity) return;
        sessionIdentity_ = identity;
        Clear();
    }

    void RunwayOccupancyShare::MembershipRemoved(const std::string& airport, const std::string& membershipId) {
        const auto found = airports_.find(airport);
        if (found == airports_.end() || found->second.membershipId != membershipId) return;
        airports_.erase(found);
        Write();
    }

    void RunwayOccupancyShare::Clear() {
        if (airports_.empty()) return;
        airports_.clear();
        Write();
    }

    void RunwayOccupancyShare::Write() {
        if (!view_) return;
        auto* block = static_cast<SharedBlock*>(view_);

        std::string text;
        for (const auto& [name, airport] : airports_) {
            // Part of an airport would look like fewer strips than there are.
            if (text.size() + airport.lines.size() > sizeof(block->text)) {
                Logger::Warning("Runway occupancy of {} does not fit and is not shared", name);
                continue;
            }
            text += airport.lines;
        }

        auto* sequence = reinterpret_cast<volatile LONG*>(&block->sequence);
        InterlockedIncrement(sequence);
        block->version = LAYOUT_VERSION;
        block->length = static_cast<std::uint32_t>(text.size());
        std::memcpy(block->text, text.data(), text.size());
        InterlockedIncrement(sequence);
    }
}
