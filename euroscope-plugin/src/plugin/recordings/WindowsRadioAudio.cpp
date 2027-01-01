#include "CaptureClock.h"
#include "RadioAudioPlatform.h"
#include "Logger.hpp"
#include <windows.h>
#include <audioclient.h>
#include <audiopolicy.h>
#include <mmdeviceapi.h>
#include <tlhelp32.h>
#include <wrl/client.h>
#include <algorithm>
#include <array>
#include <atomic>
#include <format>
#include <stdexcept>
#include <thread>
#include <utility>

namespace FlightStrips::recordings {
    namespace {
        using Microsoft::WRL::ComPtr;

        constexpr DWORD kLoopback = 0x00020000, kEventCallback = 0x00040000;
        // Let Windows convert to our format, and do it well.
        constexpr DWORD kConvert = 0x80000000, kConvertQuality = 0x08000000;
        constexpr REFERENCE_TIME kBuffer = 2'000'000; // 200 ms
        constexpr DWORD kActivationTimeoutMs = 5000;

        // Process loopback is newer than the Windows version the plugin targets,
        // so its types are declared here and its entry point is looked up at run
        // time. The plugin then still loads on older Windows versions.
        constexpr wchar_t kProcessLoopbackDevice[] = L"VAD\\Process_Loopback";
        constexpr GUID kAgileObject{0x94ea2b94, 0xe9cc, 0x49e0, {0xc0, 0xff, 0xee, 0x64, 0xca, 0x8f, 0x5b, 0x90}};
        constexpr GUID kCompletionHandler{0x41d949ab, 0x9862, 0x444a, {0x80, 0xf6, 0xc2, 0x61, 0x33, 0x4d, 0xa5, 0xeb}};
        struct LoopbackParameters {
            int activationType = 1; // process loopback
            DWORD processId = 0;
            int mode = 0;           // include the process and its children
        };
        struct ActivationOperation : IUnknown {
            virtual HRESULT STDMETHODCALLTYPE GetActivateResult(HRESULT* result, IUnknown** activated) = 0;
        };
        struct ActivationHandler : IUnknown {
            virtual HRESULT STDMETHODCALLTYPE ActivateCompleted(ActivationOperation* operation) = 0;
        };
        using ActivateAsync = HRESULT(STDAPICALLTYPE*)(LPCWSTR, REFIID, PROPVARIANT*, ActivationHandler*, ActivationOperation**);

        class Handle {
        public:
            explicit Handle(const HANDLE handle) : handle_(handle) {}
            ~Handle() { if (*this) CloseHandle(handle_); }
            Handle(const Handle&) = delete;
            Handle& operator=(const Handle&) = delete;
            operator HANDLE() const { return handle_; }
            explicit operator bool() const { return handle_ != nullptr && handle_ != INVALID_HANDLE_VALUE; }
        private:
            HANDLE handle_;
        };
        struct ComScope {
            HRESULT result = CoInitializeEx(nullptr, COINIT_MULTITHREADED);
            ~ComScope() { if (SUCCEEDED(result)) CoUninitialize(); }
        };

        // Reference counted: Windows may still call it after we stopped waiting.
        // Not final, because ComPtr derives from it in debug builds.
        class Activation : public ActivationHandler {
        public:
            explicit Activation(const DWORD processId) : parameters_{.processId = processId} {
                variant_.vt = VT_BLOB;
                variant_.blob.cbSize = sizeof(parameters_);
                variant_.blob.pBlobData = reinterpret_cast<BYTE*>(&parameters_);
            }
            HRESULT Run(const HANDLE stop, ComPtr<IAudioClient>& client) {
                const auto library = GetModuleHandleW(L"Mmdevapi.dll");
                const auto activate = library ? reinterpret_cast<ActivateAsync>(
                    reinterpret_cast<void*>(GetProcAddress(library, "ActivateAudioInterfaceAsync"))) : nullptr;
                if (!activate || !done_) return E_NOTIMPL;
                ComPtr<ActivationOperation> operation;
                auto hr = activate(kProcessLoopbackDevice, __uuidof(IAudioClient), &variant_, this, operation.GetAddressOf());
                if (FAILED(hr)) return hr;
                const std::array<HANDLE, 2> events{done_, stop};
                if (WaitForMultipleObjects(2, events.data(), FALSE, kActivationTimeoutMs) != WAIT_OBJECT_0) {
                    KeepPluginLoaded();
                    return E_ABORT;
                }
                HRESULT activated = E_FAIL;
                ComPtr<IUnknown> result;
                hr = operation->GetActivateResult(&activated, result.GetAddressOf());
                operation.Reset();
                // Windows is still returning from ActivateCompleted, and then
                // releases this object. The plugin must not be unloaded before that.
                for (int i = 0; i < 25 && references_ > 1; ++i) Sleep(10);
                if (references_ > 1) KeepPluginLoaded();
                // The count drops a few instructions before Release returns, and
                // nothing in this module can see that. Give it ample time.
                else Sleep(50);
                if (FAILED(hr)) return hr;
                if (FAILED(activated)) return activated;
                return result.As(&client);
            }
            HRESULT STDMETHODCALLTYPE ActivateCompleted(ActivationOperation*) override { SetEvent(done_); return S_OK; }
            HRESULT STDMETHODCALLTYPE QueryInterface(REFIID id, void** result) override {
                if (!result) return E_POINTER;
                *result = nullptr;
                if (!IsEqualGUID(id, __uuidof(IUnknown)) && !IsEqualGUID(id, kAgileObject) && !IsEqualGUID(id, kCompletionHandler))
                    return E_NOINTERFACE;
                *result = static_cast<ActivationHandler*>(this);
                AddRef();
                return S_OK;
            }
            ULONG STDMETHODCALLTYPE AddRef() override { return ++references_; }
            ULONG STDMETHODCALLTYPE Release() override {
                const auto left = --references_;
                if (left == 0) delete this;
                return left;
            }
        protected:
            virtual ~Activation() = default;
        private:
            // Windows will still call this object, so its code must stay loaded.
            // The reference is never freed, and one is enough.
            static void KeepPluginLoaded() {
                static std::atomic_flag kept;
                HMODULE self = nullptr;
                if (!kept.test_and_set())
                    GetModuleHandleExW(GET_MODULE_HANDLE_EX_FLAG_FROM_ADDRESS, reinterpret_cast<LPCWSTR>(&CreateWindowsRadioAudio), &self);
            }
            std::atomic<ULONG> references_ = 1;
            Handle done_{CreateEventW(nullptr, TRUE, FALSE, nullptr)};
            LoopbackParameters parameters_;
            PROPVARIANT variant_{};
        };

        HRESULT CreateEnumerator(ComPtr<IMMDeviceEnumerator>& devices) {
            return CoCreateInstance(__uuidof(MMDeviceEnumerator), nullptr, CLSCTX_ALL, __uuidof(IMMDeviceEnumerator),
                                    reinterpret_cast<void**>(devices.GetAddressOf()));
        }

        class Capture final : public AudioCapture {
        public:
            using Open = std::function<HRESULT(HANDLE stop, ComPtr<IAudioClient>& client)>;
            Capture(const char* name, const DWORD flags, Open open, AudioSink sink)
                : name_(name), flags_(flags), open_(std::move(open)), sink_(std::move(sink)) {
                if (!stop_ || !ready_) throw std::runtime_error("could not create audio events");
                thread_ = std::thread([this] { Run(); });
            }
            ~Capture() override {
                SetEvent(stop_);
                thread_.join();
            }
            [[nodiscard]] bool Failed() const override { return failed_; }
        private:
            void Run() {
                HRESULT hr = E_FAIL;
                try {
                    const ComScope com;
                    hr = Record();
                } catch (const std::exception& error) {
                    Logger::Error("Radio audio: {} capture failed: {}", name_, error.what());
                } catch (...) {}
                if (FAILED(hr)) {
                    Logger::Warning("Radio audio: {} capture stopped (0x{:08X})", name_, static_cast<unsigned long>(hr));
                    failed_ = true;
                }
            }
            // Returns S_OK only when asked to stop.
            HRESULT Record() {
                ComPtr<IAudioClient> client;
                auto hr = open_(stop_, client);
                if (WaitForSingleObject(stop_, 0) == WAIT_OBJECT_0) return S_OK;
                if (FAILED(hr)) return hr;
                WAVEFORMATEX format{};
                format.wFormatTag = WAVE_FORMAT_PCM;
                format.nChannels = 1;
                format.nSamplesPerSec = kAudioRate;
                format.wBitsPerSample = 16;
                format.nBlockAlign = 2;
                format.nAvgBytesPerSec = kAudioRate*2;
                if (FAILED(hr = client->Initialize(AUDCLNT_SHAREMODE_SHARED, flags_ | kEventCallback | kConvert, kBuffer, 0, &format, nullptr))) return hr;
                if (FAILED(hr = client->SetEventHandle(ready_))) return hr;
                ComPtr<IAudioCaptureClient> packets;
                if (FAILED(hr = client->GetService(__uuidof(IAudioCaptureClient), reinterpret_cast<void**>(packets.GetAddressOf())))) return hr;
                if (FAILED(hr = client->Start())) return hr;
                const std::array<HANDLE, 2> events{stop_, ready_};
                while (WaitForMultipleObjects(2, events.data(), FALSE, 200) != WAIT_OBJECT_0)
                    if (FAILED(hr = Drain(*packets.Get()))) break;
                client->Stop();
                return hr;
            }
            // Reads everything that is waiting before handing any of it on, because
            // its age is only known once nothing more is waiting.
            HRESULT Drain(IAudioCaptureClient& packets) {
                packets_.clear();
                samples_.clear();
                std::vector<CaptureTime> times;
                for (;;) {
                    const auto now = AudioClock();
                    UINT32 waiting = 0;
                    if (const auto hr = packets.GetNextPacketSize(&waiting); FAILED(hr)) return hr;
                    if (waiting == 0) {
                        times = TimesOf(packets_, now);
                        break;
                    }
                    BYTE* data = nullptr;
                    UINT32 frames = 0;
                    DWORD flags = 0;
                    UINT64 counter = 0;
                    if (const auto hr = packets.GetBuffer(&data, &frames, &flags, nullptr, &counter); FAILED(hr)) return hr;
                    const auto offset = samples_.size();
                    samples_.resize(offset + frames);
                    if (!(flags & AUDCLNT_BUFFERFLAGS_SILENT) && data)
                        std::copy_n(reinterpret_cast<const std::int16_t*>(data), frames, samples_.begin() + static_cast<std::ptrdiff_t>(offset));
                    if (const auto hr = packets.ReleaseBuffer(frames); FAILED(hr)) return hr;
                    // The performance counter, in units of 100 ns.
                    if (frames > 0) packets_.push_back({static_cast<Micros>(counter/10), frames, !(flags & AUDCLNT_BUFFERFLAGS_TIMESTAMP_ERROR)});
                }
                std::span<const std::int16_t> rest(samples_);
                for (std::size_t i = 0; i < packets_.size(); ++i) {
                    const auto frames = static_cast<std::size_t>(packets_[i].frames);
                    if (times[i].latest - times[i].earliest > 10'000 && !std::exchange(uncertain_, true))
                        Logger::Warning("Radio audio: {} capture has uncertain times ({} us)", name_, times[i].latest - times[i].earliest);
                    sink_(times[i], rest.first(frames));
                    rest = rest.subspan(frames);
                }
                return S_OK;
            }
            const char* name_;
            DWORD flags_;
            Open open_;
            AudioSink sink_;
            bool uncertain_ = false;
            std::vector<CapturedPacket> packets_;
            std::vector<std::int16_t> samples_;
            std::atomic_bool failed_ = false;
            Handle stop_{CreateEventW(nullptr, TRUE, FALSE, nullptr)}, ready_{CreateEventW(nullptr, FALSE, FALSE, nullptr)};
            std::thread thread_;
        };

        bool UsesDevice(IMMDevice& device, const DWORD processId) {
            ComPtr<IAudioSessionManager2> manager;
            ComPtr<IAudioSessionEnumerator> sessions;
            int count = 0;
            if (FAILED(device.Activate(__uuidof(IAudioSessionManager2), CLSCTX_ALL, nullptr, reinterpret_cast<void**>(manager.GetAddressOf()))) ||
                FAILED(manager->GetSessionEnumerator(sessions.GetAddressOf())) || FAILED(sessions->GetCount(&count))) return false;
            for (int i = 0; i < count; ++i) {
                ComPtr<IAudioSessionControl> session;
                ComPtr<IAudioSessionControl2> details;
                DWORD owner = 0;
                AudioSessionState state{};
                if (SUCCEEDED(sessions->GetSession(i, session.GetAddressOf())) &&
                    SUCCEEDED(session->QueryInterface(__uuidof(IAudioSessionControl2), reinterpret_cast<void**>(details.GetAddressOf()))) &&
                    SUCCEEDED(details->GetProcessId(&owner)) && owner == processId &&
                    SUCCEEDED(details->GetState(&state)) && state == AudioSessionStateActive) return true;
            }
            return false;
        }

        class WindowsRadioAudio final : public RadioAudioPlatform {
        public:
            WindowsRadioAudio() {
                // GetVersionEx reports an older version to programs such as EuroScope.
                using Version = LONG(WINAPI*)(OSVERSIONINFOW*);
                const auto library = GetModuleHandleW(L"ntdll.dll");
                const auto version = library ? reinterpret_cast<Version>(reinterpret_cast<void*>(GetProcAddress(library, "RtlGetVersion"))) : nullptr;
                OSVERSIONINFOW info{};
                info.dwOSVersionInfoSize = sizeof(info);
                constexpr DWORD windows11 = 22000;
                supported_ = version && version(&info) == 0 && info.dwMajorVersion >= 10 && info.dwBuildNumber >= windows11;
            }
            [[nodiscard]] bool Supported() const override { return supported_; }

            std::optional<TrackAudioProcess> FindTrackAudio() override {
                const Handle snapshot{CreateToolhelp32Snapshot(TH32CS_SNAPPROCESS, 0)};
                if (!snapshot) return {};
                std::vector<PROCESSENTRY32W> found;
                PROCESSENTRY32W entry{};
                entry.dwSize = sizeof(entry);
                for (auto more = Process32FirstW(snapshot, &entry); more; more = Process32NextW(snapshot, &entry))
                    if (_wcsicmp(entry.szExeFile, L"trackaudio.exe") == 0) found.push_back(entry);
                // TrackAudio runs as several processes. The one that started the
                // others owns the audio, and capturing it includes them all.
                for (const auto& process : found) {
                    const bool child = std::any_of(found.begin(), found.end(), [&](const auto& other) { return other.th32ProcessID == process.th32ParentProcessID; });
                    if (child) continue;
                    TrackAudioProcess result{process.th32ProcessID};
                    if (const Handle opened{OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, FALSE, process.th32ProcessID)}) {
                        FILETIME created{}, exited{}, kernel{}, user{};
                        if (GetProcessTimes(opened, &created, &exited, &kernel, &user))
                            result.createdAt = static_cast<unsigned long long>(created.dwHighDateTime) << 32 | created.dwLowDateTime;
                    }
                    return result;
                }
                return {};
            }

            std::wstring FindMicrophone(const TrackAudioProcess& process) override {
                const ComScope com;
                ComPtr<IMMDeviceEnumerator> enumerator;
                ComPtr<IMMDeviceCollection> devices;
                UINT count = 0;
                if (FAILED(CreateEnumerator(enumerator)) ||
                    FAILED(enumerator->EnumAudioEndpoints(eCapture, DEVICE_STATE_ACTIVE, devices.GetAddressOf())) ||
                    FAILED(devices->GetCount(&count))) return {};
                for (UINT i = 0; i < count; ++i) {
                    ComPtr<IMMDevice> device;
                    LPWSTR id = nullptr;
                    if (FAILED(devices->Item(i, device.GetAddressOf())) || !UsesDevice(*device.Get(), process.id) ||
                        FAILED(device->GetId(&id)) || !id) continue;
                    std::wstring result(id);
                    CoTaskMemFree(id);
                    return result;
                }
                return {};
            }

            std::unique_ptr<AudioCapture> CaptureOutput(const TrackAudioProcess& process, AudioSink sink) override {
                return std::make_unique<Capture>("TrackAudio", kLoopback, [id = process.id](const HANDLE stop, ComPtr<IAudioClient>& client) {
                    // Loads Mmdevapi.dll, which is not loaded until audio is used.
                    ComPtr<IMMDeviceEnumerator> loaded;
                    if (const auto hr = CreateEnumerator(loaded); FAILED(hr)) return hr;
                    ComPtr<Activation> activation;
                    activation.Attach(new Activation(id));
                    return activation->Run(stop, client);
                }, std::move(sink));
            }
            std::unique_ptr<AudioCapture> CaptureMicrophone(const std::wstring& microphone, AudioSink sink) override {
                return std::make_unique<Capture>("microphone", kConvertQuality, [microphone](HANDLE, ComPtr<IAudioClient>& client) {
                    ComPtr<IMMDeviceEnumerator> enumerator;
                    ComPtr<IMMDevice> device;
                    auto hr = CreateEnumerator(enumerator);
                    if (SUCCEEDED(hr)) hr = enumerator->GetDevice(microphone.c_str(), device.GetAddressOf());
                    if (SUCCEEDED(hr)) hr = device->Activate(__uuidof(IAudioClient), CLSCTX_ALL, nullptr, reinterpret_cast<void**>(client.GetAddressOf()));
                    return hr;
                }, std::move(sink));
            }
        private:
            bool supported_ = false;
        };
    }

    std::shared_ptr<RadioAudioPlatform> CreateWindowsRadioAudio() { return std::make_shared<WindowsRadioAudio>(); }
}
