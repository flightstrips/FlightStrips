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
        // queue; quarantined (when given) receives how many were moved.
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
    private:
        void QuarantineUnreadable(const std::filesystem::path& path) const;
        std::filesystem::path root;
        static PendingBatch Read(const std::filesystem::path& path);
    };
}
