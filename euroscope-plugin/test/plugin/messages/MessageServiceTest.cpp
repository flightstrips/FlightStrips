#include <gtest/gtest.h>
#include <gmock/gmock.h>
#include "messages/MessageService.h"
#include "websocket/Events.h"

// MessageService constructor requires shared_ptr<FlightStripsPlugin> and
// several other heavyweight services that depend on Win32/EuroScope
// infrastructure unavailable in unit tests.
//
// We therefore only compile-test the public interface (header inclusion,
// type availability) and document what would be covered with proper seams.
//
// If MessageService were refactored to accept lightweight interfaces, the
// following behaviours should be tested per message type:
//
//  - "assigned_squawk"      → GetFlightPlan; SetSquawk
//  - "ground_state"         → SetGroundState
//  - "stand"                → SetStand
//  - "sid"                  → SetSid via RouteService
//  - "aircraft_runway"      → SetRunway via RouteService
//  - "session_info"         → stores session info
//  - ... (all HandleXxxEvent helpers)

TEST(MessageServiceTest, HeaderCompiles) {
    using FlightStrips::messages::MessageService;
    SUCCEED();
}

TEST(PendingHandoffTest, RetryWindowEndsAtTenSeconds) {
    using FlightStrips::messages::PendingHandoff;
    using namespace std::chrono_literals;
    const PendingHandoff::Clock::time_point start{};
    PendingHandoff handoff{"EKCH_DEP", {}, start + 10s};

    EXPECT_FALSE(handoff.ShouldStop(start + 9999ms, false, std::nullopt));
    EXPECT_TRUE(handoff.ShouldStop(start + 10s, false, std::nullopt));

    handoff.initiated = true;
    EXPECT_FALSE(handoff.ShouldStop(start + 10s, false, std::nullopt));
}

TEST(PendingHandoffTest, ObservedTransferClearingEndsTheAttempt) {
    using FlightStrips::messages::PendingHandoff;
    const PendingHandoff::Clock::time_point now{};
    PendingHandoff handoff{"EKCH_DEP", {}, now};
    handoff.initiated = true;

    EXPECT_FALSE(handoff.ShouldStop(now, false, std::nullopt));
    handoff.sawTransfer = true;
    EXPECT_FALSE(handoff.ShouldStop(now, true, std::nullopt));
    EXPECT_TRUE(handoff.ShouldStop(now, false, std::nullopt));
}

TEST(PendingHandoffTest, AltitudeCutoffAppliesToAutomaticCommands) {
    using FlightStrips::messages::PendingHandoff;
    using namespace std::chrono_literals;
    const PendingHandoff::Clock::time_point now{};
    PendingHandoff handoff{"EKCH_DEP", {}, now + 10s};
    handoff.authority.automatic = true;

    EXPECT_FALSE(handoff.ShouldStop(now, false, 4999));
    EXPECT_TRUE(handoff.ShouldStop(now, false, 5000));
    handoff.initiated = true;
    EXPECT_TRUE(handoff.ShouldStop(now, true, 5000));

    handoff.authority.automatic = false;
    handoff.initiated = false;
    EXPECT_FALSE(handoff.ShouldStop(now, false, 6500));
}

TEST(MessageServiceEventsTest, CdmTobtUpdateEventSerializesExpectedShape) {
    const nlohmann::json json = CdmTobtUpdateEvent{"EIN123", "1030"};
    EXPECT_EQ(json.at("type").get<std::string>(), EVENT_CDM_TOBT_UPDATE_NAME);
    EXPECT_EQ(json.at("callsign").get<std::string>(), "EIN123");
    EXPECT_EQ(json.at("tobt").get<std::string>(), "1030");
}

TEST(MessageServiceEventsTest, EobtEventSerializesExpectedShape) {
    const nlohmann::json json = EobtEvent{"EIN123", "1030"};
    EXPECT_EQ(json.at("type").get<std::string>(), EVENT_EOBT_NAME);
    EXPECT_EQ(json.at("callsign").get<std::string>(), "EIN123");
    EXPECT_EQ(json.at("eobt").get<std::string>(), "1030");
}

TEST(MessageServiceEventsTest, CdmUpdateEventDeserializesFlowState) {
    const auto json = nlohmann::json::parse(R"({
        "type":"cdm_update",
        "callsign":"EIN123",
        "asat":"1031",
        "deice_type":"M",
        "ecfmp_id":"REGUL"
    })");

    const auto event = json.get<CdmUpdateEvent>();
    EXPECT_EQ(event.callsign, "EIN123");
    EXPECT_EQ(event.asat, "1031");
    EXPECT_EQ(event.deice_type, "M");
    EXPECT_EQ(event.ecfmp_id, "REGUL");
}

TEST(MessageServiceEventsTest, CdmUpdateBatchEventDeserializesUpdates) {
    const auto json = nlohmann::json::parse(R"({
        "type":"cdm_update_batch",
        "updates":[
            {"callsign":"EIN123","tobt":"1025"},
            {"callsign":"SAS456","tsat":"1031"}
        ]
    })");

    const auto event = json.get<CdmUpdateBatchEvent>();
    ASSERT_EQ(event.updates.size(), 2);
    EXPECT_EQ(event.updates[0].callsign, "EIN123");
    EXPECT_EQ(event.updates[0].tobt, "1025");
    EXPECT_EQ(event.updates[1].callsign, "SAS456");
    EXPECT_EQ(event.updates[1].tsat, "1031");
}

TEST(MessageServiceEventsTest, CdmTsacUpdateEventSerializesExpectedShape) {
    const nlohmann::json json = CdmTsacUpdateEvent{"EIN123", "1030"};
    EXPECT_EQ(json.at("type").get<std::string>(), EVENT_CDM_TSAC_UPDATE_NAME);
    EXPECT_EQ(json.at("callsign").get<std::string>(), "EIN123");
    EXPECT_EQ(json.at("tsac").get<std::string>(), "1030");
}

TEST(MessageServiceEventsTest, AssumeOnlyEventSerializesExpectedShape) {
    const nlohmann::json json = AssumeOnlyEvent{"EIN123"};
    EXPECT_EQ(json.at("type").get<std::string>(), EVENT_ASSUME_ONLY_NAME);
    EXPECT_EQ(json.at("callsign").get<std::string>(), "EIN123");
}

TEST(MessageServiceEventsTest, AmanRouteFactSerializesMinimalVersionedContract) {
    const nlohmann::json json = AMANRouteFactEvent{" sas123 ", std::optional<std::string>{"KEMAX"}, "2026-08-20T11:59:00Z"};
    EXPECT_EQ(json.at("type").get<std::string>(), EVENT_AMAN_ROUTE_FACT_NAME);
    EXPECT_EQ(json.at("version").get<int>(), 1);
    EXPECT_EQ(json.at("data").at("callsign").get<std::string>(), " sas123 ");
    EXPECT_EQ(json.at("data").at("kind").get<std::string>(), "direct_to");
    EXPECT_EQ(json.at("data").at("direct_to_fix").get<std::string>(), "KEMAX");
    EXPECT_EQ(json.at("data").at("observed_at").get<std::string>(), "2026-08-20T11:59:00Z");
    EXPECT_FALSE(json.at("data").contains("airport"));
    EXPECT_FALSE(json.at("data").contains("issuer"));
    EXPECT_FALSE(json.at("data").contains("flight_id"));
}

TEST(MessageServiceEventsTest, AmanRouteFactRepresentsClearAsNull) {
    const nlohmann::json json = AMANRouteFactEvent{"SAS123", std::nullopt, "2026-08-20T11:59:00Z"};
    EXPECT_TRUE(json.at("data").at("direct_to_fix").is_null());
}

TEST(MessageServiceEventsTest, AmanSpeedFactSerializesAssignedSpeed) {
	const nlohmann::json json = AMANRouteFactEvent{"SAS123", AMANAssignedSpeed{220, std::nullopt}, "2026-08-20T11:59:00Z"};
	EXPECT_EQ(json.at("data").at("kind").get<std::string>(), "speed");
	EXPECT_EQ(json.at("data").at("assigned_speed").at("knots").get<unsigned int>(), 220);
	EXPECT_TRUE(json.at("data").at("assigned_speed").at("mach_thousandths").is_null());
	EXPECT_TRUE(json.at("data").at("direct_to_fix").is_null());
}

TEST(MessageServiceEventsTest, AircraftInfoEventDeserializesExpectedShape) {
    const auto json = nlohmann::json::parse(R"({
        "type":"aircraft_info",
        "callsign":"EIN123",
        "aircraft_type":"A20N/M-SDE2FGHIRWY/LB1"
    })");

    const auto event = json.get<AircraftInfoEvent>();
    EXPECT_EQ(event.type, EVENT_AIRCRAFT_INFO);
    EXPECT_EQ(event.callsign, "EIN123");
    EXPECT_EQ(event.aircraft_type, "A20N/M-SDE2FGHIRWY/LB1");
}

TEST(MessageServiceEventsTest, AircraftInfoRemarksEventDeserializesExpectedShape) {
    const auto json = nlohmann::json::parse(R"({
        "type":"aircraft_info_remarks",
        "callsign":"EIN123",
        "aircraft_type":"A20N/M-SDE2FGHIRWY/LB1",
        "remarks":"PBN/A1B1C1D1S1S2"
    })");

    const auto event = json.get<AircraftInfoRemarksEvent>();
    EXPECT_EQ(event.type, EVENT_AIRCRAFT_INFO_REMARKS);
    EXPECT_EQ(event.callsign, "EIN123");
    EXPECT_EQ(event.aircraft_type, "A20N/M-SDE2FGHIRWY/LB1");
    EXPECT_EQ(event.remarks, "PBN/A1B1C1D1S1S2");
}

TEST(MessageServiceEventsTest, DropTrackingEventSerializesExpectedShape) {
    const nlohmann::json json = DropTrackingEvent{"EIN123"};
    EXPECT_EQ(json.at("type").get<std::string>(), EVENT_DROP_TRACKING_NAME);
    EXPECT_EQ(json.at("callsign").get<std::string>(), "EIN123");
}

#include "messages/PrivateMessageSender.h"

TEST(PrivateMessageQueueTest, ReportsQueueingWithoutWaitingForTheNextCommand) {
    using FlightStrips::messages::PrivateMessageSender;
    struct alignas(DWORD) {
        DLGTEMPLATE dialog;
        WORD menu = 0;
        WORD windowClass = 0;
        WORD title = 0;
    } dialogTemplate{{WS_POPUP, WS_EX_NOACTIVATE | WS_EX_TOOLWINDOW, 0, 0, 0, 100, 25}};
    const auto instance = GetModuleHandleA(nullptr);
    const auto window = CreateDialogIndirectParamA(instance, &dialogTemplate.dialog, nullptr, nullptr, 0);
    ASSERT_NE(window, nullptr);
    SetWindowTextA(window, "EuroScope command input fixture");
    SetWindowPos(window, nullptr, -32000, -32000, 0, 0, SWP_NOACTIVATE | SWP_NOZORDER | SWP_NOSIZE | SWP_SHOWWINDOW);
    const auto input = CreateWindowA("EDIT", "", WS_CHILD, 0, 0, 40, 20, window,
        reinterpret_cast<HMENU>(static_cast<INT_PTR>(1003)), instance, nullptr);
    if (!input) {
        DestroyWindow(window);
        FAIL() << "Could not create the command input fixture";
    }

    EXPECT_TRUE(PrivateMessageSender::QueuePrivateMessage("EKDK_CTR", "SAS123 EAT 2359Z AT OLPIB").empty());
    char command[128]{};
    GetWindowTextA(input, command, sizeof(command));
    EXPECT_STREQ(command, ".msg EKDK_CTR SAS123 EAT 2359Z AT OLPIB");
    MSG queuedKey{};
    EXPECT_TRUE(PeekMessageA(&queuedKey, input, WM_CHAR, WM_CHAR, PM_REMOVE));
    EXPECT_EQ(queuedKey.wParam, static_cast<WPARAM>('\r'));
    EXPECT_NE(PrivateMessageSender::QueuePrivateMessage("SAS123", "MOVE TO A1").find("busy"), std::string::npos);

    SetWindowTextA(input, "");
    EXPECT_TRUE(PrivateMessageSender::QueuePrivateMessage("SAS123", "MOVE TO A1").empty());
    GetWindowTextA(input, command, sizeof(command));
    EXPECT_STREQ(command, ".msg SAS123 MOVE TO A1");
    DestroyWindow(window);
}

TEST(FrequencyKeyTest, NativeInputUsesOnlyNumpadMultiplyScanCode) {
    const auto keys = FlightStrips::messages::PrivateMessageSender::NumpadMultiplyInputs();
    ASSERT_EQ(keys.size(), 2u);
    for (const auto& key : keys) {
        EXPECT_EQ(key.type, static_cast<DWORD>(INPUT_KEYBOARD));
        EXPECT_EQ(key.ki.wVk, 0); // scan-code input, not a typed character or VK_PACKET
        EXPECT_EQ(key.ki.wScan, 0x37);
        EXPECT_NE(key.ki.dwFlags & KEYEVENTF_SCANCODE, 0u);
        EXPECT_EQ(key.ki.dwFlags & (KEYEVENTF_UNICODE | KEYEVENTF_EXTENDEDKEY), 0u);
    }
    EXPECT_EQ(keys[0].ki.dwFlags & KEYEVENTF_KEYUP, 0u);
    EXPECT_NE(keys[1].ki.dwFlags & KEYEVENTF_KEYUP, 0u);
}

TEST(FrequencyKeyTest, WaitsForConsumptionBeforeReportingSubmission) {
    using FlightStrips::messages::PrivateMessageSender;
    const auto input = CreateWindowA("EDIT", "queued instruction", WS_POPUP, 0, 0, 100, 20,
        nullptr, nullptr, GetModuleHandleA(nullptr), nullptr);
    ASSERT_NE(input, nullptr);
    const FlightStrips::messages::PendingFrequencySubmission pending{input, 1000};
    EXPECT_FALSE(PrivateMessageSender::PollFrequencySubmission(pending, 1000).has_value());
    EXPECT_FALSE(PrivateMessageSender::PollFrequencySubmission(pending, 2999).has_value());
    SetWindowTextA(input, "");
    const auto result = PrivateMessageSender::PollFrequencySubmission(pending, 1500);
    ASSERT_TRUE(result.has_value());
    EXPECT_TRUE(result->empty());
    DestroyWindow(input);
}

TEST(FrequencyKeyTest, TimeoutLeavesControllerInputIntactWithoutResending) {
    using FlightStrips::messages::PrivateMessageSender;
    const auto input = CreateWindowA("EDIT", "queued instruction", WS_POPUP, 0, 0, 100, 20,
        nullptr, nullptr, GetModuleHandleA(nullptr), nullptr);
    ASSERT_NE(input, nullptr);
    const FlightStrips::messages::PendingFrequencySubmission pending{input, 1000};
    const auto result = PrivateMessageSender::PollFrequencySubmission(pending, 3000);
    ASSERT_TRUE(result.has_value());
    EXPECT_FALSE(result->empty());
    EXPECT_EQ(GetWindowTextLengthA(input), 18);
    DestroyWindow(input);
    EXPECT_FALSE(PrivateMessageSender::PollFrequencySubmission(pending, 3100)->empty());
}
