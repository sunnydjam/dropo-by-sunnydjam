package main

import (
	"dropocore/ownedprofile"
	"testing"
)

func TestManagedIngressDualStack(t *testing.T) {
	for _, host := range []string{ownedprofile.PrimaryHostname, ownedprofile.SecondaryHostname, "other.example"} {
		managed := host != "other.example"
		p := ProxyConfig{Type: "vless", Server: host, Network: "xhttp"}
		stream := p.ToXrayOutbound("probe")["streamSettings"].(map[string]any)
		sock, _ := stream["sockopt"].(map[string]any)
		race, _ := sock["happyEyeballs"].(map[string]any)
		if (race["prioritizeIPv6"] == true && race["tryDelayMs"] == 250 && sock["domainStrategy"] == "UseIP") != managed {
			t.Fatal(host, stream)
		}
		p.Type = "hysteria2"
		r, _ := p.ToSingboxOutbound()["domain_resolver"].(map[string]any)
		if (r["strategy"] == "prefer_ipv6" && r["server"] == "dns-direct") != managed {
			t.Fatal(host, r)
		}
	}
}
