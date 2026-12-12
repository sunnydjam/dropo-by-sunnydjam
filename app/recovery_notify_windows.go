//go:build windows

package main

import (
	"context"
	"errors"
	"golang.org/x/sys/windows"
	"math/bits"
	"net"
	"sync"
	"syscall"
)

// Pin the independent comparison to the physical uplink even while Wintun
// owns the two default routes. Windows takes IPv4's index in network order.
func recoveryPhysicalDial(ctx context.Context, n, addr string) (net.Conn, error) {
	_, index := residentialPhysicalNetwork()
	if index == 0 {
		return nil, errors.New("physical uplink unavailable")
	}
	dial := net.Dialer{Control: func(network, address string, c syscall.RawConn) error {
		const unicastInterface = 31 // IP_UNICAST_IF and IPV6_UNICAST_IF in ws2ipdef.h
		level, opt, val := windows.IPPROTO_IP, unicastInterface, int(bits.ReverseBytes32(index))
		if network == "tcp6" {
			level, opt, val = windows.IPPROTO_IPV6, unicastInterface, int(index)
		}
		var sockErr error
		err := c.Control(func(s uintptr) { sockErr = windows.SetsockoptInt(windows.Handle(s), level, opt, val) })
		if err != nil {
			return err
		}
		return sockErr
	}}
	return dial.DialContext(ctx, n, addr)
}
func recoverySystemError(err error) bool {
	return errors.Is(err, windows.WSAECONNRESET) || errors.Is(err, windows.WSAENETUNREACH) || errors.Is(err, windows.WSAEHOSTUNREACH) || errors.Is(err, windows.WSAETIMEDOUT)
}

// A static callback avoids leaking one Windows callback thunk per VPN session.
var recoveryWatchers sync.Map
var recoveryChangeCallback = windows.NewCallback(func(_, _, _ uintptr) uintptr {
	recoveryWatchers.Range(func(k, v any) bool {
		select {
		case k.(chan struct{}) <- struct{}{}:
		default:
		}
		return true
	})
	return 0
})

func recoveryNetworkChanges() (<-chan struct{}, func()) {
	events := make(chan struct{}, 1)
	recoveryWatchers.Store(events, true)
	var h windows.Handle
	err := windows.NotifyRouteChange2(windows.AF_UNSPEC, recoveryChangeCallback, nil, false, &h)
	return events, func() {
		recoveryWatchers.Delete(events)
		if err == nil {
			_ = windows.CancelMibChangeNotify2(h)
		}
	}
}
