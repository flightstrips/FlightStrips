#include "RadioAudioService.h"
#include "Logger.hpp"
#include <algorithm>
#include <cctype>
#include <cstdlib>
#include <stdexcept>

namespace FlightStrips::recordings {
    namespace {
        constexpr std::size_t kMaxWaitingFrames = kAudioRate*30;
        constexpr std::chrono::hours kCleanEvery{6};
        constexpr Micros kNoticeableLoss = 1'000'000;

        constexpr auto kStarted = "Radio audio recording started: TrackAudio sound, and your microphone during push-to-talk, are saved on this PC.";
        constexpr auto kUnsupported = "Radio audio is not recorded: it needs Windows 11.";
        constexpr auto kNoTrackAudio = "Radio audio is not recorded yet: TrackAudio is not running. Recording starts when it does.";
        constexpr auto kNoConnection = "Could not connect to TrackAudio. Received audio is recorded, but your transmissions are not.";
        constexpr auto kNoOutput = "TrackAudio's sound could not be recorded. Trying again.";
        constexpr auto kNoMicrophone = "TrackAudio's microphone could not be recorded. Your transmissions are listed, but their sound is missing.";
        constexpr auto kDisk = "Radio audio recording stopped: the audio could not be saved. Check free disk space and permissions.";

        bool IsFolderName(const std::string& text) {
            return !text.empty() && std::all_of(text.begin(), text.end(), [](const unsigned char c) { return std::isalnum(c) || c == '-'; });
        }
    }

    RadioAudioService::RadioAudioService(std::filesystem::path root, std::shared_ptr<RadioAudioPlatform> platform, Connect connect,
        Enabled enabled, CurrentSession session, Notify notify, Options options)
        : root_(std::move(root)), platform_(std::move(platform)), connect_(std::move(connect)), enabled_(std::move(enabled)),
          current_(std::move(session)), notify_(std::move(notify)), options_(std::move(options)) {
        worker_ = std::thread(&RadioAudioService::Run, this);
    }
    RadioAudioService::~RadioAudioService() { Stop(); }
    void RadioAudioService::Stop() {
        {
            const std::lock_guard lock(mutex_);
            if (!stopping_) {
                EndRecording(AudioClock());
                session_.reset();
                ++generation_;
                stopping_ = true;
            }
        }
        changed_.notify_all();
        if (worker_.joinable()) worker_.join();
    }
    void RadioAudioService::Update() {
        const bool enabled = enabled_();
        auto session = enabled ? current_() : std::nullopt;
        std::vector<std::string> notices;
        {
            const std::lock_guard lock(mutex_);
            if (stopping_) return;
            // Turning it on again should explain again why it does not work.
            if (!enabled) noticed_.clear();
            if (session) UpdateClock(session->clockOffset);
            if (session && !platform_->Supported()) {
                TellLocked(kUnsupported);
                session.reset();
            }
            if ((session ? session->id : std::string{}) != (session_ ? session_->id : std::string{})) {
                EndRecording(AudioClock());
                session_ = std::move(session);
                ++generation_;
            }
            notices.swap(notices_);
        }
        changed_.notify_all();
        for (const auto& notice : notices) notify_(notice);
    }

    void RadioAudioService::EndRecording(const Micros now) {
        pushToTalk_.Stop(now);
        feed_.Reset(now, "recording-stopped");
        recording_ = voice_ = false;
    }
    void RadioAudioService::LinkLost(const Micros now) {
        pushToTalk_.LinkLost(now);
        feed_.Reset(now, "link-lost");
        voice_ = false;
    }
    void RadioAudioService::TellLocked(const std::string& message) {
        if (noticed_.insert(message).second) notices_.push_back(message);
    }
    void RadioAudioService::Tell(const std::string& message) {
        const std::lock_guard lock(mutex_);
        TellLocked(message);
    }
    long long RadioAudioService::Epoch(const Micros time) const {
        const std::lock_guard lock(mutex_);
        // The mapping in force at that time, as for the session's radar data. When
        // the clock is set back, radar times stand still until it has caught up.
        // Audio keeps the corrected time, so that it is right again after that.
        long long offset = clock_.empty() ? 0 : clock_.front().offset;
        for (const auto& mapping : clock_) if (mapping.from <= time) offset = mapping.offset;
        return time/1000 + offset;
    }
    void RadioAudioService::UpdateClock(const long long clockOffset) {
        // Also follows steps of the PC's own clock, but not rounding.
        constexpr long long noticeable = 20;
        constexpr std::size_t remembered = 100;
        const auto now = AudioClock();
        const auto system = std::chrono::duration_cast<std::chrono::milliseconds>(std::chrono::system_clock::now().time_since_epoch()).count();
        const auto offset = system + clockOffset - now/1000;
        if (!clock_.empty() && std::llabs(offset - clock_.back().offset) <= noticeable) return;
        if (clock_.size() >= remembered) clock_.erase(clock_.begin());
        clock_.push_back({now, offset});
    }

    void RadioAudioService::OnMessage(const std::string& message) {
        const auto now = AudioClock();
        const std::lock_guard lock(mutex_);
        if (!recording_) return;
        switch (feed_.Receive(message, now)) {
        case TrackAudioFeed::Event::Press: pushToTalk_.Press(now, feed_.TransmitFrequencies()); break;
        case TrackAudioFeed::Event::Release: pushToTalk_.Release(now); break;
        case TrackAudioFeed::Event::VoiceConnected: pushToTalk_.Voice(true, now); voice_ = true; break;
        case TrackAudioFeed::Event::VoiceDisconnected: pushToTalk_.Voice(false, now); voice_ = false; break;
        case TrackAudioFeed::Event::Unreadable: pushToTalk_.Unreadable(now); break;
        case TrackAudioFeed::Event::None: break;
        }
    }
    void RadioAudioService::OnReceived(const CaptureTime time, const std::span<const std::int16_t> samples) {
        const std::lock_guard lock(mutex_);
        // The worker is stuck on a slow disk: lose audio instead of filling memory.
        if (!recording_ || receivedFrames_ + samples.size() > kMaxWaitingFrames) return;
        // Not private, so an uncertain time only has to be close.
        received_.push_back({time.latest, {samples.begin(), samples.end()}});
        receivedFrames_ += samples.size();
    }
    void RadioAudioService::OnMicrophone(const CaptureTime time, const std::span<const std::int16_t> samples) {
        const auto now = AudioClock();
        const std::lock_guard lock(mutex_);
        if (!recording_) return;
        // Checked here because a lost connection has no message of its own.
        if (pushToTalk_.Pressed() && (!socket_ || socket_->GetStatus() != websocket::WEBSOCKET_STATUS_CONNECTED)) LinkLost(now);
        pushToTalk_.Expire(now);
        pushToTalk_.Push(time, samples);
    }

    void RadioAudioService::Run() {
        Recording recording;
        std::uint64_t handled = 0;
        auto nextClean = std::chrono::steady_clock::now();
        for (;;) {
            bool changed = false, stopping = false;
            std::optional<RecordingSession> session;
            {
                std::unique_lock lock(mutex_);
                const auto due = [&] { return stopping_ || generation_ != handled; };
                if (recording.files) changed_.wait_for(lock, options_.tick, due);
                else changed_.wait_until(lock, nextClean, due);
                changed = generation_ != handled;
                handled = generation_;
                stopping = stopping_;
                session = session_;
            }
            try {
                if (recording.files) {
                    Write(recording, changed);
                    if (!changed) Look(recording);
                }
                if (changed) {
                    Close(recording);
                    if (session && !stopping) Open(recording, *session);
                }
            } catch (const std::exception& error) {
                Logger::Error("Radio audio recording failed: {}", error.what());
                Tell(kDisk);
                Close(recording);
                // The failure may have been in finishing the previous session.
                if (changed && session && !stopping) {
                    try { Open(recording, *session); }
                    catch (...) { Close(recording); }
                }
            }
            if (stopping) return;
            // Also when recording is turned off, so that old audio still goes.
            if (std::chrono::steady_clock::now() >= nextClean) {
                nextClean = std::chrono::steady_clock::now() + kCleanEvery;
                try { RadioAudioFiles::RemoveBefore(root_, std::filesystem::file_time_type::clock::now() - RadioAudioFiles::kKeepFor); }
                catch (const std::exception& error) { Logger::Error("Could not delete old radio audio: {}", error.what()); }
            }
        }
    }
    void RadioAudioService::CheckSpace() const {
        if (options_.freeBytes(root_) < options_.minimumFreeBytes) throw std::runtime_error("too little free disk space");
    }
    void RadioAudioService::Open(Recording& recording, const RecordingSession& session) {
        if (!IsFolderName(session.owner) || !IsFolderName(session.id)) throw std::runtime_error("unexpected session name");
        {
            const std::lock_guard lock(mutex_);
            noticed_.clear();
        }
        std::filesystem::create_directories(root_);
        CheckSpace();
        recording.files = std::make_unique<RadioAudioFiles>(root_/session.owner/session.id,
            nlohmann::json{{"recordingId", session.id}, {"controllerCallsign", session.controllerCallsign}, {"startedAt", session.startedAt}},
            [this](const Micros time) { return Epoch(time); });
        recording.processSince = AudioClock();
        const std::lock_guard lock(mutex_);
        // Turned off or replaced while the files were created.
        if (!session_ || session_->id != session.id) return;
        received_.clear();
        receivedFrames_ = 0;
        feed_ = {};
        pushToTalk_.Start();
        recording_ = true;
        TellLocked(kStarted);
    }
    void RadioAudioService::Close(Recording& recording) {
        {
            const std::lock_guard lock(mutex_);
            EndRecording(AudioClock());
        }
        Disconnect(recording);
        recording = {};
    }
    void RadioAudioService::Disconnect(Recording& recording) {
        recording.microphone.reset();
        recording.microphoneId.clear();
        recording.requested = false;
        std::shared_ptr<websocket::WebSocket> old;
        {
            const std::lock_guard lock(mutex_);
            LinkLost(AudioClock());
            old = std::move(socket_);
        }
        // Destroyed here, without the mutex: it waits for OnMessage to return.
    }
    void RadioAudioService::Write(Recording& recording, const bool all) {
        std::vector<Chunk> received;
        std::vector<RadioTransmission> transmissions;
        const auto now = AudioClock();
        {
            const std::lock_guard lock(mutex_);
            pushToTalk_.Expire(now);
            received.swap(received_);
            receivedFrames_ = 0;
            transmissions = feed_.Take();
            for (auto& press : pushToTalk_.Take(now, all)) transmissions.push_back(std::move(press));
        }
        for (const auto& chunk : received) recording.files->Received(chunk.start, chunk.samples);
        for (const auto& transmission : transmissions) {
            recording.files->Add(transmission);
            // The microphone had been open for a while but most of the press is
            // missing, for example because its driver reports impossible times.
            const auto length = transmission.end - transmission.begin;
            if (!transmission.received && recording.microphone && length >= kNoticeableLoss &&
                transmission.begin >= recording.microphoneOpened + options_.look &&
                FramesToMicros(static_cast<long long>(transmission.samples.size())) < length/2) Tell(kNoMicrophone);
        }
        if (now >= recording.nextFlush) {
            recording.nextFlush = now + options_.flush;
            recording.files->Flush();
            CheckSpace();
        }
        if (all) recording.files->Close();
    }
    void RadioAudioService::Look(Recording& recording) {
        const auto now = AudioClock();
        std::shared_ptr<websocket::WebSocket> socket;
        bool voice = false;
        {
            const std::lock_guard lock(mutex_);
            socket = socket_;
            voice = voice_;
        }
        if (socket) {
            const auto status = socket->GetStatus();
            if (status == websocket::WEBSOCKET_STATUS_CONNECTED) {
                recording.connectedAt = now;
                if (!recording.requested) for (const auto* request : TrackAudioFeed::kRequests) socket->Send(request);
                recording.requested = true;
            } else if (status != websocket::WEBSOCKET_STATUS_CONNECTING) {
                socket.reset();
                Disconnect(recording);
                voice = false;
            }
        }
        if (!voice) {
            // The microphone is open only while it can be needed.
            recording.microphone.reset();
            recording.microphoneId.clear();
            recording.microphoneSeen = 0;
        } else if (recording.microphoneSeen == 0) {
            recording.microphoneSeen = now;
            recording.nextLook = 0;
        }
        if (now < recording.nextLook) return;
        recording.nextLook = now + options_.look;

        const auto process = platform_->FindTrackAudio();
        if (process != recording.process) {
            socket.reset();
            Disconnect(recording);
            voice = false;
            recording.output.reset();
            recording.process = process;
            recording.processSince = now;
        }
        if (!process) {
            if (now - recording.processSince >= options_.trackAudioMissing) Tell(kNoTrackAudio);
            return;
        }
        if (recording.output && recording.output->Failed()) {
            Tell(kNoOutput);
            recording.output.reset();
        }
        if (!recording.output)
            recording.output = platform_->CaptureOutput(*process, [this](const CaptureTime time, const auto samples) { OnReceived(time, samples); });
        if (!socket) {
            socket = connect_([this](const std::string& message) { OnMessage(message); }, [this] {
                const std::lock_guard lock(mutex_);
                voice_ = false;
                if (recording_) pushToTalk_.LinkUp(AudioClock());
            });
            {
                const std::lock_guard lock(mutex_);
                socket_ = socket;
            }
            socket->Connect();
        }
        if (now - std::max(recording.connectedAt, recording.processSince) >= options_.connectionMissing) Tell(kNoConnection);
        if (!voice) return;
        const auto microphone = platform_->FindMicrophone(*process);
        const bool failed = recording.microphone && recording.microphone->Failed();
        if (failed || !recording.microphone || microphone != recording.microphoneId) {
            recording.microphone.reset();
            recording.microphoneId = microphone;
            recording.microphoneOpened = now;
            // Checked again, so that turning it off in the meantime never opens it.
            const std::lock_guard lock(mutex_);
            if (!microphone.empty() && recording_ && voice_)
                recording.microphone = platform_->CaptureMicrophone(microphone, [this](const CaptureTime time, const auto samples) { OnMicrophone(time, samples); });
        }
        if (recording.microphone && !failed) recording.microphoneSeen = now;
        if (now - recording.microphoneSeen >= options_.microphoneMissing) Tell(kNoMicrophone);
    }
}
