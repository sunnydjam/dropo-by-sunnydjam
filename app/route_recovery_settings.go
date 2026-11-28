package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"time"
)

func recoveryEntries(entries map[string]time.Time, now time.Time) []recoveryEntry {
	items := []recoveryEntry{}
	for h, t := range entries {
		if validRecoveryHost(h) && !now.Before(t) && now.Before(t.Add(recoveryHard)) {
			items = append(items, recoveryEntry{h, t})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Confirmed.After(items[j].Confirmed) })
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
	if err = json.NewDecoder(f).Decode(&h); err != nil {
		return nil, err
	}
	if h == nil {
		h = recoveryHistory{}
	}
	if len(h) > 4 {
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
		r.mu.Lock()
		defer r.mu.Unlock()
		return map[string]any{"success": true, "enabled": enabled, "connected": r.ready.Load(), "items": recoveryEntries(r.history[r.network], r.now())}
	}
	h, err := readRecoveryHistory(a.storage.GetResourcesPath())
	if err != nil {
		return recoveryFailure(err)
	}
	return map[string]any{"success": true, "enabled": enabled, "connected": false, "items": recoveryEntries(h[vpnSourceNetworkKey()], time.Now())}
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
	settings.DisableRouteRecovery = !enabled
	if err := a.storage.UpdateAppSettings(settings); err != nil {
		if r != nil {
			err = errors.Join(err, r.setEnabled(prior))
		}
		return recoveryFailure(err)
	}
	return map[string]any{"success": true}
}
func (a *App) EditRecoveredRoute(host, action string) map[string]any {
	a.waitForInit()
	a.vpnLifecycleMu.Lock()
	defer a.vpnLifecycleMu.Unlock()
	if !validRecoveryHost(host) || a.storage == nil {
		return recoveryFailure(errors.New("Недопустимый домен"))
	}
	r := a.recovery.Load()
	if action == "check" {
		if r == nil || !r.signal("used", host, true) {
			return recoveryFailure(errors.New("Проверка недоступна или уже выполняется"))
		}
		return map[string]any{"success": true}
	}
	if action != "remove" {
		return recoveryFailure(errors.New("Неизвестное действие"))
	}
	if r != nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		if _, exists := r.history[r.network][host]; !exists {
			return map[string]any{"success": true}
		}
		if job := r.jobs[host]; job != nil {
			job.cancel()
			delete(r.jobs, host)
		}
		delete(r.history[r.network], host)
		r.cooldown[host] = r.now().Add(10 * time.Minute)
		if err := errors.Join(r.publish(), r.save()); err != nil {
			return recoveryFailure(err)
		}
	} else {
		dir := a.storage.GetResourcesPath()
		history, err := readRecoveryHistory(dir)
		if err != nil {
			return recoveryFailure(err)
		}
		delete(history[vpnSourceNetworkKey()], host)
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
