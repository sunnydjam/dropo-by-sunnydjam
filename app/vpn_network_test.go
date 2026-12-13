package main

import (
	"context"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestVPNNetworkDebouncesOnlyPhysicalTransitions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(context.Background())
		defer stop()
		initial, cancel := context.WithCancel(ctx)
		signals := make(chan struct{})
		events := make(chan vpnNetworkEvent)
		const wifi = "wireless/12/500"
		link := wifi
		go observeVPNNetwork(ctx, link, func() string { return link }, signals, events, cancel)
		change := func(next string) {
			link = next
			signals <- struct{}{}
			synctest.Wait()
		}
		quiet := func() {
			t.Helper()
			select {
			case <-events:
				t.Fatal("unexpected wake")
			default:
			}
		}
		receive := func(online bool) context.Context {
			t.Helper()
			synctest.Wait()
			select {
			case event := <-events:
				if event.online != online || event.probe.Err() != nil {
					t.Fatal("wrong network state or stale probe")
				}
				return event.probe
			default:
				t.Fatal("missed network change")
				return nil
			}
		}
		// Notifications caused by virtual adapters, routes and TUN churn
		// have no effect when the selected physical uplink is unchanged.
		change(wifi)
		change(wifi)
		time.Sleep(2 * vpnNetworkSettle)
		quiet()
		if initial.Err() != nil {
			t.Fatal("irrelevant event cancelled a healthy probe")
		}
		change("")
		if initial.Err() == nil {
			t.Fatal("lost uplink did not cancel its probe")
		}
		time.Sleep(vpnNetworkSettle / 2)
		change(wifi)
		time.Sleep(vpnNetworkSettle / 2)
		quiet()
		change(wifi)
		time.Sleep(vpnNetworkSettle / 2)
		resumed := receive(true)
		// Windows may reuse both the GUID and index on reconnect.
		change("wireless/12/601")
		if resumed.Err() == nil {
			t.Fatal("same-network reconnect did not retire the old probe")
		}
		time.Sleep(vpnNetworkSettle)
		receive(true)
		change("")
		time.Sleep(vpnNetworkSettle)
		receive(false)
		change("wired/9/800")
		time.Sleep(vpnNetworkSettle)
		// One more transition before the serial monitor can receive.
		synctest.Wait()
		change("wired/10/900")
		quiet()
		time.Sleep(vpnNetworkSettle)
		current := receive(true)
		stop()
		synctest.Wait()
		quiet()
		if current.Err() == nil {
			t.Fatal("stop left the last measurement active")
		}
	})
}

func TestVPNNetworkRestoreRechecksManualSourceWithoutSwitch(t *testing.T) {
	var requests atomic.Int32
	app, ctx, generation := newVPNResponseTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/proxies/vpn-source-alpha/delay" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		requests.Add(1)
		fmt.Fprint(w, `{"delay":48}`)
	})
	app.activateVPNSource("vpn-source-alpha", true)
	app.vpnSourceHealth = map[string]vpnSourceHealthState{
		"vpn-source-alpha": {ConsecutiveFailures: 1},
		"vpn-source-beta":  {OpenUntil: time.Now().Add(time.Hour)},
	}
	app.vpnSourceObservations = map[string]vpnSourceObservation{"vpn-source-beta": {LatencyMS: 100}}
	app.vpnSourceQuality.flows = map[string]vpnTransferProgress{"old": {}}
	app.vpnSourceHealthKnown = true
	app.vpnSourceHealthError = "old network"
	app.vpnSourceLastNetwork = "old Wi-Fi"
	if app.resetVPNNetworkHealth(vpnNetworkEvent{probe: ctx, online: true}, generation-1) || len(app.vpnSourceHealth) != 2 {
		t.Fatal("stale generation touched the new session")
	}
	stale, retire := context.WithCancel(ctx)
	retire()
	events := make(chan vpnNetworkEvent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		app.monitorVPNSourceHealth(ctx, generation, stale, events)
	}()
	signal := func(probe context.Context) {
		t.Helper()
		select {
		case events <- vpnNetworkEvent{probe: probe, online: true}:
		case <-time.After(2 * time.Second):
			t.Fatal("no immediate recheck")
		}
	}
	signal(stale)
	signal(ctx)
	signal(stale) // previous wake has completed on the same worker
	if requests.Load() != 1 || app.vpnResponseSnapshot(true, time.Now()).State != "ok" {
		t.Fatal("restore did not refresh the active path once")
	}
	app.vpnSourceMonitorMu.Lock()
	if app.vpnSourceManual != "vpn-source-alpha" || app.vpnSourceActive != app.vpnSourceManual ||
		len(app.vpnSourceObservations) != 1 || len(app.vpnSourceHealth) != 1 ||
		app.vpnSourceHealth["vpn-source-alpha"].ConsecutiveSuccesses != 1 ||
		!app.vpnSourceAvailable || app.vpnSourceHealthError != "" || app.vpnSourceLastNetwork != "" || len(app.vpnSourceQuality.flows) != 0 {
		t.Error("restore displaced the manual preference or retained stale observations")
	}
	app.vpnSourceMonitorMu.Unlock()
	app.stopVPNSourceMonitor()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("monitor survived stop")
	}
}

func TestVPNNetworkChangeRejectsInFlightFailure(t *testing.T) {
	entered := make(chan struct{}, 2)
	app, ctx, generation := newVPNResponseTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		<-r.Context().Done()
	})
	app.activateVPNSource("vpn-source-alpha", true)
	app.vpnSourceHealth = map[string]vpnSourceHealthState{"vpn-source-alpha": {ConsecutiveFailures: 1}}
	link, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		app.checkActiveVPNSourceOnNetwork(ctx, link, generation)
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("no in-flight probe")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("measurement survived link change")
	}
	if app.vpnSourceManual != "vpn-source-alpha" || app.vpnSourceHealth["vpn-source-alpha"].ConsecutiveFailures != 1 ||
		len(app.vpnSourceObservations) != 0 || app.vpnSourceRecovering || len(entered) != 0 {
		t.Fatal("a cancelled measurement caused a failure or a selector change")
	}
}

func TestVPNNetworkRestoreRetriesTransientFailure(t *testing.T) {
	var requests atomic.Int32
	retried := make(chan struct{}, 1)
	app, ctx, generation := newVPNResponseTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/proxies/vpn-source-alpha/delay" {
			t.Errorf("restore displaced the chosen source: %s %s", r.Method, r.URL.Path)
		}
		switch requests.Add(1) {
		case 1, 2: // Both targets of the first measurement are unavailable.
			w.WriteHeader(http.StatusBadGateway)
		case 3:
			retried <- struct{}{}
			fmt.Fprint(w, `{"delay":56}`)
		default:
			t.Error("unexpected extra request")
		}
	})
	app.activateVPNSource("vpn-source-alpha", true)
	app.vpnSourceHealth = make(map[string]vpnSourceHealthState)
	changes := make(chan vpnNetworkEvent, 1)
	changes <- vpnNetworkEvent{probe: ctx, online: true}
	done := make(chan struct{})
	go func() {
		defer close(done)
		app.monitorVPNSourceHealth(ctx, generation, ctx, changes)
	}()
	start := time.Now()
	select {
	case <-retried:
		if time.Since(start) < 2500*time.Millisecond {
			t.Fatal("second measurement ran before the link had time to recover")
		}
	case <-time.After(8 * time.Second):
		t.Fatal("monitor waited for the normal polling interval after restore")
	}
	waitRecovery(t, func() bool {
		known, available, _ := app.vpnSourceAvailabilitySnapshot()
		return known && available
	})
	if requests.Load() != 3 || app.activeVPNSource() != "vpn-source-alpha" {
		t.Fatal("transient outage switched the selected source")
	}
	app.stopVPNSourceMonitor()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("monitor survived stop")
	}
}
