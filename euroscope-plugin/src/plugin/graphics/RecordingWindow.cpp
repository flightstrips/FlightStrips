#include "RecordingWindow.h"

#include <algorithm>
#include <chrono>
#include <cstdio>
#include <set>

#include "InfoScreenObjectIds.h"

namespace FlightStrips::graphics {
    namespace {
        constexpr int WindowWidth = 320;
        constexpr int HeaderHeight = 17;
        constexpr int LineHeight = 15;
        constexpr int ButtonWidth = 120;
        constexpr int ButtonHeight = 18;
        constexpr int Padding = 8;
        constexpr int QuestionTop = 60;

        constexpr auto AudioUploaded = "Any radio audio is then uploaded too.";

        struct Utc {int day, hour, minute; const char* month;};
        Utc ToUtc(const long long epochMs) {
            using namespace std::chrono;
            constexpr const char* months[] = {"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"};
            const auto time = floor<minutes>(sys_time<milliseconds>(milliseconds(epochMs)));
            const auto date = floor<days>(time);
            const year_month_day day(date);
            const auto minute = static_cast<int>((time - date).count());
            return {static_cast<int>(static_cast<unsigned>(day.day())), minute/60, minute%60,
                    months[static_cast<unsigned>(day.month()) - 1]};
        }
        // Such as "EKCH_A_TWR +1, 31 Dec 18:02-20:15 UTC", with the number of
        // other positions in the same time online.
        std::string Describe(const std::vector<recordings::SessionSummary>& sessions) {
            if (sessions.empty()) return {};
            std::set<std::string> callsigns;
            for (const auto& session : sessions) callsigns.insert(session.controllerCallsign);
            const auto begin = ToUtc(sessions.front().startedAt);
            const auto end = ToUtc(sessions.back().endedAt.value_or(sessions.back().capturedThrough));
            char times[40];
            std::snprintf(times, sizeof(times), ", %d %s %02d:%02d-%02d:%02d UTC", begin.day, begin.month, begin.hour, begin.minute, end.hour, end.minute);
            return sessions.back().controllerCallsign + (callsigns.size() > 1 ? " +" + std::to_string(callsigns.size() - 1) : "") + times;
        }
    }

    RecordingWindowContent BuildRecordingQuestion(const recordings::RecordingQuestion& question, const RadioAudio radioAudio) {
        if (question.kind == recordings::RecordingQuestion::Kind::Save) {
            RecordingWindowContent content{
                    {"Save your session?",
                     Describe(question.sessions),
                     "Save uploads its radar and strips to",
                     "FlightStrips Playback. Discard deletes",
                     "them, with any radio audio. Otherwise",
                     "they are deleted after 30 days."},
                    {{InfoScreenObjectIds::RecordingSave, "Save"},
                     {InfoScreenObjectIds::RecordingDiscard, "Discard"},
                     {InfoScreenObjectIds::RecordingLater, "Later"}},
                    std::to_string(question.number)};
            if (radioAudio == RadioAudio::Uploaded) {
                content.lines = {content.lines[0], content.lines[1],
                                 "Save uploads its radar, strips and any",
                                 "radio audio to FlightStrips Playback.",
                                 "Discard deletes them. Otherwise they are",
                                 "deleted after 30 days."};
            }
            return content;
        }
        RecordingWindowContent content{
            {"Record this session?",
             "That includes radar and strips since you",
             "connected. If not, you can still save it",
             "for 30 days. Meanwhile its radar stays on",
             "this PC, and its strips on the server."},
            {{InfoScreenObjectIds::RecordingStart, "Record"},
             {InfoScreenObjectIds::RecordingDecline, "Not now"}},
            std::to_string(question.number)};
        if (!question.sessions.empty()) {
            const auto begin = ToUtc(question.sessions.front().startedAt);
            char since[40];
            std::snprintf(since, sizeof(since), "%d %s %02d:%02d UTC.", begin.day, begin.month, begin.hour, begin.minute);
            content.lines = {"Record this session and those before it?",
                             "That includes radar and strips since",
                             std::string(since) + " If not, you can still",
                             "save them for 30 days. Meanwhile their",
                             "radar stays on this PC, and their strips",
                             "on the server."};
        }
        if (radioAudio == RadioAudio::OnThisPc) content.lines.emplace_back("Radio audio stays on this PC either way.");
        if (radioAudio == RadioAudio::Uploaded) {
            content.lines.emplace_back("Any radio audio is uploaded only if you");
            content.lines.emplace_back("record or save the session.");
        }
        return content;
    }

    POINT PlaceRecordingQuestion(const RECT& radarArea) {
        return {radarArea.left + (radarArea.right - radarArea.left - WindowWidth)/2, radarArea.top + QuestionTop};
    }

    std::optional<RecordingWindowContent> BuildRecordingWindow(const recordings::RecordingState state, const RadioAudio radioAudio) {
        const auto withAudio = [radioAudio](RecordingWindowContent content) {
            if (radioAudio == RadioAudio::Uploaded) content.lines.emplace_back(AudioUploaded);
            return content;
        };
        switch (state) {
            case recordings::RecordingState::Recording:
                return RecordingWindowContent{
                    {"This session is being recorded.",
                     "If you stop, what was recorded is kept.",
                     "Nothing more is recorded until you start",
                     "again. You are asked again after a restart",
                     "or over 10 minutes offline."},
                    {{InfoScreenObjectIds::RecordingStop, "Stop recording"},
                     {InfoScreenObjectIds::RecordingClose, "Close"}}};
            case recordings::RecordingState::Kept:
                if (radioAudio != RadioAudio::Off) {
                    return withAudio({
                        {"This session is not being recorded.",
                         "For 30 days, radar and any radio audio",
                         "stay on this PC, and strips on the server.",
                         "Starting records it from its start, with",
                         "sessions before it if the breaks were",
                         "under 10 min."},
                        {{InfoScreenObjectIds::RecordingStart, "Start recording"},
                         {InfoScreenObjectIds::RecordingClose, "Close"}}, {}});
                }
                return withAudio({
                    {"This session is not being recorded.",
                     "For 30 days, its radar stays on this PC",
                     "and its strips on the server. Starting",
                     "records it from its start, with sessions",
                     "before it if the breaks were under 10 min."},
                    {{InfoScreenObjectIds::RecordingStart, "Start recording"},
                     {InfoScreenObjectIds::RecordingClose, "Close"}}, {}});
            case recordings::RecordingState::Off:
                return withAudio({
                    {"This session is not being recorded.",
                     "Radar and strips are recorded from the",
                     "moment you start."},
                    {{InfoScreenObjectIds::RecordingStart, "Start recording"},
                     {InfoScreenObjectIds::RecordingClose, "Close"}}, {}});
            case recordings::RecordingState::Unavailable:
            default:
                return std::nullopt;
        }
    }

    RecordingWindowLayout CalculateRecordingWindowLayout(const RecordingWindowContent& content, const POINT position) {
        RecordingWindowLayout layout;
        const int right = position.x + WindowWidth;
        layout.header = {position.x, position.y, right, position.y + HeaderHeight};
        int y = layout.header.bottom + Padding;
        for (std::size_t i = 0; i < content.lines.size(); ++i) {
            layout.lines.push_back({position.x + Padding, y, right - Padding, y + LineHeight});
            y += LineHeight;
        }
        y += Padding;
        int x = position.x + Padding;
        const int count = std::max(1, static_cast<int>(content.buttons.size()));
        const int buttonWidth = std::min(ButtonWidth, (WindowWidth - Padding*(count + 1))/count);
        for (std::size_t i = 0; i < content.buttons.size(); ++i) {
            layout.buttons.push_back({x, y, x + buttonWidth, y + ButtonHeight});
            x += buttonWidth + Padding;
        }
        layout.window = {position.x, position.y, right, y + ButtonHeight + Padding};
        return layout;
    }

    POINT PlaceRecordingWindow(const RecordingWindowContent& content, const RECT& menubar, const RECT& radarArea) {
        constexpr int gap = 2;
        const auto window = CalculateRecordingWindowLayout(content, {menubar.left, menubar.bottom + gap}).window;
        if (window.bottom <= radarArea.bottom) return {window.left, window.top};
        const int above = menubar.top - gap - (window.bottom - window.top);
        if (above >= radarArea.top) return {window.left, above};
        const int right = menubar.right + gap;
        return {right + WindowWidth <= radarArea.right ? right : menubar.left - gap - WindowWidth, menubar.top};
    }

    RECT CalculateRecordingIconRect(const RECT& menubar) {
        return {menubar.right - 89, menubar.top + 2, menubar.right - 78, menubar.top + 13};
    }

    void DrawRecordingIcon(EuroScopePlugIn::CRadarScreen* screen, Graphics& graphics, const Colors& colors,
                           const RECT& menubar, const recordings::RecordingState state) {
        if (state == recordings::RecordingState::Unavailable) return;
        const bool recording = state == recordings::RecordingState::Recording;
        const RECT icon = CalculateRecordingIconRect(menubar);
        graphics.DrawEllipse(colors.buttonPen.get(), icon);
        if (recording) {
            graphics.FillEllipse(colors.redBrush.get(), {icon.left + 3, icon.top + 3, icon.right - 2, icon.bottom - 2});
            graphics.DrawString("REC", {icon.right + 3, menubar.top, icon.right + 28, menubar.bottom}, colors.whiteBrush.get(), Gdiplus::StringAlignmentNear, true);
        } else {
            graphics.DrawLine(colors.buttonPen.get(), icon.left, icon.bottom, icon.right, icon.top);
        }
        if (screen) screen->AddScreenObject(InfoScreenObjectIds::RecordingIcon, "", {icon.left, icon.top, recording ? icon.right + 28 : icon.right, icon.bottom}, false,
            recording ? "This session is being recorded. Click for options." : "This session is not being recorded. Click for options.");
    }

    void DrawRecordingWindow(EuroScopePlugIn::CRadarScreen* screen, Graphics& graphics, const Colors& colors,
                             const RecordingWindowContent& content, const POINT position) {
        const auto layout = CalculateRecordingWindowLayout(content, position);
        graphics.FillRect(colors.backgroundBrush.get(), layout.window);
        graphics.FillRect(colors.headerBrush.get(), layout.header);
        graphics.DrawString("Session recording", layout.header, colors.whiteBrush.get(), Gdiplus::StringAlignmentNear);
        graphics.DrawRect(colors.separatorPen.get(), layout.window);
        // The whole window, so that clicks beside a button do not reach the radar.
        if (screen) screen->AddScreenObject(InfoScreenObjectIds::RecordingWindow, "", layout.window, true, nullptr);
        for (std::size_t i = 0; i < content.lines.size(); ++i) {
            graphics.DrawString(graphics.FitStringToWidth(content.lines[i], layout.lines[i], true), layout.lines[i], colors.whiteBrush.get(), Gdiplus::StringAlignmentNear, true);
        }
        for (std::size_t i = 0; i < content.buttons.size(); ++i) {
            graphics.FillRect(colors.headerBrush.get(), layout.buttons[i]);
            graphics.DrawRect(colors.separatorPen.get(), layout.buttons[i]);
            graphics.DrawString(content.buttons[i].label, layout.buttons[i], colors.whiteBrush.get(), Gdiplus::StringAlignmentCenter, true);
            if (screen) screen->AddScreenObject(content.buttons[i].objectId, content.question.c_str(), layout.buttons[i], false, nullptr);
        }
    }
}
