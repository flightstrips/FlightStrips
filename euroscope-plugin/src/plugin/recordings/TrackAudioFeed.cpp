#include "TrackAudioFeed.h"
#include <nlohmann/json.hpp>

namespace FlightStrips::recordings {
    namespace {
        using Json = nlohmann::json;
        constexpr std::size_t kMaxMessageBytes = 1U << 20, kMaxReceiving = 256, kMaxCallsign = 32;

        long long Frequency(const Json& value, const char* key) {
            const auto found = value.find(key);
            return found != value.end() && found->is_number_integer() && *found > 0 ? found->get<long long>() : 0;
        }
        bool Flag(const Json& value, const char* key) {
            const auto found = value.find(key);
            return found != value.end() && found->is_boolean() && found->get<bool>();
        }
    }
    void TrackAudioFeed::End(const Key& key, const Micros begin, const Micros now, const char* reason) {
        ended_.push_back({.received = true, .callsign = key.first, .frequencies = {key.second},
                          .begin = begin, .end = now, .endReason = reason});
    }
    void TrackAudioFeed::EndAll(const Micros now, const char* reason) {
        for (const auto& [key, begin] : receiving_) End(key, begin, now, reason);
        receiving_.clear();
    }
    void TrackAudioFeed::Reset(const Micros now, const char* reason) {
        EndAll(now, reason);
        transmitting_.clear();
    }
    std::vector<long long> TrackAudioFeed::TransmitFrequencies() const {
        std::vector<long long> result;
        for (const auto& [frequency, transmit] : transmitting_) if (transmit) result.push_back(frequency);
        return result;
    }
    TrackAudioFeed::Event TrackAudioFeed::Receive(const std::string& raw, const Micros now) {
        if (raw.size() > kMaxMessageBytes) return Event::Unreadable;
        const auto message = Json::parse(raw, nullptr, false);
        if (!message.is_object() || !message.contains("type") || !message["type"].is_string()) return Event::Unreadable;
        const auto type = message["type"].get<std::string>();
        if (type == "kTxBegin") return Event::Press;
        if (type == "kTxEnd") return Event::Release;
        const auto found = message.find("value");
        if (found == message.end() || !found->is_object()) return Event::None;
        const auto& value = *found;

        if (type == "kVoiceConnectedState") {
            if (Flag(value, "connected")) return Event::VoiceConnected;
            EndAll(now, "voice-disconnected");
            return Event::VoiceDisconnected;
        }
        if (type == "kRxBegin" || type == "kRxEnd") {
            const auto callsign = value.find("callsign");
            const auto frequency = Frequency(value, "pFrequencyHz");
            if (callsign == value.end() || !callsign->is_string() || frequency == 0) return Event::None;
            const Key key{callsign->get<std::string>().substr(0, kMaxCallsign), frequency};
            if (type == "kRxBegin") {
                if (receiving_.size() < kMaxReceiving) receiving_.try_emplace(key, now);
            } else if (const auto open = receiving_.find(key); open != receiving_.end()) {
                End(key, open->second, now, "released");
                receiving_.erase(open);
            }
        } else if (type == "kStationStates") {
            const auto stations = value.find("stations");
            if (stations == value.end() || !stations->is_array()) return Event::None;
            transmitting_.clear();
            for (const auto& entry : *stations) {
                // Each entry is a complete kStationStateUpdate message.
                const auto state = entry.is_object() ? entry.find("value") : entry.end();
                if (!entry.is_object() || state == entry.end() || !state->is_object()) continue;
                if (const auto frequency = Frequency(*state, "frequency")) transmitting_[frequency] = Flag(*state, "tx");
            }
        } else if (type == "kStationStateUpdate") {
            if (const auto frequency = Frequency(value, "frequency")) transmitting_[frequency] = Flag(value, "tx");
        } else if (type == "kFrequencyRemoved") {
            transmitting_.erase(Frequency(value, "frequency"));
        }
        return Event::None;
    }
}
