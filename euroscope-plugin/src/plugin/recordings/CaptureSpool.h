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
        std::vector<PendingBatch> Pending(const std::string& owner) const;
        void Acknowledge(const PendingBatch& batch) const;
        void RecoverInterrupted() const;
    private:
        std::filesystem::path root;
        static PendingBatch Read(const std::filesystem::path& path);
    };
}
