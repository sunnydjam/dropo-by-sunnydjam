package main

import (
	"context"
	"dropocore/ownedprofile"
	"dropocore/sourcehistory"
	"fmt"
	"slices"
	"strings"
	"time"
)

const vpnSourceHealthInterval = 30 * time.Second
const vpnResponseMaxAge = 90 * time.Second

const (
	vpnSourceStartupReadyTimeout = 5 * time.Second
	vpnSourceFailureThreshold    = 2
	vpnSourceRecoveryThreshold   = 3
	vpnSourceCircuitOpen         = 2 * time.Minute
	vpnSourceSwitchCooldown      = 20 * time.Second
	vpnSourceUnavailableMessage  = "VPN-источник не прошёл проверку. Проверьте параметры профиля или обновите VPN-подписку."
)

type vpnSourceHealthState struct {
	ConsecutiveFailures  int
	ConsecutiveSuccesses int
	OpenUntil            time.Time
}

type vpnSourceProbeBinding struct {
	ProfileID         int
	SourceID          string
	NodeID            string
	SessionGeneration uint64
}

type vpnSourceObservation struct {
	Binding   vpnSourceProbeBinding
	CheckedAt time.Time
	LatencyMS int // zero is absence, never an observed 0 ms
	Success   bool
	Target    string
}

// vpnResponse is presentation-only telemetry from existing source-health
// work. Reading it never probes, changes selectors, or delays connection-ready.
type vpnResponse struct {
	State             string `json:"state"`
	LatencyMS         *int   `json:"latencyMs"`
	CheckedAt         string `json:"checkedAt"`
	AgeSeconds        *int64 `json:"ageSeconds"`
	SourceID          string `json:"sourceId"`
	NodeID            string `json:"nodeId"`
	ProfileID         int    `json:"profileId"`
	SessionGeneration uint64 `json:"sessionGeneration"`
	ProbeKind         string `json:"probeKind"`
	Target            string `json:"target"`
	Error             string `json:"error"`
}

func (a *App) vpnSourceProbeBinding(tag string) (vpnSourceProbeBinding, bool) {
	if a == nil || a.storage == nil || !strings.HasPrefix(tag, "vpn-source-") {
		return vpnSourceProbeBinding{}, false
	}
	s := a.storage
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.data == nil {
		return vpnSourceProbeBinding{}, false
	}
	for _, profile := range s.data.Profiles {
		if profile.ID != s.data.App.ActiveProfileID {
			continue
		}
		outbounds, _ := profile.SingboxConfig["outbounds"].([]interface{})
		if !outboundTagExists(outbounds, tag) {
			return vpnSourceProbeBinding{}, false
		}
		for _, source := range profile.VPNSources {
			if source.Disabled || ownedSourceExpired(source) || "vpn-source-"+source.ID != tag {
				continue
			}
			nodeID := source.SelectedNodeID
			if len(source.NodeIDs) > 0 {
				if source.SelectedNode < 0 || source.SelectedNode >= len(source.NodeIDs) {
					return vpnSourceProbeBinding{}, false
				}
				selectedID := source.NodeIDs[source.SelectedNode]
				if nodeID != "" && nodeID != selectedID {
					return vpnSourceProbeBinding{}, false
				}
				nodeID = selectedID
			}
			if nodeID == "" && windowsOwnedFamily(source.PublicCatalogID) == "" && isDirectProxyLink(source.URI) {
				if node, err := (&SubscriptionFetcher{}).ParseSingleLink(source.URI); err == nil && node.Server != "" {
					nodeID = vpnNodeFingerprint(node)
				}
			}
			if nodeID == "" {
				return vpnSourceProbeBinding{}, false
			}
			return vpnSourceProbeBinding{
				ProfileID: profile.ID, SourceID: source.ID, NodeID: nodeID,
				SessionGeneration: a.reconnectGeneration.Load(),
			}, true
		}
	}
	return vpnSourceProbeBinding{}, false
}

func (a *App) recordVPNSourceObservation(ctx context.Context, generation uint64, tag string, binding vpnSourceProbeBinding, delay int, success bool, checkedAt time.Time, targets ...string) bool {
	current, ok := a.vpnSourceProbeBinding(tag)
	if !ok || current != binding || ctx.Err() != nil {
		return false
	}
	a.vpnSourceMonitorMu.Lock()
	defer a.vpnSourceMonitorMu.Unlock()
	// Candidate probes can finish after a manual selection. Only the active
	// selection's own check may publish observations while it is pinned.
	if ctx.Err() != nil || a.vpnSourceMonitorCancel == nil || a.vpnSourceMonitorGeneration != generation ||
		binding.SessionGeneration != a.reconnectGeneration.Load() || a.vpnSourceManual != "" {
		return false
	}
	a.storeVPNSourceObservationLocked(tag, binding, delay, success, checkedAt, targets...)
	return true
}

func (a *App) storeVPNSourceObservationLocked(tag string, binding vpnSourceProbeBinding, delay int, success bool, checkedAt time.Time, targets ...string) {
	if a.vpnSourceObservations == nil {
		a.vpnSourceObservations = make(map[string]vpnSourceObservation)
	}
	if !success || delay <= 0 {
		delay, success = 0, false
	}
	target := vpnResponseProbeTarget
	if len(targets) > 0 {
		target = targets[0]
	}
	a.vpnSourceObservations[tag] = vpnSourceObservation{
		Binding: binding, CheckedAt: checkedAt, LatencyMS: delay, Success: success, Target: target,
	}
}

func (a *App) vpnResponseSnapshot(running bool, now time.Time) vpnResponse {
	return a.vpnSourceResponseSnapshot("", running, now)
}

// An empty tag follows the active source. Explicit tags expose already recorded
// independent-source observations without probing or changing a selector.
func (a *App) vpnSourceResponseSnapshot(sourceTag string, running bool, now time.Time) vpnResponse {
	result := vpnResponse{State: "unavailable", ProbeKind: "http", Target: vpnResponseProbeTarget}
	if a == nil {
		return result
	}
	result.SessionGeneration = a.reconnectGeneration.Load()
	if !running || a.vpnStopping.Load() {
		return result
	}
	a.vpnSourceMonitorMu.Lock()
	generation, tag := a.vpnSourceMonitorGeneration, a.vpnSourceActive
	monitorActive := a.vpnSourceMonitorCancel != nil
	known, available := a.vpnSourceHealthKnown, a.vpnSourceAvailable
	a.vpnSourceMonitorMu.Unlock()
	if !monitorActive {
		return result
	}
	if sourceTag != "" {
		tag = sourceTag
	}
	if tag == "" {
		if len(a.configuredVPNSourceTags()) > 0 {
			result.State = "pending"
			if known && !available {
				result.State, result.Error = "failed", vpnSourceUnavailableMessage
			}
		}
		return result
	}
	binding, ok := a.vpnSourceProbeBinding(tag)
	if !ok || binding.SessionGeneration != result.SessionGeneration {
		return result
	}
	result.State = "pending"
	result.SourceID, result.NodeID, result.ProfileID = binding.SourceID, binding.NodeID, binding.ProfileID
	a.vpnSourceMonitorMu.Lock()
	observation, measured := a.vpnSourceObservations[tag]
	current := a.vpnSourceMonitorCancel != nil && a.vpnSourceMonitorGeneration == generation && (sourceTag != "" || a.vpnSourceActive == tag)
	a.vpnSourceMonitorMu.Unlock()
	if !current || a.vpnStopping.Load() || a.reconnectGeneration.Load() != binding.SessionGeneration {
		result.State, result.SourceID, result.NodeID, result.ProfileID = "unavailable", "", "", 0
		return result
	}
	if !measured || observation.Binding != binding || observation.CheckedAt.IsZero() {
		return result
	}
	age := now.Sub(observation.CheckedAt)
	// A clock jump must not make a future sample appear newly measured.
	if age < 0 {
		return result
	}
	if observation.Target != "" {
		result.Target = observation.Target
	}
	seconds := int64(age / time.Second)
	result.CheckedAt, result.AgeSeconds = observation.CheckedAt.UTC().Format(time.RFC3339), &seconds
	if age > vpnResponseMaxAge {
		result.State = "stale"
		return result
	}
	if observation.Success && observation.LatencyMS > 0 {
		result.State = "ok"
		latency := observation.LatencyMS
		result.LatencyMS = &latency
	} else {
		result.State, result.Error = "failed", "Последняя HTTP-проверка через VPN-источник не получила ответ."
	}
	return result
}

func nextVPNSourceHealthState(state vpnSourceHealthState, healthy bool, now time.Time) vpnSourceHealthState {
	if healthy {
		state.ConsecutiveFailures = 0
		state.ConsecutiveSuccesses++
		if !now.Before(state.OpenUntil) {
			state.OpenUntil = time.Time{}
		}
		return state
	}
	state.ConsecutiveSuccesses = 0
	state.ConsecutiveFailures++
	if state.ConsecutiveFailures >= vpnSourceFailureThreshold {
		state.OpenUntil = now.Add(vpnSourceCircuitOpen)
	}
	return state
}

func (a *App) configuredVPNSourceTags() []string {
	var tags []string
	for _, group := range a.configuredVPNSourceTagGroups() {
		tags = append(tags, group...)
	}
	return tags
}

func (a *App) configuredVPNSourceTagGroups() [][]string {
	if a == nil || a.storage == nil {
		return nil
	}
	profile, err := a.storage.GetActiveProfile()
	if err != nil {
		return nil
	}
	config, _ := a.storage.GetProfileConfig(profile.ID)
	outbounds, _ := config["outbounds"].([]interface{})
	var result [][]string
	for _, group := range windowsRuntimeSourceGroups(profile.VPNSources) {
		var tags []string
		for _, source := range group {
			tag := "vpn-source-" + source.ID
			if !source.Disabled && !ownedSourceExpired(source) && outboundTagExists(outbounds, tag) {
				tags = append(tags, tag)
			}
		}
		if len(tags) > 0 {
			result = append(result, tags)
		}
	}
	return result
}

func (a *App) selectFirstHealthyVPNSource(ctx context.Context, generation uint64) string {
	tags := a.sessionVPNSourceTags()
	if len(tags) == 0 {
		return ""
	}
	for _, tag := range tags {
		healthy, current := a.vpnSourceHealthy(ctx, generation, tag)
		if !current {
			return ""
		}
		if _, current = a.recordVPNSourceHealthForMonitor(generation, tag, healthy, time.Now()); !current {
			return ""
		}
		if healthy && a.switchVPNSourceForMonitor(ctx, generation, tag) {
			a.setVPNSourceAvailabilityForMonitor(generation, true, "")
			a.writeLog(fmt.Sprintf("[VPNSources] active source=%s; fallback order contains %d source(s)", tag, len(tags)))
			return tag
		}
		a.writeLog(fmt.Sprintf("[VPNSources] source %s failed its selected-node health check; trying next source", tag))
	}
	a.setVPNSourceAvailabilityForMonitor(generation, false, vpnSourceUnavailableMessage)
	a.writeLog("[VPNSources] no selected source node passed health check; service routing will use its direct/local fallback policy")
	return ""
}

func (a *App) vpnSourceHealthy(ctx context.Context, generation uint64, tag string) (bool, bool) {
	if !a.vpnSourceMonitorCurrent(ctx, generation) {
		return false, false
	}
	binding, hasBinding := a.vpnSourceProbeBinding(tag)
	// Each round already tries two independent HTTPS targets. Advance to the
	// next entry after this round; periodic checks handle transient outages.
	delay, target, err := a.testProxyDelayWithTargetContext(ctx, tag)
	if !a.vpnSourceMonitorCurrent(ctx, generation) {
		return false, false
	}
	healthy := err == nil && delay > 0
	if hasBinding {
		a.recordVPNSourceObservation(ctx, generation, tag, binding, delay, healthy, time.Now(), target)
	}
	return healthy, true
}

func (a *App) startVPNSourceMonitor() {
	if a == nil {
		return
	}
	a.stopVPNSourceMonitor()
	ctx, cancel := context.WithCancel(context.Background())
	a.vpnSourceMonitorMu.Lock()
	a.vpnSourceMonitorGeneration++
	generation := a.vpnSourceMonitorGeneration
	a.vpnSourceMonitorCancel = cancel
	a.vpnSourceHealth = make(map[string]vpnSourceHealthState)
	a.vpnSourceObservations = make(map[string]vpnSourceObservation)
	a.vpnSourceManual = ""
	a.vpnSourceRankedTags = nil
	a.managedPlan = nil
	a.vpnSourceLastNetwork = ""
	a.vpnSourceOffline = false
	a.vpnSourceRecovering = false
	a.vpnSourceSwitchID = 0
	a.vpnSourceSwitchLabel = ""
	a.vpnSourceLastSwitch = time.Time{}
	a.vpnSourceHealthKnown = false
	a.vpnSourceAvailable = false
	a.vpnSourceHealthError = ""
	a.vpnSourceMonitorMu.Unlock()
	go a.runVPNSourceMonitor(ctx, generation)
}

func (a *App) runVPNSourceMonitor(ctx context.Context, generation uint64) {
	// The process is marked running before sing-box finishes opening its Clash
	// API. Probing sooner produces a false negative even though the VLESS
	// outbound becomes usable milliseconds later. This entire wait and every
	// remote health probe stay in the background; startup readiness depends only
	// on sing-box, the immutable traffic plan and safe selector defaults.
	if len(a.configuredVPNSourceTags()) > 0 {
		readyDeadline := time.Now().Add(vpnSourceStartupReadyTimeout)
		ready := false
		for a.vpnSourceMonitorCurrent(ctx, generation) && time.Now().Before(readyDeadline) {
			if a.clashAPIPortReady(250 * time.Millisecond) {
				ready = true
				break
			}
			timer := time.NewTimer(100 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
		if !ready && a.vpnSourceMonitorCurrent(ctx, generation) {
			a.writeLog("[VPNSources] Clash API was not ready for the startup health check; background monitoring will retry")
		}
	}
	if !a.vpnSourceMonitorCurrent(ctx, generation) {
		return
	}
	probeCtx, network := watchVPNNetwork(ctx)
	a.selectInitialVPNSource(ctx, generation)
	a.monitorVPNSourceHealth(ctx, generation, probeCtx, network)
}

func (a *App) monitorVPNSourceHealth(ctx context.Context, generation uint64, probeCtx context.Context, network <-chan vpnNetworkEvent) {
	retryDelay := 3 * time.Second
	confirm := false
	for {
		delay := vpnSourceHealthInterval
		a.vpnSourceMonitorMu.Lock()
		offline := a.vpnSourceOffline
		a.vpnSourceMonitorMu.Unlock()
		if offline {
			delay = 3 * time.Second
		} else if known, available, _ := a.vpnSourceAvailabilitySnapshot(); known && !available {
			delay = retryDelay
			retryDelay *= 2
			if retryDelay > vpnSourceHealthInterval {
				retryDelay = vpnSourceHealthInterval
			}
		} else {
			retryDelay = 3 * time.Second
		}
		if confirm {
			delay = 3 * time.Second
			confirm = false
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case change := <-network:
			timer.Stop()
			if !a.resetVPNNetworkHealth(change, generation) {
				continue
			}
			probeCtx = change.probe
			retryDelay = 3 * time.Second
			if !change.online {
				a.managedNetworkOffline(generation)
				continue
			}
			a.checkActiveVPNSourceOnNetwork(ctx, probeCtx, generation)
			a.vpnSourceMonitorMu.Lock()
			confirm = a.vpnSourceHealth[a.vpnSourceActive].ConsecutiveFailures == 1
			a.vpnSourceMonitorMu.Unlock()
		case <-timer.C:
			a.checkActiveVPNSourceOnNetwork(ctx, probeCtx, generation)
		}
	}
}

func (a *App) stopVPNSourceMonitor() {
	if a == nil {
		return
	}
	a.vpnSourceMonitorMu.Lock()
	cancel := a.vpnSourceMonitorCancel
	a.vpnSourceMonitorGeneration++
	a.vpnSourceMonitorCancel = nil
	a.vpnSourceActive = ""
	a.vpnSourceManual = ""
	a.vpnSourceLastSwitch = time.Time{}
	a.vpnSourceHealth = nil
	a.vpnSourceQuality = vpnSourceQuality{}
	a.vpnSourceObservations = nil
	a.vpnSourceRankedTags = nil
	a.managedPlan = nil
	a.vpnSourceLastNetwork = ""
	a.vpnSourceOffline = false
	a.vpnSourceRecovering = false
	a.vpnSourceSwitchID = 0
	a.vpnSourceSwitchLabel = ""
	a.vpnSourceHealthKnown = false
	a.vpnSourceAvailable = false
	a.vpnSourceHealthError = ""
	a.vpnSourceMonitorMu.Unlock()
	if cancel != nil {
		cancel()
	}
	// Drain a selector write before another session can start its engine.
	a.vpnSourceSelectionMu.Lock()
	a.vpnSourceSelectionMu.Unlock()
}

func (a *App) checkActiveVPNSource(ctx context.Context, generation uint64) {
	a.checkActiveVPNSourceOnNetwork(ctx, ctx, generation)
}

func (a *App) checkActiveVPNSourceOnNetwork(ctx, probeCtx context.Context, generation uint64) {
	if probeCtx.Err() != nil || !a.vpnSourceMonitorCurrent(ctx, generation) {
		return
	}
	if a.managedNetworkOffline(generation) {
		return
	}
	tags := a.sessionVPNSourceTags()
	if len(tags) == 0 {
		a.setVPNSourceAvailabilityForMonitor(generation, false, vpnSourceUnavailableMessage)
		return
	}
	active, selection, current := a.activeVPNSourceForMonitor(generation)
	if !current {
		return
	}
	if !slices.Contains(tags, active) {
		a.vpnSourceMonitorMu.Lock()
		plan := a.managedPlan
		a.vpnSourceMonitorMu.Unlock()
		if plan != nil {
			a.selectFromManagedPlan(ctx, generation, plan, "")
		} else {
			a.selectFirstHealthyVPNSource(ctx, generation)
		}
		return
	}
	// A user may select a different source (or deliberately retry the same
	// one) while the HTTPS checks are running. Only the exact selection we
	// probed may consume the result, including the manual-fallback decision.
	binding, hasBinding := a.vpnSourceProbeBinding(active)
	delay, target, err := a.testProxyDelayWithTargetContext(probeCtx, active)
	healthy := err == nil && delay > 0
	now := time.Now()
	if hasBinding {
		if latest, ok := a.vpnSourceProbeBinding(active); !ok || latest != binding {
			return
		}
	}
	a.vpnSourceMonitorMu.Lock()
	if ctx.Err() != nil || probeCtx.Err() != nil || a.vpnSourceMonitorCancel == nil || generation != a.vpnSourceMonitorGeneration ||
		a.vpnSourceActive != active || a.vpnSourceSelectionRevision != selection || a.vpnSourceHealth == nil ||
		(hasBinding && binding.SessionGeneration != a.reconnectGeneration.Load()) {
		a.vpnSourceMonitorMu.Unlock()
		return
	}
	if hasBinding {
		a.storeVPNSourceObservationLocked(active, binding, delay, healthy, now, target)
	}
	activeState := nextVPNSourceHealthState(a.vpnSourceHealth[active], healthy, now)
	a.vpnSourceHealth[active] = activeState
	plan := a.managedPlan
	if healthy {
		a.setVPNSourceAvailabilityLocked(true, "")
		a.vpnSourceMonitorMu.Unlock()
		a.maybeRecoverPreferredVPNSource(ctx, generation, tags, active, now)
		return
	}
	if activeState.ConsecutiveFailures < vpnSourceFailureThreshold {
		a.vpnSourceMonitorMu.Unlock()
		a.writeLog(fmt.Sprintf("[VPNSources] transient health failure for %s (%d/%d); keeping the active source", active, activeState.ConsecutiveFailures, vpnSourceFailureThreshold))
		return
	}
	if a.vpnSourceManual == active {
		a.vpnSourceManual = ""
	}
	a.vpnSourceRecovering = true
	a.emitEvent("vpn-route-state", map[string]any{})
	a.vpnSourceMonitorMu.Unlock()
	if plan != nil {
		a.selectFromManagedPlan(ctx, generation, plan, active)
		return
	}
	activeIndex := slices.Index(tags, active)
	fallback := append(slices.Clone(tags[activeIndex+1:]), tags[:activeIndex]...)
	for _, tag := range fallback {
		canAttempt, current := a.vpnSourceCanAttemptForMonitor(generation, tag, now)
		if !current {
			return
		}
		if !canAttempt {
			continue
		}
		candidateHealthy, current := a.vpnSourceHealthy(ctx, generation, tag)
		if !current {
			return
		}
		if _, current = a.recordVPNSourceHealthForMonitor(generation, tag, candidateHealthy, now); !current {
			return
		}
		if candidateHealthy {
			if a.switchVPNSourceForMonitor(ctx, generation, tag) {
				a.setVPNSourceAvailabilityForMonitor(generation, true, "")
				a.writeLog(fmt.Sprintf("[VPNSources] failed over from %s to %s; no sibling node was selected", active, tag))
				return
			}

		}
	}
	a.setVPNSourceAvailabilityForMonitor(generation, false, vpnSourceUnavailableMessage)
	a.writeLog(fmt.Sprintf("[VPNSources] active source %s failed and no next source is healthy", active))
}

func (a *App) maybeRecoverPreferredVPNSource(ctx context.Context, generation uint64, tags []string, active string, now time.Time) {
	// Automatic latency selection runs once per connection, not on each ping.
	// Keep a healthy session stable; failures still follow the ranked chain.
	a.vpnSourceMonitorMu.Lock()
	managed := a.managedPlan != nil
	a.vpnSourceMonitorMu.Unlock()
	if a.automaticVPNSourceSelection() || managed {
		return
	}
	activeIndex := -1
	a.vpnSourceMonitorMu.Lock()
	if a.vpnSourceMonitorGeneration != generation || a.vpnSourceMonitorCancel == nil {
		a.vpnSourceMonitorMu.Unlock()
		return
	}
	manual := a.vpnSourceManual
	lastSwitch := a.vpnSourceLastSwitch
	a.vpnSourceMonitorMu.Unlock()
	if manual != "" || now.Sub(lastSwitch) < vpnSourceSwitchCooldown {
		return
	}
	for index, tag := range tags {
		if tag == active {
			activeIndex = index
			break
		}
	}
	if activeIndex <= 0 {
		return
	}
	for _, tag := range tags[:activeIndex] {
		canAttempt, current := a.vpnSourceCanAttemptForMonitor(generation, tag, now)
		if !current {
			return
		}
		if !canAttempt {
			continue
		}
		healthy, current := a.vpnSourceHealthy(ctx, generation, tag)
		if !current {
			return
		}
		state, current := a.recordVPNSourceHealthForMonitor(generation, tag, healthy, now)
		if !current {
			return
		}
		if !healthy || state.ConsecutiveSuccesses < vpnSourceRecoveryThreshold {
			continue
		}
		if a.switchVPNSourceForMonitor(ctx, generation, tag) {
			a.writeLog(fmt.Sprintf("[VPNSources] recovered preferred source %s after %d consecutive successful checks", tag, state.ConsecutiveSuccesses))
		}
		return
	}
}

func (a *App) vpnSourceMonitorCurrent(ctx context.Context, generation uint64) bool {
	if a == nil || ctx == nil || ctx.Err() != nil {
		return false
	}
	a.vpnSourceMonitorMu.Lock()
	defer a.vpnSourceMonitorMu.Unlock()
	return a.vpnSourceMonitorCancel != nil && a.vpnSourceMonitorGeneration == generation
}

func (a *App) activeVPNSourceForMonitor(generation uint64) (string, uint64, bool) {
	a.vpnSourceMonitorMu.Lock()
	defer a.vpnSourceMonitorMu.Unlock()
	if a.vpnSourceMonitorCancel == nil || a.vpnSourceMonitorGeneration != generation {
		return "", 0, false
	}
	return a.vpnSourceActive, a.vpnSourceSelectionRevision, true
}

func (a *App) recordVPNSourceHealthForMonitor(generation uint64, tag string, healthy bool, now time.Time) (vpnSourceHealthState, bool) {
	a.vpnSourceMonitorMu.Lock()
	defer a.vpnSourceMonitorMu.Unlock()
	if a.vpnSourceMonitorCancel == nil || a.vpnSourceMonitorGeneration != generation || a.vpnSourceHealth == nil || a.vpnSourceManual != "" {
		return vpnSourceHealthState{}, false
	}
	state := nextVPNSourceHealthState(a.vpnSourceHealth[tag], healthy, now)
	a.vpnSourceHealth[tag] = state
	return state, true
}

func (a *App) setVPNSourceAvailabilityForMonitor(generation uint64, available bool, message string) bool {
	a.vpnSourceMonitorMu.Lock()
	defer a.vpnSourceMonitorMu.Unlock()
	if a.vpnSourceMonitorCancel == nil || a.vpnSourceMonitorGeneration != generation || a.vpnSourceManual != "" {
		return false
	}
	a.setVPNSourceAvailabilityLocked(available, message)
	return true
}

func (a *App) setVPNSourceAvailabilityLocked(available bool, message string) {
	changed := a.vpnSourceRecovering || !a.vpnSourceHealthKnown || a.vpnSourceAvailable != available
	a.vpnSourceRecovering = false
	a.vpnSourceHealthKnown = true
	a.vpnSourceAvailable = available
	if available {
		message = ""
	}
	a.vpnSourceHealthError = message
	if changed {
		a.emitEvent("vpn-route-state", map[string]any{})
	}
}

func (a *App) vpnSourceAvailabilitySnapshot() (known bool, available bool, message string) {
	if a == nil {
		return false, false, ""
	}
	a.vpnSourceMonitorMu.Lock()
	defer a.vpnSourceMonitorMu.Unlock()
	return a.vpnSourceHealthKnown, a.vpnSourceAvailable, a.vpnSourceHealthError
}

func fullVPNSourceFailure(running bool, routingMode RoutingMode, healthKnown, sourceAvailable bool, message string) (bool, string) {
	if !running || NormalizeRoutingMode(routingMode) != RoutingModeAllTraffic || !healthKnown || sourceAvailable {
		return false, ""
	}
	if message == "" {
		message = vpnSourceUnavailableMessage
	}
	return true, message
}

func (a *App) vpnSourceCanAttemptForMonitor(generation uint64, tag string, now time.Time) (bool, bool) {
	a.vpnSourceMonitorMu.Lock()
	defer a.vpnSourceMonitorMu.Unlock()
	if a.vpnSourceMonitorCancel == nil || a.vpnSourceMonitorGeneration != generation {
		return false, false
	}
	return !now.Before(a.vpnSourceHealth[tag].OpenUntil), true
}

func (a *App) switchVPNSourceForMonitor(ctx context.Context, generation uint64, tag string) bool {
	return a.switchConfirmedSource(ctx, generation, tag, false)
}
func (a *App) switchConfirmedSource(ctx context.Context, generation uint64, tag string, auto bool) bool {
	a.vpnSourceSelectionMu.Lock()
	defer a.vpnSourceSelectionMu.Unlock()
	a.vpnSourceMonitorMu.Lock()
	manual := a.vpnSourceManual
	a.vpnSourceMonitorMu.Unlock()
	if manual != "" && (auto || manual != tag) {
		return false
	}
	if !a.vpnSourceMonitorCurrent(ctx, generation) || !a.switchOutboundSelectorContext(ctx, "auto-select", tag) {
		return false
	}
	a.vpnSourceMonitorMu.Lock()

	if ctx.Err() != nil || a.vpnSourceMonitorCancel == nil || a.vpnSourceMonitorGeneration != generation {
		a.vpnSourceMonitorMu.Unlock()
		return false
	}
	previous := a.vpnSourceActive
	a.vpnSourceActive = tag
	a.vpnSourceSelectionRevision++
	a.vpnSourceLastSwitch = time.Now()
	// The managed selector now handles new sockets on the verified route.
	// Preserve existing streams: a failed HTTP check says nothing about
	// whether each of those streams is still carrying data.
	if previous != tag {
		a.vpnSourceQuality = vpnSourceQuality{}
	}
	switched := previous != "" && previous != tag && a.vpnSourceRecovering
	a.vpnSourceMonitorMu.Unlock()
	if switched {
		label := a.sourceDisplay(previous) + " → " + a.sourceDisplay(tag)
		a.vpnSourceMonitorMu.Lock()
		if a.vpnSourceMonitorGeneration == generation {
			a.vpnSourceSwitchID = time.Now().UnixMilli()
			a.vpnSourceSwitchLabel = label
		}
		a.vpnSourceMonitorMu.Unlock()
		a.writeLog("[VPNSources] " + label)
	}
	if b, ok := a.vpnSourceProbeBinding(tag); ok {
		a.storage.rememberSource(b.ProfileID, sourcehistory.Entry{Network: vpnSourceNetworkKey(), Source: tag, Node: b.NodeID})
	}
	return true
}

func (a *App) recordVPNSourceHealth(tag string, healthy bool, now time.Time) vpnSourceHealthState {
	a.vpnSourceMonitorMu.Lock()
	defer a.vpnSourceMonitorMu.Unlock()
	if a.vpnSourceHealth == nil {
		a.vpnSourceHealth = make(map[string]vpnSourceHealthState)
	}
	state := nextVPNSourceHealthState(a.vpnSourceHealth[tag], healthy, now)
	a.vpnSourceHealth[tag] = state
	return state
}

func (a *App) vpnSourceCanAttempt(tag string, now time.Time) bool {
	a.vpnSourceMonitorMu.Lock()
	defer a.vpnSourceMonitorMu.Unlock()
	return !now.Before(a.vpnSourceHealth[tag].OpenUntil)
}

func (a *App) activateVPNSource(tag string, manual bool) {
	a.vpnSourceMonitorMu.Lock()
	if manual || a.vpnSourceActive != tag {
		// A user-selected source must wait for its own next monitor observation;
		// an old candidate sample is not proof of this new active selection.
		a.vpnSourceObservations = make(map[string]vpnSourceObservation)
		a.vpnSourceQuality = vpnSourceQuality{}
		delete(a.vpnSourceHealth, tag)
	}
	a.vpnSourceActive = tag
	a.vpnSourceSelectionRevision++
	a.vpnSourceLastSwitch = time.Now()
	if manual {
		a.vpnSourceManual = tag
		a.vpnSourceRecovering = false
		a.vpnSourceHealthKnown = false
		a.vpnSourceAvailable = false
		a.vpnSourceHealthError = ""
	}
	a.vpnSourceMonitorMu.Unlock()
}

func (a *App) clearManualVPNSource(tag string) {
	a.vpnSourceMonitorMu.Lock()
	if a.vpnSourceManual == tag {
		a.vpnSourceManual = ""
	}
	a.vpnSourceMonitorMu.Unlock()
}

func (a *App) activeVPNSource() string {
	a.vpnSourceMonitorMu.Lock()
	defer a.vpnSourceMonitorMu.Unlock()
	return a.vpnSourceActive
}

func (a *App) SelectVPNSource(id string) map[string]interface{} {
	a.vpnSourceSelectionMu.Lock()
	defer a.vpnSourceSelectionMu.Unlock()
	tag := "vpn-source-" + normalizeVPNSourceID(id)
	found := false
	for _, candidate := range a.configuredVPNSourceTags() {
		if candidate == tag {
			found = true
			break
		}
	}
	if !found {
		return map[string]interface{}{"success": false, "error": "VPN source is unavailable"}
	}
	if !a.switchOutboundSelector("auto-select", tag) {
		return map[string]interface{}{"success": false, "error": "failed to switch VPN source"}
	}
	a.activateVPNSource(tag, true)
	return map[string]interface{}{"success": true, "source": id}
}

func (a *App) sourceDisplay(tag string) string {
	if a.storage != nil {
		if p, e := a.storage.GetActiveProfile(); e == nil && p != nil {
			for _, group := range windowsSourceGroups(p.VPNSources) {
				for _, s := range group {
					if "vpn-source-"+s.ID == tag {
						if s.PublicCatalogID != "" {
							provider := group[0].PublicCatalogID
							ingress := ownedprofile.CandidateIngress(provider, s.PublicCatalogID)
							if ingress == "" {
								ingress = windowsRouteIngress(s.PublicCatalogID)
							}
							return ownedprofile.RouteLabel(provider, ingress)
						}
						return fmt.Sprintf("%s [%s]", s.Name, tag)
					}
				}
			}
		}
	}
	return tag
}
