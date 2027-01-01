#pragma once
#include <atomic>
#include <filesystem>
#include <string>

namespace FlightStrips::recordings {
    // Compresses one of RadioAudioFiles' WAV files to an Ogg Opus file in memory,
    // about a thirtieth of the size. Returns nothing when asked to stop, or when
    // there is no sound in the file. Throws when the file cannot be read.
    std::string CompressToOpus(const std::filesystem::path& wav, const std::atomic_bool& stop);
}
