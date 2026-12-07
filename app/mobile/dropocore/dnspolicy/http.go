package dnspolicy

import (
	"net"
	"net/http"
	"time"
)

// Transport connections follow DNS while preserving HTTPS identity.
func InfrastructureTransport() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = (&net.Dialer{Timeout: 6 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	return transport
}
