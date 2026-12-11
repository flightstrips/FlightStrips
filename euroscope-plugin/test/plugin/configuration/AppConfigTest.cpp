#include <gtest/gtest.h>
#include <gmock/gmock.h>
#include <filesystem>
#include <fstream>
#include "configuration/AppConfig.h"

using FlightStrips::configuration::AppConfig;

// All tests use a nonexistent path so Config opens with an empty INI,
// giving us pure default values without touching the filesystem.

static AppConfig MakeDefault() {
    return AppConfig("__nonexistent_app_config__.ini");
}

static AppConfig MakeConfigured(const std::string& contents) {
    const auto* testInfo = testing::UnitTest::GetInstance()->current_test_info();
    const auto path = std::filesystem::temp_directory_path() /
        ("flightstrips-appconfig-" + std::string(testInfo->name()) + ".ini");
    std::ofstream output(path, std::ios::binary | std::ios::trunc);
    output << contents;
    output.close();
    auto config = AppConfig(path.string());
    std::filesystem::remove(path);
    return config;
}

TEST(AppConfigTest, CoverageEligibilityRequiresExplicitDeploymentDeclaration) {
    auto empty = MakeDefault();
    EXPECT_TRUE(empty.GetEligibleAirports().empty());
    auto configured = MakeConfigured("[coverage]\neligibleAirports = aaaa BBBB AAAA BAD 1234\n");
    EXPECT_THAT(configured.GetEligibleAirports(), testing::ElementsAre("AAAA", "BBBB"));
}

TEST(AppConfigTest, ShippedConfigsDeclareEKCHAndRegionalAirportEligibility) {
    const auto source = std::filesystem::path(__FILE__).parent_path().parent_path().parent_path().parent_path() / "src";
    for (const auto* filename : {"config.ini", "config_dev.ini"}) {
        SCOPED_TRACE(filename);
        const auto path = source / filename;
        ASSERT_TRUE(std::filesystem::is_regular_file(path));
        auto config = AppConfig(path.string());
        EXPECT_THAT(config.GetEligibleAirports(), testing::ElementsAre("EKCH", "EKBI", "EKYT"));
        const auto& prefixes = config.GetCallsignAirportMap();
        EXPECT_THAT(prefixes.at("EKCH"), testing::ElementsAre("EKCH", "EKDK"));
        EXPECT_THAT(prefixes.at("EKBI"), testing::ElementsAre("EKBI"));
        EXPECT_THAT(prefixes.at("EKYT"), testing::ElementsAre("EKYT"));
        const auto& points = config.GetAirportFallbackPoints();
        ASSERT_EQ(points.size(), 3u);
        for (const auto& point : points) {
            if (point.airport == "EKBI") {
                EXPECT_DOUBLE_EQ(point.latitude, 55.74032194);
                EXPECT_DOUBLE_EQ(point.longitude, 9.15177778);
            } else if (point.airport == "EKYT") {
                EXPECT_DOUBLE_EQ(point.latitude, 57.09278889);
                EXPECT_DOUBLE_EQ(point.longitude, 9.84916389);
            } else {
                EXPECT_EQ(point.airport, "EKCH");
                EXPECT_DOUBLE_EQ(point.latitude, 55.6181);
                EXPECT_DOUBLE_EQ(point.longitude, 12.6560);
            }
        }
    }
}

// ---------------------------------------------------------------------------
// Default values
// ---------------------------------------------------------------------------

TEST(AppConfigTest, GetAuthority_Default_ReturnsError) {
    auto cfg = MakeDefault();
    EXPECT_EQ(cfg.GetAuthority(), "error");
}

TEST(AppConfigTest, GetAudience_Default_ReturnsError) {
    auto cfg = MakeDefault();
    EXPECT_EQ(cfg.GetAudience(), "error");
}

TEST(AppConfigTest, GetClientId_Default_ReturnsError) {
    auto cfg = MakeDefault();
    EXPECT_EQ(cfg.GetClientId(), "error");
}

TEST(AppConfigTest, GetScopes_Default_ReturnsOpenidProfile) {
    auto cfg = MakeDefault();
    EXPECT_EQ(cfg.GetScopes(), "openid profile offline_access");
}

TEST(AppConfigTest, GetRedirectPorts_Default_ReturnsConfiguredFallbacks) {
    auto cfg = MakeDefault();
    EXPECT_EQ(cfg.GetRedirectPorts(), (std::vector<int>{27015, 32015, 37015, 42015, 47015}));
}

TEST(AppConfigTest, GetRedirectPorts_Configured_ReturnsPortsInOrder) {
    auto cfg = MakeConfigured(R"ini(
[authentication]
redirectPorts = 28000 28001 28002
)ini");
    EXPECT_EQ(cfg.GetRedirectPorts(), (std::vector<int>{28000, 28001, 28002}));
}

TEST(AppConfigTest, GetRedirectPorts_LegacyRedirectPort_IsTriedBeforeFallbacks) {
    auto cfg = MakeConfigured(R"ini(
[authentication]
redirectPort = 28000
)ini");
    EXPECT_EQ(cfg.GetRedirectPorts(), (std::vector<int>{28000, 32015, 37015, 42015, 47015}));
}

TEST(AppConfigTest, GetBaseUrl_Default_ReturnsError) {
    auto cfg = MakeDefault();
    EXPECT_EQ(cfg.GetBaseUrl(), "error");
}

TEST(AppConfigTest, GetApiEnabled_Default_ReturnsFalse) {
    auto cfg = MakeDefault();
    EXPECT_FALSE(cfg.GetApiEnabled());
}

TEST(AppConfigTest, GetLogLevel_Default_ReturnsInfo) {
    auto cfg = MakeDefault();
    EXPECT_EQ(cfg.GetLogLevel(), "INFO");
}

TEST(AppConfigTest, GetPositionUpdateIntervalSeconds_Default_Returns10) {
    auto cfg = MakeDefault();
    EXPECT_EQ(cfg.GetPositionUpdateIntervalSeconds(), 10);
}

TEST(AppConfigTest, GetStandsFile_Default_ReturnsGRpluginStands) {
    auto cfg = MakeDefault();
    EXPECT_EQ(cfg.GetStandsFile(), "GRpluginStands.txt");
}

TEST(AppConfigTest, GetAirlinesFile_Default_ReturnsIcaoAirlinesPath) {
    auto cfg = MakeDefault();
    EXPECT_EQ(cfg.GetAirlinesFile(), "../../ICAO/ICAO_Airlines.txt");
}

TEST(AppConfigTest, GetDisconnectOnOutOfRange_Default_ReturnsFalse) {
    auto cfg = MakeDefault();
    EXPECT_FALSE(cfg.GetDisconnectOnOutOfRange());
}

// ---------------------------------------------------------------------------
// GetCallsignAirportMap — when empty, falls back to EKCH
// ---------------------------------------------------------------------------

TEST(AppConfigTest, GetCallsignAirportMap_Default_ContainsEkch) {
    auto cfg = MakeDefault();
    auto& map = cfg.GetCallsignAirportMap();
    EXPECT_FALSE(map.empty());
    EXPECT_NE(map.find("EKCH"), map.end());
}

TEST(AppConfigTest, GetCallsignAirportMap_SecondCall_ReturnsSameReference) {
    // GetCallsignAirportMap caches its result; two calls must return the
    // same memory address (same object).
    auto cfg = MakeDefault();
    auto& first  = cfg.GetCallsignAirportMap();
    auto& second = cfg.GetCallsignAirportMap();
    EXPECT_EQ(&first, &second);
}

TEST(AppConfigTest, GetCallsignAirportMap_EkchEntry_HasAtLeastOnePrefix) {
    auto cfg = MakeDefault();
    auto& map = cfg.GetCallsignAirportMap();
    const auto it = map.find("EKCH");
    ASSERT_NE(it, map.end());
    EXPECT_FALSE(it->second.empty());
}

TEST(AppConfigTest, GetAirportFallbackPoints_ParsesConfiguredAirportCoordinates) {
    auto cfg = MakeConfigured(R"ini(
[airports.ekch]
callsignPrefixes = ekch ekdk
latitude = 55.6181
longitude = 12.6560
[airports.essa]
callsignPrefixes = essa
)ini");

    auto& points = cfg.GetAirportFallbackPoints();
    ASSERT_EQ(points.size(), 1u);
    EXPECT_EQ(points[0].airport, "EKCH");
    EXPECT_DOUBLE_EQ(points[0].latitude, 55.6181);
    EXPECT_DOUBLE_EQ(points[0].longitude, 12.6560);
}

TEST(AppConfigTest, ReadsAMANGainLossCallsignsByAirport) {
    auto cfg = MakeConfigured(R"ini(
[Airports.ekch]
amanGainLossCallsigns = esms_app   ekdk_*
[airports.essa]
amanGainLossCallsigns = essa_app
[airports.efhk]
callsignPrefixes = efhk
[other]
amanGainLossCallsigns = *
)ini");

    const auto rules = cfg.GetAMANGainLossCallsigns();
    ASSERT_EQ(rules.size(), 2u);
    EXPECT_THAT(rules.at("EKCH"), testing::ElementsAre("ESMS_APP", "EKDK_*"));
    EXPECT_THAT(rules.at("ESSA"), testing::ElementsAre("ESSA_APP"));
}

// ---------------------------------------------------------------------------
// GetDeIceConfig — empty INI yields empty DeIceConfig
// ---------------------------------------------------------------------------

TEST(AppConfigTest, GetDeIceConfig_Default_OrderIsEmpty) {
    auto cfg = MakeDefault();
    const auto& deice = cfg.GetDeIceConfig();
    EXPECT_TRUE(deice.order.empty());
}

TEST(AppConfigTest, GetDeIceConfig_Default_AcTypesIsEmpty) {
    auto cfg = MakeDefault();
    const auto& deice = cfg.GetDeIceConfig();
    EXPECT_TRUE(deice.ac_types.empty());
}

TEST(AppConfigTest, GetDeIceConfig_Default_AirlinesIsEmpty) {
    auto cfg = MakeDefault();
    const auto& deice = cfg.GetDeIceConfig();
    EXPECT_TRUE(deice.airlines.empty());
}

TEST(AppConfigTest, GetDeIceConfig_Default_StandsIsEmpty) {
    auto cfg = MakeDefault();
    const auto& deice = cfg.GetDeIceConfig();
    EXPECT_TRUE(deice.stands.empty());
}

TEST(AppConfigTest, GetDeIceConfig_Default_FallbackIsEmpty) {
    auto cfg = MakeDefault();
    const auto& deice = cfg.GetDeIceConfig();
    EXPECT_TRUE(deice.fallback.empty());
}

TEST(AppConfigTest, GetDeIceConfig_SecondCall_ReturnsSameReference) {
    // GetDeIceConfig also caches; second call must be same object.
    auto cfg = MakeDefault();
    const auto& first  = cfg.GetDeIceConfig();
    const auto& second = cfg.GetDeIceConfig();
    EXPECT_EQ(&first, &second);
}

TEST(AppConfigTest, FrequencyMessageKeyAlwaysUsesNumpadMultiply) {
    EXPECT_EQ(MakeDefault().GetFrequencyMessageKey(), 0x6A);
    EXPECT_EQ(MakeConfigured("[text_pilot]\nfrequency_key=42\n").GetFrequencyMessageKey(), 0x6A);
    EXPECT_EQ(MakeConfigured("[text_pilot]\nfrequency_key=56\n").GetFrequencyMessageKey(), 0x6A);
}
