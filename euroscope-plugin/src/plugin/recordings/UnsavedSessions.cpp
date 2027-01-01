#include "UnsavedSessions.h"
#include <algorithm>
#include <exception>
#include <set>

namespace FlightStrips::recordings {
    bool PersistSaved(const CaptureSpool& unsaved, const CaptureSpool& uploads, const PendingBatch& batch) {
        try {unsaved.MarkSaved(batch.owner,batch.recordingId);}
        catch (const std::exception&) {} // Needed only if the move fails too.
        // Never split a session: the uploader would fill the gap with empty batches.
        bool moved=true;
        try {unsaved.MoveTo(uploads,batch.owner,batch.recordingId);}
        catch (const std::exception&) {moved=false;}
        (moved ? uploads : unsaved).Persist(batch.owner,batch.recordingId,batch.sequence,batch.batch);
        return moved;
    }
    SessionStatus DiscardAnswer(const int httpStatus, const std::string& body) {
        if (httpStatus==204 || (httpStatus==404 && body.starts_with("not found"))) return SessionStatus::Discarded;
        return httpStatus==409 ? SessionStatus::Save : SessionStatus::Unknown; // 409: already a recording.
    }
    SessionStatus UnsavedSessions::Report(const SessionSummary& session, const Server& server) {
        auto body=nlohmann::json{{"scope","LIVE"},{"controllerCallsign",session.controllerCallsign},
            {"startedAt",session.startedAt},{"capturedThrough",session.capturedThrough}};
        if (session.endedAt) body["endedAt"]=*session.endedAt;
        const auto answer=server.put(session.recordingId,body);
        if (!answer || !answer->is_object() || !answer->contains("status") || !answer->at("status").is_string()) return SessionStatus::Unknown;
        const auto status=answer->at("status").get<std::string>();
        if (status=="unsaved") return SessionStatus::Keep;
        if (status=="save" || status=="saved") return SessionStatus::Save;
        if (status=="discarded") return SessionStatus::Discarded;
        return SessionStatus::Unknown;
    }
    SessionStatus UnsavedSessions::Sync(const std::string& owner, const std::optional<SessionSummary>& running,
                                        long long nowMs, bool force, const Server& server) {
        // After an account switch the new controller's session may be running
        // while the caller still has the previous one's token. Registering it
        // with that would give it to them.
        const bool mine=running && running->owner==owner;
        const auto runningId=mine ? running->recordingId : std::string{};
        if (owner!=lastOwner) ended.clear();
        else if (!force && runningId==lastRunning && lastSync && nowMs-*lastSync<IntervalMs) return SessionStatus::Unknown;
        lastSync=nowMs;lastOwner=owner;lastRunning=runningId;
        const auto status=mine ? Report(*running,server) : SessionStatus::Unknown;

        // A folder or file that cannot be read or is in use is tried again next
        // time, and keeps neither the other sessions nor the answer waiting.
        std::vector<std::string> ids;
        try {ids=unsaved.SessionIds(owner);} catch (const std::exception&) {return status;}
        std::set<std::string> decided;
        std::erase_if(ended,[&ids](const auto& session) {return std::find(ids.begin(),ids.end(),session.first)==ids.end();});
        for (const auto& id : ids) {
            if (running && id==running->recordingId) continue;
            try {
                if (!ended.contains(id)) {
                    auto session=unsaved.Ended(owner,id);
                    if (!session) continue;
                    ended.emplace(id,EndedSession{std::move(*session)});
                }
                // Decided here, and carried out now or at a later attempt.
                const bool saved=unsaved.IsMarkedSaved(owner,id);
                if (!saved && !unsaved.IsMarkedDiscarded(owner,id)) continue;
                decided.insert(id);
                ended.at(id).undecided=false;
                auto decision=SessionStatus::Save;
                if (!saved) {
                    if (removeAudio) removeAudio(owner,id);
                    decision=server.discard(id);
                }
                if (decision==SessionStatus::Save) unsaved.MoveTo(uploads,owner,id);
                else if (decision==SessionStatus::Discarded) unsaved.Remove(owner,id,stop);
            } catch (const std::exception&) {}
        }
        if (ended.size()==decided.size()) return status;
        // One request covers every session the server already knows has ended.
        const auto answer=server.list();
        if (!answer || !answer->is_object() || !answer->contains("sessions") || !answer->at("sessions").is_array()) return status;
        std::map<std::string,SessionStatus> known;
        for (const auto& session : answer->at("sessions")) {
            if (!session.is_object() || !session.contains("id") || !session.at("id").is_string() ||
                !session.contains("endedAt") || !session.at("endedAt").is_number() ||
                !session.contains("saveRequested") || !session.at("saveRequested").is_boolean()) continue;
            known[session.at("id").get<std::string>()]=session.at("saveRequested").get<bool>() ? SessionStatus::Save : SessionStatus::Keep;
        }
        for (auto& [id,entry] : ended) {
            if (decided.contains(id)) continue;
            const auto found=known.find(id);
            const auto decision=found!=known.end() ? found->second : Report(entry.session,server);
            if (decision!=SessionStatus::Unknown) entry.undecided=decision==SessionStatus::Keep;
            try {
                if (decision==SessionStatus::Save) unsaved.MoveTo(uploads,owner,id);
                else if (decision==SessionStatus::Discarded) unsaved.Remove(owner,id,stop);
            } catch (const std::exception&) {}
        }
        return status;
    }
    std::vector<SessionSummary> UnsavedSessions::Undecided() const {
        std::vector<SessionSummary> sessions;
        for (const auto& [id,entry] : ended) if (entry.undecided) sessions.push_back(entry.session);
        return sessions;
    }
}
