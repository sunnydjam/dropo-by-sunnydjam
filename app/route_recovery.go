package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const recoverySoft = 12 * time.Hour
const recoveryHard = 24 * time.Hour
const recoverySet = "dropo-recovery-hosts"
const recoveryLimit = 256
const recoveryNetworkLimit = 4

// Count independent TCP failures even if a later handshake succeeds.
// Never persist the failure window or short decisions in recovery history.
const recoveryFailureWindow = 10 * time.Minute
const recoveryFailureSpacing = 30 * time.Second
const recoveryIntermittentTTL = 15 * time.Minute

type recoveryFailures [3]time.Time

func (f recoveryFailures) observe(now time.Time) recoveryFailures {
	if now.Before(f[2]) {
		f = recoveryFailures{}
	}
	if now.Sub(f[2]) >= recoveryFailureSpacing {
		return recoveryFailures{f[1], f[2], now}
	}
	return f
}

func (f recoveryFailures) repeated(now time.Time) bool {
	return !f[0].IsZero() && !now.Before(f[2]) && now.Sub(f[0]) <= recoveryFailureWindow
}

func clearRecoverySnapshot(dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return atomicWriteFile(filepath.Join(dir, recoverySet+".json"), []byte(`{"version":4,"rules":[]}`), 0600)
}

type recoveryEntry struct {
	Host      string    `json:"host"`
	Confirmed time.Time `json:"confirmed"`
	Expires   time.Time `json:"expires"`
}
type recoveryHistory map[string]map[string]time.Time
type recoveryResult uint8

const (
	inconclusiveRecovery recoveryResult = iota
	directRecovery
	vpnRecovery
	intermittentRecovery
)

// Each live transport owns a controller. No user packets go through it.
// Updates to state and the corresponding watched snapshot are serialized.
type routeRecovery struct {
	mu           sync.Mutex
	ctx          context.Context
	cancel       context.CancelFunc
	viewID       string
	network      string
	networkKey   func() string
	enabled      bool
	dir          string
	token        string
	history      recoveryHistory
	probe        func(context.Context, string, bool) recoveryResult
	failures     map[string]recoveryFailures
	intermittent map[string]time.Time
	allowed      func(string) bool
	now          func() time.Time
	jobs         map[string]*recoveryJob
	cooldown     map[string]time.Time
	attempts     []time.Time
	slots        chan struct{}
	trace        func(string)
	report       func(string)
	published    []string
	initialized  bool
	dirty        bool
	ready        atomic.Bool
	editing      bool
	exclude      []any
}
type recoveryJob struct {
	cancel     context.CancelFunc
	repeated   bool
	sawSuccess bool
}

func newRouteRecovery(dir, token string, enabled bool, network func() string, allowed func(string) bool, probe func(context.Context, string, bool) recoveryResult, report func(string), exclude ...any) (*routeRecovery, error) {
	ctx, cancel := context.WithCancel(context.Background())
	r := &routeRecovery{
		dir: dir, token: token, enabled: enabled, viewID: rand.Text(),
		networkKey: network, network: network(), allowed: allowed, exclude: exclude,
		probe: probe, report: report, ctx: ctx, cancel: cancel, now: time.Now,
		slots: make(chan struct{}, 2), history: recoveryHistory{},
		jobs: map[string]*recoveryJob{}, cooldown: map[string]time.Time{},
		failures: map[string]recoveryFailures{}, intermittent: map[string]time.Time{},
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		cancel()
		return nil, err
	}
	if h, err := readRecoveryHistory(dir); err == nil {
		r.history = h
	} else {
		report("Кэш временных маршрутов пропущен: " + err.Error())
	}
	delete(r.history, "") // unidentified networks never persist
	if r.prune() {
		if err := r.save(); err != nil {
			report(err.Error())
		}
	}
	if err := r.publish(); err != nil {
		cancel()
		return nil, err
	}
	return r, nil
}

func (r *routeRecovery) prune() bool {
	changed := false
	now := r.now()
	for h, f := range r.failures {
		if now.Before(f[2]) || now.Sub(f[2]) > recoveryFailureWindow {
			delete(r.failures, h)
		}
	}
	for h, t := range r.intermittent {
		if now.Before(t) || !now.Before(t.Add(recoveryIntermittentTTL)) {
			delete(r.intermittent, h)
		}
	}
	for netID, entries := range r.history {
		for host, t := range entries {
			if !validRecoveryHost(host) || t.After(now) || !now.Before(t.Add(recoveryHard)) {
				delete(entries, host)
				changed = true
			}
		}
		for len(entries) > recoveryLimit {
			var oldest string
			for h, t := range entries {
				if oldest == "" || t.Before(entries[oldest]) {
					oldest = h
				}
			}
			delete(entries, oldest)
			changed = true
		}
		if len(entries) == 0 {
			delete(r.history, netID)
			changed = true
		}
	}
	for len(r.intermittent)+len(r.history[r.network]) > recoveryLimit {
		var oldest string
		for h, t := range r.intermittent {
			if oldest == "" || t.Before(r.intermittent[oldest]) {
				oldest = h
			}
		}
		delete(r.intermittent, oldest)
	}
	for len(r.history) > recoveryNetworkLimit {
		var oldest string
		var last time.Time
		found := false
		for id, entries := range r.history {
			if id == r.network {
				continue
			}
			var recent time.Time
			for _, t := range entries {
				if t.After(recent) {
					recent = t
				}
			}
			if !found || recent.Before(last) {
				oldest, last, found = id, recent, true
			}
		}
		delete(r.history, oldest)
		changed = true
	}
	return changed
}
func (r *routeRecovery) publish() error {
	var hosts []string
	if r.enabled {
		for h := range r.history[r.network] {
			if r.allowed(h) {
				hosts = append(hosts, h)
			}
		}
		for h := range r.intermittent {
			if r.allowed(h) {
				hosts = append(hosts, h)
			}
		}
	}
	sort.Strings(hosts)
	if r.initialized && slices.Equal(hosts, r.published) {
		return nil
	}
	rules := []any{}
	if len(hosts) > 0 {
		var entry any = map[string]any{"domain": hosts}
		if len(r.exclude) > 0 {
			entry = map[string]any{"type": "logical", "mode": "and", "rules": []any{entry, map[string]any{"type": "logical", "mode": "or", "invert": true, "rules": r.exclude}}}
		}
		rules = append(rules, entry)
	}
	raw, err := json.Marshal(map[string]any{"version": 4, "rules": rules})
	if err == nil {
		err = atomicWriteFile(filepath.Join(r.dir, recoverySet+".json"), raw, 0600)
	}
	if err == nil {
		r.published = hosts
		r.initialized = true
	}
	return err
}
func (r *routeRecovery) save() error {
	disk := recoveryHistory{}
	for k, v := range r.history {
		if k != "" {
			disk[k] = v
		}
	}
	raw, err := json.Marshal(disk)
	if err == nil {
		err = atomicWriteFile(filepath.Join(r.dir, "recovery-history.json"), raw, 0600)
	}
	r.dirty = err != nil
	return err
}
func (r *routeRecovery) cancelJobs() {
	for _, j := range r.jobs {
		j.cancel()
	}
	clear(r.jobs)
	clear(r.cooldown)
	clear(r.failures)
	r.attempts = nil
}
func (r *routeRecovery) refreshNetwork(changedUnknown ...bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil {
		return
	}
	r.syncNetworkLocked(len(changedUnknown) > 0 && changedUnknown[0])
	changed := r.prune()
	if err := r.publish(); err != nil {
		r.report(err.Error())
	}
	if changed || r.dirty {
		if err := r.save(); err != nil {
			r.report(err.Error())
		}
	}
}
func (r *routeRecovery) syncNetworkLocked(unknownChanged bool) {
	key := r.networkKey()
	if key != r.network || (key == "" && unknownChanged) {
		r.cancelJobs()
		clear(r.intermittent)
		delete(r.history, "")
		r.network = key
		r.viewID = rand.Text()
	}
}

func (r *routeRecovery) close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cancel()
	r.cancelJobs()
}

func (r *routeRecovery) suspend() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ready.Store(false)
	r.cancelJobs()
}
func (r *routeRecovery) setEnabled(on bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.syncNetworkLocked(false)
	prior := r.enabled
	if r.prune() || r.dirty {
		if err := r.save(); err != nil {
			r.report(err.Error())
		}
	}
	r.enabled = on
	if err := r.publish(); err != nil {
		r.enabled = prior
		return err
	}
	if !on {
		r.cancelJobs()
		clear(r.intermittent)
	}
	return nil
}
func (r *routeRecovery) signal(event, host string, force bool) bool {
	if !validRecoveryHost(host) {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.signalLocked(event, host, force)
}

func (r *routeRecovery) signalLocked(event, host string, force bool) bool {
	if !r.enabled || r.editing || !r.ready.Load() || r.ctx.Err() != nil {
		return false
	}
	now := r.now()
	if event == "ok" {
		if j := r.jobs[host]; j != nil {
			if j.repeated {
				j.sawSuccess = true
			} else {
				j.cancel()
				delete(r.jobs, host)
			}
		}
		return true
	}
	if !r.allowed(host) {
		return false
	}
	t, known := r.history[r.network][host]
	_, short := r.intermittent[host]
	if event == "used" {
		if !(known || short) || (!force && (short || now.Before(t.Add(recoverySoft)))) {
			return false
		}
	} else if event != "fail" || known || short {
		return false
	}
	if r.jobs[host] != nil || (!force && now.Before(r.cooldown[host])) {
		return false
	}
	r.attempts = slices.DeleteFunc(r.attempts, func(t time.Time) bool { return !now.Before(t.Add(time.Minute)) })
	if len(r.attempts) >= 6 {
		return false
	}
	select {
	case r.slots <- struct{}{}:
	default:
		return false
	}
	r.attempts = append(r.attempts, now)
	ctx, cancel := context.WithTimeout(r.ctx, 20*time.Second)
	repeated := false
	if event == "fail" {
		if _, exists := r.failures[host]; exists || len(r.failures) < recoveryLimit {
			f := r.failures[host].observe(now)
			r.failures[host] = f
			repeated = f.repeated(now)
		}
	}
	job := &recoveryJob{cancel: cancel, repeated: repeated}
	r.jobs[host] = job
	if r.trace != nil {
		r.trace("[Recovery] " + host + " · получено " + event + ", сравниваем Direct и VPN")
	}
	network := r.network
	go func() {
		defer func() { <-r.slots; cancel() }()
		result := r.probe(ctx, host, repeated)
		physical := r.networkKey()
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.jobs[host] != job {
			return
		}
		delete(r.jobs, host)
		if ctx.Err() != nil || r.network != network || physical != network || !r.enabled || !r.allowed(host) {
			return
		}
		if job.sawSuccess && result == vpnRecovery {
			result = intermittentRecovery
		}
		for h, t := range r.cooldown {
			if !now.Before(t) {
				delete(r.cooldown, h)
			}
		}
		if r.trace != nil {
			decision := "неопределённый результат, повтор через 10 мин"
			if result == directRecovery {
				decision = "прямой TLS доступен"
			}
			if result == vpnRecovery {
				decision = "сравнение подтвердило доступ через VPN"
			}
			if result == intermittentRecovery {
				decision = "повторные сбои, сравнение подтвердило доступ через VPN на 15 мин"
			}
			r.trace("[Recovery] " + host + " · " + decision)
		}
		if result == inconclusiveRecovery {
			delete(r.failures, host)
			r.cooldown[host] = r.now().Add(recoveryFailureWindow)
			return
		}
		r.cooldown[host] = r.now().Add(time.Minute)
		entries := r.history[network]
		if result == intermittentRecovery {
			if !repeated || len(entries)+len(r.intermittent) >= recoveryLimit {
				return
			}
			r.intermittent[host] = r.now()
		} else if result == vpnRecovery {
			delete(r.intermittent, host)
			if entries == nil {
				entries = map[string]time.Time{}
				r.history[network] = entries
			}
			entries[host] = r.now()
		} else {
			if !known && !short {
				return
			}
			delete(entries, host)
			delete(r.intermittent, host)
		}
		delete(r.failures, host)
		r.prune()
		if err := r.publish(); err != nil {
			r.report(err.Error())
			if r.trace != nil {
				r.trace("[Recovery] " + host + " · ошибка записи набора маршрутов")
			}
		} else if r.trace != nil && (result == vpnRecovery || result == intermittentRecovery) {
			r.trace("[Recovery] " + host + " · домен включён в набор VPN-маршрутов")
		}
		if known || result == vpnRecovery || r.dirty {
			if err := r.save(); err != nil {
				r.report(err.Error())
			}
		}
	}()
	return true
}
func validRecoveryHost(h string) bool {
	if len(h) > 253 || !strings.Contains(h, ".") || strings.ToLower(h) != h {
		return false
	}
	labels := strings.Split(h, ".")
	for _, part := range labels {
		if len(part) == 0 || len(part) > 63 || part[0] == '-' || part[len(part)-1] == '-' {
			return false
		}
		for _, c := range part {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	last := labels[len(labels)-1]
	return last[0] >= 'a' && last[0] <= 'z'
}
