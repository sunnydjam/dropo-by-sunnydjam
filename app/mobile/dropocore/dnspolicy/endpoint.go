package dnspolicy

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// LookupEndpoint is for managed transport hosts only. Never change the
// address policy of application, private, or work-network requests.
func (r Resolver) LookupEndpoint(parent context.Context, host string) ([]netip.Addr, error) {
	r.DualStackBootstrap = true
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	type reply struct {
		v6  bool
		ips []netip.Addr
	}
	ch := make(chan reply, 2)
	for _, typ := range []dnsmessage.Type{dnsmessage.TypeAAAA, dnsmessage.TypeA} {
		go func(q dnsmessage.Type) {
			ips, _ := r.lookupType(ctx, host, q)
			ch <- reply{q == dnsmessage.TypeAAAA, ips}
		}(typ)
	}
	var v6, v4 []netip.Addr
	var wait <-chan time.Time
	for i := 0; i < 2; i++ {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-wait:
			return append(v6, v4...), nil
		case res := <-ch:
			if res.v6 {
				v6 = res.ips
			} else {
				v4 = res.ips
			}
			if len(res.ips) > 0 && i == 0 {
				wait = time.After(250 * time.Millisecond)
			}
		}
	}
	if len(v6)+len(v4) == 0 {
		return nil, errors.New("no public VPN endpoint")
	}
	return append(v6, v4...), nil
}

// DialEndpoint races only TCP handshakes, never user requests. The losing
// socket is closed even when cancellation races with successful connection.
func DialEndpoint(parent context.Context, ips []netip.Addr, port string, dial DialContext) (net.Conn, error) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	var v6, v4 []netip.Addr
	for _, ip := range ips {
		if !Public(ip) || ip.Is4In6() {
			continue
		}
		if ip.Is6() {
			v6 = append(v6, ip)
		} else {
			v4 = append(v4, ip.Unmap())
		}
	}
	type result struct {
		conn net.Conn
		err  error
	}
	done := make(chan result)
	start := func(addresses []netip.Addr) {
		go func() {
			var c net.Conn
			var err error
			for _, ip := range addresses {
				if ctx.Err() != nil {
					return
				}
				c, err = dial(ctx, "tcp", net.JoinHostPort(ip.String(), port))
				if err == nil {
					break
				}
			}
			select {
			case done <- result{c, err}:
			case <-ctx.Done():
				if c != nil {
					c.Close()
				}
			}
		}()
	}
	var delay <-chan time.Time
	pending := 0
	if len(v6) > 0 {
		start(v6)
		pending++
		if len(v4) > 0 {
			delay = time.After(250 * time.Millisecond)
		}
	} else if len(v4) > 0 {
		start(v4)
		pending++
	}
	last := errors.New("no public VPN endpoint")
	for pending > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-delay:
			start(v4)
			pending++
			delay = nil
		case r := <-done:
			pending--
			if r.err == nil {
				if parent.Err() != nil {
					r.conn.Close()
					return nil, parent.Err()
				}
				return r.conn, nil
			}
			last = r.err
			if delay != nil {
				start(v4)
				pending++
				delay = nil
			}
		}
	}
	return nil, last
}
