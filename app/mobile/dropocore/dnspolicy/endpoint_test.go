package dnspolicy

import (
	"context"
	"errors"
	"golang.org/x/net/dns/dnsmessage"
	"net"
	"net/netip"
	"testing"
	"time"
)

func TestEndpointOnlyAcceptsMatchingPublicFamily(t *testing.T) {
	name := dnsmessage.MustNewName("cdn2.droponevedimka.ru.")
	for _, s := range []string{"2a13:d201:5:108::1", "::ffff:127.0.0.1", "fd00::1", "::1", "ff02::1"} {
		m := dnsmessage.Message{Header: dnsmessage.Header{Response: true}, Questions: []dnsmessage.Question{{Name: name, Type: dnsmessage.TypeAAAA, Class: dnsmessage.ClassINET}}, Answers: []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: name, Type: dnsmessage.TypeAAAA, Class: dnsmessage.ClassINET}, Body: &dnsmessage.AAAAResource{AAAA: netip.MustParseAddr(s).As16()}}}}
		b, err := m.Pack()
		if err != nil {
			t.Fatal(err)
		}
		ips, err := typedPublicAddresses(b, name, dnsmessage.TypeAAAA)
		if (err == nil && len(ips) == 1) != (s == "2a13:d201:5:108::1") {
			t.Fatal(s, err)
		}
		if _, err := publicAddresses(b, name); err == nil {
			t.Fatal("AAAA accepted in A response")
		}
	}
}

func TestEndpointFamilyRace(t *testing.T) {
	ips := []netip.Addr{netip.MustParseAddr("148.253.209.27"), netip.MustParseAddr("2a13:d201:5:108::1")}
	for _, mode := range []string{"v6", "offline", "stall", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			calls := make(chan string, 2)
			stop := make(chan struct{})
			a, b := net.Pipe()
			defer b.Close()
			defer a.Close()
			got, err := DialEndpoint(ctx, ips, "443", func(ctx context.Context, network, addr string) (net.Conn, error) {
				calls <- addr
				if addr == "[2a13:d201:5:108::1]:443" {
					switch mode {
					case "cancel":
						cancel()
						return nil, context.Canceled
					case "stall":
						<-ctx.Done()
						close(stop)
						return nil, ctx.Err()
					case "offline":
						return nil, errors.New("no IPv6 route")
					}
				}
				return a, nil
			})
			if mode == "cancel" {
				if err == nil {
					t.Fatal("cancellation ignored")
				}
				return
			}
			if err != nil || got != a {
				t.Fatal(err)
			}
			if first := <-calls; first != "[2a13:d201:5:108::1]:443" {
				t.Fatal(first)
			}
			if mode == "v6" && len(calls) > 0 {
				t.Fatal("unnecessary IPv4")
			}
			if mode == "stall" {
				select {
				case <-stop:
				case <-ctx.Done():
					t.Fatal("lost dial not cancelled")
				}
			}
		})
	}
}
