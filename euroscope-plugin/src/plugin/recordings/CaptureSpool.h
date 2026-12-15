#pragma once
#include <filesystem>
#include <nlohmann/json.hpp>
#include <string>
#include <optional>
#include <cstdint>
#include <vector>

namespace FlightStrips::recordings {
    struct PendingBatch {
        std::filesystem::path path;
        std::string owner;
        std::string recordingId;
        long long sequence;
        long long capturedThrough;
        nlohmann::json batch;
        unsigned long writerProcessId=0;
        std::uint64_t writerStartedAt=0;
    };

    // No EuroScope, HTTP, or authentication dependencies. Only the disk worker
    // writes batches; the uploader can acknowledge immutable files concurrently.
    class CaptureSpool {
    public:
        explicit CaptureSpool(std::filesystem::path root);
        void Persist(const std::string& owner, const std::string& recordingId,
                     long long sequence, const nlohmann::json& batch) const;
        // Unreadable files are moved to quarantine instead of halting the
        // queue; quarantined (when given) receives how many were moved. A file
        // that cannot be opened (locked by antivirus or a backup tool, or
        // denied) is left alone and, with the rest of its recording, skipped
        // for this pass.
        std::vector<PendingBatch> Pending(const std::string& owner, std::size_t* quarantined=nullptr) const;
        void Acknowledge(const PendingBatch& batch) const;
        // Returns how many unreadable files were quarantined.
        std::size_t RecoverInterrupted() const;
        // Moves a file the server can never accept, or that cannot be read,
        // out of the upload queue. It is kept under <root>/quarantine.
        void Quarantine(const std::filesystem::path& path) const;
        // Keeps a refused batch's place in the contiguous sequence: the
        // original is quarantined and the batch is replaced by the same
        // metadata without events.
        void StripEvents(const PendingBatch& batch) const;
        // The server is missing sequences [expected, batch.sequence). Requeues
        // an acknowledged copy or writes an empty placeholder for each missing
        // file; returns how many it supplied (0: all are still queued here).
        std::size_t FillGap(const PendingBatch& batch, long long expected) const;
    private:
        // Locked: the file could not be opened or read, so its content is
        // unknown and it is retried later. Unreadable: it opened, but holds no
        // valid batch (empty, truncated or damaged).
        enum class Readability {Ok, Locked, Unreadable};
        static std::optional<PendingBatch> Load(const std::filesystem::path& path, Readability& state);
        void PersistBatch(const std::string& owner, const std::string& id, long long sequence,
                          const nlohmann::json& batch, bool recovery) const;
        bool QuarantineUnreadable(const std::filesystem::path& path) const;
        // Quarantines an unreadable file, keeping its sequence with a
        // placeholder when possible, else moving it away. Returns false, and
        // leaves the file in place, when neither works; never throws.
        bool SetAside(const std::filesystem::path& path) const;
        bool QuarantineQuietly(const std::filesystem::path& path) const;
        std::filesystem::path QuarantineTarget(const std::filesystem::path& path) const;
        // Copies original into quarantine, then atomically replaces it with
        // temporary. On failure the original stays in place, so a sequence is
        // never missing from the queue.
        void ReplaceKeepingCopy(const std::filesystem::path& original, const std::filesystem::path& temporary) const;
        std::filesystem::path root;
        static PendingBatch Read(const std::filesystem::path& path);
    };
}
