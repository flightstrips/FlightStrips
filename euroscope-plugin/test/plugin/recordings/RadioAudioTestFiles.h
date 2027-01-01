#pragma once
#include <algorithm>
#include <atomic>
#include <chrono>
#include <cstdint>
#include <cstring>
#include <filesystem>
#include <fstream>
#include <iterator>
#include <nlohmann/json.hpp>
#include <string>
#include <vector>

namespace FlightStrips::recordings::test {
    // A folder that is deleted again with everything in it.
    struct TemporaryFolder {
        std::filesystem::path path;
        TemporaryFolder() {
            static std::atomic_int count = 0;
            path = std::filesystem::temp_directory_path()/("flightstrips-radio-audio-" +
                std::to_string(std::chrono::steady_clock::now().time_since_epoch().count()) + "-" + std::to_string(count++));
            std::filesystem::create_directories(path);
        }
        ~TemporaryFolder() { std::error_code ignored; std::filesystem::remove_all(path, ignored); }
        TemporaryFolder(const TemporaryFolder&) = delete;
        TemporaryFolder& operator=(const TemporaryFolder&) = delete;
    };
    inline std::string ReadBytes(const std::filesystem::path& path) {
        std::ifstream file(path, std::ios::binary);
        return {std::istreambuf_iterator<char>(file), {}};
    }
    inline std::uint32_t Number(const std::string& bytes, const std::size_t at) {
        std::uint32_t value = 0;
        if (bytes.size() >= at + 4) std::memcpy(&value, bytes.data() + at, 4);
        return value;
    }
    inline std::vector<std::int16_t> ReadSamples(const std::filesystem::path& path) {
        const auto bytes = ReadBytes(path);
        std::vector<std::int16_t> samples;
        if (bytes.size() > 44) {
            samples.resize((bytes.size() - 44)/2);
            std::memcpy(samples.data(), bytes.data() + 44, samples.size()*2);
        }
        return samples;
    }
    inline std::vector<nlohmann::json> ReadIndex(const std::filesystem::path& directory, const std::string& type = {}) {
        std::ifstream file(directory/"index.jsonl", std::ios::binary);
        std::vector<nlohmann::json> lines;
        for (std::string line; std::getline(file, line);) {
            auto parsed = nlohmann::json::parse(line);
            if (type.empty() || parsed["type"] == type) lines.push_back(std::move(parsed));
        }
        return lines;
    }
    // Every audio file in the folder, oldest name first.
    inline std::vector<std::filesystem::path> AudioFiles(const std::filesystem::path& directory, const std::string& stream) {
        std::vector<std::filesystem::path> files;
        if (!std::filesystem::exists(directory)) return files;
        for (const auto& entry : std::filesystem::directory_iterator(directory))
            if (entry.path().filename().string().starts_with(stream + "-")) files.push_back(entry.path());
        std::sort(files.begin(), files.end());
        return files;
    }
}
