#include <gtest/gtest.h>
#include <thread>
#include "recordings/RadioAudioService.h"
#include "RadioAudioTestFiles.h"

using namespace FlightStrips;
using namespace FlightStrips::recordings;
using namespace FlightStrips::recordings::test;

namespace {
    // Stands in for TrackAudio, its WebSocket and Windows audio. Shared with the
    // service's threads.
    struct FakeTrackAudio {
        std::mutex mutex;
        bool supported = true;
        std::optional<TrackAudioProcess> process = TrackAudioProcess{10, 1};
        std::wstring microphone = L"headset";
        AudioSink output, microphoneSink;
        std::vector<unsigned long> outputs;
        std::vector<std::wstring> microphones;
        // Runs on the worker thread while it looks for the microphone.
        std::function<void()> whileFinding;
        bool outputFails = false, microphoneFails = false;
        message_callback message;
        std::atomic<websocket::WebSocketStatus> status = websocket::WEBSOCKET_STATUS_DISCONNECTED;
        bool accepts = true;
        int connections = 0;
        std::vector<std::string> sent;
    };

    class FakeCapture final : public AudioCapture {
    public:
        FakeCapture(std::shared_ptr<FakeTrackAudio> fake, AudioSink FakeTrackAudio::* sink, bool FakeTrackAudio::* fails)
            : fake_(std::move(fake)), sink_(sink), fails_(fails) {}
        ~FakeCapture() override { const std::lock_guard lock(fake_->mutex); (*fake_).*sink_ = nullptr; }
        bool Failed() const override { const std::lock_guard lock(fake_->mutex); return (*fake_).*fails_; }
    private:
        std::shared_ptr<FakeTrackAudio> fake_;
        AudioSink FakeTrackAudio::* sink_;
        bool FakeTrackAudio::* fails_;
    };
    class FakePlatform final : public RadioAudioPlatform {
    public:
        explicit FakePlatform(std::shared_ptr<FakeTrackAudio> fake) : fake_(std::move(fake)) {}
        bool Supported() const override { return fake_->supported; }
        std::optional<TrackAudioProcess> FindTrackAudio() override { const std::lock_guard lock(fake_->mutex); return fake_->process; }
        std::wstring FindMicrophone(const TrackAudioProcess&) override {
            std::function<void()> hook;
            { const std::lock_guard lock(fake_->mutex); hook = std::exchange(fake_->whileFinding, nullptr); }
            if (hook) hook();
            const std::lock_guard lock(fake_->mutex); return fake_->microphone;
        }
        std::unique_ptr<AudioCapture> CaptureOutput(const TrackAudioProcess& process, AudioSink sink) override {
            const std::lock_guard lock(fake_->mutex);
            fake_->outputs.push_back(process.id);
            fake_->output = std::move(sink);
            return std::make_unique<FakeCapture>(fake_, &FakeTrackAudio::output, &FakeTrackAudio::outputFails);
        }
        std::unique_ptr<AudioCapture> CaptureMicrophone(const std::wstring& microphone, AudioSink sink) override {
            const std::lock_guard lock(fake_->mutex);
            fake_->microphones.push_back(microphone);
            fake_->microphoneSink = std::move(sink);
            return std::make_unique<FakeCapture>(fake_, &FakeTrackAudio::microphoneSink, &FakeTrackAudio::microphoneFails);
        }
    private:
        std::shared_ptr<FakeTrackAudio> fake_;
    };
    class FakeSocket final : public websocket::WebSocket::ImplBase {
    public:
        FakeSocket(std::shared_ptr<FakeTrackAudio> fake, on_connected_callback connected) : fake_(std::move(fake)), connected_(std::move(connected)) {}
        ~FakeSocket() override { fake_->status = websocket::WEBSOCKET_STATUS_DISCONNECTED; }
        void Connect() override {
            bool accepts = false;
            { const std::lock_guard lock(fake_->mutex); ++fake_->connections; accepts = fake_->accepts; }
            // The real socket also reports the connection before its status changes.
            if (accepts) connected_();
            fake_->status = accepts ? websocket::WEBSOCKET_STATUS_CONNECTED : websocket::WEBSOCKET_STATUS_FAILED;
        }
        void Disconnect() override { fake_->status = websocket::WEBSOCKET_STATUS_DISCONNECTED; }
        void Send(const std::string& message) override { const std::lock_guard lock(fake_->mutex); fake_->sent.push_back(message); }
        websocket::WebSocketStatus GetStatus() const override { return fake_->status; }
    private:
        std::shared_ptr<FakeTrackAudio> fake_;
        on_connected_callback connected_;
    };

    constexpr std::int16_t kWanted = 1000, kPrivate = 2000, kReceived = 3000;
    constexpr auto kPress = R"({"type":"kTxBegin","value":{}})";
    constexpr auto kRelease = R"({"type":"kTxEnd","value":{}})";
    constexpr auto kVoiceOn = R"({"type":"kVoiceConnectedState","value":{"connected":true}})";
    constexpr auto kVoiceOff = R"({"type":"kVoiceConnectedState","value":{"connected":false}})";

    class RadioAudioServiceTest : public testing::Test {
    protected:
        TemporaryFolder folder;
        std::filesystem::path root = folder.path/"session-audio", directory = root/"1234567"/"aaaa-1";
        std::shared_ptr<FakeTrackAudio> fake = std::make_shared<FakeTrackAudio>();
        bool enabled = true;
        std::optional<RecordingSession> session = RecordingSession{"aaaa-1", "1234567", "EKCH_A_TWR", 1'800'000'000'000, 0};
        std::vector<std::string> notices;
        RadioAudioService::Options options{.tick = std::chrono::milliseconds(5), .look = 20'000, .trackAudioMissing = 100'000,
            .connectionMissing = 100'000, .microphoneMissing = 100'000, .minimumFreeBytes = 1};
        std::unique_ptr<RadioAudioService> service;

        void Start() {
            service = std::make_unique<RadioAudioService>(root, std::make_shared<FakePlatform>(fake),
                [fake = fake](message_callback message, on_connected_callback connected) {
                    { const std::lock_guard lock(fake->mutex); fake->message = std::move(message); }
                    return std::make_unique<websocket::WebSocket>(std::make_unique<FakeSocket>(fake, std::move(connected)));
                },
                [this] { return enabled; }, [this] { return session; }, [this](const std::string& text) { notices.push_back(text); }, options);
            service->Update();
        }
        template <class Check> bool Eventually(Check check) {
            for (int i = 0; i < 1000; ++i) {
                { const std::lock_guard lock(fake->mutex); if (check()) return true; }
                std::this_thread::sleep_for(std::chrono::milliseconds(5));
            }
            return false;
        }
        void Message(const std::string& text) {
            message_callback callback;
            { const std::lock_guard lock(fake->mutex); callback = fake->message; }
            callback(text);
        }
        // One 10 ms packet that was captured just now.
        static CaptureTime At(const Micros time) { return {time, time}; }
        void Play(AudioSink FakeTrackAudio::* sink, const std::int16_t value) {
            AudioSink callback;
            { const std::lock_guard lock(fake->mutex); callback = (*fake).*sink; }
            ASSERT_TRUE(callback);
            callback(At(AudioClock() - 10'000), std::vector<std::int16_t>(480, value));
        }
        void Speak(const std::int16_t value, const int packets = 5) {
            for (int i = 0; i < packets; ++i) {
                std::this_thread::sleep_for(std::chrono::milliseconds(10));
                Play(&FakeTrackAudio::microphoneSink, value);
            }
        }
        void ConnectVoice() {
            ASSERT_TRUE(Eventually([&] { return fake->sent.size() == 2; }));
            Message(kVoiceOn);
            ASSERT_TRUE(Eventually([&] { return static_cast<bool>(fake->microphoneSink); }));
        }
        // All microphone audio on disk, in order.
        std::vector<std::int16_t> Saved() const {
            std::vector<std::int16_t> all;
            for (const auto& file : AudioFiles(directory, "transmitted")) for (const auto sample : ReadSamples(file)) all.push_back(sample);
            return all;
        }
        static bool Has(const std::vector<std::int16_t>& samples, const std::int16_t value) { return std::find(samples.begin(), samples.end(), value) != samples.end(); }
        int Told(const std::string& part) {
            service->Update();
            return static_cast<int>(std::count_if(notices.begin(), notices.end(), [&](const auto& text) { return text.find(part) != std::string::npos; }));
        }
        template <class Check> bool EventuallyTold(const std::string& part, Check check) {
            for (int i = 0; i < 1000; ++i) { if (check(Told(part))) return true; std::this_thread::sleep_for(std::chrono::milliseconds(5)); }
            return false;
        }
        bool EventuallyTold(const std::string& part) { return EventuallyTold(part, [](const int count) { return count == 1; }); }
    };
}

TEST_F(RadioAudioServiceTest, NothingIsCapturedUntilTurnedOnDuringASession) {
    enabled = false;
    Start();
    std::this_thread::sleep_for(std::chrono::milliseconds(60));
    enabled = true;
    const auto recorded = std::exchange(session, std::nullopt);
    service->Update();
    std::this_thread::sleep_for(std::chrono::milliseconds(60));
    {
        const std::lock_guard lock(fake->mutex);
        EXPECT_TRUE(fake->outputs.empty());
        EXPECT_TRUE(fake->microphones.empty());
        EXPECT_EQ(fake->connections, 0);
    }
    EXPECT_FALSE(std::filesystem::exists(root));
    EXPECT_TRUE(notices.empty());
    session = recorded;
    service->Update();
    EXPECT_TRUE(Eventually([&] { return fake->outputs.size() == 1; }));
    EXPECT_TRUE(EventuallyTold("recording started"));
}

TEST_F(RadioAudioServiceTest, RecordsReceivedSoundAndOnlyPushToTalkSpeech) {
    Start();
    ASSERT_TRUE(Eventually([&] { return fake->sent.size() == 2; }));
    {
        const std::lock_guard lock(fake->mutex);
        EXPECT_TRUE(fake->microphones.empty()) << "the microphone must stay closed until voice is connected";
        EXPECT_EQ(fake->outputs, std::vector<unsigned long>{10});
    }
    ConnectVoice();
    Message(R"({"type":"kStationStateUpdate","value":{"frequency":118105000,"tx":true}})");
    Message(R"({"type":"kRxBegin","value":{"callsign":"SAS123","pFrequencyHz":118105000}})");
    Play(&FakeTrackAudio::output, kReceived);
    Message(R"({"type":"kRxEnd","value":{"callsign":"SAS123","pFrequencyHz":118105000}})");
    Speak(kPrivate);
    Message(kPress);
    Speak(kWanted);
    Message(kRelease);
    std::this_thread::sleep_for(std::chrono::milliseconds(15));
    Speak(kPrivate);
    service->Stop();

    const auto saved = Saved();
    EXPECT_TRUE(Has(saved, kWanted));
    EXPECT_FALSE(Has(saved, kPrivate));
    ASSERT_EQ(AudioFiles(directory, "received").size(), 1U);
    EXPECT_EQ(ReadSamples(AudioFiles(directory, "received")[0]), std::vector<std::int16_t>(480, kReceived));

    const auto lines = ReadIndex(directory, "transmission");
    ASSERT_EQ(lines.size(), 2U);
    EXPECT_EQ(lines[0]["callsign"], "SAS123");
    EXPECT_EQ(lines[1]["direction"], "transmitted");
    EXPECT_EQ(lines[1]["frequencies"], std::vector<long long>{118'105'000});
    const auto header = ReadIndex(directory, "session");
    ASSERT_EQ(header.size(), 1U);
    EXPECT_EQ(header[0]["controllerCallsign"], "EKCH_A_TWR");
    for (const auto& request : fake->sent) EXPECT_TRUE(request.find("kGet") != std::string::npos) << request;
}

TEST_F(RadioAudioServiceTest, TimesUseTheSessionsClock) {
    session->clockOffset = 3'600'000;
    Start();
    ConnectVoice();
    Message(kPress);
    Speak(kWanted, 2);
    Message(kRelease);
    service->Stop();
    const auto now = std::chrono::duration_cast<std::chrono::milliseconds>(std::chrono::system_clock::now().time_since_epoch()).count();
    const auto lines = ReadIndex(directory, "transmission");
    ASSERT_EQ(lines.size(), 1U);
    EXPECT_NEAR(static_cast<double>(lines[0]["startedAt"].get<long long>() - now), 3'600'000.0, 5000.0);
}

TEST_F(RadioAudioServiceTest, AClockCorrectionDoesNotMoveWhatWasAlreadyHeard) {
    Start();
    ConnectVoice();
    Message(R"({"type":"kRxBegin","value":{"callsign":"SAS123","pFrequencyHz":118105000}})");
    std::this_thread::sleep_for(std::chrono::milliseconds(15));
    Play(&FakeTrackAudio::output, kReceived);
    ASSERT_TRUE(Eventually([&] { return AudioFiles(directory, "received").size() == 1; }));
    session->clockOffset = 60'000;
    service->Update();
    Message(R"({"type":"kRxEnd","value":{"callsign":"SAS123","pFrequencyHz":118105000}})");
    Message(kPress);
    Speak(kWanted, 2);
    Message(kRelease);
    service->Stop();
    const auto lines = ReadIndex(directory, "transmission");
    const auto audio = ReadIndex(directory, "audio");
    ASSERT_EQ(lines.size(), 2U);
    ASSERT_EQ(audio.size(), 2U);
    const auto received = lines[0]["startedAt"].get<long long>();
    for (const auto& line : audio) {
        const bool isReceived = line["stream"] == "received";
        // The press came after the correction, the reception before it.
        EXPECT_NEAR(static_cast<double>(line["startedAt"].get<long long>() - received), isReceived ? 0.0 : 60'000.0, 5000.0);
    }
}

TEST_F(RadioAudioServiceTest, TurningOffStopsAtOnceAndOnAgainContinues) {
    Start();
    ConnectVoice();
    Message(kPress);
    Speak(kWanted);
    AudioSink stale;
    { const std::lock_guard lock(fake->mutex); stale = fake->microphoneSink; }
    enabled = false;
    service->Update();
    std::this_thread::sleep_for(std::chrono::milliseconds(1));
    stale(At(AudioClock()), std::vector<std::int16_t>(480, kPrivate));
    EXPECT_TRUE(Eventually([&] { return !fake->microphoneSink && !fake->output; }));
    EXPECT_TRUE(Eventually([&] { return !AudioFiles(directory, "transmitted").empty(); }));
    EXPECT_FALSE(Has(Saved(), kPrivate));
    EXPECT_EQ(ReadIndex(directory, "transmission").at(0)["endReason"], "recording-stopped");

    { const std::lock_guard lock(fake->mutex); fake->sent.clear(); }
    enabled = true;
    service->Update();
    ConnectVoice();
    // The push-to-talk from before is not continued.
    Speak(kPrivate);
    Message(kPress);
    Speak(kWanted);
    Message(kRelease);
    service->Stop();
    EXPECT_FALSE(Has(Saved(), kPrivate));
    EXPECT_EQ(AudioFiles(directory, "transmitted").size(), 2U);
}

TEST_F(RadioAudioServiceTest, ALostConnectionStopsSavingWithoutAMessage) {
    Start();
    ConnectVoice();
    Message(kPress);
    Speak(kWanted, 3);
    AudioSink sink;
    { const std::lock_guard lock(fake->mutex); sink = fake->microphoneSink; fake->sent.clear(); }
    fake->status = websocket::WEBSOCKET_STATUS_DISCONNECTED;
    // The loss is noticed when the next audio arrives, and nothing captured after that is kept.
    sink(At(AudioClock()), std::vector<std::int16_t>(480, kWanted));
    std::this_thread::sleep_for(std::chrono::milliseconds(1));
    sink(At(AudioClock()), std::vector<std::int16_t>(480, kPrivate));
    ConnectVoice();
    Speak(kPrivate, 3);
    service->Stop();
    EXPECT_TRUE(Has(Saved(), kWanted));
    EXPECT_FALSE(Has(Saved(), kPrivate));
    EXPECT_EQ(ReadIndex(directory, "transmission").at(0)["endReason"], "link-lost");
}

TEST_F(RadioAudioServiceTest, LosingVoiceClosesTheMicrophone) {
    Start();
    ConnectVoice();
    Message(kPress);
    Message(kVoiceOff);
    EXPECT_TRUE(Eventually([&] { return !fake->microphoneSink; }));
    EXPECT_TRUE(Eventually([&] { return static_cast<bool>(fake->output); }));
    Message(kVoiceOn);
    EXPECT_TRUE(Eventually([&] { return static_cast<bool>(fake->microphoneSink); }));
    Speak(kPrivate);
    service->Stop();
    EXPECT_TRUE(Saved().empty());
}

TEST_F(RadioAudioServiceTest, TurningOffWhileLookingForTheMicrophoneNeverOpensIt) {
    Start();
    ASSERT_TRUE(Eventually([&] { return fake->sent.size() == 2; }));
    std::atomic_bool done = false;
    { const std::lock_guard lock(fake->mutex); fake->whileFinding = [&] { enabled = false; service->Update(); done = true; }; }
    Message(kVoiceOn);
    ASSERT_TRUE(Eventually([&] { return done.load(); }));
    EXPECT_TRUE(Eventually([&] { return !fake->output; }));
    const std::lock_guard lock(fake->mutex);
    EXPECT_TRUE(fake->microphones.empty());
}

TEST_F(RadioAudioServiceTest, VoiceDroppingWhileLookingForTheMicrophoneStillOpensItLater) {
    // Slow enough that the worker sees voice only after it is back.
    options.tick = std::chrono::milliseconds(300);
    Start();
    ASSERT_TRUE(Eventually([&] { return fake->sent.size() == 2; }));
    std::atomic_bool done = false;
    { const std::lock_guard lock(fake->mutex); fake->whileFinding = [&] { Message(kVoiceOff); done = true; }; }
    Message(kVoiceOn);
    ASSERT_TRUE(Eventually([&] { return done.load(); }));
    std::this_thread::sleep_for(std::chrono::milliseconds(50));
    Message(kVoiceOn);
    EXPECT_TRUE(Eventually([&] { return static_cast<bool>(fake->microphoneSink); }));
}

TEST_F(RadioAudioServiceTest, FollowsTrackAudioStartedLateRestartedAndChangingMicrophone) {
    fake->process.reset();
    Start();
    EXPECT_TRUE(EventuallyTold("TrackAudio is not running"));
    { const std::lock_guard lock(fake->mutex); EXPECT_TRUE(fake->outputs.empty()); fake->process = TrackAudioProcess{10, 1}; }
    ConnectVoice();
    { const std::lock_guard lock(fake->mutex); fake->microphone = L"desk"; }
    EXPECT_TRUE(Eventually([&] { return fake->microphones == std::vector<std::wstring>{L"headset", L"desk"} && fake->microphoneSink; }));
    // Windows may give the new process the same id.
    { const std::lock_guard lock(fake->mutex); fake->sent.clear(); fake->process = TrackAudioProcess{10, 2}; }
    EXPECT_TRUE(Eventually([&] { return fake->outputs.size() == 2 && fake->connections == 2; }));
    ConnectVoice();
    EXPECT_EQ(Told("TrackAudio is not running"), 1);
}

TEST_F(RadioAudioServiceTest, ReplacesFailedCapturesAndSaysSoOnce) {
    Start();
    ConnectVoice();
    { const std::lock_guard lock(fake->mutex); fake->outputFails = fake->microphoneFails = true; }
    EXPECT_TRUE(EventuallyTold("sound could not be recorded"));
    EXPECT_TRUE(EventuallyTold("microphone could not be recorded"));
    EXPECT_TRUE(Eventually([&] { return fake->outputs.size() > 3 && fake->microphones.size() > 3; }));
    EXPECT_EQ(Told("could not be recorded"), 2);
}

TEST_F(RadioAudioServiceTest, SaysSoWhenMicrophoneTimesAreTooUncertainToUse) {
    Start();
    ConnectVoice();
    AudioSink sink;
    { const std::lock_guard lock(fake->mutex); sink = fake->microphoneSink; }
    std::this_thread::sleep_for(std::chrono::milliseconds(50));
    Message(kPress);
    for (int i = 0; i < 11; ++i) {
        std::this_thread::sleep_for(std::chrono::milliseconds(100));
        const auto now = AudioClock();
        sink({now - 5'000'000, now}, std::vector<std::int16_t>(4800, kWanted));
    }
    Message(kRelease);
    EXPECT_TRUE(EventuallyTold("microphone could not be recorded"));
    EXPECT_TRUE(Saved().empty());
}

TEST_F(RadioAudioServiceTest, APressFromBeforeTheMicrophoneOpenedIsNotReportedAsAFault) {
    options.microphoneMissing = 60'000'000;
    fake->microphone.clear();
    Start();
    ASSERT_TRUE(Eventually([&] { return fake->sent.size() == 2; }));
    Message(kVoiceOn);
    Message(kPress);
    std::this_thread::sleep_for(std::chrono::milliseconds(1100));
    Message(kRelease);
    { const std::lock_guard lock(fake->mutex); fake->microphone = L"headset"; }
    ASSERT_TRUE(Eventually([&] { return static_cast<bool>(fake->microphoneSink); }));
    ASSERT_TRUE(Eventually([&] { return !ReadIndex(directory, "transmission").empty(); }));
    EXPECT_EQ(Told("microphone could not be recorded"), 0);
}

TEST_F(RadioAudioServiceTest, RecordsReceivedSoundWhenTheConnectionIsRefused) {
    fake->accepts = false;
    Start();
    EXPECT_TRUE(EventuallyTold("Could not connect to TrackAudio"));
    Play(&FakeTrackAudio::output, kReceived);
    service->Stop();
    EXPECT_EQ(AudioFiles(directory, "received").size(), 1U);
}

TEST_F(RadioAudioServiceTest, ANewSessionGetsItsOwnFolder) {
    Start();
    ConnectVoice();
    Play(&FakeTrackAudio::output, kReceived);
    { const std::lock_guard lock(fake->mutex); fake->sent.clear(); }
    session = RecordingSession{"bbbb-2", "1234567", "EKCH_A_GND", 1'800'000'000'000, 0};
    service->Update();
    ConnectVoice();
    Message(kPress);
    Speak(kWanted);
    Message(kRelease);
    session.reset();
    service->Update();
    EXPECT_TRUE(Eventually([&] { return !fake->output; }));
    service->Stop();
    EXPECT_EQ(AudioFiles(directory, "received").size(), 1U);
    EXPECT_TRUE(AudioFiles(directory, "transmitted").empty());
    EXPECT_EQ(AudioFiles(root/"1234567"/"bbbb-2", "transmitted").size(), 1U);
}

TEST_F(RadioAudioServiceTest, ASessionChangeEndsAPushToTalkThatIsStillHeld) {
    Start();
    ConnectVoice();
    Message(kPress);
    Speak(kWanted);
    { const std::lock_guard lock(fake->mutex); fake->sent.clear(); }
    session = RecordingSession{"bbbb-2", "1234567", "EKCH_A_GND", 1'800'000'000'000, 0};
    service->Update();
    ConnectVoice();
    Speak(kPrivate);
    Message(kRelease);
    service->Stop();
    EXPECT_TRUE(Has(Saved(), kWanted));
    EXPECT_FALSE(Has(Saved(), kPrivate));
    EXPECT_EQ(ReadIndex(directory, "transmission").at(0)["endReason"], "recording-stopped");
    EXPECT_TRUE(AudioFiles(root/"1234567"/"bbbb-2", "transmitted").empty());
    EXPECT_TRUE(ReadIndex(root/"1234567"/"bbbb-2", "transmission").empty());
}

TEST_F(RadioAudioServiceTest, StopsWhenTheDiskFillsUpWhileRecording) {
    const auto free = std::make_shared<std::atomic<std::uintmax_t>>(1000);
    options.flush = 20'000;
    options.minimumFreeBytes = 500;
    options.freeBytes = [free](const std::filesystem::path&) { return free->load(); };
    Start();
    ConnectVoice();
    Play(&FakeTrackAudio::output, kReceived);
    ASSERT_TRUE(Eventually([&] { return AudioFiles(directory, "received").size() == 1; }));
    *free = 499;
    EXPECT_TRUE(EventuallyTold("recording stopped"));
    EXPECT_TRUE(Eventually([&] { return !fake->output && !fake->microphoneSink; }));
    EXPECT_EQ(ReadSamples(AudioFiles(directory, "received").at(0)), std::vector<std::int16_t>(480, kReceived));
    EXPECT_EQ(Told("recording stopped"), 1);
}

TEST_F(RadioAudioServiceTest, UnsupportedWindowsIsExplainedOnce) {
    fake->supported = false;
    Start();
    service->Update();
    service->Update();
    EXPECT_EQ(Told("needs Windows 11"), 1);
    enabled = false;
    service->Update();
    enabled = true;
    service->Update();
    EXPECT_EQ(Told("needs Windows 11"), 2);
    EXPECT_FALSE(std::filesystem::exists(root));
}

TEST_F(RadioAudioServiceTest, StopsWhenTheDiskIsNearlyFullOrCannotBeWritten) {
    options.minimumFreeBytes = UINTMAX_MAX;
    Start();
    EXPECT_TRUE(EventuallyTold("recording stopped"));
    service->Stop();
    service.reset();
    notices.clear();
    options.minimumFreeBytes = 1;
    std::filesystem::remove_all(root);
    { std::ofstream file(root); file << "in the way"; }
    Start();
    EXPECT_TRUE(EventuallyTold("recording stopped"));
    const std::lock_guard lock(fake->mutex);
    EXPECT_TRUE(fake->outputs.empty());
}

TEST_F(RadioAudioServiceTest, NamesThatCouldLeaveTheFolderAreRefused) {
    session->owner = "..";
    Start();
    EXPECT_TRUE(EventuallyTold("recording stopped"));
    EXPECT_FALSE(std::filesystem::exists(folder.path/"aaaa-1"));
}

TEST_F(RadioAudioServiceTest, DeletesExpiredAudioEvenWhenTurnedOff) {
    enabled = false;
    const auto old = root/"1234567"/"old";
    std::filesystem::create_directories(old);
    { std::ofstream file(old/"received-1.wav"); file << "x"; }
    std::filesystem::last_write_time(old/"received-1.wav", std::filesystem::file_time_type::clock::now() - std::chrono::hours(24*31));
    Start();
    EXPECT_TRUE(Eventually([&] { return !std::filesystem::exists(old); }));
}
