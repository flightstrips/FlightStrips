#include <gtest/gtest.h>

#include "graphics/InfoPanel.h"
#include "graphics/InfoScreenObjectIds.h"
#include "graphics/RecordingWindow.h"
#include "graphics/VacsPanel.h"

namespace FlightStrips::graphics {
    using recordings::RecordingState;

    TEST(RecordingWindowTest, OffersOnlyTheActionThatApplies) {
        EXPECT_FALSE(BuildRecordingWindow(RecordingState::Unavailable));
        const auto recording = BuildRecordingWindow(RecordingState::Recording);
        ASSERT_TRUE(recording);
        ASSERT_EQ(recording->buttons.size(), 2U);
        EXPECT_EQ(recording->buttons[0].objectId, InfoScreenObjectIds::RecordingStop);
        EXPECT_EQ(recording->buttons[1].objectId, InfoScreenObjectIds::RecordingClose);
        const auto off = BuildRecordingWindow(RecordingState::Off);
        ASSERT_TRUE(off);
        ASSERT_EQ(off->buttons.size(), 2U);
        EXPECT_EQ(off->buttons[0].objectId, InfoScreenObjectIds::RecordingStart);
        EXPECT_EQ(off->buttons[1].objectId, InfoScreenObjectIds::RecordingClose);
    }

    TEST(RecordingWindowTest, KeepsEverythingInsideAndApart) {
        for (const auto state : {RecordingState::Recording, RecordingState::Off}) {
            const auto content = BuildRecordingWindow(state);
            ASSERT_TRUE(content);
            const auto layout = CalculateRecordingWindowLayout(*content, {400, 300});
            EXPECT_EQ(layout.window.left, 400);
            EXPECT_EQ(layout.window.top, 300);
            ASSERT_EQ(layout.lines.size(), content->lines.size());
            ASSERT_EQ(layout.buttons.size(), content->buttons.size());
            for (const auto* line : content->lines) EXPECT_LE(std::string(line).size(), 42U) << line;
            auto previous = layout.header;
            for (const auto& line : layout.lines) {
                EXPECT_GE(line.top, previous.bottom);
                previous = line;
            }
            int left = layout.window.left;
            for (const auto& button : layout.buttons) {
                EXPECT_GE(button.top, previous.bottom);
                EXPECT_GT(button.left, left);
                EXPECT_LT(button.right, layout.window.right);
                EXPECT_LT(button.bottom, layout.window.bottom);
                left = button.right;
            }
        }
    }

    TEST(RecordingWindowTest, NeverOpensOverItsIcon) {
        const RECT radarArea{0, 0, 1920, 1080};
        for (const auto state : {RecordingState::Recording, RecordingState::Off}) {
            const auto content = BuildRecordingWindow(state);
            ASSERT_TRUE(content);
            for (const int top : {0, 400, 900, 950, 1000, 1040, 1065}) {
                const RECT menubar{400, top, 400 + PanelWidth, top + 15};
                const auto window = CalculateRecordingWindowLayout(*content, PlaceRecordingWindow(*content, menubar, radarArea)).window;
                EXPECT_TRUE(window.top >= menubar.bottom || window.bottom <= menubar.top) << top;
                EXPECT_GE(window.top, radarArea.top);
                EXPECT_LE(window.bottom, radarArea.bottom);
            }
        }
    }

    TEST(RecordingWindowTest, OpensBesideItsIconOnAVeryLowScreen) {
        const RECT radarArea{0, 0, 1000, 150};
        const auto content = BuildRecordingWindow(RecordingState::Recording);
        ASSERT_TRUE(content);
        for (const int left : {0, 400, 1000 - PanelWidth}) {
            const RECT menubar{left, 80, left + PanelWidth, 95};
            const auto placed = CalculateRecordingWindowLayout(*content, PlaceRecordingWindow(*content, menubar, radarArea)).window;
            // As the screen does before drawing it.
            const auto window = ClampRectToBounds(placed, radarArea);
            EXPECT_TRUE(window.left >= menubar.right || window.right <= menubar.left) << left;
        }
    }

    TEST(RecordingWindowTest, IconFitsBetweenTheNameAndTheConnectionDot) {
        const RECT menubar{400, 300, 400 + PanelWidth, 315};
        const auto icon = CalculateRecordingIconRect(menubar);
        // The name ends about 86 pixels in; the dot starts 44 from the right.
        EXPECT_GE(icon.left, menubar.left + 90);
        // With "REC" beside it while recording.
        EXPECT_LT(icon.right + 28, menubar.right - 44);
        EXPECT_GT(icon.top, menubar.top);
        EXPECT_LT(icon.bottom, menubar.bottom);
    }
}
