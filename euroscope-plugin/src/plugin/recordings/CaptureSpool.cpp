#include "CaptureSpool.h"
#include <algorithm>
#include <fstream>
#include <iomanip>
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
        if (!SafeComponent(owner) || !SafeComponent(id) || sequence < 0)
            throw std::invalid_argument("Invalid recording spool identity");
        const auto directory = root / owner / id;
        std::filesystem::create_directories(directory);
        std::ostringstream name;
        name << std::setw(12) << std::setfill('0') << sequence;
        const auto target = directory / (name.str() + ".json");
        auto temporary = target;
        temporary += ".tmp";
        const auto capturedThrough = batch.value("capturedThrough",
            std::chrono::duration_cast<std::chrono::milliseconds>(std::chrono::system_clock::now().time_since_epoch()).count());
        const auto [processId,processStart]=WriterIdentity();
        const auto content = nlohmann::json{{"owner",owner},{"recordingId",id},{"capturedThrough",capturedThrough},
            {"writerProcessId",processId},{"writerStartedAt",processStart},
            {"sequence",sequence},{"batch",batch}}.dump(-1,' ',false,nlohmann::json::error_handler_t::replace);
        if (std::filesystem::exists(target)) {
            if (Read(target).batch != batch) throw std::runtime_error("Conflicting recording spool batch");
            return;
        }
        {
            std::ofstream out(temporary, std::ios::binary | std::ios::trunc);
            out.exceptions(std::ios::badbit | std::ios::failbit);
            out.write(content.data(), static_cast<std::streamsize>(content.size()));
            out.flush();
        }
        // Same-directory rename publishes only fully written batches. A process
        // crash can leave a .tmp, which is recovered on the next launch.
        std::filesystem::rename(temporary, target);
    }
    PendingBatch CaptureSpool::Read(const std::filesystem::path& path) {
        std::ifstream in(path, std::ios::binary);
        in.exceptions(std::ios::badbit | std::ios::failbit);
        const auto json = nlohmann::json::parse(in);
        return {path,json.at("owner").get<std::string>(),json.at("recordingId").get<std::string>(),
            json.at("sequence").get<long long>(),json.at("capturedThrough").get<long long>(),json.at("batch"),
            json.value("writerProcessId",0UL),json.value("writerStartedAt",std::uint64_t{0})};
    }
    std::vector<PendingBatch> CaptureSpool::Pending(const std::string& owner) const {
        std::vector<PendingBatch> batches;
        if (!SafeComponent(owner) || !std::filesystem::exists(root / owner)) return batches;
        std::vector<std::filesystem::path> paths;
        for (const auto& entry : std::filesystem::recursive_directory_iterator(root / owner)) {
            if (entry.is_regular_file() && entry.path().extension() == ".json") {
                paths.push_back(entry.path());
            }
        }
        std::sort(paths.begin(),paths.end());
        for (const auto& path : paths) {
                auto batch = Read(path);
                if (batch.owner != owner) throw std::runtime_error("Recording spool owner mismatch");
                batches.push_back(std::move(batch));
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
            if (!std::filesystem::exists(batch.path) && std::filesystem::exists(ack)) return;
            throw;
        }
        // Keep the latest acknowledgement as a tiny recovery checkpoint, even
        // when there are no pending files. Never delete unacknowledged files.
        for (const auto& entry : std::filesystem::directory_iterator(ack.parent_path())) {
            if (entry.path().extension()==".acked" && entry.path()!=ack) {
                const auto previous = Read(entry.path());
                if (previous.sequence < batch.sequence) std::filesystem::remove(entry.path());
            }
        }
    }
    void CaptureSpool::RecoverInterrupted() const {
        if (!std::filesystem::exists(root)) return;
        // Run before this instance's workers process new sessions. Another
        // EuroScope process sharing the directory keeps its own capture alive.
        for (const auto& owner : std::filesystem::directory_iterator(root)) {
            if (!owner.is_directory()) continue;
            for (const auto& recording : std::filesystem::directory_iterator(owner.path())) {
                if (!recording.is_directory()) continue;
                std::optional<PendingBatch> last;
                std::vector<std::filesystem::path> temporary;
                for (const auto& entry : std::filesystem::directory_iterator(recording.path())) {
                    const auto extension=entry.path().extension();
                    if (extension!=".json" && extension!=".acked" && extension!=".tmp") continue;
                    try {
                        auto batch=Read(entry.path());
                        if (!last || batch.sequence > last->sequence) last=std::move(batch);
                        if (extension==".tmp") temporary.push_back(entry.path());
                    } catch (const nlohmann::json::exception&) {
                        if (extension!=".tmp") throw;
                    }
                }
                if (!last || OtherWriterIsAlive(*last)) continue;
                for (const auto& path : temporary) {
                    auto finalPath=path;finalPath.replace_extension("");
                    if (!std::filesystem::exists(finalPath)) std::filesystem::rename(path,finalPath);
                }
                if (!last || last->batch.contains("endedAt")) continue;
                auto end=last->capturedThrough;
                for (const auto& event : last->batch.at("events")) end=std::max(end,event.at("time").get<long long>());
                auto finalBatch=last->batch;
                finalBatch["endedAt"]=end;
                finalBatch["capturedThrough"]=end;
                finalBatch["interrupted"]=true;
                finalBatch["events"]=nlohmann::json::array();
                Persist(last->owner,last->recordingId,last->sequence+1,finalBatch);
            }
        }
    }
}
