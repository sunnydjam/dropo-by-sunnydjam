package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"dropocore/dnspolicy"
	"dropocore/ownedprofile"
	"golang.org/x/net/websocket"
)

// Opt-in acceptance on the disposable Windows guest. Place the two release
// engines next to the test executable and inject a temporary owned Free URI.
func TestTelegramWebMoscowGuest(t *testing.T) {
	raw := os.Getenv("DROPO_TELEGRAM_FREE_URI")
	if raw == "" {
		t.Skip("dedicated Hyper-V acceptance only")
	}
	t.Setenv("DROPO_TELEGRAM_FREE_URI", "") // Keep the credential out of child browser environments.
	if _, err := os.Stat(`C:\ProgramData\DropoLab\isolation.json`); err != nil || os.Getenv("COMPUTERNAME") != "DROPO-LAB" {
		t.Fatal("isolated Dropo guest required")
	}
	bins, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	routes := ownedprofile.MoscowReserves(ownedprofile.Free, raw, time.Now())
	if len(routes) != 3 {
		t.Fatal("invalid managed Free fixture")
	}
	for _, candidate := range routes {
		t.Run(candidate.Ingress, func(t *testing.T) {
			p, err := new(SubscriptionFetcher).ParseSingleLink(candidate.URI)
			if err != nil || p.Server != ownedprofile.PrimaryHostname {
				t.Fatal("expected a validated Moscow ingress")
			}
			listen, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			addr := listen.Addr().String()
			port := listen.Addr().(*net.TCPAddr).Port
			listen.Close()
			var config map[string]any
			binary := "sing-box.exe"
			if RequiresXrayBridge(p) {
				binary = "xray.exe"
				config = map[string]any{"inbounds": []any{map[string]any{"protocol": "http", "listen": "127.0.0.1", "port": port}}, "outbounds": []any{p.ToXrayOutbound("moscow")}}
			} else {
				p.Tag = "moscow"
				config = map[string]any{"inbounds": []any{map[string]any{"type": "mixed", "listen": "127.0.0.1", "listen_port": port}}, "outbounds": []any{p.ToSingboxOutbound()}, "route": map[string]any{"final": "moscow"}}
			}
			path := filepath.Join(t.TempDir(), "config.json")
			cfg, err := json.Marshal(config)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(path, cfg, 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 160*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, filepath.Join(filepath.Dir(bins), binary), "run", "-c", path)
			logFile, err := os.Create(filepath.Join(t.TempDir(), "engine.log"))
			if err != nil {
				t.Fatal(err)
			}
			defer logFile.Close()
			cmd.Stdout, cmd.Stderr = logFile, logFile
			defer func() {
				if !t.Failed() {
					return
				}
				log, _ := io.ReadAll(io.NewSectionReader(logFile, 0, 128<<10))
				message := strings.ToLower(string(log))
				for _, hint := range []string{"reality verification failed", "received real certificate", "connection refused", "connection reset", "forcibly closed", "i/o timeout", "context deadline exceeded", "tls handshake timeout", "authentication failed"} {
					if strings.Contains(message, hint) {
						t.Logf("engine reported %q", hint)
					}
				}
			}()
			if err = cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { cmd.Process.Kill(); cmd.Wait() }()
			for end := time.Now().Add(5 * time.Second); !isLoopbackPortReady(port); time.Sleep(50 * time.Millisecond) {
				if time.Now().After(end) {
					t.Fatal("engine did not start")
				}
			}
			proxy := &url.URL{Scheme: "http", Host: addr}
			client := newQuickCheckHTTPClient(http.ProxyURL(proxy))
			defer client.CloseIdleConnections()
			// Validate the exit separately, using precisely the same pinned proxy.
			req, _ := http.NewRequestWithContext(ctx, "GET", "https://api.ipify.org/", nil)
			resp, err := client.Do(req)
			if err != nil {
				t.Errorf("egress check: %v", err)
			} else {
				body, e := io.ReadAll(io.LimitReader(resp.Body, 128))
				resp.Body.Close()
				if e != nil || resp.StatusCode != 200 || strings.TrimSpace(string(body)) != dnspolicy.LatviaIPv4 {
					t.Error("unexpected Free egress")
				} else {
					t.Logf("ingress=%s:%d exit=%s", p.Server, p.ServerPort, dnspolicy.LatviaIPv4)
				}
			}
			for _, svc := range clientQuickCheckServices {
				if clientQuickCheckServiceTag(svc.Name) != "telegram" {
					continue
				}
				svc.ExpectedRoute = clientQuickCheckRouteVPN
				got := runSingleClientQuickCheck(ctx, svc, nil, client, nil)
				t.Logf("%s HTTP=%d %dms", svc.URL, got.ProxyStatus, got.ProxyTimeMS)
				if !got.Success {
					t.Errorf("%s: %s", svc.Name, got.ProxyError)
				}
			}
			verifyTelegramWebBrowser(t, ctx, proxy.String())
		})
	}
}

// A released Dropo core must already be connected in automatic mode in the
// guest. Run with no browser proxy so that DNS, Edge and WebSockets use Wintun.
func TestTelegramWebGuestTUN(t *testing.T) {
	if os.Getenv("DROPO_TELEGRAM_TUN") != "1" {
		t.Skip("dedicated Hyper-V acceptance only")
	}
	if _, err := os.Stat(`C:\ProgramData\DropoLab\isolation.json`); err != nil || os.Getenv("COMPUTERNAME") != "DROPO-LAB" {
		t.Fatal("isolated Dropo guest required")
	}
	t.Run("Edge-system-settings", func(t *testing.T) { verifyTelegramWebBrowser(t, t.Context(), "system") })
	client := newQuickCheckHTTPClient(nil)
	defer client.CloseIdleConnections()
	var mixed *http.Client
	if rawPort := os.Getenv("DROPO_TELEGRAM_MIXED_PORT"); rawPort != "" {
		port, err := strconv.ParseUint(rawPort, 10, 16)
		if err != nil || port == 0 {
			t.Fatal("invalid test mixed port")
		}
		p := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", rawPort)}
		mixed = newQuickCheckHTTPClient(http.ProxyURL(p))
		defer mixed.CloseIdleConnections()
	}
	for _, svc := range clientQuickCheckServices {
		if clientQuickCheckServiceTag(svc.Name) != "telegram" {
			continue
		}
		got := invokeQuickCheckURL(t.Context(), client, svc)
		t.Logf("%s HTTP=%d %dms", svc.URL, got.Status, got.TimeMS)
		if !got.Success {
			t.Errorf("%s: %s", svc.Name, got.Error)
		}
		if mixed != nil {
			control := invokeQuickCheckURL(t.Context(), mixed, svc)
			t.Logf("mixed control %s HTTP=%d %dms", svc.URL, control.Status, control.TimeMS)
			if !control.Success {
				t.Errorf("mixed control: %s", control.Error)
			}
		}
	}
	t.Run("Edge-without-system-proxy", func(t *testing.T) { verifyTelegramWebBrowser(t, t.Context(), "") })
}

func TestTelegramWebGuestRouteDiagnostic(t *testing.T) {
	if os.Getenv("DROPO_TELEGRAM_TUN") != "1" {
		t.Skip("dedicated Hyper-V acceptance only")
	}
	if _, err := os.Stat(`C:\ProgramData\DropoLab\isolation.json`); err != nil || os.Getenv("COMPUTERNAME") != "DROPO-LAB" {
		t.Fatal("isolated Dropo guest required")
	}
	check := telegramQuickCheckSystemRoute(os.Getenv("DROPO_TELEGRAM_CONFIG"))
	if check == nil {
		t.Fatal("active TUN is missing from the test config")
	}
	port, err := strconv.ParseUint(os.Getenv("DROPO_TELEGRAM_MIXED_PORT"), 10, 16)
	if err != nil || port == 0 {
		t.Fatal("invalid guest mixed port")
	}
	proxy := newQuickCheckHTTPClient(http.ProxyURL(&url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", port)}))
	defer proxy.CloseIdleConnections()
	for _, svc := range clientQuickCheckServices {
		if !svc.TelegramWeb {
			continue
		}
		svc.ExpectedRoute = clientQuickCheckRouteVPN
		svc.systemRoute = check
		got := runSingleClientQuickCheck(t.Context(), svc, nil, proxy, nil)
		t.Logf("%s proxy=%d Windows=%s %s", svc.URL, got.ProxyStatus, got.StatusText, got.NormalError)
		if !got.ProxySuccess || got.Success != (os.Getenv("DROPO_TELEGRAM_ROUTE_MATCH") == "1") {
			t.Errorf("unexpected Windows diagnostic: %s", got.ProxyError)
		}
	}
}

func verifyTelegramWebBrowser(t *testing.T, ctx context.Context, proxy string) {
	t.Helper()
	var browser string
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		path := filepath.Join(os.Getenv(env), "Microsoft", "Edge", "Application", "msedge.exe")
		if _, err := os.Stat(path); err == nil {
			browser = path
			break
		}
	}
	if browser == "" {
		t.Fatal("Edge is missing from the guest")
	}
	profile := t.TempDir()
	flags := []string{"--user-data-dir=" + profile, "--headless=new", "--disable-gpu", "--disable-background-networking", "--no-first-run", "--no-default-browser-check", "--lang=en-US", "--remote-debugging-address=127.0.0.1", "--remote-debugging-port=0", "--remote-allow-origins=http://localhost"}
	switch proxy {
	case "system":
	case "":
		flags = append(flags, "--no-proxy-server")
	default:
		flags = append(flags, "--proxy-server="+proxy)
	}
	cmd := exec.CommandContext(ctx, browser, append(flags, "about:blank")...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	defer func() {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			cmd.Process.Kill()
			<-done
		}
	}()
	var pages []struct{ Type, WebSocketDebuggerURL string }
	local := newQuickCheckHTTPClient(nil)
	defer local.CloseIdleConnections()
	for until := time.Now().Add(18 * time.Second); len(pages) == 0; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatal("Edge DevTools did not start")
		}
		portFile, _ := os.ReadFile(filepath.Join(profile, "DevToolsActivePort"))
		port, _ := strconv.Atoi(strings.TrimSpace(strings.SplitN(string(portFile), "\n", 2)[0]))
		if port < 1 || port > 65535 {
			continue
		}
		res, err := local.Get(fmt.Sprintf("http://127.0.0.1:%d/json/list", port))
		if err != nil {
			continue
		}
		json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&pages)
		res.Body.Close()
	}
	var target string
	for _, page := range pages {
		if page.Type == "page" {
			target = page.WebSocketDebuggerURL
			break
		}
	}
	u, err := url.Parse(target)
	if err != nil || u.Hostname() != "127.0.0.1" {
		t.Fatal("missing local DevTools page")
	}
	ws, err := websocket.Dial(target, "", "http://localhost")
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	staticRequests := make(map[string]string)
	failures := make(map[string]int)
	defer func() {
		for cause, count := range failures {
			t.Logf("Edge %s (%d)", cause, count)
		}
	}()
	request := func(id int, method string, params map[string]any) json.RawMessage {
		t.Helper()
		ws.SetDeadline(time.Now().Add(12 * time.Second))
		if err := websocket.JSON.Send(ws, map[string]any{"id": id, "method": method, "params": params}); err != nil {
			t.Fatal(err)
		}
		for {
			var reply struct {
				ID            int
				Result, Error json.RawMessage
				Method        string
				Params        struct {
					RequestID, ErrorText string
					Request              struct{ URL string }
				}
			}
			if err := websocket.JSON.Receive(ws, &reply); err != nil {
				t.Fatal(err)
			}
			if reply.ID == id {
				if len(reply.Error) > 0 {
					t.Fatalf("DevTools rejected %s", method)
				}
				return reply.Result
			}
			switch reply.Method {
			case "Network.requestWillBeSent":
				u, err := url.Parse(reply.Params.Request.URL)
				if err == nil && (u.Hostname() == "web.telegram.org" || strings.HasSuffix(u.Hostname(), ".web.telegram.org")) && len(staticRequests) < 1024 {
					staticRequests[reply.Params.RequestID] = u.Hostname() + filepath.Ext(u.Path)
				}
			case "Network.loadingFailed":
				if host := staticRequests[reply.Params.RequestID]; host != "" {
					failures[host+" "+reply.Params.ErrorText]++
				}
				delete(staticRequests, reply.Params.RequestID)
			case "Network.loadingFinished":
				delete(staticRequests, reply.Params.RequestID)
			}
		}
	}
	// Use a clean browser and wait for a real generated login QR. The Web K
	// client obtains the short-lived login token from Telegram over MTProto.
	request(1, "Network.enable", map[string]any{})
	start := time.Now()
	request(2, "Page.navigate", map[string]any{"url": telegramWebPage})
	const state = `(() => {
  const qrNodes = document.querySelectorAll('[class*="qr" i] canvas, canvas[class*="qr" i], [class*="qr" i] svg');
  const qr = [...qrNodes].some(node => {
    if (node.getBoundingClientRect().width < 120) return false;
    if (node.tagName.toLowerCase() === 'canvas') return node.width >= 120 && node.height >= 120;
    return node.querySelectorAll('rect,path,circle').length > 100;
  });
  return JSON.stringify({origin: location.origin, title: document.title, qr, resources: performance.getEntriesByType('resource').length,
    login: /log in|sign in|scan.*qr|link desktop/i.test(document.body?.innerText || '')});
})()`
	for id := 3; ; id++ {
		var data struct{ Result struct{ Value string } }
		if err := json.Unmarshal(request(id, "Runtime.evaluate", map[string]any{"expression": state, "returnByValue": true}), &data); err != nil {
			t.Fatal(err)
		}
		var view struct {
			Origin, Title string
			Login, QR     bool
			Resources     int
		}
		json.Unmarshal([]byte(data.Result.Value), &view)
		if view.Origin == "https://web.telegram.org" && view.Login && view.QR {
			t.Logf("Edge Web K rendered a login QR in %s (%d resources)", time.Since(start).Round(time.Millisecond), view.Resources)
			break
		}
		if time.Since(start) >= 100*time.Second || ctx.Err() != nil {
			t.Errorf("Edge login state: title=%q login=%t QR=%t resources=%d pending=%d", view.Title, view.Login, view.QR, view.Resources, len(staticRequests))
			break
		}
		time.Sleep(750 * time.Millisecond)
	}
	websocket.JSON.Send(ws, map[string]any{"id": 999, "method": "Browser.close"})
}
