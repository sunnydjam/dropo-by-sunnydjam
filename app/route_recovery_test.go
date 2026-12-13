package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/net/proxy"
)

func waitRecovery(t *testing.T, f func() bool) {
	t.Helper()
	until := time.Now().Add(5 * time.Second)
	for !f() {
		if time.Now().After(until) {
			t.Fatal("timed out waiting for recovery")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
func learnedHosts(r *routeRecovery) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.published)
}

func TestRecoverySeparateFailureBursts(t *testing.T) {
	now := time.Now()
	f := recoveryFailures{}.observe(now)
	for range 10 {
		f = f.observe(now.Add(time.Second))
	}
	if f.repeated(now.Add(time.Second)) {
		t.Fatal("one error burst counted as recurring failures")
	}
	f = f.observe(now.Add(2 * time.Minute)).observe(now.Add(recoveryFailureWindow))
	if !f.repeated(now.Add(recoveryFailureWindow)) || f.repeated(now.Add(recoveryFailureWindow+time.Second)) {
		t.Fatal("incorrect rolling window")
	}
	if f.observe(now).repeated(now) {
		t.Fatal("observations survived a clock rollback")
	}
}

func TestRecoveryIntermittentFailurePolicy(t *testing.T) {
	const host = "asset.example.org"
	a := newServiceEngineTestApp(t)
	dir := a.storage.GetResourcesPath()
	var network atomic.Value
	network.Store("home")
	var clock atomic.Int64
	clock.Store(time.Now().Unix())
	result := make(chan recoveryResult, 1)
	repeat := make(chan bool, 1)
	probe := func(ctx context.Context, h string, repeated bool) recoveryResult {
		repeat <- repeated
		select {
		case x := <-result:
			return x
		case <-ctx.Done():
			return inconclusiveRecovery
		}
	}
	r, err := newRouteRecovery(dir, "token", true, func() string { return network.Load().(string) }, validRecoveryHost, probe, func(s string) { t.Error(s) })
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	a.recovery.Store(r)
	r.now = func() time.Time { return time.Unix(clock.Load(), 0) }
	r.ready.Store(true)
	checkProbe := func(want bool) {
		t.Helper()
		select {
		case got := <-repeat:
			if got != want {
				t.Fatalf("repeated = %v, want %v", got, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("comparison not started")
		}
	}
	start := func(want bool) {
		t.Helper()
		if !r.signal("fail", host, false) {
			t.Fatal("failure ignored")
		}
		checkProbe(want)
	}
	finish := func(v recoveryResult) {
		t.Helper()
		result <- v
		waitRecovery(t, func() bool { return len(r.slots) == 0 })
	}
	learn := func(v recoveryResult) {
		t.Helper()
		for i := range 3 {
			clock.Add(90)
			start(i == 2)
			if i < 2 {
				finish(directRecovery)
				if len(learnedHosts(r)) > 0 {
					t.Fatal("isolated handshake failure promoted")
				}
			}
		}
		r.signal("ok", host, false)
		finish(v)
		if !slices.Equal(learnedHosts(r), []string{host}) {
			t.Fatal("recurring failures masked by a successful connection")
		}
		view := a.RouteRecoverySettings()
		items := view["items"].([]recoveryEntry)
		if len(items) != 1 || items[0].Host != host || !items[0].Expires.Equal(r.now().Add(recoveryIntermittentTTL)) {
			t.Fatalf("wrong visible lifetime: %v", items)
		}
		if h, err := readRecoveryHistory(dir); err != nil || len(h) != 0 {
			t.Fatalf("intermittent route persisted: %v %v", h, err)
		}
		if r.signal("used", host, false) || r.signal("fail", host, false) {
			t.Fatal("old flow caused a redundant check")
		}
	}
	learn(intermittentRecovery)
	clock.Add(int64(recoveryIntermittentTTL/time.Second) - 1)
	r.refreshNetwork()
	if len(learnedHosts(r)) != 1 {
		t.Fatal("short decision expired early")
	}
	clock.Add(1)
	r.refreshNetwork()
	if len(learnedHosts(r)) != 0 {
		t.Fatal("short decision failed to expire")
	}
	learn(vpnRecovery) // concurrent successful traffic must cap even a complete probe failure
	if out := a.EditRecoveredRoute(host, "remove", r.viewID); out["success"] != true || len(learnedHosts(r)) != 0 {
		t.Fatal("could not remove intermittent route")
	}
	clock.Add(601)
	learn(intermittentRecovery)
	network.Store("office")
	r.refreshNetwork()
	network.Store("home")
	r.refreshNetwork()
	if len(learnedHosts(r)) != 0 {
		t.Fatal("intermittent route leaked across a network change")
	}
	learn(intermittentRecovery)
	if !r.signal("used", host, true) {
		t.Fatal("manual recheck did not use ordinary comparison")
	}
	checkProbe(false)
	finish(directRecovery)
	if len(learnedHosts(r)) != 0 {
		t.Fatal("manual recheck failed to restore direct")
	}
	clock.Add(90)
	start(false)
	finish(inconclusiveRecovery)
	clock.Add(int64(recoveryFailureWindow / time.Second))
	start(false)
	finish(directRecovery)
	clock.Add(90)
	start(false)
	finish(directRecovery)
}

func TestRecoveryHistoryNetworkTTLAndCancellation(t *testing.T) {
	dir := t.TempDir()
	var netID atomic.Value
	netID.Store("home")
	var clock atomic.Int64
	clock.Store(time.Now().Unix())
	results := make(chan recoveryResult, 1)
	var calls atomic.Int32
	makeController := func() *routeRecovery {
		r, err := newRouteRecovery(dir, "private", true, func() string { return netID.Load().(string) }, func(h string) bool { return h != "claude.ai" }, func(ctx context.Context, h string, repeated bool) recoveryResult {
			calls.Add(1)
			select {
			case v := <-results:
				return v
			case <-ctx.Done():
				return inconclusiveRecovery
			}
		}, func(s string) { t.Error(s) })
		if err != nil {
			t.Fatal(err)
		}
		r.now = func() time.Time { return time.Unix(clock.Load(), 0) }
		r.ready.Store(true)
		return r
	}
	r := makeController()
	defer r.close()
	const h = "assets.example.com"
	if r.signal("fail", "claude.ai", false) || r.signal("used", h, false) {
		t.Fatal("ineligible probe")
	}
	r.event("@dropo-route wrong fail " + h)
	if !r.signal("fail", h, false) || r.signal("fail", h, false) {
		t.Fatal("duplicate jobs")
	}
	results <- vpnRecovery
	waitRecovery(t, func() bool { return slices.Contains(learnedHosts(r), h) })
	for range 30 {
		if r.signal("used", h, false) {
			t.Fatal("warm hit probed")
		}
	}
	r.close()
	r = makeController()
	defer r.close()
	if !slices.Contains(learnedHosts(r), h) || calls.Load() != 1 {
		t.Fatal("persisted decision lost")
	}
	netID.Store("office")
	r.refreshNetwork()
	if len(learnedHosts(r)) != 0 {
		t.Fatal("roaming leaked decision")
	}
	netID.Store("home")
	r.refreshNetwork()
	if len(learnedHosts(r)) != 1 {
		t.Fatal("return to network lost cache")
	}
	clock.Add(int64(recoverySoft/time.Second) + 1)
	if !r.signal("used", h, false) {
		t.Fatal("soft expiry missed")
	}
	results <- directRecovery
	waitRecovery(t, func() bool { return len(learnedHosts(r)) == 0 })
	clock.Add(601)
	if !r.signal("fail", h, false) {
		t.Fatal("subsequent failure ignored")
	}
	r.signal("ok", h, false)
	waitRecovery(t, func() bool { return len(r.slots) == 0 })
	if len(learnedHosts(r)) != 0 {
		t.Fatal("success did not fence pending job")
	}
	r.signal("fail", h, false)
	results <- vpnRecovery
	waitRecovery(t, func() bool { return len(learnedHosts(r)) == 1 })
	if err := r.setEnabled(false); err != nil {
		t.Fatal(err)
	}
	if len(learnedHosts(r)) != 0 || r.signal("fail", h, false) {
		t.Fatal("opt out ignored")
	}
	r.setEnabled(true)
	clock.Add(int64(recoveryHard / time.Second))
	r.refreshNetwork()
	if len(learnedHosts(r)) != 0 {
		t.Fatal("hard expiry ignored")
	}
}
func TestRecoveryBoundedAndFenced(t *testing.T) {
	var netID atomic.Value
	netID.Store("a")
	r, err := newRouteRecovery(t.TempDir(), "t", true, func() string { return netID.Load().(string) }, validRecoveryHost, func(ctx context.Context, h string, repeated bool) recoveryResult { <-ctx.Done(); return vpnRecovery }, func(s string) { t.Log(s) })
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	r.ready.Store(true)
	if !r.signal("fail", "one.example", false) || !r.signal("fail", "two.example", false) || r.signal("fail", "three.example", false) {
		t.Fatal("concurrency ceiling")
	}
	netID.Store("b")
	r.refreshNetwork()
	waitRecovery(t, func() bool { return len(r.slots) == 0 })
	for i := 0; i < 6; i++ {
		h := fmt.Sprintf("n%d.example", i)
		if !r.signal("fail", h, false) {
			t.Fatal(i)
		}
		r.signal("ok", h, false)
		waitRecovery(t, func() bool { return len(r.slots) == 0 })
	}
	if r.signal("fail", "extra.example", false) || len(learnedHosts(r)) != 0 {
		t.Fatal("rate cap or stale generation")
	}
}

func TestRecoveryStorageLimitsAndUnknownNetwork(t *testing.T) {
	dir := t.TempDir()
	allow := func(h string) bool { return validRecoveryHost(h) }
	r, err := newRouteRecovery(dir, "token", true, func() string { return "" }, allow,
		func(context.Context, string, bool) recoveryResult { return vpnRecovery }, func(s string) { t.Error(s) })
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	r.ready.Store(true)
	const host = "assets.example.com"
	if !r.signal("fail", host, false) {
		t.Fatal("expected a session-scoped comparison")
	}
	waitRecovery(t, func() bool { return slices.Contains(learnedHosts(r), host) })
	history, err := readRecoveryHistory(dir)
	if err != nil || len(history) != 0 {
		t.Fatalf("unidentified network persisted: %v, %v", history, err)
	}
	r.refreshNetwork(true)
	if len(learnedHosts(r)) != 0 {
		t.Fatal("unidentified network survived network-change notification")
	}
	now := time.Now()
	r.mu.Lock()
	for n := range 5 {
		r.history[strconv.Itoa(n)] = map[string]time.Time{"first.example": now.Add(time.Duration(n-5) * time.Hour)}
	}
	entries := r.history["4"]
	for n := range recoveryLimit {
		entries[fmt.Sprintf("a%d.example", n)] = now
	}
	entries["expired.example"] = now.Add(-recoveryHard)
	entries["future.example"] = now.Add(time.Hour)
	changed := r.prune()
	_, oldest := r.history["0"]
	_, oldHost := entries["first.example"]
	_, expired := entries["expired.example"]
	_, future := entries["future.example"]
	r.mu.Unlock()
	if !changed || oldest || oldHost || expired || future || len(r.history) != 4 || len(entries) != recoveryLimit {
		t.Fatal("expired, invalid or excess history retained")
	}
}

func recoveryTLSFixture(t *testing.T, handler http.Handler) (recoveryDial, *tls.Config) {
	t.Helper()
	s := httptest.NewTLSServer(handler)
	t.Cleanup(s.Close)
	roots := x509.NewCertPool()
	roots.AddCert(s.Certificate())
	return func(ctx context.Context, n, addr string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, n, s.Listener.Addr().String())
	}, &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
}
func TestRecoveryDifferentialProbe(t *testing.T) {
	const host = "asset.example.com"
	for _, tc := range []struct {
		name                                         string
		status                                       int
		directErr                                    error
		control, badCert, private, blocked, secondIP bool
		repeated                                     bool
		want                                         recoveryResult
	}{
		{name: "vpn-200", status: 200, directErr: syscall.ECONNRESET, control: true, want: vpnRecovery},
		{name: "api-401", status: 401, directErr: context.DeadlineExceeded, control: true, want: vpnRecovery},
		{name: "missing-root", status: 404, directErr: syscall.ECONNRESET, control: true, want: vpnRecovery},
		{name: "direct-ok", want: directRecovery}, {name: "alternate-address-ok", directErr: syscall.ECONNRESET, secondIP: true, want: directRecovery},
		{name: "both-offline", directErr: syscall.ECONNRESET}, {name: "forbidden", status: 403, directErr: syscall.ECONNRESET, control: true},
		{name: "rate-limited", status: 429, directErr: syscall.ECONNRESET, control: true}, {name: "server-error", status: 503, directErr: syscall.ECONNRESET, control: true},
		{name: "cancelled", directErr: context.Canceled}, {name: "refused", directErr: syscall.ECONNREFUSED},
		{name: "bad-cert", badCert: true}, {name: "private-answer", private: true}, {name: "protected", blocked: true},
		{name: "intermittent-direct", repeated: true, want: intermittentRecovery},
		{name: "intermittent-one-address", repeated: true, directErr: syscall.ECONNRESET, secondIP: true, control: true, want: intermittentRecovery},
		{name: "intermittent-uncertain", repeated: true, directErr: syscall.ECONNREFUSED, secondIP: true, control: true},
		{name: "intermittent-no-control", repeated: true, directErr: syscall.ECONNRESET, secondIP: true},
		{name: "intermittent-403", repeated: true, status: 403},
		{name: "intermittent-bad-cert", repeated: true, badCert: true},
		{name: "intermittent-private", repeated: true, private: true},
		{name: "intermittent-protected", repeated: true, blocked: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var vpns, dials atomic.Int32
			dial, tlsConf := recoveryTLSFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.RequestURI() != "/" || r.Method != "HEAD" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.Header.Get("Referer") != "" {
					t.Error("unexpected probe metadata")
				}
				if r.Host == "example.com" {
					w.WriteHeader(200)
					return
				}
				if tc.status == 0 {
					w.WriteHeader(200)
				} else {
					w.WriteHeader(tc.status)
				}
			}))
			p := recoveryProber{tlsConfig: tlsConf, allowed: func(h string) bool { return !tc.blocked }, lookup: func(_ context.Context, _, name string) ([]netip.Addr, error) {
				if name == "example.com" {
					return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
				}
				ips := []netip.Addr{netip.MustParseAddr("1.1.1.1")}
				if tc.secondIP {
					ips = append(ips, netip.MustParseAddr("1.0.0.1"))
				}
				if tc.private {
					ips = append(ips, netip.MustParseAddr("100.64.0.1"))
				}
				return ips, nil
			}}
			if tc.badCert {
				p.tlsConfig = &tls.Config{RootCAs: x509.NewCertPool()}
			}
			p.direct = func(ctx context.Context, n, a string) (net.Conn, error) {
				dials.Add(1)
				if a == "8.8.8.8:443" && tc.control || a == "1.0.0.1:443" || tc.directErr == nil {
					return dial(ctx, n, a)
				}
				return nil, tc.directErr
			}
			p.vpn = func(ctx context.Context, n, a string) (net.Conn, error) { vpns.Add(1); return dial(ctx, n, a) }
			if got := p.compare(context.Background(), host, tc.repeated); got != tc.want {
				t.Fatalf("got %d want %d", got, tc.want)
			}
			if (tc.private || tc.blocked) && dials.Load() != 0 {
				t.Fatal("forbidden direct dial")
			}
			if tc.want == directRecovery && vpns.Load() != 0 {
				t.Fatal("healthy direct traffic probed VPN")
			}
		})
	}
}

// Real Windows PE, authenticated runtime events and real file watcher. All
// endpoints are loopback fixtures, including both candidate egresses.
func TestRecoveryWindowsDataplane(t *testing.T) {
	binary := os.Getenv("DROPO_TEST_SINGBOX")
	if binary == "" {
		found, _ := filepath.Glob("../dependencies/sing-box-v*/windows-amd64/sing-box-*/sing-box.exe")
		if len(found) == 0 {
			t.Skip("requires packaged sing-box")
		}
		binary = found[len(found)-1]
	}
	const host = "asset.example.com"
	for _, mode := range []RoutingMode{RoutingModeAllTraffic, RoutingModeBlockedOnly} {
		t.Run(string(mode), func(t *testing.T) {
			var impaired atomic.Bool
			var checks atomic.Int32
			endpoint, roots := recoveryTLSFixture(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Method != "HEAD" || req.RequestURI != "/" || req.Header.Get("Cookie") != "" || req.Header.Get("Authorization") != "" {
					t.Error("original request was replayed")
				}
				if req.Host == host {
					checks.Add(1)
				}
				w.WriteHeader(204)
			}))
			buildExit := func(mark string) *httptest.Server {
				return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
					c, b, e := w.(http.Hijacker).Hijack()
					if e != nil {
						return
					}
					defer c.Close()
					if mark == "D" && impaired.Load() && req.Host == host+":443" {
						c.(*net.TCPConn).SetLinger(0)
						return
					}
					fmt.Fprint(b, "HTTP/1.1 200 OK\r\n\r\n")
					b.Flush()
					if mark == "V" && req.Host == "1.1.1.1:443" {
						up, err := endpoint(context.Background(), "tcp", "")
						if err != nil {
							return
						}
						defer up.Close()
						go func() { _, _ = io.Copy(up, b) }()
						_, _ = io.Copy(c, up)
						return
					}
					for {
						if _, e := b.ReadByte(); e != nil {
							return
						}
						if _, e := io.WriteString(c, mark); e != nil {
							return
						}
					}
				}))
			}
			d, v := buildExit("D"), buildExit("V")
			defer d.Close()
			defer v.Close()
			out := []any{map[string]any{"type": "http", "tag": "direct", "server": "127.0.0.1", "server_port": d.Listener.Addr().(*net.TCPAddr).Port}, map[string]any{"type": "http", "tag": "vpn", "server": "127.0.0.1", "server_port": v.Listener.Addr().(*net.TCPAddr).Port}, map[string]any{"type": "selector", "tag": "auto-select", "outbounds": []string{"vpn"}}, map[string]any{"type": "selector", "tag": "proxy", "outbounds": []string{"auto-select"}}}
			dir := t.TempDir()
			probePort, err := findAvailableTCPPort("127.0.0.1")
			if err != nil {
				t.Fatal(err)
			}
			p := recoveryProber{tlsConfig: roots, allowed: validRecoveryHost, vpn: recoverySOCKS(probePort, "fixture", "secret"), direct: func(ctx context.Context, n, addr string) (net.Conn, error) {
				if addr == "1.1.1.1:443" && impaired.Load() {
					return nil, syscall.ECONNRESET
				}
				return endpoint(ctx, n, addr)
			}, lookup: func(ctx context.Context, _, name string) ([]netip.Addr, error) {
				if name == "example.com" {
					return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
				}
				return []netip.Addr{netip.MustParseAddr("1.1.1.1")}, nil
			}}
			r, err := newRouteRecovery(dir, "secret", true, func() string { return "lab" }, validRecoveryHost, p.compare, func(s string) { t.Error(s) }, map[string]any{"process_name": []string{"explicit-direct-fixture.exe"}})
			if err != nil {
				t.Fatal(err)
			}
			defer r.close()
			r.ready.Store(true)
			b := ConfigBuilderForStorage{filterManager: &FilterManager{filtersPath: dir}}
			route := map[string]any{}
			if mode == RoutingModeAllTraffic {
				b.applyAllTrafficMode(route)
			} else {
				b.applyBlockedOnlyMode(route, GlobalAppSettings{FreeAccessMethods: map[string]string{"youtube": FreeAccessMethodDirect}}, true)
			}
			for _, raw := range route["rules"].([]any) {
				tag, _ := raw.(map[string]any)["outbound"].(string)
				if tag != "" && !outboundTagExists(out, tag) {
					out = append(out, map[string]any{"tag": tag, "type": "selector", "outbounds": []string{"proxy"}})
				}
			}
			port, err := findAvailableTCPPort("127.0.0.1")
			if err != nil {
				t.Fatal(err)
			}
			cfg := map[string]any{"log": map[string]any{"level": "error"}, "inbounds": []any{map[string]any{"type": "socks", "tag": "client", "listen": "127.0.0.1", "listen_port": port}}, "outbounds": out, "route": route}
			if !addRecoveryRules(cfg, dir) {
				t.Fatal("recovery rules omitted")
			}
			cfg["inbounds"] = append(cfg["inbounds"].([]any), map[string]any{"type": "socks", "tag": "probe", "listen": "127.0.0.1", "listen_port": probePort, "users": []any{map[string]any{"username": "fixture", "password": "secret"}}})
			route["rules"] = append([]any{map[string]any{"inbound": []string{"probe"}, "outbound": "auto-select"}}, route["rules"].([]any)...)
			path := filepath.Join(dir, "runtime.json")
			if err = writeJSONConfig(path, cfg); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(binary, "run", "-c", path)
			cmd.Env = append(os.Environ(), "DROPO_RECOVERY_SESSION=secret")
			pipe, err := cmd.StderrPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err = cmd.Start(); err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				s := bufio.NewScanner(pipe)
				for s.Scan() {
					if !r.event(s.Text()) {
						t.Log(s.Text())
					}
				}
			}()
			defer func() { cmd.Process.Kill(); cmd.Wait(); <-done }()
			addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
			if err = waitForTCPPort("127.0.0.1", port, 4*time.Second); err != nil {
				t.Fatal(err)
			}
			dial, _ := proxy.SOCKS5("tcp", addr, nil, &net.Dialer{Timeout: time.Second})
			open := func(h string) (net.Conn, error) { return dial.Dial("tcp", net.JoinHostPort(h, "443")) }
			ping := func(c net.Conn) string {
				c.SetDeadline(time.Now().Add(time.Second))
				if _, err := c.Write([]byte("x")); err != nil {
					return ""
				}
				var b [1]byte
				_, err := io.ReadFull(c, b[:])
				if err != nil {
					return ""
				}
				return string(b[:])
			}
			exit := func(h string) string {
				c, e := open(h)
				if e != nil {
					return ""
				}
				defer c.Close()
				return ping(c)
			}
			old, e := open(host)
			if e != nil {
				t.Fatal(e)
			}
			defer old.Close()
			if ping(old) != "D" {
				t.Fatal("ordinary domain did not start direct")
			}
			impaired.Store(true)
			_ = exit(host)
			waitRecovery(t, func() bool { return slices.Contains(learnedHosts(r), host) })
			waitRecovery(t, func() bool { return exit(host) == "V" })
			if checks.Load() != 1 {
				t.Fatalf("VPN probes: %d", checks.Load())
			}
			if ping(old) != "D" || exit("sibling.example.com") != "D" || exit("child."+host) != "D" || exit("api.anthropic.com") != "V" {
				t.Fatal("route isolation failed")
			}
			impaired.Store(false)
			if !r.signal("used", host, true) {
				t.Fatal("manual recheck rejected")
			}
			waitRecovery(t, func() bool { return exit(host) == "D" })
			// Replay independent transport failure events while every physical
			// handshake passes. The real runtime should reload just this domain.
			var clock atomic.Int64
			clock.Store(time.Now().Unix())
			r.mu.Lock()
			r.now = func() time.Time { return time.Unix(clock.Load(), 0) }
			r.mu.Unlock()
			for i := range 3 {
				clock.Add(90)
				r.event("@dropo-route secret fail " + host)
				waitRecovery(t, func() bool { return len(r.slots) == 0 })
				if i < 2 && len(learnedHosts(r)) > 0 {
					t.Fatal("switched after an isolated failure")
				}
			}
			waitRecovery(t, func() bool { return exit(host) == "V" })
			if checks.Load() != 2 || ping(old) != "D" || exit("sibling.example.com") != "D" {
				t.Fatal("intermittent route disrupted a live flow or a sibling")
			}
			clock.Add(int64(recoveryIntermittentTTL / time.Second))
			r.refreshNetwork()
			waitRecovery(t, func() bool { return exit(host) == "D" })
		})
	}
}
