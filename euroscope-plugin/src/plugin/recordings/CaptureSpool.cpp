#include "CaptureSpool.h"
#include <algorithm>
#include <fstream>
#include <iomanip>
#include <iterator>
#include <memory>
#include <sstream>
#include <stdexcept>
#include <chrono>
#ifdef _WIN32
#ifndef NOMINMAX
#define NOMINMAX 1
#endif
#include <Windows.h>
#endif

namespace FlightStrips::recordings {
    namespace {
        std::pair<unsigned long,std::uint64_t> WriterIdentity() {
#ifdef _WIN32
            FILETIME created{},exited{},kernel{},user{};
            GetProcessTimes(GetCurrentProcess(),&created,&exited,&kernel,&user);
            return {GetCurrentProcessId(),(static_cast<std::uint64_t>(created.dwHighDateTime)<<32)|created.dwLowDateTime};
#else
            return {0,0};
#endif
        }
        bool OtherWriterIsAlive(const PendingBatch& batch) {
#ifdef _WIN32
            if (batch.writerProcessId==0 || batch.writerProcessId==GetCurrentProcessId()) return false;
            const auto process=OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION|SYNCHRONIZE,FALSE,batch.writerProcessId);
            if (!process) return GetLastError()==ERROR_ACCESS_DENIED;
            FILETIME created{},exited{},kernel{},user{};
            const bool read=GetProcessTimes(process,&created,&exited,&kernel,&user)!=0;
            const auto started=(static_cast<std::uint64_t>(created.dwHighDateTime)<<32)|created.dwLowDateTime;
            const bool alive=read && started==batch.writerStartedAt && WaitForSingleObject(process,0)==WAIT_TIMEOUT;
            CloseHandle(process);
            return alive;
#else
            return false;
#endif
        }
        // Writes and forces the data to disk before the caller's rename, so a
        // power loss cannot publish an empty or partial batch file.
        void WriteDurably(const std::filesystem::path& path, const std::string& content) {
#ifdef _WIN32
            const auto file=CreateFileW(path.c_str(),GENERIC_WRITE,0,nullptr,CREATE_ALWAYS,FILE_ATTRIBUTE_NORMAL,nullptr);
            if (file==INVALID_HANDLE_VALUE) throw std::runtime_error("Could not create recording spool file");
            DWORD written=0;
            const bool ok=WriteFile(file,content.data(),static_cast<DWORD>(content.size()),&written,nullptr)!=0 &&
                written==content.size() && FlushFileBuffers(file)!=0;
            CloseHandle(file);
            if (!ok) throw std::runtime_error("Could not write recording spool file");
#else
            std::ofstream out(path, std::ios::binary | std::ios::trunc);
            out.exceptions(std::ios::badbit | std::ios::failbit);
            out.write(content.data(), static_cast<std::streamsize>(content.size()));
            out.flush();
#endif
        }
        // Same-directory replace that never leaves the target missing.
        void AtomicReplace(const std::filesystem::path& from, const std::filesystem::path& to) {
#ifdef _WIN32
            if (!MoveFileExW(from.c_str(),to.c_str(),MOVEFILE_REPLACE_EXISTING|MOVEFILE_WRITE_THROUGH))
                throw std::runtime_error("Could not replace recording spool file");
#else
            std::filesystem::rename(from,to);
#endif
        }
        std::string SequenceName(long long sequence) {
            std::ostringstream name;
            name << std::setw(12) << std::setfill('0') << sequence;
            return name.str();
        }
        bool SafeComponent(const std::string& value) {
            return !value.empty() && value.size() <= 64 &&
                std::all_of(value.begin(), value.end(), [](unsigned char ch) {
                    return (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'z') ||
                           (ch >= 'A' && ch <= 'Z') || ch == '-' || ch == '_';
                });
        }
    }
    CaptureSpool::CaptureSpool(std::filesystem::path directory) : root(std::move(directory)) {}

    void CaptureSpool::Persist(const std::string& owner, const std::string& id,
                               long long sequence, const nlohmann::json& batch) const {
        PersistBatch(owner,id,sequence,batch,false);
    }
    void CaptureSpool::PersistBatch(const std::string& owner, const std::string& id,
                                    long long sequence, const nlohmann::json& batch, bool recovery) const {
        if (!SafeComponent(owner) || !SafeComponent(id) || sequence < 0)
            throw std::invalid_argument("Invalid recording spool identity");
        const auto directory = root / owner / id;
        std::filesystem::create_directories(directory);
        const auto target = directory / (SequenceName(sequence) + ".json");
        auto temporary = target;
        temporary += ".tmp";
        const auto capturedThrough = batch.value("capturedThrough",
            std::chrono::duration_cast<std::chrono::milliseconds>(std::chrono::system_clock::now().time_since_epoch()).count());
        // Recovery runs for every account. The recovering process may never
        // sign in as the owner, so another instance must be free to upload.
        const auto [processId,processStart]=recovery ? std::make_pair(0UL,std::uint64_t{0}) : WriterIdentity();
        const auto content = nlohmann::json{{"owner",owner},{"recordingId",id},{"capturedThrough",capturedThrough},
            {"writerProcessId",processId},{"writerStartedAt",processStart},
            {"sequence",sequence},{"batch",batch}}.dump(-1,' ',false,nlohmann::json::error_handler_t::replace);
        if (std::filesystem::exists(target)) {
            Readability state;
            const auto existing=Load(target,state);
            // A locked file's content is unknown: retry later, never replace it.
            if (state==Readability::Locked) throw std::runtime_error("Recording spool file is locked");
            if (existing && existing->batch != batch) throw std::runtime_error("Conflicting recording spool batch");
            if (existing) return;
            WriteDurably(temporary, content);
            ReplaceKeepingCopy(target, temporary);
            return;
        }
        WriteDurably(temporary, content);
        // Same-directory rename publishes only fully written batches. A process
        // crash can leave a .tmp, which is recovered on the next launch.
        AtomicReplace(temporary, target);
    }
    std::optional<PendingBatch> CaptureSpool::Load(const std::filesystem::path& path, Readability& state) {
        std::string content;
        {
#ifdef _WIN32
            // A scan must not prevent another instance renaming an immutable
            // batch to its checkpoint while we read the writer identity.
            state=Readability::Locked;
            const auto handle=CreateFileW(path.c_str(),GENERIC_READ,FILE_SHARE_READ|FILE_SHARE_DELETE,
                                          nullptr,OPEN_EXISTING,FILE_ATTRIBUTE_NORMAL,nullptr);
            if (handle==INVALID_HANDLE_VALUE) return std::nullopt;
            const std::unique_ptr<void,decltype(&CloseHandle)> file(handle,&CloseHandle);
            char buffer[8192];
            DWORD count=0;
            do {
                if (!ReadFile(file.get(),buffer,sizeof(buffer),&count,nullptr)) return std::nullopt;
                content.append(buffer,count);
            } while (count!=0);
#else
            std::ifstream in(path, std::ios::binary);
            if (!in.is_open()) {state=Readability::Locked;return std::nullopt;}
            content.assign(std::istreambuf_iterator<char>(in),std::istreambuf_iterator<char>());
            if (in.bad()) {state=Readability::Locked;return std::nullopt;}
#endif
        }
        try {
            const auto json=nlohmann::json::parse(content);
            PendingBatch batch{path,json.at("owner").get<std::string>(),json.at("recordingId").get<std::string>(),
                json.at("sequence").get<long long>(),json.at("capturedThrough").get<long long>(),json.at("batch"),
                json.value("writerProcessId",0UL),json.value("writerStartedAt",std::uint64_t{0})};
            state=Readability::Ok;
            return batch;
        } catch (const nlohmann::json::exception&) {
            state=Readability::Unreadable;
            return std::nullopt;
        }
    }
    bool CaptureSpool::QuarantineQuietly(const std::filesystem::path& path) const {
        try {Quarantine(path);return true;}
        catch (const std::exception&) {return false;}
    }
    bool CaptureSpool::SetAside(const std::filesystem::path& path) const {
        try {return QuarantineUnreadable(path);}
        catch (const std::exception&) {}
        // No placeholder could be written (or the copy into quarantine
        // failed): move the file away instead. The server then reports the
        // gap and FillGap supplies the sequence.
        return QuarantineQuietly(path);
    }
    std::filesystem::path CaptureSpool::QuarantineTarget(const std::filesystem::path& path) const {
        const auto directory=root/"quarantine";
        std::filesystem::create_directories(directory);
        const auto recording=path.parent_path();
        const auto stem=recording.parent_path().filename().string()+"-"+recording.filename().string()+"-"+path.filename().string();
        auto target=directory/stem;
        for (int attempt=1;std::filesystem::exists(target);++attempt) target=directory/(stem+"."+std::to_string(attempt));
        return target;
    }
    void CaptureSpool::Quarantine(const std::filesystem::path& path) const {
        std::filesystem::rename(path,QuarantineTarget(path));
    }
    void CaptureSpool::ReplaceKeepingCopy(const std::filesystem::path& original, const std::filesystem::path& temporary) const {
        try {
            std::filesystem::copy_file(original,QuarantineTarget(original));
            AtomicReplace(temporary,original);
        } catch (...) {
            std::error_code ignored;
            std::filesystem::remove(temporary,ignored);
            throw;
        }
    }
    bool CaptureSpool::QuarantineUnreadable(const std::filesystem::path& path) const {
        // Keep the recording's sequence contiguous: an unreadable batch is
        // replaced by an empty one with the metadata of a readable sibling, so
        // later batches are not refused as a gap.
        long long sequence=-1;
        try {sequence=std::stoll(path.stem().string());} catch (const std::exception&) {}
        std::optional<PendingBatch> sibling;
        long long checkpoint=-1;
        if (sequence>=0) {
            for (const auto& entry : std::filesystem::directory_iterator(path.parent_path())) {
                const auto extension=entry.path().extension();
                if (entry.path()==path || (extension!=".json" && extension!=".acked")) continue;
                Readability state;
                auto batch=Load(entry.path(),state);
                if (state==Readability::Locked) return false;
                if (!batch) continue;
                if (OtherWriterIsAlive(*batch)) return false;
                if (batch->sequence<sequence) checkpoint=std::max(checkpoint,batch->capturedThrough);
                if (!sibling) sibling=std::move(batch);
            }
        }
        // Without a readable sibling there is no metadata for a placeholder,
        // and nothing else of this recording to keep in sequence.
        if (!sibling || !sibling->batch.contains("startedAt")) {Quarantine(path);return true;}
        auto placeholder=nlohmann::json{{"scope",sibling->batch.value("scope","LIVE")},{"startedAt",sibling->batch.at("startedAt")},
            {"controllerCallsign",sibling->batch.value("controllerCallsign","")},{"events",nlohmann::json::array()}};
        const auto startedAt=placeholder["startedAt"].get<long long>();
        placeholder["capturedThrough"]=std::max(checkpoint,startedAt);
        const auto content=nlohmann::json{{"owner",sibling->owner},{"recordingId",sibling->recordingId},
            {"capturedThrough",placeholder["capturedThrough"]},{"writerProcessId",sibling->writerProcessId},{"writerStartedAt",sibling->writerStartedAt},
            {"sequence",sequence},{"batch",placeholder}}.dump();
        auto temporary=path;
        temporary+=".tmp";
        WriteDurably(temporary,content);
        ReplaceKeepingCopy(path,temporary);
        return true;
    }
    void CaptureSpool::StripEvents(const PendingBatch& batch) const {
        nlohmann::json content;
        {
            std::ifstream in(batch.path, std::ios::binary);
            in.exceptions(std::ios::badbit | std::ios::failbit);
            content=nlohmann::json::parse(in);
        }
        content["batch"]["events"]=nlohmann::json::array();
        auto temporary=batch.path;
        temporary+=".tmp";
        WriteDurably(temporary,content.dump(-1,' ',false,nlohmann::json::error_handler_t::replace));
        ReplaceKeepingCopy(batch.path,temporary);
    }
    std::size_t CaptureSpool::FillGap(const PendingBatch& batch, long long expected) const {
        std::size_t supplied=0;
        const auto directory=batch.path.parent_path();
        const auto startedAt=batch.batch.at("startedAt").get<long long>();
        for (auto sequence=std::max(expected,0LL);sequence<batch.sequence;++sequence) {
            const auto target=directory/(SequenceName(sequence)+".json");
            if (std::filesystem::exists(target)) continue;
            auto acknowledged=target;
            acknowledged.replace_extension(".acked");
            if (std::filesystem::exists(acknowledged)) {
                // The server lost a batch it acknowledged: send it again.
                AtomicReplace(acknowledged,target);
            } else {
                const auto placeholder=nlohmann::json{{"scope",batch.batch.value("scope","LIVE")},{"startedAt",startedAt},
                    {"controllerCallsign",batch.batch.value("controllerCallsign","")},{"capturedThrough",startedAt},
                    {"events",nlohmann::json::array()}};
                const auto content=nlohmann::json{{"owner",batch.owner},{"recordingId",batch.recordingId},
                    {"capturedThrough",startedAt},{"writerProcessId",batch.writerProcessId},{"writerStartedAt",batch.writerStartedAt},
                    {"sequence",sequence},{"batch",placeholder}}.dump();
                auto temporary=target;
                temporary+=".tmp";
                WriteDurably(temporary,content);
                AtomicReplace(temporary,target);
            }
            ++supplied;
        }
        return supplied;
    }
    std::vector<PendingBatch> CaptureSpool::Pending(const std::string& owner, std::size_t* quarantined) const {
        std::vector<PendingBatch> batches;
        if (!SafeComponent(owner) || !std::filesystem::exists(root / owner)) return batches;
        std::vector<std::filesystem::path> paths;
        for (const auto& entry : std::filesystem::recursive_directory_iterator(root / owner)) {
            if (entry.is_regular_file() && entry.path().extension() == ".json") {
                paths.push_back(entry.path());
            }
        }
        std::sort(paths.begin(),paths.end());
        // Recordings with a file that is skipped this pass: their later
        // batches wait too, so a skipped file never turns into a gap.
        std::vector<std::filesystem::path> held;
        const auto hold=[&](const std::filesystem::path& recording) {held.push_back(recording);};
        for (const auto& path : paths) {
            const auto recording=path.parent_path();
            if (std::find(held.begin(),held.end(),recording)!=held.end()) continue;
            Readability state;
            auto batch=Load(path,state);
            if (state==Readability::Locked) {hold(recording);continue;}
            if (!batch) {
                if (!SetAside(path)) {hold(recording);continue;}
                if (quarantined) ++*quarantined;
                // A placeholder now holds this sequence; if the file was moved
                // away instead, the server's gap answer supplies it.
                batch=Load(path,state);
                if (!batch) continue;
            }
            if (batch->owner != owner) {
                if (!QuarantineQuietly(path)) {hold(recording);continue;}
                if (quarantined) ++*quarantined;
                continue;
            }
            // Leave this recording to its live writer, including later sequences.
            if (OtherWriterIsAlive(*batch)) {hold(recording);continue;}
            batches.push_back(std::move(*batch));
            if (batches.size()>=32) break;
        }
        std::sort(batches.begin(),batches.end(),[](const auto& left,const auto& right) {
            return left.recordingId == right.recordingId ? left.sequence < right.sequence : left.recordingId < right.recordingId;
        });
        return batches;
    }
    void CaptureSpool::Acknowledge(const PendingBatch& batch) const {
        auto ack = batch.path;
        ack.replace_extension(".acked");
        try { std::filesystem::rename(batch.path,ack); }
        catch (const std::filesystem::filesystem_error&) {
            // Two EuroScope processes for the same owner may upload the same
            // immutable batch. Server idempotency makes either acknowledgement valid.
            if (!std::filesystem::exists(batch.path)) {
                // A faster uploader may already have pruned this checkpoint.
                for (const auto& entry : std::filesystem::directory_iterator(ack.parent_path())) {
                    if (entry.path().extension()!=".acked") continue;
                    Readability state;
                    const auto checkpoint=Load(entry.path(),state);
                    if (checkpoint && checkpoint->owner==batch.owner && checkpoint->recordingId==batch.recordingId &&
                        checkpoint->sequence>=batch.sequence) return;
                }
            }
            throw;
        }
        // Keep the latest acknowledgement as a tiny recovery checkpoint, even
        // when there are no pending files. Never delete unacknowledged files.
        for (const auto& entry : std::filesystem::directory_iterator(ack.parent_path())) {
            if (entry.path().extension()==".acked" && entry.path()!=ack) {
                Readability state;
                const auto previous = Load(entry.path(),state);
                if (state==Readability::Unreadable) QuarantineQuietly(entry.path());
                else if (previous && previous->sequence < batch.sequence) {
                    std::error_code ignored;
                    std::filesystem::remove(entry.path(),ignored);
                }
            }
        }
    }
    std::size_t CaptureSpool::RecoverInterrupted() const {
        std::size_t quarantined=0;
        if (!std::filesystem::exists(root)) return quarantined;
        // Run before this instance's workers process new sessions. Another
        // EuroScope process sharing the directory keeps its own capture alive.
        for (const auto& owner : std::filesystem::directory_iterator(root)) {
            if (!owner.is_directory() || owner.path().filename()=="quarantine") continue;
            for (const auto& recording : std::filesystem::directory_iterator(owner.path())) {
                if (!recording.is_directory()) continue;
                std::optional<PendingBatch> last;
                std::vector<std::filesystem::path> temporary, unreadable;
                bool locked=false;
                for (const auto& entry : std::filesystem::directory_iterator(recording.path())) {
                    const auto extension=entry.path().extension();
                    if (extension!=".json" && extension!=".acked" && extension!=".tmp") continue;
                    Readability state;
                    auto batch=Load(entry.path(),state);
                    if (state==Readability::Locked) {locked=true;continue;}
                    if (!batch) {
                        // A partial .tmp is an unfinished write and never uploaded.
                        if (extension!=".tmp") unreadable.push_back(entry.path());
                        continue;
                    }
                    if (!last || batch->sequence > last->sequence) last=std::move(*batch);
                    if (extension==".tmp") temporary.push_back(entry.path());
                }
                // Without every file's content the latest sequence is unknown:
                // leave this recording for the next launch.
                if (locked || (last && OtherWriterIsAlive(*last))) continue;
                for (const auto& path : unreadable) {
                    if (!SetAside(path)) {locked=true;continue;}
                    ++quarantined;
                }
                if (locked) continue;
                if (!unreadable.empty()) {
                    // Re-read: placeholders may now be the latest batch.
                    last.reset();
                    for (const auto& entry : std::filesystem::directory_iterator(recording.path())) {
                        const auto extension=entry.path().extension();
                        if (extension!=".json" && extension!=".acked" && extension!=".tmp") continue;
                        Readability state;
                        auto batch=Load(entry.path(),state);
                        if (state==Readability::Locked) {locked=true;break;}
                        if (batch && (!last || batch->sequence > last->sequence)) last=std::move(batch);
                    }
                }
                if (locked || !last || OtherWriterIsAlive(*last)) continue;
                for (const auto& path : temporary) {
                    auto finalPath=path;finalPath.replace_extension("");
                    // An existing final file wins: the .tmp is a replacement
                    // interrupted before its atomic swap.
                    if (!std::filesystem::exists(finalPath)) std::filesystem::rename(path,finalPath);
                    else std::filesystem::remove(path);
                }
                if (!last || last->batch.contains("endedAt")) continue;
                auto end=last->capturedThrough;
                for (const auto& event : last->batch.at("events")) end=std::max(end,event.at("time").get<long long>());
                auto finalBatch=last->batch;
                finalBatch["endedAt"]=end;
                finalBatch["capturedThrough"]=end;
                finalBatch["interrupted"]=true;
                finalBatch["events"]=nlohmann::json::array();
                PersistBatch(last->owner,last->recordingId,last->sequence+1,finalBatch,true);
            }
        }
        return quarantined;
    }
}
