#pragma once
#include "CaptureSpool.h"
#include "euroscope/EuroScopePlugIn.h"
#include "authentication/IAuthenticationService.h"
#include "handlers/TimedEventHandler.h"
#include "handlers/RadarTargetEventHandler.h"
#include "handlers/FlightPlanEventHandler.h"
#include <atomic>
#include <condition_variable>
#include <deque>
#include <memory>
#include <mutex>
#include <thread>
#include <unordered_set>

namespace FlightStrips { class FlightStripsPlugin; }
namespace FlightStrips::recordings {
    class RecordingService final : public handlers::TimedEventHandler,
        public handlers::RadarTargetEventHandler, public handlers::FlightPlanEventHandler {
    public:
        RecordingService(std::weak_ptr<FlightStripsPlugin> plugin,
            std::shared_ptr<authentication::IAuthenticationService> authentication,
            std::string websocketUrl, std::filesystem::path spoolRoot, bool enabled);
        ~RecordingService() override;
        void Stop();
        void OnTimer(int counter) override;
        void RadarTargetPositionEvent(EuroScopePlugIn::CRadarTarget target, bool isRangeOnly) override;
        void RadarTargetOutOfRangeEvent(EuroScopePlugIn::CRadarTarget target) override;
        void FlightPlanEvent(EuroScopePlugIn::CFlightPlan plan) override;
        void ControllerFlightPlanDataEvent(EuroScopePlugIn::CFlightPlan plan, int dataType) override;
        void FlightPlanDisconnectEvent(EuroScopePlugIn::CFlightPlan plan) override;
    private:
        std::weak_ptr<FlightStripsPlugin> plugin;
        std::shared_ptr<authentication::IAuthenticationService> authentication;
        CaptureSpool spool;
        std::string apiOrigin;
        bool enabled;
        // The session/event buffer belongs exclusively to EuroScope's UI thread.
        std::string recordingId, sessionOwner, controllerCallsign, sessionToken;
        std::size_t bufferedBytes=0;
        long long startedAt=0, sequence=0, lastFlush=0;
        long long lastSweep=0;
        std::unordered_set<std::string> knownTargets;
        nlohmann::json events=nlohmann::json::array();
        std::mutex mutex;
        std::condition_variable changed;
        std::deque<PendingBatch> pendingWrites;
        std::string uploadToken, uploadOwner, workerError;
        bool diskReady=false;
        std::atomic_bool stopping=false;
        std::thread diskWorker, uploadWorker;
        void Flush(bool end=false, bool interrupted=false);
        void Add(const char* type, const std::string& callsign, nlohmann::json data);
        void PersistLoop();
        void UploadLoop();
        void ReportError(const char* message);
        static long long Now();
        static nlohmann::json PlanData(EuroScopePlugIn::CFlightPlan plan);
    };
}
