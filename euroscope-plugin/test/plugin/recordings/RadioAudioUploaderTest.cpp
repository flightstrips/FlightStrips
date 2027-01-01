#include <gtest/gtest.h>
#include <condition_variable>
#include <mutex>
#include <set>
#include <thread>
#include "recordings/RadioAudioUploader.h"
#include "RadioAudioTestFiles.h"

using namespace FlightStrips;
using namespace FlightStrips::recordings;
using namespace FlightStrips::recordings::test;
using namespace std::chrono_literals;

namespace {
    constexpr auto kCid = "1234567", kSession = "11111111-1111-4111-8111-111111111111", kOlder = "22222222-2222-4222-8222-222222222222";
    constexpr auto kOpenState = R"({"status":"open","from":0,"before":[],"clips":0,"transmissions":0,"finished":0})";

    struct Request { std::string url, body, type, token; };
    using Answerer = std::function<int(const Request&, const std::atomic_bool&)>;

    // The server, and what EuroScope's thread knows.
    class RadioAudioUploaderTest : public testing::Test {
    protected:
        TemporaryFolder folder;
        // Only used by the test's thread, like the real ones by EuroScope's.
        bool enabled = true;
        RadioAudioUploader::Account account{kCid, "token"};
        std::optional<RecordingSession> session = RecordingSession{kSession, kCid, "EKCH_A_APP", 1'000, 0};
        std::vector<std::string> notices;

        std::mutex mutex;
        std::vector<Request> requests;
        // How often it was asked whether it stores a session, which sends nothing of it.
        int asked = 0;
        // Answers a request; without one, the server accepts everything.
        Answerer server;
        std::unique_ptr<RadioAudioUploader> uploader;

        void Start(const std::chrono::milliseconds quiet = 1h, const std::chrono::milliseconds tick = 5ms) {
            uploader.reset();
            uploader = std::make_unique<RadioAudioUploader>(folder.path, "https://api.example", [this] { return enabled; }, [this] { return account; },
                [this] { return session; }, [this](const std::string& message) { notices.push_back(message); },
                [this](const auto& url, const auto& body, const auto& type, const auto& token, const auto& stop) -> http::BearerResponse {
                    const Request request{url, body, type, token};
                    Answerer answer;
                    {
                        const std::lock_guard lock(mutex);
                        if (IsQuestion(request)) ++asked;
                        else requests.push_back(request);
                        answer = server;
                    }
                    return {answer ? answer(request, stop) : 204, "", 0};
                }, RadioAudioUploader::Options{tick, quiet});
        }
        static bool IsQuestion(const Request& request) { return request.body == R"({"transmissions":[]})"; }
        int Asked() { const std::lock_guard lock(mutex); return asked; }
        void TearDown() override { uploader.reset(); }
        void Answer(Answerer answer) { const std::lock_guard lock(mutex); server = std::move(answer); }
        std::vector<Request> Requests() { const std::lock_guard lock(mutex); return requests; }
        // The names of what was sent, in order.
        std::vector<std::string> Sent(const std::string& id = kSession) {
            std::vector<std::string> names;
            const auto base = "https://api.example/api/recordings/" + id + "/audio/";
            for (const auto& request : Requests()) if (request.url.starts_with(base)) names.push_back(request.url.substr(base.size()));
            return names;
        }
        bool Wait(const std::function<bool()>& done, const std::chrono::milliseconds limit = 10s) {
            const auto end = std::chrono::steady_clock::now() + limit;
            while (!done()) {
                if (std::chrono::steady_clock::now() >= end) return false;
                uploader->Update();
                std::this_thread::sleep_for(2ms);
            }
            return true;
        }
        void Settle() { Wait([] { return false; }, 100ms); }
        std::filesystem::path Folder(const std::string& id = kSession, const std::string& cid = kCid) const { return folder.path/cid/id; }
        std::string State(const std::string& id = kSession) const {
            const auto json = nlohmann::json::parse(ReadBytes(Folder(id)/"upload.json"), nullptr, false);
            return json.is_object() ? json.value("status", "") : "";
        }
        // A call heard and answered, a second of each, at times on the session's clock.
        void Talk(const long long at, const std::string& id = kSession, const std::string& cid = kCid) const {
            // Written elsewhere first, so that the uploader sees all of it at once.
            const TemporaryFolder draft;
            {
                RadioAudioFiles files(draft.path, {{"recordingId", id}}, [](const Micros time) { return time/1000; });
                files.Received(at*1000, std::vector<std::int16_t>(kAudioRate, 1000));
                files.Add({true, "SAS123", {118'105'000}, at*1000, (at + 1000)*1000, "released", {}});
                files.Add({false, "", {118'105'000}, (at + 2000)*1000, (at + 3000)*1000, "released", std::vector<std::int16_t>(kAudioRate, 2000)});
            }
            std::filesystem::create_directories(Folder(id, cid));
            for (const auto& file : std::filesystem::directory_iterator(draft.path))
                if (file.path().extension() == ".wav") std::filesystem::copy_file(file.path(), Folder(id, cid)/file.path().filename());
            std::ofstream(Folder(id, cid)/"index.jsonl", std::ios::binary | std::ios::app) << ReadBytes(draft.path/"index.jsonl");
        }
        static long long Clock() { return std::chrono::duration_cast<std::chrono::milliseconds>(std::chrono::system_clock::now().time_since_epoch()).count(); }
        static bool Contains(const std::vector<std::string>& list, const std::string& value) { return std::find(list.begin(), list.end(), value) != list.end(); }
        [[nodiscard]] bool Told(const char* part) const {
            return std::any_of(notices.begin(), notices.end(), [&](const auto& text) { return text.find(part) != std::string::npos; });
        }
    };
}

TEST_F(RadioAudioUploaderTest, SendsASessionAsItIsRecordedAndEverythingOnce) {
    Start();
    Settle();
    EXPECT_TRUE(Requests().empty()); // no audio is being recorded
    Talk(5'000);
    ASSERT_TRUE(Wait([&] { return Sent().size() == 3; }));
    EXPECT_EQ(Sent(), (std::vector<std::string>{"transmissions", "transmitted-7000", "received-5000"}));
    const auto first = Requests();
    EXPECT_EQ(first[0].type, "application/json");
    EXPECT_EQ(first[0].token, "token");
    EXPECT_EQ(nlohmann::json::parse(first[0].body), nlohmann::json::parse(R"({"transmissions":[
        {"line":1,"direction":"received","callsign":"SAS123","frequencies":[118105000],"startedAt":5000,"endedAt":6000,"endReason":"released"},
        {"line":3,"direction":"transmitted","frequencies":[118105000],"startedAt":7000,"endedAt":8000,"endReason":"released"}]})"));
    EXPECT_EQ(first[1].type, "audio/ogg");
    EXPECT_TRUE(first[1].body.starts_with("OggS"));
    EXPECT_LT(first[1].body.size(), 10'000U);

    Talk(20'000);
    ASSERT_TRUE(Wait([&] { return Sent().size() == 6; }));
    EXPECT_TRUE(Contains(Sent(), "received-20000"));
    // A new EuroScope goes on where this one stopped, also after the session.
    Settle();
    EXPECT_TRUE(Told("is uploaded with the session"));
    EXPECT_EQ(notices.size(), 1U);
    Talk(30'000);
    session.reset();
    Start(0ms);
    ASSERT_TRUE(Wait([&] { return Sent().size() == 9; }));
    Settle();
    auto names = Sent();
    EXPECT_EQ(names.size(), 9U);
    std::erase(names, "transmissions");
    EXPECT_EQ(std::set<std::string>(names.begin(), names.end()).size(), 6U);
    // The files stay on this PC.
    EXPECT_TRUE(std::filesystem::exists(Folder()/"received-5000.wav"));
}

TEST_F(RadioAudioUploaderTest, AStoppedRecordingAndAShortOneDuringAnUploadAreSentToo) {
    Talk(5'000);
    std::atomic_bool sending = false, release = false;
    Answer([&](const Request& request, const std::atomic_bool& stop) {
        if (request.type != "audio/ogg") return 204;
        sending = true;
        while (!release && !stop) std::this_thread::sleep_for(1ms);
        return stop ? -1 : 204;
    });
    Start();
    ASSERT_TRUE(Wait([&] { return sending.load(); }));
    // The controller stops it, and starts and stops another, before the server answers.
    session.reset();
    uploader->Update();
    session = RecordingSession{kOlder, kCid, "EKCH_A_APP", 1'000, 0};
    uploader->Update();
    session.reset();
    uploader->Update();
    release = true;
    Settle();
    // The last audio is written after the stop.
    Talk(20'000);
    Talk(5'000, kOlder);
    ASSERT_TRUE(Wait([&] { return Sent().size() == 6 && Sent(kOlder).size() == 3; }));
    EXPECT_TRUE(Contains(Sent(), "received-20000"));
    EXPECT_TRUE(Contains(Sent(kOlder), "received-5000"));
}

TEST_F(RadioAudioUploaderTest, TurningItOffAlsoForgetsARecordingThatWasStillToBegin) {
    Start();
    Settle();
    session.reset();
    Settle();
    enabled = false;
    Settle();
    Talk(5'000);
    enabled = true;
    Settle();
    EXPECT_TRUE(Requests().empty());
    EXPECT_FALSE(std::filesystem::exists(Folder()/"upload.json"));
}

TEST_F(RadioAudioUploaderTest, TurningItOffAndOnDuringAnUploadForgetsARecordingSinceThen) {
    Talk(5'000);
    std::atomic_bool sending = false, release = false;
    Answer([&](const Request& request, const std::atomic_bool&) {
        if (request.type != "audio/ogg") return 204;
        sending = true;
        // Too late to break it off.
        while (!release) std::this_thread::sleep_for(1ms);
        return 204;
    });
    Start();
    const bool started = Wait([&] { return sending.load(); });
    session = RecordingSession{kOlder, kCid, "EKCH_A_APP", 1'000, 0};
    Talk(5'000, kOlder);
    uploader->Update();
    session.reset();
    enabled = false;
    uploader->Update();
    enabled = true;
    uploader->Update();
    release = true;
    ASSERT_TRUE(started);
    Settle();
    EXPECT_TRUE(Sent(kOlder).empty());
    EXPECT_FALSE(std::filesystem::exists(Folder(kOlder)/"upload.json"));
}

TEST_F(RadioAudioUploaderTest, AllAudioIsSentWhenItsRecordingIsTurnedOnAfterUploading) {
    enabled = false;
    Start();
    Settle();
    enabled = true;
    Settle();
    Talk(5'000);
    ASSERT_TRUE(Wait([&] { return Sent().size() == 3; }));
}

TEST_F(RadioAudioUploaderTest, NothingIsSentWithoutTheSettingOrASignIn) {
    Talk(5'000);
    enabled = false;
    Start();
    Settle();
    enabled = true;
    account = {};
    session.reset();
    Settle();
    EXPECT_TRUE(Requests().empty());
    EXPECT_FALSE(std::filesystem::exists(Folder()/"upload.json"));
}

TEST_F(RadioAudioUploaderTest, TurningItOnNeverSendsWhatWasRecordedBefore) {
    enabled = false;
    Talk(Clock() - 5'000, kOlder);
    Talk(Clock() - 5'000);
    Start();
    Settle();
    enabled = true;
    Settle();
    EXPECT_TRUE(Requests().empty());
    const auto later = Clock() + 1'000;
    Talk(later);
    ASSERT_TRUE(Wait([&] { return Sent().size() == 3; }));
    EXPECT_TRUE(Contains(Sent(), "received-" + std::to_string(later)));
    EXPECT_EQ(nlohmann::json::parse(Requests()[0].body)["transmissions"].size(), 2U);
    Settle();
    EXPECT_EQ(Requests().size(), 3U);
    EXPECT_FALSE(std::filesystem::exists(Folder(kOlder)/"upload.json"));
}

TEST_F(RadioAudioUploaderTest, TurningItOffBreaksOffTheUploadAndKeepsTheRest) {
    Talk(5'000);
    std::atomic_bool sending = false, broken = false;
    Answer([&](const Request& request, const std::atomic_bool& stop) {
        if (request.type != "audio/ogg") return 204;
        sending = true;
        for (int i = 0; i < 5'000 && !stop; ++i) std::this_thread::sleep_for(1ms);
        broken = stop.load();
        return -1;
    });
    Start();
    ASSERT_TRUE(Wait([&] { return sending.load(); }));
    enabled = false;
    uploader->Update();
    ASSERT_TRUE(Wait([&] { return broken.load() && State() == "off"; }, 2s));
    Answer(nullptr);
    Settle();
    EXPECT_EQ(Requests().size(), 2U);
    // What was waiting stays here when it is turned on again.
    enabled = true;
    Settle();
    EXPECT_EQ(Requests().size(), 2U);
    EXPECT_EQ(State(), "open");
    const auto later = Clock() + 1'000;
    Talk(later);
    ASSERT_TRUE(Wait([&] { return Requests().size() == 5; }));
    EXPECT_TRUE(Contains(Sent(), "transmitted-" + std::to_string(later + 2000)));
}

TEST_F(RadioAudioUploaderTest, TurningItOffHoldsWhenAStateCannotBeWrittenAtFirst) {
    Talk(5'000);
    Talk(5'000, kOlder);
    for (const auto* id : {kSession, kOlder}) std::ofstream(Folder(id)/"upload.json") << kOpenState;
    account = {}; // nothing is sent yet
    Start();
    Settle();
    // Something keeps the file from being replaced.
    std::filesystem::create_directory(Folder()/"upload.json.part");
    enabled = false;
    ASSERT_TRUE(Wait([&] { return State(kOlder) == "off"; }));
    EXPECT_EQ(State(), "open");
    enabled = true;
    account = {kCid, "token"};
    Settle();
    EXPECT_TRUE(Requests().empty());
    std::filesystem::remove(Folder()/"upload.json.part");
    Settle();
    EXPECT_EQ(State(), "open"); // again, for what comes now
    EXPECT_TRUE(Requests().empty());
    Talk(Clock() + 1'000);
    ASSERT_TRUE(Wait([&] { return Sent().size() == 3; }));
    Settle();
    EXPECT_EQ(Requests().size(), 3U);
}

TEST_F(RadioAudioUploaderTest, TurningItOnSkipsWhatIsThereWhateverTheClockSaid) {
    enabled = false;
    // The PC's clock was two minutes ahead, and has been corrected since.
    const auto ahead = Clock() + 120'000;
    Talk(ahead);
    // Still being written.
    std::filesystem::copy_file(Folder()/("received-" + std::to_string(ahead) + ".wav"), Folder()/("received-" + std::to_string(ahead + 4'000) + ".wav"));
    Start();
    Settle();
    enabled = true;
    ASSERT_TRUE(Wait([&] { return State() == "open"; }));
    std::ofstream(Folder()/"index.jsonl", std::ios::binary | std::ios::app)
        << nlohmann::json{{"type", "audio"}, {"stream", "received"}, {"file", "received-" + std::to_string(ahead + 4'000) + ".wav"}, {"startedAt", ahead + 4'000}}.dump() << "\n";
    Settle();
    EXPECT_TRUE(Requests().empty());
    Talk(Clock() + 1'000);
    ASSERT_TRUE(Wait([&] { return Sent().size() == 3; }));
    Settle();
    EXPECT_EQ(Requests().size(), 3U);
}

TEST_F(RadioAudioUploaderTest, ACallThatBeganBeforeTurningItOnIsNotSent) {
    enabled = false;
    Talk(Clock() - 60'000);
    Start(1h, 1h);
    Settle();
    enabled = true;
    uploader->Update(); // takes effect at once, not at the next tick
    const auto end = std::chrono::steady_clock::now() + 5s;
    while (!std::filesystem::exists(Folder()/"upload.json") && std::chrono::steady_clock::now() < end) std::this_thread::sleep_for(2ms);
    ASSERT_TRUE(std::filesystem::exists(Folder()/"upload.json"));
    // Listed once it ends, which is after.
    const auto now = Clock();
    const auto call = [](const char* callsign, const long long from, const long long to) {
        return nlohmann::json{{"type", "transmission"}, {"direction", "received"}, {"callsign", callsign}, {"frequencies", {118'105'000}},
                              {"startedAt", from}, {"endedAt", to}, {"endReason", "released"}}.dump() + "\n";
    };
    std::ofstream(Folder()/"index.jsonl", std::ios::binary | std::ios::app) << call("BEFORE", now - 3'000, now + 1'000) << call("AFTER", now + 2'000, now + 3'000);
    Start();
    ASSERT_TRUE(Wait([&] { return Sent().size() == 1; }));
    Settle();
    ASSERT_EQ(Requests().size(), 1U);
    EXPECT_EQ(Requests()[0].body.find("BEFORE"), std::string::npos);
    EXPECT_NE(Requests()[0].body.find("AFTER"), std::string::npos);
}

TEST_F(RadioAudioUploaderTest, AnotherEuroScopeCanTurnItOffAfterItWasTurnedOnHere) {
    enabled = false;
    Talk(Clock() - 60'000);
    Start();
    Settle();
    enabled = true;
    ASSERT_TRUE(Wait([&] { return State() == "open"; }));
    Settle();
    auto state = nlohmann::json::parse(ReadBytes(Folder()/"upload.json"));
    state["status"] = "off";
    std::ofstream(Folder()/"upload.json") << state.dump();
    Talk(Clock() + 1'000);
    Settle();
    EXPECT_EQ(State(), "off");
    EXPECT_TRUE(Requests().empty());
}

TEST_F(RadioAudioUploaderTest, SigningInAsAnotherControllerBreaksOffTheUpload) {
    Talk(5'000);
    std::atomic_bool sending = false, broken = false;
    Answer([&](const Request& request, const std::atomic_bool& stop) {
        if (request.type != "audio/ogg") return 204;
        sending = true;
        for (int i = 0; i < 5'000 && !stop; ++i) std::this_thread::sleep_for(1ms);
        broken = stop.load();
        return -1;
    });
    Start();
    ASSERT_TRUE(Wait([&] { return sending.load(); }));
    account = {"7654321", "other"};
    ASSERT_TRUE(Wait([&] { return broken.load(); }, 2s));
    Settle();
    for (const auto& request : Requests()) EXPECT_EQ(request.token, "token");
}

TEST_F(RadioAudioUploaderTest, ASessionAnotherEuroScopeIsRecordingIsLeftToIt) {
    Talk(5'000);
    std::ofstream(Folder()/"upload.json") << kOpenState;
    session.reset();
    Start();
    Settle();
    EXPECT_TRUE(Requests().empty());
    EXPECT_EQ(Asked(), 0);
}

TEST_F(RadioAudioUploaderTest, AnotherEuroScopeCanTurnItOff) {
    Talk(5'000);
    Answer([&](const Request& request, const std::atomic_bool&) {
        if (IsQuestion(request)) return 204;
        // The other one writes its state while this one is sending.
        auto state = nlohmann::json::parse(ReadBytes(Folder()/"upload.json"));
        state["status"] = "off";
        std::ofstream(Folder()/"upload.json") << state.dump();
        return 204;
    });
    Start();
    ASSERT_TRUE(Wait([&] { return !Requests().empty(); }));
    Talk(20'000);
    Settle();
    EXPECT_EQ(Requests().size(), 1U);
    EXPECT_EQ(State(), "off");
    // Until it is turned on here.
    Answer(nullptr);
    enabled = false;
    uploader->Update();
    enabled = true;
    ASSERT_TRUE(Wait([&] { return State() == "open"; }));
    Settle();
    EXPECT_EQ(Requests().size(), 1U);
}

TEST_F(RadioAudioUploaderTest, ASessionTheServerDoesNotKnowYetIsTriedAgain) {
    Talk(5'000);
    std::atomic_int tries = 0;
    Answer([&](const Request&, const std::atomic_bool&) { return ++tries == 1 ? 404 : tries == 2 ? 503 : 204; });
    Start();
    ASSERT_TRUE(Wait([&] { return tries == 1; }));
    Settle();
    EXPECT_EQ(tries, 1); // not at once
    // Nothing of an unsaved session leaves the PC.
    EXPECT_TRUE(Requests().empty());
    ASSERT_TRUE(Wait([&] { return Sent().size() == 3; }));
    EXPECT_EQ(Sent(), (std::vector<std::string>{"transmissions", "transmitted-7000", "received-5000"}));
    EXPECT_EQ(Asked(), 3);
}

TEST_F(RadioAudioUploaderTest, SoundWithoutTransmissionsWaitsForTheSessionToo) {
    Talk(5'000);
    std::string sound;
    for (const auto& line : RadioAudioFiles::ReadIndex(Folder())) if (line["type"] == "audio") sound += line.dump() + "\n";
    std::ofstream(Folder()/"index.jsonl", std::ios::binary | std::ios::trunc) << sound;
    std::atomic_int status = 404;
    // Only a clear yes will do.
    Answer([&](const Request&, const std::atomic_bool&) { return status == 404 && Asked() == 2 ? 400 : status.load(); });
    Start();
    ASSERT_TRUE(Wait([&] { return Asked() == 2; }));
    Settle();
    EXPECT_TRUE(Requests().empty());
    status = 204;
    ASSERT_TRUE(Wait([&] { return Sent().size() == 2; }));
}

TEST_F(RadioAudioUploaderTest, AClipIsCompressedOnceHoweverOftenItIsTried) {
    Talk(5'000);
    std::atomic_int clips = 0;
    Answer([&](const Request& request, const std::atomic_bool&) { return request.type == "audio/ogg" && ++clips == 1 ? 503 : 204; });
    Start();
    ASSERT_TRUE(Wait([&] { return clips == 1; }));
    // Compressing it again would show.
    std::ofstream(Folder()/"transmitted-7000.wav", std::ios::binary | std::ios::trunc) << std::string(44 + 96'000, 'x');
    ASSERT_TRUE(Wait([&] { return Sent().size() == 4; }));
    EXPECT_EQ(Sent(), (std::vector<std::string>{"transmissions", "transmitted-7000", "transmitted-7000", "received-5000"}));
    EXPECT_EQ(Requests()[1].body, Requests()[2].body);
}

TEST_F(RadioAudioUploaderTest, AWaitingSessionDoesNotKeepTheOthers) {
    Talk(5'000);
    Talk(5'000, kOlder);
    std::ofstream(Folder(kOlder)/"upload.json") << kOpenState;
    Answer([&](const Request& request, const std::atomic_bool&) { return request.url.find(kSession) != std::string::npos ? 404 : 204; });
    Start(0ms);
    ASSERT_TRUE(Wait([&] { return Sent(kOlder).size() == 3; }));
    EXPECT_GE(Asked(), 2);
    EXPECT_TRUE(Sent().empty());
    EXPECT_EQ(State(), "open");
}

TEST_F(RadioAudioUploaderTest, ARefusedSessionIsNotTriedAgain) {
    for (const auto status : {410, 413}) {
        const std::string id = status == 410 ? kSession : kOlder;
        session->id = id;
        Talk(5'000, id);
        Answer([=](const Request&, const std::atomic_bool&) { return status; });
        notices.clear();
        const auto before = Asked();
        Start();
        // Not by reading the state: on Windows that can keep it from being replaced.
        ASSERT_TRUE(Wait([&] { return Asked() > before; }));
        Settle();
        EXPECT_EQ(State(id), "refused");
        Start();
        Settle();
        EXPECT_EQ(Asked(), before + 1) << status;
        EXPECT_TRUE(Sent(id).empty());
        EXPECT_EQ(Told("no more room"), status == 413);
    }
}

TEST_F(RadioAudioUploaderTest, WhatTheServerCannotUseDoesNotKeepTheRest) {
    Talk(5'000);
    // Damaged, and named in a way that is not ours.
    std::filesystem::resize_file(Folder()/"transmitted-7000.wav", 44);
    std::ofstream(Folder()/"index.jsonl", std::ios::binary | std::ios::app) << "nonsense\n[]\n" << R"({"type":"audio","file":"../../secret.wav","startedAt":6000})" << "\n";
    std::ofstream(folder.path/"secret.wav") << std::string(100'000, 'x');
    Talk(9'000);
    Answer([](const Request& request, const std::atomic_bool&) { return request.url.ends_with("received-5000") ? 400 : 204; });
    Start();
    ASSERT_TRUE(Wait([&] { return Contains(Sent(), "received-9000"); }));
    Settle();
    EXPECT_EQ(Sent(), (std::vector<std::string>{"transmissions", "received-5000", "transmitted-11000", "received-9000"}));
}

TEST_F(RadioAudioUploaderTest, OnlyTheSignedInControllersSessionsAreSent) {
    Talk(5'000, kSession, "7654321");
    std::ofstream(Folder(kSession, "7654321")/"upload.json") << kOpenState;
    session.reset();
    Start(0ms);
    Settle();
    EXPECT_TRUE(Requests().empty());
    account = {"7654321", "other"};
    ASSERT_TRUE(Wait([&] { return Requests().size() == 3; }));
    EXPECT_EQ(Requests()[0].token, "other");
}

TEST_F(RadioAudioUploaderTest, AudioACrashLeftUnlistedIsSentToo) {
    Talk(5'000);
    // Cut off in the middle of its last line, which lists a file.
    auto index = ReadBytes(Folder()/"index.jsonl");
    index.resize(index.size() - 10);
    std::ofstream(Folder()/"index.jsonl", std::ios::binary | std::ios::trunc) << index;
    Start();
    ASSERT_TRUE(Wait([&] { return Sent().size() == 2; }));
    Settle();
    EXPECT_EQ(Sent().size(), 2U); // the session is running: it may still be written
    session.reset();
    const auto old = std::filesystem::file_time_type::clock::now() - 24h;
    std::filesystem::last_write_time(Folder()/"index.jsonl", old);
    Start(0ms);
    ASSERT_TRUE(Wait([&] { return Sent().size() == 3; }));
    EXPECT_EQ(Sent().back(), "received-5000");
    EXPECT_LT(std::filesystem::last_write_time(Folder()/"index.jsonl"), old + 1min); // or it would be kept for longer
    const auto lines = RadioAudioFiles::ReadIndex(Folder());
    EXPECT_EQ(lines.back()["stream"], "received");
    EXPECT_EQ(lines.back()["startedAt"], 5000);
    EXPECT_EQ(lines.back()["endedAt"], 6000);
    Settle();
    EXPECT_EQ(Sent().size(), 3U);
}

TEST_F(RadioAudioUploaderTest, StoppingDoesNotWaitForTheServer) {
    Talk(5'000);
    std::atomic_bool sending = false;
    Answer([&](const Request&, const std::atomic_bool& stop) {
        sending = true;
        while (!stop) std::this_thread::sleep_for(1ms);
        return -1;
    });
    Start();
    ASSERT_TRUE(Wait([&] { return sending.load(); }));
    const auto start = std::chrono::steady_clock::now();
    uploader->Stop();
    EXPECT_LT(std::chrono::steady_clock::now() - start, 1s);
    EXPECT_EQ(Asked(), 1);
}

TEST_F(RadioAudioUploaderTest, AnUnreadableStateSendsNothing) {
    Talk(5'000);
    std::ofstream(Folder()/"upload.json") << "{";
    Start();
    Settle();
    EXPECT_TRUE(Requests().empty());
}

TEST_F(RadioAudioUploaderTest, ItsStateGoesWithTheAudioAndDoesNotKeepIt) {
    Talk(5'000);
    std::ofstream(Folder()/"upload.json.part") << "{";
    const auto now = std::filesystem::file_time_type::clock::now();
    for (const auto& file : std::filesystem::directory_iterator(Folder())) std::filesystem::last_write_time(file.path(), now - 2h);
    std::ofstream(Folder()/"upload.json") << "{}";
    RadioAudioFiles::RemoveBefore(folder.path, now - 1h);
    EXPECT_FALSE(std::filesystem::exists(Folder()));
}
