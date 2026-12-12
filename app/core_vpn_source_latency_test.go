package main

import (
	"context"
	"dropocore/ownedprofile"
	"dropocore/sourceplan"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestVPNSourceLatencyRankingStableAndFailSafe(t *testing.T) {
	tags := []string{"slow", "unknown", "fast", "tie", "failed"}
	got := rankVPNSourceLatencies(tags, map[string]int{"slow": 90, "fast": 20, "tie": 20, "failed": -1})
	if !reflect.DeepEqual(got, []string{"fast", "tie", "slow", "unknown", "failed"}) {
		t.Fatalf("ranking = %v", got)
	}
	if tags[0] != "slow" {
		t.Fatal("ranking mutated saved source priority")
	}
}

func TestWindowsManagedMethodsRankOnceAndStayOnNextWorkingRoute(t *testing.T) {
	var xhttpFailed atomic.Bool
	a, ctx, generation := newVPNResponseTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		switch {
		case strings.Contains(r.URL.Path, "xhttp"):
			if xhttpFailed.Load() {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			time.Sleep(30 * time.Millisecond)
			fmt.Fprint(w, `{"delay":10}`)
		case strings.Contains(r.URL.Path, "tcp"):
			fmt.Fprint(w, `{"delay":30}`)
		default:
			fmt.Fprint(w, `{"delay":60}`)
		}
	})
	routes := []VPNSource{
		{ID: "hy2", PublicCatalogID: ownedprofile.Free, URI: ownedReserveFixture, SelectedNodeID: "hy2"},
		{ID: "xhttp", PublicCatalogID: ownedprofile.Free + ownedprofile.MainSuffix, URI: ownedReserveFixture, SelectedNodeID: "xhttp"},
		{ID: "tcp", PublicCatalogID: ownedprofile.Free + ownedprofile.ExtraSuffix, URI: ownedReserveFixture, SelectedNodeID: "tcp"},
	}
	var outbounds []interface{}
	for _, route := range routes {
		outbounds = append(outbounds, map[string]interface{}{"tag": "vpn-source-" + route.ID, "type": "socks"})
	}
	if err := a.storage.UpdateProfileVPNSources(1, routes, nil, true); err != nil {
		t.Fatal(err)
	}
	if err := a.storage.UpdateProfileConfig(1, map[string]interface{}{"outbounds": outbounds}); err != nil {
		t.Fatal(err)
	}
	a.vpnSourceHealth = make(map[string]vpnSourceHealthState)
	a.selectInitialVPNSource(ctx, generation)
	if want := []string{"vpn-source-xhttp", "vpn-source-tcp", "vpn-source-hy2"}; !reflect.DeepEqual(a.sessionVPNSourceTags(), want) || a.activeVPNSource() != want[0] {
		t.Fatalf("initial route %q, queue %v", a.activeVPNSource(), a.sessionVPNSourceTags())
	}
	xhttpFailed.Store(true)
	a.checkActiveVPNSource(ctx, generation)
	a.checkActiveVPNSource(ctx, generation)
	xhttpFailed.Store(false)
	a.checkActiveVPNSource(ctx, generation)
	if a.activeVPNSource() != "vpn-source-tcp" {
		t.Fatalf("healthy failover was displaced: %s", a.activeVPNSource())
	}
}

func TestWindowsManagedDirectRoutesWaitForMoscowOutage(t *testing.T) {
	var allMoscowFailed atomic.Bool
	var xhttpFailed atomic.Bool
	var directProbes atomic.Int32
	a, ctx, generation := newVPNResponseTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/connections" {
			fmt.Fprint(w, `{"connections":[]}`)
			return
		}
		if r.Method == http.MethodPut {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if strings.Contains(r.URL.Path, "moscow") {
			if allMoscowFailed.Load() || (strings.Contains(r.URL.Path, "xhttp") && xhttpFailed.Load()) {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			if strings.Contains(r.URL.Path, "xhttp") {
				fmt.Fprint(w, `{"delay":20}`)
				return
			}
			fmt.Fprint(w, `{"delay":40}`)
			return
		}
		directProbes.Add(1)
		fmt.Fprint(w, `{"delay":5}`)
	})
	routes := []VPNSource{{ID: "direct", Name: ownedprofile.RegionName(ownedprofile.Free), PublicCatalogID: ownedprofile.Free, URI: ownedReserveFixture, SelectedNodeID: "direct"}}
	for _, method := range []string{ownedprofile.XHTTP, ownedprofile.Reality, ownedprofile.Hysteria} {
		id := ownedprofile.MoscowCandidateID(ownedprofile.Free, method)
		routes = append(routes, VPNSource{ID: id, PublicCatalogID: id, URI: ownedReserveFixture, SelectedNodeID: id})
	}
	var outbounds []interface{}
	for _, route := range routes {
		outbounds = append(outbounds, map[string]interface{}{"tag": "vpn-source-" + route.ID, "type": "socks"})
	}
	if err := a.storage.UpdateProfileVPNSources(1, routes, nil, true); err != nil {
		t.Fatal(err)
	}
	if err := a.storage.UpdateProfileConfig(1, map[string]interface{}{"outbounds": outbounds}); err != nil {
		t.Fatal(err)
	}
	a.vpnSourceHealth = make(map[string]vpnSourceHealthState)
	a.selectInitialVPNSource(ctx, generation)
	if a.activeVPNSource() != "vpn-source-"+ownedprofile.MoscowCandidateID(ownedprofile.Free, ownedprofile.XHTTP) || directProbes.Load() != 0 {
		t.Fatalf("initial route %s, direct probes %d", a.activeVPNSource(), directProbes.Load())
	}
	checkOutage := func() {
		for i := 0; i < vpnSourceFailureThreshold; i++ {
			a.checkActiveVPNSource(ctx, generation)
		}
	}
	xhttpFailed.Store(true)
	checkOutage()
	if !strings.Contains(a.activeVPNSource(), "moscow") || directProbes.Load() != 0 {
		t.Fatalf("skipped the healthy Moscow alternatives: %s", a.activeVPNSource())
	}
	allMoscowFailed.Store(true)
	checkOutage()
	if a.activeVPNSource() != "vpn-source-direct" || directProbes.Load() == 0 {
		t.Fatalf("complete Moscow outage did not promote direct: %s, direct probes %d", a.activeVPNSource(), directProbes.Load())
	}
	allMoscowFailed.Store(false)
	xhttpFailed.Store(false)
	a.checkActiveVPNSource(ctx, generation)
	if a.activeVPNSource() != "vpn-source-direct" {
		t.Fatal("healthy direct fallback was displaced")
	}
}

func TestVPNSourceLatencyMigrationPreservesExistingPriority(t *testing.T) {
	legacy := ProfileData{VPNSources: []VPNSource{{ID: "first"}, {ID: "second"}}}
	normalizeProfileVPNSources(&legacy)
	if legacy.VPNSourceSelectionMode != "priority" {
		t.Fatal("legacy priority silently replaced")
	}
	legacy.VPNSourceSelectionMode = "latency"
	normalizeProfileVPNSources(&legacy)
	if legacy.VPNSourceSelectionMode != "latency" {
		t.Fatal("explicit auto preference lost")
	}
	fresh := ProfileData{}
	normalizeProfileVPNSources(&fresh)
	if fresh.VPNSourceSelectionMode != "latency" {
		t.Fatal("new profile must choose by latency")
	}
}

func TestVPNSourceLatencyProbeConcurrencyIsBounded(t *testing.T) {
	var inFlight, peak atomic.Int32
	entered := make(chan struct{}, 12)
	release := make(chan struct{})
	a, ctx, generation := newVPNResponseTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		n := inFlight.Add(1)
		defer inFlight.Add(-1)
		for {
			old := peak.Load()
			if n <= old || peak.CompareAndSwap(old, n) {
				break
			}
		}
		entered <- struct{}{}
		<-release
		fmt.Fprint(w, `{"delay":30}`)
	})
	var sources []VPNSource
	var outbounds []interface{}
	for i := 0; i < 9; i++ {
		id := fmt.Sprintf("source-%d", i)
		sources = append(sources, VPNSource{ID: id, SelectedNodeID: id})
		outbounds = append(outbounds, map[string]interface{}{"tag": "vpn-source-" + id, "type": "socks"})
	}
	if err := a.storage.UpdateProfileVPNSources(1, sources, nil, false); err != nil {
		t.Fatal(err)
	}
	if err := a.storage.UpdateProfileConfig(1, map[string]interface{}{"outbounds": outbounds}); err != nil {
		t.Fatal(err)
	}
	a.vpnSourceHealth = make(map[string]vpnSourceHealthState)
	done := make(chan struct{})
	go func() { a.selectInitialVPNSource(ctx, generation); close(done) }()
	for i := 0; i < vpnSourceProbeWorkers; i++ {
		<-entered
	}
	close(release)
	<-done
	if peak.Load() > vpnSourceProbeWorkers || peak.Load() < 2 {
		t.Fatalf("probe concurrency = %d", peak.Load())
	}
}

func TestVPNSourceLatencySelectionMeasuresOnlyIndependentSources(t *testing.T) {
	var mu sync.Mutex
	var probes, switches []string
	a, ctx, generation := newVPNResponseTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut && strings.Contains(r.URL.Path, "alpha") {
			time.Sleep(80 * time.Millisecond)
		}
		mu.Lock()
		defer mu.Unlock()
		if r.Method == http.MethodPut {
			var body struct {
				Name string `json:"name"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			switches = append(switches, body.Name)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		probes = append(probes, r.URL.Path)
		if strings.Contains(r.URL.Path, "alpha") {
			fmt.Fprint(w, `{"delay":180}`)
		} else {
			fmt.Fprint(w, `{"delay":30}`)
		}
	})
	a.vpnSourceHealth = make(map[string]vpnSourceHealthState)
	a.selectInitialVPNSource(ctx, generation)
	if a.activeVPNSource() != "vpn-source-beta" {
		t.Fatalf("selected %s", a.activeVPNSource())
	}
	if got := a.sessionVPNSourceTags(); !reflect.DeepEqual(got, []string{"vpn-source-beta", "vpn-source-alpha"}) {
		t.Fatalf("fallback chain = %v", got)
	}
	if got := a.configuredVPNSourceTags(); got[0] != "vpn-source-alpha" {
		t.Fatal("automatic selection rewrote saved order")
	}
	// A healthy session is not switched back to the slower configured first
	// source, even after the usual preferred-source recovery cooldown.
	a.checkActiveVPNSource(ctx, generation)
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(switches, []string{"vpn-source-beta"}) {
		t.Fatalf("unexpected switches %v", switches)
	}
	for _, path := range probes {
		if path != "/proxies/vpn-source-alpha/delay" && path != "/proxies/vpn-source-beta/delay" {
			t.Fatalf("probed a sibling or an unrelated selector: %s", path)
		}
	}
}

func TestVPNSourceLatencySelectionHonorsManualChoiceDuringProbe(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	var writes atomic.Int32
	a, ctx, generation := newVPNResponseTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			writes.Add(1)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		once.Do(func() { close(entered) })
		<-release
		fmt.Fprint(w, `{"delay":20}`)
	})
	a.vpnSourceHealth = make(map[string]vpnSourceHealthState)
	done := make(chan struct{})
	go func() { a.selectInitialVPNSource(ctx, generation); close(done) }()
	<-entered
	if result := a.SelectVPNSource("alpha"); result["success"] != true {
		t.Fatalf("manual selection failed: %v", result)
	}
	close(release)
	<-done
	if writes.Load() != 1 || a.activeVPNSource() != "vpn-source-alpha" {
		t.Fatal("automatic comparison overrode manual selection")
	}
}

func TestVPNSourceLatencySelectionStopCancelsProbes(t *testing.T) {
	entered := make(chan struct{})
	var once sync.Once
	var writes atomic.Int32
	a, ctx, generation := newVPNResponseTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			writes.Add(1)
			return
		}
		once.Do(func() { close(entered) })
		<-r.Context().Done()
	})
	a.vpnSourceHealth = make(map[string]vpnSourceHealthState)
	done := make(chan struct{})
	go func() { a.selectInitialVPNSource(ctx, generation); close(done) }()
	<-entered
	a.stopVPNSourceMonitor()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("comparison did not cancel with its VPN session")
	}
	if writes.Load() != 0 || a.activeVPNSource() != "" {
		t.Fatal("stale comparison changed a stopped session")
	}
}

func TestVPNSourceLatencyManualPriorityPersistsAndSkipsComparison(t *testing.T) {
	var probes atomic.Int32
	a, ctx, generation := newVPNResponseTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		probes.Add(1)
		fmt.Fprint(w, `{"delay":180}`)
	})
	p, _ := a.storage.GetActiveProfile()
	if err := a.storage.UpdateProfileVPNSources(p.ID, p.VPNSources, nil, true); err != nil {
		t.Fatal(err)
	}
	if err := a.storage.Load(); err != nil {
		t.Fatal(err)
	}
	a.vpnSourceHealth = make(map[string]vpnSourceHealthState)
	a.selectInitialVPNSource(ctx, generation)
	if probes.Load() != 1 || a.activeVPNSource() != "vpn-source-alpha" || a.automaticVPNSourceSelection() {
		t.Fatal("manual priority was replaced by latency selection")
	}
	// A subscription refresh must retain the preference when no policy was supplied.
	if err := a.storage.UpdateProfileVPNSources(p.ID, p.VPNSources, nil); err != nil {
		t.Fatal(err)
	}
	if a.automaticVPNSourceSelection() {
		t.Fatal("refresh reset manual preference")
	}
	if err := a.storage.UpdateProfileVPNSources(p.ID, p.VPNSources, nil, false); err != nil {
		t.Fatal(err)
	}
	if !a.automaticVPNSourceSelection() {
		t.Fatal("automatic selection was not restored")
	}
}

func TestVPNSourceLatencyFailedAndCancelledChecksNeverWin(t *testing.T) {
	a, ctx, generation := newVPNResponseTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if strings.Contains(r.URL.Path, "alpha") {
			fmt.Fprint(w, `{"delay":0}`)
			return
		}
		fmt.Fprint(w, `{"delay":85}`)
	})
	a.vpnSourceHealth = make(map[string]vpnSourceHealthState)
	a.selectInitialVPNSource(ctx, generation)
	if a.activeVPNSource() != "vpn-source-beta" {
		t.Fatal("failed sample won latency selection")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	a.selectInitialVPNSource(cancelled, generation)
	if a.activeVPNSource() != "vpn-source-beta" {
		t.Fatal("cancelled comparison changed selection")
	}
}

func TestVPNSourceLatencyFailureUsesIndependentFallback(t *testing.T) {
	var betaFailed atomic.Bool
	a, ctx, generation := newVPNResponseTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if strings.Contains(r.URL.Path, "beta") {
			if betaFailed.Load() {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			fmt.Fprint(w, `{"delay":20}`)
		} else {
			time.Sleep(50 * time.Millisecond)
			fmt.Fprint(w, `{"delay":100}`)
		}
	})
	a.vpnSourceHealth = make(map[string]vpnSourceHealthState)
	a.selectInitialVPNSource(ctx, generation)
	betaFailed.Store(true)
	a.checkActiveVPNSource(ctx, generation)
	if a.activeVPNSource() != "vpn-source-beta" {
		t.Fatal("one transient failure replaced active source")
	}
	a.checkActiveVPNSource(ctx, generation)
	if a.activeVPNSource() != "vpn-source-alpha" {
		t.Fatal("failed source did not advance to independent fallback")
	}
}

func TestPreferredIngressFallbackIsVerifiedAndPreservesPriority(t *testing.T) {
	var failedProbes atomic.Int32
	a, ctx, generation := newVPNResponseTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if strings.Contains(r.URL.Path, "alpha") {
			failedProbes.Add(1)
			w.WriteHeader(http.StatusGatewayTimeout)
			return
		}
		fmt.Fprint(w, `{"delay":57}`)
	})
	p, _ := a.storage.GetActiveProfile()
	if err := a.storage.UpdateProfileVPNSources(p.ID, p.VPNSources, nil, true); err != nil {
		t.Fatal(err)
	}
	a.vpnSourceHealth = make(map[string]vpnSourceHealthState)
	a.selectInitialVPNSource(ctx, generation)
	list := a.GetVPNSources()
	views := list["sources"].([]map[string]interface{})
	if failedProbes.Load() != 2 || list["autoSelect"] != false || list["activeSource"] != "vpn-source-beta" || views[0]["id"] != "alpha" || views[0]["active"] != false || views[1]["active"] != true {
		t.Fatalf("preferred source, verified fallback or number of probes incorrect: %v; probes=%d", list, failedProbes.Load())
	}
	a.activateVPNSource("vpn-source-alpha", true)
	if list = a.GetVPNSources(); list["activeSource"] != "" {
		t.Fatal("unverified manual selector reported as connected")
	}
}

func TestFastAutoCommitsWhileOtherSourcesStillPending(t *testing.T) {
	hold := make(chan struct{})
	released := false
	defer func() {
		if !released {
			close(hold)
		}
	}()
	selected := make(chan struct{}, 2)
	a, ctx, gen := newVPNResponseTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			w.WriteHeader(204)
			selected <- struct{}{}
			return
		}
		if strings.Contains(r.URL.Path, "alpha") {
			select {
			case <-hold:
			case <-r.Context().Done():
				return
			}
		}
		fmt.Fprint(w, `{"delay":25}`)
	})
	a.vpnSourceHealth = map[string]vpnSourceHealthState{}
	done := make(chan struct{})
	go func() { a.selectInitialVPNSource(ctx, gen); close(done) }()
	select {
	case <-selected:
	case <-time.After(2 * time.Second):
		close(hold)
		released = true
		t.Fatal("waited for losing probe")
	}
	close(hold)
	released = true
	<-done
	if a.activeVPNSource() != "vpn-source-beta" || len(selected) != 0 {
		t.Fatal("background comparison changed a healthy session")
	}
}

func TestManagedOfflineWaitsOnlyAfterKnownNetwork(t *testing.T) {
	a := &App{managedPlan: sourceplan.New(nil), vpnSourceMonitorGeneration: 3}
	for _, entry := range []struct {
		network string
		offline bool
	}{{"", false}, {"LAN", false}, {"", true}, {"", true}, {"WiFi", false}} {
		if got := a.updateManagedNetwork(3, entry.network); got != entry.offline {
			t.Fatalf("%q: offline=%t", entry.network, got)
		}
	}
	if a.updateManagedNetwork(2, "") || a.vpnSourceOffline {
		t.Fatal("old session changed the physical network state")
	}
}

// Drive the real Windows monitor and its selector HTTP API. Free's entry is
// intentionally faster; it may only be contacted after the last Turbo route.
func TestWindowsManagedExhaustsTurboBeforeProbingFree(t *testing.T) {
	var failRegional atomic.Bool
	var freeProbes atomic.Int32
	a, ctx, gen := newVPNResponseTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPut:
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/connections":
			fmt.Fprint(w, `{"connections":[]}`)
		case strings.Contains(r.URL.Path, "turbo-entry"):
			w.WriteHeader(http.StatusBadGateway)
		case strings.Contains(r.URL.Path, "turbo-direct"):
			if failRegional.Load() {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			fmt.Fprint(w, `{"delay":50}`)
		case strings.Contains(r.URL.Path, "free-entry"):
			freeProbes.Add(1)
			fmt.Fprint(w, `{"delay":1}`)
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	paid := strings.NewReplacer("%2Ffree", "%2Fboost", "expiry=0", "expiry=4102444800").Replace(ownedReserveFixture)
	sources := []VPNSource{
		{ID: "turbo-direct", Name: ownedprofile.RegionName(ownedprofile.Boost), PublicCatalogID: ownedprofile.Boost, URI: paid, SelectedNodeID: "td"},
		{ID: "turbo-entry", PublicCatalogID: ownedprofile.MoscowCandidateID(ownedprofile.Boost, ownedprofile.XHTTP), URI: paid, SelectedNodeID: "tm"},
		{ID: "free-direct", Name: ownedprofile.RegionName(ownedprofile.Free), PublicCatalogID: ownedprofile.Free, URI: ownedReserveFixture, SelectedNodeID: "fd"},
		{ID: "free-entry", PublicCatalogID: ownedprofile.MoscowCandidateID(ownedprofile.Free, ownedprofile.XHTTP), URI: ownedReserveFixture, SelectedNodeID: "fm"},
	}
	var out []any
	for _, s := range sources {
		out = append(out, map[string]any{"type": "socks", "tag": "vpn-source-" + s.ID})
	}
	if err := a.storage.UpdateProfileVPNSources(1, sources, nil, true); err != nil {
		t.Fatal(err)
	}
	if err := a.storage.UpdateProfileConfig(1, map[string]any{"outbounds": out}); err != nil {
		t.Fatal(err)
	}
	a.vpnSourceHealth = make(map[string]vpnSourceHealthState)
	a.selectInitialVPNSource(ctx, gen)
	if a.activeVPNSource() != "vpn-source-turbo-direct" || freeProbes.Load() != 0 {
		t.Fatalf("initial selection %q, Free probes %d", a.activeVPNSource(), freeProbes.Load())
	}
	failRegional.Store(true)
	for range vpnSourceFailureThreshold {
		a.checkActiveVPNSource(ctx, gen)
	}
	if a.activeVPNSource() != "vpn-source-free-entry" || freeProbes.Load() == 0 {
		t.Fatalf("after Turbo outage %q, Free probes %d", a.activeVPNSource(), freeProbes.Load())
	}
}
