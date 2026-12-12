package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"dropocore/supportprobe"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"time"

	"golang.org/x/sys/windows"
)

type logSnapshotFile struct {
	file *os.File
	size int64
}

func (a *App) snapshotLogFiles() (files []logSnapshotFile, err error) {
	a.logFileMu.Lock()
	defer a.logFileMu.Unlock()
	dir := filepath.Dir(a.logPath)
	segments, err := logSegments(dir)
	if err != nil {
		return nil, err
	}
	for _, segment := range segments {
		path := filepath.Join(dir, segment.Name())
		name, e := windows.UTF16PtrFromString(path)
		if e != nil {
			return files, e
		}
		h, e := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
		if e != nil {
			return files, e
		}
		size := segment.Size()
		if a.logFile != nil && path == a.logPath {
			size = a.logBytes
		}
		files = append(files, logSnapshotFile{os.NewFile(uintptr(h), path), size})
	}
	return files, nil
}

func (a *App) visitLogSegments(visit func(io.Reader) error) error {
	files, err := a.snapshotLogFiles()
	defer func() {
		for _, part := range files {
			part.file.Close()
		}
	}()
	if err != nil {
		return err
	}
	for _, part := range files {
		if err := visit(io.LimitReader(part.file, part.size)); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) exportSupportFile(pattern string, write func(io.Writer) error) (string, error) {
	if runtime.GOOS != "windows" || a.logPath == "" {
		return "", errors.New("Экспорт доступен в Windows")
	}
	dir, err := windows.KnownFolderPath(windows.FOLDERID_Downloads, windows.KF_FLAG_DEFAULT)
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", err
	}
	err = write(f)
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	cmd := exec.Command("explorer.exe", "/select,"+filepath.Clean(f.Name()))
	if cmd.Start() == nil {
		go cmd.Wait()
	}
	return f.Name(), nil
}

func (a *App) ExportLogFile() map[string]any {
	path, err := a.exportSupportFile("Dropo-actions-*.txt", func(w io.Writer) error {
		return a.visitLogSegments(func(r io.Reader) error { _, err := io.Copy(w, r); return err })
	})
	if err != nil {
		return recoveryFailure(err)
	}
	return map[string]any{"success": true, "path": path}
}

// A mixed inbound follows the user's split-routing policy. Only the dedicated
// authenticated link with a leading VPN-only rule can measure the VPN path.
func supportVPNProxy(config map[string]any) string {
	route, _ := config["route"].(map[string]any)
	rules, _ := route["rules"].([]any)
	outbounds, _ := config["outbounds"].([]any)
	if len(rules) == 0 || !protectedLinkUsesVPN(outbounds, "auto-select", map[string]bool{}) {
		return ""
	}
	head, _ := rules[0].(map[string]any)
	if head["outbound"] != "auto-select" || !slices.Equal(interfaceStringSlice(head["inbound"]), []string{windowsProtectedLinkInbound}) {
		return ""
	}
	inbounds, _ := config["inbounds"].([]any)
	for _, raw := range inbounds {
		in, _ := raw.(map[string]any)
		users, _ := in["users"].([]any)
		if in["type"] != "socks" || in["tag"] != windowsProtectedLinkInbound || in["listen"] != "127.0.0.1" || len(users) != 1 {
			continue
		}
		user, _ := users[0].(map[string]any)
		pass, _ := user["password"].(string)
		port := mixedInboundPort(in["listen_port"])
		if user["username"] == windowsProtectedLinkInbound && pass != "" && port > 0 && port <= 65535 {
			u := url.URL{Scheme: "socks5", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), User: url.UserPassword(windowsProtectedLinkInbound, pass)}
			return u.String()
		}
	}
	return ""
}

func (a *App) supportVPNClient() *http.Client {
	command := a.quickCheckVPNCommand()
	if command == nil || len(command.Args) != 4 || command.Args[1] != "run" || command.Args[2] != "-c" {
		return nil
	}
	config, err := readJSONConfig(command.Args[3])
	if err != nil {
		return nil
	}
	client := a.sessionProbeClient(supportVPNProxy(config), command)
	if client != nil {
		client.Transport.(*http.Transport).DisableKeepAlives = true
	}
	return client
}

func (a *App) PrepareWindowsSupport() map[string]any {
	if runtime.GOOS != "windows" || !a.supportBusy.CompareAndSwap(false, true) {
		return recoveryFailure(errors.New("Диагностика недоступна или уже выполняется"))
	}
	defer a.supportBusy.Store(false)
	started := time.Now().UTC()
	connected := a.isVPNRunning()
	quick := a.RunClientQuickCheckReadOnly()
	var checks []supportprobe.Check
	rows, _ := quick["services"].([]clientQuickCheckResult)
	for _, r := range rows {
		if r.Name == "" {
			continue
		}
		status, delay := r.NormalStatus, r.NormalTimeMS
		if r.ProxyChecked {
			status, delay = r.ProxyStatus, r.ProxyTimeMS
		}
		checks = append(checks, supportprobe.Check{
			Service: r.Name, Route: r.ExpectedRoute, Result: r.StatusText,
			DurationMS: delay, HTTP: status, Verified: r.RouteVerified,
		})
	}
	for _, host := range []string{"www.python.org", "web.telegram.org", "redirector.googlevideo.com"} {
		checks = append(checks, supportprobe.SystemChecks(host)...)
	}
	checks = append(checks, supportprobe.DirectDNSChecks(recoveryPhysicalDial)...)
	system := &http.Client{}
	down, downStatus := supportprobe.TransferSample(context.Background(), system, false)
	up, upStatus := supportprobe.TransferSample(context.Background(), system, true)
	vpn := a.supportVPNClient()
	if vpn != nil {
		vpn.Timeout = 12 * time.Second
		defer vpn.CloseIdleConnections()
	}
	checks = append(checks, supportprobe.PageCheck(context.Background(), system, "system-https"), supportprobe.PageCheck(context.Background(), vpn, "vpn-https"))
	vpnDown, vpnDownStatus := supportprobe.TransferSample(context.Background(), vpn, false)
	vpnUp, vpnUpStatus := supportprobe.TransferSample(context.Background(), vpn, true)
	type logEvent struct {
		Time    string
		Service string
		Signal  string
	}
	var recent [100]logEvent
	count := 0
	events := map[string]int{"dnsTimeout": 0, "connectionReset": 0, "sourceSwitch": 0}
	err := a.visitLogSegments(func(r io.Reader) error {
		scan := bufio.NewScanner(r)
		scan.Buffer(make([]byte, 65536), int(logSegment)+1)
		for scan.Scan() {
			line := scan.Bytes()
			signal := ""
			if bytes.Contains(line, []byte("dns: exchange failed")) && bytes.Contains(line, []byte("deadline exceeded")) {
				events["dnsTimeout"]++
				signal = "dnsTimeout"
			}
			if bytes.Contains(line, []byte("connection reset")) || bytes.Contains(line, []byte("forcibly closed")) {
				events["connectionReset"]++
				signal = "connectionReset"
			}
			if bytes.Contains(line, []byte("[VPNSources] Переключено")) {
				events["sourceSwitch"]++
				signal = "sourceSwitch"
			}
			if bytes.Contains(line, []byte("[Recovery] ")) {
				switch {
				case bytes.Contains(line, []byte("сравниваем Direct и VPN")):
					signal = "recoveryStarted"
				case bytes.Contains(line, []byte("прямой TLS доступен")):
					signal = "recoveryDirect"
				case bytes.Contains(line, []byte("сравнение подтвердило доступ через VPN")):
					signal = "recoveryVPN"
				case bytes.Contains(line, []byte("домен включён в набор VPN-маршрутов")):
					signal = "recoveryRuleWritten"
				case bytes.Contains(line, []byte("ошибка записи набора маршрутов")):
					signal = "recoveryRuleWriteError"
				case bytes.Contains(line, []byte("неопределённый результат")):
					signal = "recoveryInconclusive"
				}
			}
			if signal != "" {
				service := "other"
				for _, site := range []string{"googlevideo.com", "telegram.org", "python.org", "chatgpt.com"} {
					if bytes.Contains(line, []byte(site)) {
						service = site
						break
					}
				}
				stamp := ""
				// Export only a parsed clock value from the standard log prefix.
				if end := bytes.IndexByte(line, ']'); end > 1 && end < 42 {
					for _, layout := range []string{"2006-01-02 15:04:05.000 -0700", "15:04:05"} {
						if at, e := time.Parse(layout, string(line[1:end])); e == nil {
							stamp = at.Format("15:04:05")
							if at.Year() > 0 {
								stamp = at.Format(time.RFC3339)
							}
							break
						}
					}
				}
				recent[count%len(recent)] = logEvent{stamp, service, signal}
				count++
			}
		}
		return scan.Err()
	})
	if err != nil {
		return recoveryFailure(err)
	}
	session := map[string]any{"version": Version, "os": "Windows", "build": windows.RtlGetVersion().BuildNumber, "arch": runtime.GOARCH, "cores": runtime.NumCPU(), "checkedAt": started.Format(time.RFC3339), "connected": connected, "catalogPlanned": quick["total"], "catalogCompleted": quick["completed"], "downloadMbps": down, "uploadMbps": up, "vpnDownloadMbps": vpnDown, "vpnUploadMbps": vpnUp, "vpnDownloadStatus": vpnDownStatus, "vpnUploadStatus": vpnUpStatus, "downloadStatus": downStatus, "uploadStatus": upStatus}
	timeline := make([]logEvent, 0, min(count, len(recent)))
	for n := max(0, count-len(recent)); n < count; n++ {
		timeline = append(timeline, recent[n%len(recent)])
	}
	var buffer bytes.Buffer
	z := zip.NewWriter(&buffer)
	for _, entry := range []struct {
		name  string
		value any
	}{{"device-speed.json", session}, {"checks.json", checks}, {"log-signals.json", events}, {"recent-events.json", timeline}} {
		f, err := z.Create(entry.name)
		if err != nil {
			return recoveryFailure(err)
		}
		if err = json.NewEncoder(f).Encode(entry.value); err != nil {
			return recoveryFailure(err)
		}
	}
	if err = z.Close(); err != nil {
		return recoveryFailure(err)
	}
	path, err := a.exportSupportFile("Dropo-report-*.zip", func(w io.Writer) error { _, err := w.Write(buffer.Bytes()); return err })
	if err != nil {
		return recoveryFailure(err)
	}
	return map[string]any{"success": true, "path": path, "archive": base64.StdEncoding.EncodeToString(buffer.Bytes()), "summary": fmt.Sprintf("%d проверок · загрузка %.2f Мбит/с (%s) · отдача %.2f Мбит/с (%s) · тайм-аутов DNS в журнале: %d", len(checks), down, downStatus, up, upStatus, events["dnsTimeout"])}
}
