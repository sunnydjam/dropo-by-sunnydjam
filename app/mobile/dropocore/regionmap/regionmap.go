// Package regionmap maintains the public socket addresses of Dropo's regional exits.
// Only the dedicated operator key may replace addresses. The payload has no
// port, protocol, credential, TLS or routing-policy fields.
package regionmap

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

const France = "189.105.45.91"
const Finland = "2.29.39.114"
const verifyKey = "srJMDymJyUawo+vhKwGiLt5Wk0P+JFjx77weX6teY8Y="
const maxBytes = 2048
const feedPath = "/.well-known/dropo-regions-v1.json"

type Addresses struct {
	Revision int64  `json:"revision"`
	France   string `json:"fr"`
	Finland  string `json:"fi"`
	Purpose  string `json:"purpose"`
}

type directory struct {
	current atomic.Pointer[Addresses]
	mu      sync.Mutex
	key     ed25519.PublicKey
	path    string
}

var live directory

func Current() Addresses {
	if p := live.current.Load(); p != nil {
		return *p
	}
	return Addresses{France: France, Finland: Finland}
}

var excluded = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
}

func public(s string) bool {
	ip, err := netip.ParseAddr(s)
	if err != nil || !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, p := range excluded {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}
func strict(b []byte, v any) bool {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	return dec.Decode(v) == nil && dec.Decode(new(any)) == io.EOF
}

func (d *directory) accept(raw []byte, persist bool) error {
	var envelope struct{ Payload, Signature []byte }
	var a Addresses
	bad := errors.New("invalid regional address update")
	if len(raw) > maxBytes || !strict(raw, &envelope) || !ed25519.Verify(d.key, envelope.Payload, envelope.Signature) || !strict(envelope.Payload, &a) || a.Purpose != "dropo-regions-v1" || a.Revision < 1 || a.France == a.Finland || !public(a.France) || !public(a.Finland) {
		return bad
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if old := d.current.Load(); old != nil {
		if a.Revision < old.Revision || a.Revision == old.Revision && a != *old {
			return bad
		}
		if a == *old {
			return nil
		}
	}
	if persist {
		f, err := os.CreateTemp(filepath.Dir(d.path), ".regions-*")
		if err != nil {
			return err
		}
		defer os.Remove(f.Name())
		if _, err = f.Write(raw); err == nil {
			err = f.Sync()
		}
		closed := f.Close()
		if err != nil {
			return err
		}
		if closed != nil {
			return closed
		}
		if err = os.Rename(f.Name(), d.path); err != nil {
			return err
		}
	}
	d.current.Store(&a)
	return nil
}

func (d *directory) fetch(ctx context.Context, client *http.Client, url string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return
	}
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err == nil && ctx.Err() == nil {
		_ = d.accept(raw, true)
	}
}

// Start restores the signed snapshot before config generation. Network I/O is
// asynchronous and bounded; cancellation joins the worker before a new start.
func Start(parent context.Context, dir string) func() {
	key, _ := base64.StdEncoding.DecodeString(verifyKey)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return func() {}
	}
	live.key = key
	live.path = filepath.Join(dir, "regional-addresses-v1.json")
	if f, err := os.Open(live.path); err == nil {
		raw, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
		f.Close()
		if err == nil {
			_ = live.accept(raw, false)
		}
	}
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.Proxy = nil
		client := &http.Client{Transport: tr, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		defer tr.CloseIdleConnections()
		for ctx.Err() == nil {
			var wg sync.WaitGroup
			for _, origin := range []string{"https://app.droponevedimka.ru", "https://dropo.fun"} {
				wg.Add(1)
				go func() { defer wg.Done(); live.fetch(ctx, client, origin+feedPath) }()
			}
			wg.Wait()
			timer := time.NewTimer(4*time.Minute + time.Duration(rand.Int64N(int64(time.Minute))))
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}()
	return func() { cancel(); <-done }
}
