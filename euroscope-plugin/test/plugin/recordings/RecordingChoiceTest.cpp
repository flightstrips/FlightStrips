#include <gtest/gtest.h>
#include "recordings/RecordingChoice.h"

namespace FlightStrips::recordings {
    namespace {
        constexpr auto owner="1234567", other="7654321";
        constexpr long long start=1'000'000, second=1000, minute=60*second;
    }

    TEST(RecordingChoiceTest, RecordsUntilStopped) {
        RecordingChoice choice;
        EXPECT_FALSE(choice.Stopped());
        choice.Update(true,owner,start);
        EXPECT_FALSE(choice.Stopped());
        choice.Stop();
        choice.Update(true,owner,start+second);
        EXPECT_TRUE(choice.Stopped());
        choice.Start();
        choice.Update(true,owner,start+2*second);
        EXPECT_FALSE(choice.Stopped());
    }

    TEST(RecordingChoiceTest, OneAnswerCoversTheTimeOnline) {
        RecordingChoice choice;
        choice.Update(true,owner,start);
        EXPECT_TRUE(choice.Unanswered());
        EXPECT_FALSE(choice.Records());
        choice.Decline();
        choice.Update(false,"",start+second);
        choice.Update(true,owner,start+5*minute);
        EXPECT_FALSE(choice.Unanswered());
        EXPECT_FALSE(choice.Records());
        EXPECT_FALSE(choice.Stopped());
        choice.Start();
        choice.Update(true,owner,start+10*minute);
        EXPECT_TRUE(choice.Records());
        choice.Update(true,owner,start+10*minute+RecordingChoice::ShortBreakMs+1);
        EXPECT_TRUE(choice.Unanswered());
        EXPECT_FALSE(choice.Records());
    }

    TEST(RecordingChoiceTest, StaysStoppedForHoursOnline) {
        RecordingChoice choice;
        choice.Update(true,owner,start);
        choice.Stop();
        for (long long at=start;at<start+5*60*minute;at+=second) choice.Update(true,owner,at);
        EXPECT_TRUE(choice.Stopped());
    }

    TEST(RecordingChoiceTest, AShortBreakIsTheSameTimeOnline) {
        RecordingChoice choice;
        choice.Update(true,owner,start);
        choice.Stop();
        // Signed out or disconnected, so the owner may be unknown.
        choice.Update(false,"",start+minute);
        EXPECT_TRUE(choice.Stopped());
        choice.Update(true,owner,start+RecordingChoice::ShortBreakMs);
        EXPECT_TRUE(choice.Stopped());
    }

    TEST(RecordingChoiceTest, ALongerBreakStartsANewTimeOnline) {
        RecordingChoice choice;
        choice.Update(true,owner,start);
        choice.Stop();
        // Time offline counts from the last moment online, not from the last call.
        for (long long at=start+second;at<=start+RecordingChoice::ShortBreakMs;at+=second) choice.Update(false,owner,at);
        choice.Update(true,owner,start+RecordingChoice::ShortBreakMs+1);
        EXPECT_FALSE(choice.Stopped());
    }

    TEST(RecordingChoiceTest, SigningOutWhileConnectedIsNotABreak) {
        RecordingChoice choice;
        choice.Update(true,owner,start);
        choice.Stop();
        for (long long at=start;at<start+60*minute;at+=second) choice.Update(true,"",at);
        choice.Update(true,owner,start+60*minute);
        EXPECT_TRUE(choice.Stopped());
        choice.Update(true,"",start+61*minute);
        choice.Update(true,other,start+62*minute);
        EXPECT_FALSE(choice.Stopped());
    }

    TEST(RecordingChoiceTest, ADiscardStopsOnlyTheSessionItIsAbout) {
        RecordingChoice choice;
        choice.Update(true,owner,start);
        choice.Discarded(false,owner);
        EXPECT_FALSE(choice.Stopped());
        choice.Discarded(true,other);
        EXPECT_FALSE(choice.Stopped());
        // Also while signed out for a moment.
        choice.Update(true,"",start+second);
        choice.Discarded(true,owner);
        choice.Update(true,owner,start+2*second);
        EXPECT_TRUE(choice.Stopped());
    }

    TEST(RecordingChoiceTest, DoesNotApplyToAnotherController) {
        RecordingChoice choice;
        choice.Update(true,owner,start);
        choice.Stop();
        choice.Update(true,other,start+second);
        EXPECT_FALSE(choice.Stopped());
    }
}
