package main

import (
	"bufio"
	"crypto/rand"
	"dropocore/dnspolicy"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	windowsProtectedRouterInterface  = "Dropo Protected Routing"
	windowsProtectedReserveInterface = "Dropo Protected Reserve"
	windowsProtectedLinkInbound      = "protected-router-link"
	windowsProtectedLinkOutbound     = "protected-vpn"
	windowsProtectedRouterDNS        = "protected-local"
	windowsProtectedFakeIPv4         = "198.19.0.0/16"
	windowsProtectedFakeIPv6         = "fc00:db80:aaaa::/96"
	windowsProtectedFakeTTL          = 3
)

type protectedRouterLink struct {
	Port     int
	Password string
}

type windowsProtectedRouter struct {
	mu              sync.Mutex
	link            protectedRouterLink
	workers         [2]protectedRouterWorker
	offlineRequests atomic.Uint64
	lastNotice      atomic.Int64
}

type protectedRouterWorker struct {
	process *exec.Cmd
	done    chan struct{}
	failure string
}

const (
	protectedRouterPrimary = iota
	protectedRouterReserve
)

type protectedRouterProfile struct {
	adapter, config, address4, address6, fake4, fake6 string
	prefixBits                                        int
}

var protectedRouterProfiles = [...]protectedRouterProfile{
	protectedRouterPrimary: {windowsProtectedRouterInterface, "protected-router.json", "172.23.250.1/30", "fdfe:dcba:9877::1/126", "198.19.0.0/17", "fc00:db80:aaaa::/97", 2},
	protectedRouterReserve: {windowsProtectedReserveInterface, "protected-router-reserve.json", "172.23.250.5/30", "fdfe:dcba:9877::5/126", "198.19.128.0/17", "fc00:db80:aaaa::8000:0/97", 1},
}

const windowsActiveTunPrefixBits = 3

// Longest prefix wins before Windows compares interface metrics. The physical
// default route remains available to the runtime's interface-bound outbound.
func windowsCatchAllPrefixes(bits int) []string {
	routes := make([]string, 0, 2<<bits)
	for i := 0; i < 1<<bits; i++ {
		head := byte(i << (8 - bits))
		routes = append(routes,
			netip.PrefixFrom(netip.AddrFrom4([4]byte{head}), bits).String(),
			netip.PrefixFrom(netip.AddrFrom16([16]byte{head}), bits).String())
	}
	return routes
}

func (a *App) monitorWindowsProtectedRouter() {
	ticks := time.NewTicker(2 * time.Second)
	defer ticks.Stop()
	for range ticks.C {
		if a.isShuttingDown() {
			return
		}
		a.recoverWindowsProtectedRouter()
	}
}

func (a *App) recoverWindowsProtectedRouter() {
	a.settingsPolicyMu.Lock()
	defer a.settingsPolicyMu.Unlock()
	if a.isShuttingDown() || a.storage.GetAppSettings().DisableProtectedRouting {
		return
	}
	_, redundant, previousError := a.protectedRouter.status()
	if redundant {
		return
	}
	if err := a.startWindowsProtectedRouter(); err != nil {
		if err.Error() != previousError {
			a.writeLog("[ProtectedRouting] " + err.Error())
		}
		return
	}
	if previousError != "" && !a.isShuttingDown() {
		a.writeLog("[ProtectedRouting] local protection restored")
	}
}

func (r *windowsProtectedRouter) linkSnapshot() (protectedRouterLink, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.link.Port == 0 {
		port, err := findAvailableTCPPort("127.0.0.1")
		if err != nil {
			return protectedRouterLink{}, err
		}
		var secret [32]byte
		if _, err := rand.Read(secret[:]); err != nil {
			return protectedRouterLink{}, err
		}
		r.link = protectedRouterLink{Port: port, Password: hex.EncodeToString(secret[:])}
	}
	return r.link, nil
}

func (a *App) startWindowsProtectedRouter() error {
	if runtime.GOOS != "windows" || a.storage == nil || a.isShuttingDown() {
		return nil
	}
	customPath := customVPNRuleSetPath(a.storage.GetResourcesPath())
	settings := a.storage.GetAppSettings()
	if err := writeCustomVPNRuleSet(customPath, settings.CustomVPNServices, settings.ApplicationBindings...); err != nil {
		return err
	}
	return errors.Join(
		a.startProtectedRouterWorker(protectedRouterReserve, customPath),
		a.startProtectedRouterWorker(protectedRouterPrimary, customPath),
	)
}

func (a *App) startProtectedRouterWorker(role int, customPath string) (startErr error) {
	router := &a.protectedRouter
	link, err := router.linkSnapshot()
	if err != nil {
		return err
	}
	router.mu.Lock()
	defer router.mu.Unlock()
	worker := &router.workers[role]
	defer func() {
		if startErr != nil {
			worker.failure = startErr.Error()
		}
	}()
	if a.isShuttingDown() || worker.pid() != 0 {
		return nil
	}
	if !bundledRuntimeEnabled() || !a.DependenciesStatus().Ready {
		return fmt.Errorf("не удалось подтвердить встроенный сетевой runtime")
	}
	access := newClashAPIAccess()
	profile := protectedRouterProfiles[role]
	config := buildWindowsProtectedRouterConfig(link, role, customPath)
	activeSet := filepath.Join(a.storage.GetResourcesPath(), recoverySet+".json")
	// Also enforce the transient decision while a failed transport restarts.
	if _, err := os.Stat(activeSet); err == nil {
		guardRoute := config["route"].(map[string]any)
		config["outbounds"] = append(config["outbounds"].([]any), map[string]any{"type": "selector", "tag": "dropo-guard-recovered", "outbounds": []string{windowsProtectedLinkOutbound}})
		guardRoute["rule_set"] = append(guardRoute["rule_set"].([]any), map[string]any{"tag": recoverySet, "type": "local", "format": "source", "path": activeSet})
		guardRoute["rules"] = append(guardRoute["rules"].([]any), map[string]any{"rule_set": []string{recoverySet}, "network": "tcp", "port": 443, "outbound": "dropo-guard-recovered"})
	}
	if !windowsPhysicalIPv6Available() {
		config["dns"].(map[string]any)["strategy"] = "ipv4_only"
	}
	if err := access.apply(config); err != nil {
		return err
	}
	path := filepath.Join(a.storage.GetResourcesPath(), profile.config)
	if err := writeJSONConfig(path, config); err != nil {
		return err
	}
	defer os.Remove(path)
	cmd := newBackgroundCommand(a.singBoxPathSnapshot(), "run", "-c", path)
	cmd.Dir = a.storage.GetResourcesPath()
	reader, writer := io.Pipe()
	defer func() {
		if startErr != nil {
			_ = reader.Close()
			_ = writer.Close()
		}
	}()
	cmd.Stdout, cmd.Stderr = writer, writer
	if err := cmd.Start(); err != nil {
		return err
	}
	attachManagedCmdToJob(cmd, profile.adapter, a.writeLog)
	exited := make(chan error, 1)
	done := make(chan struct{})
	go a.readProtectedRouterEvents(reader, showSystemNotice)
	go func() {
		exited <- cmd.Wait()
		_ = writer.Close()
		close(exited)
		close(done)
	}()
	if err := waitForSingBoxReady(access, exited, func() bool { return !a.isShuttingDown() }, 8*time.Second); err != nil {
		terminateProcessTree(cmd)
		<-done
		return err
	}
	*worker = protectedRouterWorker{process: cmd, done: done}
	go func() {
		<-done
		router.mu.Lock()
		if worker.process == cmd {
			*worker = protectedRouterWorker{failure: profile.adapter + ": процесс остановился"}
		}
		router.mu.Unlock()
	}()
	return nil
}

func (a *App) readProtectedRouterEvents(reader io.ReadCloser, notify func(string, string) bool) {
	defer reader.Close()
	scanner := bufio.NewScanner(reader)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.Contains(line, "FATAL") {
			a.writeLog("[ProtectedRouting] " + line)
			continue
		}
		_, destination, found := strings.Cut(line, "outbound/socks["+windowsProtectedLinkOutbound+"]:")
		if !found || a.isVPNRunning() || a.isShuttingDown() {
			continue
		}
		_, address, found := strings.Cut(destination, " connection to ")
		host, _, err := net.SplitHostPort(strings.TrimSpace(address))
		if !found || err != nil || host == "" {
			continue
		}
		settings := a.storage.GetAppSettings()
		if settings.DisableProtectedRouting {
			continue
		}
		a.protectedRouter.offlineRequests.Add(1)
		if !settings.Notifications || !isSystrayReady() {
			continue
		}
		now := time.Now().Unix()
		last := a.protectedRouter.lastNotice.Load()
		if now-last >= 30 && a.protectedRouter.lastNotice.CompareAndSwap(last, now) {
			if !notify("Включите VPN в Dropo", "Чтобы открыть "+host+", включите VPN.") {
				a.protectedRouter.lastNotice.CompareAndSwap(now, last)
			}
		}
	}
}

func (r *windowsProtectedRouter) stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.workers {
		worker := &r.workers[i]
		if worker.pid() != 0 {
			terminateProcessTree(worker.process)
			<-worker.done
		}
		*worker = protectedRouterWorker{}
	}
}

func (w *protectedRouterWorker) pid() int {
	if w.process != nil {
		select {
		case <-w.done:
		default:
			return w.process.Process.Pid
		}
	}
	return 0
}

func (r *windowsProtectedRouter) status() (ready, redundant bool, detail string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	primary, reserve := r.workers[protectedRouterPrimary].pid(), r.workers[protectedRouterReserve].pid()
	return primary != 0 || reserve != 0, primary != 0 && reserve != 0,
		strings.TrimSpace(strings.Join([]string{r.workers[protectedRouterPrimary].failure, r.workers[protectedRouterReserve].failure}, " "))
}

func (a *App) configureWindowsProtectedLink(path string, selective bool) error {
	link, err := a.protectedRouter.linkSnapshot()
	if err != nil {
		return err
	}
	config, err := readJSONConfig(path)
	if err != nil {
		return err
	}
	if !windowsPhysicalIPv6Available() {
		if dns, ok := config["dns"].(map[string]any); ok {
			// Wintun can acknowledge a local connect before an IPv6 upstream
			// exists. Publishing unusable AAAA answers stalls clients that
			// would otherwise have fallen back to IPv4 at socket connect.
			dns["strategy"] = "ipv4_only"
		}
	}
	inbounds, _ := config["inbounds"].([]any)
	for _, raw := range inbounds {
		inbound, _ := raw.(map[string]any)
		if inbound["type"] != "tun" {
			continue
		}
		// An alias issued while disconnected belongs to the stable router,
		// including after the transport becomes ready.
		excluded := interfaceStringSlice(inbound["route_exclude_address"])
		inbound["route_exclude_address"] = uniqueStrings(append(excluded, windowsProtectedFakeIPv4, windowsProtectedFakeIPv6))
		if !selective && len(interfaceStringSlice(inbound["route_address"])) == 0 {
			// A healthy full session takes precedence over the router's two /0 routes.
			inbound["route_address"] = windowsCatchAllPrefixes(windowsActiveTunPrefixBits)
		}
	}
	inbounds = append(inbounds, map[string]any{
		"type": "socks", "tag": windowsProtectedLinkInbound,
		"listen": "127.0.0.1", "listen_port": link.Port,
		"users": []map[string]string{{"username": windowsProtectedLinkInbound, "password": link.Password}},
	})
	config["inbounds"] = inbounds
	route, _ := config["route"].(map[string]any)
	if route == nil {
		return fmt.Errorf("VPN routing policy is missing")
	}
	outbounds, _ := config["outbounds"].([]any)
	terminal := NoRouteOutboundTag
	if protectedLinkUsesVPN(outbounds, "auto-select", map[string]bool{}) {
		terminal = "auto-select"
	}
	if terminal == NoRouteOutboundTag && !outboundTagExists(outbounds, terminal) {
		config["outbounds"] = append(outbounds, map[string]any{"type": "block", "tag": terminal})
	}
	inboundMatch := []string{windowsProtectedLinkInbound}
	head := []any{map[string]any{"inbound": inboundMatch, "action": "route", "outbound": terminal}}
	rules, _ := route["rules"].([]any)
	route["rules"] = append(head, rules...)
	return writeJSONConfig(path, config)
}

func protectedLinkUsesVPN(outbounds []any, tag string, visiting map[string]bool) bool {
	if visiting[tag] {
		return false
	}
	outbound := configOutboundByTag(outbounds, tag)
	switch outbound["type"] {
	case "selector", "urltest":
		candidates := interfaceStringSlice(outbound["outbounds"])
		if len(candidates) == 0 {
			return false
		}
		visiting[tag] = true
		defer delete(visiting, tag)
		for _, candidate := range candidates {
			if !protectedLinkUsesVPN(outbounds, candidate, visiting) {
				return false
			}
		}
		return true
	case "vless", "vmess", "hysteria2", "tuic", "trojan", "shadowsocks", "wireguard", "socks", "http", "block":
		return true
	default:
		return false
	}
}

// buildWindowsProtectedRouterConfig is the policy for an independent Wintun
// ingress. It receives no subscription data and cannot choose a VPN provider.
// The protected outbound has exactly one authenticated loopback destination.
// A missing transport listener therefore fails the connection locally.
func buildWindowsProtectedRouterConfig(link protectedRouterLink, role int, customPath ...string) map[string]any {
	const direct = "direct"
	profile := protectedRouterProfiles[role]
	domains := protectedServiceRules(GlobalAppSettings{}, true, true)
	routeRules := []any{
		map[string]any{"action": "sniff"},
		map[string]any{"protocol": "dns", "action": "hijack-dns"},
		// A peer's cached synthetic address may arrive during failover. Our
		// own fake-IP transport already replaces its addresses with names.
		map[string]any{"ip_cidr": []string{windowsProtectedFakeIPv4, windowsProtectedFakeIPv6}, "action": "reject"},
		map[string]any{"ip_is_private": true, "outbound": direct},
		map[string]any{"domain_suffix": LocalDomainSuffixes, "outbound": direct},
		windowsChatGPTVoiceRule(windowsProtectedLinkOutbound),
	}
	dnsRules := []any{
		map[string]any{"domain_suffix": LocalDomainSuffixes, "server": "network-dns"},
	}
	var ruleSets []any
	if len(customPath) != 0 {
		match := []string{customVPNRuleSet}
		ruleSets = append(ruleSets, customVPNRuleSetConfig(customPath[0]))
		routeRules = append(routeRules, map[string]any{"rule_set": match, "outbound": windowsProtectedLinkOutbound})
		dnsRules = append(dnsRules, map[string]any{"rule_set": match, "server": windowsProtectedRouterDNS, "rewrite_ttl": windowsProtectedFakeTTL})
	}
	for _, raw := range domains {
		rule := raw.(map[string]any)
		rule["outbound"] = windowsProtectedLinkOutbound
		routeRules = append(routeRules, rule)
		for _, key := range []string{"domain", "domain_suffix"} {
			if names, ok := rule[key]; ok {
				dnsRules = append(dnsRules, map[string]any{key: names, "server": windowsProtectedRouterDNS, "rewrite_ttl": windowsProtectedFakeTTL})
			}
		}
	}
	// Corporate domains keep the network resolver. A short evaluation for
	// ordinary Internet names leaves a stock direct DoH fallback for networks
	// where the adapter resolver cannot be reached from the Wintun runtime.
	dnsRules = append(dnsRules,
		map[string]any{"action": "evaluate", "server": "network-dns", "tag": "network-result", "timeout": "1s"},
		map[string]any{"action": "respond", "match_response": "network-result", "response_rcode": "NOERROR"},
		map[string]any{"action": "respond", "match_response": "network-result", "response_rcode": "NXDOMAIN"},
	)
	dns := map[string]any{
		"servers": []any{
			map[string]any{"type": "local", "tag": "network-dns", "prefer_go": true},
			map[string]any{"type": "fakeip", "tag": windowsProtectedRouterDNS,
				"inet4_range": profile.fake4, "inet6_range": profile.fake6},
			dnspolicy.Server("dns-direct", false),
		},
		"final": "dns-direct", "rules": dnsRules, "reverse_mapping": true, "strategy": "prefer_ipv4",
	}
	resolver := dnspolicy.EnsurePreferredDialResolver(dns, "dns-direct")
	dnspolicy.ConfigureRuntimeFailover(dns)
	route := map[string]any{"auto_detect_interface": true, "final": direct, "rules": routeRules,
		"default_domain_resolver": resolver, "rule_set": ruleSets}
	applyWindowsProtectedProcessMatching(route)
	return map[string]any{
		"log": map[string]any{"level": "info", "disabled": false},
		"inbounds": []any{map[string]any{
			"type": "tun", "tag": "protected-tun", "interface_name": profile.adapter,
			"address": []string{profile.address4, profile.address6},
			// More-specific routes keep already issued addresses on this router
			// while the second TUN installs its own active-session routes.
			"route_address": append(windowsCatchAllPrefixes(profile.prefixBits), profile.fake4, profile.fake6),
			"auto_route":    true, "stack": "system", "mtu": 1500,
		}},
		"outbounds": []any{
			map[string]any{"type": "direct", "tag": direct},
			map[string]any{
				"type": "socks", "tag": windowsProtectedLinkOutbound,
				"server": "127.0.0.1", "server_port": link.Port, "version": "5",
				"username": windowsProtectedLinkInbound, "password": link.Password,
			},
		},
		"route": route,
		"dns":   dns,
	}
}
