package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/net/proxy"
)

// Install only on the final, materialized transport profile. All work, process,
// catalog, user and explicit Direct rules have already been inserted.
func addRecoveryRules(config map[string]any, dir string) bool {
	route, _ := config["route"].(map[string]any)
	out, _ := config["outbounds"].([]any)
	if route == nil || route["final"] != "direct" || !protectedLinkUsesVPN(out, "auto-select", map[string]bool{}) {
		return false
	}
	rules, _ := route["rules"].([]any)
	idx := slices.IndexFunc(rules, func(raw any) bool {
		r, _ := raw.(map[string]any)
		return r["outbound"] == "direct" && slices.Equal(interfaceStringSlice(r["domain_regex"]), []string{blockedOnlyKnownDomainRegex})
	})
	if idx < 0 {
		idx = len(rules)
	}
	// Selector aliases preserve the original dialer/physical interface and
	// provide an unambiguous typed route identity to the runtime observer.
	for _, pair := range [][2]string{{"dropo-ordinary", "direct"}, {"dropo-recovered", "auto-select"}} {
		out = append(out, map[string]any{"type": "selector", "tag": pair[0], "outbounds": []string{pair[1]}})
	}
	config["outbounds"] = out
	sets, _ := route["rule_set"].([]any)
	route["rule_set"] = append(sets, map[string]any{"tag": recoverySet, "type": "local", "format": "source", "path": filepath.Join(dir, recoverySet+".json")})
	rules = slices.Insert(rules, idx, any(map[string]any{"rule_set": []string{recoverySet}, "network": "tcp", "port": 443, "outbound": "dropo-recovered"}), any(map[string]any{"domain_regex": []string{blockedOnlyKnownDomainRegex}, "network": "tcp", "port": 443, "outbound": "dropo-ordinary"}))
	route["rules"] = rules
	return true
}

func (a *App) prepareRecovery(path string) (*routeRecovery, error) {
	if runtime.GOOS != "windows" || a.storage == nil || !bundledRuntimeEnabled() {
		return nil, nil
	}
	config, err := readJSONConfig(path)
	if err != nil {
		return nil, err
	}
	dir := a.storage.GetResourcesPath()
	if old := a.recovery.Swap(nil); old != nil {
		old.close()
	}
	if !addRecoveryRules(config, dir) {
		return nil, clearRecoverySnapshot(dir)
	}
	vpn, err := a.protectedRouter.linkSnapshot()
	if err != nil {
		return nil, err
	}
	vpnDial := recoverySOCKS(vpn.Port, windowsProtectedLinkInbound, vpn.Password)
	var work []netip.Prefix
	localNames := slices.Clone(LocalDomainSuffixes)
	user, err := a.storage.GetUserSettings()
	if err != nil {
		return nil, err
	}
	for _, wg := range user.WireGuardConfigs {
		localNames = append(localNames, wg.GetInternalDomains()...)
		for _, c := range wg.AllowedIPs {
			if p, e := netip.ParsePrefix(c); e == nil {
				work = append(work, p)
			}
		}
	}
	exact := map[string]bool{"cloudflare-ech.com": true, "localhost.localdomain": true}
	suffixes := map[string]bool{"arpa": true, "onion": true, "localhost": true, "internal": true, "local": true}
	for _, s := range localNames {
		suffixes[strings.TrimPrefix(strings.ToLower(s), ".")] = true
	}
	for _, svc := range DefaultFreeAccessServices {
		for _, h := range svc.ExactHosts {
			exact[h] = true
		}
		for _, s := range svc.DomainSuffixes {
			suffixes[s] = true
		}
	}
	allowed := func(h string) bool {
		if !validRecoveryHost(h) || exact[h] {
			return false
		}
		for s := h; s != ""; {
			if suffixes[s] {
				return false
			}
			_, s, _ = strings.Cut(s, ".")
		}
		a.storage.mu.RLock()
		defer a.storage.mu.RUnlock()
		for _, svc := range a.storage.data.App.CustomVPNServices {
			for _, suffix := range svc.Domains {
				if proxyHostMatches(h, suffix) {
					return false
				}
			}
		}
		return true
	}
	p := &recoveryProber{direct: recoveryPhysicalDial, vpn: vpnDial, allowed: allowed, work: work, networkKey: vpnSourceNetworkKey}
	// The offline guard also consumes this file. Preserve work destinations
	// and a more specific process preference during a transport restart.
	var exclude []any
	for _, prefix := range work {
		exclude = append(exclude, map[string]any{"ip_cidr": []string{prefix.String()}})
	}
	route := config["route"].(map[string]any)
	for _, raw := range route["rules"].([]any) {
		rule, _ := raw.(map[string]any)
		tag, _ := rule["outbound"].(string)
		if tag == "" || protectedLinkUsesVPN(config["outbounds"].([]any), tag, map[string]bool{}) {
			continue
		}
		for _, key := range []string{"process_name", "process_path", "process_path_regex"} {
			if v := rule[key]; v != nil {
				exclude = append(exclude, map[string]any{key: v})
			}
		}
	}
	r, err := newRouteRecovery(dir, rand.Text(), !a.storage.GetAppSettings().DisableRouteRecovery, vpnSourceNetworkKey, allowed, p.compare, a.writeLog, exclude...)
	if err != nil {
		return nil, err
	}
	r.trace = a.writeLog
	if err = writeJSONConfig(path, config); err != nil {
		r.close()
		return nil, err
	}
	return r, nil
}

type recoveryDial func(context.Context, string, string) (net.Conn, error)

func recoverySOCKS(port int, name, pass string) recoveryDial {
	d, err := proxy.SOCKS5("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), &proxy.Auth{User: name, Password: pass}, &net.Dialer{})
	return func(ctx context.Context, n, addr string) (net.Conn, error) {
		if err != nil {
			return nil, err
		}
		return d.(proxy.ContextDialer).DialContext(ctx, n, addr)
	}
}

type recoveryProber struct {
	direct, vpn    recoveryDial
	allowed        func(string) bool
	work           []netip.Prefix
	controlMu      sync.Mutex
	controlUntil   time.Time
	controlOK      bool
	controlNetwork string
	networkKey     func() string
	lookup         func(context.Context, string, string) ([]netip.Addr, error)
	tlsConfig      *tls.Config
}

var recoverySpecial = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("2001::/32"),
}

func (p *recoveryProber) addresses(ctx context.Context, h string) []netip.Addr {
	lookup := p.lookup
	if lookup == nil {
		lookup = net.DefaultResolver.LookupNetIP
	}
	ips, err := lookup(ctx, "ip", h)
	if err != nil || len(ips) == 0 || len(ips) > 32 {
		return nil
	}
	for _, ip := range ips {
		ip = ip.Unmap()
		if !zapretPublicAddress(ip) {
			return nil
		}
		for _, group := range [][]netip.Prefix{p.work, recoverySpecial} {
			for _, prefix := range group {
				if prefix.Contains(ip) {
					return nil
				}
			}
		}
	}
	return ips
}

// Only independent physical transport errors qualify. A TLS alert, client
// cancellation, DNS failure or certificate error never promotes a domain.
func recoveryTransportFailure(err error) bool {
	if err == nil {
		return false
	}
	var n net.Error
	return errors.As(err, &n) && n.Timeout() || recoverySystemError(err) || errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ENETUNREACH) || errors.Is(err, syscall.EHOSTUNREACH)
}
func (p *recoveryProber) tlsTry(ctx context.Context, d recoveryDial, host string, ip netip.Addr, head bool) error {
	if !p.allowed(host) {
		return errors.New("ineligible host")
	}
	attempt, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	conn, err := d(attempt, "tcp", net.JoinHostPort(ip.String(), "443"))
	if err != nil {
		return err
	}
	defer conn.Close()
	config := &tls.Config{MinVersion: tls.VersionTLS12}
	if p.tlsConfig != nil {
		config = p.tlsConfig.Clone()
	}
	config.ServerName = host
	tlsConn := tls.Client(conn, config)
	if err = tlsConn.HandshakeContext(attempt); err != nil || !head {
		return err
	}
	deadline, _ := attempt.Deadline()
	_ = conn.SetDeadline(deadline)
	stop := context.AfterFunc(attempt, func() { _ = conn.Close() })
	defer stop()
	req, err := http.NewRequestWithContext(attempt, http.MethodHead, "https://"+host+"/", nil)
	if err != nil {
		return err
	}
	req.Close = true
	if err = req.Write(tlsConn); err != nil {
		return err
	}
	resp, err := http.ReadResponse(bufio.NewReader(io.LimitReader(tlsConn, 8192)), req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 400 || resp.StatusCode == 401 || resp.StatusCode == 404 || resp.StatusCode == 405 {
		return nil
	}
	return fmt.Errorf("HTTP %d", resp.StatusCode)
}
func (p *recoveryProber) control(ctx context.Context) bool {
	p.controlMu.Lock()
	defer p.controlMu.Unlock()
	key := ""
	if p.networkKey != nil {
		key = p.networkKey()
	}
	if key != "" && p.controlNetwork == key && time.Now().Before(p.controlUntil) {
		return p.controlOK
	}
	const host = "example.com"
	p.controlNetwork = key
	p.controlOK = false
	for _, ip := range p.addresses(ctx, host) {
		if p.tlsTry(ctx, p.direct, host, ip, true) == nil {
			p.controlOK = true
			break
		}
		if ctx.Err() != nil {
			break
		}
	}
	if ctx.Err() == nil && (p.networkKey == nil || key == p.networkKey()) {
		p.controlUntil = time.Now().Add(30 * time.Second)
	} else {
		p.controlUntil = time.Time{}
	}
	return p.controlOK
}
func (p *recoveryProber) compare(ctx context.Context, host string, repeated bool) recoveryResult {
	if !p.allowed(host) {
		return inconclusiveRecovery
	}
	ips := p.addresses(ctx, host)
	// Avoid broad conclusions about a multi-address CDN when the entire
	// address set cannot be compared inside the bounded probe budget.
	if len(ips) == 0 || len(ips) > 8 {
		return inconclusiveRecovery
	}
	results := make(chan error, len(ips))
	addresses := make(chan netip.Addr, len(ips))
	for _, ip := range ips {
		addresses <- ip
	}
	close(addresses)
	directCtx, cancel := context.WithCancel(ctx)
	var workers sync.WaitGroup
	defer func() { cancel(); workers.Wait() }()
	for range min(2, len(ips)) {
		workers.Go(func() {
			for ip := range addresses {
				if directCtx.Err() != nil {
					return
				}
				results <- p.tlsTry(directCtx, p.direct, host, ip, false)
			}
		})
	}
	uncertain, reachable := false, false
	for range ips {
		var err error
		select {
		case <-ctx.Done():
			return inconclusiveRecovery
		case err = <-results:
		}
		if err == nil {
			if !repeated {
				return directRecovery
			}
			// A fresh handshake can succeed between transport failures. Finish
			// examining the address set so a certificate error still vetoes us.
			reachable = true
			continue
		}
		if !recoveryTransportFailure(err) {
			uncertain = true
		}
	}
	if uncertain || !p.control(ctx) {
		return inconclusiveRecovery
	}
	for _, ip := range ips {
		if ctx.Err() != nil {
			break
		}
		if p.tlsTry(ctx, p.vpn, host, ip, true) == nil {
			if reachable {
				return intermittentRecovery
			}
			return vpnRecovery
		}
	}
	return inconclusiveRecovery
}

func (r *routeRecovery) event(line string) bool {
	if !strings.HasPrefix(line, "@dropo-route ") {
		return false
	}
	if r != nil {
		fields := strings.Fields(line)
		if len(fields) == 4 && fields[1] == r.token {
			r.signal(fields[2], fields[3], false)
		}
	}
	return true
}
func (r *routeRecovery) monitor() {
	changes, stop := recoveryNetworkChanges()
	defer stop()
	for {
		wait := time.Minute
		r.mu.Lock()
		for _, t := range r.history[r.network] {
			if remaining := t.Add(recoveryHard).Sub(r.now()); remaining < wait {
				wait = remaining
			}
		}
		for _, t := range r.intermittent {
			if remaining := t.Add(recoveryIntermittentTTL).Sub(r.now()); remaining < wait {
				wait = remaining
			}
		}
		r.mu.Unlock()
		timer := time.NewTimer(max(time.Millisecond, wait))
		networkEvent := false
		select {
		case <-r.ctx.Done():
			timer.Stop()
			return
		case <-changes:
			networkEvent = true
		case <-timer.C:
		}
		timer.Stop()
		r.refreshNetwork(networkEvent)
	}
}
func recoveryFailure(err error) map[string]any {
	return map[string]any{"success": false, "error": fmt.Sprint(err)}
}
