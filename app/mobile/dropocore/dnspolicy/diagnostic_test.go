package dnspolicy

import (
	"context"
	"errors"
	"net"
	"slices"
	"testing"
)

func TestDiagnosticSamplesUseFixedAddressesAndKeepFailures(t *testing.T) {
	var addresses []string
	samples := DiagnosticSamples(context.Background(), func(ctx context.Context, network, addr string) (net.Conn, error) {
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("unbounded probe")
		}
		addresses = append(addresses, addr)
		return nil, errors.New("offline")
	})
	if !slices.Equal(addresses, []string{FinlandIPv4 + ":443", BootstrapIPv4 + ":443", "1.1.1.1:443"}) {
		t.Fatal(addresses)
	}
	if len(samples) != 3 {
		t.Fatal(samples)
	}
	for _, s := range samples {
		if s.Err == nil {
			t.Fatalf("offline probe reported success: %s", s.Route)
		}
	}
}
