package main

import (
	"context"
	"crypto/rand"
	"crypto/sha1" // RFC 6455, section 4.2.2.
	"encoding/base64"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/http/httpguts"
)

const telegramWebPage = "https://web.telegram.org/k/"

func checkTelegramWeb(ctx context.Context, routed *http.Client, target string) (result clientQuickHTTPResult) {
	start := time.Now()
	defer func() { result.TimeMS = time.Since(start).Milliseconds() }()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		result.Error = compactProbeError(err)
		return
	}
	client := *routed
	client.Jar = nil
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	socket := req.URL.Scheme == "wss"
	var accept string
	if socket {
		req.URL.Scheme = "https"
		var nonce [16]byte
		rand.Read(nonce[:])
		key := base64.StdEncoding.EncodeToString(nonce[:])
		digest := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		accept = base64.StdEncoding.EncodeToString(digest[:])
		req.Header.Set("Origin", "https://web.telegram.org")
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Sec-WebSocket-Version", "13")
		req.Header.Set("Sec-WebSocket-Key", key)
		req.Header.Set("Sec-WebSocket-Protocol", "binary")
		// Upgrade uses HTTP/1.1. Preserve the selected route, loopback owner
		// check, TLS verification and timeouts from the session's transport.
		if t, ok := client.Transport.(*http.Transport); ok {
			h1 := t.Clone()
			h1.Protocols = new(http.Protocols)
			h1.Protocols.SetHTTP1(true)
			client.Transport = h1
			defer h1.CloseIdleConnections()
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		result.Error = compactProbeError(err)
		return
	}
	defer resp.Body.Close()
	result.Status = resp.StatusCode
	if socket {
		if resp.StatusCode != http.StatusSwitchingProtocols {
			result.Error = "Telegram WebSocket: " + resp.Status
			return
		}
		if !httpguts.HeaderValuesContainsToken(resp.Header.Values("Connection"), "upgrade") ||
			!httpguts.HeaderValuesContainsToken(resp.Header.Values("Upgrade"), "websocket") ||
			resp.Header.Get("Sec-WebSocket-Accept") != accept || resp.Header.Get("Sec-WebSocket-Protocol") != "binary" {
			result.Error = "Invalid Telegram WebSocket handshake"
			return
		}
	} else {
		contentType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		if resp.StatusCode != http.StatusOK || contentType != "text/html" {
			result.Error = "Unexpected Telegram Web page: " + resp.Status
			return
		}
		if !hasTelegramWebTitle(resp.Body) {
			result.Error = "Missing Telegram Web page title"
			return
		}
	}
	result.Success = true
	return
}

func hasTelegramWebTitle(body io.Reader) bool {
	tokens := html.NewTokenizer(io.LimitReader(body, 32<<10))
	for {
		switch tokens.Next() {
		case html.ErrorToken:
			return false
		case html.StartTagToken:
			name, _ := tokens.TagName()
			switch string(name) {
			case "body":
				return false
			case "title":
				return tokens.Next() == html.TextToken &&
					strings.EqualFold(strings.Join(strings.Fields(string(tokens.Text())), " "), "Telegram Web")
			}
		}
	}
}
