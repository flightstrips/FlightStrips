#include "AirportResolution.h"

#include <algorithm>
#include <cmath>
#include <cctype>
#include <limits>
#include <string_view>

namespace FlightStrips {
    namespace {
        auto ToUpperCopy(std::string value) -> std::string {
            for (char& c : value) {
                c = static_cast<char>(std::toupper(static_cast<unsigned char>(c)));
            }
            return value;
        }

        bool MatchesCallsignPrefix(std::string_view normalizedCallsign, const std::vector<std::string>& prefixes) {
            return std::ranges::any_of(prefixes, [&](const auto& prefix) {
                return normalizedCallsign.starts_with(ToUpperCopy(prefix));
            });
        }

        bool MatchesCallsignPattern(std::string_view callsign, std::string_view pattern) {
            const auto wildcard = pattern.find('*');
            if (wildcard == std::string_view::npos) return callsign == pattern;

            const auto prefix = pattern.substr(0, wildcard);
            const auto suffix = pattern.substr(wildcard + 1);
            return callsign.size() >= prefix.size() + suffix.size() &&
                callsign.starts_with(prefix) && callsign.ends_with(suffix);
        }

        auto MakePosition(const double latitude, const double longitude) -> EuroScopePlugIn::CPosition {
            EuroScopePlugIn::CPosition position;
            position.m_Latitude = latitude;
            position.m_Longitude = longitude;
            return position;
        }
    }

    std::string ResolveAirportFromCallsign(const std::string& callsign, const CallsignAirportMap& airportMap) {
        const auto normalizedCallsign = ToUpperCopy(callsign);
        for (const auto& [airport, prefixes] : airportMap) {
            if (MatchesCallsignPrefix(normalizedCallsign, prefixes)) return airport;
        }

        return {};
    }

    bool MatchesAirportCallsignPatterns(std::string_view normalizedCallsign, const std::string& airport,
                                       const CallsignAirportMap& airportPatterns) {
        const auto rules = airportPatterns.find(airport);
        if (normalizedCallsign.empty() || rules == airportPatterns.end()) return false;

        return std::ranges::any_of(rules->second, [&](const auto& pattern) {
            return MatchesCallsignPattern(normalizedCallsign, pattern);
        });
    }

    std::string ResolveCallsignAirportAssociation(
        const std::string& callsign, const CallsignAirportMap& airportMap, const CallsignAirportMap& masterExcludedAirports,
        const CallsignAirportMap& amanGainLossCallsigns, const std::function<bool(const std::string&)>& confirmsExclusion) {
        if (auto airport = ResolveAirportFromCallsign(callsign, airportMap); !airport.empty()) return airport;

        const auto normalizedCallsign = ToUpperCopy(callsign);
        for (const auto& [airport, prefixes] : masterExcludedAirports) {
            if (MatchesAirportCallsignPatterns(normalizedCallsign, airport, amanGainLossCallsigns) &&
                MatchesCallsignPrefix(normalizedCallsign, prefixes) && confirmsExclusion(airport)) {
                return airport;
            }
        }
        return {};
    }

    bool CallsignRequiresMasterExclusion(const std::string& callsign, const std::string& airport,
                                         const CallsignAirportMap& masterExcludedAirports) {
        const auto rules = masterExcludedAirports.find(airport);
        return rules != masterExcludedAirports.end() && MatchesCallsignPrefix(ToUpperCopy(callsign), rules->second);
    }

    std::optional<std::string> ResolveAirportFromPosition(const EuroScopePlugIn::CPosition& controllerPosition,
                                                          const std::vector<configuration::AirportFallbackPoint>& airports) {
        if (airports.empty()) {
            return std::nullopt;
        }

        auto bestDistance = std::numeric_limits<double>::infinity();
        std::optional<std::string> bestAirport;
        for (const auto& airport : airports) {
            const auto airportPosition = MakePosition(airport.latitude, airport.longitude);
            const auto distance = controllerPosition.DistanceTo(airportPosition);
            if (distance <= AIRPORT_FALLBACK_RADIUS_NM && distance < bestDistance) {
                bestDistance = distance;
                bestAirport = airport.airport;
            }
        }

        return bestAirport;
    }

    bool HasSameAirportFallbackProbe(const std::optional<AirportFallbackProbe>& previous,
                                     const std::string& callsign,
                                     const EuroScopePlugIn::CPosition& controllerPosition) {
        if (!previous.has_value()) {
            return false;
        }

        return previous->callsign == callsign
            && std::abs(previous->latitude - controllerPosition.m_Latitude) <= AIRPORT_FALLBACK_POSITION_EPSILON
            && std::abs(previous->longitude - controllerPosition.m_Longitude) <= AIRPORT_FALLBACK_POSITION_EPSILON;
    }
}
