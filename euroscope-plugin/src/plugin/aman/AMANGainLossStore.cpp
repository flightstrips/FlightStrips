#include "AMANGainLossStore.h"

#include "Logger.hpp"

#include <algorithm>
#include <cctype>
#include <stdexcept>
#include <unordered_set>

namespace FlightStrips::aman {
    namespace {
        auto RequiredTrimmedString(std::string value, const char* field) -> std::string {
            const auto first = value.find_first_not_of(" \t\r\n");
            if (first == std::string::npos) throw std::invalid_argument(field);
            const auto last = value.find_last_not_of(" \t\r\n");
            if (first != 0 || last + 1 != value.size()) throw std::invalid_argument(field);
            return value;
        }
    }

    void AMANGainLossStore::OnMessages(const std::vector<std::string>& messages) {
        for (const auto& bytes : messages) {
            flightstrips::euroscope::v1::Envelope envelope;
            if (!envelope.ParseFromString(bytes) ||
                envelope.event_case() != flightstrips::euroscope::v1::Envelope::kAmanGainLoss) continue;
            const auto& airport = envelope.aman_gain_loss().airport();
            const auto& membershipId = envelope.context().membership_id();
            if (envelope.has_context() && envelope.context().airport() != airport) continue;
            try {
                auto replacement = Parse(envelope.aman_gain_loss());
                std::lock_guard lock(sessionMutex_);
                // A new admission starts its own revision stream, even on the same socket.
                const auto stream = streams_.find(airport);
                // Reconciliation can update prediction-derived presentation
                // values without advancing the airport sequence revision.
                // Reject only older snapshots; same-revision replacements are
                // still newer projections and must be applied.
                if (stream == streams_.end() || !stream->second.snapshot->hasRevision ||
                    stream->second.membershipId != membershipId ||
                    replacement->revision >= stream->second.snapshot->revision) {
                    Logger::Debug("Accepted AMAN gain/loss replacement revision={} authoritative={} values={}",
                                  replacement->revision, replacement->authoritative, replacement->byCallsign.size());
                    streams_.insert_or_assign(airport, AirportStream{membershipId, std::move(replacement)});
                }
            } catch (const std::exception& exception) {
                Logger::Warning("Rejected AMAN gain/loss replacement: {}", exception.what());
                MarkStale(airport, membershipId);
            } catch (...) {
                Logger::Warning("Rejected AMAN gain/loss replacement: unknown parsing error");
                MarkStale(airport, membershipId);
            }
        }
    }

    auto AMANGainLossStore::Snapshot(const std::string& airport, const std::optional<std::string>& membershipId) const
        -> std::shared_ptr<const GainLossSnapshot> {
        static const auto empty = std::make_shared<const GainLossSnapshot>();
        std::lock_guard lock(sessionMutex_);
        const auto stream = airport.empty() && streams_.size() == 1 ? streams_.begin() : streams_.find(airport);
        if (stream == streams_.end()) return empty;
        const auto& current = stream->second;
        // Retained guidance is grey during reconnect. Live guidance belongs only to its admission.
        if (membershipId && current.snapshot->hasRevision &&
            (membershipId->empty() || current.membershipId != *membershipId)) return empty;
        return current.snapshot;
    }

    void AMANGainLossStore::Online() {
        std::lock_guard lock(sessionMutex_);
        // A reconnect starts a new revision stream. Keep the last complete
        // values visibly stale until the new connection supplies a replacement.
        for (auto& [airport, stream] : streams_) {
            auto retained = std::make_shared<GainLossSnapshot>(*stream.snapshot);
            retained->hasRevision = false;
            for (auto& [callsign, value] : retained->byCallsign) value.dataStatus = "disconnected";
            stream.snapshot = std::move(retained);
        }
    }

    void AMANGainLossStore::SessionChanged(const std::string& identity) {
        std::lock_guard lock(sessionMutex_);
        if (sessionIdentity_ != identity) {
            streams_.clear();
            sessionIdentity_ = identity;
        }
    }

    void AMANGainLossStore::MembershipRemoved(const std::string& airport, const std::string& membershipId) {
        std::lock_guard lock(sessionMutex_);
        const auto stream = streams_.find(airport);
        if (stream == streams_.end()) return;
        // A rejoined airport can leave before replacing its disconnected guidance.
        if (!stream->second.snapshot->hasRevision || stream->second.membershipId == membershipId) {
            streams_.erase(stream);
        }
    }

    auto AMANGainLossStore::FindByCallsign(const std::string& callsign) const -> std::optional<GainLossValue> {
        const auto snapshot = Snapshot();
        const auto value = snapshot->byCallsign.find(NormalizeCallsign(callsign));
        if (value == snapshot->byCallsign.end()) return std::nullopt;
        return value->second;
    }

    auto AMANGainLossStore::CurrentHoldingEat(const std::string& callsign, const std::string& airport,
                                             const std::string& membershipId) const -> std::optional<long long> {
        if (airport.empty() || membershipId.empty()) return std::nullopt;
        const auto snapshot = Snapshot(airport, membershipId);
        if (!snapshot->hasRevision || !snapshot->authoritative) return std::nullopt;
        const auto value = snapshot->byCallsign.find(NormalizeCallsign(callsign));
        if (value == snapshot->byCallsign.end() || value->second.dataStatus != "fresh") return std::nullopt;
        return value->second.holdingEatUnixSeconds;
    }

    auto AMANGainLossStore::NormalizeCallsign(std::string callsign) -> std::string {
        const auto first = callsign.find_first_not_of(" \t\r\n");
        if (first == std::string::npos) return "";
        callsign.erase(0, first);
        callsign.erase(callsign.find_last_not_of(" \t\r\n") + 1);
        std::ranges::transform(callsign, callsign.begin(), [](const unsigned char value) {
            return static_cast<char>(std::toupper(value));
        });
        return callsign;
    }

    auto AMANGainLossStore::Parse(const flightstrips::euroscope::v1::AMANGainLossEvent& message)
        -> std::shared_ptr<const GainLossSnapshot> {
        if (message.version() != 1) {
            throw std::invalid_argument("invalid AMAN gain/loss envelope");
        }

        auto result = std::make_shared<GainLossSnapshot>();
        result->version = message.version();
        result->revision = message.revision();
        result->hasRevision = true;
        result->airport = RequiredTrimmedString(message.airport(), "airport");
        result->generatedAt = RequiredTrimmedString(message.generated_at(), "generated_at");
        result->authoritative = message.authoritative();

        std::unordered_set<std::string> ambiguousCallsigns;
        for (const auto& item : message.values()) {
            GainLossValue value;
            value.flightId = item.flight_id(); // Backend metadata, never the tag lookup key.
            value.callsign = NormalizeCallsign(RequiredTrimmedString(item.callsign(), "callsign"));
            value.dataStatus = RequiredTrimmedString(item.data_status(), "data_status");
            value.insideTMA = item.has_inside_tma() && item.inside_tma();
            if (item.has_holding_eat_unix_seconds()) value.holdingEatUnixSeconds = item.holding_eat_unix_seconds();
            if (value.dataStatus != "fresh" && value.dataStatus != "stale" && value.dataStatus != "disconnected") {
                throw std::invalid_argument("invalid AMAN data status");
            }
            const auto hasPresentation = item.has_gain_loss_seconds();
            if (item.has_approach_release_forecast_unix_seconds()) {
                value.approachReleaseForecastUnixSeconds = item.approach_release_forecast_unix_seconds();
            }
            if (hasPresentation != item.has_reference_point() || hasPresentation != item.has_target_time() ||
                hasPresentation != item.has_predicted_time()) {
                throw std::invalid_argument("partial AMAN presentation value");
            }
            if (hasPresentation) {
                value.seconds = item.gain_loss_seconds();
                if (item.has_landing_gain_loss_seconds()) value.landingSeconds = item.landing_gain_loss_seconds();
                value.referencePoint = RequiredTrimmedString(item.reference_point(), "reference_point");
                value.targetTime = RequiredTrimmedString(item.target_time(), "target_time");
                value.predictedTime = RequiredTrimmedString(item.predicted_time(), "predicted_time");
            }
            // The wire rows do not establish which duplicate is current.
            // Hide only that callsign for this replacement, regardless of row
            // order or available guidance. Later duplicates cannot restore it.
            if (ambiguousCallsigns.contains(value.callsign)) continue;
            if (!result->byCallsign.emplace(value.callsign, value).second) {
                result->byCallsign.erase(value.callsign);
                ambiguousCallsigns.insert(value.callsign);
            }
        }
        return result;
    }

    void AMANGainLossStore::MarkStale(const std::string& airport, const std::string& membershipId) {
        std::lock_guard lock(sessionMutex_);
        const auto stream = streams_.find(airport);
        if (stream == streams_.end() || stream->second.membershipId != membershipId) return;
        auto& current = stream->second.snapshot;
        auto retained = std::make_shared<GainLossSnapshot>(*current);
        for (auto& [callsign, value] : retained->byCallsign) value.dataStatus = "stale";
        current = std::move(retained);
    }

}
