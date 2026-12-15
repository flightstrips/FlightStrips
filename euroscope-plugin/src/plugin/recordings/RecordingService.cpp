#include "RecordingService.h"
#include "authentication/AuthenticationService.h"
#include "plugin/FlightStripsPlugin.h"
#include "http/Http.h"
#include "Logger.hpp"
#include <chrono>
#include <random>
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
            catch (...) {stopping=true;changed.notify_all();diskWorker.join();throw;}
        }
    }
    RecordingService::~RecordingService() { Stop(); }
    void RecordingService::Stop() {
        if (stopping.load()) return;
        Flush(true);
        stopping=true;
        changed.notify_all();
        if (diskWorker.joinable()) diskWorker.join();
        if (uploadWorker.joinable()) uploadWorker.join();
    }
    void RecordingService::ReportError(const char* message) {
        Logger::Error("{}",message);
        const std::lock_guard lock(mutex);
        workerError=message;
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
        const auto connection=sdk->GetConnectionType();
        const bool live=(connection==CONNECTION_TYPE_DIRECT || connection==CONNECTION_TYPE_VIA_PROXY) &&
            GetEffectiveSessionName(sdk->GetConnectionState())=="LIVE";
        const bool active=live && me.IsValid() && me.GetFacility()>0 && !owner.empty();
        const std::string callsign=me.IsValid() ? me.GetCallsign() : "";
        if (!recordingId.empty() && (!active || owner!=sessionOwner || callsign!=controllerCallsign || Now()-startedAt>47LL*60*60*1000)) Flush(true);
        if (active && recordingId.empty()) {
            sessionOwner=owner;controllerCallsign=callsign;sessionToken=token;
            recordingId=RandomId();startedAt=Now();sequence=0;lastSweep=0;knownTargets.clear();
            Flush(); // Register the session immediately, before the initial radar sweep.
            // Iterate the SDK target collection, independent of FlightStrips
            // membership/range/airport and with SDK handles kept on the UI thread.
            for (auto target=sdk->RadarTargetSelectFirst();target.IsValid();target=sdk->RadarTargetSelectNext(target))
                RadarTargetPositionEvent(target,false);
            for (auto plan=sdk->FlightPlanSelectFirst();plan.IsValid();plan=sdk->FlightPlanSelectNext(plan))
                FlightPlanEvent(plan);
            sdk->Information("Session recording started (radar and FlightStrips activity; no audio).");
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
        auto batch=nlohmann::json{{"scope","LIVE"},{"startedAt",startedAt},
            {"capturedThrough",Now()},
            {"controllerCallsign",controllerCallsign},{"events",std::move(events)}};
        events=nlohmann::json::array();
        bufferedBytes=0;
        if (end) batch["endedAt"]=Now();
        if (interrupted) batch["interrupted"]=true;
        {
            const std::lock_guard lock(mutex);
            pendingWrites.push_back({{},sessionOwner,recordingId,sequence++,Now(),std::move(batch)});
        }
        lastFlush=Now();
        if (end) recordingId.clear();
        changed.notify_all();
    }
    void RecordingService::Add(const char* type,const std::string& callsign,nlohmann::json data) {
        if (recordingId.empty() || callsign.empty()) return;
        const auto sdk=plugin.lock();if (!sdk) return;
        const auto me=sdk->ControllerMyself();
        const auto connection=sdk->GetConnectionType();
        const auto state=authentication->GetAuthenticationState();
        bool active=(state==authentication::AUTHENTICATED || state==authentication::REFRESH) &&
            (connection==CONNECTION_TYPE_DIRECT || connection==CONNECTION_TYPE_VIA_PROXY) &&
            GetEffectiveSessionName(sdk->GetConnectionState())=="LIVE" &&
            me.IsValid() && me.GetFacility()>0 && controllerCallsign==me.GetCallsign();
        const auto token=authentication->GetAccessToken();
        if (active && token!=sessionToken) {
            const auto claims=authentication::AuthenticationService::GetTokenPayload(token);
            active=claims && claims->value("vatsim/cid",std::string{})==sessionOwner;
            if (active) sessionToken=token;
        }
        if (!active) {Flush(true);return;}
        const auto bytes=data.dump(-1,' ',false,nlohmann::json::error_handler_t::replace).size()+callsign.size()+128;
        if (!events.empty() && bufferedBytes+bytes>(1U<<20)) Flush();
        events.push_back({{"time",Now()},{"type",type},{"callsign",callsign},{"data",std::move(data)}});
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
            if (plan.IsValid()) data["flightPlan"]=PlanData(plan);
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
        Add("activity",plan.GetCallsign(),{{"type","controller_data"},
            {"groundState",plan.GetGroundState()},{"clearedAltitude",assigned.GetClearedAltitude()},
            {"assignedSquawk",assigned.GetSquawk()}});
    }
    void RecordingService::FlightPlanDisconnectEvent(EuroScopePlugIn::CFlightPlan) {
        // Losing a flight plan does not mean its radar target disappeared.
    }
    void RecordingService::PersistLoop() {
        try {spool.RecoverInterrupted();}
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
                const std::lock_guard lock(mutex);pendingWrites.pop_front();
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
        while (!stopping.load()) {
            std::string token,owner;
            {
                std::unique_lock lock(mutex);
                changed.wait_for(lock,std::chrono::seconds(retrySeconds),[this]{return stopping.load();});
                if (stopping.load()) return;
                if (!diskReady) continue;
                token=uploadToken;owner=uploadOwner;
            }
            if (token.empty() || owner.empty()) continue;
            bool failed=false;
            try {
                for (const auto& batch : spool.Pending(owner)) {
                    if (stopping.load()) return;
                    // A logout/account switch pauses the old owner's queue.
                    { const std::lock_guard lock(mutex);if (owner!=uploadOwner || token!=uploadToken) break; }
                    const auto response=http::Http::PutJson(apiOrigin+"/api/recordings/"+batch.recordingId+
                        "/batches/"+std::to_string(batch.sequence),batch.batch.dump(-1,' ',false,nlohmann::json::error_handler_t::replace),token,stopping);
                    if (response.status_code!=204) {
                        failed=true;
                        if (retrySeconds==1) ReportError("Session upload is delayed; recording batches are retained locally and will retry automatically.");
                        break;
                    }
                    spool.Acknowledge(batch);
                }
            } catch (...) {failed=true;ReportError("Session recording spool upload failed; local files were retained.");}
            retrySeconds=failed ? std::min(retrySeconds*2,60) : 1;
        }
    }
}
