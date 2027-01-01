#include <gtest/gtest.h>

#include "graphics/InfoPanel.h"
#include "graphics/InfoScreenObjectIds.h"

using FlightStrips::authentication::AUTHENTICATED;
using FlightStrips::authentication::NONE;
using FlightStrips::authentication::LOGIN;
using FlightStrips::authentication::REFRESH;
using FlightStrips::graphics::CalculateInfoPanelLayout;
using FlightStrips::graphics::InfoPanelItem;
using FlightStrips::graphics::InfoPanelLayout;
namespace Ids = FlightStrips::graphics::InfoScreenObjectIds;
using FlightStrips::ConnectionState;
using FlightStrips::graphics::CalculateInfoPanelContentHeight;
using FlightStrips::graphics::GetInfoPanelRoleLabel;
using FlightStrips::graphics::GetInfoPanelMaster;
using FlightStrips::graphics::GetInfoPanelStatus;
using FlightStrips::graphics::InfoPanelData;
using FlightStrips::graphics::ClampRectToBounds;
using FlightStrips::graphics::PlaceInfoPanel;
using FlightStrips::websocket::STATE_MASTER;
using FlightStrips::websocket::STATE_OBSERVER;
using FlightStrips::websocket::STATE_SLAVE;
using FlightStrips::websocket::STATE_UNKNOWN;

namespace {
    constexpr RECT Menubar{100, 200, 100 + FlightStrips::graphics::PanelWidth, 215};

    const InfoPanelItem* Find(const InfoPanelLayout& layout, const std::string& text) {
        for (const auto& item : layout.items) if (item.text == text) return &item;
        return nullptr;
    }
    const InfoPanelItem* FindObject(const InfoPanelLayout& layout, const int objectId) {
        for (const auto& item : layout.items) if (item.objectId == objectId) return &item;
        return nullptr;
    }
    bool Overlap(const RECT& a, const RECT& b) {
        return a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom;
    }
}

TEST(InfoPanelTest, NothingOverlapsOrLeavesThePanel) {
    using FlightStrips::vacs::State;
    for (const auto authentication : {NONE, LOGIN, REFRESH, AUTHENTICATED})
    for (const bool selectable : {false, true})
    for (const bool connected : {false, true})
    for (const auto vacs : {State::Disabled, State::Idle, State::Incoming})
    for (const int open : {0, 1, 2, 3}) {
        InfoPanelData data{};
        data.authenticationState = authentication;
        data.sessionSelectable = selectable;
        data.connected = connected;
        data.connectionState.callsign = "EKDK_UC_CTR";
        data.vacsView.state = vacs;
        data.showSettings = (open & 1) != 0;
        data.showStats = (open & 2) != 0;
        const auto layout = CalculateInfoPanelLayout(data, Menubar);
        EXPECT_EQ(layout.height, CalculateInfoPanelContentHeight(data));
        std::vector<RECT> rects{layout.vacs};
        for (const auto& item : layout.items) rects.push_back(item.rect);
        for (std::size_t i = 0; i < rects.size(); ++i) {
            EXPECT_GE(rects[i].left, Menubar.left);
            EXPECT_LE(rects[i].right, Menubar.right);
            EXPECT_GE(rects[i].top, Menubar.bottom);
            EXPECT_LE(rects[i].bottom, Menubar.bottom + layout.height);
            EXPECT_LT(rects[i].left, rects[i].right);
            for (std::size_t j = 0; j < i; ++j) EXPECT_FALSE(Overlap(rects[i], rects[j])) << i << " and " << j;
        }
    }
}

TEST(InfoPanelTest, MasterStaysVisibleWithEverythingFolded) {
    InfoPanelData data{};
    data.connected = true;
    data.stats.masterCallsign = "EKCH_A_TWR";
    EXPECT_NE(Find(CalculateInfoPanelLayout(data, Menubar), "EKCH_A_TWR"), nullptr);
    data.connected = false;
    EXPECT_NE(Find(CalculateInfoPanelLayout(data, Menubar), "Unknown"), nullptr);
}

TEST(InfoPanelTest, FoldedSectionsShowOnlyTheirHeading) {
    InfoPanelData data{};
    data.connected = true;
    const auto folded = CalculateInfoPanelLayout(data, Menubar);
    for (const int id : {Ids::ContinuousHoldGuidance, Ids::RadioAudioRecording, Ids::RadioAudioUpload, Ids::VacsMiniPreference}) EXPECT_EQ(FindObject(folded, id), nullptr);
    EXPECT_EQ(Find(folded, "Frequency"), nullptr);
    ASSERT_NE(FindObject(folded, Ids::SettingsToggle), nullptr);
    EXPECT_FALSE(FindObject(folded, Ids::SettingsToggle)->on);
    ASSERT_NE(FindObject(folded, Ids::StatsToggle), nullptr);

    data.showSettings = true;
    data.radioAudioRecording = true;
    const auto settings = CalculateInfoPanelLayout(data, Menubar);
    for (const int id : {Ids::ContinuousHoldGuidance, Ids::RadioAudioRecording, Ids::RadioAudioUpload, Ids::VacsMiniPreference}) {
        ASSERT_NE(FindObject(settings, id), nullptr);
        EXPECT_EQ(FindObject(settings, id)->on, id == Ids::RadioAudioRecording);
        EXPECT_NE(FindObject(settings, id)->help, nullptr);
    }
    EXPECT_EQ(Find(settings, "Frequency"), nullptr);
    data.radioAudioRecording = false;
    data.radioAudioUpload = true;
    EXPECT_TRUE(FindObject(CalculateInfoPanelLayout(data, Menubar), Ids::RadioAudioUpload)->on);
    EXPECT_FALSE(FindObject(CalculateInfoPanelLayout(data, Menubar), Ids::RadioAudioRecording)->on);
    EXPECT_GT(settings.height, folded.height);

    data.showSettings = false;
    data.showStats = true;
    EXPECT_NE(Find(CalculateInfoPanelLayout(data, Menubar), "Frequency"), nullptr);
    data.connected = false;
    const auto disconnected = CalculateInfoPanelLayout(data, Menubar);
    EXPECT_EQ(Find(disconnected, "Frequency"), nullptr);
    EXPECT_NE(Find(disconnected, "Queued"), nullptr);
}

TEST(InfoPanelTest, SessionCanOnlyBeChosenWhenSelectable) {
    InfoPanelData data{};
    data.sessionSelectable = true;
    data.connectionState.prefer_sweatbox = true;
    const auto selectable = CalculateInfoPanelLayout(data, Menubar);
    ASSERT_NE(FindObject(selectable, Ids::SessionLiveButton), nullptr);
    ASSERT_NE(FindObject(selectable, Ids::SessionSweatboxButton), nullptr);
    EXPECT_FALSE(FindObject(selectable, Ids::SessionLiveButton)->on);
    EXPECT_TRUE(FindObject(selectable, Ids::SessionSweatboxButton)->on);
    data.sessionSelectable = false;
    data.effectiveSession = "PLAYBACK";
    const auto forced = CalculateInfoPanelLayout(data, Menubar);
    EXPECT_EQ(FindObject(forced, Ids::SessionLiveButton), nullptr);
    EXPECT_NE(Find(forced, "PLAYBACK"), nullptr);
}

TEST(InfoPanelTest, MasterLabelShowsCallsignWithStatsExpandedOrCollapsed) {
    InfoPanelData data{};
    data.connected = true;
    data.stats.masterCallsign = "EKCH_A_TWR";

    data.showStats = true;
    EXPECT_EQ(GetInfoPanelMaster(data), "EKCH_A_TWR");
    data.showStats = false;
    EXPECT_EQ(GetInfoPanelMaster(data), "EKCH_A_TWR");
}

TEST(InfoPanelTest, MasterLabelShowsNoneWithoutConnectedMaster) {
    InfoPanelData data{};
    data.connected = true;

    EXPECT_EQ(GetInfoPanelMaster(data), "None");
}

TEST(InfoPanelTest, MasterLabelShowsUnknownWhileDisconnected) {
    const InfoPanelData data{};

    EXPECT_EQ(GetInfoPanelMaster(data), "Unknown");
}

TEST(InfoPanelTest, MasterLabelHidesStaleCallsignWhileReconnecting) {
    InfoPanelData data{};
    data.stats.masterCallsign = "EKCH_A_TWR";
    data.backingOff = true;

    EXPECT_EQ(GetInfoPanelMaster(data), "Unknown");
    data.backingOff = false;
    data.pending = true;
    EXPECT_EQ(GetInfoPanelMaster(data), "Unknown");
}

TEST(InfoPanelTest, StatusSaysWhatTheConnectionDoes) {
    InfoPanelData data{};
    EXPECT_EQ(GetInfoPanelStatus(data), "Disconnected");
    data.pending = true;
    EXPECT_EQ(GetInfoPanelStatus(data), "Connecting...");
    data.delaySeconds = 12;
    EXPECT_EQ(GetInfoPanelStatus(data), "Syncing (12s)");
    data.backingOff = true;
    EXPECT_EQ(GetInfoPanelStatus(data), "Retry in 12s");
    data.delaySeconds.reset();
    EXPECT_EQ(GetInfoPanelStatus(data), "Retrying...");
    data.connected = true;
    EXPECT_EQ(GetInfoPanelStatus(data), "Connected");
}

TEST(InfoPanelTest, AccountComesFirstUntilLoggedInAndLastAfter) {
    InfoPanelData data{};
    for (const auto state : {NONE, LOGIN}) {
        data.authenticationState = state;
        const auto layout = CalculateInfoPanelLayout(data, Menubar);
        const auto* button = FindObject(layout, Ids::AuthenticationButton);
        ASSERT_NE(button, nullptr);
        EXPECT_EQ(button->text, state == LOGIN ? "Cancel" : "Login");
        EXPECT_LT(button->rect.bottom, Find(layout, "Disconnected")->rect.top);
        EXPECT_EQ(FindObject(layout, Ids::OpenAppButton), nullptr);
    }
    data.authenticationState = AUTHENTICATED;
    const auto layout = CalculateInfoPanelLayout(data, Menubar);
    const auto* button = FindObject(layout, Ids::AuthenticationButton);
    ASSERT_NE(button, nullptr);
    EXPECT_EQ(button->text, "Logout");
    EXPECT_GT(button->rect.top, FindObject(layout, Ids::StatsToggle)->rect.bottom);
    EXPECT_NE(FindObject(layout, Ids::OpenAppButton), nullptr);
}

TEST(InfoPanelTest, RefreshingALoginDoesNotMoveThePanelOrOfferLogout) {
    InfoPanelData data{};
    data.authenticationState = AUTHENTICATED;
    const auto before = CalculateInfoPanelLayout(data, Menubar);
    data.authenticationState = REFRESH;
    const auto during = CalculateInfoPanelLayout(data, Menubar);
    EXPECT_EQ(during.vacs.top, before.vacs.top);
    EXPECT_EQ(during.height, before.height);
    EXPECT_EQ(FindObject(during, Ids::AuthenticationButton), nullptr);
    EXPECT_NE(FindObject(during, Ids::OpenAppButton), nullptr);
}

TEST(InfoPanelTest, ThePanelReturnsToWhereItWasPlacedOnceItFits) {
    const RECT radarArea{0, 0, 1920, 1080};
    InfoPanelData data{};
    const POINT placed{300, 1080 - FlightStrips::graphics::PanelHeaderHeight - CalculateInfoPanelContentHeight(data)};
    const auto folded = PlaceInfoPanel(placed, CalculateInfoPanelContentHeight(data), radarArea);
    EXPECT_EQ(folded.left, placed.x);
    EXPECT_EQ(folded.top, placed.y);
    data.showSettings = data.showStats = true;
    const auto unfolded = PlaceInfoPanel(placed, CalculateInfoPanelContentHeight(data), radarArea);
    EXPECT_LT(unfolded.top, folded.top);
    EXPECT_EQ(unfolded.bottom + CalculateInfoPanelContentHeight(data), radarArea.bottom);
    // Folding must undo the move: the panel is placed, not moved.
    data.showSettings = data.showStats = false;
    EXPECT_EQ(PlaceInfoPanel(placed, CalculateInfoPanelContentHeight(data), radarArea).top, placed.y);
    EXPECT_EQ(PlaceInfoPanel({1800, 100}, 0, radarArea).right, radarArea.right);
}

TEST(InfoPanelTest, GetInfoPanelRoleLabelUsesObserverLabel) {
    EXPECT_EQ(GetInfoPanelRoleLabel(STATE_MASTER), "MASTER");
    EXPECT_EQ(GetInfoPanelRoleLabel(STATE_SLAVE), "SLAVE");
    EXPECT_EQ(GetInfoPanelRoleLabel(STATE_OBSERVER), "OBS");
    EXPECT_EQ(GetInfoPanelRoleLabel(STATE_UNKNOWN), "SYNC");
}

TEST(InfoPanelTest, ClampRectToBoundsLeavesVisibleRectUnchanged) {
    const RECT rect{100, 100, 260, 300};
    const RECT bounds{0, 0, 1920, 1080};

    const auto result = ClampRectToBounds(rect, bounds);

    EXPECT_EQ(result.left, 100);
    EXPECT_EQ(result.top, 100);
    EXPECT_EQ(result.right, 260);
    EXPECT_EQ(result.bottom, 300);
}

TEST(InfoPanelTest, ClampRectToBoundsMovesOffscreenRectInside) {
    const RECT rect{1900, 1050, 2060, 1250};
    const RECT bounds{10, 20, 1920, 1080};

    const auto result = ClampRectToBounds(rect, bounds);

    EXPECT_EQ(result.left, 1760);
    EXPECT_EQ(result.top, 880);
    EXPECT_EQ(result.right, 1920);
    EXPECT_EQ(result.bottom, 1080);
}

TEST(InfoPanelTest, ClampRectToBoundsHandlesNegativeCoordinates) {
    const RECT rect{-500, -300, -340, -100};
    const RECT bounds{10, 20, 1920, 1080};

    const auto result = ClampRectToBounds(rect, bounds);

    EXPECT_EQ(result.left, 10);
    EXPECT_EQ(result.top, 20);
}

TEST(InfoPanelTest, ClampRectToBoundsKeepsHeaderReachableWhenWindowIsTooTall) {
    const RECT rect{100, 500, 260, 1500};
    const RECT bounds{0, 0, 800, 600};

    const auto result = ClampRectToBounds(rect, bounds);

    EXPECT_EQ(result.left, 100);
    EXPECT_EQ(result.top, 0);
}
