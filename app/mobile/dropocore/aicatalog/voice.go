package aicatalog

import (
	_ "embed"
	"net/netip"
	"slices"
	"strings"
)

//go:embed openai-voice-prefixes.txt
var voiceSnapshot string

var voiceEndpoints = parseVoiceEndpoints(voiceSnapshot)

func parseVoiceEndpoints(snapshot string) []string {
	var endpoints []string
	for line := range strings.SplitSeq(snapshot, "\n") {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(line))
		if err == nil && prefix.IsSingleIP() && prefix.Addr().IsGlobalUnicast() && !prefix.Addr().IsPrivate() {
			endpoints = append(endpoints, prefix.String())
		}
	}
	return endpoints
}

// Voice rule evidence is limited to dedicated media endpoints, the documented
// UDP port and a supported client. A known hostname is handled by domain rules.
func VoiceRule(identityField string, identities []string, outbound string) map[string]any {
	return map[string]any{
		"type": "logical", "mode": "and",
		"rules": []map[string]any{
			{"network": []string{"udp"}, "port": []int{3478}, "ip_cidr": slices.Clone(voiceEndpoints), identityField: identities},
			{"domain_regex": []string{"^.+$"}, "invert": true},
		},
		"action": "route", "outbound": outbound,
	}
}
