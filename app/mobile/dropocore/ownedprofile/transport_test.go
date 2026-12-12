package ownedprofile

import "testing"

func TestManagedBudgetCannotBeOverriddenAndDoesNotChangeOtherProviders(t *testing.T) {
	for _, path := range []string{"/managed/v1/free", "/managed/v1/boost/"} {
		s := map[string]interface{}{"path": path, "extra": map[string]interface{}{"xmux": map[string]interface{}{"maxConnections": 100}, "xPaddingBytes": "100-200"}}
		if !ApplyXHTTPBudget(PrimaryHostname, 443, "tls", "cdn.droponevedimka.ru", "cdn.droponevedimka.ru", s) {
			t.Fatal("managed endpoint not recognized")
		}
		e := s["extra"].(map[string]interface{})
		x := e["xmux"].(map[string]interface{})
		if x["maxConnections"] != 1 || x["maxConcurrency"] != 0 || e["xPaddingBytes"] != "100-200" {
			t.Fatal("carrier budget or unrelated padding changed")
		}
	}
	for _, server := range []string{"third-party.example", "193.233.88.97"} {
		s := map[string]interface{}{"path": "/legacy"}
		if ApplyXHTTPBudget(server, 443, "tls", "cdn.droponevedimka.ru", "cdn.droponevedimka.ru", s) || len(s) != 1 {
			t.Fatal("unmanaged transport changed")
		}
	}
}

func TestCurrentManagedIngressIPs(t *testing.T) {
	for _, host := range []string{SecondaryHostname, "148.253.209.27", "2a13:d201:5:108::1", "195.133.56.56", "2a0d:8480:0:33a::1", "other.example"} {
		want := host == SecondaryHostname || host == "148.253.209.27" || host == "2a13:d201:5:108::1"
		for _, tier := range []string{Free, Boost} {
			e := regionalEndpointFor(tier)
			pool := "free"
			if tier == Boost {
				pool = "boost"
			}
			budget := ApplyXHTTPBudget(host, e.port+20, "tls", SecondaryHostname, e.tlsName, map[string]any{"path": "/managed/v1/" + pool})
			reality := IsManagedReality(host, e.port+10, "tcp", "reality", SecondaryHostname, e.realityKey, e.shortID, "chrome")
			if budget != want || reality != want {
				t.Fatalf("%s %s budget %v reality %v", tier, host, budget, reality)
			}
		}
	}
}
