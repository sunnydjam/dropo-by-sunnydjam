package supportprobe

import (
	"bytes"
	"context"
	"crypto/tls"
	"dropocore/dnspolicy"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

type Check struct {
	Service    string
	Route      string
	Result     string
	DurationMS int64
	HTTP       int
	Verified   bool
}

func observation(err error) string {
	if err == nil {
		return "ok"
	}
	var dns *net.DNSError
	if errors.As(err, &dns) && dns.IsNotFound {
		return "nxdomain"
	}
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return "timeout"
	}
	if strings.Contains(strings.ToLower(err.Error()), "reset") || strings.Contains(err.Error(), "forcibly closed") {
		return "reset"
	}
	return "error"
}
func SystemChecks(host string) []Check {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	started := time.Now()
	_, err := net.DefaultResolver.LookupHost(ctx, host)
	checks := []Check{{Service: host, Route: "system-dns", DurationMS: time.Since(started).Milliseconds(), Result: observation(err)}}
	if err != nil {
		return checks
	}
	started = time.Now()
	raw, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(host, "443"))
	checks = append(checks, Check{Service: host, Route: "system-tcp", DurationMS: time.Since(started).Milliseconds(), Result: observation(err)})
	if err != nil {
		return checks
	}
	defer raw.Close()
	started = time.Now()
	err = tls.Client(raw, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}).HandshakeContext(ctx)
	return append(checks, Check{Service: host, Route: "system-tls", DurationMS: time.Since(started).Milliseconds(), Result: observation(err)})
}

// Compare the same page on both paths, keeping redirects and status codes visible.
func PageCheck(parent context.Context, client *http.Client, route string) Check {
	check := Check{Service: "www.python.org", Route: route, Result: "unavailable"}
	if client == nil {
		return check
	}
	ctx, cancel := context.WithTimeout(parent, 8*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://www.python.org/", nil)
	probe := *client
	probe.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	started := time.Now()
	resp, err := probe.Do(req)
	if err == nil {
		check.HTTP = resp.StatusCode
		_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, 32<<10))
		resp.Body.Close()
	}
	check.DurationMS = time.Since(started).Milliseconds()
	check.Result = observation(err)
	if err == nil && (check.HTTP < 200 || check.HTTP >= 400) {
		check.Result = "http-error"
	}
	return check
}

// This sample includes connection setup and measures the system application path.
func TransferSample(parent context.Context, client *http.Client, upload bool) (float64, string) {
	const size = 1 << 20
	method, address := http.MethodGet, "https://speed.cloudflare.com/__down?bytes=1048576"
	var body io.Reader
	if upload {
		method, address, body = http.MethodPost, "https://speed.cloudflare.com/__up", bytes.NewReader(make([]byte, size))
	}
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return 0, "error"
	}
	req.Header.Set("Accept-Encoding", "identity")
	started := time.Now()
	if client == nil {
		return 0, "unavailable"
	}
	measured := *client
	measured.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := measured.Do(req)
	if err != nil {
		return 0, observation(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, "http-error"
	}
	n, err := io.Copy(io.Discard, io.LimitReader(resp.Body, size+1))
	if err != nil {
		return 0, observation(err)
	}
	if !upload && n != size {
		return 0, "incomplete"
	}
	return float64(size*8) / time.Since(started).Seconds() / 1e6, "ok"
}

func DirectDNSChecks(dial dnspolicy.DialContext) []Check {
	var checks []Check
	for _, sample := range dnspolicy.DiagnosticSamples(context.Background(), dial) {
		checks = append(checks, Check{Service: "example.com", Route: sample.Route, DurationMS: sample.Duration.Milliseconds(), Result: observation(sample.Err)})
	}
	return checks
}
