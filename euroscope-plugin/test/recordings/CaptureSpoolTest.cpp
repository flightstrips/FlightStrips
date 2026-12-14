#include "recordings/CaptureSpool.h"
#include <chrono>
#include <fstream>
#include <iostream>
#include <stdexcept>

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
        std::filesystem::remove_all(root);
        std::cout << "recording spool durability, retry, owner isolation and crash recovery passed\n";
        return 0;
    } catch (const std::exception& error) {
        std::cerr << error.what() << '\n';
        std::filesystem::remove_all(root);
        return 1;
    }
}
