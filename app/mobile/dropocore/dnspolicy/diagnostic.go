package dnspolicy

import (
	"context"
	"dropocore/regionmap"
	"golang.org/x/net/dns/dnsmessage"
	"time"
)

type DiagnosticSample struct {
	Route    string
	Duration time.Duration
	Err      error
}

// Only this fixed public control name is sent to the independent control resolver.
// Diagnostic transports never become candidates for application traffic.
func DiagnosticSamples(ctx context.Context, dial DialContext) []DiagnosticSample {
	name := dnsmessage.MustNewName("example.com.")
	query := dnsmessage.Message{Header: dnsmessage.Header{RecursionDesired: true}, Questions: []dnsmessage.Question{{Name: name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}}}
	wire, _ := query.Pack()
	endpoints := []struct{ route, host, ip string }{{"direct-doh-fi", FinlandHostname, regionmap.Current().Finland}, {"direct-doh-ru", Hostname, BootstrapIPv4}, {"direct-doh-cloudflare", "cloudflare-dns.com", "1.1.1.1"}}
	samples := make([]DiagnosticSample, 0, len(endpoints))
	for _, e := range endpoints {
		attempt, cancel := context.WithTimeout(ctx, 3*time.Second)
		started := time.Now()
		_, err := (Resolver{Dial: dial}).exchange(attempt, Endpoint{Hostname: e.host, Port: 443, Path: QueryPath}, e.ip, wire, name)
		samples = append(samples, DiagnosticSample{e.route, time.Since(started), err})
		cancel()
	}
	return samples
}
