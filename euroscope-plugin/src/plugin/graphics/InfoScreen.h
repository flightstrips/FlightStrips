//
// Created by fsr19 on 11/01/2025.
//

#pragma once
#include "Colors.h"
#include "Graphics.h"
#include "InfoPanel.h"
#include "PdcPopup.h"
#include "PdcClearancePopupState.h"
#include "RecordingWindow.h"
#include "authentication/AuthenticationService.h"
#include "websocket/WebSocketService.h"
#include "vacs/VacsService.h"

namespace FlightStrips::recordings { class RadioAudioService; class RadioAudioUploader; class RecordingService; }

namespace FlightStrips {
    class FlightStripsPlugin;
    namespace flightplan {
        class FlightPlanService;
    }
    namespace runway {
        class RunwayService;
    }
}

namespace FlightStrips::graphics {
    class InfoScreen : public EuroScopePlugIn::CRadarScreen {
    public:
        explicit InfoScreen(const std::shared_ptr<authentication::AuthenticationService> &authenticationService,
                            const std::shared_ptr<configuration::UserConfig> &config,
                            const std::weak_ptr<websocket::WebSocketService> &webSocketService,
                            const std::shared_ptr<flightplan::FlightPlanService>& flightPlanService,
                            const std::shared_ptr<runway::RunwayService>& runwayService,
                            std::shared_ptr<PdcClearancePopupState> pdcPopup,
                            std::shared_ptr<vacs::VacsService> vacsService,
                            std::weak_ptr<recordings::RadioAudioService> radioAudioService,
                            std::weak_ptr<recordings::RadioAudioUploader> radioAudioUploader,
                            std::weak_ptr<recordings::RecordingService> recordingService,
                            std::shared_ptr<RecordingWindowState> recordingWindow,
                            FlightStripsPlugin* plugin);


        void OnRefresh(HDC hDC, int Phase) override;
        ~InfoScreen();

        void OnAsrContentToBeClosed() override;

        void OnMoveScreenObject(int ObjectType, const char *sObjectId, POINT Pt, RECT Area, bool Released) override;

        void OnClickScreenObject(int ObjectType, const char *sObjectId, POINT Pt, RECT Area, int Button) override;

        bool OnCompileCommand(const char * sCommandLine ) override;

    private:
        const int height = PanelHeaderHeight;
        const int width = PanelWidth;

        bool isOpen = true;
        bool isMinimized = false;
        bool canClick = true;

        std::shared_ptr<authentication::AuthenticationService> authService;
        std::shared_ptr<configuration::UserConfig> userConfig;
        std::weak_ptr<websocket::WebSocketService> webSocketService;
        std::weak_ptr<flightplan::FlightPlanService> m_flightPlanService;
        std::weak_ptr<runway::RunwayService> m_runwayService;
        std::shared_ptr<PdcClearancePopupState> m_pdcPopup;
        FlightStripsPlugin *m_plugin;
        std::shared_ptr<vacs::VacsService> vacsService_;
        std::weak_ptr<recordings::RadioAudioService> radioAudioService_;
        std::weak_ptr<recordings::RadioAudioUploader> radioAudioUploader_;
        std::weak_ptr<recordings::RecordingService> recordingService_;
        std::shared_ptr<RecordingWindowState> recordingWindow_;
        [[nodiscard]] recordings::RecordingState GetRecordingState() const;
        [[nodiscard]] std::optional<recordings::RecordingQuestion> GetRecordingQuestion() const;
        [[nodiscard]] RadioAudio GetRadioAudio() const;
        void DrawRecordingWindowIfOpen();
        bool HandleRecordingClick(int objectType, const char* objectId, int button);
        bool HandleVacsClick(int objectType, const char* objectId, POINT point, int button);

        // Where the controller put the panel. The title bar is elsewhere while
        // the panel would not fit there, for example with a group unfolded.
        POINT placed;
        bool dragged = false;
        RECT menubar;
        HDC hdcHandle = nullptr;
        Graphics graphics;
        Colors colors;

        [[nodiscard]] InfoPanelData BuildInfoPanelData() const;
        [[nodiscard]] std::optional<PdcPopupData> GetPdcPopupData() const;
        bool HandleWindowChromeClick(int objectType);
        bool HandleSessionModeClick(int objectType);
        bool HandlePdcPopupClick(int objectType, POINT pt, RECT area);
        bool HandlePdcFieldClick(int objectType, POINT pt, RECT area);
        void KeepWindowsInsideRadarArea(const InfoPanelData& panelData, const std::optional<PdcPopupData>& popupData);
        void ResetWindowPosition();
        void HandleOpenAppClick();
        void HandleAuthenticationClick();
    };
}
