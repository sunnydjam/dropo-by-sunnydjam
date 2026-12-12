package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestIndependentWindowsRouterUsesOnlyProtectedCatalog(t *testing.T) {
	custom := customVPNRuleSetPath(t.TempDir())
	if err := writeCustomVPNRuleSet(custom, nil); err != nil {
		t.Fatal(err)
	}
	for role := range protectedRouterProfiles {
		t.Run(protectedRouterProfiles[role].adapter, func(t *testing.T) {
			checkIndependentWindowsRouterConfig(t, role, custom)
		})
	}
}

func checkIndependentWindowsRouterConfig(t *testing.T, role int, custom string) {
	t.Helper()
	config := buildWindowsProtectedRouterConfig(protectedRouterLink{Port: 43125, Password: "local-fixture"}, role, custom)
	inbound := config["inbounds"].([]any)[0].(map[string]any)
	ranges := interfaceStringSlice(inbound["route_address"])
	profile := protectedRouterProfiles[role]
	if !slices.Contains(ranges, profile.fake4) || !slices.Contains(ranges, profile.fake6) {
		t.Fatalf("independent router must own the synthetic ranges even with a second TUN active: %v", ranges)
	}
	route := config["route"].(map[string]any)
	if route["final"] != "direct" {
		t.Fatal("ordinary traffic must leave the router directly")
	}
	dns := config["dns"].(map[string]any)
	if dns["final"] != "dns-direct" {
		t.Fatal("ordinary DNS fallback must use a direct resolver")
	}
	for _, raw := range route["rules"].([]any) {
		rule := raw.(map[string]any)
		if rule["outbound"] == windowsProtectedLinkOutbound && rule["ip_cidr"] != nil {
			t.Fatalf("shared addresses must never imply a protected service: %v", rule)
		}
	}
	dump, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	packages, err := filepath.Glob(filepath.Join("..", "dependencies", "sing-box-v*", "windows-amd64", "sing-box-*", "sing-box.exe"))
	if err != nil || len(packages) == 0 {
		t.Skip("bundled Windows sing-box runtime is unavailable")
	}
	path := filepath.Join(t.TempDir(), "router.json")
	if err := os.WriteFile(path, dump, 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := newBackgroundCommand(packages[0], "check", "-c", path).CombinedOutput(); err != nil {
		t.Fatalf("bundled sing-box check: %v\n%s", err, out)
	}
}

func TestProtectedRouteOrderAndDisjointSyntheticPools(t *testing.T) {
	primary, reserve := protectedRouterProfiles[protectedRouterPrimary], protectedRouterProfiles[protectedRouterReserve]
	if reserve.prefixBits >= primary.prefixBits || primary.prefixBits >= windowsActiveTunPrefixBits {
		t.Fatal("VPN, primary and standby routes must have descending specificity")
	}
	for _, set := range [][3]string{{windowsProtectedFakeIPv4, primary.fake4, reserve.fake4}, {windowsProtectedFakeIPv6, primary.fake6, reserve.fake6}} {
		entire, first, second := netip.MustParsePrefix(set[0]), netip.MustParsePrefix(set[1]), netip.MustParsePrefix(set[2])
		if !entire.Contains(first.Addr()) || !entire.Contains(second.Addr()) || first.Overlaps(second) || first.Bits() != entire.Bits()+1 || second.Bits() != entire.Bits()+1 {
			t.Fatalf("synthetic addresses must remain inside their aggregate and have exactly one owner: %v", set)
		}
	}
	for _, bits := range []int{reserve.prefixBits, primary.prefixBits, windowsActiveTunPrefixBits} {
		prefixes := windowsCatchAllPrefixes(bits)
		unique := make(map[netip.Prefix]bool)
		for _, raw := range prefixes {
			p := netip.MustParsePrefix(raw)
			if p != p.Masked() || p.Bits() != bits || unique[p] {
				t.Fatalf("overlapping or noncanonical Windows routes for /%d: %v", bits, prefixes)
			}
			unique[p] = true
		}
		if len(unique) != 2<<bits {
			t.Fatalf("Windows routes do not cover both IP families for /%d: %v", bits, prefixes)
		}
	}
}

func TestDisconnectedWindowsRoutesOnlyRecognizedTrafficAwayFromDirect(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows runtime")
	}
	packages, _ := filepath.Glob(filepath.Join("..", "dependencies", "sing-box-v"+SingBoxVersion, "windows-amd64", "sing-box-*", "sing-box.exe"))
	if len(packages) == 0 {
		t.Skip("bundled Windows sing-box runtime is unavailable")
	}
	directHits := make(chan string, 7)
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.Host)
		directHits <- host
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer direct.Close()
	proxyPort, err := findAvailableTCPPort("127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	linkPort, err := findAvailableTCPPort("127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	// Use only loopback exits. An unavailable SOCKS listener represents the
	// remote tunnel being stopped. The physical Windows routes stay untouched.
	config := buildWindowsProtectedRouterConfig(protectedRouterLink{Port: linkPort, Password: "local-fixture"}, protectedRouterReserve)
	config["inbounds"] = []any{map[string]any{"type": "mixed", "listen": "127.0.0.1", "listen_port": proxyPort}}
	config["outbounds"].([]any)[0] = map[string]any{
		"type": "http", "tag": "direct", "server": "127.0.0.1", "server_port": direct.Listener.Addr().(*net.TCPAddr).Port,
	}
	path := filepath.Join(t.TempDir(), "offline.json")
	if err := writeJSONConfig(path, config); err != nil {
		t.Fatal(err)
	}
	cmd := newBackgroundCommand(packages[0], "run", "-c", path)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	proxy := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", fmt.Sprint(proxyPort))}
	for deadline := time.Now().Add(5 * time.Second); ; {
		conn, err := net.DialTimeout("tcp4", proxy.Host, 50*time.Millisecond)
		if err == nil {
			conn.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("loopback router did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	transport := &http.Transport{Proxy: http.ProxyURL(proxy)}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 2 * time.Second}
	for host, shouldOpen := range map[string]bool{
		"ordinary.example": true, "accounts.google.com": true, "api.github.com": true,
		"api.openai.com": false, "api.anthropic.com": false,
		"cloudcode-pa.googleapis.com": false, "agent.eu.cursorvm.com": false,
	} {
		result, _ := client.Get("http://" + host + "/")
		if result != nil {
			result.Body.Close()
		}
		opened := false
		select {
		case got := <-directHits:
			if got != host {
				t.Errorf("direct saw %s while checking %s", got, host)
			}
			opened = true
		default:
		}
		if opened != shouldOpen {
			t.Errorf("%s: reached ordinary exit=%v, want %v", host, opened, shouldOpen)
		}
	}
}

func TestCustomVPNServiceEditsPersistAndDoNotAcceptIPRules(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows settings API")
	}
	base := t.TempDir()
	store := NewStorage(base)
	if err := store.Init(); err != nil {
		t.Fatal(err)
	}
	app := NewApp()
	app.storage = store
	app.initialized = true
	app.signalInitDone()
	if result := app.SetCustomVPNService("", "Example", "EXAMPLE.com, api.example.org", false); !apiResultSucceeded(result) {
		t.Fatalf("add: %v", result)
	}
	services := store.GetAppSettings().CustomVPNServices
	if len(services) != 1 || !hostInCustomVPNList("api.example.com", services) || hostInCustomVPNList("unrelatedexample.com", services) {
		t.Fatalf("invalid domain scope: %v", services)
	}
	if result := app.SetCustomVPNService(services[0].ID, "Invalid", "203.0.113.20", false); apiResultSucceeded(result) {
		t.Fatal("IP-only custom rule accepted")
	}
	if result := app.SetCustomVPNService(services[0].ID, "Changed", "test.example.org", false); !apiResultSucceeded(result) {
		t.Fatalf("edit: %v", result)
	}
	reopened := NewStorage(base)
	if err := reopened.Init(); err != nil {
		t.Fatal(err)
	}
	updated := reopened.GetAppSettings().CustomVPNServices
	if len(updated) != 1 || updated[0].ID != services[0].ID || updated[0].Name != "Changed" || !hostInCustomVPNList("test.example.org", updated) || hostInCustomVPNList("example.com", updated) {
		t.Fatalf("edit did not replace the saved rule: %v", updated)
	}
	if result := app.SetCustomVPNService(services[0].ID, "", "", true); !apiResultSucceeded(result) || len(store.GetAppSettings().CustomVPNServices) != 0 {
		t.Fatalf("remove: %v", result)
	}
	data, err := os.ReadFile(customVPNRuleSetPath(store.GetResourcesPath()))
	var ruleSet struct{ Rules []json.RawMessage }
	if err != nil || json.Unmarshal(data, &ruleSet) != nil || len(ruleSet.Rules) != 0 {
		t.Fatalf("rule-set not updated after removal: %s, %v", data, err)
	}
}

func TestIndependentRouterLinkRejectsDirectSelectorChain(t *testing.T) {
	outbounds := []any{
		map[string]any{"type": "selector", "tag": "auto-select", "outbounds": []any{"fallback"}},
		map[string]any{"type": "selector", "tag": "fallback", "outbounds": []any{"vless-fixture", "direct"}},
		map[string]any{"type": "direct", "tag": "direct"},
		map[string]any{"type": "vless", "tag": "vless-fixture"},
	}
	if protectedLinkUsesVPN(outbounds, "auto-select", map[string]bool{}) {
		t.Fatal("VPN-only traffic must not enter a selector admitting direct egress")
	}
	outbounds[1].(map[string]any)["outbounds"] = []any{"vless-fixture"}
	if !protectedLinkUsesVPN(outbounds, "auto-select", map[string]bool{}) {
		t.Fatal("valid VPN transport selector rejected")
	}
}

func TestProtectedRoutingDefaultsOnAndPersistsOptOut(t *testing.T) {
	path := t.TempDir()
	store := NewStorage(path)
	if err := store.Init(); err != nil {
		t.Fatal(err)
	}
	settings := store.GetAppSettings()
	if settings.DisableProtectedRouting {
		t.Fatal("fresh settings disabled the independent router")
	}
	settings.DisableProtectedRouting = true
	if err := store.UpdateAppSettings(settings); err != nil {
		t.Fatal(err)
	}
	reopened := NewStorage(path)
	if err := reopened.Init(); err != nil {
		t.Fatal(err)
	}
	if !reopened.GetAppSettings().DisableProtectedRouting {
		t.Fatal("reloading settings discarded the explicit opt-out")
	}
}

func TestProtectedRouterOfflineEvidenceAndNotice(t *testing.T) {
	a := &App{storage: &Storage{data: &SettingsFile{App: GlobalAppSettings{Notifications: true}}}}
	previous := systrayReadyFlag.Swap(true)
	t.Cleanup(func() { systrayReadyFlag.Store(previous) })
	line := "outbound/socks[protected-vpn]: outbound connection to api.anthropic.com:443\n"
	var notices []string
	dispatch := func(lines string) {
		a.readProtectedRouterEvents(io.NopCloser(strings.NewReader(lines)), func(title, body string) bool {
			if !strings.Contains(title, "VPN") {
				t.Fatal(title)
			}
			notices = append(notices, body)
			return true
		})
	}
	dispatch(line + line)
	if len(notices) != 1 || !strings.Contains(notices[0], "api.anthropic.com") || a.protectedRouter.offlineRequests.Load() != 2 {
		t.Fatalf("notifications=%v count=%d", notices, a.protectedRouter.offlineRequests.Load())
	}
	a.storage.data.App.DisableProtectedRouting = true
	dispatch(line)
	if a.protectedRouter.offlineRequests.Load() != 2 || len(notices) != 1 {
		t.Fatal("disabled guard reported a request")
	}
	a.storage.data.App.DisableProtectedRouting = false
	a.storage.data.App.Notifications = false
	a.protectedRouter.lastNotice.Store(0)
	dispatch(line)
	if len(notices) != 1 || a.protectedRouter.offlineRequests.Load() != 3 {
		t.Fatal("muted notification suppressed evidence or displayed popup")
	}
}
