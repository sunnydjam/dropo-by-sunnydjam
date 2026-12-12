package dnspolicy

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync"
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
			if len(v6)+len(v4) > 0 {
				return append(v6, v4...), nil
			}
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
				// TUN exclusions need both families, even when one DNS response is slow.
				wait = time.After(1250 * time.Millisecond)
			}
		}
	}
	if len(v6)+len(v4) == 0 {
		return nil, errors.New("no public VPN endpoint")
	}
	return append(v6, v4...), nil
}

// DialHost starts both DNS queries immediately. A late answer remains useful
// until a connection wins. No application payload is ever raced.
func (r Resolver) DialHost(parent context.Context, host, port string, dial DialContext) (net.Conn, error) {
	r.DualStackBootstrap = true
	return dialFamilies(parent, port, dial, func(ctx context.Context, v6 bool) []netip.Addr {
		q := dnsmessage.TypeA
		if v6 {
			q = dnsmessage.TypeAAAA
		}
		ips, _ := r.lookupType(ctx, host, q)
		return ips
	})
}

// DialEndpoint uses addresses already resolved by the physical network.
func DialEndpoint(parent context.Context, ips []netip.Addr, port string, dial DialContext) (net.Conn, error) {
	return dialFamilies(parent, port, dial, func(context.Context, bool) []netip.Addr { return ips })
}

func dialFamilies(parent context.Context, port string, dial DialContext, resolve func(context.Context, bool) []netip.Addr) (net.Conn, error) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	type result struct {
		conn net.Conn
		err  error
	}
	results := make(chan result)
	v6Failed := make(chan struct{})
	// Start the grace period when the first DNS reply arrives. DNS latency
	// should not consume the TCP fallback budget.
	firstReply := sync.OnceValue(func() time.Time { return time.Now().Add(250 * time.Millisecond) })
	for _, v6 := range []bool{true, false} {
		go func() {
			ips := resolve(ctx, v6)
			deadline := firstReply()
			if !v6 {
				timer := time.NewTimer(time.Until(deadline))
				defer timer.Stop()
				select {
				case <-ctx.Done():
					return
				case <-v6Failed:
				case <-timer.C:
				}
			}
			var conn net.Conn
			err := errors.New("no public VPN endpoint")
			for _, ip := range ips {
				if ctx.Err() != nil {
					return
				}
				if ip.Is6() != v6 || ip.Is4In6() || !Public(ip) {
					continue
				}
				conn, err = dial(ctx, "tcp", net.JoinHostPort(ip.String(), port))
				if err == nil {
					break
				}
			}
			if v6 && err != nil {
				close(v6Failed)
			}
			select {
			case results <- result{conn, err}:
			case <-ctx.Done():
				if conn != nil {
					conn.Close()
				}
			}
		}()
	}
	var last error
	for range 2 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case r := <-results:
			if r.err == nil {
				if parent.Err() != nil {
					r.conn.Close()
					return nil, parent.Err()
				}
				return r.conn, nil
			}
			last = r.err
		}
	}
	return nil, last
}
