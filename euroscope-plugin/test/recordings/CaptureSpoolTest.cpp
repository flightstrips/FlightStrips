#include "recordings/CaptureSpool.h"
#include <chrono>
#include <fstream>
#include <iostream>
#include <stdexcept>
#ifdef _WIN32
#ifndef NOMINMAX
#define NOMINMAX 1
#endif
#include <Windows.h>
#endif

using FlightStrips::recordings::CaptureSpool;
using nlohmann::json;
namespace {
    void Require(bool value,const char* message) {if (!value) throw std::runtime_error(message);}
}
int main() {
    const auto root=std::filesystem::temp_directory_path()/
        ("flightstrips-spool-test-"+std::to_string(std::chrono::steady_clock::now().time_since_epoch().count()));
    try {
        CaptureSpool spool(root);
        const auto started=std::chrono::duration_cast<std::chrono::milliseconds>(std::chrono::system_clock::now().time_since_epoch()).count()-5000;
        const auto batch=json{{"scope","LIVE"},{"startedAt",started},{"controllerCallsign","EKCH_A_APP"},
            {"events",json::array({{{"time",started+1000},{"type","position"},{"callsign","SAS123"},
                {"data",{{"lat",55.6},{"lon",12.6},{"altitude",5000},{"speed",230},{"heading",180}}}}})}};
        spool.Persist("1234567","session-a",0,batch);
        auto pending=spool.Pending("1234567");
        Require(pending.size()==1,"Persisted batch missing");
        Require(pending.front().batch==batch,"Persisted data changed");
        Require(spool.Pending("7654321").empty(),"Another owner can read pending data");
        // Simulate an HTTP timeout after server commit: file stays available and
        // the next worker sends exactly the same sequence and body.
        CaptureSpool restarted(root);
        pending=restarted.Pending("1234567");
        Require(pending.size()==1 && pending[0].sequence==0 && pending[0].batch==batch,"Retry changed payload or sequence");
        restarted.Acknowledge(pending[0]);
        Require(restarted.Pending("1234567").empty(),"Acknowledged batch re-uploaded");
        // A crash with only an acknowledged checkpoint still closes the old
        // session as interrupted, even if its final event batch was empty.
        auto heartbeat=batch;heartbeat["events"]=json::array();
        restarted.Persist("1234567","session-a",1,heartbeat);
        pending=restarted.Pending("1234567");restarted.Acknowledge(pending[0]);
        CaptureSpool recovered(root);recovered.RecoverInterrupted();
        pending=recovered.Pending("1234567");
        Require(pending.size()==1 && pending[0].sequence==2,"Recovery did not continue checkpoint sequence");
        Require(pending[0].batch.at("interrupted")==true,"Recovered session is not interrupted");
        Require(pending[0].batch.at("endedAt").get<long long>()>=started+1000,"Recovery end precedes captured events");
        recovered.RecoverInterrupted();
        Require(recovered.Pending("1234567").size()==1,"Recovery is not idempotent");
        recovered.Acknowledge(pending[0]);
        recovered.RecoverInterrupted();
        Require(recovered.Pending("1234567").empty(),"Finished session was reopened");
        bool rejected=false;
        try {spool.Persist("../escape","session-a",0,batch);}catch(const std::invalid_argument&){rejected=true;}
        Require(rejected,"Unsafe owner path accepted");
        // Valid temporary writes recover; partial JSON is never uploaded.
        spool.Persist("1234567","session-b",0,batch);
        pending=spool.Pending("1234567");auto temporary=pending[0].path;temporary+=".tmp";
        std::filesystem::rename(pending[0].path,temporary);
        {std::ofstream partial(root/"1234567"/"session-b"/"partial.json.tmp");partial<<"{";}
        spool.RecoverInterrupted();
        Require(spool.Pending("1234567").size()==2,"Complete temporary write was not recovered");
        for (const auto& batch : spool.Pending("1234567")) spool.Acknowledge(batch);
        const auto quarantineCount=[&] {
            std::size_t count=0;
            if (std::filesystem::exists(root/"quarantine"))
                for (const auto& entry : std::filesystem::directory_iterator(root/"quarantine")) count+=entry.is_regular_file();
            return count;
        };
        // A file damaged by a power loss neither halts the queue nor opens a
        // gap: it is quarantined and replaced by an empty batch in sequence.
        auto withEnd=batch;withEnd["capturedThrough"]=started+1500;
        spool.Persist("1234567","session-c",0,withEnd);
        spool.Persist("1234567","session-c",1,withEnd);
        spool.Persist("1234567","session-c",2,withEnd);
        {std::ofstream damaged(root/"1234567"/"session-c"/"000000000001.json",std::ios::trunc);damaged<<"{\"owner\":";}
        std::size_t quarantined=0;
        pending=spool.Pending("1234567",&quarantined);
        Require(quarantined==1 && quarantineCount()==1,"Damaged batch was not quarantined");
        Require(pending.size()==3 && pending[1].sequence==1 && pending[1].batch.at("events").empty(),"Damaged batch left a gap");
        Require(pending[1].batch.at("startedAt")==batch.at("startedAt") && pending[1].capturedThrough==started+1500,"Placeholder lost recording metadata");
        Require(pending[0].sequence==0 && pending[2].sequence==2,"Queue order changed");
        // A batch refused for its content keeps its place without the events.
        spool.StripEvents(pending[0]);
        pending=spool.Pending("1234567");
        Require(pending[0].sequence==0 && pending[0].batch.at("events").empty() && quarantineCount()==2,"Refused events were not set aside");
        // A batch no retry can fix leaves the queue.
        spool.Quarantine(pending[2].path);
        Require(spool.Pending("1234567").size()==2 && quarantineCount()==3,"Refused batch stayed queued");
        // Recovery quarantines damaged files and still closes the session.
        {std::ofstream damaged(root/"1234567"/"session-c"/"000000000003.json",std::ios::trunc);}
        Require(spool.RecoverInterrupted()==1 && quarantineCount()==4,"Recovery did not quarantine a damaged file");
        pending=spool.Pending("1234567");
        Require(pending.back().batch.value("interrupted",false),"Recovery stopped at a damaged file");
        // The server reports a gap before batch 3: the acknowledged batch 0 is
        // requeued and the never-written batches 1 and 2 become placeholders.
        spool.Persist("2222222","session-d",0,batch);
        spool.Acknowledge(spool.Pending("2222222")[0]);
        spool.Persist("2222222","session-d",3,batch);
        pending=spool.Pending("2222222");
        Require(pending.size()==1 && pending[0].sequence==3,"Gap setup failed");
        Require(spool.FillGap(pending[0],0)==3,"Gap was not filled");
        pending=spool.Pending("2222222");
        Require(pending.size()==4 && pending[0].batch==batch && pending[1].batch.at("events").empty() &&
            pending[2].batch.at("startedAt")==batch.at("startedAt") && pending[3].sequence==3,"Gap fill changed the queue");
        Require(spool.FillGap(pending[3],1)==0,"Queued batches were replaced");
        // A replacement interrupted before its swap leaves the original batch
        // in place; recovery discards the stale temporary file.
        const auto original=pending[3].path;
        auto stale=original;stale+=".tmp";
        std::filesystem::copy_file(pending[1].path,stale); // A complete replacement for batch 3.
        spool.RecoverInterrupted();
        pending=spool.Pending("2222222");
        Require(!std::filesystem::exists(stale) && pending.size()==5 && pending[3].sequence==3 && pending[3].batch==batch,
            "Interrupted swap lost the original");
#ifdef _WIN32
        // A file locked by antivirus or a backup tool is neither quarantined
        // nor replaced: its recording waits, other recordings continue.
        spool.Persist("3333333","session-e",0,batch);
        spool.Persist("3333333","session-e",1,batch);
        spool.Persist("3333333","session-f",0,batch);
        const auto before=quarantineCount();
        const auto lockedPath=root/"3333333"/"session-e"/"000000000000.json";
        const auto handle=CreateFileW(lockedPath.c_str(),GENERIC_READ,0,nullptr,OPEN_EXISTING,FILE_ATTRIBUTE_NORMAL,nullptr);
        Require(handle!=INVALID_HANDLE_VALUE,"Could not lock a spool file");
        quarantined=0;
        pending=spool.Pending("3333333",&quarantined);
        const bool heldBack=quarantined==0 && quarantineCount()==before && pending.size()==1 && pending[0].recordingId=="session-f";
        bool persistRefused=false;
        try {spool.Persist("3333333","session-e",0,batch);} catch (const std::runtime_error&) {persistRefused=true;}
        const auto recoveredLocked=spool.RecoverInterrupted();
        CloseHandle(handle);
        Require(heldBack,"A locked file was quarantined or its recording was not held back");
        Require(persistRefused,"A locked file was replaced");
        Require(recoveredLocked==0 && quarantineCount()==before,"Recovery set aside a locked file");
        pending=spool.Pending("3333333");
        Require(pending.size()>=3 && pending[0].recordingId=="session-e" && pending[0].sequence==0 && pending[0].batch==batch &&
            pending[1].sequence==1,"The locked recording did not resume once released");
#endif
        std::filesystem::remove_all(root);
        std::cout << "recording spool durability, retry, owner isolation, quarantine, locked files, gap filling and crash recovery passed\n";
        return 0;
    } catch (const std::exception& error) {
        std::cerr << error.what() << '\n';
        std::filesystem::remove_all(root);
        return 1;
    }
}
