#include "OpusFile.h"
#include "RadioTransmission.h"
#include <opus.h>
#include <algorithm>
#include <array>
#include <cstdint>
#include <fstream>
#include <memory>
#include <stdexcept>

namespace FlightStrips::recordings {
    namespace {
        constexpr std::size_t kWavHeaderBytes = 44, kMaxPacketBytes = 1275;
        constexpr int kFrame = kAudioRate/50; // 20 ms
        constexpr int kBitsPerSecond = 24'000;

        // RFC 3533 pages, holding whole packets only.
        class OggPages {
        public:
            void Packet(const std::string_view packet, const long long granule) {
                // A packet ends with a segment shorter than 255 bytes.
                const auto segments = packet.size()/255 + 1;
                if (segments_.size() + segments > 255) End(false);
                segments_.append(segments - 1, static_cast<char>(255));
                segments_.push_back(static_cast<char>(packet.size()%255));
                body_ += packet;
                granule_ = granule;
            }
            void End(const bool last) {
                const auto start = file_.size();
                file_ += "OggS";
                Number(0, 1);
                Number((page_ == 0 ? 2U : 0U) | (last ? 4U : 0U), 1);
                Number(static_cast<std::uint64_t>(granule_), 8);
                Number(1, 4); // the only stream in the file
                Number(page_++, 4);
                Number(0, 4);
                Number(segments_.size(), 1);
                file_ += segments_;
                file_ += body_;
                std::uint32_t sum = 0;
                for (auto at = start; at < file_.size(); ++at) {
                    sum ^= static_cast<std::uint32_t>(static_cast<unsigned char>(file_[at])) << 24;
                    for (int bit = 0; bit < 8; ++bit) sum = sum << 1 ^ (sum >> 31 ? 0x04c11db7U : 0U);
                }
                for (int i = 0; i < 4; ++i) file_[start + 22 + i] = static_cast<char>(sum >> 8*i);
                segments_.clear();
                body_.clear();
            }
            std::string Take() { return std::move(file_); }
        private:
            void Number(const std::uint64_t value, const int bytes) {
                for (int i = 0; i < bytes; ++i) file_.push_back(static_cast<char>(value >> 8*i));
            }
            std::string file_, segments_, body_;
            long long granule_ = 0;
            std::uint32_t page_ = 0;
        };
        std::string LittleEndian(const std::uint32_t value, const int bytes) {
            std::string text;
            for (int i = 0; i < bytes; ++i) text.push_back(static_cast<char>(value >> 8*i));
            return text;
        }
    }

    std::string CompressToOpus(const std::filesystem::path& wav, const std::atomic_bool& stop) {
        std::ifstream file(wav, std::ios::binary | std::ios::ate);
        const auto bytes = static_cast<long long>(file.tellg()) - static_cast<long long>(kWavHeaderBytes);
        file.seekg(kWavHeaderBytes);
        if (!file) throw std::runtime_error("could not read audio");
        // Not from the header, which is behind after a crash.
        const auto samples = bytes/2;
        if (samples <= 0) return {};

        int error = OPUS_OK;
        const std::unique_ptr<OpusEncoder, decltype(&opus_encoder_destroy)> encoder(
            opus_encoder_create(kAudioRate, 1, OPUS_APPLICATION_VOIP, &error), &opus_encoder_destroy);
        opus_int32 delay = 0;
        if (error != OPUS_OK || opus_encoder_ctl(encoder.get(), OPUS_SET_BITRATE(kBitsPerSecond)) != OPUS_OK ||
            opus_encoder_ctl(encoder.get(), OPUS_GET_LOOKAHEAD(&delay)) != OPUS_OK) throw std::runtime_error("could not start the audio encoder");

        // RFC 7845: two header pages, then sound. A player skips the encoder's
        // delay at the start, and the last page's position cuts off the padding.
        OggPages pages;
        pages.Packet("OpusHead" + LittleEndian(1, 1) + LittleEndian(1, 1) + LittleEndian(static_cast<std::uint32_t>(delay), 2) +
                     LittleEndian(kAudioRate, 4) + LittleEndian(0, 3), 0);
        pages.End(false);
        constexpr std::string_view vendor = "FlightStrips";
        pages.Packet("OpusTags" + LittleEndian(static_cast<std::uint32_t>(vendor.size()), 4) + std::string(vendor) + LittleEndian(0, 4), 0);
        pages.End(false);

        const auto total = samples + delay;
        std::array<std::int16_t, kFrame> frame{};
        std::array<unsigned char, kMaxPacketBytes> packet{};
        for (long long done = 0, left = samples; done < total;) {
            if (stop) return {};
            const auto count = static_cast<std::size_t>(std::min<long long>(left, kFrame));
            file.read(reinterpret_cast<char*>(frame.data()), static_cast<std::streamsize>(count*2));
            if (!file) throw std::runtime_error("could not read audio");
            std::fill(frame.begin() + static_cast<std::ptrdiff_t>(count), frame.end(), std::int16_t{0});
            left -= static_cast<long long>(count);
            const auto size = opus_encode(encoder.get(), frame.data(), kFrame, packet.data(), static_cast<opus_int32>(packet.size()));
            if (size < 0) throw std::runtime_error("could not compress audio");
            done += kFrame;
            pages.Packet({reinterpret_cast<const char*>(packet.data()), static_cast<std::size_t>(size)}, std::min(done, total));
            if (done%kAudioRate == 0 && done < total) pages.End(false);
        }
        pages.End(true);
        return pages.Take();
    }
}
