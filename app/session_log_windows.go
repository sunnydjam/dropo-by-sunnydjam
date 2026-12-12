package main

// Logging methods for dropo.
// This file contains all logging-related operations

import (
	"bufio"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// setupLogPath sets up the log file path
func (a *App) setupLogPath() {
	if a.logPath != "" {
		return
	}

	dir := filepath.Join(os.Getenv("LOCALAPPDATA"), AppDataDirName, "logs")
	_ = os.MkdirAll(dir, 0700)
	a.logPath = filepath.Join(dir, "dropo-"+time.Now().Format("20060102-150405.000000000")+".log")
}

// Previous releases also wrote copies directly under TEMP/dropo. Merge only
// their old timestamp format and keep the freshest copy for each session.
func (a *App) migrateTemporarySessionLogs() error {
	return mergeTemporaryLogs(filepath.Join(os.TempDir(), AppDataDirName), filepath.Dir(a.logPath))
}

func mergeTemporaryLogs(legacy, dest string) error {
	info, err := os.Lstat(legacy)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || strings.EqualFold(filepath.Clean(dest), filepath.Clean(legacy)) {
		return nil
	}
	entries, err := os.ReadDir(legacy)
	if err != nil {
		return err
	}
	target, err := os.Lstat(dest)
	if err != nil {
		return err
	}
	if !target.IsDir() || target.Mode()&os.ModeSymlink != 0 {
		return errors.New("log directory is not a regular directory")
	}
	var problems []error
	for _, entry := range entries {
		if len(entry.Name()) != len("dropo-20060102-150405.log") || !ownedLogName.MatchString(entry.Name()) || !entry.Type().IsRegular() {
			continue
		}
		if err := mergeTemporaryLog(legacy, dest, entry); err != nil {
			problems = append(problems, err)
		}
	}
	return errors.Join(problems...)
}

func mergeTemporaryLog(legacy, dest string, entry os.DirEntry) error {
	src, dst := filepath.Join(legacy, entry.Name()), filepath.Join(dest, entry.Name())
	old, err := entry.Info()
	if err != nil {
		return err
	}
	existing, err := os.Lstat(dst)
	if err == nil {
		if !existing.Mode().IsRegular() {
			return nil
		}
		if existing.ModTime().After(old.ModTime()) || existing.ModTime().Equal(old.ModTime()) && existing.Size() >= old.Size() {
			return os.Remove(src)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	from, err := windows.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(from, to, windows.MOVEFILE_COPY_ALLOWED|windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}

const logBudget int64 = 50 << 20
const logSegment int64 = 5 << 20

var ownedLogName = regexp.MustCompile(`^dropo-[0-9]{8}-[0-9]{6}([.][0-9]+){0,2}[.]log$`)

func logSegments(dir string) ([]os.FileInfo, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var result []os.FileInfo
	for _, e := range entries {
		if !ownedLogName.MatchString(e.Name()) || !e.Type().IsRegular() {
			continue
		}
		f, err := e.Info()
		if err != nil {
			return nil, err
		}
		result = append(result, f)
	}
	// The active segment sorts after its rotated siblings. Windows may defer
	// directory timestamps and sizes until the writer closes its handle.
	sort.Slice(result, func(i, j int) bool {
		sessionI, rotationI := logOrder(result[i].Name())
		sessionJ, rotationJ := logOrder(result[j].Name())
		if sessionI != sessionJ {
			return sessionI < sessionJ
		}
		return rotationI < rotationJ
	})
	return result, nil
}

func logOrder(name string) (string, string) {
	stem := strings.TrimSuffix(name, ".log")
	i := strings.LastIndexByte(stem, '.')
	if i >= 0 && len(stem)-i-1 > 9 {
		return stem[:i], stem[i+1:]
	}
	return stem, "~"
}

// Reserve space once per segment so the hot path never rescans the directory.
func (a *App) openSegmentLocked() error {
	dir := filepath.Dir(a.logPath)
	files, err := logSegments(dir)
	if err != nil {
		return err
	}
	var total int64
	for _, f := range files {
		total += f.Size()
	}
	for _, f := range files {
		if total <= logBudget-logSegment {
			break
		}
		keep := logBudget - logSegment - (total - f.Size())
		if keep > 0 && f.Size() > logSegment {
			// Older clients could leave one very large session. Preserve its newest lines.
			if err := retainLogTail(filepath.Join(dir, f.Name()), f.Size(), keep, f.ModTime()); err != nil {
				return err
			}
			break
		}
		if err := os.Remove(filepath.Join(dir, f.Name())); err != nil {
			return err
		}
		total -= f.Size()
	}
	f, err := os.OpenFile(a.logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	a.logFile = f
	a.logBytes = info.Size()
	return nil
}

func (a *App) openLogFile() error {
	a.logFileMu.Lock()
	defer a.logFileMu.Unlock()
	if a.logFile != nil {
		return nil
	}
	if err := a.openSegmentLocked(); err != nil {
		a.logRetryAt = time.Now().Add(time.Second)
		return err
	}
	a.appendLogLocked("=== Session " + time.Now().Format(time.RFC3339) + " / Dropo " + Version + " ===\n")
	return nil
}

func (a *App) appendLogLocked(line string) {
	if a.logFile == nil {
		if a.logRetryAt.IsZero() || time.Now().Before(a.logRetryAt) {
			return
		}
		a.logRetryAt = time.Now().Add(time.Second)
		if a.openSegmentLocked() != nil {
			return
		}
		a.logRetryAt = time.Time{}
	}
	if int64(len(line)) > logSegment {
		line = "[oversized log entry omitted]\n"
	}
	if a.logBytes+int64(len(line)) > logSegment {
		a.logRetryAt = time.Now().Add(time.Second)
		if err := a.logFile.Close(); err != nil {
			a.logFile = nil
			return
		}
		a.logFile = nil
		archived := strings.TrimSuffix(a.logPath, ".log") + fmt.Sprintf(".%d.log", time.Now().UnixNano())
		if os.Rename(a.logPath, archived) != nil {
			return
		}
		if a.openSegmentLocked() != nil {
			return
		}
		a.logRetryAt = time.Time{}
	}
	n, _ := a.logFile.WriteString(line)
	a.logBytes += int64(n)
}

func (a *App) closeLogFile() {
	a.logFileMu.Lock()
	defer a.logFileMu.Unlock()
	if a.logFile != nil {
		a.appendLogLocked("=== Session ended " + time.Now().Format(time.RFC3339) + " ===\n")
		if a.logFile != nil {
			a.logFile.Close()
			a.logFile = nil
		}
	}
	a.logRetryAt = time.Time{}
}

func (a *App) writeLog(message string) {
	line := time.Now().Format("[2006-01-02 15:04:05.000 -0700] ") + message
	a.logFileMu.Lock()
	a.appendLogLocked(line + "\n")
	a.logFileMu.Unlock()
	a.addLogBufferEntry(strings.TrimRight(line, "\r\n"))
}

func retainLogTail(path string, size, keep int64, stamp time.Time) error {
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()
	if _, err = src.Seek(size-keep, io.SeekStart); err != nil {
		return err
	}
	reader := bufio.NewReader(src)
	for {
		_, err = reader.ReadSlice('\n')
		if err != bufio.ErrBufferFull {
			break
		}
	}
	if err != nil && err != io.EOF {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".dropo-log-tail-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, reader)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = src.Close(); err != nil {
		return err
	}
	if err = os.Chtimes(tmp.Name(), stamp, stamp); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
