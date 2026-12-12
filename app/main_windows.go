//go:build windows

package main

import (
	"embed"
	"log"
	"os"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/energye/systray"
)

//go:embed assets/icons/icon_grey.ico
var iconGrey []byte

//go:embed assets/icons/icon_green.ico
var iconGreen []byte

//go:embed assets/icons/icon_red.ico
var iconRed []byte

// Keep embed imported on Windows together with the icon directives.
var _ embed.FS

var (
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	user32                   = syscall.NewLazyDLL("user32.dll")
	createMutex              = kernel32.NewProc("CreateMutexW")
	findWindow               = user32.NewProc("FindWindowW")
	showWindow               = user32.NewProc("ShowWindow")
	setForeground            = user32.NewProc("SetForegroundWindow")
	messageBox               = user32.NewProc("MessageBoxW")
	postMessage              = user32.NewProc("PostMessageW")
	getWindowThreadProcessID = user32.NewProc("GetWindowThreadProcessId")
	openProcess              = kernel32.NewProc("OpenProcess")
	terminateProcess         = kernel32.NewProc("TerminateProcess")
)

const (
	swHide           = 0
	swRestore        = 9
	wmClose          = 0x0010
	processTerminate = 0x0001
)

var systrayReady = make(chan struct{})
var systrayReadyClosed atomic.Bool
var trayQuitPromptOpen atomic.Bool

func acquireSingleInstance() (func(), bool) {
	mutexName, _ := syscall.UTF16PtrFromString("Global\\dropo_SingleInstance")
	handle, _, err := createMutex.Call(0, 1, uintptr(unsafe.Pointer(mutexName)))
	if err == syscall.Errno(183) || (handle != 0 && err == syscall.Errno(183)) {
		windowName, _ := syscall.UTF16PtrFromString(AppDisplayName)
		hwnd, _, _ := findWindow.Call(0, uintptr(unsafe.Pointer(windowName)))
		if hwnd != 0 {
			showWindow.Call(hwnd, swRestore)
			setForeground.Call(hwnd)
		}
		if handle != 0 {
			_ = syscall.CloseHandle(syscall.Handle(handle))
		}
		return nil, true
	}
	if handle == 0 {
		return nil, false
	}
	return func() {
		_ = syscall.CloseHandle(syscall.Handle(handle))
	}, false
}

func startPlatformTray() {
	go func() {
		systray.Run(onSystrayReady, onSystrayExit)
	}()

	select {
	case <-systrayReady:
	case <-time.After(1500 * time.Millisecond):
		log.Println("systray initialization timeout, continuing core startup")
	}
}

func ensurePlatformTray() {
	if isSystrayReady() {
		return
	}
	startPlatformTray()
}

func findAppWindow() uintptr {
	windowName, _ := syscall.UTF16PtrFromString(AppDisplayName)
	hwnd, _, _ := findWindow.Call(0, uintptr(unsafe.Pointer(windowName)))
	return hwnd
}

func showPlatformWindow() {
	hwnd := findAppWindow()
	if hwnd != 0 {
		showWindow.Call(hwnd, swRestore)
		setForeground.Call(hwnd)
	}
}

func hidePlatformWindow() {
	hwnd := findAppWindow()
	if hwnd != 0 {
		showWindow.Call(hwnd, swHide)
	}
}

func requestPlatformFrontendQuit() bool {
	hwnd := findAppWindow()
	if hwnd == 0 {
		return false
	}
	postMessage.Call(hwnd, wmClose, 0, 0)
	return true
}

func forcePlatformFrontendExit() bool {
	hwnd := findAppWindow()
	if hwnd == 0 {
		return false
	}
	var pid uint32
	getWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 || pid == uint32(os.Getpid()) {
		return false
	}
	handle, _, _ := openProcess.Call(processTerminate, 0, uintptr(pid))
	if handle == 0 {
		return false
	}
	defer syscall.CloseHandle(syscall.Handle(handle))
	terminated, _, _ := terminateProcess.Call(handle, 0)
	return terminated != 0
}

func onSystrayReady() {
	trayName := getTrayDisplayName()
	systray.SetIcon(iconGrey)
	systray.SetTitle(trayName)
	systray.SetTooltip(trayName + " - Отключено")

	systray.SetOnClick(func(menu systray.IMenu) {
		if appInstance != nil {
			appInstance.ShowWindow()
		}
	})
	systray.SetOnDClick(func(menu systray.IMenu) {
		if appInstance != nil {
			appInstance.ShowWindow()
		}
	})
	systray.SetOnRClick(func(menu systray.IMenu) {
		menu.ShowMenu()
	})

	mShow := systray.AddMenuItem("Открыть", "Показать окно")
	systray.AddSeparator()
	mLogs := systray.AddMenuItem("Логи", "Открыть файл логов")
	mAbout := systray.AddMenuItem("О программе", "Информация о программе")
	systray.AddSeparator()
	mQuit := systray.AddMenuItem("Выход", "Закрыть приложение")

	if appInstance != nil {
		appInstance.writeLog("Systray ready")
	}
	markSystrayReady()

	mShow.Click(func() {
		if appInstance != nil {
			appInstance.ShowWindow()
		}
	})
	mLogs.Click(func() {
		if appInstance != nil {
			appInstance.OpenLogs()
		}
	})
	mAbout.Click(func() {
		if appInstance != nil {
			appInstance.ShowAbout()
		}
	})
	mQuit.Click(func() {
		app := appInstance
		if app == nil || app.isShuttingDown() || app.frontendQuitRequested.Load() || !trayQuitPromptOpen.CompareAndSwap(false, true) {
			return
		}
		go func() {
			defer trayQuitPromptOpen.Store(false)
			app.waitForInit()
			if app.storage != nil && !app.storage.GetAppSettings().DisableProtectedRouting && !confirmProtectedTrayExit() {
				return
			}
			app.writeLog("Systray quit requested")
			app.RequestFrontendQuit("tray")
		}()
	})
}

func confirmProtectedTrayExit() bool {
	const (
		mbYesNo         = 0x00000004
		mbIconWarning   = 0x00000030
		mbDefaultNo     = 0x00000100
		mbTaskModal     = 0x00002000
		mbSetForeground = 0x00010000
		mbTopmost       = 0x00040000
		idYes           = 6
	)
	title, _ := syscall.UTF16PtrFromString("Закрыть Dropo?")
	message, _ := syscall.UTF16PtrFromString("После выхода локальная защита отключится. Запросы к ChatGPT, Claude и другим сервисам с обязательным VPN смогут пойти напрямую.\n\nВы уверены, что хотите закрыть Dropo?")
	choice, _, _ := messageBox.Call(0, uintptr(unsafe.Pointer(message)), uintptr(unsafe.Pointer(title)),
		mbYesNo|mbIconWarning|mbDefaultNo|mbTaskModal|mbSetForeground|mbTopmost)
	return choice == idYes
}

func onSystrayExit() {
	systrayReadyFlag.Store(false)
	if appInstance != nil && !appInstance.isShuttingDown() {
		appInstance.writeLog("Systray exited unexpectedly; showing main window")
		appInstance.ShowWindow()
	}
}

func markSystrayReady() {
	if systrayReadyFlag.CompareAndSwap(false, true) && systrayReadyClosed.CompareAndSwap(false, true) {
		close(systrayReady)
	}
}

func UpdateTrayIcon(status string) {
	var iconData []byte
	var tooltip string

	switch status {
	case "connected":
		iconData = iconGreen
		tooltip = getTrayDisplayName() + " - Подключено"
	case "error":
		iconData = iconRed
		tooltip = getTrayDisplayName() + " - Ошибка"
	default:
		iconData = iconGrey
		tooltip = getTrayDisplayName() + " - Отключено"
	}

	log.Printf("UpdateTrayIcon: status=%s, iconLen=%d", status, len(iconData))
	systray.SetIcon(iconData)
	systray.SetTooltip(tooltip)

}
