#include <gtest/gtest.h>
#include "recordings/RadioAudioFiles.h"
#include "RadioAudioTestFiles.h"

using namespace FlightStrips::recordings;
using namespace FlightStrips::recordings::test;

namespace {
    constexpr Micros kSecond = 1'000'000;
    constexpr long long kEpoch = 1'800'000'000'000;

    class RadioAudioFilesTest : public testing::Test {
    protected:
        TemporaryFolder folder;
        std::filesystem::path session = folder.path/"1234567"/"recording";
        std::unique_ptr<RadioAudioFiles> Open() {
            return std::make_unique<RadioAudioFiles>(session, nlohmann::json{{"recordingId", "recording"}}, [](const Micros time) { return kEpoch + time/1000; });
        }
        static void Play(RadioAudioFiles& files, const Micros from, const Micros to, const std::int16_t value) {
            const std::vector<std::int16_t> packet(480, value);
            for (auto at = from; at < to; at += 10'000) files.Received(at, packet);
        }
    };
}

TEST_F(RadioAudioFilesTest, ReceivedSoundIsSplitAtLongPausesAndKeepsItsTime) {
    auto files = Open();
    Play(*files, 0, kSecond, 0);
    Play(*files, kSecond, 2*kSecond, 500);
    Play(*files, 2*kSecond, 3*kSecond, 3); // dither, a short pause
    Play(*files, 3*kSecond, 4*kSecond, 600);
    Play(*files, 4*kSecond, 20*kSecond, 0);
    Play(*files, 20*kSecond, 21*kSecond, 700);
    files->Close();

    const auto audio = ReadIndex(session, "audio");
    ASSERT_EQ(audio.size(), 2U);
    EXPECT_EQ(audio[0]["file"], "received-1800000001000.wav");
    EXPECT_EQ(audio[0]["startedAt"], kEpoch + 1000);
    EXPECT_EQ(audio[0]["endedAt"], kEpoch + 6000);
    EXPECT_EQ(audio[1]["startedAt"], kEpoch + 20'000);
    EXPECT_EQ(audio[1]["endedAt"], kEpoch + 21'000);
    const auto samples = ReadSamples(session/"received-1800000001000.wav");
    ASSERT_EQ(samples.size(), 5U*kAudioRate);
    EXPECT_EQ(samples.front(), 500);
    EXPECT_EQ(samples[2*kAudioRate], 600);
}

TEST_F(RadioAudioFilesTest, LostPacketsBecomeSilenceAndLongHolesANewFile) {
    auto files = Open();
    Play(*files, 0, 100'000, 500);
    Play(*files, 600'000, 700'000, 600);
    Play(*files, 10*kSecond, 10*kSecond + 100'000, 700);
    files->Close();
    const auto received = AudioFiles(session, "received");
    ASSERT_EQ(received.size(), 2U);
    const auto samples = ReadSamples(received[0]);
    ASSERT_EQ(samples.size(), 33'600U);
    EXPECT_EQ(samples[4800], 0);
    EXPECT_EQ(samples[28'800], 600);
    EXPECT_EQ(ReadSamples(received[1]).size(), 4800U);
}

TEST_F(RadioAudioFilesTest, AClockCorrectionStartsANewFileEvenWithoutAPause) {
    RadioAudioFiles files(session, nlohmann::json::object(), [](const Micros time) { return kEpoch + time/1000 + (time >= kSecond ? 60'000 : 0); });
    Play(files, 0, 2*kSecond, 500);
    files.Close();
    files.Add({.received = true, .callsign = "SAS123", .begin = 0, .end = 2*kSecond, .endReason = "released"});
    files.Add({.begin = 0, .end = 2*kSecond, .endReason = "released", .samples = std::vector<std::int16_t>(2*kAudioRate, 9)});
    const auto transmissions = ReadIndex(session, "transmission");
    ASSERT_EQ(transmissions.size(), 2U);
    EXPECT_EQ(transmissions[0]["startedAt"], kEpoch);
    EXPECT_EQ(transmissions[0]["endedAt"], kEpoch + 62'000);
    EXPECT_EQ(transmissions[1]["endedAt"], kEpoch + 2000);
    const auto audio = ReadIndex(session, "audio");
    ASSERT_EQ(audio.size(), 3U);
    EXPECT_EQ(audio[0]["startedAt"], kEpoch);
    EXPECT_EQ(audio[0]["endedAt"], kEpoch + 1000);
    EXPECT_EQ(audio[1]["startedAt"], kEpoch + 61'000);
    EXPECT_EQ(audio[1]["endedAt"], kEpoch + 62'000);
}

TEST_F(RadioAudioFilesTest, LongSoundIsSplitWithoutLosingAny) {
    auto files = Open();
    const auto length = RadioAudioFiles::kMaxLength + 10*kSecond;
    Play(*files, 0, length, 500);
    files->Close();
    const auto received = AudioFiles(session, "received");
    ASSERT_EQ(received.size(), 2U);
    EXPECT_EQ(ReadSamples(received[0]).size() + ReadSamples(received[1]).size(), static_cast<std::size_t>(MicrosToFrames(length)));
}

TEST_F(RadioAudioFilesTest, FlushedAudioIsAValidWavWhileStillBeingWritten) {
    auto files = Open();
    Play(*files, 0, kSecond, 500);
    files->Flush();
    const auto bytes = ReadBytes(session/"received-1800000000000.wav");
    ASSERT_EQ(bytes.size(), 44U + 2U*kAudioRate);
    EXPECT_EQ(bytes.substr(0, 4) + bytes.substr(8, 8) + bytes.substr(36, 4), "RIFFWAVEfmt data");
    EXPECT_EQ(Number(bytes, 4), bytes.size() - 8);
    EXPECT_EQ(Number(bytes, 20), 0x00010001U); // PCM, one channel
    EXPECT_EQ(Number(bytes, 24), static_cast<std::uint32_t>(kAudioRate));
    EXPECT_EQ(Number(bytes, 40), bytes.size() - 44);
    Play(*files, kSecond, 2*kSecond, 600);
    files->Close();
    EXPECT_EQ(ReadSamples(session/"received-1800000000000.wav").size(), 2U*kAudioRate);
}

TEST_F(RadioAudioFilesTest, ListsTransmissionsAndWritesThoseWithSound) {
    auto files = Open();
    files->Add({.received = true, .callsign = "SAS\xff", .frequencies = {118'105'000}, .begin = 1000, .end = 501'000, .endReason = "released"});
    files->Add({.frequencies = {118'105'000, 121'905'000}, .begin = kSecond, .end = 2*kSecond, .endReason = "released", .samples = std::vector<std::int16_t>(kAudioRate, 9)});
    files->Add({.begin = kSecond, .end = kSecond + 10'000, .endReason = "link-lost", .samples = {7}});
    files->Add({.begin = 3*kSecond, .end = 4*kSecond, .endReason = "released"});

    const auto lines = ReadIndex(session, "transmission");
    ASSERT_EQ(lines.size(), 4U);
    EXPECT_EQ(lines[0]["direction"], "received");
    EXPECT_EQ(lines[0]["startedAt"], kEpoch + 1);
    EXPECT_EQ(lines[0]["endedAt"], kEpoch + 501);
    EXPECT_FALSE(lines[0].contains("file"));
    EXPECT_EQ(lines[1]["direction"], "transmitted");
    EXPECT_EQ(lines[1]["frequencies"], (std::vector<long long>{118'105'000, 121'905'000}));
    EXPECT_EQ(lines[1]["file"], "transmitted-1800000001000.wav");
    EXPECT_EQ(ReadSamples(session/"transmitted-1800000001000.wav"), std::vector<std::int16_t>(kAudioRate, 9));
    // The same millisecond must not overwrite the first file.
    EXPECT_EQ(lines[2]["file"], "transmitted-1800000001001.wav");
    EXPECT_FALSE(lines[3].contains("file"));
}

TEST_F(RadioAudioFilesTest, OpeningTheSameSessionAgainKeepsWhatWasThere) {
    Open()->Add({.begin = 0, .end = 10, .samples = {1}});
    Open()->Add({.begin = 0, .end = 10, .samples = {2}});
    EXPECT_EQ(ReadIndex(session, "session").size(), 2U);
    EXPECT_EQ(AudioFiles(session, "transmitted").size(), 2U);
}

TEST_F(RadioAudioFilesTest, DeletesOneSessionsAudio) {
    const auto write = [](const std::filesystem::path& path) { std::filesystem::create_directories(path.parent_path()); std::ofstream(path) << "x"; };
    for (const auto* id : {"gone", "kept", "mixed"}) write(folder.path/"1234567"/id/"index.jsonl");
    write(folder.path/"1234567"/"mixed"/"notes.txt");
    for (const auto* name : {"received-1.wav", "transmitted-2.wav", "upload.json", "upload.json.part"}) write(folder.path/"1234567"/"gone"/name);
    for (const auto* id : {"gone", "mixed", "missing"}) RadioAudioFiles::Remove(folder.path, "1234567", id);
    EXPECT_FALSE(std::filesystem::exists(folder.path/"1234567"/"gone"));
    EXPECT_TRUE(std::filesystem::exists(folder.path/"1234567"/"kept"/"index.jsonl"));
    EXPECT_FALSE(std::filesystem::exists(folder.path/"1234567"/"mixed"/"index.jsonl"));
    EXPECT_TRUE(std::filesystem::exists(folder.path/"1234567"/"mixed"/"notes.txt"));
}
TEST_F(RadioAudioFilesTest, DeletesOnlyOldAudioItWrote) {
    namespace fs = std::filesystem;
    const auto now = fs::file_time_type::clock::now();
    const auto put = [&](const fs::path& path, const int daysOld) {
        fs::create_directories(path.parent_path());
        { std::ofstream file(path); file << "x"; }
        fs::last_write_time(path, now - std::chrono::hours(24*daysOld));
    };
    const auto owner = folder.path/"1234567";
    put(owner/"old"/"index.jsonl", 31);
    put(owner/"old"/"received-1.wav", 40);
    put(owner/"new"/"index.jsonl", 29);
    put(owner/"new"/"transmitted-1.wav", 31);
    put(owner/"mixed"/"index.jsonl", 40);
    put(owner/"mixed"/"received-2.wav", 40);
    const std::vector<std::string> others{"notes.txt", "received-notes.wav", "transmitted-analysis.wav", "received-.wav", "received-2.wav.bak", "received-2-cut.wav"};
    for (const auto& name : others) put(owner/"mixed"/name, 40);
    put(owner/"mixed"/fs::path(u8"Ærø \u6771.wav"), 40);
    put(owner/"loose.wav", 40);
    put(folder.path/"received-1.wav", 40);

    RadioAudioFiles::RemoveBefore(folder.path, now - RadioAudioFiles::kKeepFor);

    EXPECT_FALSE(fs::exists(owner/"old"));
    EXPECT_TRUE(fs::exists(owner/"new"/"transmitted-1.wav"));
    EXPECT_FALSE(fs::exists(owner/"mixed"/"index.jsonl"));
    EXPECT_FALSE(fs::exists(owner/"mixed"/"received-2.wav"));
    for (const auto& name : others) EXPECT_TRUE(fs::exists(owner/"mixed"/name)) << name;
    EXPECT_TRUE(fs::exists(owner/"mixed"/fs::path(u8"Ærø \u6771.wav")));
    EXPECT_TRUE(fs::exists(owner/"loose.wav"));
    EXPECT_TRUE(fs::exists(folder.path/"received-1.wav"));
    EXPECT_NO_THROW(RadioAudioFiles::RemoveBefore(folder.path/"missing", now));
}
