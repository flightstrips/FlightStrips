#include "RecordingService.h"
#include "RadioAudioFiles.h"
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
#include <utility>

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
        long long SteadyMs() {
            return std::chrono::duration_cast<std::chrono::milliseconds>(std::chrono::steady_clock::now().time_since_epoch()).count();
        }
    }
    std::string ApiOrigin(std::string url) {
        if (url.starts_with("wss://")) url.replace(0,6,"https://");
        else if (url.starts_with("ws://")) url.replace(0,5,"http://");
        if (!url.starts_with("https://") && !url.starts_with("http://localhost:") && !url.starts_with("http://127.0.0.1:"))
            return {};
        const auto slash=url.find('/',url.find("://")+3);
        if (slash!=std::string::npos) url.resize(slash);
        return url;
    }
    bool CanRecordController(int connection, const ConnectionState& state, int facility) {
        // Only the primary connects directly. The SDK can change roles between
        // timer ticks, before state.connection_type is refreshed.
        return connection==CONNECTION_TYPE_DIRECT && GetEffectiveSessionName(state)=="LIVE" && facility>0;
    }

    bool IsOnNetwork(int connection) {
        return connection==CONNECTION_TYPE_DIRECT || connection==CONNECTION_TYPE_VIA_PROXY;
    }

    long long RecordingService::Now() {
        return std::chrono::duration_cast<std::chrono::milliseconds>(std::chrono::system_clock::now().time_since_epoch()).count();
    }
    RecordingService::RecordingService(std::weak_ptr<FlightStripsPlugin> plugin,
        std::shared_ptr<authentication::IAuthenticationService> authentication,
        std::string websocketUrl,std::filesystem::path root,std::filesystem::path audioRoot,bool enabled)
        : plugin(std::move(plugin)),authentication(std::move(authentication)),spool(root),
          unsavedSpool(root.parent_path()/"unsaved-session-recordings"),audioRoot(std::move(audioRoot)),
          apiOrigin(ApiOrigin(std::move(websocketUrl))),enabled(enabled && !apiOrigin.empty()) {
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
    RecordingState RecordingService::State() const {
        if (!available) return RecordingState::Unavailable;
        if (recordingId.empty()) return RecordingState::Off;
        return held ? RecordingState::Kept : RecordingState::Recording;
    }
    void RecordingService::StartRecording() {
        choice.Start();
        const bool running=!recordingId.empty() && held;
        if (Question() && Question()->kind==RecordingQuestion::Kind::Record) {
            // Also if its session ended just before the click. startedAt is
            // still that session's then, and the timer saves it.
            saveFrom=Question()->sessions.empty() ? startedAt : Question()->sessions.front().startedAt;
            questions.Answered();
        }
        // The window that the icon opens mentions all of them.
        else if (running) saveFrom=0;
        if (running) {
            SaveSession();
            const bool earlier=SaveEarlier();
            if (const auto sdk=plugin.lock()) sdk->Information(earlier
                ? "Session recording started. It includes this session from its start, and your earlier sessions since you came online."
                : "Session recording started. It includes this session from its start.");
        }
        Changed();
    }
    void RecordingService::DeclineRecording() {
        if (!Question() || Question()->kind!=RecordingQuestion::Kind::Record) return;
        choice.Decline();
        questions.Answered();
        Changed();
    }
    void RecordingService::AskAboutEndedLater() {
        if (!Question() || Question()->kind!=RecordingQuestion::Kind::Save) return;
        questions.Later();
        Changed();
    }
    void RecordingService::DecideEnded(const bool save) {
        if (!Question() || Question()->kind!=RecordingQuestion::Kind::Save) return;
        Decide(Question()->sessions,save);
        questions.Answered();
        if (const auto sdk=plugin.lock()) sdk->Information(save
            ? "Your session is being uploaded. You can find it in FlightStrips Playback."
            : "Your session is being deleted.");
        Changed();
    }
    bool RecordingService::SaveEarlier() {
        if (!saveFrom) return false;
        const auto earlier=EarlierInTimeOnline(Undecided(sessionOwner),startedAt,*saveFrom);
        Decide(earlier,true);
        return !earlier.empty();
    }
    void RecordingService::Decide(const std::vector<SessionSummary>& sessions,const bool save) {
        if (sessions.empty()) return;
        {
            const std::lock_guard lock(mutex);
            for (const auto& session : sessions) {
                decisions.push_back({session.owner,session.recordingId,save});
                decidedSessions.insert(session.recordingId);
            }
        }
        changed.notify_all();
    }
    std::vector<SessionSummary> RecordingService::Undecided(const std::string& owner) {
        const std::lock_guard lock(mutex);
        auto sessions=undecidedSessions;
        std::erase_if(sessions,[&](const auto& session) {return session.owner!=owner || decidedSessions.contains(session.recordingId);});
        return sessions;
    }
    bool RecordingService::UpdateQuestion(const std::string& owner,const bool offline) {
        RecordingQuestions::Situation situation;
        situation.offline=offline;
        if (!recordingId.empty()) situation.running={recordingId,held && choice.Unanswered(),startedAt};
        {
            const std::lock_guard lock(mutex);
            if (answer==SessionStatus::Keep) situation.confirmed=answeredSession;
        }
        situation.ended=Undecided(owner);
        situation.nowMs=SteadyMs();
        return questions.Update(situation);
    }
    void RecordingService::StopRecording() {
        choice.Stop();
        const bool running=!recordingId.empty();
        Flush(true);
        // Now, not at the next timer: radio audio must stop with it.
        TellState();
        if (!running) return;
        if (const auto sdk=plugin.lock()) sdk->Information("Session recording stopped. What was recorded is kept.");
    }
    void RecordingService::TellState() {
        if (State()!=toldState) Changed();
    }
    void RecordingService::Changed() {
        toldState=State();
        if (onStateChange) onStateChange();
    }
    void RecordingService::OnTimer(int) {
        if (!enabled || stopping.load()) return;
        const auto sdk=plugin.lock();if (!sdk) return;
        std::string token,owner,error;
        auto status=SessionStatus::Unknown;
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
            if (!heldSession.empty() && answeredSession==heldSession) status=answer;
        }
        if (!error.empty()) sdk->Error(error);
        const auto me=sdk->ControllerMyself();
        const bool connected=me.IsValid() &&
            CanRecordController(sdk->GetConnectionType(),sdk->GetConnectionState(),me.GetFacility());
        const bool active=!owner.empty() && connected;
        const std::string callsign=me.IsValid() ? me.GetCallsign() : "";
        available=active;
        choice.Update(IsOnNetwork(sdk->GetConnectionType()),owner,SteadyMs());
        if (status==SessionStatus::Save) {
            // Saved elsewhere, which answers the question for this time online.
            if (recordingId==heldSession) choice.Start();
            SaveSession();
        }
        else if (status==SessionStatus::Discarded) {
            // Ending it lets the uploader delete its files once all are written.
            choice.Discarded(recordingId==heldSession,sessionOwner);
            heldSession.clear();
            Flush(true);
        }
        // Measured in the recording's own (server-corrected) stamps, so a clock
        // offset cannot carry a session past the server's 48-hour limit.
        const auto recordedFor=std::max(Now()+serverOffset.load(),lastStamp)-startedAt;
        if (!recordingId.empty() && (!active || owner!=sessionOwner || callsign!=controllerCallsign || recordedFor>47LL*60*60*1000)) Flush(true);
        if (active && recordingId.empty() && !choice.Stopped()) {
            held=!choice.Records();
            sessionOwner=owner;controllerCallsign=callsign;sessionToken=token;
            recordingId=RandomId();startedAt=Now()+serverOffset.load();lastStamp=startedAt;
            sequence=0;lastSweep=0;knownTargets.clear();sentPlans.clear();
            heldSession=held ? recordingId : std::string{};
            Flush(); // Register the session immediately, before the initial radar sweep.
            // Iterate the SDK target collection, independent of FlightStrips
            // membership/range/airport and with SDK handles kept on the UI thread.
            for (auto target=sdk->RadarTargetSelectFirst();target.IsValid();target=sdk->RadarTargetSelectNext(target))
                RadarTargetPositionEvent(target,false);
            for (auto plan=sdk->FlightPlanSelectFirst();plan.IsValid();plan=sdk->FlightPlanSelectNext(plan))
                FlightPlanEvent(plan);
            if (!held) sdk->Information("Session recording started (radar and FlightStrips activity).");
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
        // An unsaved session is written in larger batches: it uploads all at
        // once if it is saved, and nobody follows it meanwhile.
        if (!recordingId.empty() && ((!held && !events.empty()) || Now()-lastFlush>=10000)) Flush();
        changed.notify_all();
        if (!choice.Records()) saveFrom.reset();
        if (!recordingId.empty() && SaveEarlier())
            sdk->Information("Your earlier sessions since you came online are being uploaded too.");
        if (UpdateQuestion(owner,sdk->GetConnectionType()==CONNECTION_TYPE_NO)) Changed();
        else TellState();
    }
    void RecordingService::SaveSession() {
        if (recordingId.empty() || !held) return;
        held=false;heldSession.clear();
        // Remembered even if the batch below cannot be written now.
        {const std::lock_guard lock(mutex);decisions.push_back({sessionOwner,recordingId,true});}
        // The disk worker moves the session to the upload queue before this write.
        Flush();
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
            pendingWrites.push_back({{{},sessionOwner,recordingId,sequence++,checkpoint,std::move(batch)},held});
            unsavedSession.reset();
            if (!end && (held || unmovedSession==recordingId)) unsavedSession=SessionSummary{sessionOwner,recordingId,controllerCallsign,startedAt,checkpoint,std::nullopt};
            // Also once it has ended, so that its end is sent first.
            uploadingSession=held ? std::string{} : recordingId;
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
            if (spool.RecoverInterrupted(&stopping)>0)
                ReportError("Unreadable session recording files were moved to the spool's quarantine folder; the remaining sessions continue uploading.");
        }
        catch (...) {ReportError("Session recording recovery failed; local files were retained.");}
        { const std::lock_guard lock(mutex);diskReady=true; }
        changed.notify_all();
        try {
            if (unsavedSpool.RecoverInterrupted(&stopping)>0)
                ReportError("Unreadable files of unsaved sessions were set aside; the rest of those sessions can still be saved.");
        }
        catch (...) {ReportError("Recovery of unsaved sessions failed; local files were retained.");}
        { const std::lock_guard lock(mutex);unsavedReady=true; }
        std::string reportedMove;
        for (;;) {
            PendingWrite write;
            std::optional<Decision> decision;
            {
                std::unique_lock lock(mutex);
                changed.wait(lock,[this]{return stopping.load() || !pendingWrites.empty() || !decisions.empty();});
                if (!decisions.empty()) decision=decisions.front();
                else if (pendingWrites.empty()) {if (stopping.load()) return;continue;}
                else write=pendingWrites.front();
            }
            if (decision) {
                // The uploader carries it out. Once it is on disk, that also
                // happens if EuroScope closes or crashes now.
                try {
                    if (decision->save) unsavedSpool.MarkSaved(decision->owner,decision->recordingId);
                    else unsavedSpool.MarkDiscarded(decision->owner,decision->recordingId);
                } catch (...) {
                    ReportError("Your answer about a session could not be stored; you may be asked again when EuroScope restarts.");
                }
                {const std::lock_guard lock(mutex);decisionMade=true;decisions.pop_front();}
                changed.notify_all();
                continue;
            }
            try {
                const auto& batch=write.batch;
                std::string unmoved;
                if (write.held) unsavedSpool.Persist(batch.owner,batch.recordingId,batch.sequence,batch.batch);
                else if (PersistSaved(unsavedSpool,spool,batch)) reportedMove.clear();
                else {
                    unmoved=batch.recordingId;
                    if (reportedMove!=unmoved) ReportError("Saving the session is delayed, for example because another program has one of its files open; it will retry automatically.");
                    reportedMove=unmoved;
                }
                {const std::lock_guard lock(mutex);unmovedSession=unmoved;pendingWrites.pop_front();}
                changed.notify_all();
            } catch (...) {
                ReportError("Session recording could not write its local spool; check free space and permissions.");
                std::unique_lock lock(mutex);
                if (stopping.load() && decisions.empty()) return;
                changed.wait_for(lock,std::chrono::seconds(5),[this]{return stopping.load() || !decisions.empty();});
            }
        }
    }
    void RecordingService::UploadLoop() {
        int retrySeconds=1;
        long long lastProbe=0,sweepTime=0;
        bool reportedRefusal=false,more=false;
        UnsavedSessions unsavedSessions(unsavedSpool,spool,[this](const std::string& owner,const std::string& id) {
            RadioAudioFiles::Remove(audioRoot,owner,id);
        },&stopping);
        while (!stopping.load()) {
            std::string token,owner,first;
            bool draining=false,checkUnsaved=false,decided=false;
            {
                std::unique_lock lock(mutex);
                changed.wait_for(lock,std::chrono::seconds(more ? 0 : retrySeconds),[this]{return stopping.load() || drainRequested;});
                if (stopping.load()) return;
                if (!diskReady) {
                    changed.wait(lock,[this]{return stopping.load() || diskReady;});
                    if (stopping.load()) return;
                }
                draining=drainRequested;drainRequested=false;
                // On shutdown, upload the final batch once the disk worker wrote it.
                if (draining) changed.wait(lock,[this]{return stopping.load() || (pendingWrites.empty() && decisions.empty());});
                if (stopping.load()) return;
                token=uploadToken;owner=uploadOwner;first=uploadingSession;
                checkUnsaved=unsavedReady;
                if (checkUnsaved && !token.empty() && !owner.empty()) decided=std::exchange(decisionMade,false);
            }
            bool failed=false;
            more=false;
            if (!token.empty() && !owner.empty()) {
                // Learn the server clock before the first batch, so a recording
                // started on a skewed PC clock is stamped in server time.
                if (!draining && Now()-lastProbe>30LL*60*1000) {
                    const auto sentAt=Now();
                    const auto probe=http::Http::GetWithBearer(apiOrigin+"/api/recordings?limit=1",token,stopping);
                    LearnServerClock(probe.date,sentAt,Now());
                    // Unreachable server: try again in a minute, not every second.
                    lastProbe=probe.date>0 ? Now() : Now()-29LL*60*1000;
                    // Not from an error page, which may come from a proxy.
                    if (probe.date>0 && probe.status_code==200) sweepTime=probe.date*1000;
                }
                // A session that was just saved uploads in this pass, which can be
                // the last one before EuroScope closes.
                if (decided) SyncUnsaved(unsavedSessions,token,owner,true);
                failed=UploadPending(token,owner,first,reportedRefusal,retrySeconds==1,draining,more);
                if (checkUnsaved && !decided) SyncUnsaved(unsavedSessions,token,owner,draining);
                if (checkUnsaved && sweepTime>0 && !draining) {
                    // The server decides when an unsaved session expires, 30 days
                    // after its end or after the request to save it. This is for
                    // controllers who do not sign in here again: that request came
                    // at most 30 days after the end, so nothing can be saved after
                    // 60. Only by the server's clock: this computer's may be wrong.
                    try {
                        if (const auto left=unsavedSpool.RemoveOlderThan(sweepTime-60LL*24*60*60*1000,&stopping);left>0)
                            Logger::Error("{} unsaved sessions could not be checked for expiry",left);
                    } catch (const std::exception& error) {
                        Logger::Error("Unsaved sessions could not be checked for expiry: {}",error.what());
                    }
                    sweepTime=0;
                }
            }
            retrySeconds=failed ? std::min(retrySeconds*2,60) : 1;
            if (draining) {
                {const std::lock_guard lock(mutex);drainDone=true;}
                changed.notify_all();
            }
        }
    }
    void RecordingService::SyncUnsaved(UnsavedSessions& sessions,const std::string& token,const std::string& owner,bool force) {
        std::optional<SessionSummary> running;
        {const std::lock_guard lock(mutex);running=unsavedSession;}
        const auto answered=[this](const auto& send) -> std::optional<nlohmann::json> {
            const auto sentAt=Now();
            const auto response=send();
            LearnServerClock(response.date,sentAt,Now());
            if (response.status_code!=200) return std::nullopt;
            auto body=nlohmann::json::parse(response.content,nullptr,false);
            if (body.is_discarded()) return std::nullopt;
            return body;
        };
        const auto url=apiOrigin+"/api/recordings/unsaved";
        const UnsavedSessions::Server server{
            [&](const std::string& id,const nlohmann::json& session) {
                return answered([&]{return http::Http::PutJson(url+"/"+id,session.dump(),token,stopping);});
            },
            [&] {return answered([&]{return http::Http::GetWithBearer(url,token,stopping);});},
            [&](const std::string& id) {
                const auto response=http::Http::DeleteWithBearer(url+"/"+id,token,stopping);
                return DiscardAnswer(response.status_code,response.content);
            }};
        try {
            const auto status=sessions.Sync(owner,running,SteadyMs(),force,server);
            {
                const std::lock_guard lock(mutex);
                undecidedSessions=sessions.Undecided();
            }
            if (running && status!=SessionStatus::Unknown) {
                const std::lock_guard lock(mutex);
                answeredSession=running->recordingId;answer=status;
            }
        } catch (const std::exception& error) {
            Logger::Error("Unsaved sessions could not be checked: {}",error.what());
        }
    }
    bool RecordingService::UploadPending(const std::string& token,const std::string& owner,const std::string& first,
                                         bool& reportedRefusal,bool reportDelay,bool draining,bool& more) {
        const auto refused=[&](const char* message) {
            if (!reportedRefusal) ReportError(message);
            reportedRefusal=true;
        };
        try {
            std::size_t quarantined=0;
            const auto steadyMs=[] {return std::chrono::duration_cast<std::chrono::milliseconds>(
                std::chrono::steady_clock::now().time_since_epoch()).count();};
            const auto batches=spool.Pending(owner,&quarantined,first,
                draining ? std::vector<std::string>{} : waitingUploads.Waiting(steadyMs()));
            if (quarantined>0) ReportError("Unreadable session recording files were moved to the spool's quarantine folder; the remaining batches continue uploading.");
            // A recording that has to wait does not hold up the others.
            std::string waiting;
            const auto wait=[&](const PendingBatch& batch) {
                waiting=batch.recordingId;
                return waitingUploads.Wait(waiting,steadyMs());
            };
            for (const auto& batch : batches) {
                if (stopping.load()) return true;
                if (batch.recordingId==waiting) continue;
                // A logout/account switch pauses the old owner's queue.
                { const std::lock_guard lock(mutex);if (owner!=uploadOwner || token!=uploadToken) return false; }
                const auto sentAt=Now();
                const auto response=http::Http::PutJson(apiOrigin+"/api/recordings/"+batch.recordingId+
                    "/batches/"+std::to_string(batch.sequence),batch.batch.dump(-1,' ',false,nlohmann::json::error_handler_t::replace),token,stopping);
                LearnServerClock(response.date,sentAt,Now());
                switch (response.status_code) {
                case 204:
                    spool.Acknowledge(batch);
                    waitingUploads.Done(batch.recordingId);
                    continue;
                case 400:
                case 413: {
                    // Stamped ahead of the server by more than its 5-minute
                    // allowance (before the clock was learned): accepted later.
                    const auto serverNow=response.date>0 ? response.date*1000 : Now();
                    if (batch.batch.value("startedAt",0LL)>serverNow+4*60*1000 || batch.capturedThrough>serverNow+4*60*1000) {wait(batch);continue;}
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
                    // Supplying nothing means it is still queued here: retry later.
                    if (expected<0 || expected>=batch.sequence || spool.FillGap(batch,expected)==0) {wait(batch);continue;}
                    return false;
                }
                case 409:
                    // The server holds different data for this sequence, or the
                    // recording has ended: no retry can succeed.
                    spool.Quarantine(batch.path);
                    refused("The server refused a session recording batch; it was moved to the spool's quarantine folder.");
                    continue;
                case 404:
                    // Concerns this recording only: its id belongs to someone else.
                    if (wait(batch)) ReportError("Session upload is delayed; recording batches are retained locally and will retry automatically.");
                    continue;
                default:
                    // 401/403/408/429, 5xx and network failures are
                    // transient or fixed by signing in again: retry with backoff.
                    if (reportDelay) ReportError("Session upload is delayed; recording batches are retained locally and will retry automatically.");
                    return true;
                }
            }
            more=batches.size()>=CaptureSpool::MaxPending;
            return false;
        } catch (const std::exception& error) {
            Logger::Error("Session recording spool upload exception: {}",error.what());
        } catch (...) {}
        ReportError("Session recording spool upload failed; local files were retained.");
        return true;
    }
}
