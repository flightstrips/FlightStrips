#include <gtest/gtest.h>
#include "graphics/InfoPanel.h"
#include "graphics/InfoScreenObjectIds.h"
#include "graphics/RecordingWindow.h"
#include <filesystem>

using namespace FlightStrips;
TEST(VacsPanelTest, MiniIncomingUsesExactSeparateHitboxes) {
    vacs::View view; view.state = vacs::State::Incoming;
    const auto layout = graphics::CalculateVacsLayout(100, 200, true, view);
    ASSERT_EQ(layout.buttons.size(), 2);
    EXPECT_EQ(layout.buttons[0].rect.left, 106); EXPECT_EQ(layout.buttons[0].rect.right, 193);
    EXPECT_EQ(layout.buttons[1].rect.left, 197); EXPECT_EQ(layout.buttons[1].rect.right, 284);
    EXPECT_EQ(layout.buttons[0].rect.top, 235); EXPECT_EQ(layout.buttons[0].rect.bottom, 249);
    EXPECT_EQ(layout.status.left, 117); EXPECT_EQ(layout.status.right, 284);
    EXPECT_LT(layout.status.bottom, layout.buttons[0].rect.top);
}
TEST(VacsPanelTest, MiniConnectedHasWidePeerAndEnd) {
    vacs::View view; view.state = vacs::State::Connected;
    const auto layout = graphics::CalculateVacsLayout(0, 0, true, view);
    EXPECT_EQ(layout.status.right, 184); EXPECT_EQ(layout.buttons[0].rect.left, 6);
    EXPECT_LT(layout.status.bottom, layout.buttons[0].rect.top);
    EXPECT_EQ(layout.buttons[0].objectId, graphics::InfoScreenObjectIds::VacsEnd);
}
TEST(VacsPanelTest, ExpandedSectionHasRoomForEveryState) {
    for (const auto state : {vacs::State::Disabled, vacs::State::Unavailable, vacs::State::Reconnecting, vacs::State::Unauthenticated,
                             vacs::State::Disconnected, vacs::State::Ambiguous, vacs::State::Synchronizing, vacs::State::Idle,
                             vacs::State::Incoming, vacs::State::Outgoing, vacs::State::Connecting, vacs::State::Connected}) {
        vacs::View view; view.state = state;
        const auto layout = graphics::CalculateVacsLayout(0, 0, false, view);
        const int height = graphics::CalculateVacsSectionHeight(view);
        EXPECT_LE(layout.enabled.bottom, height);
        EXPECT_EQ(layout.buttons.empty(), state == vacs::State::Disabled);
        EXPECT_LE(layout.status.bottom, height);
        for (const auto& button : layout.buttons) {
            EXPECT_GT(button.rect.top, layout.status.bottom); EXPECT_LE(button.rect.bottom, height);
            EXPECT_LT(button.rect.right, graphics::PanelWidth);
        }
    }
}

TEST(VacsPanelTest, RenderNativeScalePreviewsWithActualEuroScopeFont) {
    ULONG_PTR token{};
    Gdiplus::GdiplusStartupInput startup;
    ASSERT_EQ(Gdiplus::GdiplusStartup(&token, &startup, nullptr), Gdiplus::Ok);
    bool fontInstalled = false;
    {
        Gdiplus::FontFamily font(L"EuroScope");
        fontInstalled = font.GetLastStatus() == Gdiplus::Ok;
    }
    if (!fontInstalled) {
        Gdiplus::GdiplusShutdown(token);
        GTEST_SKIP() << "Native rendering verification requires the installed EuroScope font.";
    }
    {
        std::filesystem::create_directories("native-preview");
        graphics::InfoPanelData data;
        data.authenticationState = authentication::AUTHENTICATED;
        data.authenticatedName = "Simon Bjerre";
        data.sessionSelectable = true; data.connected = true; data.showSettings = true; data.showStats = true;
        data.connectionState.callsign = "EKCH_TWR";
        data.connectionState.primary_frequency = "118.100";
        data.connectionState.relevant_airport = "EKCH";
        data.stats.masterCallsign = "EKCH_TWR";
        data.stats.role = websocket::STATE_MASTER;
        data.vacsEnabled = true; data.vacsMiniPreference = true;
        data.vacsView = {vacs::State::Idle, "Ready", "VACS", "Ready to call", "", false, true, 0};
        const CLSID pngEncoder{0x557cf406, 0x1a04, 0x11d3, {0x9a, 0x73, 0x00, 0x00, 0xf8, 0x1e, 0xf3, 0x2e}};
        const auto render = [&](const wchar_t* path, bool mini) {
            const int height = mini ? data.vacsEnabled && data.vacsMiniPreference ? graphics::CalculateVacsMiniHeight(data.vacsView) : 15 : 15 + graphics::CalculateInfoPanelContentHeight(data);
            BITMAPINFO info{};
            info.bmiHeader.biSize = sizeof(BITMAPINFOHEADER);
            info.bmiHeader.biWidth = graphics::PanelWidth; info.bmiHeader.biHeight = -height;
            info.bmiHeader.biPlanes = 1; info.bmiHeader.biBitCount = 32;
            HDC dc = CreateCompatibleDC(nullptr);
            void* pixels = nullptr;
            HBITMAP bitmap = CreateDIBSection(dc, &info, DIB_RGB_COLORS, &pixels, nullptr, 0);
            ASSERT_NE(bitmap, nullptr);
            const auto previous = SelectObject(dc, bitmap);
            {
                graphics::Graphics painter;
                graphics::Colors colors;
                painter.SetHandle(dc);
                const auto expectTextFits = [&painter](const graphics::InfoPanelData& full) {
                    for (const auto& item : graphics::CalculateInfoPanelLayout(full, {0, 0, graphics::PanelWidth, 15}).items) {
                        auto rect = item.rect;
                        if (item.kind == graphics::InfoPanelItem::Kind::Checkbox) rect.left += 15;
                        EXPECT_EQ(painter.FitStringToWidth(item.text, rect, true), item.text);
                    }
                };
                for (const auto state : {authentication::NONE, authentication::LOGIN, authentication::REFRESH, authentication::AUTHENTICATED})
                    for (const bool connected : {false, true}) for (const bool pending : {false, true}) for (const bool retrying : {false, true}) {
                        auto full = data;
                        full.authenticationState = state; full.connected = connected; full.showSettings = full.showStats = true;
                        full.pending = pending; full.backingOff = retrying; full.delaySeconds = retrying ? std::optional(120) : std::nullopt;
                        full.connectionState.callsign = full.stats.masterCallsign = "EKDK_UC_CTR";
                        for (const auto role : {websocket::STATE_MASTER, websocket::STATE_UNKNOWN}) {
                            full.stats.role = role;
                            expectTextFits(full);
                        }
                    }
                const auto shortened = painter.FitStringToWidth("A controller with a very long name indeed", {0, 0, graphics::PanelWidth - 20, 14}, true);
                EXPECT_LT(shortened.size(), 41U);
                EXPECT_TRUE(shortened.ends_with("..."));
                EXPECT_EQ(painter.FitStringToWidth("Answer", {0, 0, 46, 14}, true), "Answer");
                EXPECT_EQ(painter.FitStringToWidth("Reject", {0, 0, 47, 14}, true), "Reject");
                // A 12 character callsign on the day with the longest name.
                const recordings::SessionSummary longest{"1234567", "id", "EKCH_DEP_APP", 1'798'740'120'000, 1'798'743'720'000, 1'798'743'720'000};
                auto other = longest; other.controllerCallsign = "EKDK_UC_CTR";
                for (const auto& content : {*graphics::BuildRecordingWindow(recordings::RecordingState::Recording, graphics::RadioAudio::Uploaded),
                                            *graphics::BuildRecordingWindow(recordings::RecordingState::Kept, graphics::RadioAudio::Uploaded),
                                            *graphics::BuildRecordingWindow(recordings::RecordingState::Off, graphics::RadioAudio::Uploaded),
                                            *graphics::BuildRecordingWindow(recordings::RecordingState::Kept, graphics::RadioAudio::OnThisPc),
                                            graphics::BuildRecordingQuestion({}, graphics::RadioAudio::OnThisPc),
                                            graphics::BuildRecordingQuestion({}, graphics::RadioAudio::Uploaded),
                                            graphics::BuildRecordingQuestion({recordings::RecordingQuestion::Kind::Save, {longest}}, graphics::RadioAudio::Uploaded),
                                            graphics::BuildRecordingQuestion({recordings::RecordingQuestion::Kind::Record, {longest}}, graphics::RadioAudio::OnThisPc),
                                            graphics::BuildRecordingQuestion({recordings::RecordingQuestion::Kind::Save, {other, longest}}, graphics::RadioAudio::OnThisPc)}) {
                    const auto layout = graphics::CalculateRecordingWindowLayout(content, {0, 0});
                    for (std::size_t i = 0; i < content.lines.size(); ++i) {
                        EXPECT_EQ(painter.FitStringToWidth(content.lines[i], layout.lines[i], true), content.lines[i]);
                    }
                    for (std::size_t i = 0; i < content.buttons.size(); ++i) {
                        EXPECT_EQ(painter.FitStringToWidth(content.buttons[i].label, layout.buttons[i], true), content.buttons[i].label);
                    }
                }
                for (const auto state : {vacs::State::Incoming, vacs::State::Outgoing, vacs::State::Connecting, vacs::State::Connected}) {
                    vacs::View view; view.state = state;
                    for (const bool minimized : {false, true}) {
                        const auto layout = graphics::CalculateVacsLayout(0, 0, minimized, view);
                        for (const auto* callsign : {"EKDK_UC_CTR", "EKDK_UC_CTR (2)", "EKCH_DEP_APP"}) {
                            EXPECT_EQ(painter.FitStringToWidth(callsign, layout.status, true), callsign);
                        }
                        if (minimized) {
                            EXPECT_EQ(graphics::CalculateVacsMiniHeight(view), 51);
                            for (const auto& action : layout.buttons) {
                                EXPECT_LT(layout.status.bottom, action.rect.top);
                                EXPECT_LE(action.rect.bottom, 51);
                            }
                        }
                    }
                }
                graphics::DrawInfoPanel(nullptr, painter, colors, {0, 0, graphics::PanelWidth, 15}, data, mini);
            }
            {
                Gdiplus::Bitmap image(bitmap, nullptr);
                EXPECT_EQ(image.GetWidth(), graphics::PanelWidth); EXPECT_EQ(image.GetHeight(), height);
                EXPECT_EQ(image.Save(path, &pngEncoder), Gdiplus::Ok);
            }
            SelectObject(dc, previous); DeleteObject(bitmap); DeleteDC(dc);
        };
        render(L"native-preview/expanded.png", false);
        data.continuousHoldGuidance = true;
        render(L"native-preview/expanded-hold-guidance.png", false);
        data.continuousHoldGuidance = false;
        data.radioAudioRecording = true;
        render(L"native-preview/expanded-radio-audio.png", false);
        data.radioAudioUpload = true;
        render(L"native-preview/expanded-radio-audio-upload.png", false);
        data.radioAudioRecording = data.radioAudioUpload = false;
        data.recordingState = recordings::RecordingState::Recording;
        render(L"native-preview/expanded-recording.png", false);
        data.recordingState = recordings::RecordingState::Off;
        render(L"native-preview/expanded-not-recording.png", false);
        data.recordingState = recordings::RecordingState::Unavailable;
        render(L"native-preview/mini-ready.png", true);
        data.vacsMiniPreference = false; render(L"native-preview/mini-header.png", true); data.vacsMiniPreference = true;
        data.vacsView = {vacs::State::Incoming, "EKDK_UC_CTR (2)", "EKDK_UC_CTR (2)", "Two waiting", "incoming", false, true, 2};
        render(L"native-preview/mini-incoming.png", true);
        render(L"native-preview/expanded-incoming.png", false);
        data.vacsView = {vacs::State::Connected, "EKDK_UC_CTR", "EKDK_UC_CTR", "Connected", "active", false, true, 0};
        render(L"native-preview/mini-connected.png", true);
        render(L"native-preview/expanded-connected.png", false);
        data.vacsView.state = vacs::State::Outgoing;
        render(L"native-preview/mini-outgoing.png", true);
        data.vacsView.state = vacs::State::Connecting;
        render(L"native-preview/mini-connecting.png", true);
        struct Preview {
            const wchar_t* name;
            vacs::State state;
            const char* label;
            const char* mini;
            bool pending = false;
            std::size_t waiting = 0;
        };
        const std::vector<Preview> previews{
            {L"disabled", vacs::State::Disabled, "Disabled", "Off"},
            {L"unavailable", vacs::State::Unavailable, "VACS offline", "Offline"},
            {L"reconnecting", vacs::State::Reconnecting, "Retry in 8s", "Retry"},
            {L"unauthenticated", vacs::State::Unauthenticated, "Sign in to VACS", "Sign in"},
            {L"disconnected", vacs::State::Disconnected, "Connect position", "Position"},
            {L"ambiguous", vacs::State::Ambiguous, "Select position", "Select"},
            {L"synchronizing", vacs::State::Synchronizing, "Synchronizing", "Sync"},
            {L"idle", vacs::State::Idle, "Ready", "VACS"},
            {L"incoming", vacs::State::Incoming, "EKDK_UC_CTR", "EKDK_UC_CTR", false, 1},
            {L"incoming-queued", vacs::State::Incoming, "EKDK_UC_CTR (2)", "EKDK_UC_CTR (2)", false, 2},
            {L"outgoing", vacs::State::Outgoing, "EKDK_UC_CTR", "EKDK_UC_CTR"},
            {L"connecting", vacs::State::Connecting, "EKDK_UC_CTR", "EKDK_UC_CTR"},
            {L"connected", vacs::State::Connected, "EKDK_UC_CTR", "EKDK_UC_CTR"},
            {L"idle-pending", vacs::State::Idle, "Ready", "VACS", true},
            {L"incoming-pending", vacs::State::Incoming, "EKDK_UC_CTR", "EKDK_UC_CTR", true, 1},
            {L"outgoing-pending", vacs::State::Outgoing, "EKDK_UC_CTR", "EKDK_UC_CTR", true},
            {L"connecting-pending", vacs::State::Connecting, "EKDK_UC_CTR", "EKDK_UC_CTR", true},
            {L"connected-pending", vacs::State::Connected, "EKDK_UC_CTR", "EKDK_UC_CTR", true},
        };
        for (const auto& preview : previews) {
            const bool callState = preview.state == vacs::State::Incoming || preview.state == vacs::State::Outgoing ||
                                   preview.state == vacs::State::Connecting || preview.state == vacs::State::Connected;
            data.vacsEnabled = preview.state != vacs::State::Disabled;
            data.vacsView = {preview.state, preview.label, preview.mini, "Preview fixture", callState ? "preview-call" : "",
                             preview.pending, !preview.pending && (callState || preview.state == vacs::State::Idle), preview.waiting};
            const auto prefix = std::wstring(L"native-preview/state-") + preview.name;
            render((prefix + L"-expanded.png").c_str(), false);
            render((prefix + L"-mini.png").c_str(), true);
        }
        data.vacsMiniPreference = false;
        render(L"native-preview/state-mini-hidden-expanded.png", false);
        render(L"native-preview/state-mini-hidden-mini.png", true);
    }
    Gdiplus::GdiplusShutdown(token);
}
