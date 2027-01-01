#include <gtest/gtest.h>
#include "recordings/RecordingChoice.h"
#include "recordings/RecordingQuestion.h"

namespace FlightStrips::recordings {
    namespace {
        using Kind=RecordingQuestion::Kind;
        constexpr long long second=1000, minute=60*second, hour=60*minute, begin=1'800'000'000'000;

        SessionSummary Session(const std::string& id,long long from,long long to) {
            return {"1234567",id,"EKCH_A_TWR",from,to,to};
        }
        std::vector<std::string> Ids(const std::vector<SessionSummary>& sessions) {
            std::vector<std::string> ids;
            for (const auto& session : sessions) ids.push_back(session.recordingId);
            return ids;
        }
        using List=std::vector<std::string>;

        // A controller's evening, in which the caller changes one thing at a time.
        struct Evening {
            RecordingQuestions questions;
            RecordingQuestions::Situation now{true,std::nullopt,{},{},0};
            void Wait(long long ms) {now.nowMs+=ms;questions.Update(now);}
            void Start(const std::string& id,bool undecided=true,long long from=begin+1000*hour) {
                now.offline=false;now.running={id,undecided,from};
            }
            // And the server answered that the session is unsaved.
            void Connect(const std::string& id) {Start(id);now.confirmed=id;Wait(0);}
            void Answer() {questions.Answered();if (now.running) now.running->undecided=false;}
            void Disconnect(const std::string& id,long long from,long long to) {
                now.running.reset();now.offline=true;
                now.ended.push_back(Session(id,from,to));
                Wait(0);
            }
            [[nodiscard]] bool Asks(Kind kind) const {return questions.Current() && questions.Current()->kind==kind;}
            [[nodiscard]] List Sessions() const {return questions.Current() ? Ids(questions.Current()->sessions) : List{};}
        };
    }

    TEST(RecordingQuestionTest, AsksWhetherToRecordUntilAnswered) {
        Evening evening;
        evening.Start("tower");
        evening.Wait(0);
        EXPECT_FALSE(evening.questions.Current()); // The server has not answered yet.
        evening.now.confirmed="tower";
        EXPECT_TRUE(evening.questions.Update(evening.now));
        EXPECT_TRUE(evening.Asks(Kind::Record));
        evening.now.nowMs+=2*hour;
        EXPECT_FALSE(evening.questions.Update(evening.now));
        EXPECT_TRUE(evening.Asks(Kind::Record));
        evening.Answer();
        EXPECT_FALSE(evening.questions.Current());
        evening.Wait(hour);
        EXPECT_FALSE(evening.questions.Current());
    }

    TEST(RecordingQuestionTest, AnAnswerAboutTheLastSessionSaysNothingAboutTheNext) {
        Evening evening;
        evening.Connect("first");
        evening.Disconnect("first",begin,begin+hour);
        evening.Wait(20*minute);
        ASSERT_TRUE(evening.Asks(Kind::Save));
        // Connected again, with the server's answer still about the first.
        evening.Start("second");
        for (int i=0;i<10;++i) {
            evening.Wait(second);
            EXPECT_FALSE(evening.questions.Current());
        }
        evening.now.confirmed="second";
        evening.Wait(second);
        EXPECT_TRUE(evening.Asks(Kind::Record));
    }

    TEST(RecordingQuestionTest, WithdrawsTheQuestionOnceItIsDecidedElsewhere) {
        Evening evening;
        evening.Connect("tower");
        ASSERT_TRUE(evening.Asks(Kind::Record));
        evening.now.running->undecided=false;
        EXPECT_TRUE(evening.questions.Update(evening.now));
        EXPECT_FALSE(evening.questions.Current());
    }

    TEST(RecordingQuestionTest, AsksToSaveShortlyAfterTheSessionEnded) {
        Evening evening;
        evening.Connect("tower");
        evening.Disconnect("tower",begin,begin+hour);
        EXPECT_FALSE(evening.questions.Current());
        evening.Wait(RecordingQuestions::EndedForMs-1);
        EXPECT_FALSE(evening.questions.Current());
        evening.Wait(1);
        EXPECT_TRUE(evening.Asks(Kind::Save));
        EXPECT_EQ(evening.Sessions(),List{"tower"});
    }

    TEST(RecordingQuestionTest, ComingBackSoonWithdrawsItAndTheEndAsksAboutAll) {
        Evening evening;
        evening.Connect("tower");
        evening.Disconnect("tower",begin,begin+hour);
        evening.Wait(minute);
        ASSERT_TRUE(evening.Asks(Kind::Save));
        evening.Start("approach",false);
        evening.Wait(second);
        EXPECT_FALSE(evening.questions.Current());
        evening.Disconnect("approach",begin+hour+minute,begin+2*hour);
        evening.Wait(minute);
        EXPECT_EQ(evening.Sessions(),(List{"tower","approach"}));
    }

    TEST(RecordingQuestionTest, AWithdrawnQuestionLeavesTimeBeforeTheNext) {
        Evening evening;
        evening.now.ended={Session("old",begin,begin+hour)};
        evening.Wait(0);
        ASSERT_TRUE(evening.Asks(Kind::Save));
        evening.Connect("new");
        EXPECT_FALSE(evening.questions.Current());
        evening.Wait(RecordingQuestions::PauseMs-1);
        EXPECT_FALSE(evening.questions.Current());
        evening.Wait(1);
        EXPECT_TRUE(evening.Asks(Kind::Record));
    }

    TEST(RecordingQuestionTest, LeavesOutWhatTheQuestionDidNotMention) {
        const std::vector sessions{Session("ground",begin,begin+hour),Session("tower",begin+hour+minute,begin+2*hour)};
        const auto running=begin+2*hour+minute;
        EXPECT_EQ(Ids(EarlierInTimeOnline(sessions,running)),(List{"ground","tower"}));
        EXPECT_EQ(Ids(EarlierInTimeOnline(sessions,running,begin)),(List{"ground","tower"}));
        EXPECT_EQ(Ids(EarlierInTimeOnline(sessions,running,begin+1)),List{"tower"});
        EXPECT_TRUE(EarlierInTimeOnline(sessions,running,running).empty());
    }

    TEST(RecordingQuestionTest, AsksAboutTheSessionsBeforeTheRunningOneWithIt) {
        Evening evening;
        evening.now.ended={Session("yesterday",begin-20*hour,begin-18*hour)};
        evening.Start("approach",true,begin+hour+5*minute);
        evening.now.confirmed="approach";
        evening.Wait(0);
        ASSERT_TRUE(evening.Asks(Kind::Record));
        EXPECT_TRUE(evening.Sessions().empty());
        // The server confirms the one just before it later. What is asked
        // changes, so a click meant for the first question must not count.
        const int first=evening.questions.Current()->number;
        evening.now.ended.push_back(Session("tower",begin,begin+hour));
        evening.Wait(second);
        EXPECT_FALSE(evening.questions.Current());
        evening.Wait(RecordingQuestions::PauseMs);
        ASSERT_TRUE(evening.Asks(Kind::Record));
        EXPECT_EQ(evening.Sessions(),List{"tower"});
        EXPECT_NE(evening.questions.Current()->number,first);
    }

    TEST(RecordingQuestionTest, NeverAsksAboutEarlierSessionsWhileControlling) {
        Evening evening;
        evening.now.ended={Session("morning",begin,begin+hour)};
        evening.Connect("evening");
        EXPECT_TRUE(evening.Asks(Kind::Record));
        evening.Answer();
        evening.Wait(3*hour);
        EXPECT_FALSE(evening.questions.Current());
        evening.Disconnect("evening",begin+5*hour,begin+8*hour);
        evening.Wait(minute);
        EXPECT_EQ(evening.Sessions(),List{"evening"});
        evening.questions.Answered();
        evening.now.ended.pop_back();
        evening.Wait(0);
        // Not in the same moment: a double click would answer both.
        EXPECT_FALSE(evening.questions.Current());
        evening.Wait(RecordingQuestions::PauseMs);
        EXPECT_EQ(evening.Sessions(),List{"morning"});
    }

    TEST(RecordingQuestionTest, AReplacedQuestionGoesAwayFirstAndKeepsItsNumber) {
        Evening evening;
        evening.now.ended={Session("old",begin,begin+hour)};
        evening.Wait(0);
        ASSERT_EQ(evening.Sessions(),List{"old"});
        const auto number=evening.questions.Current()->number;
        // The server confirmed a newer one later. A click meant for the old one
        // must not discard it.
        evening.now.ended.push_back(Session("new",begin+5*hour,begin+6*hour));
        EXPECT_TRUE(evening.questions.Update(evening.now));
        EXPECT_FALSE(evening.questions.Current());
        evening.Wait(RecordingQuestions::PauseMs-1);
        EXPECT_FALSE(evening.questions.Current());
        evening.Wait(1);
        EXPECT_EQ(evening.Sessions(),List{"new"});
        EXPECT_NE(evening.questions.Current()->number,number);
        EXPECT_FALSE(evening.questions.Update(evening.now));
    }

    TEST(RecordingQuestionTest, AsksAtTheNextStartNewestFirst) {
        Evening evening;
        evening.now.ended={Session("yesterday",begin,begin+hour),Session("b",begin+25*hour,begin+26*hour),Session("a",begin+24*hour,begin+25*hour)};
        evening.Wait(0);
        EXPECT_EQ(evening.Sessions(),(List{"a","b"}));
        evening.questions.Answered();
        evening.now.ended.resize(1);
        evening.Wait(0);
        EXPECT_FALSE(evening.questions.Current());
        evening.Wait(RecordingQuestions::PauseMs);
        EXPECT_EQ(evening.Sessions(),List{"yesterday"});
    }

    TEST(RecordingQuestionTest, LaterMeansNotAgainUnlessTheTimeOnlineContinued) {
        Evening evening;
        evening.Connect("first");
        evening.Disconnect("first",begin,begin+hour);
        evening.Wait(minute);
        evening.questions.Later();
        EXPECT_FALSE(evening.questions.Current());
        evening.Wait(hour);
        EXPECT_FALSE(evening.questions.Current());
        evening.Disconnect("second",begin+hour+5*minute,begin+2*hour);
        evening.Wait(minute);
        EXPECT_EQ(evening.Sessions(),(List{"first","second"}));
        // A new plugin start asks again.
        RecordingQuestions restarted;
        restarted.Update(evening.now);
        ASSERT_TRUE(restarted.Current());
        EXPECT_EQ(restarted.Current()->sessions.size(),2U);
    }

    TEST(RecordingQuestionTest, AsksNothingWhereNothingIsRecorded) {
        Evening evening;
        evening.now.ended={Session("earlier",begin,begin+hour)};
        // Online as an observer, on a proxy instance, in SWEATBOX or in playback.
        evening.now.offline=false;
        evening.Wait(hour);
        EXPECT_FALSE(evening.questions.Current());
        evening.now.offline=true;
        evening.Wait(0);
        EXPECT_TRUE(evening.Asks(Kind::Save));
    }

    TEST(RecordingQuestionTest, FindsWhatTheRunningSessionContinues) {
        const auto pause=RecordingChoice::ShortBreakMs;
        const std::vector ended{Session("c",begin+2*hour,begin+3*hour),Session("a",begin,begin+hour-pause-1),Session("b",begin+hour,begin+2*hour-pause)};
        EXPECT_EQ(Ids(EarlierInTimeOnline(ended,begin+3*hour+pause)),(List{"b","c"}));
        EXPECT_TRUE(EarlierInTimeOnline(ended,begin+3*hour+pause+1).empty());
        EXPECT_TRUE(EarlierInTimeOnline({},begin).empty());
    }
}
