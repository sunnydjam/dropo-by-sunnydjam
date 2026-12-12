package ownedprofile

import (
	"dropocore/dnspolicy"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"
)

const reserveTestPrimary = "vless://11111111-2222-3333-4444-555555555555@193.233.88.97:443?type=xhttp&security=tls&sni=cdn.droponevedimka.ru&host=cdn.droponevedimka.ru&path=%2Fmanaged%2Fv1%2Ffree&encryption=none&dropo_expiry=0"

func TestManagedGroupsKeepPersonalSourcesAndOwnReserveOrder(t *testing.T) {
	boost := strings.ReplaceAll(strings.ReplaceAll(reserveTestPrimary, "%2Ffree", "%2Fboost"), "expiry=0", "expiry=2000")
	_, freeRelay, _ := Pair(Free, reserveTestPrimary)
	_, boostRelay, _ := Pair(Boost, boost)
	sources := []Source{
		{ID: "free-relay", Provider: FreeReserve, URI: freeRelay, Disabled: true},
		{ID: "personal"},
		{ID: "turbo", Provider: Boost, URI: boost},
		{ID: "free", Provider: Free, URI: reserveTestPrimary},
		{ID: "turbo-relay", Provider: BoostReserve, URI: boostRelay},
	}
	plan := Candidates(sources, time.Unix(1000, 0))
	want := []string{"personal",
		MoscowCandidateID(Boost, XHTTP), MoscowCandidateID(Boost, Reality), MoscowCandidateID(Boost, Hysteria), SecondaryCandidateID(Boost, XHTTP), SecondaryCandidateID(Boost, Reality), SecondaryCandidateID(Boost, Hysteria), Boost + "-fi-tcp" + IPv6Suffix, Boost + MainSuffix + IPv6Suffix, Boost + ExtraSuffix + IPv6Suffix, Boost + "-fi-tcp", Boost + MainSuffix, Boost + ExtraSuffix, Boost + ResidentialSuffix,
		MoscowCandidateID(Free, XHTTP), MoscowCandidateID(Free, Reality), MoscowCandidateID(Free, Hysteria), SecondaryCandidateID(Free, XHTTP), SecondaryCandidateID(Free, Reality), SecondaryCandidateID(Free, Hysteria), Free + "-lv-quic" + IPv6Suffix, Free + MainSuffix + IPv6Suffix, Free + ExtraSuffix + IPv6Suffix, Free + "-lv-quic", Free + MainSuffix, Free + ExtraSuffix, Free + ResidentialSuffix,
	}
	if len(plan) != len(want) {
		t.Fatalf("expected %d candidates, got %d", len(want), len(plan))
	}
	for i, candidate := range plan {
		if candidate.ID != want[i] || (i >= 1 && i <= 13 && candidate.OwnerID != "turbo") || (i >= 14 && candidate.OwnerID != "free") {
			t.Fatalf("incorrect candidate ownership or order at index %d", i)
		}
	}
	order, ok := Move(sources, "free", 0)
	if !ok || len(order) != len(sources) || order[0] != 3 || order[1] != 0 || order[2] != 1 {
		t.Fatal("reordering did not move an entire group or affected the personal source")
	}
	sources[3].Disabled = true
	plan = Candidates(sources, time.Unix(2001, 0))
	if len(plan) != 1 || plan[0].ID != "personal" {
		t.Fatal("disabled Free or expired Turbo left a reserve active")
	}
}

func TestDirectReserveCompatibilityWithController(t *testing.T) {
	const fiKey = "cec3ca12-ad4b-4714-a401-a31c79362f07"
	const lvKey = "iUhknX5NjVWE2kSZjzYHqxHCSZnivpjJfBZCuCKrbUM"
	const lvVLESS = "5528f6e8-5768-4736-9c6c-608475e5a2dc"
	const fiHysteria = "4YNB5dgsEZB77M9N_uLLJ6DWpXkYQl7PlIZjYns62rc"
	paid := strings.NewReplacer("%2Ffree", "%2Fboost", "expiry=0", "expiry=4102444800").Replace(reserveTestPrimary)
	for _, tier := range []struct{ id, raw, host, port, legacyKey string }{
		{Boost, paid, FinlandIngressHostname, "2444", fiKey},
		{Free, reserveTestPrimary, dnspolicy.LatviaHostname, "2443", lvKey},
	} {
		routes := DirectReserves(tier.id, tier.raw, time.Now())
		if len(routes) != 3 {
			t.Fatal("expected three regional transports")
		}
		seen := map[string]string{}
		for _, route := range routes {
			key, err := url.Parse(route.URI)
			port := tier.port
			if route.Ingress == XHTTP {
				port = "2446"
			}
			if err != nil || key.Hostname() != tier.host || key.Port() != port {
				t.Fatalf("%s %s: wrong regional endpoint", tier.id, route.Ingress)
			}
			seen[route.Ingress] = key.User.Username()
		}
		primary, _ := url.Parse(tier.raw)
		if len(seen) != 3 || seen[RegionalIngress(tier.id)] != tier.legacyKey || seen[XHTTP] != seen[Reality] || seen[Reality] == primary.User.Username() || seen[Hysteria] == primary.User.Username() {
			t.Fatal("regional credential partition does not match the backend")
		}
		if tier.id == Free && seen[Reality] != lvVLESS || tier.id == Boost && seen[Hysteria] != fiHysteria {
			t.Fatal("derived transport key differs from the server fixture")
		}
	}
	boost := strings.ReplaceAll(strings.ReplaceAll(reserveTestPrimary, "%2Ffree", "%2Fboost"), "expiry=0", "expiry=2000")
	if len(DirectReserves(Boost, boost, time.Unix(2001, 0))) != 0 || len(DirectReserves("personal", reserveTestPrimary, time.Now())) != 0 {
		t.Fatal("expired Boost or a personal source acquired a managed reserve")
	}
}

func TestOwnedReservePreservesIdentityPoolAndExpiry(t *testing.T) {
	for _, primary := range []string{Free, Boost} {
		raw := reserveTestPrimary
		if primary == Boost {
			raw = strings.ReplaceAll(strings.ReplaceAll(raw, "%2Ffree", "%2Fboost"), "expiry=0", "expiry=2000")
		}
		id, key, err := Pair(primary, raw)
		if err != nil {
			t.Fatal(err)
		}
		original, _ := url.Parse(raw)
		derived, _ := url.Parse(key)
		until, err := Validate(id, key)
		if err != nil || original.User.String() != derived.User.String() || original.Query().Get("dropo_expiry") != derived.Query().Get("dropo_expiry") || Family(id) != primary {
			t.Fatal("reserve changed revocable identity or lifetime")
		}
		if derived.Host != ReserveHostname+":443" || derived.Query().Get("sni") != ReserveHostname || derived.Query().Get("host") != ReserveHostname {
			t.Fatal("reserve endpoint was not pinned")
		}
		if primary == Boost && (until != 2000 || !Expired(id, key, time.Unix(2001, 0))) {
			t.Fatal("reserve bypassed Boost expiration")
		}
		if _, _, err := Pair(id, key); err == nil {
			t.Fatal("reserve was promoted to a primary")
		}
		for _, test := range []struct {
			name   string
			mutate func(*url.URL)
		}{
			{"wrong_ip", func(u *url.URL) { u.Host = "127.0.0.1:443" }},
			{"wrong_sni", func(u *url.URL) { q := u.Query(); q.Set("sni", "cdn.droponevedimka.ru"); u.RawQuery = q.Encode() }},
			{"wrong_host", func(u *url.URL) { q := u.Query(); q.Set("host", "dropo.fun"); u.RawQuery = q.Encode() }},
			{"plaintext", func(u *url.URL) { q := u.Query(); q.Set("security", "none"); u.RawQuery = q.Encode() }},
			{"insecure", func(u *url.URL) { q := u.Query(); q.Set("allowInsecure", "1"); u.RawQuery = q.Encode() }},
			{"duplicate", func(u *url.URL) { u.RawQuery += "&security=tls" }},
			{"cross_pool", func(u *url.URL) {
				q := u.Query()
				if primary == Free {
					q.Set("path", "/managed/v1/boost")
				} else {
					q.Set("path", "/managed/v1/free")
				}
				u.RawQuery = q.Encode()
			}},
			{"transport_extra", func(u *url.URL) {
				q := u.Query()
				q.Set("extra", `{"downloadSettings":{"address":"evil.example"}}`)
				u.RawQuery = q.Encode()
			}},
		} {
			t.Run(primary+"/"+test.name, func(t *testing.T) {
				u, _ := url.Parse(key)
				test.mutate(u)
				if _, err := Validate(id, u.String()); err == nil {
					t.Fatal("untrusted reserve accepted")
				}
			})
		}
		if _, err := Validate(primary, key); err == nil {
			t.Fatal("reserve accepted under canonical primary ID")
		}
		if _, err := Validate(id, raw); err == nil {
			t.Fatal("primary accepted under reserve ID")
		}
	}
	if _, _, err := Pair("personal", reserveTestPrimary); err == nil {
		t.Fatal("personal source converted to managed")
	}
}

func TestOwnedReserveTransportBudgetUsesOnlyExactEndpoint(t *testing.T) {
	for _, pool := range []string{"free", "boost"} {
		s := map[string]interface{}{"path": "/managed/v1/" + pool}
		if !ApplyXHTTPBudget(ReserveIPv4, 443, "tls", ReserveHostname, ReserveHostname, s) {
			t.Fatal("reserve missing carrier budget")
		}
		xmux := s["extra"].(map[string]interface{})["xmux"].(map[string]interface{})
		if xmux["maxConnections"] != 1 {
			t.Fatal("unbounded carrier count")
		}
	}
	for _, host := range []string{"dropo.fun", "evil.example"} {
		s := map[string]interface{}{"path": "/managed/v1/free"}
		if ApplyXHTTPBudget(ReserveIPv4, 443, "tls", host, host, s) || len(s) != 1 {
			t.Fatal("foreign transport changed")
		}
	}
}

func TestRegionalRoutesAcceptCachedPrimaryAndKeepTierScope(t *testing.T) {
	now := time.Unix(1000, 0)
	for _, host := range []string{legacyPrimaryIPv4, previousPrimaryIPv4, PrimaryHostname, PrimaryIPv4} {
		raw := strings.Replace(reserveTestPrimary, "@193.233.88.97", "@"+host, 1)
		if len(DirectReserves(Free, raw, now)) != 3 {
			t.Fatal("legacy Free credential did not migrate")
		}
	}
	for _, bad := range []string{"personal", FreeReserve, Boost} {
		if len(DirectReserves(bad, reserveTestPrimary, now)) != 0 {
			t.Fatal("cross-tier or unowned credential accepted")
		}
	}
}

func TestBalancedIngressAndPinnedRegionalEndpoints(t *testing.T) {
	second := 0
	for i := 0; i < 4096; i++ {
		raw := strings.Replace(reserveTestPrimary, "11111111-2222-3333-4444-555555555555", fmt.Sprintf("00000000-0000-4000-8000-%012x", i), 1)
		if AssignedSecond(raw) {
			second++
		}
		if AssignedSecond(raw) != AssignedSecond(raw+"#renewed") {
			t.Fatal("unstable assignment")
		}
	}
	if second < 1850 || second > 2250 {
		t.Fatalf("second ingress assigned %d/4096", second)
	}
	for _, tier := range []string{Free, Boost} {
		primary := reserveTestPrimary
		if tier == Boost {
			primary = strings.NewReplacer("%2Ffree", "%2Fboost", "expiry=0", "expiry=4102444800").Replace(primary)
		}
		regional := DirectReserves(tier, primary, time.Unix(1000, 0))
		routes := MoscowReserves(tier, primary, time.Unix(1000, 0))
		if len(routes) != 6 {
			t.Fatalf("managed routes %d", len(routes))
		}
		for _, r := range routes {
			u, err := url.Parse(r.URI)
			if err != nil {
				t.Fatal(err)
			}
			if !OnAssignedIngress(r.ID, true) {
				if u.Hostname() != PrimaryHostname || u.Query().Get("sni") != PrimaryHostname {
					t.Fatal("primary ingress must follow DNS on every transport")
				}
				continue
			}
			if u.Hostname() != SecondaryHostname || u.Query().Get("sni") != SecondaryHostname {
				t.Fatal("incorrect ingress identity")
			}
			var matched bool
			for _, d := range regional {
				if d.Ingress != r.Ingress {
					continue
				}
				v, _ := url.Parse(d.URI)
				q := u.Query()
				port := regionalEndpointFor(tier).port + 10
				if r.Ingress == XHTTP {
					port += 10
				}
				matched = u.Port() == fmt.Sprint(port) && u.User.String() == v.User.String() && q.Get("pbk") == v.Query().Get("pbk") && q.Get("sid") == v.Query().Get("sid") && q.Get("path") == v.Query().Get("path") && q.Get("host") == v.Query().Get("host")
			}
			if !matched {
				t.Fatal("changed scoped credentials, endpoint or transport")
			}
		}
		chosen := Candidates([]Source{{ID: "owner", Provider: tier, URI: primary, ManagedIngress: "moscow2-tcp"}}, time.Unix(1000, 0))
		if len(chosen) != 13 || !chosen[0].Preferred || chosen[0].ID != SecondaryCandidateID(tier, Reality) {
			t.Fatal("manual bootstrap did not select the exact healthy ingress")
		}
	}
}
