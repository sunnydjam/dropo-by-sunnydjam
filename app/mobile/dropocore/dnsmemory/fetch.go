package dnsmemory

import (
	"context"
	"encoding/json"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

func View(dir string) map[string]any {
	var v map[string]any
	if json.Unmarshal(Read(dir, Status), &v) != nil {
		return nil
	}
	stamp, _ := v["at"].(float64)
	if age := time.Since(time.Unix(int64(stamp), 0)); age < 0 || age > 5*time.Minute {
		return nil
	}
	return v
}

func validLocal(dir string) bool {
	c, e := Verify(Read(dir, File))
	return e == nil && c.Expires > time.Now().Unix()
}

// Start runs alongside the existing regional feed. No site, device or
// session identifier is ever sent to either mirror.
func Start(parent context.Context, dir string) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.Proxy = nil
		defer t.CloseIdleConnections()
		client := http.Client{Transport: t, Timeout: 7 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		marker := filepath.Join(dir, File+".checked")
		var due time.Time
		if stat, err := os.Stat(marker); err == nil && time.Since(stat.ModTime()) >= 0 && time.Since(stat.ModTime()) < 6*time.Hour && validLocal(dir) {
			due = stat.ModTime().Add(6 * time.Hour)
		}
		var lastEmergency time.Time
		for ctx.Err() == nil {
			timer := time.NewTimer(min(15*time.Second, time.Until(due)))
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			// No DNS traffic from this timer. A failed pool can request an
			// out-of-band signed update, at most once per 15 minutes.
			if time.Now().Before(due) {
				if time.Since(lastEmergency) < 15*time.Minute {
					continue
				}
				wake, err := os.Stat(filepath.Join(dir, File+".wake"))
				if err != nil || time.Since(wake.ModTime()) > time.Minute || !wake.ModTime().After(lastEmergency) {
					continue
				}
			}
			lastEmergency = time.Now()
			latest := Builtin().Revision
			if old, err := Verify(Read(dir, File)); err == nil {
				latest = max(latest, old.Revision)
			}
			ok := false
			for _, base := range []string{"https://app.droponevedimka.ru", "https://dropo.fun"} {
				req, _ := http.NewRequestWithContext(ctx, "GET", base+"/.well-known/"+File, nil)
				resp, err := client.Do(req)
				if err != nil {
					continue
				}
				b, e := io.ReadAll(io.LimitReader(resp.Body, Limit+1))
				resp.Body.Close()
				if e != nil || resp.StatusCode != 200 || ctx.Err() != nil {
					continue
				}
				c, e := Verify(b)
				if e != nil || c.Revision < latest || c.Expires <= time.Now().Unix() {
					continue
				}
				if c.Revision > latest {
					if Save(dir, File, b) != nil {
						continue
					}
					latest = c.Revision
				}
				ok = true
			}
			if ok {
				_ = Save(dir, File+".checked", []byte("ok"))
				due = time.Now().Add(12 * time.Hour)
			} else {
				due = time.Now().Add(30 * time.Minute)
			}
			due = due.Add(time.Duration(rand.Int64N(int64(3 * time.Minute))))
		}
	}()
	return func() { cancel(); <-done }
}
