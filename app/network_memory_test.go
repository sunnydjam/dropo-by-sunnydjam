package main

import (
	"context"
	traffic "dropo/trafficorchestrator"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestNetworkMemoryFreshnessBoundaries(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		confirmed time.Time
		want      bool
	}{
		{time.Time{}, false}, {now.Add(time.Nanosecond), false},
		{now.Add(-routeProbeCacheTTL), false}, {now.Add(-routeProbeCacheTTL + time.Nanosecond), true},
		{now, true},
	} {
		if got := validRouteMemoryTime(tc.confirmed, now); got != tc.want {
			t.Fatalf("%v: got %v", tc.confirmed, got)
		}
	}
	cache := routeProbeCacheFile{Network: "old-network", UpdatedAt: now, StrategiesVersion: serviceStrategiesVersion()}
	if routeProbeCacheFresh(&cache) {
		t.Fatal("foreign network accepted")
	}
	cache.Network = ""
	if routeProbeCacheFresh(&cache) {
		t.Fatal("unidentified network accepted")
	}
	cache.Network = vpnSourceNetworkKey()
	cache.StrategiesVersion--
	if routeProbeCacheFresh(&cache) {
		t.Fatal("changed strategies accepted")
	}
	a := newServiceEngineTestApp(t)
	if results := a.usableCachedRouteProbeResults([]routeProbeServiceResult{{MethodTag: "direct", Success: false}}, nil); len(results) != 0 {
		t.Fatal("failed probe reused")
	}
}

func TestNetworkMemoryCannotRenewOtherServiceOrRebindOldSession(t *testing.T) {
	app := newServiceEngineTestApp(t)
	netID := vpnSourceNetworkKey()
	if netID == "" {
		t.Skip("persisted strategy fixture requires an identifiable physical network")
	}
	now := time.Now()
	file := freeAccessStrategyFile{Version: freeAccessStrategyVersion, Network: netID, StrategiesVersion: serviceStrategiesVersion(), UpdatedAt: now,
		Services: []freeAccessStrategySelection{{Tag: "youtube", MethodTag: FreeAccessMethodVPN, Confirmed: now.Add(-2 * routeProbeCacheTTL)}}}
	data, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(app.freeAccessStrategyPath(), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err = app.mergeFreeAccessStrategySelection(routeProbeServiceResult{Tag: "discord", MethodTag: FreeAccessMethodVPN, Success: true}); err != nil {
		t.Fatal(err)
	}
	saved, err := app.loadFreeAccessStrategies()
	if err != nil || saved["youtube"].Tag != "" || saved["discord"].Tag != "discord" {
		t.Fatalf("merge renewed another observation: %v %v", saved, err)
	}
	previous := "different-physical-network"
	app.cacheServiceMethod(previous, "youtube", FreeAccessMethodVPN, "old-session")
	if len(app.loadServiceStrategyCache()) != 0 {
		t.Fatal("strategy recorded against a network where it was never tested")
	}
	app.cacheServiceMethod(netID, "youtube", FreeAccessMethodVPN, "new-network-probe")
	if app.loadServiceStrategyCache()["youtube"].NetworkFingerprint != netID {
		t.Fatal("fresh observation in the same VPN session was lost")
	}
}

func TestNetworkMemorySettingsReadOnlyAndRecoveryPersistence(t *testing.T) {
	a := newServiceEngineTestApp(t)
	dir := a.storage.GetResourcesPath()
	r, err := newRouteRecovery(dir, "test", true, func() string { return "test-net" }, func(string) bool { return true }, nil, func(s string) { t.Log(s) })
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	a.recovery.Store(r)
	now := time.Now().UTC()
	r.history["test-net"] = map[string]time.Time{"learned.example": now, "future.example": now.Add(time.Hour), "old.example": now.Add(-recoveryHard)}
	r.history["office"] = map[string]time.Time{"office.example": now}
	view := a.NetworkMemory()
	items, ok := view["items"].([]recoveryEntry)
	if view["success"] != true || !ok || len(items) != 1 || items[0].Host != "learned.example" || !items[0].Expires.Equal(now.Add(recoveryHard)) {
		t.Fatalf("memory view: %+v", view)
	}
	if len(view["limits"].(map[string]int)) == 0 {
		t.Fatal("settings missing effective limits")
	}
	if err := r.setEnabled(false); err != nil {
		t.Fatal(err)
	}
	if len(learnedHosts(r)) != 0 {
		t.Fatal("disabled rule still active")
	}
	r.now = func() time.Time { return now.Add(recoveryHard) }
	if err := r.setEnabled(true); err != nil {
		t.Fatal(err)
	}
	if len(learnedHosts(r)) != 0 {
		t.Fatal("re-enabled expired rule")
	}
	if result := a.EditRecoveredRoute("unknown.example", "remove", r.viewID); result["success"] != false || len(r.cooldown) != 0 {
		t.Fatal("unknown host allocated cooldown")
	}
	// A failed atomic history write is retried even without another discovery.
	r.history["test-net"] = map[string]time.Time{"retry.example": r.now()}
	historyFile := filepath.Join(dir, "recovery-history.json")
	if err = os.Remove(historyFile); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err = os.Mkdir(historyFile, 0700); err != nil {
		t.Fatal(err)
	}
	if r.save() == nil || !r.dirty {
		t.Fatal("save failure marked clean")
	}
	if err = os.Remove(historyFile); err != nil {
		t.Fatal(err)
	}
	r.refreshNetwork()
	h, err := readRecoveryHistory(dir)
	if err != nil || r.dirty || h["test-net"]["retry.example"].IsZero() {
		t.Fatalf("failed write not recovered: %v", err)
	}
	payload, _ := json.Marshal(h)
	if err = os.WriteFile(historyFile, append(payload, []byte("{}")...), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = readRecoveryHistory(dir); err == nil {
		t.Fatal("accepted trailing corruption")
	}
}

func TestRecoveryActionsUseTheDisplayedNetworkAndProtectOffline(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows routing UI")
	}
	a := newServiceEngineTestApp(t)
	netID := "home"
	r, err := newRouteRecovery(a.storage.GetResourcesPath(), "unit", false, func() string { return netID }, func(string) bool { return true }, nil, func(s string) { t.Log(s) })
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	a.recovery.Store(r)
	const h = "shared.example.org"
	for _, n := range []string{"home", "office"} {
		r.history[n] = map[string]time.Time{h: time.Now(), n + ".example.org": time.Now()}
	}
	view := a.RouteRecoverySettings()["networkView"].(string)
	netID = "office"
	if result := a.SetRouteRecovery(true); result["success"] != true {
		t.Fatal(result)
	}
	if !slices.Equal(learnedHosts(r), []string{"office.example.org", h}) {
		t.Fatal("applied previous network rules")
	}
	for _, action := range []string{"check", "remove", "keep"} {
		if out := a.EditRecoveredRoute(h, action, view); out["success"] != false {
			t.Fatalf("accepted old %s: %v", action, out)
		}
	}
	current := a.RouteRecoverySettings()["networkView"].(string)
	if out := a.EditRecoveredRoute(h, "keep", current); out["success"] != true {
		t.Fatal(out)
	}
	if r.history["home"][h].IsZero() || !r.history["office"][h].IsZero() {
		t.Fatal("wrong network edited")
	}
	settings := a.storage.GetAppSettings()
	if !hostInCustomVPNList(h, settings.CustomVPNServices) || slices.Contains(settings.PersonalAddresses, h) {
		t.Fatal("promoted route missing offline protection")
	}
	raw, err := os.ReadFile(customVPNRuleSetPath(a.storage.GetResourcesPath()))
	if err != nil || !strings.Contains(string(raw), h) {
		t.Fatalf("offline router rules: %s %v", raw, err)
	}
	netID = ""
	unknown := a.RouteRecoverySettings()["networkView"].(string)
	r.history[""] = map[string]time.Time{h: time.Now()}
	r.refreshNetwork(true)
	r.history[""] = map[string]time.Time{h: time.Now()}
	if out := a.EditRecoveredRoute(h, "remove", unknown); out["success"] != false {
		t.Fatal("accepted previous unidentified network")
	}
}

func TestNativeTrialCannotCommitOrRollbackAcrossSessionOrRevision(t *testing.T) {
	a := newServiceEngineTestApp(t)
	a.trafficEngine = NewNativeTrafficManager(t.TempDir(), nil)
	a.isRunning = true
	a.resetRouteStrategySession()
	session := a.currentRouteStrategySession()
	parent := a.routeStrategyCtx
	c := &nativeTrialController{app: a, session: session, network: vpnSourceNetworkKey(), revision: 3}
	tp := &nativePlanTrial{controller: c}
	a.trafficEngine.engine = new(traffic.Engine)
	a.trafficEngine.plan.Revision = 4
	if err := tp.Commit(); !errors.Is(err, errRouteStrategySessionExpired) {
		t.Fatalf("newer revision overwritten: %v", err)
	}
	if err := tp.Rollback(); !errors.Is(err, errRouteStrategySessionExpired) {
		t.Fatalf("rollback on newer revision: %v", err)
	}
	a.invalidateRouteStrategySession()
	if parent.Err() != context.Canceled {
		t.Fatal("pending probes survived session invalidation")
	}
	a.trafficEngine.engine = nil
	if err := tp.Rollback(); !errors.Is(err, errRouteStrategySessionExpired) {
		t.Fatalf("rollback reached stopped engine: %v", err)
	}
	a.resetRouteStrategySession()
	if _, err := c.BeginTrial(context.Background(), "discord", traffic.TrafficStrategy{}); !errors.Is(err, errRouteStrategySessionExpired) {
		t.Fatalf("old trial entered new session: %v", err)
	}
}
