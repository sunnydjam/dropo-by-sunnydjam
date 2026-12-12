package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"dropocore/aicatalog"
	"dropocore/blockedlist"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// A working desync answers in well under a second; anything that needs the
	// full window is effectively blocked. Tighter budgets + more workers make
	// the whole sweep finish in a few seconds instead of ~17s.
	clientQuickCheckTimeout        = 45 * time.Second
	clientQuickCheckRequestTimeout = 5 * time.Second
	clientQuickCheckConcurrency    = 16
	// One cheap retry filters out a single transient reset while a trial plan is
	// being applied, so a service isn't mislabeled as
	// blocked — and so it doesn't spuriously trigger strategy maintenance.
	clientQuickCheckRetryDelay   = 300 * time.Millisecond
	clientQuickCheckRetryTimeout = 2 * time.Second
)

type clientQuickCheckService struct {
	Index           int
	Name            string
	URL             string
	Category        string
	ServiceTag      string
	ExpectedRoute   string
	Regional        bool
	EndpointOnly    bool
	TLSReachability bool
	TelegramWeb     bool
	systemRoute     func(context.Context, string) error
	DiscoveryIssuer string
	ProviderProbe   aicatalog.Probe
}

type clientQuickHTTPResult struct {
	Success      bool
	TLSReachable bool
	Status       int
	TimeMS       int64
	Error        string
}

type clientQuickCheckResult struct {
	Index         int    `json:"index"`
	ServiceTag    string `json:"serviceTag,omitempty"`
	Name          string `json:"name"`
	Category      string `json:"category"`
	URL           string `json:"url"`
	StatusText    string `json:"statusText"`
	Success       bool   `json:"success"`
	ProxyRescued  bool   `json:"proxyRescued"`
	ExpectedRoute string `json:"expectedRoute"`

	NormalChecked bool   `json:"normalChecked"`
	NormalSuccess bool   `json:"normalSuccess"`
	NormalStatus  int    `json:"normalStatus"`
	NormalTimeMS  int64  `json:"normalTimeMs"`
	NormalError   string `json:"normalError,omitempty"`

	ProxyChecked  bool   `json:"proxyChecked"`
	ProxySuccess  bool   `json:"proxySuccess,omitempty"`
	ProxyStatus   int    `json:"proxyStatus,omitempty"`
	ProxyTimeMS   int64  `json:"proxyTimeMs,omitempty"`
	ProxyError    string `json:"proxyError,omitempty"`
	Regional      bool   `json:"regional,omitempty"`
	RouteVerified bool   `json:"routeVerified"`
	CheckScope    string `json:"checkScope"`
}

const (
	clientQuickCheckRouteDirect = FreeAccessMethodDirect
	clientQuickCheckRouteVPN    = FreeAccessMethodVPN
	clientQuickCheckRouteZapret = FreeAccessMethodZapret
	clientQuickCheckRouteRU     = RuRouteGroupTag
)

var clientQuickCheckServices = []clientQuickCheckService{
	{Index: 0, Name: "Yandex", URL: "https://ya.ru", Category: "Direct-RU"},
	{Index: 1, Name: "Yandex Mail", URL: "https://mail.yandex.ru", Category: "Direct-RU"},
	{Index: 2, Name: "VK", URL: "https://vk.com", Category: "Direct-RU"},
	{Index: 3, Name: "Ozon", URL: "https://www.ozon.ru", Category: "Direct-RU"},
	{Index: 4, Name: "Sber", URL: "https://www.sberbank.ru", Category: "Direct-RU", Regional: true, EndpointOnly: true, TLSReachability: true},
	{Index: 5, Name: "Gosuslugi", URL: "https://www.gosuslugi.ru", Category: "Direct-RU", Regional: true},
	{Index: 6, Name: "Rutube", URL: "https://rutube.ru", Category: "Direct-RU"},
	{Index: 7, Name: "Habr", URL: "https://habr.com", Category: "Direct-RU"},
	{Index: 8, Name: "Google", URL: "https://www.google.com", Category: "Direct-Foreign"},
	{Index: 9, Name: "GitHub", URL: "https://github.com", Category: "Direct-Foreign"},
	{Index: 10, Name: "Wikipedia", URL: "https://www.wikipedia.org", Category: "Direct-Foreign"},
	{Index: 11, Name: "StackOverflow", URL: "https://stackoverflow.com", Category: "Direct-Foreign"},
	{Index: 12, Name: "Discord", URL: "https://discord.com", Category: "Blocked"},
	{Index: 13, Name: "Discord API", URL: "https://discord.com/api/v10/gateway", Category: "Blocked"},
	{Index: 14, Name: "Discord CDN", URL: "https://cdn.discordapp.com", Category: "Blocked"},
	{Index: 15, Name: "YouTube", URL: "https://www.youtube.com", Category: "Blocked"},
	{Index: 16, Name: "YouTube API", URL: "https://youtubei.googleapis.com", Category: "Blocked"},
	{Index: 17, Name: "YouTube Images", URL: "https://i.ytimg.com/generate_204", Category: "Blocked"},
	{Index: 18, Name: "YouTube video", URL: "https://redirector.googlevideo.com", Category: "Blocked"},
	{Index: 19, Name: "Instagram", URL: "https://www.instagram.com", Category: "Blocked"},
	{Index: 20, Name: "Facebook", URL: "https://www.facebook.com", Category: "Blocked"},
	{Index: 21, Name: "X", URL: "https://x.com", Category: "Blocked"},
	{Index: 22, Name: "LinkedIn", URL: "https://www.linkedin.com", Category: "Blocked"},
	{Index: 23, Name: "Spotify", URL: "https://open.spotify.com", Category: "Blocked"},
	{Index: 24, Name: "Twitch", URL: "https://www.twitch.tv", Category: "Blocked"},
	{Index: 25, Name: "Telegram Web K", URL: telegramWebPage, Category: "Blocked", TelegramWeb: true},
	{Index: 61, Name: "Telegram Web K · сообщения (DC2)", URL: "wss://kws2.web.telegram.org/apiws", Category: "Blocked", TelegramWeb: true},
	{Index: 62, Name: "Telegram Web K · медиа (DC4)", URL: "wss://kws4-1.web.telegram.org/apiws", Category: "Blocked", TelegramWeb: true},
	{Index: 26, Name: "Signal", URL: "https://signal.org", Category: "Blocked"},
	{Index: 27, Name: "WhatsApp Web", URL: "https://web.whatsapp.com", Category: "Blocked"},
	{Index: 28, Name: "WhatsApp CDN", URL: "https://static.whatsapp.net", Category: "Blocked"},
	{Index: 29, Name: "FaceTime", URL: "https://facetime.apple.com", Category: "Blocked"},
	{Index: 30, Name: "Viber", URL: "https://www.viber.com", Category: "Blocked"},
	{Index: 31, Name: "Snapchat", URL: "https://www.snapchat.com", Category: "Blocked"},
	{Index: 32, Name: "TikTok", URL: "https://www.tiktok.com", Category: "Blocked"},
	{Index: 33, Name: "ChatGPT", URL: "https://chatgpt.com", Category: "AI-VPNOnly"},
	{Index: 34, Name: "OpenAI API", URL: aicatalog.OpenAIModelsURL, Category: "AI-VPNOnly", EndpointOnly: true, ProviderProbe: aicatalog.OpenAIModels},
	{Index: 44, Name: "Claude Code API", URL: aicatalog.ClaudeModelsURL, Category: "AI-VPNOnly", EndpointOnly: true, ProviderProbe: aicatalog.ClaudeModels},
	{Index: 45, Name: "Gemini API", URL: aicatalog.GeminiDiscoveryURL, Category: "AI-VPNOnly", EndpointOnly: true, ProviderProbe: aicatalog.GeminiDiscovery},
	{Index: 60, Name: "Cursor HTTP/2", URL: aicatalog.CursorHTTP2URL, Category: "AI-VPNOnly", EndpointOnly: true, ProviderProbe: aicatalog.CursorHTTP2},
	{Index: 35, Name: "Copilot proxy", URL: "https://copilot-proxy.githubusercontent.com/_ping", Category: "AI-VPNOnly"},
	{Index: 36, Name: "Cursor API", URL: "https://api2.cursor.sh", Category: "AI-VPNOnly"},
	{Index: 37, Name: "Canva", URL: "https://www.canva.com", Category: "VPNOnly"},
	{Index: 38, Name: "Notion", URL: "https://www.notion.com", Category: "VPNOnly"},
	{Index: 39, Name: "Slack", URL: "https://slack.com", Category: "VPNOnly"},
	{Index: 40, Name: "Miro", URL: "https://miro.com", Category: "VPNOnly"},
	{Index: 41, Name: "Wix", URL: "https://www.wix.com", Category: "VPNOnly"},
	{Index: 42, Name: "Coda", URL: "https://coda.io", Category: "VPNOnly"},
	{Index: 43, Name: "Grammarly", URL: "https://www.grammarly.com", Category: "VPNOnly"},
	{Index: 46, Name: "Docker Hub", URL: "https://registry-1.docker.io/v2/", Category: "VPNOnly"},
	{Index: 47, Name: "ClickUp", URL: "https://app.clickup.com", Category: "VPNOnly"},
	{Index: 48, Name: "Manychat", URL: "https://app.manychat.com", Category: "VPNOnly"},
	{Index: 49, Name: "Help Scout", URL: "https://secure.helpscout.net", Category: "VPNOnly"},
	{Index: 50, Name: "Trello", URL: "https://trello.com", Category: "VPNOnly"},
	{Index: 51, Name: "Bitbucket", URL: "https://bitbucket.org", Category: "VPNOnly"},
	{Index: 52, Name: "Steam Store", URL: "https://store.steampowered.com", Category: "Direct-Game"},
	{Index: 53, Name: "Steam Community", URL: "https://steamcommunity.com", Category: "Direct-Game"},
	{Index: 54, Name: "Steam Static", URL: "https://clientconfig.akamai.steamstatic.com", Category: "Direct-Game"},
	{Index: 55, Name: "EA app", URL: "https://accounts.ea.com/.well-known/openid-configuration", Category: "Direct-Game", EndpointOnly: true, DiscoveryIssuer: "accounts.ea.com"},
	{Index: 56, Name: "Apex Legends", URL: "https://www.ea.com/games/apex-legends", Category: "Direct-Game"},
	{Index: 57, Name: "Epic Games", URL: "https://api.epicgames.dev/epic/oauth/v2/.well-known/openid-configuration", Category: "Direct-Game", EndpointOnly: true, DiscoveryIssuer: "https://api.epicgames.dev/epic/oauth/v2"},
	{Index: 58, Name: "Battle.net", URL: "https://oauth.battle.net/.well-known/openid-configuration", Category: "Direct-Game", EndpointOnly: true, DiscoveryIssuer: "https://oauth.battle.net"},
	{Index: 59, Name: "Riot Client", URL: "https://auth.riotgames.com/.well-known/openid-configuration", Category: "Direct-Game", EndpointOnly: true, DiscoveryIssuer: "https://auth.riotgames.com"},
}

// RunClientQuickCheck performs the in-app service availability check. It is
// intentionally native and event-driven: the UI button should not open
// PowerShell, block on a long combined output, or write the full result to app logs.
func (a *App) RunClientQuickCheck(deep bool) map[string]interface{} {
	return a.runClientQuickCheck(deep, false, clientQuickCheckServices)
}

// RunClientQuickCheckReadOnly observes the current routes without restoring the
// traffic engine, queuing strategy maintenance, changing caches or emitting
// connection-wide progress events. Guided help must never reconfigure a session.
func (a *App) RunClientQuickCheckReadOnly() map[string]interface{} {
	return a.runClientQuickCheck(false, true, clientQuickCheckServices)
}

func (a *App) runClientQuickCheck(deep, readOnly bool, serviceCatalog []clientQuickCheckService) map[string]interface{} {
	a.waitForInit()

	startedAt := time.Now()
	strategySession := a.currentRouteStrategySession()
	ctx, cancel := context.WithTimeout(context.Background(), clientQuickCheckTimeout)
	defer cancel()

	if !readOnly {
		a.ensureTransparentBypassForClientQuickCheck(strategySession)
	}

	catalog := denseClientQuickCheckServices(serviceCatalog)
	settings := GlobalAppSettings{}
	if a.storage != nil {
		settings = a.storage.GetAppSettings()
	}
	cache := a.loadServiceStrategyCache()
	var blockedDomains []string
	if NormalizeRoutingMode(settings.RoutingMode) == RoutingModeAllTraffic {
		blockedDomains, _ = blockedlist.ReadLines(filepath.Join(a.runtimeBasePath(), "bin", FiltersFolder, blockedDomainsFileName), true)
	}
	services := make([]clientQuickCheckService, 0, len(catalog))
	for i := range catalog {
		catalog[i].ServiceTag = clientQuickCheckServiceTag(catalog[i].Name)
		parsedURL, _ := url.Parse(catalog[i].URL)
		if parsedURL != nil && (protectedServiceHost(parsedURL.Hostname()) || hostInCustomVPNList(parsedURL.Hostname(), settings.CustomVPNServices)) {
			catalog[i].ExpectedRoute = clientQuickCheckRouteVPN
		} else if NormalizeRoutingMode(settings.RoutingMode) == RoutingModeAllTraffic {
			catalog[i].ExpectedRoute = catalogQuickCheckRoute(catalog[i], blockedDomains)
			if catalog[i].ExpectedRoute == "" {
				continue // Missing catalog: do not send an ambiguous probe.
			}
		} else {
			catalog[i].ExpectedRoute = a.clientQuickCheckExpectedRoute(settings, cache, catalog[i])
		}
		// Unselected service catalogs are not application failures: their
		// explicit Direct policy is the intended default. Keep representative
		// regional/foreign and game Direct guards, plus every selected non-direct
		// service.
		if !includeClientQuickCheckService(catalog[i]) {
			continue
		}
		services = append(services, catalog[i])
	}
	services = denseClientQuickCheckServices(services)
	proxyURL, vpnCommand := a.quickCheckProxyURL()
	if vpnCommand != nil && NormalizeRoutingMode(settings.RoutingMode) == RoutingModeAllTraffic {
		routeCheck := telegramQuickCheckSystemRoute(vpnCommand.Args[3])
		for i := range services {
			svc := &services[i]
			if svc.TelegramWeb && svc.ExpectedRoute == clientQuickCheckRouteVPN {
				target, _ := url.Parse(svc.URL)
				if target != nil && !protectedServiceHost(target.Hostname()) && !hostInCustomVPNList(target.Hostname(), settings.CustomVPNServices) {
					svc.systemRoute = routeCheck
				}
			}
		}
	}
	results := make([]clientQuickCheckResult, len(services))
	directClient := newQuickCheckHTTPClient(nil, settings.CustomVPNServices...)
	proxyClient := a.sessionProbeClient(proxyURL, vpnCommand)
	zapretProxyAddress := ""
	zapretUsesTUNPath := false
	tunZapretDirect := map[string]bool{}
	if a.trafficEngine != nil {
		zapretProxyAddress = a.trafficEngine.ZapretProbeProxyAddress()
		// Hide-RU sessions use the TUN-sidecar traffic plan instead of the
		// selective scoped CONNECT proxy. A normal client can check endpoint
		// reachability there, but cannot prove the packet strategy that carried it.
		zapretUsesTUNPath = settings.HideRuTraffic && a.trafficEngine.ActiveTag() != ""
	}
	if zapretUsesTUNPath {
		// Under the Windows TUN path a normal HTTP client follows the live
		// sing-box service selector before the in-process packet action runs. A
		// service still on its bootstrap VPN fallback must therefore be checked
		// and reported as VPN, never as a successful Zapret route.
		proxies, _ := a.fetchClashProxies(&http.Client{Timeout: 2 * time.Second})
		// Apply the endpoint-only scope even when the live selector snapshot is
		// unavailable. In that case the check fails closed instead of treating a
		// missing scoped proxy as route-level evidence.
		services, tunZapretDirect = clientQuickCheckEffectiveTUNRoutes(services, proxies)
	}

	emit := func(event string, payload interface{}) {
		if !readOnly {
			a.emitClientQuickCheck(event, payload)
		}
	}
	emit("client-check-start", map[string]interface{}{
		"total":    len(services),
		"proxyUrl": proxyURL,
	})

	jobs := make(chan clientQuickCheckService)
	var wg sync.WaitGroup
	workers := clientQuickCheckConcurrency
	if workers > len(services) {
		workers = len(services)
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for svc := range jobs {
				select {
				case <-ctx.Done():
					return
				default:
				}
				emit("client-check-progress", map[string]interface{}{
					"index": svc.Index,
					"name":  svc.Name,
					"url":   svc.URL,
				})
				var zapretClient *http.Client
				if svc.ExpectedRoute == clientQuickCheckRouteZapret {
					zapretClient = clientQuickCheckZapretHTTPClient(
						svc.ServiceTag,
						zapretProxyAddress,
						zapretUsesTUNPath && tunZapretDirect[svc.ServiceTag],
						directClient,
					)
				}
				result := runSingleClientQuickCheck(ctx, svc, directClient, proxyClient, zapretClient)
				results[svc.Index] = result
				emit("client-check-service", result)
			}
		}()
	}

enqueue:
	for _, svc := range services {
		select {
		case <-ctx.Done():
			break enqueue
		case jobs <- svc:
		}
	}
	close(jobs)
	wg.Wait()

	duration := time.Since(startedAt)
	completed := 0
	okCount := 0
	proxyRescued := 0
	directFailed := 0
	blockedFailed := 0
	for _, result := range results {
		if result.Name == "" {
			continue
		}
		completed++
		if result.Success {
			okCount++
		}
		if result.ProxyRescued {
			proxyRescued++
		}
		if result.ExpectedRoute == clientQuickCheckRouteDirect && !result.Success {
			directFailed++
		}
		if result.ExpectedRoute != clientQuickCheckRouteDirect && !result.Success {
			blockedFailed++
		}
	}

	sort.SliceStable(results, func(i, j int) bool {
		return results[i].Index < results[j].Index
	})
	output := formatClientQuickCheckOutput(results, proxyURL, duration, directFailed, blockedFailed, proxyRescued)
	success := completed == len(services) && blockedFailed == 0 && directFailed == 0
	if ctx.Err() == context.DeadlineExceeded {
		success = false
	}
	sessionValid := a.routeStrategySessionActive(strategySession)

	payload := map[string]interface{}{
		"success":       success,
		"checkedAt":     time.Now().UTC().Format(time.RFC3339),
		"durationMs":    duration.Milliseconds(),
		"services":      results,
		"output":        output,
		"total":         len(services),
		"completed":     completed,
		"okCount":       okCount,
		"failedCount":   completed - okCount,
		"proxyRescued":  proxyRescued,
		"directFailed":  directFailed,
		"blockedFailed": blockedFailed,
		"proxyUrl":      proxyURL,
		"sessionValid":  sessionValid,
		"readOnly":      readOnly,
	}
	if ctx.Err() != nil {
		payload["error"] = ctx.Err().Error()
	}
	// A check may outlive Stop followed by a new Start. Its report is still
	// useful to the caller, but it must never retune the new VPN session.
	if sessionValid && !readOnly {
		a.handleClientQuickCheckFailures(strategySession, results)
	}
	emit("client-check-done", payload)
	return payload
}

func (a *App) ensureTransparentBypassForClientQuickCheck(session uint64) {
	if a == nil || a.trafficEngine == nil || a.storage == nil {
		return
	}
	_ = a.commitRouteStrategySession(session, func() error {
		settings := a.storage.GetAppSettings()
		if !AnyFreeAccessServiceUsesZapret(settings) || a.trafficEngine.ActiveTag() != "" {
			return nil
		}
		if err := a.startComposedTransparentEngine(""); err != nil {
			a.writeLog(fmt.Sprintf("[ClientCheck] failed to restore Windows Unified per-service engine before service check: %v", err))
			return nil
		}
		a.writeLog("[ClientCheck] Windows Unified per-service engine checked before service test")
		return nil
	})
}

func includeClientQuickCheckService(svc clientQuickCheckService) bool {
	return strings.HasPrefix(svc.Category, "Direct") || svc.ExpectedRoute != clientQuickCheckRouteDirect
}

func denseClientQuickCheckServices(catalog []clientQuickCheckService) []clientQuickCheckService {
	services := append([]clientQuickCheckService(nil), catalog...)
	for i := range services {
		// The catalog keeps stable historical indexes for UI compatibility and
		// intentionally has gaps. Runtime result storage must always use a dense
		// index or the final services can write past the result slice.
		services[i].Index = i
	}
	return services
}

func catalogQuickCheckRoute(service clientQuickCheckService, blockedDomains []string) string {
	if aicatalog.VPNOnly(service.ServiceTag) || strings.Contains(service.Category, "VPNOnly") {
		return clientQuickCheckRouteVPN
	}
	target, err := url.Parse(service.URL)
	if err != nil || target.Hostname() == "" || len(blockedDomains) == 0 {
		return ""
	}
	domain := strings.ToLower(strings.TrimSuffix(target.Hostname(), "."))
	for domain != "" {
		if index := sort.SearchStrings(blockedDomains, domain); index < len(blockedDomains) && blockedDomains[index] == domain {
			return clientQuickCheckRouteVPN
		}
		_, next, found := strings.Cut(domain, ".")
		if !found {
			break
		}
		domain = next
	}
	return clientQuickCheckRouteDirect
}

func (a *App) clientQuickCheckExpectedRoute(settings GlobalAppSettings, cache map[string]serviceStrategyCacheEntry, svc clientQuickCheckService) string {
	if strings.Contains(svc.Category, "VPNOnly") {
		return clientQuickCheckRouteVPN
	}
	if settings.HideRuTraffic && strings.HasPrefix(svc.Category, "Direct-RU") {
		// The request enters sing-box's mixed inbound and is classified by the
		// same RU rules as application traffic. The ru-route group may resolve to
		// a dedicated RU proxy or to the subscription fallback.
		return clientQuickCheckRouteRU
	}
	if strings.HasPrefix(svc.Category, "Direct") || svc.ServiceTag == "" {
		return clientQuickCheckRouteDirect
	}
	switch method := FreeAccessServiceMethod(settings, svc.ServiceTag); method {
	case FreeAccessMethodVPN:
		return clientQuickCheckRouteVPN
	case FreeAccessMethodZapret:
		return clientQuickCheckRouteZapret
	case FreeAccessMethodDirect:
		return clientQuickCheckRouteDirect
	case FreeAccessMethodAuto:
		if cached, ok := cache[svc.ServiceTag]; ok {
			switch cached.MethodTag {
			case FreeAccessMethodVPN:
				return clientQuickCheckRouteVPN
			case FreeAccessMethodDirect:
				return clientQuickCheckRouteDirect
			}
		}
		if !FreeMethodsAllowed(settings) {
			if address, _ := a.quickCheckProxyURL(); address != "" {
				return clientQuickCheckRouteVPN
			}
			return clientQuickCheckRouteDirect
		}
		return clientQuickCheckRouteZapret
	default:
		return clientQuickCheckRouteDirect
	}
}

func clientQuickCheckEffectiveTUNRoutes(services []clientQuickCheckService, proxies map[string]clashProxyInfo) ([]clientQuickCheckService, map[string]bool) {
	result := append([]clientQuickCheckService(nil), services...)
	directSelectors := map[string]bool{}
	for i := range result {
		if result[i].ExpectedRoute != clientQuickCheckRouteZapret || result[i].ServiceTag == "" {
			continue
		}
		// The plain client traverses the live TUN selector, which background
		// validation may change while the request is in flight. It proves endpoint
		// reachability, but unlike the scoped CONNECT probe it cannot prove which
		// transport carried that individual request.
		result[i].EndpointOnly = true
		selector, ok := proxies[ServiceBypassGroupTag(result[i].ServiceTag)]
		if ok && selector.Now == "direct" {
			directSelectors[result[i].ServiceTag] = true
		} else if ok && selector.Now == "auto-select" {
			result[i].ExpectedRoute = clientQuickCheckRouteVPN
		}
	}
	return result, directSelectors
}

func runSingleClientQuickCheck(
	ctx context.Context,
	svc clientQuickCheckService,
	directClient *http.Client,
	proxyClient *http.Client,
	zapretClient *http.Client,
) clientQuickCheckResult {
	expectedRoute := svc.ExpectedRoute
	if aicatalog.VPNOnly(svc.ServiceTag) || strings.Contains(svc.Category, "VPNOnly") {
		expectedRoute = clientQuickCheckRouteVPN
	} else if expectedRoute == "" {
		expectedRoute = clientQuickCheckRouteDirect
	}
	endpointOnly := svc.EndpointOnly || svc.TelegramWeb || expectedRoute == clientQuickCheckRouteRU

	var normal clientQuickHTTPResult
	var proxy clientQuickHTTPResult
	routeClient := directClient
	if expectedRoute == clientQuickCheckRouteZapret {
		routeClient = zapretClient
	}
	usesProxy := expectedRoute == clientQuickCheckRouteVPN || expectedRoute == clientQuickCheckRouteRU
	normalChecked := !usesProxy && routeClient != nil
	proxyChecked := usesProxy && proxyClient != nil
	if normalChecked {
		normal = invokeQuickCheckURL(ctx, routeClient, svc)
	} else if expectedRoute == clientQuickCheckRouteZapret {
		normal.Error = "scoped Zapret probe proxy is unavailable"
	} else if usesProxy {
		if expectedRoute == clientQuickCheckRouteRU {
			proxy.Error = "RU route probe proxy is unavailable"
		} else {
			proxy.Error = "VPN probe proxy is unavailable"
		}
	}
	if normalChecked && !normal.Success && !svc.Regional && quickCheckRetryableError(normal.Error) {
		select {
		case <-ctx.Done():
		case <-time.After(clientQuickCheckRetryDelay):
			retryCtx, cancel := context.WithTimeout(ctx, clientQuickCheckRetryTimeout)
			retry := invokeQuickCheckURL(retryCtx, routeClient, svc)
			cancel()
			if retry.Success {
				normal = retry
			}
		}
	}
	if proxyChecked {
		proxy = invokeQuickCheckURL(ctx, proxyClient, svc)
	}

	statusText := "FAIL"
	success := false
	if expectedRoute == clientQuickCheckRouteVPN && proxyChecked && proxy.Success {
		statusText = "VPN_OK"
		success = true
	} else if expectedRoute == clientQuickCheckRouteRU && proxyChecked && proxy.Success {
		statusText = "RU_ROUTE_OK"
		success = true
	} else if expectedRoute == clientQuickCheckRouteDirect && normal.Success {
		statusText = "DIRECT_OK"
		success = true
	} else if expectedRoute == clientQuickCheckRouteZapret && normal.Success {
		statusText = "ZAPRET_OK"
		success = true
	}
	if success && endpointOnly {
		statusText = "ENDPOINT_OK"
		if normal.TLSReachable || proxy.TLSReachable {
			statusText = "TLS_REACHABLE"
		}
	}
	checkScope := "route"
	if endpointOnly {
		checkScope = "endpoint_reachability"
	}
	if success && svc.systemRoute != nil && expectedRoute == clientQuickCheckRouteVPN {
		if err := svc.systemRoute(ctx, svc.URL); err != nil {
			success = false
			statusText = "TUN_ROUTE_FAIL"
			checkScope = "windows_ipv4_route"
			normal.Error = err.Error()
		}
	}

	return clientQuickCheckResult{
		Index:         svc.Index,
		ServiceTag:    svc.ServiceTag,
		Name:          svc.Name,
		Category:      svc.Category,
		URL:           svc.URL,
		StatusText:    statusText,
		Success:       success,
		ProxyRescued:  false,
		ExpectedRoute: expectedRoute,
		NormalChecked: normalChecked,
		NormalSuccess: normal.Success,
		NormalStatus:  normal.Status,
		NormalTimeMS:  normal.TimeMS,
		NormalError:   normal.Error,
		ProxyChecked:  proxyChecked,
		ProxySuccess:  proxy.Success,
		ProxyStatus:   proxy.Status,
		ProxyTimeMS:   proxy.TimeMS,
		ProxyError:    proxy.Error,
		Regional:      svc.Regional,
		RouteVerified: !endpointOnly,
		CheckScope:    checkScope,
	}
}

// quickCheckRetryableError reports whether an error looks like a transient
// connection drop (reset/abort/timeout/EOF) that is worth a single quick retry,
// as opposed to a hard failure (e.g. DNS) where retrying just wastes time.
func quickCheckRetryableError(errText string) bool {
	if errText == "" {
		return false
	}
	lower := strings.ToLower(errText)
	for _, needle := range []string{
		"forcibly closed", "connection reset", "reset by peer", "connection was aborted",
		"deadline exceeded", "timeout", "eof", "broken pipe",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func invokeQuickCheckURL(ctx context.Context, client *http.Client, svc clientQuickCheckService) clientQuickHTTPResult {
	if svc.TelegramWeb {
		return checkTelegramWeb(ctx, client, svc.URL)
	}
	startedAt := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, svc.URL, nil)
	if err != nil {
		return clientQuickHTTPResult{TimeMS: time.Since(startedAt).Milliseconds(), Error: err.Error()}
	}
	req.Header.Set("User-Agent", "dropo-client-quick-check/2.0")
	svc.ProviderProbe.Prepare(req)
	if svc.TLSReachability || svc.ProviderProbe != 0 {
		endpointClient := *client
		endpointClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		client = &endpointClient
	}
	resp, err := client.Do(req)
	elapsed := time.Since(startedAt).Milliseconds()
	if err != nil {
		var verification *tls.CertificateVerificationError
		var untrusted x509.UnknownAuthorityError
		var invalid x509.CertificateInvalidError
		if svc.TLSReachability && errors.As(err, &verification) && len(verification.UnverifiedCertificates) > 0 &&
			verification.UnverifiedCertificates[0].VerifyHostname(req.URL.Hostname()) == nil &&
			(errors.As(err, &untrusted) || (errors.As(err, &invalid) && invalid.Reason == x509.Expired)) {
			// The endpoint answered the TLS handshake. Keep certificate verification
			// on and report reachability only, without sending an HTTP request.
			return clientQuickHTTPResult{Success: true, TLSReachable: true, TimeMS: elapsed, Error: compactProbeError(err)}
		}
		return clientQuickHTTPResult{TimeMS: elapsed, Error: compactProbeError(err)}
	}
	defer resp.Body.Close()
	if svc.ProviderProbe != 0 {
		err := svc.ProviderProbe.Verify(resp)
		result := clientQuickHTTPResult{Success: err == nil, Status: resp.StatusCode, TimeMS: time.Since(startedAt).Milliseconds()}
		if err != nil {
			result.Error = err.Error()
		}
		return result
	}
	if svc.DiscoveryIssuer != "" {
		// These public documents exercise the launcher's identity service without a login.
		const maxDocument = 64 << 10
		var document struct{ Issuer string }
		result := clientQuickHTTPResult{Status: resp.StatusCode}
		if resp.StatusCode == http.StatusOK {
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxDocument+1))
			result.Success = readErr == nil && len(body) <= maxDocument &&
				json.Unmarshal(body, &document) == nil && document.Issuer == svc.DiscoveryIssuer
		}
		if !result.Success {
			result.Error = "Unexpected identity service response"
		}
		result.TimeMS = time.Since(startedAt).Milliseconds()
		return result
	}
	_, _ = io.CopyN(io.Discard, resp.Body, 512)
	if strings.Contains(svc.Category, "VPNOnly") && resp.StatusCode >= 400 &&
		!(svc.Name == "Docker Hub" && resp.StatusCode == http.StatusUnauthorized) {
		return clientQuickHTTPResult{Status: resp.StatusCode, TimeMS: elapsed, Error: resp.Status}
	}
	return clientQuickHTTPResult{
		Success: resp.StatusCode >= 200 && resp.StatusCode < 500,
		Status:  resp.StatusCode,
		TimeMS:  elapsed,
	}
}

func newQuickCheckHTTPClient(proxy func(*http.Request) (*url.URL, error), customServices ...aicatalog.CustomService) *http.Client {
	transport := &http.Transport{
		Proxy: proxy,
		DialContext: (&net.Dialer{
			Timeout:   clientQuickCheckRequestTimeout,
			KeepAlive: 15 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   clientQuickCheckRequestTimeout,
		ResponseHeaderTimeout: clientQuickCheckRequestTimeout,
		ExpectContinueTimeout: 1 * time.Second,
		ForceAttemptHTTP2:     true,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
	}
	return &http.Client{
		Timeout:   clientQuickCheckRequestTimeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 || proxy == nil && (protectedServiceHost(req.URL.Hostname()) || hostInCustomVPNList(req.URL.Hostname(), customServices)) {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}

func clientQuickCheckZapretHTTPClient(serviceTag, proxyAddress string, tunPathActive bool, directClient *http.Client) *http.Client {
	if strings.TrimSpace(proxyAddress) != "" {
		return newServiceZapretProbeHTTPClient(serviceTag, proxyAddress)
	}
	if tunPathActive {
		return directClient
	}
	return nil
}

func (a *App) quickCheckVPNCommand() *exec.Cmd {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.isRunning || a.vpnStopping.Load() || a.cmd == nil || a.cmd.Process == nil {
		return nil
	}
	return a.cmd
}

func (a *App) quickCheckProxyURL() (string, *exec.Cmd) {
	command := a.quickCheckVPNCommand()
	if command == nil || len(command.Args) != 4 || command.Args[1] != "run" || command.Args[2] != "-c" {
		return "", nil
	}
	config, err := readJSONConfig(command.Args[3])
	if err != nil {
		return "", nil
	}
	if port := quickCheckMixedInboundPort(config); port > 0 {
		return fmt.Sprintf("http://127.0.0.1:%d", port), command
	}
	return "", nil
}

func quickCheckMixedInboundPort(config map[string]interface{}) int {
	inbounds, _ := config["inbounds"].([]interface{})
	for _, inbound := range inbounds {
		inboundMap, ok := inbound.(map[string]interface{})
		if !ok || inboundMap["type"] != "mixed" {
			continue
		}
		return mixedInboundPort(inboundMap["listen_port"])
	}
	return 0
}

func formatClientQuickCheckOutput(results []clientQuickCheckResult, proxyURL string, duration time.Duration, directFailed, blockedFailed, proxyRescued int) string {
	var b strings.Builder
	b.WriteString("dropo client quick check\n")
	if proxyURL != "" {
		b.WriteString("Mixed proxy: " + proxyURL + "\n")
	} else {
		b.WriteString("Mixed proxy: not available\n")
	}
	b.WriteString("\n")
	for _, result := range results {
		if result.Name == "" {
			continue
		}
		fmt.Fprintf(&b, "Testing %-18s %-10s %s", result.Name, strings.ToUpper(result.ExpectedRoute), result.StatusText)
		if result.NormalTimeMS > 0 {
			fmt.Fprintf(&b, " (%d ms)", result.NormalTimeMS)
		}
		if (result.ExpectedRoute == clientQuickCheckRouteVPN || result.ExpectedRoute == clientQuickCheckRouteRU) && result.ProxyTimeMS > 0 {
			fmt.Fprintf(&b, " proxy=%d ms", result.ProxyTimeMS)
		}
		if !result.Success && result.NormalError != "" {
			fmt.Fprintf(&b, " - %s", result.NormalError)
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "\nSummary\n")
	fmt.Fprintf(&b, "  Duration:      %s\n", duration.Round(time.Millisecond))
	fmt.Fprintf(&b, "  Route failed:  %d/%d\n", directFailed+blockedFailed, len(results))
	fmt.Fprintf(&b, "  Legacy proxy rescues: %d\n", proxyRescued)
	fmt.Fprintf(&b, "  Direct failed: %d\n", directFailed)
	fmt.Fprintf(&b, "  Blocked failed:%d\n", blockedFailed)
	return b.String()
}

func (a *App) emitClientQuickCheck(event string, payload interface{}) {
	if a == nil || a.isShuttingDown() {
		return
	}
	a.emitEvent(event, payload)
}

func (a *App) sessionProbeClient(proxyURL string, vpnCommand *exec.Cmd) *http.Client {
	if vpnCommand == nil || vpnCommand.Process == nil {
		return nil
	}
	var proxyClient *http.Client
	if proxyURL != "" {
		if proxyParsed, err := url.Parse(proxyURL); err == nil {
			proxyClient = newQuickCheckHTTPClient(http.ProxyURL(proxyParsed))
			transport := proxyClient.Transport.(*http.Transport)
			dial := transport.DialContext
			transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
				conn, err := dial(ctx, network, address)
				if err != nil {
					return nil, err
				}
				if a.quickCheckVPNCommand() != vpnCommand || !loopbackPeerBelongsTo(conn, vpnCommand.Process.Pid) {
					conn.Close()
					return nil, errors.New("VPN probe socket does not belong to the connected session")
				}
				return conn, nil
			}
		}
	}
	return proxyClient
}
