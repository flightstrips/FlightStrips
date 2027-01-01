#include <gtest/gtest.h>
#include "recordings/RetrySchedule.h"
#include "recordings/UnsavedSessions.h"
#include <atomic>
#include <chrono>
#include <fstream>
#ifdef _WIN32
#include <Windows.h>
#endif

namespace FlightStrips::recordings {
    namespace {
        using nlohmann::json;
        const std::string owner="1234567";

        class UnsavedSessionsTest : public ::testing::Test {
        protected:
            void SetUp() override {
                root=std::filesystem::temp_directory_path()/("flightstrips-unsaved-test-"+
                    std::to_string(std::chrono::steady_clock::now().time_since_epoch().count()));
            }
            void TearDown() override {std::error_code ignored;std::filesystem::remove_all(root,ignored);}

            std::filesystem::path root;
            CaptureSpool Unsaved() const {return CaptureSpool(root/"unsaved");}
            CaptureSpool Uploads() const {return CaptureSpool(root/"uploads");}
            std::filesystem::path Folder(const std::string& id) const {return root/"unsaved"/owner/id;}

            static json Batch(long long at,bool end) {
                auto batch=json{{"scope","LIVE"},{"startedAt",1000},{"capturedThrough",at},{"controllerCallsign","EKCH_A_APP"},
                    {"events",json::array({{{"time",at},{"type","disconnect"},{"callsign","SAS123"},{"data",json::object()}}})}};
                if (end) batch["endedAt"]=at;
                return batch;
            }
            static void Write(const CaptureSpool& spool,const std::string& id,int batches,bool end=true) {
                for (int i=0;i<batches;++i) spool.Persist(owner,id,i,Batch(1000+i*10,end && i==batches-1));
            }

            // A server that remembers what it was told and asked.
            std::map<std::string,json> reported;
            std::map<std::string,std::string> answers;
            json listed=json::array();
            std::vector<std::string> discarded;
            bool reachable=true;
            int requests=0;
            UnsavedSessions::Server Server() {
                return {[this](const std::string& id,const json& session) -> std::optional<json> {
                    ++requests;
                    if (!reachable) return std::nullopt;
                    reported[id]=session;
                    return json{{"status",answers.contains(id) ? answers[id] : "unsaved"}};
                },[this]() -> std::optional<json> {
                    ++requests;
                    if (!reachable) return std::nullopt;
                    return json{{"sessions",listed}};
                },[this](const std::string& id) {
                    ++requests;
                    if (!reachable) return SessionStatus::Unknown;
                    discarded.push_back(id);
                    return answers.contains(id) && answers[id]=="saved" ? SessionStatus::Save : SessionStatus::Discarded;
                }};
            }
            static json Listed(const std::string& id,bool save,bool ended=true) {
                return {{"id",id},{"endedAt",ended ? json(1020) : json(nullptr)},{"saveRequested",save}};
            }
        };
    }

    TEST_F(UnsavedSessionsTest, ReportsSessionsWithoutTheirRadarAndKeepsThem) {
        const auto unsaved=Unsaved(),uploads=Uploads();
        Write(unsaved,"ended",3);
        UnsavedSessions sessions(unsaved,uploads);
        const SessionSummary running{owner,"running","EKCH_A_APP",5000,6000,std::nullopt};
        EXPECT_EQ(sessions.Sync(owner,running,0,false,Server()),SessionStatus::Keep);
        EXPECT_EQ(reported.at("running"),(json{{"scope","LIVE"},{"controllerCallsign","EKCH_A_APP"},{"startedAt",5000},{"capturedThrough",6000}}));
        EXPECT_EQ(reported.at("ended"),(json{{"scope","LIVE"},{"controllerCallsign","EKCH_A_APP"},{"startedAt",1000},{"capturedThrough",1020},{"endedAt",1020}}));
        EXPECT_EQ(unsaved.Pending(owner).size(),3U);
        EXPECT_TRUE(uploads.Pending(owner).empty());
    }

    TEST_F(UnsavedSessionsTest, UploadsAnEndedSessionFromItsStartOnceSaved) {
        const auto unsaved=Unsaved(),uploads=Uploads();
        Write(unsaved,"web",3);Write(unsaved,"gone",2);Write(unsaved,"kept",2);Write(unsaved,"started",2);
        listed=json::array({Listed("web",true),Listed("kept",false)});
        answers={{"gone","discarded"},{"started","saved"}};
        UnsavedSessions sessions(unsaved,uploads);
        EXPECT_EQ(sessions.Sync(owner,std::nullopt,0,false,Server()),SessionStatus::Unknown);
        EXPECT_FALSE(reported.contains("web"));
        EXPECT_FALSE(reported.contains("kept"));
        const auto pending=uploads.Pending(owner);
        ASSERT_EQ(pending.size(),5U);
        EXPECT_EQ(pending[2].recordingId,"web");
        EXPECT_EQ(pending[2].sequence,0);
        EXPECT_EQ(pending[4].batch,Batch(1020,true));
        EXPECT_EQ(unsaved.SessionIds(owner),std::vector<std::string>{"kept"});
    }

    TEST_F(UnsavedSessionsTest, KeepsEverythingWithoutAUsableAnswer) {
        const auto unsaved=Unsaved(),uploads=Uploads();
        Write(unsaved,"ended",2);
        UnsavedSessions sessions(unsaved,uploads);
        const SessionSummary running{owner,"running","EKCH_A_APP",5000,6000,std::nullopt};
        reachable=false;
        EXPECT_EQ(sessions.Sync(owner,running,0,true,Server()),SessionStatus::Unknown);
        reachable=true;answers={{"running","later"},{"ended","later"}};
        EXPECT_EQ(sessions.Sync(owner,running,0,true,Server()),SessionStatus::Unknown);
        const UnsavedSessions::Server odd{[](const std::string&,const json&) {return std::optional<json>(json::array());},
            [] {return std::optional<json>(json{{"sessions",json::array({1,{{"id",7}},{{"id","ended"},{"endedAt",1},{"saveRequested","yes"}}})}});},
            [](const std::string&) {return SessionStatus::Unknown;}};
        EXPECT_EQ(sessions.Sync(owner,running,0,true,odd),SessionStatus::Unknown);
        EXPECT_EQ(unsaved.Pending(owner).size(),2U);
        EXPECT_TRUE(uploads.Pending(owner).empty());
    }

    TEST_F(UnsavedSessionsTest, LeavesTheRunningSessionsFilesToItsWriter) {
        const auto unsaved=Unsaved(),uploads=Uploads();
        Write(unsaved,"running",2,false);
        // Just ended here, but its last batch is not written yet.
        Write(unsaved,"closing",2,false);
        answers={{"running","save"},{"closing","save"}};
        UnsavedSessions sessions(unsaved,uploads);
        const SessionSummary running{owner,"running","EKCH_A_APP",1000,1010,std::nullopt};
        EXPECT_EQ(sessions.Sync(owner,running,0,false,Server()),SessionStatus::Save);
        answers["running"]="discarded";
        EXPECT_EQ(sessions.Sync(owner,running,0,true,Server()),SessionStatus::Discarded);
        EXPECT_EQ(unsaved.Pending(owner).size(),4U);
        EXPECT_FALSE(reported.contains("closing"));
        unsaved.Persist(owner,"closing",2,Batch(1020,true));
        sessions.Sync(owner,running,0,true,Server());
        EXPECT_EQ(uploads.Pending(owner).size(),3U);
    }

    TEST_F(UnsavedSessionsTest, AsksAtIntervalsAndAtOnceWhenTheSessionChanges) {
        const auto unsaved=Unsaved(),uploads=Uploads();
        UnsavedSessions sessions(unsaved,uploads);
        const SessionSummary first{owner,"first","EKCH_A_APP",1000,1010,std::nullopt},second{owner,"second","EKCH_A_APP",2000,2010,std::nullopt};
        sessions.Sync(owner,first,0,false,Server());
        sessions.Sync(owner,first,UnsavedSessions::IntervalMs-1,false,Server());
        EXPECT_EQ(requests,1);
        sessions.Sync(owner,first,UnsavedSessions::IntervalMs,false,Server());
        EXPECT_EQ(requests,2);
        sessions.Sync(owner,second,UnsavedSessions::IntervalMs+1,false,Server());
        EXPECT_EQ(requests,3);
        // The owner changes before their own session starts.
        sessions.Sync("7654321",std::nullopt,UnsavedSessions::IntervalMs+2,false,Server());
        EXPECT_EQ(requests,3);
        const SessionSummary theirs{"7654321","theirs","EKCH_A_APP",3000,3010,std::nullopt};
        sessions.Sync("7654321",theirs,UnsavedSessions::IntervalMs+3,false,Server());
        EXPECT_EQ(requests,4);
    }

    TEST_F(UnsavedSessionsTest, ACrashedSessionCanStillBeSaved) {
        const auto unsaved=Unsaved(),uploads=Uploads();
        Write(unsaved,"crashed",2,false);
        unsaved.RecoverInterrupted();
        answers={{"crashed","save"}};
        UnsavedSessions(unsaved,uploads).Sync(owner,std::nullopt,0,false,Server());
        const auto pending=uploads.Pending(owner);
        ASSERT_EQ(pending.size(),3U);
        EXPECT_TRUE(pending[2].batch.value("interrupted",false));
    }

    TEST_F(UnsavedSessionsTest, SavingARunningSessionContinuesItsSequence) {
        const auto unsaved=Unsaved(),uploads=Uploads();
        Write(unsaved,"running",2,false);
        EXPECT_TRUE(unsaved.MoveTo(uploads,owner,"running"));
        uploads.Persist(owner,"running",2,Batch(1020,false));
        EXPECT_FALSE(unsaved.MoveTo(uploads,owner,"running"));
        EXPECT_TRUE(unsaved.SessionIds(owner).empty());
        const auto pending=uploads.Pending(owner);
        ASSERT_EQ(pending.size(),3U);
        for (int i=0;i<3;++i) EXPECT_EQ(pending[i].sequence,i);
    }

    TEST_F(UnsavedSessionsTest, FinishesAnInterruptedMove) {
        const auto unsaved=Unsaved(),uploads=Uploads();
        Write(unsaved,"session",3);
        Write(uploads,"session",1,false);
        EXPECT_TRUE(unsaved.MoveTo(uploads,owner,"session"));
        EXPECT_FALSE(std::filesystem::exists(Folder("session")));
        EXPECT_EQ(uploads.Pending(owner).size(),3U);
    }

    TEST_F(UnsavedSessionsTest, RemovesQuarantinedRadarWithItsSession) {
        const auto unsaved=Unsaved();
        Write(unsaved,"gone",3);Write(unsaved,"kept",3);
        for (const auto* id : {"gone","kept"}) unsaved.Quarantine(Folder(id)/"000000000001.json");
        unsaved.Remove(owner,"gone");
        EXPECT_EQ(unsaved.SessionIds(owner),std::vector<std::string>{"kept"});
        const std::filesystem::directory_iterator quarantine(root/"unsaved"/"quarantine");
        EXPECT_EQ(std::distance(begin(quarantine),end(quarantine)),1);
        EXPECT_THROW(unsaved.Remove(owner,".."),std::invalid_argument);
        EXPECT_THROW(unsaved.MoveTo(Uploads(),"..","kept"),std::invalid_argument);
    }

    TEST_F(UnsavedSessionsTest, DeletesEveryonesOldSessionsByTheirOwnTimes) {
        const auto unsaved=Unsaved();
        const auto now=std::chrono::duration_cast<std::chrono::milliseconds>(std::chrono::system_clock::now().time_since_epoch()).count();
        const auto age=[](const std::filesystem::path& folder,int hours) {
            for (const auto& file : std::filesystem::directory_iterator(folder))
                std::filesystem::last_write_time(file.path(),std::filesystem::file_time_type::clock::now()-std::chrono::hours(hours));
        };
        EXPECT_EQ(unsaved.RemoveOlderThan(now),0U);
        Write(unsaved,"old",2);
        unsaved.Persist("7654321","theirs",0,Batch(1000,true));
        unsaved.Persist("7654321","damaged",0,Batch(1000,true));
        // Recent, though written while this computer's clock was far behind.
        unsaved.Persist(owner,"recent",0,Batch(now-1000,true));
        {std::ofstream damaged(root/"unsaved"/"7654321"/"damaged"/"000000000000.json",std::ios::trunc);damaged<<"{";}
        age(Folder("recent"),9000);age(root/"unsaved"/"7654321"/"damaged",3);
        unsaved.Persist("7654321","aside",0,Batch(now,true));
        unsaved.Persist("7654321","aside",1,Batch(now,true));
        unsaved.Quarantine(root/"unsaved"/"7654321"/"aside"/"000000000000.json");
        age(root/"unsaved"/"quarantine",3);
        const std::atomic_bool stop=true;
        unsaved.RemoveOlderThan(now,&stop);
        EXPECT_EQ(unsaved.SessionIds(owner).size(),2U);
        EXPECT_EQ(unsaved.RemoveOlderThan(now-2*60*60*1000),0U);
        EXPECT_EQ(unsaved.SessionIds(owner),std::vector<std::string>{"recent"});
        EXPECT_EQ(unsaved.SessionIds("7654321"),std::vector<std::string>{"aside"});
        EXPECT_TRUE(std::filesystem::is_empty(root/"unsaved"/"quarantine"));
    }

    TEST_F(UnsavedSessionsTest, NeverRegistersARunningSessionForThePreviousAccount) {
        const auto unsaved=Unsaved(),uploads=Uploads();
        unsaved.Persist("7654321","theirs",0,Batch(1000,false));
        UnsavedSessions sessions(unsaved,uploads);
        const SessionSummary theirs{"7654321","theirs","EKCH_A_APP",1000,1010,std::nullopt};
        EXPECT_EQ(sessions.Sync(owner,theirs,0,true,Server()),SessionStatus::Unknown);
        EXPECT_TRUE(reported.empty());
        EXPECT_EQ(sessions.Sync("7654321",theirs,1,false,Server()),SessionStatus::Keep);
        EXPECT_TRUE(reported.contains("theirs"));
    }

    TEST_F(UnsavedSessionsTest, RemembersThatASessionWasSavedUntilItCanBeMoved) {
        const auto unsaved=Unsaved(),uploads=Uploads();
        Write(unsaved,"saved",2,false);
        unsaved.MarkSaved(owner,"saved");
        unsaved.MarkSaved(owner,"missing");
        EXPECT_EQ(unsaved.SessionIds(owner),std::vector<std::string>{"saved"});
        // The move failed and the plugin closed. Later, without a server:
        const auto restarted=Unsaved();
        restarted.RecoverInterrupted();
        reachable=false;
        UnsavedSessions(restarted,uploads).Sync(owner,std::nullopt,0,false,Server());
        EXPECT_EQ(uploads.Pending(owner).size(),3U);
        EXPECT_TRUE(restarted.SessionIds(owner).empty());
        EXPECT_FALSE(uploads.IsMarkedSaved(owner,"saved"));
    }

    TEST_F(UnsavedSessionsTest, ADiscardIsCarriedOutOnceTheServerCanBeReached) {
        const auto unsaved=Unsaved(),uploads=Uploads();
        Write(unsaved,"gone",2);Write(unsaved,"kept",2);
        unsaved.MarkDiscarded(owner,"gone");
        unsaved.MarkDiscarded(owner,"missing");
        std::vector<std::string> audio;
        const auto removeAudio=[&audio](const std::string& controller,const std::string& id) {audio.push_back(controller+"/"+id);};
        reachable=false;
        {
            UnsavedSessions sessions(unsaved,uploads,removeAudio);
            sessions.Sync(owner,std::nullopt,0,false,Server());
            EXPECT_EQ(unsaved.SessionIds(owner).size(),2U);
            EXPECT_TRUE(sessions.Undecided().empty());
        }
        // EuroScope was restarted.
        reachable=true;
        UnsavedSessions sessions(unsaved,uploads,removeAudio);
        sessions.Sync(owner,std::nullopt,0,false,Server());
        EXPECT_EQ(discarded,std::vector<std::string>{"gone"});
        EXPECT_FALSE(reported.contains("gone"));
        EXPECT_EQ(audio.back(),owner+"/gone");
        EXPECT_EQ(unsaved.SessionIds(owner),std::vector<std::string>{"kept"});
        EXPECT_TRUE(uploads.Pending(owner).empty());
        ASSERT_EQ(sessions.Undecided().size(),1U);
        EXPECT_EQ(sessions.Undecided()[0].recordingId,"kept");
        EXPECT_EQ(sessions.Undecided()[0].endedAt,1010);
    }

    TEST_F(UnsavedSessionsTest, AudioThatIsInUseHoldsUpOnlyItsOwnDiscard) {
        const auto unsaved=Unsaved(),uploads=Uploads();
        Write(unsaved,"a",1);Write(unsaved,"b",1);
        for (const auto* id : {"a","b"}) unsaved.MarkDiscarded(owner,id);
        bool inUse=true;
        UnsavedSessions sessions(unsaved,uploads,[&inUse](const std::string&,const std::string& id) {
            if (inUse && id=="a") throw std::runtime_error("in use");
        });
        sessions.Sync(owner,std::nullopt,0,true,Server());
        EXPECT_EQ(unsaved.SessionIds(owner),std::vector<std::string>{"a"});
        EXPECT_TRUE(sessions.Undecided().empty());
        inUse=false;
        sessions.Sync(owner,std::nullopt,1,true,Server());
        EXPECT_TRUE(unsaved.SessionIds(owner).empty());
    }

    TEST(DiscardAnswerTest, OnlyTheApiCanSayThatNothingIsLeft) {
        EXPECT_EQ(DiscardAnswer(204,""),SessionStatus::Discarded);
        EXPECT_EQ(DiscardAnswer(404,"not found\n"),SessionStatus::Discarded);
        EXPECT_EQ(DiscardAnswer(409,"already saved\n"),SessionStatus::Save);
        // An older server, a proxy during a deployment, and no connection.
        EXPECT_EQ(DiscardAnswer(404,"404 page not found\n"),SessionStatus::Unknown);
        EXPECT_EQ(DiscardAnswer(404,"<html>Not Found</html>"),SessionStatus::Unknown);
        for (const int status : {-1,200,401,403,429,502,503}) EXPECT_EQ(DiscardAnswer(status,"not found"),SessionStatus::Unknown);
    }

    TEST_F(UnsavedSessionsTest, AMarkedRunningSessionSurvivesACrash) {
        const auto unsaved=Unsaved(),uploads=Uploads();
        Write(unsaved,"running",2,false);
        unsaved.MarkSaved(owner,"running");
        const SessionSummary running{owner,"running","EKCH_A_APP",1000,1010,std::nullopt};
        // Its files are in use, so only its writer moves it.
        UnsavedSessions(unsaved,uploads).Sync(owner,running,0,false,Server());
        EXPECT_EQ(unsaved.SessionIds(owner).size(),1U);
        unsaved.RecoverInterrupted();
        UnsavedSessions sessions(unsaved,uploads);
        sessions.Sync(owner,std::nullopt,0,false,Server());
        EXPECT_TRUE(sessions.Undecided().empty());
        EXPECT_EQ(uploads.Pending(owner).size(),3U);
    }

    TEST_F(UnsavedSessionsTest, ADeletionThatWasCutShortContinues) {
        const auto unsaved=Unsaved(),uploads=Uploads();
        Write(unsaved,"gone",3);
        unsaved.MarkDiscarded(owner,"gone");
        const std::atomic_bool stop=true;
        UnsavedSessions(unsaved,uploads,{},&stop).Sync(owner,std::nullopt,0,false,Server());
        EXPECT_TRUE(unsaved.IsMarkedDiscarded(owner,"gone"));
        // As far as it got: the first batches.
        std::filesystem::remove(Folder("gone")/"000000000000.json");
        ASSERT_TRUE(unsaved.Ended(owner,"gone"));
        UnsavedSessions(unsaved,uploads).Sync(owner,std::nullopt,0,false,Server());
        EXPECT_TRUE(unsaved.SessionIds(owner).empty());
    }

    TEST_F(UnsavedSessionsTest, ASessionThatIsARecordingAlreadyIsNotDiscarded) {
        const auto unsaved=Unsaved(),uploads=Uploads();
        Write(unsaved,"recorded",2);
        unsaved.MarkDiscarded(owner,"recorded");
        answers={{"recorded","saved"}};
        UnsavedSessions(unsaved,uploads).Sync(owner,std::nullopt,0,false,Server());
        EXPECT_EQ(uploads.Pending(owner).size(),2U);
        EXPECT_FALSE(uploads.IsMarkedDiscarded(owner,"recorded"));
    }

    TEST_F(UnsavedSessionsTest, OnlyWhatTheServerCallsUnsavedIsUndecided) {
        const auto unsaved=Unsaved(),uploads=Uploads();
        Write(unsaved,"new",2);Write(unsaved,"web",2);Write(unsaved,"known",2);
        UnsavedSessions sessions(unsaved,uploads);
        reachable=false;
        sessions.Sync(owner,std::nullopt,0,true,Server());
        EXPECT_TRUE(sessions.Undecided().empty());
        reachable=true;
        listed=json::array({Listed("web",true),Listed("known",false)});
        sessions.Sync(owner,std::nullopt,1,true,Server());
        EXPECT_EQ(sessions.Undecided().size(),2U);
        // An outage changes nothing. A decision made here does.
        reachable=false;
        sessions.Sync(owner,std::nullopt,2,true,Server());
        EXPECT_EQ(sessions.Undecided().size(),2U);
        unsaved.MarkSaved(owner,"new");
        sessions.Sync(owner,std::nullopt,3,true,Server());
        ASSERT_EQ(sessions.Undecided().size(),1U);
        EXPECT_EQ(sessions.Undecided()[0].recordingId,"known");
    }

    TEST_F(UnsavedSessionsTest, SavedBatchesGoToTheUploadQueue) {
        const auto unsaved=Unsaved(),uploads=Uploads();
        Write(unsaved,"held",2,false);
        EXPECT_TRUE(PersistSaved(unsaved,uploads,{{},owner,"held",2,1020,Batch(1020,false)}));
        EXPECT_TRUE(PersistSaved(unsaved,uploads,{{},owner,"never-held",0,1000,Batch(1000,false)}));
        EXPECT_TRUE(unsaved.SessionIds(owner).empty());
        EXPECT_EQ(uploads.Pending(owner).size(),4U);
        EXPECT_EQ(uploads.Pending(owner,nullptr,{},{"held"}).size(),1U);
    }

    TEST_F(UnsavedSessionsTest, ASaveThatCannotBeMarkedKeepsTheSessionTogether) {
        const auto unsaved=Unsaved(),uploads=Uploads();
        Write(unsaved,"held",2,false);
        std::filesystem::create_directory(Folder("held")/"saved"); // In the marker's place.
        EXPECT_THROW(unsaved.MarkSaved(owner,"held"),std::exception);
        EXPECT_TRUE(PersistSaved(unsaved,uploads,{{},owner,"held",2,1020,Batch(1020,false)}));
        EXPECT_EQ(uploads.Pending(owner).size(),3U);
        EXPECT_TRUE(unsaved.SessionIds(owner).empty());
    }

    TEST_F(UnsavedSessionsTest, RecoveryClosesACrashedSessionFromItsLastBatch) {
        const auto unsaved=Unsaved();
        Write(unsaved,"crashed",3,false);
        {std::ofstream damaged(Folder("crashed")/"000000000000.json",std::ios::trunc);damaged<<"{";}
        EXPECT_EQ(unsaved.RecoverInterrupted(),0U);
        ASSERT_TRUE(unsaved.Ended(owner,"crashed"));
        EXPECT_EQ(unsaved.Ended(owner,"crashed")->endedAt,1020);
        EXPECT_EQ(unsaved.Pending(owner).size(),4U);
        // Without its last batch it needs the others.
        Write(unsaved,"cut",3,false);
        {std::ofstream damaged(Folder("cut")/"000000000002.json",std::ios::trunc);damaged<<"{";}
        EXPECT_EQ(unsaved.RecoverInterrupted(),1U);
        ASSERT_TRUE(unsaved.Ended(owner,"cut"));
        EXPECT_EQ(unsaved.Ended(owner,"cut")->endedAt,1010);
    }

    TEST(RetryScheduleTest, EachRecordingWaitsLongerOnItsOwn) {
        RetrySchedule schedule;
        EXPECT_TRUE(schedule.Wait("a",0));
        EXPECT_EQ(schedule.Waiting(999),std::vector<std::string>{"a"});
        EXPECT_TRUE(schedule.Waiting(1000).empty());
        EXPECT_FALSE(schedule.Wait("a",1000));
        EXPECT_EQ(schedule.Waiting(2999),std::vector<std::string>{"a"});
        EXPECT_TRUE(schedule.Wait("b",2000));
        EXPECT_EQ(schedule.Waiting(2999),(std::vector<std::string>{"a","b"}));
        for (int i=0;i<10;++i) schedule.Wait("a",0);
        EXPECT_EQ(schedule.Waiting(59'999),std::vector<std::string>{"a"});
        EXPECT_TRUE(schedule.Waiting(60'000).empty());
        schedule.Done("a");
        EXPECT_TRUE(schedule.Wait("a",0));
    }

    TEST_F(UnsavedSessionsTest, RecoveryReadsOnlyTheEndOfFinishedSessions) {
        const auto unsaved=Unsaved();
        Write(unsaved,"finished",3);
        {std::ofstream damaged(Folder("finished")/"000000000000.json",std::ios::trunc);damaged<<"{";}
        EXPECT_EQ(unsaved.RecoverInterrupted(),0U);
        // The uploader still sets the damaged file aside once it is saved.
        std::size_t quarantined=0;
        EXPECT_EQ(unsaved.Pending(owner,&quarantined).size(),3U);
        EXPECT_EQ(quarantined,1U);
        // A write that was interrupted before its rename is still recovered.
        auto temporary=Folder("finished")/"000000000001.json.tmp";
        std::filesystem::rename(Folder("finished")/"000000000001.json",temporary);
        unsaved.RecoverInterrupted();
        EXPECT_FALSE(std::filesystem::exists(temporary));
        EXPECT_EQ(unsaved.Pending(owner).size(),3U);
    }

    TEST_F(UnsavedSessionsTest, OneBrokenSessionDoesNotKeepOthersFromRecovery) {
        const auto unsaved=Unsaved();
        for (const auto* id : {"a","b","c"}) Write(unsaved,id,1,false);
        auto broken=Batch(1000,false);broken.erase("events");
        unsaved.Persist(owner,"b",1,broken);
        const std::atomic_bool stop=true;
        EXPECT_EQ(unsaved.RecoverInterrupted(&stop),0U);
        EXPECT_FALSE(unsaved.Ended(owner,"a"));
        EXPECT_THROW(unsaved.RecoverInterrupted(),std::exception);
        EXPECT_TRUE(unsaved.Ended(owner,"a"));
        EXPECT_FALSE(unsaved.Ended(owner,"b"));
        EXPECT_TRUE(unsaved.Ended(owner,"c"));
    }

#ifndef _WIN32
    TEST_F(UnsavedSessionsTest, WhatFollowsASaveIsOnDiskEvenIfTheSessionCannotBeMoved) {
        const auto unsaved=Unsaved(),uploads=Uploads();
        Write(unsaved,"held",2,false);
        std::filesystem::create_directories(root/"uploads"/owner);
        std::filesystem::permissions(root/"uploads"/owner,std::filesystem::perms::owner_read|std::filesystem::perms::owner_exec);
        EXPECT_FALSE(PersistSaved(unsaved,uploads,{{},owner,"held",2,1020,Batch(1020,false)}));
        EXPECT_FALSE(PersistSaved(unsaved,uploads,{{},owner,"held",3,1030,Batch(1030,true)}));
        EXPECT_EQ(unsaved.Pending(owner).size(),4U);
        std::filesystem::permissions(root/"uploads"/owner,std::filesystem::perms::owner_all);
        // The plugin was closed meanwhile.
        UnsavedSessions(Unsaved(),uploads).Sync(owner,std::nullopt,0,false,Server());
        EXPECT_EQ(uploads.Pending(owner).size(),4U);
    }

    TEST_F(UnsavedSessionsTest, AnUnreadableFolderKeepsNothingElseWaiting) {
        const auto unsaved=Unsaved(),uploads=Uploads();
        Write(unsaved,"a-locked",1);Write(unsaved,"b-saved",2);
        std::filesystem::permissions(Folder("a-locked"),std::filesystem::perms::none);
        answers={{"running","save"},{"b-saved","save"}};
        const SessionSummary running{owner,"running","EKCH_A_APP",5000,6000,std::nullopt};
        EXPECT_EQ(UnsavedSessions(unsaved,uploads).Sync(owner,running,0,false,Server()),SessionStatus::Save);
        EXPECT_EQ(uploads.Pending(owner).size(),2U);
        EXPECT_EQ(unsaved.RemoveOlderThan(1),1U);
        std::filesystem::permissions(Folder("a-locked"),std::filesystem::perms::owner_all);
    }
#endif

    TEST_F(UnsavedSessionsTest, TheRecordingInProgressUploadsBeforeABacklog) {
        const auto uploads=Uploads();
        Write(uploads,"a-backlog",40);Write(uploads,"b-running",2,false);
        const auto pending=uploads.Pending(owner,nullptr,"b-running");
        ASSERT_EQ(pending.size(),CaptureSpool::MaxPending);
        EXPECT_EQ(pending[0].recordingId,"b-running");
        EXPECT_EQ(pending[1].sequence,1);
        EXPECT_EQ(pending[2].recordingId,"a-backlog");
        EXPECT_EQ(pending[2].sequence,0);
        EXPECT_EQ(uploads.Pending(owner).front().recordingId,"a-backlog");
    }

#ifdef _WIN32
    TEST_F(UnsavedSessionsTest, TriesAgainWhenAnotherProgramHoldsAFile) {
        const auto unsaved=Unsaved(),uploads=Uploads();
        Write(unsaved,"held",3);
        answers={{"held","save"}};
        UnsavedSessions sessions(unsaved,uploads);
        const auto file=CreateFileW((Folder("held")/"000000000001.json").c_str(),GENERIC_READ,0,nullptr,OPEN_EXISTING,FILE_ATTRIBUTE_NORMAL,nullptr);
        ASSERT_NE(file,INVALID_HANDLE_VALUE);
        sessions.Sync(owner,std::nullopt,0,true,Server());
        CloseHandle(file);
        sessions.Sync(owner,std::nullopt,0,true,Server());
        EXPECT_EQ(uploads.Pending(owner).size(),3U);
        EXPECT_FALSE(std::filesystem::exists(Folder("held")));
    }

    TEST_F(UnsavedSessionsTest, WhatFollowsASaveIsOnDiskEvenIfAFileIsInUse) {
        const auto unsaved=Unsaved(),uploads=Uploads();
        Write(unsaved,"held",2,false);
        const auto file=CreateFileW((Folder("held")/"000000000001.json").c_str(),GENERIC_READ,FILE_SHARE_READ|FILE_SHARE_DELETE,
            nullptr,OPEN_EXISTING,FILE_ATTRIBUTE_NORMAL,nullptr);
        ASSERT_NE(file,INVALID_HANDLE_VALUE);
        const bool moved=PersistSaved(unsaved,uploads,{{},owner,"held",2,1020,Batch(1020,false)});
        EXPECT_EQ((moved ? uploads : unsaved).Pending(owner).size(),3U);
        CloseHandle(file);
        EXPECT_TRUE(PersistSaved(unsaved,uploads,{{},owner,"held",3,1030,Batch(1030,true)}));
        EXPECT_EQ(uploads.Pending(owner).size(),4U);
        EXPECT_TRUE(unsaved.SessionIds(owner).empty());
    }

    TEST_F(UnsavedSessionsTest, LeavesAnotherRunningInstancesSessionAlone) {
        const auto unsaved=Unsaved(),uploads=Uploads();
        Write(unsaved,"theirs",2);
        // A suspended process stands in for the other EuroScope.
        wchar_t command[]=L"cmd.exe";
        STARTUPINFOW startup{};startup.cb=sizeof(startup);
        PROCESS_INFORMATION process{};
        ASSERT_TRUE(CreateProcessW(nullptr,command,nullptr,nullptr,FALSE,CREATE_SUSPENDED|CREATE_NO_WINDOW,nullptr,nullptr,&startup,&process));
        FILETIME created{},exited{},kernel{},user{};
        GetProcessTimes(process.hProcess,&created,&exited,&kernel,&user);
        const auto path=Folder("theirs")/"000000000001.json";
        json content;
        {std::ifstream in(path);in>>content;}
        content["writerProcessId"]=process.dwProcessId;
        content["writerStartedAt"]=(static_cast<std::uint64_t>(created.dwHighDateTime)<<32)|created.dwLowDateTime;
        {std::ofstream out(path,std::ios::trunc);out<<content.dump();}
        answers={{"theirs","discarded"}};
        UnsavedSessions sessions(unsaved,uploads);
        sessions.Sync(owner,std::nullopt,0,true,Server());
        const bool leftAlone=unsaved.SessionIds(owner).size()==1 && reported.empty();
        TerminateProcess(process.hProcess,0);
        WaitForSingleObject(process.hProcess,10'000);
        CloseHandle(process.hThread);CloseHandle(process.hProcess);
        EXPECT_TRUE(leftAlone);
        sessions.Sync(owner,std::nullopt,0,true,Server());
        EXPECT_TRUE(unsaved.SessionIds(owner).empty());
    }

    TEST_F(UnsavedSessionsTest, KeepsADiscardedSessionListedUntilItsQuarantinedFilesAreGone) {
        const auto unsaved=Unsaved();
        Write(unsaved,"gone",3);
        unsaved.Quarantine(Folder("gone")/"000000000001.json");
        const auto path=std::filesystem::directory_iterator(root/"unsaved"/"quarantine")->path();
        const auto file=CreateFileW(path.c_str(),GENERIC_READ,0,nullptr,OPEN_EXISTING,FILE_ATTRIBUTE_NORMAL,nullptr);
        ASSERT_NE(file,INVALID_HANDLE_VALUE);
        EXPECT_THROW(unsaved.Remove(owner,"gone"),std::filesystem::filesystem_error);
        CloseHandle(file);
        EXPECT_TRUE(unsaved.Ended(owner,"gone"));
        unsaved.Remove(owner,"gone");
        EXPECT_FALSE(std::filesystem::exists(path));
        EXPECT_TRUE(unsaved.SessionIds(owner).empty());
    }
#endif
}
