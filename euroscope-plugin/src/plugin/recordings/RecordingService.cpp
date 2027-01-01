#include "RecordingService.h"
#include "authentication/AuthenticationService.h"
#include "plugin/FlightStripsPlugin.h"
#include "http/Http.h"
#include "Logger.hpp"
#include <algorithm>
#include <chrono>
#include <cstdlib>
#include <random>
#include <string_view>
#include <iomanip>
#include <sstream>

namespace FlightStrips::recordings {
    namespace {
        std::string RandomId() {
            std::random_device random;
            std::ostringstream result;
            result << std::hex << std::setfill('0');
            for (int i=0;i<16;++i) {
                if (i==4||i==6||i==8||i==10) result << '-';
                unsigned int byte=random() & 255;
                if (i==6) byte=(byte & 15)|64;
                if (i==8) byte=(byte & 63)|128;
                result << std::setw(2) << byte;
            }
            return result.str();
        }
        std::string Origin(std::string url) {
            if (url.starts_with("wss://")) url.replace(0,6,"https://");
            else if (url.starts_with("ws://")) url.replace(0,5,"http://");
            if (!url.starts_with("https://") && !url.starts_with("http://localhost:") && !url.starts_with("http://127.0.0.1:"))
                return {};
            const auto slash=url.find('/',url.find("://")+3);
            if (slash!=std::string::npos) url.resize(slash);
            return url;
        }
    }
    bool CanRecordController(int connection, const ConnectionState& state, int facility) {
        // Only the primary connects directly. The SDK can change roles between
        // timer ticks, before state.connection_type is refreshed.
        return connection==CONNECTION_TYPE_DIRECT && GetEffectiveSessionName(state)=="LIVE" && facility>0;
    }

    long long RecordingService::Now() {
        return std::chrono::duration_cast<std::chrono::milliseconds>(std::chrono::system_clock::now().time_since_epoch()).count();
    }
    RecordingService::RecordingService(std::weak_ptr<FlightStripsPlugin> plugin,
        std::shared_ptr<authentication::IAuthenticationService> authentication,
        std::string websocketUrl,std::filesystem::path root,bool enabled)
        : plugin(std::move(plugin)),authentication(std::move(authentication)),spool(std::move(root)),
          apiOrigin(Origin(std::move(websocketUrl))),enabled(enabled && !apiOrigin.empty()) {
        if (this->enabled) {
            diskWorker=std::thread(&RecordingService::PersistLoop,this);
            try {uploadWorker=std::thread(&RecordingService::UploadLoop,this);}
            catch (...) {
                {const std::lock_guard lock(mutex);stopping=true;}
                changed.notify_all();diskWorker.join();throw;
            }
        }
    }
    long long RecordingService::Stamp() {
        // Monotonic within a recording and corrected to the server's clock, so
        // a time sync that steps the PC clock never reorders events or produces
        // a checkpoint before its own events.
        lastStamp=std::max({Now()+serverOffset.load(),lastStamp,startedAt});
        return lastStamp;
    }
    void RecordingService::LearnServerClock(long long serverSeconds,long long sentAt,long long receivedAt) {
        // Date has one-second resolution and is written after the handler ran,
        // so only fast round trips give a usable estimate. Skew of 2 s or less
        // counts as none, and the applied offset only moves when the estimate
        // differs from it by more than 2 s: small noise never shifts stamps.
        if (serverSeconds<=0 || receivedAt-sentAt>1000) return;
        const auto estimate=serverSeconds*1000+500-(sentAt+receivedAt)/2;
        const auto candidate=std::llabs(estimate)>2000 ? estimate : 0;
        if (std::llabs(candidate-serverOffset.load())>2000) serverOffset=candidate;
    }
    RecordingService::~RecordingService() { Stop(); }
    void RecordingService::Stop() {
        if (stopping.load()) return;
        Flush(true);
        if (enabled) {
            // EuroScope cleanup runs on its UI thread: give the final batch at
            // most two seconds to reach the server. The rest stays in the spool.
            std::unique_lock lock(mutex);
            drainRequested=true;drainDone=false;
            changed.notify_all();
            changed.wait_for(lock,std::chrono::seconds(2),[this]{return drainDone;});
        }
        // Set under the mutex, so a worker between its predicate check and its
        // wait cannot miss the notification and block shutdown.
        {const std::lock_guard lock(mutex);stopping=true;}
        changed.notify_all();
        if (diskWorker.joinable()) diskWorker.join();
        if (uploadWorker.joinable()) uploadWorker.join();
    }
    void RecordingService::ReportError(const char* message) {
        Logger::Error("{}",message);
        const std::lock_guard lock(mutex);
        workerError=message;
    }
    std::optional<RecordingSession> RecordingService::CurrentSession() const {
        if (recordingId.empty()) return std::nullopt;
        return RecordingSession{recordingId,sessionOwner,controllerCallsign,startedAt,serverOffset.load()};
    }
    void RecordingService::OnTimer(int) {
        if (!enabled || stopping.load()) return;
        const auto sdk=plugin.lock();if (!sdk) return;
        std::string token,owner,error;
        const auto authState=authentication->GetAuthenticationState();
        if (authState==authentication::AUTHENTICATED || authState==authentication::REFRESH) {
            token=authentication->GetAccessToken();
            const auto claims=authentication::AuthenticationService::GetTokenPayload(token);
            if (claims && claims->contains("vatsim/cid") && (*claims)["vatsim/cid"].is_string()) owner=(*claims)["vatsim/cid"].get<std::string>();
        }
        {
            const std::lock_guard lock(mutex);
            uploadToken=token;uploadOwner=owner;
            error=std::move(workerError);workerError.clear();
        }
        if (!error.empty()) sdk->Error(error);
        const auto me=sdk->ControllerMyself();
        const bool active=!owner.empty() && me.IsValid() &&
            CanRecordController(sdk->GetConnectionType(),sdk->GetConnectionState(),me.GetFacility());
        const std::string callsign=me.IsValid() ? me.GetCallsign() : "";
        // Measured in the recording's own (server-corrected) stamps, so a clock
        // offset cannot carry a session past the server's 48-hour limit.
        const auto recordedFor=std::max(Now()+serverOffset.load(),lastStamp)-startedAt;
        if (!recordingId.empty() && (!active || owner!=sessionOwner || callsign!=controllerCallsign || recordedFor>47LL*60*60*1000)) Flush(true);
        if (active && recordingId.empty()) {
            sessionOwner=owner;controllerCallsign=callsign;sessionToken=token;
            recordingId=RandomId();startedAt=Now()+serverOffset.load();lastStamp=startedAt;
            sequence=0;lastSweep=0;knownTargets.clear();sentPlans.clear();
            Flush(); // Register the session immediately, before the initial radar sweep.
            // Iterate the SDK target collection, independent of FlightStrips
            // membership/range/airport and with SDK handles kept on the UI thread.
            for (auto target=sdk->RadarTargetSelectFirst();target.IsValid();target=sdk->RadarTargetSelectNext(target))
                RadarTargetPositionEvent(target,false);
            for (auto plan=sdk->FlightPlanSelectFirst();plan.IsValid();plan=sdk->FlightPlanSelectNext(plan))
                FlightPlanEvent(plan);
            sdk->Information("Session recording started (radar and FlightStrips activity).");
        }
        if (!recordingId.empty() && Now()-lastSweep>=5000) {
            std::unordered_set<std::string> visible;
            for (auto target=sdk->RadarTargetSelectFirst();target.IsValid();target=sdk->RadarTargetSelectNext(target)) {
                visible.insert(target.GetCallsign());
                if (!knownTargets.contains(target.GetCallsign())) RadarTargetPositionEvent(target,false);
            }
            for (const auto& callsign : knownTargets)
                if (!visible.contains(callsign)) Add("disconnect",callsign,nlohmann::json::object());
            knownTargets=std::move(visible);lastSweep=Now();
        }
        if (!recordingId.empty() && (!events.empty() || Now()-lastFlush>=10000)) Flush();
        changed.notify_all();
    }
    void RecordingService::Flush(bool end,bool interrupted) {
        if (recordingId.empty()) return;
        // Stamp is monotonic, so the checkpoint is never before an event.
        const auto checkpoint=Stamp();
        auto batch=nlohmann::json{{"scope","LIVE"},{"startedAt",startedAt},
            {"capturedThrough",checkpoint},
            {"controllerCallsign",controllerCallsign},{"events",std::move(events)}};
        events=nlohmann::json::array();
        bufferedBytes=0;
        if (end) batch["endedAt"]=checkpoint;
        if (interrupted) batch["interrupted"]=true;
        {
            const std::lock_guard lock(mutex);
            pendingWrites.push_back({{},sessionOwner,recordingId,sequence++,checkpoint,std::move(batch)});
        }
        lastFlush=Now();
        if (end) recordingId.clear();
        changed.notify_all();
    }
    void RecordingService::Add(const char* type,const std::string& callsign,nlohmann::json data) {
        if (recordingId.empty() || callsign.empty()) return;
        const auto sdk=plugin.lock();if (!sdk) return;
        const auto me=sdk->ControllerMyself();
        const auto state=authentication->GetAuthenticationState();
        bool active=(state==authentication::AUTHENTICATED || state==authentication::REFRESH) &&
            me.IsValid() && CanRecordController(sdk->GetConnectionType(),sdk->GetConnectionState(),me.GetFacility()) &&
            controllerCallsign==me.GetCallsign();
        const auto token=authentication->GetAccessToken();
        if (active && token!=sessionToken) {
            const auto claims=authentication::AuthenticationService::GetTokenPayload(token);
            active=claims && claims->value("vatsim/cid",std::string{})==sessionOwner;
            if (active) sessionToken=token;
        }
        if (!active) {Flush(true);return;}
        const auto bytes=data.dump(-1,' ',false,nlohmann::json::error_handler_t::replace).size()+callsign.size()+128;
        if (!events.empty() && bufferedBytes+bytes>(1U<<20)) Flush();
        if (std::string_view(type)=="disconnect") sentPlans.erase(callsign);
        events.push_back({{"time",Stamp()},{"type",type},{"callsign",callsign},{"data",std::move(data)}});
        bufferedBytes+=bytes;
        if (events.size()>=250) Flush();
    }
    nlohmann::json RecordingService::PlanData(EuroScopePlugIn::CFlightPlan plan) {
        const auto data=plan.GetFlightPlanData();
        return {{"aircraft",data.GetAircraftFPType()},{"departure",data.GetOrigin()},
            {"destination",data.GetDestination()},{"route",data.GetRoute()},
            {"remarks",data.GetRemarks()},{"cruiseAltitude",data.GetFinalAltitude()}};
    }
    void RecordingService::RadarTargetPositionEvent(EuroScopePlugIn::CRadarTarget target,bool) {
        if (recordingId.empty() || !target.IsValid()) return;
        knownTargets.insert(target.GetCallsign());
        const auto position=target.GetPosition();if (!position.IsValid()) return;
        const auto point=position.GetPosition();
        // SDK GetPressureAltitude is documented as true altitude in feet;
        // GetFlightLevel is standard-pressure altitude, also in feet.
        auto data=nlohmann::json{{"lat",point.m_Latitude},{"lon",point.m_Longitude},
            {"altitude",position.GetPressureAltitude()},{"pressureAltitude",position.GetFlightLevel()},
            {"speed",target.GetGS()},{"heading",position.GetReportedHeadingTrueNorth()},
            {"squawk",position.GetSquawk()}};
        if (const auto sdk=plugin.lock()) {
            const auto plan=sdk->FlightPlanSelect(target.GetCallsign());
            if (plan.IsValid()) {
                // Only on the first report and when the plan changes: replay
                // keeps the last plan, and repeating it multiplied batch size.
                auto planData=PlanData(plan);
                auto& sent=sentPlans[target.GetCallsign()];
                // Capture assignments already in force on first contact, including reconnects.
                if (sent.is_null()) ControllerFlightPlanDataEvent(plan,0);
                if (sent!=planData) {data["flightPlan"]=planData;sent=std::move(planData);}
            }
        }
        Add("position",target.GetCallsign(),std::move(data));
    }
    void RecordingService::RadarTargetOutOfRangeEvent(EuroScopePlugIn::CRadarTarget target) {
        if (target.IsValid()) Add("disconnect",target.GetCallsign(),nlohmann::json::object());
    }
    void RecordingService::FlightPlanEvent(EuroScopePlugIn::CFlightPlan plan) {
        if (plan.IsValid() && !plan.GetSimulated()) Add("activity",plan.GetCallsign(),{{"type","flight_plan"},{"flightPlan",PlanData(plan)}});
    }
    void RecordingService::ControllerFlightPlanDataEvent(EuroScopePlugIn::CFlightPlan plan,int) {
        if (!plan.IsValid() || plan.GetSimulated()) return;
        const auto assigned=plan.GetControllerAssignedData();
        const auto direct=assigned.GetDirectToPointName();
        Add("activity",plan.GetCallsign(),{{"type","controller_data"},
            {"assignedHeading",assigned.GetAssignedHeading()},{"directTo",direct ? direct : ""},
            {"groundState",plan.GetGroundState()},{"clearedAltitude",assigned.GetClearedAltitude()},
            {"assignedSquawk",assigned.GetSquawk()}});
    }
    void RecordingService::FlightPlanDisconnectEvent(EuroScopePlugIn::CFlightPlan plan) {
        // The target may still be visible. Clear only its assignments and resample the next plan.
        if (recordingId.empty() || !plan.IsValid() || plan.GetSimulated()) return;
        const std::string callsign=plan.GetCallsign();
        sentPlans.erase(callsign);
        if (knownTargets.contains(callsign))
            Add("activity",callsign,{{"type","controller_data"},{"clearedAltitude",0},{"assignedHeading",0}});
    }
    void RecordingService::PersistLoop() {
        try {
            if (spool.RecoverInterrupted()>0)
                ReportError("Unreadable session recording files were moved to the spool's quarantine folder; the remaining sessions continue uploading.");
        }
        catch (...) {ReportError("Session recording recovery failed; local files were retained.");}
        { const std::lock_guard lock(mutex);diskReady=true; }
        changed.notify_all();
        for (;;) {
            PendingBatch batch;
            {
                std::unique_lock lock(mutex);
                changed.wait(lock,[this]{return stopping.load() || !pendingWrites.empty();});
                if (pendingWrites.empty()) {if (stopping.load()) return;continue;}
                batch=pendingWrites.front();
            }
            try {
                spool.Persist(batch.owner,batch.recordingId,batch.sequence,batch.batch);
                {const std::lock_guard lock(mutex);pendingWrites.pop_front();}
                changed.notify_all();
            } catch (...) {
                ReportError("Session recording could not write its local spool; check free space and permissions.");
                std::unique_lock lock(mutex);
                if (stopping.load()) return;
                changed.wait_for(lock,std::chrono::seconds(5),[this]{return stopping.load();});
            }
        }
    }
    void RecordingService::UploadLoop() {
        int retrySeconds=1;
        long long lastProbe=0;
        bool reportedRefusal=false;
        while (!stopping.load()) {
            std::string token,owner;
            bool draining=false;
            {
                std::unique_lock lock(mutex);
                changed.wait_for(lock,std::chrono::seconds(retrySeconds),[this]{return stopping.load() || drainRequested;});
                if (stopping.load()) return;
                if (!diskReady) {
                    changed.wait(lock,[this]{return stopping.load() || diskReady;});
                    if (stopping.load()) return;
                }
                draining=drainRequested;drainRequested=false;
                // On shutdown, upload the final batch once the disk worker wrote it.
                if (draining) changed.wait(lock,[this]{return stopping.load() || pendingWrites.empty();});
                if (stopping.load()) return;
                token=uploadToken;owner=uploadOwner;
            }
            bool failed=false;
            if (!token.empty() && !owner.empty()) {
                // Learn the server clock before the first batch, so a recording
                // started on a skewed PC clock is stamped in server time.
                if (!draining && Now()-lastProbe>30LL*60*1000) {
                    const auto sentAt=Now();
                    const auto probe=http::Http::GetWithBearer(apiOrigin+"/api/recordings?limit=1",token,stopping);
                    LearnServerClock(probe.date,sentAt,Now());
                    // Unreachable server: try again in a minute, not every second.
                    lastProbe=probe.date>0 ? Now() : Now()-29LL*60*1000;
                }
                failed=UploadPending(token,owner,reportedRefusal,retrySeconds==1);
            }
            retrySeconds=failed ? std::min(retrySeconds*2,60) : 1;
            if (draining) {
                {const std::lock_guard lock(mutex);drainDone=true;}
                changed.notify_all();
            }
        }
    }
    bool RecordingService::UploadPending(const std::string& token,const std::string& owner,bool& reportedRefusal,bool reportDelay) {
        const auto refused=[&](const char* message) {
            if (!reportedRefusal) ReportError(message);
            reportedRefusal=true;
        };
        try {
            std::size_t quarantined=0;
            const auto batches=spool.Pending(owner,&quarantined);
            if (quarantined>0) ReportError("Unreadable session recording files were moved to the spool's quarantine folder; the remaining batches continue uploading.");
            for (const auto& batch : batches) {
                if (stopping.load()) return true;
                // A logout/account switch pauses the old owner's queue.
                { const std::lock_guard lock(mutex);if (owner!=uploadOwner || token!=uploadToken) return false; }
                const auto sentAt=Now();
                const auto response=http::Http::PutJson(apiOrigin+"/api/recordings/"+batch.recordingId+
                    "/batches/"+std::to_string(batch.sequence),batch.batch.dump(-1,' ',false,nlohmann::json::error_handler_t::replace),token,stopping);
                LearnServerClock(response.date,sentAt,Now());
                switch (response.status_code) {
                case 204:
                    spool.Acknowledge(batch);
                    continue;
                case 400:
                case 413: {
                    // Stamped ahead of the server by more than its 5-minute
                    // allowance (before the clock was learned): accepted later.
                    const auto serverNow=response.date>0 ? response.date*1000 : Now();
                    if (batch.batch.value("startedAt",0LL)>serverNow+4*60*1000 || batch.capturedThrough>serverNow+4*60*1000) return true;
                    if (!batch.batch.value("events",nlohmann::json::array()).empty()) {
                        // Keep the sequence contiguous: retry without the
                        // refused events; the original goes to quarantine.
                        spool.StripEvents(batch);
                        refused("The server refused some session recording data; it was moved to the spool's quarantine folder and the session continues.");
                        return false;
                    }
                    spool.Quarantine(batch.path);
                    refused("The server refused a session recording batch; it was moved to the spool's quarantine folder.");
                    continue;
                }
                case 412: {
                    // A sequence before this one never reached the server.
                    // Supply it (requeued or as an empty placeholder) and retry;
                    // never quarantine, or the rest of the session would follow.
                    constexpr std::string_view prefix="expected sequence ";
                    long long expected=-1;
                    if (const auto at=response.content.find(prefix);at!=std::string::npos) {
                        try {expected=std::stoll(response.content.substr(at+prefix.size()));}
                        catch (const std::exception&) {}
                    }
                    if (expected<0 || expected>=batch.sequence) return true;
                    if (spool.FillGap(batch,expected)==0) return true; // Still queued here: retry later.
                    return false;
                }
                case 409:
                    // The server holds different data for this sequence, or the
                    // recording has ended: no retry can succeed.
                    spool.Quarantine(batch.path);
                    refused("The server refused a session recording batch; it was moved to the spool's quarantine folder.");
                    continue;
                default:
                    // 401/403/404/408/429, 5xx and network failures are
                    // transient or fixed by signing in again: retry with backoff.
                    // A deleted recording answers 204, so 404 does not loop forever.
                    if (reportDelay) ReportError("Session upload is delayed; recording batches are retained locally and will retry automatically.");
                    return true;
                }
            }
            return false;
        } catch (const std::exception& error) {
            Logger::Error("Session recording spool upload exception: {}",error.what());
        } catch (...) {}
        ReportError("Session recording spool upload failed; local files were retained.");
        return true;
    }
}
