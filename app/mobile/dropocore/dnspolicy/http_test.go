package dnspolicy

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestInfrastructureUsesDNSHostnameAndVerifiesTLS(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "api.droponevedimka.ru" {
			t.Error("HTTP host changed")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	transport := InfrastructureTransport()
	transport.TLSClientConfig = server.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != "api.droponevedimka.ru:443" {
			t.Errorf("dial address = %s", address)
		}
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport}
	// The fixture is trusted but does not cover the requested deployment name.
	if response, err := client.Get("https://api.droponevedimka.ru/healthz"); err == nil {
		response.Body.Close()
		t.Fatal("accepted TLS for a different hostname")
	}
}
