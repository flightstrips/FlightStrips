#pragma once
#include <atomic>
#include <string>

namespace FlightStrips::http {

  struct HttpResponse {
    int status_code;
    std::string content;
  };

  struct BearerResponse {
    int status_code;
    std::string content;
    // Server clock from the Date header, in Unix seconds; 0 when absent.
    long long date;
  };


  class Http {
  public:
    static HttpResponse PostUrlEncoded(const std::string& url, const std::string& params);
    static HttpResponse Get(const std::string& url);
    // Must run on a worker. Does not follow redirects with bearer credentials.
    static BearerResponse PutJson(const std::string& url, const std::string& body,
                                const std::string& bearer, const std::atomic_bool& stop);
    // Must run on a worker. Same credential and cancellation rules as PutJson, with time for a larger body.
    static BearerResponse PutBytes(const std::string& url, const std::string& body, const std::string& contentType,
                                 const std::string& bearer, const std::atomic_bool& stop);
    // Must run on a worker. Same credential and cancellation rules as PutJson.
    static BearerResponse GetWithBearer(const std::string& url, const std::string& bearer, const std::atomic_bool& stop);
    // Must run on a worker. Same credential and cancellation rules as PutJson.
    static BearerResponse DeleteWithBearer(const std::string& url, const std::string& bearer, const std::atomic_bool& stop);
    static bool DownloadFile(const std::string& url, const std::string& outputPath);

  private:
    static const char* GetUserAgent();
    static size_t WriteCallback(void *contents, size_t size, size_t nmemb, void *userp);
    static size_t WriteFileCallback(void* contents, size_t size, size_t nmemb, void* userp);

  };

}
