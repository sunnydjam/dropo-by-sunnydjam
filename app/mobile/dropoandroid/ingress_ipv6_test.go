package dropoandroid

import (
	"context"
	"net"
	"testing"
)

func TestXHTTPPhysicalBootstrapDualStack(t *testing.T) {
	session := newXHTTPSocketSession(func(int32) error { return nil }, nil)
	t.Cleanup(session.close)
	fixture := &rotationDNSFixture{result: "127.0.0.1\n148.253.209.27\nfd00::1\n2a13:d201:5:108::1"}
	session.localDNS = fixture
	attempts := make(chan string, 4)
	dial := func(_ context.Context, network, address string) (net.Conn, error) {
		attempts <- network + " " + address
		a, b := net.Pipe()
		b.Close()
		return a, nil
	}
	conn, err := session.dialInfrastructure(context.Background(), dial, "tcp", "dns.droponevedimka.ru:443")
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if fixture.network != "ip" || len(attempts) != 1 || <-attempts != "tcp [2a13:d201:5:108::1]:443" {
		t.Fatal("wrong physical endpoint order")
	}
}
