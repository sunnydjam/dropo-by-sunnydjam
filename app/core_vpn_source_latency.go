package main

import (
	"context"
	"dropocore/ownedprofile"
	"dropocore/sourcehistory"
	"dropocore/sourceplan"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"time"
)

const vpnSourceSelectionBudget = 15 * time.Second
const vpnSourceProbeWorkers = 3

func (a *App) automaticVPNSourceSelection() bool {
	if a.storage == nil {
		return false
	}
	profile, err := a.storage.GetActiveProfile()
	return err == nil && profile.VPNSourceSelectionMode != "priority"
}

// Only independent source selector tags enter the ranking. Sibling nodes never
// enter this list. Unknown/failed samples remain at the end in saved order.
func rankVPNSourceLatencies(tags []string, delays map[string]int) []string {
	ranked := append([]string(nil), tags...)
	sort.SliceStable(ranked, func(i, j int) bool {
		left, right := delays[ranked[i]], delays[ranked[j]]
		return left > 0 && (right <= 0 || left < right)
	})
	return ranked
}

func (a *App) sessionVPNSourceTags() []string {
	tags := a.configuredVPNSourceTags()
	a.vpnSourceMonitorMu.Lock()
	order := append([]string(nil), a.vpnSourceRankedTags...)
	a.vpnSourceMonitorMu.Unlock()
	positions := make(map[string]int, len(order))
	for i, tag := range order {
		positions[tag] = i
	}
	sort.SliceStable(tags, func(i, j int) bool {
		left, hasLeft := positions[tags[i]]
		right, hasRight := positions[tags[j]]
		return hasLeft && (!hasRight || left < right)
	})
	return tags
}

// An older profile, or one with disabled routes, can contain just one
// usable managed outbound per tier. It still observes subscription priority.
func (a *App) hasManagedVPNGroup(groups [][]string) bool {
	if slices.ContainsFunc(groups, func(g []string) bool { return len(g) > 1 }) {
		return true
	}
	if len(groups) == 0 || a.storage == nil {
		return false
	}
	profile, err := a.storage.GetActiveProfile()
	if err != nil {
		return false
	}
	tags := map[string]bool{}
	for _, g := range groups {
		if len(g) > 0 {
			tags[g[0]] = true
		}
	}
	return slices.ContainsFunc(profile.VPNSources, func(s VPNSource) bool { return tags["vpn-source-"+s.ID] && windowsOwnedFamily(s.PublicCatalogID) != "" })
}

func (a *App) selectInitialVPNSource(ctx context.Context, generation uint64) {
	groups := a.configuredVPNSourceTagGroups()
	if a.hasManagedVPNGroup(groups) {
		a.selectManagedSourcesInitially(ctx, generation, groups)
		return
	}
	if !a.automaticVPNSourceSelection() {
		a.selectFirstHealthyVPNSource(ctx, generation)
		return
	}
	if len(groups) == 0 || !a.vpnSourceMonitorCurrent(ctx, generation) {
		return
	}
	// The safe bootstrap selector is already usable. Bound the entire background
	// comparison and its concurrency, even when a user imports many sources.
	probeCtx, cancel := context.WithTimeout(ctx, vpnSourceSelectionBudget)
	defer cancel()
	network := vpnSourceNetworkKey()
	if profile, err := a.storage.GetActiveProfile(); err == nil {
		last := profile.SourceHistory.Last(network)
		if binding, ok := a.vpnSourceProbeBinding(last.Source); ok && binding.NodeID == last.Node {
			i := slices.IndexFunc(groups, func(group []string) bool { return slices.Contains(group, last.Source) })
			if i > 0 {
				group := groups[i]
				copy(groups[1:i+1], groups[:i])
				groups[0] = group
			}
		}
	}
	type response struct {
		tag   string
		delay int
	}
	delays := map[string]int{}
	a.writeLog(fmt.Sprintf("[VPNSources] Сравниваем HTTPS-задержку %d источников. Первый ответивший запускается сразу, следующие располагаются по задержке.", len(groups)))
	winner := ""
	sourcehistory.Race(probeCtx, groups, vpnSourceProbeWorkers, func(pctx context.Context, group []string) response {
		for _, tag := range group {
			if delay := a.initialVPNSourceDelay(pctx, generation, tag); delay > 0 {
				return response{tag, delay}
			}
			if pctx.Err() != nil {
				break
			}
		}
		return response{}
	}, func(_ []string, result response) {
		if result.delay <= 0 {
			return
		}
		delays[result.tag] = result.delay
		if winner == "" && a.switchConfirmedSource(ctx, generation, result.tag, true) {
			winner = result.tag
			a.writeLog(fmt.Sprintf("[VPNSources] Выбран %s, задержка %d мс", a.sourceDisplay(winner), result.delay))
			a.setVPNSourceAvailabilityForMonitor(generation, true, "")
		}
	})
	if !a.vpnSourceMonitorCurrent(ctx, generation) {
		return
	}
	ranked := rankVPNSourceLatencies(a.configuredVPNSourceTags(), delays)
	a.vpnSourceMonitorMu.Lock()
	if a.vpnSourceMonitorCancel == nil || a.vpnSourceMonitorGeneration != generation || a.vpnSourceManual != "" {
		a.vpnSourceMonitorMu.Unlock()
		return
	}
	a.vpnSourceRankedTags = ranked
	a.vpnSourceMonitorMu.Unlock()
	if winner != "" {
		return
	}
	// Do not turn an incomplete comparison into a confirmed network failure.
	if probeCtx.Err() == nil {
		a.vpnSourceMonitorMu.Lock()
		if a.vpnSourceMonitorCancel != nil && a.vpnSourceMonitorGeneration == generation && a.vpnSourceManual == "" {
			a.vpnSourceHealthKnown = true
			a.vpnSourceAvailable = false
			a.vpnSourceHealthError = vpnSourceUnavailableMessage
		}
		a.vpnSourceMonitorMu.Unlock()
	}
}

func (a *App) dnsRegions() string {
	if a.storage == nil {
		return "{}"
	}
	profile, err := a.storage.GetActiveProfile()
	if err != nil {
		return "{}"
	}
	return dnsSourceRegions(profile.VPNSources)
}
func dnsSourceRegions(sources []VPNSource) string {
	tags := map[string]string{}
	for _, s := range sources {
		if s.Disabled {
			continue
		}
		switch windowsOwnedFamily(s.PublicCatalogID) {
		case ownedprofile.Free:
			tags["vpn-source-"+s.ID] = "fr"
		case ownedprofile.Boost:
			tags["vpn-source-"+s.ID] = "fi"
		}
	}
	b, _ := json.Marshal(tags)
	return string(b)
}

func (a *App) managedSourceTags() (map[string]bool, map[string]int, map[string]bool) {
	moscow, preferred := map[string]bool{}, map[string]int{}
	home := map[string]bool{}
	if a.storage == nil {
		return moscow, preferred, home
	}
	profile, err := a.storage.GetActiveProfile()
	if err != nil {
		return moscow, preferred, home
	}
	for _, group := range windowsSourceGroups(profile.VPNSources) {
		owner := group[0]
		method := ownedprofile.NormalizeIngress(owner.PublicCatalogID, owner.ManagedIngress)
		second := ownedprofile.AssignedSecond(owner.URI)
		for _, route := range group {
			tag := "vpn-source-" + route.ID
			if ownedprofile.IsResidential(route.PublicCatalogID) {
				home[tag] = true
			}
			if ownedprofile.IsMoscowCandidate(route.PublicCatalogID) && !owner.Disabled && !route.Disabled && !ownedSourceExpired(route) {
				moscow[tag] = true
				if ownedprofile.OnAssignedIngress(route.PublicCatalogID, second) {
					preferred[tag]++
				}
			}
			if ownedprofile.PrefersRoute(owner.PublicCatalogID, method, route.PublicCatalogID, windowsRouteIngress(route.PublicCatalogID)) {
				preferred[tag] += 2
			}
		}
	}
	return moscow, preferred, home
}

func (a *App) selectManagedSourcesInitially(ctx context.Context, generation uint64, groups [][]string) {
	profile, err := a.storage.GetActiveProfile()
	if err != nil {
		return
	}
	metadata := map[string]VPNSource{}
	for _, s := range profile.VPNSources {
		metadata["vpn-source-"+s.ID] = s
	}
	_, preferences, _ := a.managedSourceTags()
	var routes []sourceplan.Route
	for _, group := range groups {
		for _, tag := range group {
			routes = append(routes, sourceplan.Route{ID: tag, Owner: group[0], Catalog: metadata[tag].PublicCatalogID, Preferred: preferences[tag] >= 2})
		}
	}
	plan := sourceplan.NewForNetwork(routes, windowsPhysicalIPv6Available())
	a.vpnSourceMonitorMu.Lock()
	if a.vpnSourceMonitorGeneration != generation || a.vpnSourceMonitorCancel == nil {
		a.vpnSourceMonitorMu.Unlock()
		return
	}
	a.managedPlan = plan
	a.vpnSourceRankedTags = plan.Order()
	a.vpnSourceMonitorMu.Unlock()
	a.selectFromManagedPlan(ctx, generation, plan, "")
}

func (a *App) selectFromManagedPlan(ctx context.Context, generation uint64, plan *sourceplan.Plan, failed string) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if a.managedNetworkOffline(generation) {
		return
	}
	// Select runs on the monitor goroutine. Only the published order is read by the UI.
	winner := plan.Select(ctx, failed, func(ctx context.Context, tag string) int {
		a.vpnSourceMonitorMu.Lock()
		manual := a.vpnSourceManual != ""
		a.vpnSourceMonitorMu.Unlock()
		if manual {
			cancel()
			return 0
		}
		return a.initialVPNSourceDelay(ctx, generation, tag)
	}, func(tag string) bool {
		if !a.switchConfirmedSource(ctx, generation, tag, true) {
			return false
		}
		return a.setVPNSourceAvailabilityForMonitor(generation, true, "")
	})
	if winner == "" && ctx.Err() == nil && a.managedNetworkOffline(generation) {
		return
	}
	a.vpnSourceMonitorMu.Lock()
	defer a.vpnSourceMonitorMu.Unlock()
	if ctx.Err() != nil || a.vpnSourceMonitorGeneration != generation || a.vpnSourceMonitorCancel == nil || a.vpnSourceManual != "" {
		return
	}
	a.vpnSourceRankedTags = plan.Order()
	defer a.emitEvent("vpn-route-state", map[string]any{})
	if winner == "" {
		a.vpnSourceRecovering = false
		a.vpnSourceHealthKnown = true
		a.vpnSourceAvailable = false
		a.vpnSourceHealthError = vpnSourceUnavailableMessage
	}
}

func (a *App) initialVPNSourceDelay(ctx context.Context, generation uint64, tag string) int {
	binding, ok := a.vpnSourceProbeBinding(tag)
	if !ok {
		return 0
	}
	delay, target, err := a.testProxyDelayWithTargetContext(ctx, tag)
	healthy := err == nil && delay > 0
	now := time.Now()
	if !a.recordVPNSourceObservation(ctx, generation, tag, binding, delay, healthy, now, target) {
		return 0
	}
	a.recordVPNSourceHealthForMonitor(generation, tag, healthy, now)
	if !healthy {
		return 0
	}
	return delay
}

// Once a physical interface has been identified, losing it pauses managed-route
// checks. Some Windows adapters do not expose a network GUID even when online.
func (a *App) managedNetworkOffline(generation uint64) bool {
	a.vpnSourceMonitorMu.Lock()
	managed := a.managedPlan != nil && a.vpnSourceMonitorGeneration == generation
	a.vpnSourceMonitorMu.Unlock()
	if !managed {
		return false
	}
	return a.updateManagedNetwork(generation, vpnSourceNetworkKey())
}

func (a *App) updateManagedNetwork(generation uint64, network string) bool {
	a.vpnSourceMonitorMu.Lock()
	defer a.vpnSourceMonitorMu.Unlock()
	if a.vpnSourceMonitorGeneration != generation || a.managedPlan == nil {
		return false
	}
	offline := network == "" && a.vpnSourceLastNetwork != ""
	if network != "" {
		a.vpnSourceLastNetwork = network
	}
	if offline != a.vpnSourceOffline {
		a.vpnSourceOffline = offline
		a.emitEvent("vpn-route-state", map[string]any{})
	}
	return offline
}
