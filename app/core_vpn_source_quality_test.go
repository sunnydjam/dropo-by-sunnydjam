package main

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dropocore/sourceplan"
)

func vpnQualityFlow(id int, up, down int64) vpnTransferFlow {
	flow := vpnTransferFlow{
		ID: fmt.Sprintf("00000000-0000-4000-8000-%012d", id), Upload: up, Download: &down,
		Chains: []string{"vpn-source-alpha", "auto-select"},
	}
	flow.Metadata.Network = "tcp"
	return flow
}

func TestVPNTransferQualityWaitsForRepeatedSymptoms(t *testing.T) {
	const active = "vpn-source-alpha"
	now := time.Unix(1000, 0)
	var q vpnSourceQuality
	flows := []vpnTransferFlow{
		vpnQualityFlow(1, 150, 0), vpnQualityFlow(2, 200, 15),
		vpnQualityFlow(3, 10, 30), vpnQualityFlow(4, 10, 40),
		vpnQualityFlow(5, 50, 0), vpnQualityFlow(6, 60, 0),
		vpnQualityFlow(7, 70, 0), vpnQualityFlow(8, 80, 0),
		vpnQualityFlow(1, 150, 0),
	}
	flows[4].Chains[0] = active + "-other"
	flows[5].Chains[1] = "discord-vpn"
	flows[6].Metadata.Network = "udp"
	flows[7].Download = nil
	if q.observe(active, now, flows) != 0 || len(q.flows) != 4 {
		t.Fatal("foreign, duplicate or unverified flow counted")
	}
	flows[1].Upload++ // repeated request on an established connection
	for elapsed := trafficStatsPollInterval; elapsed <= 2*vpnTransferWait; elapsed += trafficStatsPollInterval {
		*flows[2].Download += 1 // streaming data, while the fourth socket sits idle
		got := q.observe(active, now.Add(elapsed), flows)
		want := 0
		if elapsed == vpnTransferWait+trafficStatsPollInterval {
			want = 2
		}
		if got != want {
			t.Fatalf("elapsed=%s waiting=%d, want %d", elapsed, got, want)
		}
	}
	last := q.sampled
	q.observe(active, now, nil)
	if len(q.flows) != 4 || !q.sampled.Equal(last) {
		t.Fatal("stale poll replaced current measurements")
	}
	*flows[0].Download++
	q.observe(active, last.Add(time.Second), flows)
	if !q.flows[flows[0].ID].waitingSince.IsZero() {
		t.Fatal("downstream progress did not clear the wait")
	}
	q.observe(active, q.sampled.Add(vpnTransferGap+time.Second), flows)
	if !q.flows[flows[1].ID].waitingSince.IsZero() {
		t.Fatal("a polling gap carried stale progress across the gap")
	}
	q.observe(active, q.sampled.Add(time.Second), make([]vpnTransferFlow, maxVPNTransferFlows+1))
	if len(q.flows) != 0 {
		t.Fatal("retained oversized transfer table")
	}
}

func TestVPNTransferQualityReusesStatsPollAndExpiresOnSelection(t *testing.T) {
	var requests atomic.Int32
	a, _, generation := newVPNResponseTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/connections" || r.Header.Get("Authorization") != "Bearer test-secret" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		fmt.Fprint(w, `{"uploadTotal":71,"downloadTotal":88,"connections":[{"id":"00000000-0000-4000-8000-000000000001","chains":["vpn-source-alpha","auto-select"],"metadata":{"network":"tcp"},"upload":5,"download":0}]}`)
	})
	up, down := a.fetchClashTraffic()
	if up != 71 || down != 88 || len(a.vpnSourceQuality.flows) != 1 || requests.Load() != 1 {
		t.Fatal("stats and transfer quality did not share the local poll")
	}
	started := time.Now()
	a.activateVPNSource("vpn-source-alpha", true)
	flows := []vpnTransferFlow{vpnQualityFlow(1, 50, 0), vpnQualityFlow(2, 100, 0)}
	a.observeVPNTransfers(generation, started, flows)
	a.observeVPNTransfers(generation-1, time.Now(), flows)
	if len(a.vpnSourceQuality.flows) != 0 {
		t.Fatal("stale snapshot survived selection or session change")
	}
	for elapsed := time.Second; elapsed <= vpnTransferWait+2*time.Second; elapsed += trafficStatsPollInterval {
		a.observeVPNTransfers(generation, started.Add(elapsed), flows)
	}
	if a.vpnSourceQuality.reported.IsZero() || a.vpnSourceManual != "vpn-source-alpha" ||
		a.vpnSourceRecovering || a.vpnSourceHealthKnown || len(a.vpnSourceHealth) > 0 || requests.Load() != 1 {
		t.Fatal("passive symptoms affected health, selection or network activity")
	}
	a.stopVPNSourceMonitor()
	if len(a.vpnSourceQuality.flows) != 0 {
		t.Fatal("stopped monitor kept transfer history")
	}
}

func TestVPNSourceLateFailureCannotOverrideManualChoice(t *testing.T) {
	for _, selection := range []string{"alpha", "beta"} {
		t.Run(selection, func(t *testing.T) {
			entered, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			var writes atomic.Int32
			a, ctx, generation := newVPNResponseTestApp(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPut {
					writes.Add(1)
					w.WriteHeader(http.StatusNoContent)
					return
				}
				if strings.Contains(r.URL.Path, "alpha") {
					once.Do(func() { close(entered) })
					select {
					case <-release:
					case <-r.Context().Done():
					}
					w.WriteHeader(http.StatusBadGateway)
					return
				}
				fmt.Fprint(w, `{"delay":15}`)
			})
			a.activateVPNSource("vpn-source-alpha", true)
			a.recordVPNSourceHealth("vpn-source-alpha", false, time.Now())
			done := make(chan struct{})
			go func() { a.checkActiveVPNSource(ctx, generation); close(done) }()
			select {
			case <-entered:
			case <-time.After(2 * time.Second):
				close(release)
				t.Fatal("active check did not start")
			}
			result := a.SelectVPNSource(selection)
			close(release)
			<-done
			tag := "vpn-source-" + selection
			if result["success"] != true || writes.Load() != 1 || a.activeVPNSource() != tag ||
				a.vpnSourceManual != tag || a.vpnSourceRecovering || a.vpnSourceHealthKnown ||
				a.vpnSourceHealth[tag].ConsecutiveFailures != 0 || len(a.vpnSourceObservations) != 0 {
				t.Fatalf("late response affected selection: writes=%d, active=%q, manual=%q, recovering=%t, known=%t, failures=%d, samples=%d",
					writes.Load(), a.activeVPNSource(), a.vpnSourceManual, a.vpnSourceRecovering, a.vpnSourceHealthKnown,
					a.vpnSourceHealth[tag].ConsecutiveFailures, len(a.vpnSourceObservations))
			}
		})
	}
}

func TestVPNSourceManagedFailoverPreservesExistingFlows(t *testing.T) {
	var switches atomic.Int32
	a, ctx, generation := newVPNResponseTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/proxies/auto-select" {
			t.Errorf("unexpected request during selector switch %s %s", r.Method, r.URL.Path)
		}
		switches.Add(1)
		w.WriteHeader(http.StatusNoContent)
	})
	a.managedPlan = sourceplan.New(nil)
	a.vpnSourceRecovering = true
	a.observeVPNTransfers(generation, time.Now(), []vpnTransferFlow{vpnQualityFlow(1, 100, 2000)})
	if !a.switchConfirmedSource(ctx, generation, "vpn-source-beta", true) || switches.Load() != 1 ||
		a.activeVPNSource() != "vpn-source-beta" || len(a.vpnSourceQuality.flows) != 0 {
		t.Fatal("managed failover should only update the selector and reset local samples")
	}
}

func TestVPNSourceManualFallbackRequiresTwoFreshFailures(t *testing.T) {
	var fail atomic.Bool
	var switches atomic.Int32
	a, ctx, generation := newVPNResponseTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			switches.Add(1)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if strings.Contains(r.URL.Path, "alpha") && fail.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		fmt.Fprint(w, `{"delay":42}`)
	})
	a.recordVPNSourceHealth("vpn-source-alpha", false, time.Now())
	a.activateVPNSource("vpn-source-alpha", true)
	a.checkActiveVPNSource(ctx, generation)
	if a.vpnResponseSnapshot(true, time.Now()).State != "ok" || a.vpnSourceManual != "vpn-source-alpha" {
		t.Fatal("manual source lost its own active probe")
	}
	fail.Store(true)
	a.checkActiveVPNSource(ctx, generation)
	if a.vpnSourceManual != "vpn-source-alpha" || switches.Load() != 0 {
		t.Fatal("single failure displaced the manual choice")
	}
	a.checkActiveVPNSource(ctx, generation)
	if a.vpnSourceManual != "" || !a.vpnSourceAvailable || switches.Load() != 1 || a.activeVPNSource() != "vpn-source-beta" {
		t.Fatal("confirmed failure did not move to a verified independent fallback")
	}
}

func TestVPNSourceLateFallbackCannotOverwriteManualAvailability(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	var writes atomic.Int32
	a, ctx, generation := newVPNResponseTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			writes.Add(1)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if strings.Contains(r.URL.Path, "beta") {
			once.Do(func() { close(entered) })
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}
		w.WriteHeader(http.StatusBadGateway)
	})
	a.recordVPNSourceHealth("vpn-source-alpha", false, time.Now())
	done := make(chan struct{})
	go func() { a.checkActiveVPNSource(ctx, generation); close(done) }()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("fallback check did not start")
	}
	result := a.SelectVPNSource("beta")
	close(release)
	<-done
	if result["success"] != true || writes.Load() != 1 || a.vpnSourceManual != "vpn-source-beta" ||
		a.vpnSourceHealthKnown || a.vpnSourceRecovering || len(a.vpnSourceObservations) != 0 ||
		a.vpnSourceHealth["vpn-source-beta"].ConsecutiveFailures != 0 {
		t.Fatal("a cancelled fallback published stale availability for a new selection")
	}
}
