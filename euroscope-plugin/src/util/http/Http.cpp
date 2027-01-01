#include "Http.h"
#include "Version.h"
#include <curl/curl.h>
#include <algorithm>
#include <cctype>
#include <fstream>
#include <string_view>

#include "Logger.hpp"

namespace FlightStrips::http {
    namespace {
        size_t DateHeaderCallback(char* buffer, size_t size, size_t count, void* userdata) {
            const std::string line(buffer, size * count);
            constexpr std::string_view name = "date:";
            if (line.size() > name.size() && std::equal(name.begin(), name.end(), line.begin(),
                    [](char expected, char actual) { return expected == std::tolower(static_cast<unsigned char>(actual)); })) {
                auto value = line.substr(name.size());
                while (!value.empty() && (value.back() == '\r' || value.back() == '\n')) value.pop_back();
                const auto parsed = curl_getdate(value.c_str(), nullptr);
                if (parsed > 0) *static_cast<long long*>(userdata) = static_cast<long long>(parsed);
            }
            return size * count;
        }

        BearerResponse BearerRequest(const char* method, const std::string& url, const std::string* body,
                                   const std::string& bearer, const std::atomic_bool& stop, const char* userAgent,
                                   size_t (*write)(void*, size_t, size_t, void*),
                                   const std::string& contentType = "application/json", long timeoutSeconds = 10);
    }

    BearerResponse Http::PutJson(const std::string& url, const std::string& body,
                              const std::string& bearer, const std::atomic_bool& stop) {
        return BearerRequest("PUT", url, &body, bearer, stop, GetUserAgent(), WriteCallback);
    }

    BearerResponse Http::PutBytes(const std::string& url, const std::string& body, const std::string& contentType,
                                const std::string& bearer, const std::atomic_bool& stop) {
        return BearerRequest("PUT", url, &body, bearer, stop, GetUserAgent(), WriteCallback, contentType, 120);
    }

    BearerResponse Http::GetWithBearer(const std::string& url, const std::string& bearer, const std::atomic_bool& stop) {
        return BearerRequest("GET", url, nullptr, bearer, stop, GetUserAgent(), WriteCallback);
    }

    BearerResponse Http::DeleteWithBearer(const std::string& url, const std::string& bearer, const std::atomic_bool& stop) {
        return BearerRequest("DELETE", url, nullptr, bearer, stop, GetUserAgent(), WriteCallback);
    }

    namespace {
    BearerResponse BearerRequest(const char* method, const std::string& url, const std::string* body,
                               const std::string& bearer, const std::atomic_bool& stop, const char* userAgent,
                               size_t (*write)(void*, size_t, size_t, void*),
                               const std::string& contentType, const long timeoutSeconds) {
        const auto curl = curl_easy_init();
        if (!curl) return {-1, "curl initialization failed", 0};
        const auto authorization = "Authorization: Bearer " + bearer;
        auto* headers = curl_slist_append(nullptr, ("Content-Type: " + contentType).c_str());
        headers = curl_slist_append(headers, authorization.c_str());
        std::string content;
        long long date = 0;
        curl_easy_setopt(curl, CURLOPT_URL, url.c_str());
        curl_easy_setopt(curl, CURLOPT_CUSTOMREQUEST, method);
        curl_easy_setopt(curl, CURLOPT_HTTPHEADER, headers);
        if (body) {
            curl_easy_setopt(curl, CURLOPT_POSTFIELDS, body->c_str());
            curl_easy_setopt(curl, CURLOPT_POSTFIELDSIZE, static_cast<long>(body->size()));
        }
        curl_easy_setopt(curl, CURLOPT_WRITEFUNCTION, write);
        curl_easy_setopt(curl, CURLOPT_WRITEDATA, &content);
        curl_easy_setopt(curl, CURLOPT_HEADERFUNCTION, DateHeaderCallback);
        curl_easy_setopt(curl, CURLOPT_HEADERDATA, &date);
        curl_easy_setopt(curl, CURLOPT_USERAGENT, userAgent);
        curl_easy_setopt(curl, CURLOPT_CONNECTTIMEOUT, 5L);
        curl_easy_setopt(curl, CURLOPT_TIMEOUT, timeoutSeconds);
        curl_easy_setopt(curl, CURLOPT_NOSIGNAL, 1L);
        curl_easy_setopt(curl, CURLOPT_NOPROGRESS, 0L);
        curl_easy_setopt(curl, CURLOPT_XFERINFODATA, &stop);
        curl_easy_setopt(curl, CURLOPT_XFERINFOFUNCTION,
            +[](void* data, curl_off_t, curl_off_t, curl_off_t, curl_off_t) -> int {
                return static_cast<const std::atomic_bool*>(data)->load() ? 1 : 0;
            });
        const auto result = curl_easy_perform(curl);
        long status = 0;
        if (result == CURLE_OK) curl_easy_getinfo(curl, CURLINFO_RESPONSE_CODE, &status);
        curl_slist_free_all(headers);
        curl_easy_cleanup(curl);
        return {result == CURLE_OK ? static_cast<int>(status) : -1, std::move(content), result == CURLE_OK ? date : 0};
    }
    }
    const char* Http::GetUserAgent() {
        static const std::string userAgent = "FlightStripsPlugin/" + std::string(PLUGIN_VERSION);
        return userAgent.c_str();
    }

    HttpResponse Http::PostUrlEncoded(const std::string &url, const std::string &params){
        const auto curl = curl_easy_init();
        if (!curl) return {-1, "curl_easy_init failed"};

        std::string resultBuffer;
        curl_easy_setopt(curl, CURLOPT_URL, url.c_str());
        curl_easy_setopt(curl, CURLOPT_POSTFIELDS, params.c_str());
        curl_easy_setopt(curl, CURLOPT_WRITEFUNCTION, WriteCallback);
        curl_easy_setopt(curl, CURLOPT_WRITEDATA, &resultBuffer);
        curl_easy_setopt(curl, CURLOPT_FOLLOWLOCATION, 1L);
        curl_easy_setopt(curl, CURLOPT_USERAGENT, GetUserAgent());
        curl_easy_setopt(curl, CURLOPT_CONNECTTIMEOUT, 10L);
        curl_easy_setopt(curl, CURLOPT_TIMEOUT, 15L);

        if (const auto result = curl_easy_perform(curl); result != CURLE_OK) {
            curl_easy_cleanup(curl);
            return {-1,curl_easy_strerror(result)};
        }

        int http_code = 0;
        curl_easy_getinfo (curl, CURLINFO_RESPONSE_CODE, &http_code);
        curl_easy_cleanup(curl);

        return {http_code, resultBuffer};
    }

    HttpResponse Http::Get(const std::string &url) {
        const auto curl = curl_easy_init();
        if (!curl) return {-1, "curl_easy_init failed"};

        std::string resultBuffer;
        curl_easy_setopt(curl, CURLOPT_URL, url.c_str());
        curl_easy_setopt(curl, CURLOPT_WRITEFUNCTION, WriteCallback);
        curl_easy_setopt(curl, CURLOPT_WRITEDATA, &resultBuffer);
        curl_easy_setopt(curl, CURLOPT_FOLLOWLOCATION, 1L);
        curl_easy_setopt(curl, CURLOPT_USERAGENT, GetUserAgent());
        curl_easy_setopt(curl, CURLOPT_CONNECTTIMEOUT, 10L);
        curl_easy_setopt(curl, CURLOPT_TIMEOUT, 15L);

        const auto result = curl_easy_perform(curl);

        if (result != CURLE_OK) {
            curl_easy_cleanup(curl);
            return {-1, curl_easy_strerror(result)};
        }

        int http_code = 0;
        curl_easy_getinfo(curl, CURLINFO_RESPONSE_CODE, &http_code);
        curl_easy_cleanup(curl);

        return {http_code, resultBuffer};
    }

    size_t Http::WriteCallback(void *contents, size_t size, size_t nmemb, void *userp) {
        static_cast<std::string *>(userp)->append(static_cast<char *>(contents), size * nmemb);
        return size * nmemb;
    }

    size_t Http::WriteFileCallback(void* contents, size_t size, size_t nmemb, void* userp) {
        auto* stream = static_cast<std::ofstream*>(userp);
        stream->write(static_cast<char*>(contents), size * nmemb);
        return size * nmemb;
    }

    bool Http::DownloadFile(const std::string& url, const std::string& outputPath) {
        const auto curl = curl_easy_init();
        if (!curl) {
            return false;
        }

        std::ofstream outFile(outputPath, std::ios::binary);
        if (!outFile.is_open()) {
            curl_easy_cleanup(curl);
            return false;
        }

        curl_easy_setopt(curl, CURLOPT_URL, url.c_str());
        curl_easy_setopt(curl, CURLOPT_WRITEFUNCTION, WriteFileCallback);
        curl_easy_setopt(curl, CURLOPT_WRITEDATA, &outFile);
        curl_easy_setopt(curl, CURLOPT_FOLLOWLOCATION, 1L);
        curl_easy_setopt(curl, CURLOPT_USERAGENT, GetUserAgent());
        curl_easy_setopt(curl, CURLOPT_CONNECTTIMEOUT, 10L);
        curl_easy_setopt(curl, CURLOPT_TIMEOUT, 60L);

        const auto result = curl_easy_perform(curl);

        outFile.close();

        if (result != CURLE_OK) {
            curl_easy_cleanup(curl);
            const auto error = curl_easy_strerror(result);
            Logger::Error("Failed to download file from {}: {}", url, error);
            return false;
        }

        int http_code = 0;
        curl_easy_getinfo(curl, CURLINFO_RESPONSE_CODE, &http_code);
        curl_easy_cleanup(curl);

        return http_code == 200;
    }
}
