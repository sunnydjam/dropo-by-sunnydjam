//go:build !windows

package main

import (
	"context"
	"errors"
	"net"
)

func recoveryPhysicalDial(context.Context, string, string) (net.Conn, error) {
	return nil, errors.New("Windows physical routing required")
}

func recoveryNetworkChanges() (<-chan struct{}, func()) { return nil, func() {} }
func recoverySystemError(error) bool                    { return false }
