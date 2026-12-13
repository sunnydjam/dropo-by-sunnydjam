package main

import (
	"dropocore/dnsmemory"
	"dropocore/sourcehistory"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"
)

func validRecoveryTime(t, now time.Time) bool {
	return !t.IsZero() && !now.Before(t) && now.Before(t.Add(recoveryHard))
}

func recoveryEntries(entries map[string]time.Time, now time.Time) []recoveryEntry {
	return combinedRecoveryEntries(entries, nil, now)
}

func combinedRecoveryEntries(entries, intermittent map[string]time.Time, now time.Time) []recoveryEntry {
	items := []recoveryEntry{}
	for h, t := range entries {
		if validRecoveryHost(h) && validRecoveryTime(t, now) {
			items = append(items, recoveryEntry{Host: h, Confirmed: t, Expires: t.Add(recoveryHard)})
		}
	}
	for h, t := range intermittent {
		if validRecoveryHost(h) && !now.Before(t) && now.Before(t.Add(recoveryIntermittentTTL)) {
			items = append(items, recoveryEntry{Host: h, Confirmed: t, Expires: t.Add(recoveryIntermittentTTL)})
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Confirmed.Equal(items[j].Confirmed) {
			return items[i].Host < items[j].Host
		}
		return items[i].Confirmed.After(items[j].Confirmed)
	})
	return items
}
func readRecoveryHistory(dir string) (recoveryHistory, error) {
	f, err := os.Open(filepath.Join(dir, "recovery-history.json"))
	if errors.Is(err, os.ErrNotExist) {
		return recoveryHistory{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.Size() > 512*1024 {
		return nil, errors.New("Кэш маршрутов слишком велик")
	}
	var h recoveryHistory
	raw, err := io.ReadAll(io.LimitReader(f, 512*1024+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > 512*1024 {
		return nil, errors.New("Кэш маршрутов слишком велик")
	}
	if err = json.Unmarshal(raw, &h); err != nil {
		return nil, err
	}
	if h == nil {
		h = recoveryHistory{}
	}
	delete(h, "")
	if len(h) > recoveryNetworkLimit {
		return nil, errors.New("Превышен лимит сетей в кэше")
	}
	for _, hosts := range h {
		if len(hosts) > recoveryLimit {
			return nil, errors.New("Превышен лимит доменов в кэше")
		}
	}
	return h, nil
}
func (a *App) RouteRecoverySettings() map[string]any {
	a.waitForInit()
	a.vpnLifecycleMu.Lock()
	defer a.vpnLifecycleMu.Unlock()
	if a.storage == nil {
		return recoveryFailure(errors.New("Настройки недоступны"))
	}
	enabled := !a.storage.GetAppSettings().DisableRouteRecovery
	if r := a.recovery.Load(); r != nil {
		r.refreshNetwork()
		r.mu.Lock()
		defer r.mu.Unlock()
		return map[string]any{"success": true, "networkView": r.viewID, "enabled": enabled, "connected": r.ready.Load(), "items": combinedRecoveryEntries(r.history[r.network], r.intermittent, r.now())}
	}
	h, err := readRecoveryHistory(a.storage.GetResourcesPath())
	if err != nil {
		return recoveryFailure(err)
	}
	key := vpnSourceNetworkKey()
	return map[string]any{"success": true, "networkView": key, "enabled": enabled, "connected": false, "items": recoveryEntries(h[key], time.Now())}
}
func (a *App) SetRouteRecovery(enabled bool) map[string]any {
	a.waitForInit()
	a.settingsPolicyMu.Lock()
	defer a.settingsPolicyMu.Unlock()
	a.vpnLifecycleMu.Lock()
	defer a.vpnLifecycleMu.Unlock()
	if a.storage == nil {
		return recoveryFailure(errors.New("Настройки недоступны"))
	}
	settings := a.storage.GetAppSettings()
	prior := !settings.DisableRouteRecovery
	r := a.recovery.Load()
	if r != nil {
		if err := r.setEnabled(enabled); err != nil {
			return recoveryFailure(err)
		}
	}
	if r == nil && !enabled {
		if err := clearRecoverySnapshot(a.storage.GetResourcesPath()); err != nil {
			return recoveryFailure(err)
		}
	}
	settings.DisableRouteRecovery = !enabled
	if err := a.storage.UpdateAppSettings(settings); err != nil {
		if r != nil {
			err = errors.Join(err, r.setEnabled(prior))
		}
		return recoveryFailure(err)
	}
	return map[string]any{"success": true}
}

// The view identifies the network that supplied the row, including anonymous
// network epochs. A reconnect requires the client to fetch a new snapshot.
func (a *App) EditRecoveredRoute(host, action, view string) map[string]any {
	a.waitForInit()
	a.settingsPolicyMu.Lock()
	defer a.settingsPolicyMu.Unlock()
	a.vpnLifecycleMu.Lock()
	defer a.vpnLifecycleMu.Unlock()
	if !validRecoveryHost(host) || a.storage == nil {
		return recoveryFailure(errors.New("Недопустимый домен"))
	}
	if action != "remove" && action != "check" && action != "keep" {
		return recoveryFailure(errors.New("Неизвестное действие"))
	}
	stale := errors.New("Список маршрутов изменился. Обновите список и повторите действие.")
	r := a.recovery.Load()
	var history recoveryHistory
	var network string
	dir := a.storage.GetResourcesPath()
	if r != nil {
		r.refreshNetwork()
		r.mu.Lock()
		network = r.network
		_, known := r.history[network][host]
		_, short := r.intermittent[host]
		if view == "" || view != r.viewID || !(known || short) {
			r.mu.Unlock()
			return recoveryFailure(stale)
		}
		if action == "check" {
			ok := r.signalLocked("used", host, true)
			r.mu.Unlock()
			if !ok {
				return recoveryFailure(errors.New("Проверка недоступна или уже выполняется"))
			}
			return map[string]any{"success": true}
		}
		r.mu.Unlock()
	} else {
		network = vpnSourceNetworkKey()
		if view == "" || view != network || action == "check" {
			return recoveryFailure(stale)
		}
		var err error
		history, err = readRecoveryHistory(dir)
		if err != nil {
			return recoveryFailure(err)
		}
		if !validRecoveryTime(history[network][host], time.Now()) {
			return recoveryFailure(stale)
		}
	}
	if action == "keep" && !hostInCustomVPNList(host, a.storage.GetAppSettings().CustomVPNServices) {
		name := host
		if len(name) > 64 {
			name = name[:61] + "..."
		}
		if result := a.setCustomVPNServiceLocked("", name, host, false); result["success"] != true {
			return result
		}
	}
	if r != nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		// A network notification may arrive during the permanent policy write.
		// Never cancel a new network's job or delete its identically named row.
		if network != "" || view == r.viewID {
			delete(r.history[network], host)
		}
		if view == r.viewID {
			delete(r.intermittent, host)
			delete(r.failures, host)
			if job := r.jobs[host]; job != nil {
				job.cancel()
				delete(r.jobs, host)
			}
			r.cooldown[host] = r.now().Add(10 * time.Minute)
		}
		if err := errors.Join(r.publish(), r.save()); err != nil {
			return recoveryFailure(err)
		}
	} else {
		delete(history[network], host)
		disk, err := json.Marshal(history)
		if err == nil {
			err = atomicWriteFile(filepath.Join(dir, "recovery-history.json"), disk, 0600)
		}
		if err != nil {
			return recoveryFailure(err)
		}
	}
	return map[string]any{"success": true}
}

// NetworkMemory exposes only display names and effective records for this network.
// The rules matcher memoizes predicates in process and has no browsing-history API.
func (a *App) NetworkMemory() map[string]any {
	network := vpnSourceNetworkKey()
	view := a.RouteRecoverySettings()
	if view["success"] != true {
		return view
	}
	names := make(map[string]string)
	for _, service := range DefaultFreeAccessServices {
		names[service.Tag] = service.DisplayName
	}
	names[commonBlockedServiceTag] = "Домены и IP-адреса"
	type row struct {
		Name    string    `json:"name"`
		Method  string    `json:"method"`
		Kind    string    `json:"kind"`
		Expires time.Time `json:"expires"`
	}
	rows := []row{}
	for tag, entry := range a.loadServiceStrategyCache() {
		name := names[tag]
		if name == "" {
			name = tag
		}
		kind := "strategy"
		if isFreeAccessFallbackTag(entry.MethodTag) {
			kind = "fallback"
		}
		rows = append(rows, row{name, entry.MethodTag, kind, entry.UpdatedAt.Add(routeProbeCacheTTL)})
	}
	saved, _ := a.loadFreeAccessStrategies()
	for _, entry := range saved {
		rows = append(rows, row{entry.Name, entry.MethodLabel, "probe", entry.Confirmed.Add(routeProbeCacheTTL)})
	}
	if cache, err := a.loadRouteProbeCache(); err == nil && routeProbeCacheFresh(cache) {
		for _, entry := range cache.Services {
			if other, ok := saved[entry.Tag]; ok && other.MethodTag == entry.MethodTag {
				continue
			}
			if entry.Success && entry.MethodTag != "" {
				rows = append(rows, row{entry.Name, entry.MethodLabel, "probe", cache.UpdatedAt.Add(routeProbeCacheTTL)})
			}
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Name == rows[j].Name {
			return rows[i].Kind < rows[j].Kind
		}
		return rows[i].Name < rows[j].Name
	})
	view["strategies"] = rows
	if profile, err := a.storage.GetActiveProfile(); err == nil {
		last := profile.SourceHistory.Last(network)
		if binding, ok := a.vpnSourceProbeBinding(last.Source); ok && binding.ProfileID == profile.ID && binding.NodeID == last.Node {
			for _, source := range profile.VPNSources {
				if source.ID == binding.SourceID {
					view["source"] = source.Name
					break
				}
			}
		}
	}
	view["dns"] = dnsmemory.View(a.dataPath)
	view["limits"] = map[string]int{"domainHours": int(recoveryHard / time.Hour), "recheckHours": int(recoverySoft / time.Hour), "strategyHours": int(routeProbeCacheTTL / time.Hour), "domains": recoveryLimit, "networks": recoveryNetworkLimit, "sourceNetworks": sourcehistory.NetworkLimit}
	if network != vpnSourceNetworkKey() {
		return recoveryFailure(errors.New("Сеть изменилась. Обновляем список маршрутов."))
	}
	return view
}
