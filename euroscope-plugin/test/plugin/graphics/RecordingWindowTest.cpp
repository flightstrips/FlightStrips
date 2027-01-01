#include <gtest/gtest.h>

#include "graphics/InfoPanel.h"
#include "graphics/InfoScreenObjectIds.h"
#include "graphics/RecordingWindow.h"
#include "graphics/VacsPanel.h"

namespace FlightStrips::graphics {
    using recordings::RecordingState;
    using Kind = recordings::RecordingQuestion::Kind;

    namespace {
        // 31 December 2026 18:02 UTC.
        constexpr long long Start = 1'798'740'120'000, Hour = 3'600'000;
        recordings::SessionSummary Session(const std::string& callsign, const long long from, const long long to) {
            return {"1234567", callsign, callsign, from, to, to};
        }
        const std::vector TwoPositions{Session("EKDK_UC_CTR", Start, Start + Hour), Session("EKCH_A_TWR", Start + Hour, Start + 7*Hour)};
        // Every content the window can have.
        std::vector<RecordingWindowContent> AllContents() {
            std::vector<RecordingWindowContent> contents;
            for (const auto radioAudio : {RadioAudio::Off, RadioAudio::OnThisPc, RadioAudio::Uploaded}) {
                for (const auto state : {RecordingState::Recording, RecordingState::Kept, RecordingState::Off}) contents.push_back(*BuildRecordingWindow(state, radioAudio));
                contents.push_back(BuildRecordingQuestion({}, radioAudio));
                contents.push_back(BuildRecordingQuestion({Kind::Record, TwoPositions}, radioAudio));
                contents.push_back(BuildRecordingQuestion({Kind::Save, TwoPositions}, radioAudio));
            }
            return contents;
        }
    }

    TEST(RecordingWindowTest, OffersOnlyTheActionThatApplies) {
        EXPECT_FALSE(BuildRecordingWindow(RecordingState::Unavailable, RadioAudio::Off));
        const auto recording = BuildRecordingWindow(RecordingState::Recording, RadioAudio::Off);
        ASSERT_TRUE(recording);
        ASSERT_EQ(recording->buttons.size(), 2U);
        EXPECT_EQ(recording->buttons[0].objectId, InfoScreenObjectIds::RecordingStop);
        EXPECT_EQ(recording->buttons[1].objectId, InfoScreenObjectIds::RecordingClose);
        const auto off = BuildRecordingWindow(RecordingState::Off, RadioAudio::Off);
        ASSERT_TRUE(off);
        ASSERT_EQ(off->buttons.size(), 2U);
        EXPECT_EQ(off->buttons[0].objectId, InfoScreenObjectIds::RecordingStart);
        EXPECT_EQ(off->buttons[1].objectId, InfoScreenObjectIds::RecordingClose);
        const auto kept = BuildRecordingWindow(RecordingState::Kept, RadioAudio::Off);
        ASSERT_TRUE(kept);
        EXPECT_EQ(kept->buttons[0].objectId, InfoScreenObjectIds::RecordingStart);
        EXPECT_NE(kept->lines, off->lines);
    }

    TEST(RecordingWindowTest, QuestionsSayWhatTheyAreAbout) {
        const auto record = BuildRecordingQuestion({}, RadioAudio::Off);
        ASSERT_EQ(record.buttons.size(), 2U);
        EXPECT_EQ(record.buttons[0].objectId, InfoScreenObjectIds::RecordingStart);
        EXPECT_EQ(record.buttons[1].objectId, InfoScreenObjectIds::RecordingDecline);
        EXPECT_EQ(BuildRecordingQuestion({}, RadioAudio::OnThisPc).lines.size(), record.lines.size() + 1);
        const auto earlier = BuildRecordingQuestion({Kind::Record, TwoPositions}, RadioAudio::Off);
        EXPECT_EQ(earlier.lines[0], "Record this session and those before it?");
        EXPECT_EQ(earlier.lines[2], "31 Dec 18:02 UTC. If not, you can still");
        EXPECT_EQ(earlier.buttons[0].objectId, InfoScreenObjectIds::RecordingStart);
        EXPECT_EQ(BuildRecordingQuestion({Kind::Save, TwoPositions, 7}, RadioAudio::Off).question, "7");
        EXPECT_TRUE(BuildRecordingWindow(RecordingState::Kept, RadioAudio::Off)->question.empty());
        const auto save = BuildRecordingQuestion({Kind::Save, {TwoPositions[0]}}, RadioAudio::Off);
        ASSERT_EQ(save.buttons.size(), 3U);
        EXPECT_EQ(save.buttons[0].objectId, InfoScreenObjectIds::RecordingSave);
        EXPECT_EQ(save.buttons[1].objectId, InfoScreenObjectIds::RecordingDiscard);
        EXPECT_EQ(save.buttons[2].objectId, InfoScreenObjectIds::RecordingLater);
        EXPECT_EQ(save.lines[1], "EKDK_UC_CTR, 31 Dec 18:02-19:02 UTC");
        EXPECT_EQ(BuildRecordingQuestion({Kind::Save, TwoPositions}, RadioAudio::Off).lines[1], "EKCH_A_TWR +1, 31 Dec 18:02-01:02 UTC");
    }

    TEST(RecordingWindowTest, SaysWhetherRadioAudioIsUploaded) {
        const auto says = [](const RecordingWindowContent& content, const char* text) {
            std::string all;
            for (const auto& line : content.lines) all += line + ' ';
            return all.find(text) != std::string::npos;
        };
        for (const auto& question : {recordings::RecordingQuestion{}, recordings::RecordingQuestion{Kind::Record, TwoPositions}}) {
            EXPECT_FALSE(says(BuildRecordingQuestion(question, RadioAudio::Off), "audio"));
            EXPECT_TRUE(says(BuildRecordingQuestion(question, RadioAudio::OnThisPc), "audio stays on this PC either way."));
            EXPECT_TRUE(says(BuildRecordingQuestion(question, RadioAudio::Uploaded), "audio is uploaded only if you record or save the session."));
            EXPECT_FALSE(says(BuildRecordingQuestion(question, RadioAudio::Uploaded), "either way"));
        }
        for (const auto state : {RecordingState::Kept, RecordingState::Off}) {
            EXPECT_FALSE(says(*BuildRecordingWindow(state, RadioAudio::Off), "audio"));
            EXPECT_TRUE(says(*BuildRecordingWindow(state, RadioAudio::Uploaded), "audio is then uploaded too."));
        }
        // An unsaved session's audio is saved here too, a stopped one's is not.
        for (const auto radioAudio : {RadioAudio::OnThisPc, RadioAudio::Uploaded}) {
            EXPECT_TRUE(says(*BuildRecordingWindow(RecordingState::Kept, radioAudio), "radar and any radio audio stay on this PC"));
        }
        EXPECT_FALSE(says(*BuildRecordingWindow(RecordingState::Kept, RadioAudio::OnThisPc), "uploaded"));
        EXPECT_FALSE(says(*BuildRecordingWindow(RecordingState::Off, RadioAudio::OnThisPc), "audio"));
        const recordings::RecordingQuestion save{Kind::Save, TwoPositions};
        EXPECT_TRUE(says(BuildRecordingQuestion(save, RadioAudio::OnThisPc), "Save uploads its radar and strips to"));
        EXPECT_TRUE(says(BuildRecordingQuestion(save, RadioAudio::Uploaded), "Save uploads its radar, strips and any radio audio"));
    }

    TEST(RecordingWindowTest, AQuestionOpensInTheMiddleOfAnyScreen) {
        for (const RECT area : {RECT{0, 0, 1920, 1080}, RECT{200, 30, 900, 500}}) {
            const auto window = CalculateRecordingWindowLayout(BuildRecordingQuestion({}, RadioAudio::OnThisPc), PlaceRecordingQuestion(area)).window;
            EXPECT_EQ(window.left - area.left, area.right - window.right);
            EXPECT_GT(window.top, area.top);
            EXPECT_LT(window.bottom, area.bottom);
        }
    }

    TEST(RecordingWindowTest, KeepsEverythingInsideAndApart) {
        for (const auto& contents : AllContents()) {
            const auto* content = &contents;
            const auto layout = CalculateRecordingWindowLayout(*content, {400, 300});
            EXPECT_EQ(layout.window.left, 400);
            EXPECT_EQ(layout.window.top, 300);
            ASSERT_EQ(layout.lines.size(), content->lines.size());
            ASSERT_EQ(layout.buttons.size(), content->buttons.size());
            for (const auto& line : content->lines) EXPECT_LE(line.size(), 42U) << line;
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
        for (const auto& contents : AllContents()) {
            const auto* content = &contents;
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
        const auto content = BuildRecordingWindow(RecordingState::Recording, RadioAudio::Off);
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
