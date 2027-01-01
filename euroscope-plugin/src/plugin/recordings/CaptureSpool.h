#pragma once
#include <atomic>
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

    // What the server needs to know of a session to keep its strip activity.
    struct SessionSummary {
        std::string owner, recordingId, controllerCallsign;
        long long startedAt=0, capturedThrough=0;
        std::optional<long long> endedAt;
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
        // At most MaxPending batches, those of the recording `first` before any
        // other, so a backlog does not hold up the recording in progress. Leaves
        // the recordings in `skip` out.
        std::vector<PendingBatch> Pending(const std::string& owner, std::size_t* quarantined=nullptr,
                                          const std::string& first={}, const std::vector<std::string>& skip={}) const;
        static constexpr std::size_t MaxPending=32;
        void Acknowledge(const PendingBatch& batch) const;
        // Returns how many unreadable files were quarantined. A session that
        // cannot be recovered does not keep the others from it; the first such
        // error is thrown at the end. Returns early once stop is set.
        std::size_t RecoverInterrupted(const std::atomic_bool* stop=nullptr) const;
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
        std::vector<std::string> SessionIds(const std::string& owner) const;
        // Describes a session that has ended. Empty while it runs, while another
        // running instance owns it, or while its last file cannot be read.
        std::optional<SessionSummary> Ended(const std::string& owner, const std::string& recordingId) const;
        // Marks a session as saved, so that is not forgotten if the move that
        // follows fails and the plugin closes. Does nothing if it is not here.
        void MarkSaved(const std::string& owner, const std::string& recordingId) const;
        bool IsMarkedSaved(const std::string& owner, const std::string& recordingId) const;
        // The same for a session to delete, until the server has discarded it too.
        void MarkDiscarded(const std::string& owner, const std::string& recordingId) const;
        bool IsMarkedDiscarded(const std::string& owner, const std::string& recordingId) const;
        // Moves a session with all its batches into another spool on the same
        // volume. Returns false when it is not here. Throws when it could not
        // be moved completely; calling it again continues.
        bool MoveTo(const CaptureSpool& destination, const std::string& owner, const std::string& recordingId) const;
        // Deletes a session, including its quarantined files. A long one can have
        // thousands: once stop is set it returns early, and calling it again
        // continues.
        void Remove(const std::string& owner, const std::string& recordingId, const std::atomic_bool* stop=nullptr) const;
        // Deletes every owner's sessions whose last batch is from before the
        // given time, and quarantined files last written before it. Returns how
        // many could not be read or deleted. Returns early once stop is set.
        std::size_t RemoveOlderThan(long long timeMs, const std::atomic_bool* stop=nullptr) const;
    private:
        // Locked: the file could not be opened or read, so its content is
        // unknown and it is retried later. Unreadable: it opened, but holds no
        // valid batch (empty, truncated or damaged).
        enum class Readability {Ok, Locked, Unreadable};
        static std::optional<PendingBatch> Load(const std::filesystem::path& path, Readability& state);
        void Mark(const std::string& owner, const std::string& recordingId, const char* marker) const;
        bool IsMarked(const std::string& owner, const std::string& recordingId, const char* marker) const;
        // The path of the last batch in a session's folder, or an empty one.
        static std::filesystem::path LastBatch(const std::filesystem::path& recording);
        std::size_t RecoverSession(const std::filesystem::path& recording, const std::atomic_bool* stop) const;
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
    };
}
