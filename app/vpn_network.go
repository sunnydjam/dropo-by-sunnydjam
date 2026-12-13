package main

import (
	"context"
	"time"
)

const vpnNetworkSettle = 750 * time.Millisecond

type vpnNetworkEvent struct {
	probe  context.Context
	online bool
}

// Keep selector writes on the existing monitor goroutine. A link transition
// cancels only the read-only, in-flight measurement of the previous link.
func watchVPNNetwork(ctx context.Context) (context.Context, <-chan vpnNetworkEvent) {
	changes, stop := recoveryNetworkChanges()
	if changes == nil {
		stop()
		return ctx, nil
	}
	probe, cancel := context.WithCancel(ctx)
	events := make(chan vpnNetworkEvent)
	key := vpnPhysicalUplink()
	go func() {
		defer stop()
		observeVPNNetwork(ctx, key, vpnPhysicalUplink, changes, events, cancel)
	}()
	return probe, events
}

func observeVPNNetwork(ctx context.Context, key string, sample func() string, changes <-chan struct{}, events chan<- vpnNetworkEvent, cancel context.CancelFunc) {
	timer := time.NewTimer(vpnNetworkSettle)
	timer.Stop()
	defer timer.Stop()
	var due <-chan time.Time
	var deliver chan<- vpnNetworkEvent
	var pending vpnNetworkEvent
	for {
		settled := false
		select {
		case <-ctx.Done():
			cancel()
			return
		case deliver <- pending:
			deliver = nil
			continue
		case _, open := <-changes:
			if !open {
				cancel()
				return
			}
		case <-due:
			due = nil
			settled = true
		}
		next := sample()
		if next != key {
			key = next
			cancel()
			deliver = nil
			timer.Reset(vpnNetworkSettle)
			due = timer.C
		} else if settled {
			pending.probe, cancel = context.WithCancel(ctx)
			pending.online = key != ""
			deliver = events
		}
	}
}

func (a *App) resetVPNNetworkHealth(change vpnNetworkEvent, generation uint64) bool {
	a.vpnSourceMonitorMu.Lock()
	defer a.vpnSourceMonitorMu.Unlock()
	if change.probe.Err() != nil || a.vpnSourceMonitorCancel == nil || generation != a.vpnSourceMonitorGeneration {
		return false
	}
	// Never carry an old failure into the new network. The selected source,
	// its manual preference, its nodes and the session all stay unchanged.
	clear(a.vpnSourceHealth)
	clear(a.vpnSourceObservations)
	a.vpnSourceQuality = vpnSourceQuality{sampled: time.Now()}
	a.vpnSourceHealthKnown = false
	a.vpnSourceAvailable = false
	a.vpnSourceHealthError = ""
	a.vpnSourceRecovering = false
	if change.online {
		// The new adapter may provide a gateway without a network GUID.
		// Let managedNetworkOffline observe the new path from scratch.
		a.vpnSourceLastNetwork = ""
	}
	return true
}
