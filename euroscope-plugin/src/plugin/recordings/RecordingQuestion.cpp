#include "RecordingQuestion.h"
#include "RecordingChoice.h"
#include <algorithm>

namespace FlightStrips::recordings {
    namespace {
        long long EndOf(const SessionSummary& session) {return session.endedAt.value_or(session.capturedThrough);}
        void SortByStart(std::vector<SessionSummary>& sessions) {
            std::sort(sessions.begin(),sessions.end(),[](const auto& left,const auto& right) {return left.startedAt<right.startedAt;});
        }
        // Takes the sessions that lead up to `next` off the end, oldest first.
        std::vector<SessionSummary> TakeContinued(std::vector<SessionSummary>& sorted,long long next) {
            std::vector<SessionSummary> taken;
            while (!sorted.empty() && next-EndOf(sorted.back())<=RecordingChoice::ShortBreakMs) {
                next=sorted.back().startedAt;
                taken.insert(taken.begin(),std::move(sorted.back()));
                sorted.pop_back();
            }
            return taken;
        }
        bool SameSessions(const std::optional<RecordingQuestion>& left,const std::optional<RecordingQuestion>& right) {
            if (!left || !right) return left.has_value()==right.has_value();
            return left->kind==right->kind && std::equal(left->sessions.begin(),left->sessions.end(),
                right->sessions.begin(),right->sessions.end(),
                [](const auto& a,const auto& b) {return a.recordingId==b.recordingId;});
        }
    }
    std::vector<SessionSummary> EarlierInTimeOnline(std::vector<SessionSummary> ended,long long runningSince,long long from) {
        std::erase_if(ended,[from](const auto& session) {return session.startedAt<from;});
        SortByStart(ended);
        return TakeContinued(ended,runningSince);
    }
    std::optional<RecordingQuestion> RecordingQuestions::Next(const Situation& situation) const {
        if (situation.nowMs<pauseUntil) return std::nullopt;
        if (const auto& running=situation.running) {
            // Nothing else while controlling: it would be in the way.
            if (!running->undecided || running->id!=situation.confirmed) return std::nullopt;
            return RecordingQuestion{RecordingQuestion::Kind::Record,EarlierInTimeOnline(situation.ended,running->startedAt),0};
        }
        if (!situation.offline || (lastRunning && situation.nowMs-*lastRunning<EndedForMs)) return std::nullopt;
        auto ended=situation.ended;
        SortByStart(ended);
        while (!ended.empty()) {
            auto sessions=TakeContinued(ended,EndOf(ended.back()));
            if (!std::all_of(sessions.begin(),sessions.end(),[this](const auto& session) {return postponed.contains(session.recordingId);}))
                return RecordingQuestion{RecordingQuestion::Kind::Save,std::move(sessions),0};
        }
        return std::nullopt;
    }
    bool RecordingQuestions::Update(const Situation& situation) {
        now=situation.nowMs;
        if (situation.running) lastRunning=now;
        auto next=Next(situation);
        if (SameSessions(question,next)) return false;
        if (question) {
            pauseUntil=now+PauseMs;
            next.reset();
        }
        question=std::move(next);
        if (question) question->number=++asked;
        return true;
    }
    void RecordingQuestions::Answered() {
        question.reset();
        pauseUntil=now+PauseMs;
    }
    void RecordingQuestions::Later() {
        if (question) for (const auto& session : question->sessions) postponed.insert(session.recordingId);
        Answered();
    }
}
