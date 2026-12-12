package main

import (
	"slices"
	"testing"
)

func TestCachedProtectedCatalogUpdateAndFailClosedEgress(t *testing.T) {
	legacy := []string{"githubcopilot.com", "cursor.com", "gemini.google.com"}
	for _, test := range []struct {
		name      string
		viaVPN    bool
		dnsDetour string
	}{
		{"available", true, "proxy"},
		{"unsafe-selector", false, "proxy"},
		{"unsafe-resolver", true, "direct"},
	} {
		t.Run(test.name, func(t *testing.T) {
			exit := "vpn"
			if !test.viaVPN {
				exit = "direct"
			}
			cachedDomain := map[string]any{"domain_suffix": legacy, "action": "route", "outbound": "proxy"}
			cachedProcess := map[string]any{"process_name": []string{"Cursor.exe", "GitHubCopilot.exe"}, "action": "route", "outbound": "proxy"}
			protectedDNS := map[string]any{"domain_suffix": legacy, "action": "route", "server": "dns-remote"}
			workDNS := map[string]any{"domain_suffix": []string{"corp.example"}, "action": "route", "server": "work-dns"}
			route := map[string]any{"rules": []any{map[string]any{"ip_is_private": true, "outbound": "direct"}, cachedDomain, cachedProcess}, "final": "direct"}
			dns := map[string]any{"rules": []any{workDNS, map[string]any{"domain_suffix": LocalDomainSuffixes, "server": "dns-local"}, protectedDNS}, "final": "dns-direct"}
			dns["servers"] = []any{
				map[string]any{"tag": "dns-remote", "detour": "proxy"},
				map[string]any{"tag": "dns-remote-fi", "detour": test.dnsDetour},
			}
			config := map[string]any{"route": route, "dns": dns, "outbounds": []any{
				map[string]any{"type": "selector", "tag": "proxy", "outbounds": []string{exit}},
				map[string]any{"type": "vless", "tag": "vpn"},
				map[string]any{"type": "direct", "tag": "direct"},
			}}

			refreshWindowsAICatalog(config)
			applyWindowsProtectedEgress(config)
			applyWindowsProtectedProcessMatching(route)
			for _, host := range []string{"cursorvm.com", "anysphere-binaries.s3.us-east-1.amazonaws.com",
				"antigravity.google", "cloudcode-pa.googleapis.com", "businessaicode.googleapis.com"} {
				if !slices.Contains(interfaceStringSlice(cachedDomain["domain_suffix"]), host) ||
					!slices.Contains(interfaceStringSlice(protectedDNS["domain_suffix"]), host) {
					t.Errorf("%s: stale active route or DNS", host)
				}
			}
			if !isProtectedApplicationRule(cachedDomain) || len(interfaceStringSlice(cachedProcess["process_path_regex"])) != 5 {
				t.Fatal("managed AI identities were lost during cache upgrade")
			}
			rules := route["rules"].([]any)
			voice := rules[1].(map[string]any)
			if voice["type"] != "logical" || (voice["outbound"] == "proxy") != test.viaVPN ||
				(cachedDomain["outbound"] == "proxy") != test.viaVPN || route["final"] != "direct" {
				t.Fatal("protected path fell back to the direct route")
			}
			dnsRules := dns["rules"].([]any)
			reject := dnsRules[2].(map[string]any)
			if test.viaVPN && test.dnsDetour == "proxy" {
				if reject["action"] != "route" || reject["server"] != "dns-remote" {
					t.Fatal("available protected DNS was blocked")
				}
			} else if dnsRules[0].(map[string]any)["server"] != "work-dns" || reject["action"] != "reject" ||
				!slices.Contains(interfaceStringSlice(reject["domain_suffix"]), "chatgpt.com") || dns["final"] != "dns-direct" {
				t.Fatal("DNS leak guard is missing or displaced work/ordinary DNS")
			}
		})
	}
}
