#include <flutter/dart_project.h>
#include <flutter/flutter_view_controller.h>
#include <windows.h>

#include <cstdint>
#include <memory>
#include <string>

#include "flutter_window.h"
#include "utils.h"

namespace {
using Handle = std::unique_ptr<void, decltype(&CloseHandle)>;

std::wstring UiInstanceName() {
  wchar_t path[32768];
  const DWORD length = GetModuleFileNameW(nullptr, path, _countof(path));
  if (!length || length >= _countof(path)) return {};
  // The installed and portable copies have independent windows. Resolve 8.3
  // aliases too, since Setup and a shortcut can spell the same path differently.
  wchar_t expanded[32768];
  const DWORD count = GetLongPathNameW(path, expanded, _countof(expanded));
  std::wstring identity = count && count < _countof(expanded)
                              ? std::wstring(expanded, count)
                              : std::wstring(path, length);
  CharUpperBuffW(identity.data(), static_cast<DWORD>(identity.size()));
  uint64_t hash = 14695981039346656037ULL;
  for (wchar_t c : identity) hash = (hash ^ c) * 1099511628211ULL;
  return L"Dropo.UI." + std::to_wstring(hash);
}

bool AcquireOrShowWindow(const std::wstring& name, Handle& primary) {
  if (name.empty()) return true;
  const std::wstring marker = L"Local\\" + name;
  const ULONGLONG deadline = GetTickCount64() + 15000;
  do {
    // A lifetime marker needs no signal or reset rights. A non-elevated
    // shortcut can also discover an instance started by elevated Setup.
    HANDLE event = CreateEventExW(nullptr, marker.c_str(), 0, SYNCHRONIZE);
    const DWORD status = GetLastError();
    primary.reset(event);
    if (event && status != ERROR_ALREADY_EXISTS) return true;
    if (!event && status != ERROR_ACCESS_DENIED) return true;
    primary.reset();
    HWND hwnd = nullptr;
    while ((hwnd = FindWindowExW(nullptr, hwnd, nullptr, L"dropo"))) {
      if (!GetPropW(hwnd, name.c_str())) continue;
      ShowWindowAsync(hwnd, IsIconic(hwnd) ? SW_RESTORE : SW_SHOW);
      SetForegroundWindow(hwnd);
      return false;
    }
    // The first UI may still be creating Flutter, or may exit before it
    // creates a window. Release the marker before retrying so we can take over.
    Sleep(50);
  } while (GetTickCount64() < deadline);
  return false;
}
}  // namespace

int APIENTRY wWinMain(_In_ HINSTANCE instance, _In_opt_ HINSTANCE prev,
                      _In_ wchar_t *command_line, _In_ int show_command) {
  const auto instance_name = UiInstanceName();
  Handle primary(nullptr, CloseHandle);
  if (!AcquireOrShowWindow(instance_name, primary)) return EXIT_SUCCESS;
  // Attach to console when present (e.g., 'flutter run') or create a
  // new console when running with a debugger.
  if (!::AttachConsole(ATTACH_PARENT_PROCESS) && ::IsDebuggerPresent()) {
    CreateAndAttachConsole();
  }

  // Initialize COM, so that it is available for use in the library and/or
  // plugins.
  ::CoInitializeEx(nullptr, COINIT_APARTMENTTHREADED);

  flutter::DartProject project(L"data");

  std::vector<std::string> command_line_arguments =
      GetCommandLineArguments();

  project.set_dart_entrypoint_arguments(std::move(command_line_arguments));

  FlutterWindow window(project);
  Win32Window::Point origin(10, 10);
  // Logical client size, excluding the native title bar and resize borders.
  // A saved user size takes precedence; the runner bounds it to the monitor.
  Win32Window::Size size(1200, 820);
  if (!window.Create(L"dropo", origin, size)) {
    return EXIT_FAILURE;
  }
  if (primary) SetPropW(window.GetHandle(), instance_name.c_str(), reinterpret_cast<HANDLE>(1));
  window.SetQuitOnClose(true);

  ::MSG msg;
  while (::GetMessage(&msg, nullptr, 0, 0)) {
    ::TranslateMessage(&msg);
    ::DispatchMessage(&msg);
  }

  ::CoUninitialize();
  return EXIT_SUCCESS;
}
