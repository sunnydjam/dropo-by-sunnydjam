package main

import (
	"net/netip"
	"runtime"
	"testing"
	"time"

	traffic "dropo/trafficorchestrator"
)

func TestPersonalVPNBindingOverridesZapretCONNECT(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows executable binding")
	}
	app := NewApp()
	app.storage, app.initialized = NewStorage(t.TempDir()), true
	if err := app.storage.Init(); err != nil {
		t.Fatal(err)
	}
	app.signalInitDone()
	settings := app.storage.GetAppSettings()
	settings.RoutingMode = RoutingModeBlockedOnly
	if err := app.storage.UpdateAppSettings(settings); err != nil {
		t.Fatal(err)
	}
	path := `C:\Apps\Test Browser\client.exe`
	if result := app.SetApplicationBinding("", path, personalAppVPN); !apiResultSucceeded(result) {
		t.Fatal(result)
	}
	plan, err := app.buildNativeTrafficPlan(nil)
	if err != nil {
		t.Fatal(err)
	}
	plan.Services = append(plan.Services, traffic.ServiceRule{
		ID: "fixture", DisplayName: "Fixture", DomainSuffixes: []string{"video.example"}, TCPPorts: []int{443},
	})
	plan.Routes = append(plan.Routes, traffic.ServiceRoute{ServiceID: "fixture", Kind: traffic.ServiceRouteZapret})
	scope, err := compileZapretConnectScope(cloneTrafficPlan(plan))
	if err != nil {
		t.Fatal(err)
	}
	if !scope.allows("video.example", 443) || scope.allows("unrelated.example", 443) {
		t.Fatal("VPN binding changed the domains accepted by the CONNECT listener")
	}
	for _, tc := range []struct {
		owner string
		want  traffic.ServiceRouteKind
	}{
		{path, traffic.ServiceRouteVPN},
		{"c:/apps/TEST BROWSER/client.exe", traffic.ServiceRouteVPN},
		{`C:\Apps\Other Browser\client.exe`, traffic.ServiceRouteZapret},
		{"client.exe", traffic.ServiceRouteZapret},
		{"", traffic.ServiceRouteUnavailable},
	} {
		if got := scope.ownerRoute(tc.owner); got != tc.want {
			t.Errorf("CONNECT route for %q = %q, want %q", tc.owner, got, tc.want)
		}
	}
}

func TestZapretConnectScopeAllowsOnlySelectedServicesAndDirectWins(t *testing.T) {
	plan := traffic.TrafficPlan{
		Services: []traffic.ServiceRule{
			{ID: "youtube", DomainSuffixes: []string{"youtube.com", "googlevideo.com"}, TCPPorts: []int{80, 443}},
			{ID: "discord", ExactHosts: []string{"gateway.discord.gg"}, DomainSuffixes: []string{"discord.com", "discord.media"}, TCPPorts: []int{443, 2053, 2083, 2087, 2096, 8443}},
			{ID: "openai", DomainSuffixes: []string{"chatgpt.com"}, TCPPorts: []int{443}},
		},
		Routes: []traffic.ServiceRoute{
			{ServiceID: "youtube", Kind: traffic.ServiceRouteZapret},
			{ServiceID: "discord", Kind: traffic.ServiceRouteZapret},
			{ServiceID: "openai", Kind: traffic.ServiceRouteVPN},
		},
		DirectRules: []traffic.DirectRule{{ID: "steam-direct", DomainSuffixes: []string{"steamcommunity.com", "steamstatic.com"}}},
	}
	scope, err := compileZapretConnectScope(plan)
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []struct {
		host string
		port int
	}{
		{"www.youtube.com", 443}, {"rr1.googlevideo.com", 443}, {"gateway.discord.gg", 443}, {"cdn.discord.com", 2053},
	} {
		if !scope.allows(target.host, target.port) {
			t.Fatalf("selected Zapret target rejected: %s:%d", target.host, target.port)
		}
	}
	for _, target := range []struct {
		host string
		port int
	}{
		{"www.youtube.com", 8443}, {"chatgpt.com", 443}, {"store.steamcommunity.com", 443}, {"cdn.steamstatic.com", 443}, {"example.com", 443},
	} {
		if scope.allows(target.host, target.port) {
			t.Fatalf("non-Zapret/direct target accepted: %s:%d", target.host, target.port)
		}
	}
}

func TestParseConnectTargetRejectsIPAndMalformedTargets(t *testing.T) {
	host, port, target, err := parseConnectTarget("gateway.discord.gg:443")
	if err != nil || host != "gateway.discord.gg" || port != 443 || target != "gateway.discord.gg:443" {
		t.Fatalf("valid CONNECT target parsed as host=%q port=%d target=%q err=%v", host, port, target, err)
	}
	for _, value := range []string{"127.0.0.1:443", "[::1]:443", "discord.com:0", "discord.com:70000", "bad host:443"} {
		if _, _, _, err := parseConnectTarget(value); err == nil {
			t.Fatalf("unsafe CONNECT target accepted: %q", value)
		}
	}
}

func TestZapretSourcePortPoolIsBoundedAndReusable(t *testing.T) {
	pool := zapretSourcePortPool{next: zapretConnectSourcePortFirst, active: make(map[int]struct{})}
	seen := make(map[int]struct{}, zapretConnectSourcePortLast-zapretConnectSourcePortFirst+1)
	for {
		port, ok := pool.acquire()
		if !ok {
			break
		}
		if port < zapretConnectSourcePortFirst || port > zapretConnectSourcePortLast {
			t.Fatalf("source port outside scoped range: %d", port)
		}
		seen[port] = struct{}{}
	}
	if len(seen) != zapretConnectSourcePortLast-zapretConnectSourcePortFirst+1 {
		t.Fatalf("source port pool size = %d", len(seen))
	}
	pool.release(zapretConnectSourcePortFirst)
	if port, ok := pool.acquire(); !ok || port != zapretConnectSourcePortFirst {
		t.Fatalf("released source port was not reusable: port=%d ok=%t", port, ok)
	}
}

func TestZapretProxyPromotesWorkingAddressWithoutExtendingCache(t *testing.T) {
	host := "discord.com"
	first := netip.MustParseAddr("162.159.136.232")
	working := netip.MustParseAddr("162.159.128.233")
	expires := time.Now().Add(time.Minute)
	proxy := &zapretConnectProxy{resolved: map[string]zapretResolvedTarget{
		host: {addresses: []netip.Addr{first, working}, expires: expires},
	}}

	proxy.promoteResolvedAddress(host, working)
	cached := proxy.resolved[host]
	if len(cached.addresses) != 2 || cached.addresses[0] != working || cached.addresses[1] != first {
		t.Fatalf("promoted addresses = %v", cached.addresses)
	}
	if !cached.expires.Equal(expires) {
		t.Fatalf("promotion extended cache expiry from %v to %v", expires, cached.expires)
	}
}
