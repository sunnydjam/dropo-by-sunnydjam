package main

import (
	"fmt"
	"strings"
	"time"
)

const (
	maxVPNTransferFlows = 4096
	vpnTransferGap      = 3 * trafficStatsPollInterval
	vpnTransferWait     = 20 * time.Second
)

// Only decode route identity and counters from the existing local stats poll.
// No extra requests, host names, IP addresses, process names or payloads.
type vpnTransferFlow struct {
	ID       string `json:"id"`
	Metadata struct {
		Network string `json:"network"`
	} `json:"metadata"`
	Upload   int64    `json:"upload"`
	Download *int64   `json:"download"` // a missing counter is not zero
	Chains   []string `json:"chains"`
}

type vpnTransferProgress struct {
	upload, download int64
	waitingSince     time.Time
}

// Guarded by vpnSourceMonitorMu. Flow IDs are ephemeral and never logged.
type vpnSourceQuality struct {
	sampled, reported time.Time
	flows             map[string]vpnTransferProgress
}

func (q *vpnSourceQuality) observe(tag string, now time.Time, flows []vpnTransferFlow) int {
	if !now.After(q.sampled) {
		return 0
	}
	if now.Sub(q.sampled) > vpnTransferGap {
		q.flows = nil
	}
	q.sampled = now
	if len(flows) > maxVPNTransferFlows || !strings.HasPrefix(tag, "vpn-source-") {
		q.flows = nil
		return 0
	}
	next := make(map[string]vpnTransferProgress)
	waiting := 0
	for _, flow := range flows {
		// sing-box reports the leaf first. Exclude direct, dedicated service
		// selectors (including Discord), UDP and incomplete observations.
		if flow.Metadata.Network != "tcp" || flow.Upload <= 0 || flow.Download == nil || *flow.Download < 0 ||
			len(flow.ID) != 36 || len(flow.Chains) < 2 || flow.Chains[0] != tag || flow.Chains[1] != "auto-select" {
			continue
		}
		if _, seen := next[flow.ID]; seen {
			continue
		}
		prev := q.flows[flow.ID]
		sample := vpnTransferProgress{upload: flow.Upload, download: *flow.Download}
		// A fresh upload without any downstream progress starts a wait.
		// An idle established connection alone never starts a wait.
		if sample.download == prev.download && sample.upload >= prev.upload {
			sample.waitingSince = prev.waitingSince
			if sample.waitingSince.IsZero() && sample.upload > prev.upload {
				sample.waitingSince = now
			}
			if !sample.waitingSince.IsZero() && now.Sub(sample.waitingSince) >= vpnTransferWait {
				waiting++
			}
		}
		next[flow.ID] = sample
	}
	q.flows = next
	if waiting < 2 || now.Sub(q.reported) < 2*time.Minute {
		return 0
	}
	q.reported = now
	return waiting
}

func (a *App) observeVPNTransfers(generation uint64, started time.Time, flows []vpnTransferFlow) {
	a.vpnSourceMonitorMu.Lock()
	if a.vpnSourceMonitorCancel == nil || generation != a.vpnSourceMonitorGeneration ||
		a.vpnSourceActive == "" || a.vpnSourceOffline || !started.After(a.vpnSourceLastSwitch) {
		a.vpnSourceMonitorMu.Unlock()
		return
	}
	count := a.vpnSourceQuality.observe(a.vpnSourceActive, started, flows)
	a.vpnSourceMonitorMu.Unlock()
	if count > 0 {
		// One-way traffic can be legitimate. Never change source health,
		// preference or selector state based on this observation.
		a.writeLog(fmt.Sprintf("[VPNSources] TCP без входящих данных после отправки не менее %s, соединений %d", vpnTransferWait, count))
	}
}
