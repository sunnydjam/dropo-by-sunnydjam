package main

import (
	"dropocore/aicatalog"
	"slices"
)

func windowsChatGPTVoiceRule(outbound string) map[string]any {
	names := []string{"ChatGPT.exe", "chrome.exe", "msedge.exe", "firefox.exe", "brave.exe", "vivaldi.exe", "opera.exe"}
	paths := append(windowsProcessNamePatterns(names), `(?i)[\\/]Yandex[\\/]YandexBrowser[\\/]Application[\\/]browser\.exe$`)
	return aicatalog.VoiceRule("process_path_regex", paths, outbound)
}

// Refresh the managed entries in a cached Windows profile without touching
// its VPN sources, DNS resolvers or work-network rules.
func refreshWindowsAICatalog(config map[string]any) {
	ai, _ := findFreeAccessService("ai-other")
	route, _ := config["route"].(map[string]any)
	dns, _ := config["dns"].(map[string]any)
	for sectionIndex, section := range []map[string]any{route, dns} {
		rules, _ := section["rules"].([]any)
		for _, raw := range rules {
			rule, _ := raw.(map[string]any)
			names := interfaceStringSlice(rule["domain_suffix"])
			if len(names) != 0 && names[0] == ai.DomainSuffixes[0] {
				if sectionIndex == 0 {
					rule["domain_suffix"] = slices.Clone(ai.DomainSuffixes)
				} else {
					rule["domain_suffix"] = uniqueStrings(append(slices.Clone(names), ai.DomainSuffixes...))
				}
			}
			if slices.Equal(interfaceStringSlice(rule["process_name"]), []string{"Cursor.exe", "GitHubCopilot.exe"}) {
				rule["process_name"] = slices.Clone(ai.ProcessNames)
			}
		}
	}
}

// The traffic and DNS decisions must both fail closed when a cached or
// direct-only profile cannot supply a verified VPN chain.
func applyWindowsProtectedEgress(config map[string]any) {
	route, _ := config["route"].(map[string]any)
	rules, _ := route["rules"].([]any)
	outbounds, _ := config["outbounds"].([]any)
	voice := windowsChatGPTVoiceRule("proxy")
	if !protectedLinkUsesVPN(outbounds, "proxy", map[string]bool{}) {
		voice["action"] = "reject"
		delete(voice, "outbound")
	}
	firstProtected := -1
	for i, raw := range rules {
		rule, _ := raw.(map[string]any)
		if !isProtectedApplicationRule(rule) {
			continue
		}
		if firstProtected < 0 {
			firstProtected = i
		}
		tag, _ := rule["outbound"].(string)
		if !protectedLinkUsesVPN(outbounds, tag, map[string]bool{}) {
			rule["action"] = "reject"
			delete(rule, "outbound")
		}
	}
	if firstProtected >= 0 {
		route["rules"] = slices.Insert(rules, firstProtected, any(voice))
	}
	if !windowsProtectedDNSUsesVPN(config, outbounds) {
		blockWindowsProtectedDNSWithoutVPN(config)
	}
}

func windowsProtectedDNSUsesVPN(config map[string]any, outbounds []any) bool {
	dns, _ := config["dns"].(map[string]any)
	servers, _ := dns["servers"].([]any)
	primary := false
	for _, raw := range servers {
		server, _ := raw.(map[string]any)
		switch server["tag"] {
		case "dns-remote":
			primary = true
		case "dns-remote-fi", "dns-remote-lv":
		default:
			continue
		}
		detour, _ := server["detour"].(string)
		if !protectedLinkUsesVPN(outbounds, detour, map[string]bool{}) {
			return false
		}
	}
	return primary
}

func blockWindowsProtectedDNSWithoutVPN(config map[string]any) {
	dns, _ := config["dns"].(map[string]any)
	if dns == nil {
		return
	}
	rules, _ := dns["rules"].([]any)
	var domains []string
	for _, svc := range DefaultFreeAccessServices {
		if aicatalog.VPNOnly(svc.Tag) {
			domains = append(domains, svc.ExactHosts...)
			domains = append(domains, svc.DomainSuffixes...)
		}
	}
	// The builder places work and local rules before this canonical rule.
	local := slices.IndexFunc(rules, func(raw any) bool {
		rule, _ := raw.(map[string]any)
		return slices.Equal(interfaceStringSlice(rule["domain_suffix"]), LocalDomainSuffixes)
	})
	dns["rules"] = slices.Insert(rules, local+1, any(map[string]any{
		"domain_suffix": uniqueStrings(domains), "action": "reject",
	}))
}
