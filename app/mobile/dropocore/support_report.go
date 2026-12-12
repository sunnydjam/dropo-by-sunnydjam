package dropocore

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"dropocore/supportprobe"
)

var preparingSupport atomic.Bool

func prepareAndroidSupport(version string, sdk int) string {
	if !preparingSupport.CompareAndSwap(false, true) {
		return androidSourceError("Диагностика уже выполняется.")
	}
	defer preparingSupport.Store(false)
	started := time.Now().UTC()
	mu.Lock()
	session := androidVPNCheck
	connected := current.Connected
	logs := append([]string(nil), current.Logs...)
	if session.generation != current.sourceSession || !connected || session.session == nil {
		session.client = nil
	}
	mu.Unlock()
	var quick struct {
		Services []struct {
			Tag, ExpectedRoute, StatusText string
			LatencyMS                      int64
			Status                         int
		}
		Total int
	}
	if err := json.Unmarshal([]byte(runAndroidClientQuickCheckMode(true)), &quick); err != nil {
		return androidSourceError("Не удалось прочитать результаты диагностики.")
	}
	names := map[string]string{}
	for _, s := range androidServiceCatalog() {
		names[s.Tag] = s.Name
	}
	var checks []supportprobe.Check
	for _, s := range quick.Services {
		if name := names[s.Tag]; name != "" {
			checks = append(checks, supportprobe.Check{Service: name, Route: s.ExpectedRoute, Result: s.StatusText, DurationMS: s.LatencyMS, HTTP: s.Status})
		}
	}
	completed := len(checks)
	for _, host := range []string{"www.python.org", "web.telegram.org", "redirector.googlevideo.com"} {
		checks = append(checks, supportprobe.SystemChecks(host)...)
	}
	checks = append(checks, supportprobe.DirectDNSChecks(nil)...)
	system := &http.Client{}
	checks = append(checks, supportprobe.PageCheck(context.Background(), system, "system-https"))
	down, ds := supportprobe.TransferSample(context.Background(), system, false)
	up, us := supportprobe.TransferSample(context.Background(), system, true)
	vpn := session.client
	vpnCtx := session.session
	if vpnCtx == nil {
		vpnCtx = context.Background()
	}
	checks = append(checks, supportprobe.PageCheck(vpnCtx, vpn, "vpn-https"))
	vd, vds := supportprobe.TransferSample(vpnCtx, vpn, false)
	vu, vus := supportprobe.TransferSample(vpnCtx, vpn, true)
	signals := map[string]int{"connectionReset": 0, "dnsTimeout": 0, "sourceSwitch": 0}
	for _, s := range logs {
		line := strings.ToLower(s)
		if strings.Contains(line, "dns") && (strings.Contains(line, "timeout") || strings.Contains(line, "deadline exceeded")) {
			signals["dnsTimeout"]++
		}
		if strings.Contains(line, "connection reset") {
			signals["connectionReset"]++
		}
		if strings.Contains(line, "failed over from") {
			signals["sourceSwitch"]++
		}
	}
	device := map[string]any{"version": version, "os": "Android", "build": sdk, "arch": runtime.GOARCH, "cores": runtime.NumCPU(), "checkedAt": started, "connected": connected, "catalogPlanned": quick.Total, "catalogCompleted": completed, "downloadMbps": down, "uploadMbps": up, "downloadStatus": ds, "uploadStatus": us, "vpnDownloadMbps": vd, "vpnUploadMbps": vu, "vpnDownloadStatus": vds, "vpnUploadStatus": vus}
	var data bytes.Buffer
	zipFile := zip.NewWriter(&data)
	for _, part := range []struct {
		name  string
		value any
	}{{"device-speed.json", device}, {"checks.json", checks}, {"log-signals.json", signals}, {"recent-events.json", []any{}}} {
		f, err := zipFile.Create(part.name)
		if err != nil {
			return androidSourceError("Не удалось создать ZIP.")
		}
		if err = json.NewEncoder(f).Encode(part.value); err != nil {
			return androidSourceError("Не удалось записать ZIP.")
		}
	}
	if err := zipFile.Close(); err != nil {
		return androidSourceError("Не удалось завершить ZIP.")
	}
	return encode(map[string]any{"success": true, "archive": base64.StdEncoding.EncodeToString(data.Bytes()), "summary": fmt.Sprintf("%d проверок · загрузка %.2f Мбит/с (%s) · отдача %.2f Мбит/с (%s)", len(checks), down, ds, up, us)})
}
