//
// Created by fsr19 on 11/01/2025.
//

#include "InfoScreen.h"

#include "plugin/FlightStripsPlugin.h"
#include "recordings/RadioAudioService.h"
#include "recordings/RadioAudioUploader.h"
#include "recordings/RecordingService.h"
#include "websocket/Events.h"

namespace FlightStrips::graphics {
    namespace {
        constexpr wchar_t OpenAppUrl[] = L"https://flightstrips.dk/app";
        constexpr int ResetWindowInset = 20;

        void SetPreferredSessionMode(const std::shared_ptr<configuration::UserConfig>& userConfig,
                                     FlightStripsPlugin* plugin,
                                     const bool preferSweatbox) {
            auto& state = plugin->GetConnectionState();
            if (IsConnectionSessionForced(state.connection_type) || state.prefer_sweatbox == preferSweatbox) {
                return;
            }

            state.prefer_sweatbox = preferSweatbox;
            userConfig->SetPreferSweatboxSession(preferSweatbox);
        }
    }

    InfoScreen::InfoScreen(const std::shared_ptr<authentication::AuthenticationService>& authenticationService,
                           const std::shared_ptr<configuration::UserConfig>& config,
                           const std::weak_ptr<websocket::WebSocketService>& webSocketService,
                           const std::shared_ptr<flightplan::FlightPlanService>& flightPlanService,
                           const std::shared_ptr<runway::RunwayService>& runwayService,
                           std::shared_ptr<PdcClearancePopupState> pdcPopup,
                           std::shared_ptr<vacs::VacsService> vacsService,
                           std::weak_ptr<recordings::RadioAudioService> radioAudioService,
                           std::weak_ptr<recordings::RadioAudioUploader> radioAudioUploader,
                           std::weak_ptr<recordings::RecordingService> recordingService,
                           std::shared_ptr<RecordingWindowState> recordingWindow,
                           FlightStripsPlugin* plugin)
        : authService(authenticationService),
          userConfig(config),
          webSocketService(webSocketService),
          m_flightPlanService(flightPlanService),
          m_runwayService(runwayService),
          m_pdcPopup(std::move(pdcPopup)),
          m_plugin(plugin),
          radioAudioService_(std::move(radioAudioService)),
          radioAudioUploader_(std::move(radioAudioUploader)),
          recordingService_(std::move(recordingService)),
          recordingWindow_(std::move(recordingWindow)) {
        if (recordingWindow_) recordingWindow_->screens[this] = [this] { RequestRefresh(); };
        vacsService_ = std::move(vacsService);
        if (vacsService_) vacsService_->AttachScreen(this, [this] { RequestRefresh(); });
        const auto state = userConfig->GetWindowState();
        placed = {state.x, state.y};
        menubar = {state.x, state.y, state.x + width, state.y + height};
        isMinimized = state.minimized;
    }

    InfoScreen::~InfoScreen() {
        if (vacsService_) vacsService_->DetachScreen(this);
        if (recordingWindow_) recordingWindow_->screens.erase(this);
    }

    void InfoScreen::OnRefresh(HDC hDC, int Phase) {
        if (Phase != EuroScopePlugIn::REFRESH_PHASE_AFTER_LISTS) {
            return;
        }

        const auto needsSquawk = m_plugin->GetNeedsSquawk();
        if (!m_plugin->GetConnectionState().observer && needsSquawk.has_value()) {
            m_plugin->ExecuteNeedsSquawk(needsSquawk.value(),[&] {
                StartTagFunction("", "TopSky plugin", 0, needsSquawk.value().c_str(), "TopSky plugin", 667, {}, {});
            });
        }

        if (hdcHandle != hDC) {
            hdcHandle = hDC;
            graphics.SetHandle(hdcHandle);
        }

        if (!isOpen) {
            DrawRecordingWindowIfOpen();
            return;
        }

        const auto panelData = BuildInfoPanelData();
        const auto popupData = GetPdcPopupData();
        KeepWindowsInsideRadarArea(panelData, popupData);

        DrawInfoPanel(this, graphics, colors, menubar, panelData, isMinimized);
        if (isMinimized) {
            DrawRecordingWindowIfOpen();
            canClick = true;
            return;
        }

        if (m_pdcPopup && m_pdcPopup->isOpen) {
            if (popupData) {
                DrawPdcPopup(*this, graphics, colors, *m_pdcPopup, *popupData);
            } else {
                m_pdcPopup->isOpen = false;
            }
        }

        DrawRecordingWindowIfOpen();
        canClick = true;
    }

    recordings::RecordingState InfoScreen::GetRecordingState() const {
        const auto service = recordingService_.lock();
        return service ? service->State() : recordings::RecordingState::Unavailable;
    }

    std::optional<recordings::RecordingQuestion> InfoScreen::GetRecordingQuestion() const {
        const auto service = recordingService_.lock();
        return service ? service->Question() : std::nullopt;
    }

    RadioAudio InfoScreen::GetRadioAudio() const {
        if (userConfig->GetRadioAudioUpload()) return RadioAudio::Uploaded;
        return userConfig->GetRadioAudioRecording() ? RadioAudio::OnThisPc : RadioAudio::Off;
    }

    void InfoScreen::DrawRecordingWindowIfOpen() {
        if (!recordingWindow_) return;
        const RECT radarArea = GetRadarArea();
        std::optional<RecordingWindowContent> content;
        POINT wanted{};
        if (const auto question = GetRecordingQuestion()) {
            content = BuildRecordingQuestion(*question, GetRadioAudio());
            wanted = recordingWindow_->questionPosition.value_or(PlaceRecordingQuestion(radarArea));
        } else if (recordingWindow_->isOpen) {
            content = BuildRecordingWindow(GetRecordingState(), GetRadioAudio());
            if (!content) recordingWindow_->isOpen = false;
            wanted = recordingWindow_->position.value_or(POINT{menubar.left, menubar.bottom + 2});
        }
        if (!content) return;
        // Screens differ in size, so this does not change the shared position.
        const RECT window = ClampRectToBounds(CalculateRecordingWindowLayout(*content, wanted).window, radarArea);
        DrawRecordingWindow(this, graphics, colors, *content, {window.left, window.top});
    }

    bool InfoScreen::HandleRecordingClick(const int objectType, const char* objectId, const int button) {
        if (objectType < InfoScreenObjectIds::RecordingIcon || objectType > InfoScreenObjectIds::RecordingLater) return false;
        if (!recordingWindow_ || button != EuroScopePlugIn::BUTTON_LEFT) return true;
        const auto question = GetRecordingQuestion();
        if (objectType == InfoScreenObjectIds::RecordingIcon) {
            if (question) {
                // It is already open. Bring it here.
                recordingWindow_->questionPosition = PlaceRecordingWindow(
                    BuildRecordingQuestion(*question, GetRadioAudio()), menubar, GetRadarArea());
            } else {
                recordingWindow_->isOpen = !recordingWindow_->isOpen;
                if (const auto content = BuildRecordingWindow(GetRecordingState(), GetRadioAudio())) {
                    recordingWindow_->position = PlaceRecordingWindow(*content, menubar, GetRadarArea());
                }
            }
        } else if (objectType != InfoScreenObjectIds::RecordingWindow) {
            // A click on a button that is gone, or of a question that was
            // replaced just before, must not do anything.
            if (!question && !recordingWindow_->isOpen) return true;
            if ((question ? std::to_string(question->number) : "") != (objectId ? objectId : "")) return true;
            recordingWindow_->isOpen = false;
            if (const auto service = recordingService_.lock()) {
                switch (objectType) {
                    case InfoScreenObjectIds::RecordingStart: service->StartRecording(); break;
                    case InfoScreenObjectIds::RecordingStop: service->StopRecording(); break;
                    case InfoScreenObjectIds::RecordingDecline: service->DeclineRecording(); break;
                    case InfoScreenObjectIds::RecordingSave: service->DecideEnded(true); break;
                    case InfoScreenObjectIds::RecordingDiscard: service->DecideEnded(false); break;
                    case InfoScreenObjectIds::RecordingLater: service->AskAboutEndedLater(); break;
                    default: break;
                }
            }
        }
        recordingWindow_->Refresh();
        return true;
    }

    InfoPanelData InfoScreen::BuildInfoPanelData() const {
        const auto service = webSocketService.lock();

        InfoPanelData data{};
        data.authenticationState = authService->GetAuthenticationState();
        data.authenticatedName = authService->GetName();
        data.connectionState = m_plugin->GetConnectionState();
        data.sessionSelectable = !IsConnectionSessionForced(data.connectionState.connection_type);
        data.effectiveSession = GetEffectiveSessionName(data.connectionState);
        data.connected = service && service->IsConnected();
        data.backingOff = service && service->IsBackingOff();
        data.pending = service && service->IsPendingConnect();
        data.delaySeconds = service ? service->GetDelaySecondsRemaining() : std::nullopt;
        data.stats = service ? service->GetStats() : websocket::Stats{};
        data.showSettings = userConfig->GetShowSettings();
        data.showStats = userConfig->GetShowStats();
        data.continuousHoldGuidance = userConfig->GetContinuousHoldGuidance();
        data.radioAudioRecording = userConfig->GetRadioAudioRecording();
        data.recordingState = GetRecordingState();
        data.radioAudioUpload = userConfig->GetRadioAudioUpload();
        if (vacsService_) {
            data.vacsView = vacsService_->GetView();
            data.vacsEnabled = vacsService_->Enabled();
            data.vacsMiniPreference = vacsService_->MiniPreference();
        }
        return data;
    }

    std::optional<PdcPopupData> InfoScreen::GetPdcPopupData() const {
        if (m_pdcPopup == nullptr || !m_pdcPopup->isOpen) {
            return std::nullopt;
        }

        const auto flightPlanService = m_flightPlanService.lock();
        const auto runwayService = m_runwayService.lock();
        return BuildPdcPopupData(*m_pdcPopup,
                                 *m_plugin,
                                 flightPlanService.get(),
                                 runwayService.get());
    }

    void InfoScreen::KeepWindowsInsideRadarArea(const InfoPanelData& panelData,
                                                const std::optional<PdcPopupData>& popupData) {
        const RECT radarArea = GetRadarArea();
        int heightBelow = 0;
        if (!isMinimized) {
            heightBelow = CalculateInfoPanelContentHeight(panelData);
        } else if (vacsService_ && vacsService_->ShowMini()) {
            heightBelow = CalculateVacsMiniHeight(panelData.vacsView) - PanelHeaderHeight;
        }
        menubar = PlaceInfoPanel(placed, heightBelow, radarArea);

        if (m_pdcPopup == nullptr || !m_pdcPopup->isOpen || !popupData) {
            return;
        }

        const auto popupSize = CalculatePdcPopupSize(*popupData);
        const RECT popupRect = {
            m_pdcPopup->posX,
            m_pdcPopup->posY,
            m_pdcPopup->posX + popupSize.width,
            m_pdcPopup->posY + popupSize.height,
        };
        const RECT clampedPopup = ClampRectToBounds(popupRect, radarArea);
        m_pdcPopup->posX = clampedPopup.left;
        m_pdcPopup->posY = clampedPopup.top;
    }

    void InfoScreen::ResetWindowPosition() {
        const RECT radarArea = GetRadarArea();
        const int radarWidth = radarArea.right - radarArea.left;
        const int radarHeight = radarArea.bottom - radarArea.top;
        const int x = radarWidth > 0 ? radarArea.left + std::min(ResetWindowInset, radarWidth - 1) : 400;
        const int y = radarHeight > 0 ? radarArea.top + std::min(ResetWindowInset, radarHeight - 1) : 400;

        placed = {x, y};
        menubar = {x, y, x + width, y + height};
        isOpen = true;
        userConfig->SetWindowState({placed.x, placed.y, isMinimized});
        RequestRefresh();
    }

    void InfoScreen::OnAsrContentToBeClosed() {
        if (hdcHandle) {
            hdcHandle = nullptr;
        }
        delete this;
    }

    void InfoScreen::OnMoveScreenObject(int ObjectType, const char* sObjectId, POINT Pt, RECT Area, bool Released) {
        CRadarScreen::OnMoveScreenObject(ObjectType, sObjectId, Pt, Area, Released);
        if (ObjectType == InfoScreenObjectIds::Window) {
            // A click on the title bar is not a move.
            if (Area.left != menubar.left || Area.top != menubar.top) dragged = true;
            if (!dragged) return;
            menubar = Area;
            placed = {Area.left, Area.top};

            if (Released) {
                dragged = false;
                // Dropped partly outside the screen: keep where it is shown.
                KeepWindowsInsideRadarArea(BuildInfoPanelData(), std::nullopt);
                placed = {menubar.left, menubar.top};
                userConfig->SetWindowState({placed.x, placed.y, isMinimized});
            }
        } else if (ObjectType == InfoScreenObjectIds::PdcPopupWindow && m_pdcPopup) {
            m_pdcPopup->posX = Area.left;
            m_pdcPopup->posY = Area.top;
            RequestRefresh();
        } else if (ObjectType == InfoScreenObjectIds::RecordingWindow && recordingWindow_) {
            (GetRecordingQuestion() ? recordingWindow_->questionPosition : recordingWindow_->position) = POINT{Area.left, Area.top};
            recordingWindow_->Refresh();
        }
    }

    void InfoScreen::OnClickScreenObject(int ObjectType, const char* sObjectId, POINT Pt, RECT Area, int Button) {
        if (HandleVacsClick(ObjectType, sObjectId, Pt, Button)) {
            canClick = true;
            RequestRefresh();
            return;
        }
        if (HandleRecordingClick(ObjectType, sObjectId, Button)) {
            return;
        }
        if (!canClick) {
            return;
        }

        canClick = false;
        if (HandleWindowChromeClick(ObjectType) || HandleSessionModeClick(ObjectType) || HandlePdcPopupClick(ObjectType, Pt, Area)) {
            return;
        }

        if (ObjectType == InfoScreenObjectIds::AuthenticationButton) {
            HandleAuthenticationClick();
            return;
        }

        if (ObjectType == InfoScreenObjectIds::OpenAppButton) {
            HandleOpenAppClick();
            return;
        }

        canClick = true;
    }

    bool InfoScreen::HandleVacsClick(int objectType, const char* objectId, POINT point, int button) {
        if (objectType < InfoScreenObjectIds::VacsEnabled || objectType > InfoScreenObjectIds::VacsEnd) return false;
        if (!isOpen || !vacsService_ || button != EuroScopePlugIn::BUTTON_LEFT) return true;
        if (isMinimized && !vacsService_->ShowMini()) return true;
        const auto data = BuildInfoPanelData();
        const auto view = vacsService_->GetView();
        const auto layout = CalculateVacsLayout(menubar.left, isMinimized ? menubar.top : CalculateInfoPanelLayout(data, menubar).vacs.top, isMinimized, view);
        if (objectType == InfoScreenObjectIds::VacsEnabled) {
            if (!isMinimized && PtInRect(&layout.enabled, point)) vacsService_->ToggleEnabled();
            return true;
        }
        if (objectType == InfoScreenObjectIds::VacsMiniPreference) {
            if (!isMinimized) vacsService_->ToggleMini();
            return true;
        }
        if (!view.actionable || view.callId != (objectId ? objectId : "")) return true;
        for (const auto& action : layout.buttons) {
            if (action.objectId != objectType || !PtInRect(&action.rect, point)) continue;
            if (objectType == InfoScreenObjectIds::VacsCall) {
                const auto rows = vacsService_->OpenPicker();
                m_plugin->OpenPopupList(action.rect, "VACS CALL", 2);
                if (rows.empty()) m_plugin->AddPopupListElement("No controllers on VACS", "", TAG_FUNC_VACS_DIAL, false, EuroScopePlugIn::POPUP_ELEMENT_NO_CHECKBOX, true);
                for (const auto& row : rows) m_plugin->AddPopupListElement(row.label.c_str(), row.frequency.c_str(), TAG_FUNC_VACS_DIAL);
            } else {
                const auto command = objectType == InfoScreenObjectIds::VacsAnswer ? vacs::Action::Answer : objectType == InfoScreenObjectIds::VacsReject ? vacs::Action::Reject : objectType == InfoScreenObjectIds::VacsCancel ? vacs::Action::Cancel : vacs::Action::End;
                vacsService_->Execute(command, view.callId);
            }
        }
        return true;
    }

    bool InfoScreen::HandleWindowChromeClick(const int objectType) {
        if (objectType == InfoScreenObjectIds::CloseButton) {
            isOpen = false;
            RequestRefresh();
            return true;
        }

        if (objectType == InfoScreenObjectIds::MinimizeButton) {
            isMinimized = !isMinimized;
            userConfig->SetWindowState({placed.x, placed.y, isMinimized});
            RequestRefresh();
            return true;
        }

        return false;
    }

    bool InfoScreen::HandleSessionModeClick(const int objectType) {
        if (objectType == InfoScreenObjectIds::SessionLiveButton) {
            SetPreferredSessionMode(userConfig, m_plugin, false);
            if (const auto ws = webSocketService.lock()) {
                ws->Reconnect();
            }
            RequestRefresh();
            return true;
        }

        if (objectType == InfoScreenObjectIds::SessionSweatboxButton) {
            SetPreferredSessionMode(userConfig, m_plugin, true);
            if (const auto ws = webSocketService.lock()) {
                ws->Reconnect();
            }
            RequestRefresh();
            return true;
        }

        if (objectType == InfoScreenObjectIds::ContinuousHoldGuidance) {
            userConfig->SetContinuousHoldGuidance(!userConfig->GetContinuousHoldGuidance());
            RequestRefresh();
            return true;
        }

        if (objectType == InfoScreenObjectIds::RadioAudioRecording) {
            userConfig->SetRadioAudioRecording(!userConfig->GetRadioAudioRecording());
            // Turning it off must stop the microphone now, not at the next timer.
            if (const auto service = radioAudioService_.lock()) service->Update();
            RequestRefresh();
            return true;
        }

        if (objectType == InfoScreenObjectIds::RadioAudioUpload) {
            userConfig->SetRadioAudioUpload(!userConfig->GetRadioAudioUpload());
            // Turning it off must break off an upload now, not at the next timer.
            if (const auto uploader = radioAudioUploader_.lock()) uploader->Update();
            RequestRefresh();
            return true;
        }

        if (objectType == InfoScreenObjectIds::StatsToggle) {
            userConfig->SetShowStats(!userConfig->GetShowStats());
            RequestRefresh();
            return true;
        }

        if (objectType == InfoScreenObjectIds::SettingsToggle) {
            userConfig->SetShowSettings(!userConfig->GetShowSettings());
            RequestRefresh();
            return true;
        }

        return false;
    }

    bool InfoScreen::HandlePdcFieldClick(const int objectType, const POINT pt, const RECT area) {
        if (m_pdcPopup == nullptr) {
            return false;
        }

        if (m_plugin->GetConnectionState().observer) {
            return true;
        }

        if (objectType == InfoScreenObjectIds::PdcFieldRunway) {
            StartTagFunction(m_pdcPopup->callsign.c_str(),
                             PLUGIN_NAME,
                             0,
                             "",
                             nullptr,
                             EuroScopePlugIn::TAG_ITEM_FUNCTION_ASSIGNED_RUNWAY,
                             pt,
                             area);
            return true;
        }

        if (objectType == InfoScreenObjectIds::PdcFieldSid) {
            StartTagFunction(m_pdcPopup->callsign.c_str(),
                             PLUGIN_NAME,
                             0,
                             "",
                             nullptr,
                             EuroScopePlugIn::TAG_ITEM_FUNCTION_ASSIGNED_SID,
                             pt,
                             area);
            return true;
        }

        if (objectType == InfoScreenObjectIds::PdcFieldHeading) {
            StartTagFunction(m_pdcPopup->callsign.c_str(), PLUGIN_NAME, 0, "", "TopSky plugin", 14, pt, area);
            return true;
        }

        if (objectType == InfoScreenObjectIds::PdcFieldCfl) {
            StartTagFunction(m_pdcPopup->callsign.c_str(), PLUGIN_NAME, 0, "", "TopSky plugin", 12, pt, area);
            return true;
        }

        if (objectType == InfoScreenObjectIds::PdcFieldSquawk) {
            StartTagFunction(m_pdcPopup->callsign.c_str(), PLUGIN_NAME, 0, "", "TopSky plugin", 62, pt, area);
            return true;
        }

        if (objectType == InfoScreenObjectIds::PdcFieldRemarks) {
            m_plugin->OpenPopupEdit(area, TAG_FUNC_CLEARANCE_SET_REMARKS, m_pdcPopup->clearanceRemarks.c_str());
            return true;
        }

        return false;
    }

    bool InfoScreen::HandlePdcPopupClick(const int objectType, const POINT pt, const RECT area) {
        if (m_pdcPopup == nullptr || !m_pdcPopup->isOpen) {
            return false;
        }

        if (m_plugin->GetConnectionState().observer) {
            if (objectType != InfoScreenObjectIds::PdcBackground) {
                m_pdcPopup->isOpen = false;
                RequestRefresh();
            }
            return true;
        }

        if (objectType == InfoScreenObjectIds::PdcBackground) {
            canClick = true;
            return true;
        }

        if (objectType == InfoScreenObjectIds::PdcSendButton) {
            const auto liveFp = m_plugin->FlightPlanSelect(m_pdcPopup->callsign.c_str());
            const bool alreadyClear = liveFp.IsValid() && liveFp.GetClearenceFlag();
            const auto popupData = GetPdcPopupData();

            switch (ResolvePdcPopupPrimaryAction(popupData ? popupData->pdcState : std::string{}, alreadyClear)) {
                case PdcPopupPrimaryAction::IssueRequestedClearance:
                    if (const auto ws = webSocketService.lock()) {
                        ws->SendEvent(IssuePdcClearanceEvent(
                            m_pdcPopup->callsign,
                            popupData ? popupData->clearanceRemarks : std::string{}));
                    }
                    break;
                case PdcPopupPrimaryAction::SetEuroscopeClearance:
                    m_plugin->SetClearenceFlag(m_pdcPopup->callsign, true);
                    break;
                case PdcPopupPrimaryAction::None:
                    break;
            }

            m_pdcPopup->isOpen = false;
            RequestRefresh();
            return true;
        }

        if (objectType == InfoScreenObjectIds::PdcRtButton) {
            const auto popupData = GetPdcPopupData();
            m_pdcPopup->isOpen = false;
            if (popupData && ShouldSendPdcRevertToVoice(popupData->pdcState)) {
                if (const auto ws = webSocketService.lock()) {
                    ws->SendEvent(PdcRevertToVoiceEvent(m_pdcPopup->callsign));
                }
            }
            RequestRefresh();
            return true;
        }

        if (objectType == InfoScreenObjectIds::PdcCancelButton) {
            const auto liveFp = m_plugin->FlightPlanSelect(m_pdcPopup->callsign.c_str());
            if (liveFp.IsValid() && liveFp.GetClearenceFlag()) {
                m_plugin->SetClearenceFlag(m_pdcPopup->callsign, false);
            }
            m_pdcPopup->isOpen = false;
            RequestRefresh();
            return true;
        }

        if (HandlePdcFieldClick(objectType, pt, area)) {
            canClick = true;
            return true;
        }

        return false;
    }

    void InfoScreen::HandleAuthenticationClick() {
        switch (authService->GetAuthenticationState()) {
            case authentication::LOGIN:
                authService->CancelAuthentication();
                break;
            case authentication::REFRESH:
                break;
            case authentication::AUTHENTICATED:
                authService->Logout();
                break;
            case authentication::NONE:
            default:
                authService->StartAuthentication();
                break;
        }

        RequestRefresh();
    }

    void InfoScreen::HandleOpenAppClick() {
        ShellExecute(nullptr, nullptr, OpenAppUrl, nullptr, nullptr, SW_SHOW);
        RequestRefresh();
    }

    bool InfoScreen::OnCompileCommand(const char* sCommandLine) {
        if (_stricmp(sCommandLine, COMMAND_OPEN) == 0) {
            isOpen = true;
            return true;
        }

        if (_stricmp(sCommandLine, COMMAND_CLOSE) == 0) {
            isOpen = false;
            return true;
        }

        if (_stricmp(sCommandLine, COMMAND_RESET) == 0) {
            ResetWindowPosition();
            return true;
        }

        return false;
    }
}
