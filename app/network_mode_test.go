package main

import (
	"context"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestResolveNetworkModeAutoFallsBackToCompatTun(t *testing.T) {
	app := &App{basePath: t.TempDir()}

	status := app.resolveNetworkMode(NetworkModeAuto)

	if status.Requested != NetworkModeWindowsUnified {
		t.Fatalf("requested = %q, want %q", status.Requested, NetworkModeWindowsUnified)
	}
	if status.Active != NetworkModeWindowsUnified {
		t.Fatalf("active = %q, want %q", status.Active, NetworkModeWindowsUnified)
	}
	if !status.Fallback {
		t.Fatal("auto mode must report fallback while Deep Windows engine is not shipped")
	}
	if status.FallbackReason == "" {
		t.Fatal("fallback reason must be visible for logs and UI")
	}
	if status.Label != networkModeLabel(NetworkModeWindowsUnified) {
		t.Fatalf("label = %q, want %q", status.Label, networkModeLabel(NetworkModeWindowsUnified))
	}
}

func TestResolveNetworkModeExplicitCompatDoesNotWarn(t *testing.T) {
	app := &App{basePath: t.TempDir()}

	status := app.resolveNetworkMode(NetworkModeCompatTun)

	if status.Requested != NetworkModeWindowsUnified || status.Active != NetworkModeWindowsUnified {
		t.Fatalf("status = %+v, want legacy compat migrated to unified", status)
	}
	if !status.Fallback {
		t.Fatalf("missing native packet runtime must be visible in unified mode: %+v", status)
	}
}

func TestResolveNetworkModeExplicitCompatIsFallbackOnlyWhenDeepWindowsReady(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Deep Windows engine is Windows-only")
	}

	app := newDeepWindowsReadyApp(t)
	status := app.resolveNetworkMode(NetworkModeCompatTun)

	if status.Requested != NetworkModeWindowsUnified {
		t.Fatalf("requested = %q, want legacy request migrated", status.Requested)
	}
	if status.Active != NetworkModeWindowsUnified {
		t.Fatalf("active = %q, want Windows Unified", status.Active)
	}
	if status.Fallback {
		t.Fatalf("fallback = true, want false while primary engine is available: %+v", status)
	}
	if status.FallbackReason != "" {
		t.Fatalf("ready unified runtime must not report fallback reason: %q", status.FallbackReason)
	}
}

func TestResolveNetworkModeUsesDeepWindowsWhenWinDivertIsBundled(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Deep Windows engine is Windows-only")
	}

	app := newDeepWindowsReadyApp(t)
	status := app.resolveNetworkMode(NetworkModeAuto)

	if status.Active != NetworkModeWindowsUnified {
		t.Fatalf("active = %q, want %q with bundled WinDivert", status.Active, NetworkModeWindowsUnified)
	}
	if status.Fallback {
		t.Fatalf("fallback = true, want false with bundled WinDivert: %+v", status)
	}
	if !status.DriverReady {
		t.Fatal("driverReady must be true with bundled WinDivert")
	}
}

func TestResolveNetworkModeRequiresBothWinDivertFiles(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Deep Windows engine is Windows-only")
	}

	basePath := t.TempDir()
	binPath := filepath.Join(basePath, "bin")
	if err := os.MkdirAll(binPath, 0755); err != nil {
		t.Fatalf("create bin dir failed: %v", err)
	}
	for _, name := range []string{"WinDivert.dll"} {
		if err := os.WriteFile(filepath.Join(binPath, name), []byte("test"), 0644); err != nil {
			t.Fatalf("write %s failed: %v", name, err)
		}
	}

	app := &App{basePath: basePath}
	status := app.resolveNetworkMode(NetworkModeAuto)
	if status.Active != NetworkModeWindowsUnified {
		t.Fatalf("active = %q, want unified mode even when payload diagnostics fail", status.Active)
	}
	if !status.Fallback || status.DriverReady {
		t.Fatalf("status = %+v, want fallback and driverReady=false without the driver", status)
	}
	if !strings.Contains(status.FallbackReason, "WinDivert64.sys") {
		t.Fatalf("fallback reason = %q, want missing driver file", status.FallbackReason)
	}
}

func TestNormalizeNetworkMode(t *testing.T) {
	if got := NormalizeNetworkMode(NetworkMode("bad")); got != DefaultNetworkMode {
		t.Fatalf("invalid mode normalized to %q, want %q", got, DefaultNetworkMode)
	}
	if got := NormalizeNetworkMode(NetworkModeDeepWindows); got != NetworkModeWindowsUnified {
		t.Fatalf("deep mode normalized to %q", got)
	}
}

func TestSelectiveWindowsSessionIsOnlyUsedForSelectedServices(t *testing.T) {
	settings := GlobalAppSettings{RoutingMode: RoutingModeBlockedOnly}
	if !shouldUseSelectiveWindowsSession(settings) {
		t.Fatal("blocked-only mode did not select the no-TUN session")
	}
	settings.RoutingMode = RoutingModeAllTraffic
	if shouldUseSelectiveWindowsSession(settings) {
		t.Fatal("all-traffic mode selected the no-TUN session")
	}
	settings.RoutingMode = RoutingModeBlockedOnly
	settings.HideRuTraffic = true
	if shouldUseSelectiveWindowsSession(settings) {
		t.Fatal("hide-RU policy selected a route scope that cannot cover all RU traffic")
	}
}

func TestDeepWindowsTransparentOnlySkipsTunWithoutSubscription(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Deep Windows engine is Windows-only")
	}

	app, configPath := newDeepWindowsTestApp(t, map[string]interface{}{
		"outbounds": []interface{}{
			map[string]interface{}{"type": "direct", "tag": "direct"},
			map[string]interface{}{"type": "selector", "tag": "proxy", "outbounds": []interface{}{"direct"}},
		},
	})

	ok, reason := app.shouldUseDeepWindowsPrimary(configPath, NetworkModeStatus{Active: NetworkModeDeepWindows})
	if ok || !strings.Contains(reason, "Windows Unified") {
		t.Fatalf("legacy transparent-only branch must stay disabled; ok=%v reason=%s", ok, reason)
	}
}

func TestDeepWindowsFallsBackToTunWithSubscriptionProxyRoutes(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Deep Windows engine is Windows-only")
	}

	app, configPath := newDeepWindowsTestApp(t, map[string]interface{}{
		"outbounds": []interface{}{
			map[string]interface{}{"type": "direct", "tag": "direct"},
			map[string]interface{}{"type": "vless", "tag": "vless-fast", "server": "example.com", "server_port": 443, "uuid": "00000000-0000-0000-0000-000000000000"},
			map[string]interface{}{"type": "urltest", "tag": "auto-select", "outbounds": []interface{}{"vless-fast"}},
		},
	})

	ok, reason := app.shouldUseDeepWindowsPrimary(configPath, NetworkModeStatus{Active: NetworkModeDeepWindows})
	if ok {
		t.Fatalf("Deep Windows primary = true, want TUN fallback for subscription proxy routes; reason=%s", reason)
	}
	if !strings.Contains(reason, "Windows Unified") || !strings.Contains(reason, "sing-box TUN") {
		t.Fatalf("reason = %q, want unified TUN explanation", reason)
	}
}

func TestDeepWindowsFallsBackToTunForAdvancedRoutingSettings(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Deep Windows engine is Windows-only")
	}

	cases := []struct {
		name   string
		mutate func(*GlobalAppSettings)
	}{
		{
			name: "all traffic",
			mutate: func(settings *GlobalAppSettings) {
				settings.RoutingMode = RoutingModeAllTraffic
			},
		},
		{
			name: "hide RU traffic",
			mutate: func(settings *GlobalAppSettings) {
				settings.HideRuTraffic = true
				settings.RuProxyAddress = "vless://00000000-0000-0000-0000-000000000000@example.com:443?security=tls#ru"
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app, configPath := newDeepWindowsTestApp(t, map[string]interface{}{
				"inbounds": []interface{}{
					map[string]interface{}{"type": "tun", "tag": "tun-in", "auto_route": true},
					map[string]interface{}{"type": "mixed", "tag": "mixed-in", "listen": "127.0.0.1", "listen_port": 2088, "set_system_proxy": false},
				},
				"outbounds": []interface{}{
					map[string]interface{}{"type": "direct", "tag": "direct"},
					map[string]interface{}{"type": "vless", "tag": "vless-fast", "server": "example.com", "server_port": 443, "uuid": "00000000-0000-0000-0000-000000000000"},
					map[string]interface{}{"type": "urltest", "tag": "auto-select", "outbounds": []interface{}{"vless-fast"}},
				},
			})
			settings := app.storage.GetAppSettings()
			tc.mutate(&settings)
			if err := app.storage.UpdateAppSettings(settings); err != nil {
				t.Fatalf("update settings failed: %v", err)
			}

			ok, reason := app.shouldUseDeepWindowsPrimary(configPath, NetworkModeStatus{Active: NetworkModeDeepWindows})
			if ok {
				t.Fatalf("Deep Windows primary = true for %s, want TUN fallback; reason=%s", tc.name, reason)
			}
			if !strings.Contains(reason, "Windows Unified") || !strings.Contains(reason, "sing-box TUN") {
				t.Fatalf("reason = %q, want unified TUN explanation", reason)
			}
			plan := app.buildDeepWindowsRoutePlan(configPath)
			if !plan.RequiresSingBoxProxy {
				t.Fatalf("plan for %s should require local proxy endpoint, got %+v", tc.name, plan)
			}
		})
	}
}

func TestDeepWindowsProxyFallbackConfigRemovesTunWithoutEnablingSystemProxy(t *testing.T) {
	// A running desktop installation may own the default port. Check that
	// the configured free port survives; the busy-port case is tested below.
	port, err := findAvailableTCPPort("127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	app, configPath := newDeepWindowsTestApp(t, map[string]interface{}{
		"inbounds": []interface{}{
			map[string]interface{}{"type": "tun", "tag": "tun-in", "auto_route": true},
			map[string]interface{}{"type": "mixed", "tag": "mixed-in", "listen": "127.0.0.1", "listen_port": port, "set_system_proxy": false},
		},
		"outbounds": []interface{}{
			map[string]interface{}{"type": "direct", "tag": "direct"},
			map[string]interface{}{"type": "urltest", "tag": "auto-select", "outbounds": []interface{}{"vless-fast"}},
			map[string]interface{}{"type": "vless", "tag": "vless-fast"},
		},
	})

	proxyConfigPath, err := app.writeDeepWindowsProxyFallbackConfig(configPath)
	if err != nil {
		t.Fatalf("write proxy fallback config failed: %v", err)
	}
	config, err := readJSONConfig(proxyConfigPath)
	if err != nil {
		t.Fatalf("read proxy fallback config failed: %v", err)
	}
	inbounds, _ := config["inbounds"].([]interface{})
	if len(inbounds) != 1 {
		t.Fatalf("proxy fallback inbounds = %d, want only mixed inbound", len(inbounds))
	}
	mixed, _ := inbounds[0].(map[string]interface{})
	if mixed["type"] != "mixed" {
		t.Fatalf("proxy fallback inbound type = %v, want mixed", mixed["type"])
	}
	if mixed["set_system_proxy"] != false {
		t.Fatalf("proxy fallback mixed set_system_proxy = %v, want false", mixed["set_system_proxy"])
	}
	if mixed["listen"] != "127.0.0.1" {
		t.Fatalf("proxy fallback mixed listen = %v, want 127.0.0.1", mixed["listen"])
	}
	if got := mixedInboundPort(mixed["listen_port"]); got != port {
		t.Fatalf("proxy fallback mixed listen_port = %d, want %d", got, port)
	}
	route, _ := config["route"].(map[string]interface{})
	rules, _ := route["rules"].([]interface{})
	if len(rules) == 0 {
		t.Fatal("proxy fallback route has no selective inbound pin")
	}
	pinned, _ := rules[0].(map[string]interface{})
	mixedTag, _ := mixed["tag"].(string)
	if !containsStringValue(interfaceStringSlice(pinned["inbound"]), mixedTag) || pinned["outbound"] != "auto-select" {
		t.Fatalf("selective inbound pin = %#v, mixed=%#v", pinned, mixed)
	}
}

func TestSelectiveProxyDefaultsToLocalPortBeforeAvailabilityCheck(t *testing.T) {
	mixed := map[string]any{"type": "mixed"}
	cfg := map[string]any{"inbounds": []any{mixed}}
	if !enableMixedInboundLocalProxy(cfg) || mixed["listen_port"] != defaultDropoMixedProxyPort {
		t.Fatalf("missing port did not default to %d", defaultDropoMixedProxyPort)
	}
}

func TestSelectiveProxyUsesConfiguredAvailablePort(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	busyPort := listener.Addr().(*net.TCPAddr).Port
	app, path := newDeepWindowsTestApp(t, map[string]interface{}{
		"inbounds":  []interface{}{map[string]interface{}{"type": "mixed", "tag": "mixed-in", "listen_port": busyPort}},
		"outbounds": []interface{}{map[string]interface{}{"type": "direct", "tag": "direct"}},
	})
	path, err = app.writeDeepWindowsProxyFallbackConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	address, err := configuredSelectiveProxyAddress(path)
	if err != nil || address == listener.Addr().String() || strings.HasSuffix(address, ":0") {
		t.Fatalf("selective proxy retained unavailable port %d: %q %v", busyPort, address, err)
	}
}

func TestSelectiveProxyInboundPinPassesBundledSingBoxCheck(t *testing.T) {
	matches, err := filepath.Glob(filepath.Join("..", "dependencies", "sing-box-v*", "windows-amd64", "sing-box-*", "sing-box.exe"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) == 0 {
		t.Skip("bundled sing-box cache is absent")
	}
	app, configPath := newDeepWindowsTestApp(t, map[string]interface{}{
		"inbounds": []interface{}{
			map[string]interface{}{"type": "tun", "tag": "tun-in", "address": []interface{}{"172.19.0.1/30"}, "auto_route": true},
			map[string]interface{}{"type": "mixed", "tag": "mixed-in", "listen": "127.0.0.1", "listen_port": 2088},
		},
		"outbounds": []interface{}{
			map[string]interface{}{"type": "direct", "tag": "direct"},
			map[string]interface{}{"type": "selector", "tag": "auto-select", "outbounds": []interface{}{"direct"}, "default": "direct"},
		},
		"route": map[string]interface{}{"rules": []interface{}{}, "final": "direct"},
	})
	proxyConfigPath, err := app.writeDeepWindowsProxyFallbackConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if output, err := newBackgroundCommand(matches[0], "check", "-c", proxyConfigPath).CombinedOutput(); err != nil {
		t.Fatalf("sing-box rejected selective proxy config: %v\n%s", err, output)
	}
}

func TestDeepWindowsProxyFallbackPrunesDeadVPNCandidatesFromRouteProbe(t *testing.T) {
	app, configPath := newDeepWindowsTestApp(t, map[string]interface{}{
		"inbounds": []interface{}{
			map[string]interface{}{"type": "tun", "tag": "tun-in", "auto_route": true},
			map[string]interface{}{"type": "mixed", "tag": "mixed-in", "listen": "127.0.0.1", "listen_port": 2088},
		},
		"outbounds": []interface{}{
			map[string]interface{}{"type": "direct", "tag": "direct"},
			map[string]interface{}{"type": "socks", "tag": "vless-live", "server": "127.0.0.1", "server_port": 19081},
			map[string]interface{}{"type": "socks", "tag": "vless-dead", "server": "127.0.0.1", "server_port": 19082},
			map[string]interface{}{
				"type":      "urltest",
				"tag":       "auto-select",
				"outbounds": []interface{}{"vless-live", "vless-dead"},
				"url":       resilientGroupTestURL,
				"interval":  "5m",
			},
			map[string]interface{}{
				"type":      "selector",
				"tag":       "proxy",
				"outbounds": []interface{}{"auto-select", "vless-live", "vless-dead", "direct"},
				"default":   "auto-select",
			},
		},
	})
	app.rememberRouteProbeResults([]routeProbeServiceResult{
		{Tag: "openai", Name: "AI services", Success: true, MethodKind: "vpn", MethodTag: "vless-live", MethodLabel: "live", LatencyMS: 100},
	})

	proxyConfigPath, err := app.writeDeepWindowsProxyFallbackConfig(configPath)
	if err != nil {
		t.Fatalf("write proxy fallback config failed: %v", err)
	}
	config, err := readJSONConfig(proxyConfigPath)
	if err != nil {
		t.Fatalf("read proxy fallback config failed: %v", err)
	}
	auto := getOutbound(config, "auto-select")
	if auto == nil {
		t.Fatal("auto-select outbound missing")
	}
	if got := interfaceStringSlice(auto["outbounds"]); len(got) != 1 || got[0] != "vless-live" {
		t.Fatalf("auto-select candidates = %v, want only live candidate", got)
	}
	if auto["type"] != "selector" || auto["default"] != "vless-live" {
		t.Fatalf("auto-select after pruning = %#v, want selector pinned to live candidate", auto)
	}
	proxy := getOutbound(config, "proxy")
	if got := interfaceStringSlice(proxy["outbounds"]); !sameStringSet(got, []string{"auto-select", "vless-live"}) {
		t.Fatalf("proxy selector candidates = %v, want dead candidate removed", got)
	}
}

func TestDeepWindowsStartFallsBackToTunWhenProxyRedirectorRequired(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Deep Windows engine is Windows-only")
	}

	config := map[string]interface{}{
		"inbounds": []interface{}{
			map[string]interface{}{"type": "mixed", "tag": "mixed-in", "listen": "127.0.0.1", "listen_port": 2088},
		},
		"outbounds": []interface{}{
			map[string]interface{}{"type": "direct", "tag": "direct"},
			map[string]interface{}{"type": "vless", "tag": "vless-fast", "server": "vpn.example", "server_port": 443, "uuid": "00000000-0000-0000-0000-000000000000"},
			map[string]interface{}{
				"type":      "selector",
				"tag":       "auto-select",
				"outbounds": []interface{}{"vless-fast"},
				"default":   "vless-fast",
			},
			map[string]interface{}{
				"type":      "selector",
				"tag":       ServiceBypassGroupTag("openai"),
				"outbounds": []interface{}{"auto-select"},
				"default":   "auto-select",
			},
			map[string]interface{}{"type": "selector", "tag": discordVPNGroupTag, "outbounds": []interface{}{"vless-fast"}, "default": "vless-fast"},
			map[string]interface{}{"type": "selector", "tag": discordRealtimeGroupTag, "outbounds": []interface{}{"direct", discordVPNGroupTag}, "default": "direct"},
		},
		"route": map[string]interface{}{
			"rules": append(buildDirectServiceRules(),
				map[string]interface{}{"process_name": []interface{}{"Discord.exe"}, "network": "udp", "outbound": discordRealtimeGroupTag},
				map[string]interface{}{"domain_suffix": []interface{}{"discord.media"}, "network": "tcp", "outbound": discordRealtimeGroupTag},
			),
			"final": "direct",
		},
		"dns": map[string]interface{}{"rules": []interface{}{
			map[string]interface{}{"domain_suffix": DirectDomainSuffixes, "server": "dns-direct"},
		}, "final": "dns-direct"},
	}
	app, _ := newDeepWindowsTestApp(t, config)
	app.configBuilder = NewConfigBuilderForStorage(app.storage)
	app.initialized = true
	app.initializedReady.Store(true)
	app.logPath = filepath.Join(app.basePath, "logs", "app.log")
	app.tempLogPath = filepath.Join(app.basePath, "logs", "temp.log")
	if err := os.MkdirAll(filepath.Dir(app.logPath), 0755); err != nil {
		t.Fatalf("create log dir failed: %v", err)
	}
	settings := app.storage.GetAppSettings()
	settings.DisableFreeAccess = true
	settings.NetworkMode = NetworkModeDeepWindows
	if err := app.storage.UpdateAppSettings(settings); err != nil {
		t.Fatalf("update app settings failed: %v", err)
	}
	if err := app.storage.UpdateProfileConfig(app.storage.GetActiveProfileID(), config); err != nil {
		t.Fatalf("update profile config failed: %v", err)
	}
	defer app.closeLogFile()

	result := app.Start()

	if result["success"] == true {
		t.Fatalf("Start() success = true, want failure when TUN fallback cannot start: %#v", result)
	}
	errText, _ := result["error"].(string)
	if !strings.Contains(errText, "sing-box") || !strings.Contains(errText, "Windows Unified") {
		t.Fatalf("Start() error = %q, want Windows Unified/sing-box error", errText)
	}
	if !app.hasError.Load() {
		t.Fatal("app.hasError = false, want true after failed TUN fallback startup")
	}
}

func newDeepWindowsTestApp(t *testing.T, config map[string]interface{}) (*App, string) {
	t.Helper()

	basePath := t.TempDir()
	binPath := filepath.Join(basePath, "bin")
	if err := os.MkdirAll(binPath, 0755); err != nil {
		t.Fatalf("create bin dir failed: %v", err)
	}
	for _, name := range []string{"WinDivert.dll", "WinDivert64.sys"} {
		if err := os.WriteFile(filepath.Join(binPath, name), []byte("test"), 0644); err != nil {
			t.Fatalf("write %s failed: %v", name, err)
		}
	}

	storage := NewStorage(basePath)
	if err := storage.Init(); err != nil {
		t.Fatalf("storage init failed: %v", err)
	}
	// This fixture exercises an existing selected-services installation, not
	// the fresh-install onboarding default.
	settings := storage.GetAppSettings()
	settings.RoutingMode = RoutingModeBlockedOnly
	if err := storage.UpdateAppSettings(settings); err != nil {
		t.Fatal(err)
	}
	resourcesPath := filepath.Join(basePath, ResourcesFolder)
	if err := os.MkdirAll(resourcesPath, 0755); err != nil {
		t.Fatalf("create resources dir failed: %v", err)
	}
	configPath := filepath.Join(resourcesPath, "active_config.json")
	if err := writeJSONConfig(configPath, config); err != nil {
		t.Fatalf("write active config failed: %v", err)
	}

	return &App{
		basePath:      basePath,
		storage:       storage,
		trafficEngine: NewNativeTrafficManager(basePath, nil),
	}, configPath
}

func newDeepWindowsReadyApp(t *testing.T) *App {
	t.Helper()

	basePath := t.TempDir()
	binPath := filepath.Join(basePath, "bin")
	if err := os.MkdirAll(binPath, 0755); err != nil {
		t.Fatalf("create bin dir failed: %v", err)
	}
	for _, name := range append([]string{
		ZapretProcessName,
		"WinDivert.dll",
		"WinDivert64.sys",
		"cygwin1.dll",
		"quic_initial_www_google_com.bin",
		"quic_initial_dbankcloud_ru.bin",
		"tls_clienthello_www_google_com.bin",
		"discord-ip-discovery-without-port.bin",
		"stun.bin",
		"windivert_part.discord_media.txt",
		"windivert_part.stun.txt",
	}, zapret2RequiredFiles...) {
		if err := os.WriteFile(filepath.Join(binPath, name), []byte("test"), 0644); err != nil {
			t.Fatalf("write %s failed: %v", name, err)
		}
	}
	return &App{basePath: basePath}
}

func TestWindowsManualSessionPreservesProfileIPv6Exclusions(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows session config")
	}
	d := t.TempDir()
	const prefix = "2001:db8:42::/48"
	tun := map[string]any{"type": "tun", "tag": "tun-in", "address": []string{"172.19.0.1/30"}, "route_exclude_address": []string{prefix}}
	config := map[string]any{"inbounds": []any{tun, map[string]any{"type": "mixed", "tag": "mixed-in", "listen_port": 23881}}, "route": map[string]any{"rules": []any{map[string]any{"outbound": "proxy", "process_name": []string{"Claude.exe"}}}}, "dns": map[string]any{}, "outbounds": []any{map[string]any{"type": "direct", "tag": "direct"}}}
	s := &Storage{resourcesPath: d, data: &SettingsFile{App: GlobalAppSettings{ActiveProfileID: 1, RoutingMode: RoutingModeBlockedOnly}, Profiles: []ProfileData{{ID: 1, SingboxConfig: config}}}}
	a := &App{basePath: d, storage: s}
	path, err := s.WriteActiveConfigToFile()
	if err != nil {
		t.Fatal(err)
	}
	path, err = a.writeDeepWindowsProxyFallbackConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	result, err := readJSONConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	actual := result["inbounds"].([]any)[0].(map[string]any)
	if !slices.Equal(interfaceStringSlice(actual["route_address"]), windowsCatchAllPrefixes(windowsActiveTunPrefixBits)) || !slices.Contains(interfaceStringSlice(actual["route_exclude_address"]), prefix) || !slices.Equal(interfaceStringSlice(tun["route_exclude_address"]), []string{prefix}) || config["route"].(map[string]any)["default_domain_resolver"] != nil {
		t.Fatal("session modified profile or lost an IPv6 route")
	}
}

func TestEndpointDNSBoundedParallelCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{}, 8)
	done := make(chan []string, 1)
	go func() {
		done <- resolveEndpointHostsToCIDRs(ctx, []string{"a.example", "b.example", "c.example", "d.example", "e.example", "192.0.2.1"}, func(ctx context.Context, _ string) ([]netip.Addr, error) {
			started <- struct{}{}
			<-ctx.Done()
			return nil, ctx.Err()
		})
	}()
	for range 4 {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("DNS lookup serialized")
		}
	}
	cancel()
	select {
	case got := <-done:
		if !slices.Equal(got, []string{"192.0.2.1/32"}) {
			t.Fatal(got)
		}
	case <-time.After(time.Second):
		t.Fatal("lookup ignored cancellation")
	}
}
