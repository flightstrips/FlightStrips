#include "recordings/OpusFile.h"
#include "RadioAudioTestFiles.h"
#include "recordings/RadioAudioFiles.h"
#include <cmath>
#include <gtest/gtest.h>
#include <opus.h>

using namespace FlightStrips::recordings;

namespace {
    struct Page { int flags; long long granule; std::uint32_t serial, number; std::vector<std::string> packets; };

    // Every page of a file, or nothing when its structure is wrong.
    std::vector<Page> ReadPages(const std::string& file) {
        std::vector<Page> pages;
        for (std::size_t at = 0; at < file.size();) {
            if (file.size() < at + 27 || file.compare(at, 5, std::string("OggS\0", 5)) != 0) return {};
            Page page{static_cast<unsigned char>(file[at+5]), 0, test::Number(file, at+14), test::Number(file, at+18), {}};
            std::memcpy(&page.granule, file.data() + at + 6, 8);
            const std::size_t segments = static_cast<unsigned char>(file[at+26]);
            auto body = at + 27 + segments;
            std::string packet;
            bool open = false;
            for (std::size_t i = 0; i < segments; ++i) {
                const std::size_t size = static_cast<unsigned char>(file[at+27+i]);
                if (file.size() < body + size) return {};
                packet += file.substr(body, size);
                body += size;
                open = size == 255;
                if (!open) page.packets.push_back(std::exchange(packet, {}));
            }
            if (open) return {};
            pages.push_back(std::move(page));
            at = body;
        }
        return pages;
    }
    std::filesystem::path Record(const std::filesystem::path& folder, const std::vector<std::int16_t>& samples) {
        RadioAudioFiles files(folder, nlohmann::json::object(), [](const Micros time) { return 1'000 + time/1000; });
        files.Add({false, "", {118'105'000}, 0, FramesToMicros(static_cast<long long>(samples.size())), "released", samples});
        return folder/"transmitted-1000.wav";
    }
    std::vector<std::int16_t> Tone(const std::size_t samples) {
        std::vector<std::int16_t> tone(samples);
        for (std::size_t i = 0; i < samples; ++i) tone[i] = static_cast<std::int16_t>(8000*std::sin(2*3.14159265358979*440*static_cast<double>(i)/kAudioRate));
        return tone;
    }
    const std::atomic_bool kGoOn = false;
}

TEST(OpusFileTest, PlaysTheSameSoundForTheSameTime) {
    const test::TemporaryFolder folder;
    // Ends in the middle of a frame.
    const auto tone = Tone(3*kAudioRate + 123);
    const auto file = CompressToOpus(Record(folder.path, tone), kGoOn);
    EXPECT_LT(file.size(), tone.size()*2/15);
    const auto pages = ReadPages(file);
    ASSERT_GE(pages.size(), 5U);
    ASSERT_EQ(pages[0].packets.size(), 1U);
    const auto head = pages[0].packets[0];
    ASSERT_EQ(head.size(), 19U);
    EXPECT_EQ(head.substr(0, 10), "OpusHead\x01\x01");
    EXPECT_EQ(test::Number(head, 12), 48'000U);
    EXPECT_EQ(pages[1].packets.at(0).substr(0, 8), "OpusTags");
    const auto skip = static_cast<std::size_t>(static_cast<unsigned char>(head[10]) | static_cast<unsigned char>(head[11]) << 8);

    int error = 0;
    auto* decoder = opus_decoder_create(kAudioRate, 1, &error);
    ASSERT_EQ(error, OPUS_OK);
    std::vector<std::int16_t> played;
    for (std::size_t i = 0; i < pages.size(); ++i) {
        EXPECT_EQ(pages[i].number, i);
        EXPECT_EQ(pages[i].serial, pages[0].serial);
        EXPECT_EQ(pages[i].flags, (i == 0 ? 2 : 0) | (i + 1 == pages.size() ? 4 : 0));
        if (i < 2) { EXPECT_EQ(pages[i].granule, 0); continue; }
        for (const auto& packet : pages[i].packets) {
            std::vector<std::int16_t> frame(5760);
            const auto count = opus_decode(decoder, reinterpret_cast<const unsigned char*>(packet.data()), static_cast<opus_int32>(packet.size()), frame.data(), 5760, 0);
            ASSERT_GT(count, 0);
            played.insert(played.end(), frame.begin(), frame.begin() + count);
        }
        if (i + 1 < pages.size()) { EXPECT_EQ(pages[i].granule, static_cast<long long>(played.size())); }
    }
    opus_decoder_destroy(decoder);
    // What a player does: skip the start, and cut off at the last position.
    const auto end = static_cast<std::size_t>(pages.back().granule);
    EXPECT_EQ(end - skip, tone.size());
    ASSERT_GE(played.size(), end);
    double difference = 0, power = 0;
    for (std::size_t i = kAudioRate/10; i < tone.size() - 1000; ++i) {
        difference += std::pow(played[skip+i] - tone[i], 2);
        power += std::pow(tone[i], 2);
    }
    EXPECT_LT(difference, power/20);
}

TEST(OpusFileTest, VeryShortAndVeryLongSoundsAreComplete) {
    const test::TemporaryFolder folder;
    for (const std::size_t samples : {std::size_t{1}, std::size_t{960}, std::size_t{48'000}, std::size_t{300*48'000}}) {
        const auto file = CompressToOpus(Record(folder.path/std::to_string(samples), std::vector<std::int16_t>(samples, 100)), kGoOn);
        const auto pages = ReadPages(file);
        ASSERT_GE(pages.size(), 3U) << samples;
        EXPECT_EQ(pages.back().flags, 4);
        const auto& head = pages[0].packets[0];
        EXPECT_EQ(pages.back().granule - (static_cast<unsigned char>(head[10]) | static_cast<unsigned char>(head[11]) << 8), static_cast<long long>(samples));
    }
}

TEST(OpusFileTest, NothingWithoutSoundOrWhenStopped) {
    const test::TemporaryFolder folder;
    const auto sound = Record(folder.path/"sound", Tone(48'000));
    EXPECT_EQ(CompressToOpus(sound, std::atomic_bool(true)), "");
    std::filesystem::resize_file(sound, 44);
    EXPECT_EQ(CompressToOpus(sound, kGoOn), "");
    EXPECT_THROW(CompressToOpus(folder.path/"missing.wav", kGoOn), std::runtime_error);
}
