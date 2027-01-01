#include "RadioAudioFiles.h"
#include <algorithm>
#include <array>
#include <cctype>
#include <cstdlib>
#include <cstring>
#include <set>
#include <stdexcept>
#include <string_view>
#include <system_error>

namespace FlightStrips::recordings {
    namespace {
        constexpr std::size_t kHeaderBytes = 44;
        // TrackAudio plays exact silence between transmissions; allow for dither.
        constexpr int kSilence = 4;
        constexpr long long kMaxJitterFrames = kAudioRate/50;
        constexpr long long kMaxClockShift = 10; // milliseconds

        bool IsQuiet(const std::span<const std::int16_t> samples) {
            return std::all_of(samples.begin(), samples.end(), [](const auto sample) { return std::abs(static_cast<int>(sample)) <= kSilence; });
        }
        nlohmann::json AudioLine(const std::string& stream, const std::string& file, const long long startedAt, const long long frames) {
            return {{"type", "audio"}, {"stream", stream}, {"file", file}, {"startedAt", startedAt}, {"endedAt", startedAt + FramesToMicros(frames)/1000}};
        }
        bool IsUpload(const std::filesystem::path& path) { return path.filename() == RadioAudioFiles::kUpload || path.filename() == RadioAudioFiles::kUploadPart; }
    }

    bool RadioAudioFiles::IsFolderName(const std::string& text) {
        return !text.empty() && std::all_of(text.begin(), text.end(), [](const unsigned char c) { return std::isalnum(c) || c == '-'; });
    }
    bool RadioAudioFiles::IsClip(const std::filesystem::path& path) {
        // UTF-8, because other files may have names that fit no code page.
        const auto name = path.u8string();
        std::u8string_view time(name);
        if (time.starts_with(u8"received-")) time.remove_prefix(9);
        else if (time.starts_with(u8"transmitted-")) time.remove_prefix(12);
        else return false;
        if (!time.ends_with(u8".wav")) return false;
        time.remove_suffix(4);
        return !time.empty() && time.size() <= 15 && std::all_of(time.begin(), time.end(), [](const auto c) { return c >= u8'0' && c <= u8'9'; });
    }

    RadioAudioFiles::Wav::Wav(const std::filesystem::path& path) : file_(path, std::ios::binary | std::ios::trunc) { UpdateHeader(); }
    void RadioAudioFiles::Wav::Write(const std::span<const std::int16_t> samples) {
        // WAV and every platform EuroScope runs on are little-endian.
        file_.write(reinterpret_cast<const char*>(samples.data()), static_cast<std::streamsize>(samples.size_bytes()));
        if (!file_) throw std::runtime_error("could not write audio");
        frames_ += static_cast<long long>(samples.size());
    }
    void RadioAudioFiles::Wav::Silence(long long frames) {
        static constexpr std::array<std::int16_t, 4800> zeros{};
        for (; frames > 0; frames -= static_cast<long long>(zeros.size()))
            Write(std::span(zeros).first(static_cast<std::size_t>(std::min<long long>(frames, zeros.size()))));
    }
    void RadioAudioFiles::Wav::UpdateHeader() {
        std::array<char, kHeaderBytes> header{};
        const auto text = [&](const std::size_t at, const char* value) { std::memcpy(header.data()+at, value, 4); };
        const auto number = [&](const std::size_t at, const std::uint32_t value, const std::size_t bytes) { std::memcpy(header.data()+at, &value, bytes); };
        const auto data = static_cast<std::uint32_t>(frames_*2);
        text(0, "RIFF"); number(4, data + kHeaderBytes - 8, 4); text(8, "WAVE");
        text(12, "fmt "); number(16, 16, 4); number(20, 1, 2); number(22, 1, 2);
        number(24, kAudioRate, 4); number(28, kAudioRate*2, 4); number(32, 2, 2); number(34, 16, 2);
        text(36, "data"); number(40, data, 4);
        file_.seekp(0);
        file_.write(header.data(), header.size());
        file_.seekp(0, std::ios::end);
        file_.flush();
        if (!file_) throw std::runtime_error("could not write audio");
    }

    RadioAudioFiles::RadioAudioFiles(std::filesystem::path directory, const nlohmann::json& session, Epoch epoch)
        : directory_(std::move(directory)), epoch_(std::move(epoch)) {
        std::filesystem::create_directories(directory_);
        // Appending: audio can be turned off and on again within one session.
        index_.open(directory_/kIndex, std::ios::binary | std::ios::app);
        auto line = session;
        line["type"] = "session";
        line["version"] = 1;
        line["sampleRate"] = kAudioRate;
        Line(line);
    }
    RadioAudioFiles::~RadioAudioFiles() { try { Close(); } catch (...) {} }
    void RadioAudioFiles::Line(const nlohmann::json& line) {
        index_ << line.dump(-1, ' ', false, nlohmann::json::error_handler_t::replace) << '\n';
        index_.flush();
        if (!index_) throw std::runtime_error("could not write the audio index");
    }
    std::filesystem::path RadioAudioFiles::Name(const char* stream, long long startedAt) const {
        for (;; ++startedAt) {
            auto path = directory_/(std::string(stream)+"-"+std::to_string(startedAt)+".wav");
            if (!std::filesystem::exists(path)) return path;
        }
    }
    void RadioAudioFiles::Listed(const char* stream, const std::filesystem::path& path, const long long startedAt, const long long frames) {
        Line(AudioLine(stream, path.filename().string(), startedAt, frames));
    }
    void RadioAudioFiles::EndReceived() {
        if (!received_) return;
        received_->UpdateHeader();
        const auto frames = received_->Frames();
        received_.reset();
        Listed("received", receivedPath_, receivedStartedAt_, frames);
    }
    void RadioAudioFiles::Received(const Micros start, std::span<const std::int16_t> samples) {
        if (received_) {
            const auto missing = MicrosToFrames(start - receivedStart_) - received_->Frames();
            // A file has one start time, so a corrected clock needs a new one.
            const auto shift = epoch_(start) - receivedStartedAt_ - (start - receivedStart_)/1000;
            if (missing > MicrosToFrames(kMaxPause) || start - receivedStart_ >= kMaxLength || std::abs(shift) > kMaxClockShift) EndReceived();
            else if (missing > kMaxJitterFrames) received_->Silence(missing);
        }
        const bool quiet = IsQuiet(samples);
        if (!received_) {
            if (quiet) return;
            receivedStart_ = start;
            receivedStartedAt_ = epoch_(start);
            receivedPath_ = Name("received", receivedStartedAt_);
            received_ = std::make_unique<Wav>(receivedPath_);
            quietFrames_ = 0;
        }
        received_->Write(samples);
        quietFrames_ = quiet ? quietFrames_ + static_cast<long long>(samples.size()) : 0;
        if (quietFrames_ >= MicrosToFrames(kMaxPause)) EndReceived();
    }
    void RadioAudioFiles::Add(const RadioTransmission& transmission) {
        const auto startedAt = epoch_(transmission.begin);
        // The clock may have been corrected in between, and received audio then
        // continues in a file with the new time. A press is always one file.
        const auto endedAt = transmission.samples.empty() ? std::max(startedAt, epoch_(transmission.end))
                                                          : startedAt + (transmission.end - transmission.begin)/1000;
        nlohmann::json line{{"type", "transmission"}, {"direction", transmission.received ? "received" : "transmitted"},
            {"frequencies", transmission.frequencies}, {"startedAt", startedAt},
            {"endedAt", endedAt}, {"endReason", transmission.endReason}};
        if (!transmission.callsign.empty()) line["callsign"] = transmission.callsign;
        if (!transmission.samples.empty()) {
            const auto path = Name("transmitted", startedAt);
            Wav wav(path);
            wav.Write(transmission.samples);
            wav.UpdateHeader();
            Listed("transmitted", path, startedAt, wav.Frames());
            line["file"] = path.filename().string();
        }
        Line(line);
    }
    void RadioAudioFiles::Flush() { if (received_) received_->UpdateHeader(); }
    void RadioAudioFiles::Close() { EndReceived(); }

    std::vector<nlohmann::json> RadioAudioFiles::ReadIndex(const std::filesystem::path& directory) {
        std::ifstream file(directory/kIndex, std::ios::binary);
        if (!file) throw std::runtime_error("could not read the audio index");
        std::vector<nlohmann::json> lines;
        // A line without its end is still being written.
        for (std::string line; std::getline(file, line) && !file.eof();) {
            auto json = nlohmann::json::parse(line, nullptr, false);
            lines.push_back(json.is_object() ? std::move(json) : nlohmann::json());
        }
        return lines;
    }
    bool RadioAudioFiles::ListUnlisted(const std::filesystem::path& directory, const std::filesystem::file_time_type limit) {
        std::set<std::string> listed;
        for (const auto& line : ReadIndex(directory))
            if (const auto file = line.find("file"); file != line.end() && file->is_string()) listed.insert(file->get<std::string>());
        std::string added;
        for (const auto& file : std::filesystem::directory_iterator(directory)) {
            const auto name = file.path().filename();
            if (!IsClip(name) || listed.contains(name.string()) || file.last_write_time() >= limit || file.file_size() <= kHeaderBytes) continue;
            const auto text = name.stem().string();
            const auto dash = text.find('-');
            added += AudioLine(text.substr(0, dash), name.string(), std::stoll(text.substr(dash + 1)),
                               static_cast<long long>((file.file_size() - kHeaderBytes)/2)).dump() + '\n';
        }
        if (added.empty()) return false;
        // The audio is as old as it was: it is deleted by its age.
        const auto written = std::filesystem::last_write_time(directory/kIndex);
        {
            // The crash may also have cut off the last line.
            std::ofstream index(directory/kIndex, std::ios::binary | std::ios::app);
            index << '\n' << added;
            index.flush();
            if (!index) throw std::runtime_error("could not write the audio index");
        }
        std::filesystem::last_write_time(directory/kIndex, written);
        return true;
    }

    void RadioAudioFiles::Remove(const std::filesystem::path& root, const std::string& owner, const std::string& recordingId) {
        namespace fs = std::filesystem;
        const auto session = root/owner/recordingId;
        if (!fs::is_directory(session) || fs::is_symlink(session)) return;
        std::vector<fs::path> files;
        for (const auto& file : fs::directory_iterator(session)) {
            // First what permits the upload, in case a later file is in use.
            if (IsUpload(file.path())) files.insert(files.begin(), file.path());
            else if (IsClip(file.path().filename()) || file.path().filename() == kIndex) files.push_back(file.path());
        }
        for (const auto& file : files) fs::remove(file);
        if (fs::is_empty(session)) fs::remove(session);
    }
    void RadioAudioFiles::RemoveBefore(const std::filesystem::path& root, const std::filesystem::file_time_type limit) {
        namespace fs = std::filesystem;
        std::error_code error;
        for (fs::directory_iterator owner(root, error), end; !error && owner != end; owner.increment(error)) {
            std::error_code ignored;
            if (!owner->is_directory(ignored) || owner->is_symlink(ignored)) continue;
            std::error_code inner;
            for (fs::directory_iterator session(owner->path(), inner); !inner && session != end; session.increment(inner)) {
                if (!session->is_directory(ignored) || session->is_symlink(ignored)) continue;
                // A session is deleted as a whole, by its newest file.
                std::vector<fs::path> files;
                bool keep = false;
                std::error_code listing;
                for (fs::directory_iterator file(session->path(), listing); !listing && file != end; file.increment(listing)) {
                    // Written long after the audio, so its age says nothing.
                    if (IsUpload(file->path())) { files.push_back(file->path()); continue; }
                    if (!IsClip(file->path().filename()) && file->path().filename() != kIndex) continue;
                    std::error_code unknown;
                    const auto written = file->last_write_time(unknown);
                    if (unknown || written >= limit) { keep = true; break; }
                    files.push_back(file->path());
                }
                if (keep || listing) continue;
                for (const auto& file : files) fs::remove(file, ignored);
                fs::remove(session->path(), ignored);
            }
        }
    }
}
