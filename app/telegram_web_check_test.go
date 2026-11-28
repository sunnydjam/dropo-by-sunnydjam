package main

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestTelegramWebSocketQuickCheck(t *testing.T) {
	for _, tc := range []struct {
		name             string
		status           int
		protocol         string
		validKey, wantOK bool
	}{
		{"binary upgrade", 101, "binary", true, true},
		{"bad challenge", 101, "binary", false, false},
		{"wrong protocol", 101, "text", true, false},
		{"regular page", 200, "", false, false},
		{"redirect", 302, "", false, false},
		{"blocked", 403, "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				key := r.Header.Get("Sec-WebSocket-Key")
				nonce, err := base64.StdEncoding.DecodeString(key)
				if err != nil || len(nonce) != 16 || r.URL.Path != "/apiws" || r.ProtoMajor != 1 ||
					r.Header.Get("Origin") != "https://web.telegram.org" || r.Header.Get("Sec-WebSocket-Version") != "13" ||
					r.Header.Get("Sec-WebSocket-Protocol") != "binary" || r.Header.Get("Upgrade") != "websocket" {
					t.Error("invalid Web K handshake request")
				}
				if tc.status == 101 {
					conn, rw, err := w.(http.Hijacker).Hijack()
					if err != nil {
						t.Error(err)
						return
					}
					defer conn.Close()
					challenge := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
					if !tc.validKey {
						challenge[0] ^= 1
					}
					fmt.Fprintf(rw, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Accept: %s\r\nSec-WebSocket-Protocol: %s\r\n\r\n", base64.StdEncoding.EncodeToString(challenge[:]), tc.protocol)
					rw.Flush()
					return
				}
				w.Header().Set("Location", "/unexpected")
				w.WriteHeader(tc.status)
			}))
			server.EnableHTTP2 = true
			server.StartTLS()
			defer server.Close()
			svc := clientQuickCheckService{URL: "wss" + strings.TrimPrefix(server.URL, "https") + "/apiws", ExpectedRoute: clientQuickCheckRouteVPN, TelegramWeb: true}
			got := runSingleClientQuickCheck(context.Background(), svc, server.Client(), server.Client(), nil)
			if got.Success != tc.wantOK || got.ProxyStatus != tc.status || got.NormalChecked || calls.Load() != 1 {
				t.Fatalf("unexpected probe: %+v (requests %d)", got, calls.Load())
			}
			got = runSingleClientQuickCheck(context.Background(), svc, server.Client(), nil, nil)
			if got.Success || calls.Load() != 1 {
				t.Fatal("missing VPN must not dial directly")
			}
			if tc.wantOK {
				svc.systemRoute = func(context.Context, string) error { return errors.New("test: Windows selected the passive router") }
				got = runSingleClientQuickCheck(context.Background(), svc, nil, server.Client(), nil)
				if got.Success || !got.ProxySuccess || got.StatusText != "TUN_ROUTE_FAIL" || got.NormalError == "" || got.NormalChecked || got.RouteVerified {
					t.Fatalf("a working Moscow proxy hid the Windows route failure: %+v", got)
				}
				got = runSingleClientQuickCheck(context.Background(), svc, server.Client(), newQuickCheckHTTPClient(nil), nil)
				if got.Success || got.ProxyStatus != 0 || calls.Load() != 2 {
					t.Fatal("an untrusted certificate must stop the WebSocket handshake")
				}
			}
		})
	}
}

func TestTelegramWebPageQuickCheck(t *testing.T) {
	for _, test := range []struct {
		body string
		ok   bool
	}{
		{"<html><head><title>Telegram Web</title></head></html>", true},
		{"<HEAD><TITLE lang=en> Telegram\n Web </TITLE></HEAD>", true},
		{"<script>const fallback = '<title>Telegram Web</title>';</script>", false},
		{"<html><title>Access denied</title></html>", false},
	} {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, test.body)
		}))
		result := checkTelegramWeb(context.Background(), server.Client(), server.URL)
		server.Close()
		if result.Success != test.ok {
			t.Errorf("page result %+v", result)
		}
	}
}

func TestTelegramWebQuickCheckCatalog(t *testing.T) {
	want := map[string]bool{telegramWebPage: true, "wss://kws2.web.telegram.org/apiws": true, "wss://kws4-1.web.telegram.org/apiws": true}
	for _, svc := range clientQuickCheckServices {
		svc.ServiceTag = clientQuickCheckServiceTag(svc.Name)
		if svc.ServiceTag != "telegram" {
			continue
		}
		if !want[svc.URL] || svc.Category != "Blocked" || !svc.TelegramWeb {
			t.Fatalf("unexpected Telegram probe %+v", svc)
		}
		delete(want, svc.URL)
		if got := catalogQuickCheckRoute(svc, []string{"telegram.org"}); got != clientQuickCheckRouteVPN {
			t.Fatalf("automatic mode: %s routed to %s", svc.URL, got)
		}
		for _, policy := range []string{FreeAccessMethodDirect, FreeAccessMethodVPN} {
			settings := GlobalAppSettings{RoutingMode: RoutingModeBlockedOnly, FreeAccessMethods: map[string]string{"telegram": policy}}
			if got := (&App{}).clientQuickCheckExpectedRoute(settings, nil, svc); got != policy {
				t.Fatalf("manual policy %s: %s routed to %s", policy, svc.URL, got)
			}
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing probes: %v", want)
	}
}
