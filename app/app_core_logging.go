package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"
)

// AddToLogBuffer adds message to log buffer for UI
func (a *App) AddToLogBuffer(message string) {
	timestamp := time.Now().Format("15:04:05")
	a.addLogBufferEntry(fmt.Sprintf("[%s] %s", timestamp, message))
}

func (a *App) addLogBufferEntry(entry string) {
	if strings.TrimSpace(entry) == "" {
		return
	}
	if runtime.GOOS == "windows" && len(entry) > 4096 {
		end := 4096
		for !utf8.RuneStart(entry[end]) {
			end--
		}
		entry = entry[:end] + "…"
	}
	a.logBufferMu.Lock()
	defer a.logBufferMu.Unlock()

	// Limit buffer size
	if len(a.logBuffer) >= MaxLogBufferSize {
		a.logBuffer = a.logBuffer[100:] // Remove first 100 entries
	}

	a.logBuffer = append(a.logBuffer, entry)
}

// GetLogs returns logs from buffer (API for frontend)
func (a *App) GetLogs(lastN int) map[string]interface{} {
	a.logBufferMu.RLock()
	buffer := append([]string(nil), a.logBuffer...)
	a.logBufferMu.RUnlock()

	if len(buffer) == 0 && a.logPath != "" {
		if fileLogs, err := readLastLogLines(a.logPath, lastN); err == nil && len(fileLogs) > 0 {
			buffer = fileLogs
		}
	}

	if lastN <= 0 || lastN > len(buffer) {
		lastN = len(buffer)
	}
	// Return last N entries
	startIdx := len(buffer) - lastN
	if startIdx < 0 {
		startIdx = 0
	}

	logs := make([]string, lastN)
	copy(logs, buffer[startIdx:])

	return map[string]interface{}{
		"success": true,
		"logs":    logs,
		"total":   len(buffer),
	}
}

func readLastLogLines(path string, lastN int) ([]string, error) {
	if lastN <= 0 {
		lastN = MaxLogBufferSize
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	filtered := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.TrimSpace(line) != "" {
			filtered = append(filtered, line)
		}
	}
	if len(filtered) > lastN {
		filtered = filtered[len(filtered)-lastN:]
	}
	return filtered, nil
}

// ClearLogs clears log buffer
func (a *App) ClearLogs() map[string]interface{} {
	a.logBufferMu.Lock()
	defer a.logBufferMu.Unlock()

	a.logBuffer = make([]string, 0, MaxLogBufferSize)

	return map[string]interface{}{
		"success": true,
		"message": "Логи очищены",
	}
}

func defaultDesktopLogLevel() LogLevel {
	if runtime.GOOS == "windows" {
		return LogLevelDebug
	}
	return LogLevelInfo
}

// Windows records UI and network activity between VPN sessions.
func (a *App) finishVPNLog() {
	if runtime.GOOS != "windows" {
		a.closeLogFile()
	}
}
