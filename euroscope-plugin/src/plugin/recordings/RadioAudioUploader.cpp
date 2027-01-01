#include "RadioAudioUploader.h"
#include "Logger.hpp"
#include "OpusFile.h"
#include <algorithm>
#include <stdexcept>

namespace FlightStrips::recordings {
    namespace {
        constexpr auto kOpen = "open", kOff = "off", kRefused = "refused";
        constexpr std::size_t kMaxTransmissions = 200; // the server takes 500

        constexpr auto kUploading = "This session's radio audio is uploaded with the session, if you record or save it. Only you can play it, in Playback.";
        constexpr auto kFull = "The rest of this session's radio audio is not uploaded: there is no more room for it on the server. It is still saved on this PC.";

        long long Now() {
            return std::chrono::duration_cast<std::chrono::milliseconds>(std::chrono::system_clock::now().time_since_epoch()).count();
        }
        // For intervals: does not change when the PC's clock is corrected.
        long long Ticks() {
            return std::chrono::duration_cast<std::chrono::milliseconds>(std::chrono::steady_clock::now().time_since_epoch()).count();
        }
        long long Time(const nlohmann::json& line) {
            const auto time = line.find("startedAt");
            return time != line.end() && time->is_number_integer() ? time->get<long long>() : 0;
        }
        bool Is(const nlohmann::json& line, const char* type) {
            const auto value = line.find("type");
            return value != line.end() && *value == type;
        }
    }

    RadioAudioUploader::RadioAudioUploader(std::filesystem::path root, std::string apiOrigin, Enabled enabled, SignedIn signedIn,
        CurrentSession session, Notify notify, Put put, Options options)
        : root_(std::move(root)), apiOrigin_(std::move(apiOrigin)), enabled_(std::move(enabled)), signedIn_(std::move(signedIn)),
          current_(std::move(session)), notify_(std::move(notify)), put_(std::move(put)), options_(options) {
        worker_ = std::thread(&RadioAudioUploader::Run, this);
    }
    RadioAudioUploader::~RadioAudioUploader() { Stop(); }
    void RadioAudioUploader::Stop() {
        {
            const std::lock_guard lock(mutex_);
            stopping_ = true;
            cancel_ = true;
        }
        changed_.notify_all();
        if (worker_.joinable()) worker_.join();
    }
    void RadioAudioUploader::Update() {
        const bool on = enabled_() && !apiOrigin_.empty();
        auto account = on ? signedIn_() : Account{};
        auto session = on ? current_() : std::nullopt;
        std::vector<std::string> notices;
        bool wake = false;
        {
            const std::lock_guard lock(mutex_);
            if (stopping_) return;
            // Not if it was already on when EuroScope started.
            const auto turnedOnAt = on && on_ == false ? Now() : 0;
            if (session && (!session_ || session_->id != session->id)) allowed_.push_back({*session, turnedOnAt});
            if (on_ != on) {
                if (!on) {
                    turnedOff_ = true;
                    allowed_.clear();
                }
                on_ = on;
                wake = woken_ = true;
            }
            if (!on || account.cid != account_.cid) cancel_ = true;
            account_ = std::move(account);
            session_ = std::move(session);
            notices.swap(notices_);
        }
        if (wake) changed_.notify_all();
        for (const auto& notice : notices) notify_(notice);
    }
    void RadioAudioUploader::Tell(const std::string& message) {
        const std::lock_guard lock(mutex_);
        notices_.push_back(message);
    }

    void RadioAudioUploader::Run() {
        bool more = false;
        for (;;) {
            Account account;
            std::optional<RecordingSession> session;
            {
                std::unique_lock lock(mutex_);
                if (!more) changed_.wait_for(lock, options_.tick, [&] { return stopping_ || woken_; });
                woken_ = false;
                if (stopping_) return;
                if (std::exchange(turnedOff_, false)) {
                    closing_ = true;
                    beginning_.clear();
                }
                beginning_.insert(beginning_.end(), allowed_.begin(), allowed_.end());
                allowed_.clear();
                const bool ready = on_.value_or(false) && !account_.cid.empty() && !account_.token.empty();
                if (ready) {
                    account = account_;
                    session = session_;
                }
                cancel_ = !ready;
            }
            more = false;
            try {
                // Until then it is unknown what may be sent.
                if (closing_ && !TurnOff()) continue;
                closing_ = false;
                if (account.cid.empty() || !RadioAudioFiles::IsFolderName(account.cid)) continue;
                BeginAllowed(account.cid);
                more = Step(account, session ? session->id : std::string{});
            } catch (const std::exception& error) {
                Logger::Error("Radio audio upload failed: {}", error.what());
            }
        }
    }
    bool RadioAudioUploader::TurnOff() {
        // For every account, and also what is left of earlier sessions: turning it
        // on again later must not send audio from before that.
        bool closed = true;
        if (!std::filesystem::exists(root_)) return closed;
        for (const auto& owner : std::filesystem::directory_iterator(root_)) {
            if (!owner.is_directory()) continue;
            for (const auto& folder : std::filesystem::directory_iterator(owner.path())) {
                if (!std::filesystem::exists(folder.path()/RadioAudioFiles::kUpload)) continue;
                // A file in use must not keep the others open.
                try {
                    auto progress = Load(folder.path());
                    if (!progress) throw std::runtime_error("could not read the upload state");
                    if (progress->status != kOpen) continue;
                    progress->status = kOff;
                    Save(folder.path(), *progress);
                } catch (const std::exception& error) {
                    Logger::Error("Could not stop the radio audio upload of {}: {}", folder.path().filename().string(), error.what());
                    closed = false;
                }
            }
        }
        return closed;
    }
    void RadioAudioUploader::BeginAllowed(const std::string& cid) {
        std::vector<Allowed> left;
        for (auto& allowed : beginning_) {
            const auto& id = allowed.session.id;
            if (!RadioAudioFiles::IsFolderName(id)) continue;
            if (allowed.session.owner == cid) {
                mine_.insert(id);
                try {
                    if (Begin(root_/cid/id, allowed)) continue;
                    // All of its audio will be from after uploading was turned on.
                    allowed.turnedOnAt = 0;
                } catch (const std::exception& error) {
                    Logger::Error("Could not begin the radio audio upload of {}: {}", id, error.what());
                }
            }
            left.push_back(std::move(allowed));
        }
        beginning_ = std::move(left);
    }
    bool RadioAudioUploader::Begin(const std::filesystem::path& folder, const Allowed& allowed) {
        const auto& [session, turnedOnAt] = allowed;
        // There is nothing to send until its audio is being recorded.
        if (!std::filesystem::exists(folder/RadioAudioFiles::kIndex)) return false;
        Progress progress;
        if (std::filesystem::exists(folder/RadioAudioFiles::kUpload)) {
            // Turned off in another EuroScope, it stays off until it is turned on here.
            if (!turnedOnAt) return true;
            const auto stored = Load(folder);
            if (!stored) throw std::runtime_error("could not read the upload state");
            if (stored->status != kOff) return true;
            progress = *stored;
        }
        if (turnedOnAt) {
            // What is there already is known by its place, since the PC's clock may
            // have been corrected. The time is for what is being recorded now.
            const auto lines = RadioAudioFiles::ReadIndex(folder);
            std::set<std::string> listed;
            for (const auto& line : lines)
                if (const auto file = line.find("file"); file != line.end() && file->is_string()) listed.insert(file->get<std::string>());
            progress.before.clear();
            for (const auto& file : std::filesystem::directory_iterator(folder))
                if (const auto name = file.path().filename(); RadioAudioFiles::IsClip(name) && !listed.contains(name.string())) progress.before.push_back(name.string());
            progress.clips = progress.transmissions = lines.size();
            progress.from = turnedOnAt + session.clockOffset;
        }
        progress.status = kOpen;
        Save(folder, progress);
        seen_.erase(session.id);
        Tell(kUploading);
        return true;
    }
    bool RadioAudioUploader::Step(const Account& account, const std::string& current) {
        const auto folder = root_/account.cid;
        std::vector<std::string> ids;
        std::error_code error;
        for (std::filesystem::directory_iterator session(folder, error), end; !error && session != end; session.increment(error)) {
            std::error_code ignored;
            if (!std::filesystem::exists(session->path()/RadioAudioFiles::kUpload, ignored)) continue;
            auto id = session->path().filename().string();
            if (RadioAudioFiles::IsFolderName(id)) ids.push_back(std::move(id));
        }
        // The running session first, since it may be followed live.
        std::stable_partition(ids.begin(), ids.end(), [&](const auto& id) { return id == current; });
        const auto waiting = waiting_.Waiting(Ticks());
        for (const auto& id : ids) {
            if (cancel_) return false;
            if (std::find(waiting.begin(), waiting.end(), id) != waiting.end()) continue;
            auto result = Result::Failed;
            try { result = Send(folder/id, id, account, id == current); }
            catch (const std::exception& failure) { Logger::Error("Could not upload radio audio of {}: {}", id, failure.what()); }
            if (result == Result::Sent) { waiting_.Done(id); return true; }
            if (result == Result::Failed && !cancel_) waiting_.Wait(id, Ticks());
        }
        return false;
    }
    RadioAudioUploader::Result RadioAudioUploader::Send(const std::filesystem::path& folder, const std::string& id, const Account& account, const bool running) {
        auto progress = Load(folder);
        if (!progress || progress->status != kOpen) return Result::Nothing;
        const auto size = std::filesystem::file_size(folder/RadioAudioFiles::kIndex);
        if (size == progress->finished) return Result::Nothing;
        const auto quiet = std::filesystem::file_time_type::clock::now() - options_.quiet;
        const bool settled = !running && std::filesystem::last_write_time(folder/RadioAudioFiles::kIndex) < quiet;
        if (!settled && !mine_.contains(id)) return Result::Nothing;
        if (const auto seen = seen_.find(id); !settled && seen != seen_.end() && seen->second == size) return Result::Nothing;

        const auto lines = RadioAudioFiles::ReadIndex(folder);
        const auto url = apiOrigin_ + "/api/recordings/" + id + "/audio/";
        const auto wanted = [&](const nlohmann::json& line) { return Time(line) > 0 && Time(line) >= progress->from; };

        // An empty list first. Until the controller saves the session the server
        // does not have it, and then nothing of its audio may leave this PC.
        const auto ask = [&] {
            const auto response = put_(url + "transmissions", R"({"transmissions":[]})", "application/json", account.token, cancel_);
            // Only a clear yes will do, so not a 400 either.
            if (response.status_code == 400 || !Answered(response, folder, id)) return Result::Failed;
            stored_.insert(id);
            return Result::Sent;
        };

        // Transmissions first: they are small, and show what there is to hear.
        auto list = nlohmann::json::array();
        auto next = progress->transmissions;
        for (; next < lines.size() && list.size() < kMaxTransmissions; ++next) {
            const auto& line = lines[next];
            if (!Is(line, "transmission") || !wanted(line)) continue;
            auto entry = nlohmann::json{{"line", next}};
            for (const auto* key : {"direction", "callsign", "frequencies", "startedAt", "endedAt", "endReason"})
                if (const auto value = line.find(key); value != line.end()) entry[key] = *value;
            list.push_back(std::move(entry));
        }
        if (!list.empty()) {
            if (!stored_.contains(id)) return ask();
            const auto body = nlohmann::json{{"transmissions", std::move(list)}}.dump(-1, ' ', false, nlohmann::json::error_handler_t::replace);
            if (!Answered(put_(url + "transmissions", body, "application/json", account.token, cancel_), folder, id)) return Result::Failed;
            progress->transmissions = next;
            Advance(folder, *progress);
            return Result::Sent;
        }
        for (next = progress->clips; next < lines.size(); ++next) {
            const auto& line = lines[next];
            const auto name = line.find("file");
            if (!Is(line, "audio") || !wanted(line) || name == line.end() || !name->is_string()) continue;
            const std::filesystem::path file = name->get<std::string>();
            if (!RadioAudioFiles::IsClip(file) || !std::filesystem::exists(folder/file)) continue;
            if (std::find(progress->before.begin(), progress->before.end(), file.string()) != progress->before.end()) continue;
            if (!stored_.contains(id)) return ask();
            if (compressed_.first != folder/file) {
                compressed_ = {};
                std::string sound;
                try { sound = CompressToOpus(folder/file, cancel_); }
                // One damaged file must not keep the others from being sent.
                catch (const std::exception& error) { Logger::Error("Could not compress {}: {}", file.string(), error.what()); }
                if (cancel_) return Result::Failed;
                if (sound.empty()) continue;
                compressed_ = {folder/file, std::move(sound)};
            }
            if (!Answered(put_(url + file.stem().string(), compressed_.second, "audio/ogg", account.token, cancel_), folder, id)) return Result::Failed;
            compressed_ = {};
            progress->clips = next + 1;
            Advance(folder, *progress);
            return Result::Sent;
        }
        seen_[id] = size;
        if (!settled) return Result::Nothing;
        // The session has ended, or was broken off by a crash.
        if (RadioAudioFiles::ListUnlisted(folder, quiet)) return Result::Sent;
        progress->clips = progress->transmissions = lines.size();
        progress->finished = size;
        Advance(folder, *progress);
        return Result::Nothing;
    }
    bool RadioAudioUploader::Answered(const http::BearerResponse& response, const std::filesystem::path& folder, const std::string& id) {
        if (response.status_code >= 200 && response.status_code < 300) return true;
        if (cancel_) return false;
        if (response.status_code == 400) {
            // It would be refused again.
            Logger::Error("The server refused radio audio of {}: {}", id, response.content);
            return true;
        }
        if (response.status_code == 410 || response.status_code == 413) {
            Logger::Warning("The server takes no more radio audio of {}: {}", id, response.status_code);
            if (auto progress = Load(folder)) {
                progress->status = kRefused;
                Advance(folder, *progress);
            }
            if (response.status_code == 413) Tell(kFull);
        }
        // 404 too: the session's radar may not have arrived yet, or the session
        // has not been saved.
        if (response.status_code == 404) stored_.erase(id);
        return false;
    }

    std::optional<RadioAudioUploader::Progress> RadioAudioUploader::Load(const std::filesystem::path& folder) {
        std::ifstream file(folder/RadioAudioFiles::kUpload, std::ios::binary);
        if (!file) return std::nullopt;
        const auto json = nlohmann::json::parse(file, nullptr, false);
        try {
            return Progress{json.at("status").get<std::string>(), json.at("from").get<long long>(),
                            json.at("before").get<std::vector<std::string>>(), json.at("clips").get<std::size_t>(),
                            json.at("transmissions").get<std::size_t>(), json.at("finished").get<std::uintmax_t>()};
        } catch (const nlohmann::json::exception&) {
            // Unreadable, so what was agreed to is unknown.
            return Progress{kRefused};
        }
    }
    void RadioAudioUploader::Save(const std::filesystem::path& folder, const Progress& progress) {
        const auto path = folder/RadioAudioFiles::kUpload, part = folder/RadioAudioFiles::kUploadPart;
        {
            std::ofstream file(part, std::ios::binary | std::ios::trunc);
            file << nlohmann::json{{"status", progress.status}, {"from", progress.from}, {"before", progress.before},
                                   {"clips", progress.clips}, {"transmissions", progress.transmissions}, {"finished", progress.finished}}.dump();
            file.flush();
            if (!file) throw std::runtime_error("could not write the upload state");
        }
        std::filesystem::rename(part, path);
    }
    void RadioAudioUploader::Advance(const std::filesystem::path& folder, const Progress& progress) {
        // Another EuroScope may have turned it off while this one was sending.
        if (const auto stored = Load(folder); stored && stored->status == kOpen) Save(folder, progress);
    }
}
