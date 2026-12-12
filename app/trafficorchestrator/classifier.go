package trafficorchestrator

import (
	"fmt"
	"hash/maphash"
	"net/netip"
	"path/filepath"
	"strings"
	"sync/atomic"
)

type compiledServiceRule struct {
	rule         ServiceRule
	exactHosts   map[string]struct{}
	suffixes     map[string]struct{}
	prefixes     map[netip.Prefix]struct{}
	processNames map[string]struct{}
	fingerprints map[string]struct{}
	tcpPorts     map[int]struct{}
	udpPorts     map[int]struct{}
	udpRanges    []PortRange
}

// Classifier is immutable and safe for concurrent use. A new classifier is
// built off-path and swapped together with its TrafficPlan revision.
type Classifier struct {
	seed         maphash.Seed
	ordinary     [1024]atomic.Pointer[ordinaryFlowKey]
	revision     uint64
	rules        []compiledServiceRule
	protected    []compiledServiceRule
	workNetworks []compiledWorkNetwork
	directRules  []compiledWorkNetwork
}

// Unmatched flows depend on every scalar in FlowEvidence. Keep bounded,
// revision-local negative results. Fingerprint-bearing flows take the full path.
type ordinaryFlowKey struct {
	network                    Network
	port                       int
	destination, host, process string
}

type compiledWorkNetwork struct {
	id           string
	suffixes     map[string]struct{}
	prefixes     map[netip.Prefix]struct{}
	processNames map[string]struct{}
}

// NewClassifier compiles a validated plan into matching structures.
func NewClassifier(plan TrafficPlan) (*Classifier, error) {
	if err := ValidatePlan(plan); err != nil {
		return nil, err
	}
	classifier := &Classifier{seed: maphash.MakeSeed(), revision: plan.Revision, rules: make([]compiledServiceRule, 0, len(plan.Services))}
	for _, service := range plan.Services {
		compiled := compiledServiceRule{
			rule:         service,
			exactHosts:   stringSet(service.ExactHosts, normalizeHost),
			suffixes:     stringSet(service.DomainSuffixes, normalizeHost),
			prefixes:     make(map[netip.Prefix]struct{}, len(service.IPCIDRs)),
			processNames: stringSet(service.ProcessNames, normalizeProcessIdentity),
			fingerprints: stringSet(service.Fingerprints, normalizeToken),
			tcpPorts:     intSet(service.TCPPorts),
			udpPorts:     intSet(service.UDPPorts),
			udpRanges:    append([]PortRange(nil), service.ProcessDiscoveryUDPPortRanges...),
		}
		for _, cidr := range service.IPCIDRs {
			prefix, err := netip.ParsePrefix(strings.TrimSpace(cidr))
			if err != nil {
				return nil, fmt.Errorf("compile service %s CIDR %s: %w", service.ID, cidr, err)
			}
			compiled.prefixes[prefix.Masked()] = struct{}{}
		}
		if service.VPNOnly {
			classifier.protected = append(classifier.protected, compiled)
		}
		classifier.rules = append(classifier.rules, compiled)
	}
	for _, network := range plan.WorkNetworks {
		compiled := compiledWorkNetwork{
			id: network.ID, suffixes: stringSet(network.DomainSuffixes, normalizeHost),
			prefixes: make(map[netip.Prefix]struct{}, len(network.IPCIDRs)),
		}
		for _, cidr := range network.IPCIDRs {
			prefix, _ := netip.ParsePrefix(strings.TrimSpace(cidr))
			compiled.prefixes[prefix.Masked()] = struct{}{}
		}
		classifier.workNetworks = append(classifier.workNetworks, compiled)
	}
	for _, rule := range plan.DirectRules {
		compiled := compiledWorkNetwork{
			id: rule.ID, suffixes: stringSet(rule.DomainSuffixes, normalizeHost),
			prefixes:     make(map[netip.Prefix]struct{}, len(rule.IPCIDRs)),
			processNames: stringSet(rule.ProcessNames, normalizeProcessIdentity),
		}
		for _, cidr := range rule.IPCIDRs {
			prefix, _ := netip.ParsePrefix(strings.TrimSpace(cidr))
			compiled.prefixes[prefix.Masked()] = struct{}{}
		}
		classifier.directRules = append(classifier.directRules, compiled)
	}
	return classifier, nil
}

// Revision returns the TrafficPlan revision compiled into the classifier.
func (c *Classifier) Revision() uint64 {
	if c == nil {
		return 0
	}
	return c.revision
}

// Classify gives verified application ownership the configured service policy.
// Work networks and mandatory VPN identities retain priority.
func (c *Classifier) Classify(flow FlowEvidence) Classification {
	if c == nil || (flow.Network != NetworkTCP && flow.Network != NetworkUDP) || flow.Port < 1 || flow.Port > 65535 {
		return Classification{}
	}
	if len(flow.Fingerprints) == 0 && flow.Host != "" && len(flow.Host) <= 253 && len(flow.ProcessName) <= 512 && len(flow.Destination) <= 64 {
		key := ordinaryFlowKey{flow.Network, flow.Port, flow.Destination, flow.Host, flow.ProcessName}
		slot := &c.ordinary[maphash.Comparable(c.seed, key)%uint64(len(c.ordinary))]
		if known := slot.Load(); known != nil && *known == key {
			return Classification{}
		}
		result := c.classify(flow)
		if !result.Matched && !result.WorkNetwork && !result.Direct {
			entry := key
			slot.Store(&entry)
		}
		return result
	}
	return c.classify(flow)
}

func (c *Classifier) classify(flow FlowEvidence) Classification {
	host := normalizeHost(flow.Host)
	processName := normalizeProcessIdentity(flow.ProcessName)
	fingerprints := stringSet(flow.Fingerprints, normalizeToken)
	address, addressErr := netip.ParseAddr(strings.TrimSpace(flow.Destination))
	hasAddress := addressErr == nil
	if hasAddress && (address.IsPrivate() || address.IsLoopback() || address.IsLinkLocalUnicast() || address.IsUnspecified() || address.IsMulticast()) {
		return Classification{WorkNetwork: true, WorkNetworkID: "local-private", Evidence: []string{"private-address"}}
	}
	for _, network := range c.workNetworks {
		if _, matched := longestDomainSuffix(host, network.suffixes); matched {
			return Classification{WorkNetwork: true, WorkNetworkID: network.id, Evidence: []string{"work-domain"}}
		}
		if hasAddress && longestIPPrefixBits(address, network.prefixes) >= 0 {
			return Classification{WorkNetwork: true, WorkNetworkID: network.id, Evidence: []string{"work-cidr"}}
		}
	}
	if matched := c.protectedIdentity(host, processName); matched.Matched {
		return matched
	}
	for _, rule := range c.rules {
		if rule.rule.ProcessMatchPolicy == ProcessMatchIdentity && rule.portAllows(flow.Network, flow.Port) && ownsProcess(rule.processNames, processName) {
			score, evidence, _ := rule.score(host, address, hasAddress, processName, fingerprints, flow.Port)
			return Classification{Matched: true, ServiceID: rule.rule.ID, Score: score, Evidence: evidence}
		}
	}
	for _, rule := range c.directRules {
		if ownsProcess(rule.processNames, processName) {
			return Classification{Direct: true, DirectRuleID: rule.id, Evidence: []string{"direct-process"}}
		}
		if _, matched := longestDomainSuffix(host, rule.suffixes); matched {
			return Classification{Direct: true, DirectRuleID: rule.id, Evidence: []string{"direct-domain"}}
		}
		if hasAddress && longestIPPrefixBits(address, rule.prefixes) >= 0 {
			return Classification{Direct: true, DirectRuleID: rule.id, Evidence: []string{"direct-cidr"}}
		}
	}

	type candidate struct {
		result Classification
		index  int
	}
	best := candidate{index: -1}
	tied := false
	for index, rule := range c.rules {
		if !rule.portAllows(flow.Network, flow.Port) {
			continue
		}
		score, evidence, primary := rule.score(host, address, hasAddress, processName, fingerprints, flow.Port)
		if !primary {
			continue
		}
		if score > best.result.Score {
			best = candidate{result: Classification{Matched: true, ServiceID: rule.rule.ID, Score: score, Evidence: evidence}, index: index}
			tied = false
		} else if score == best.result.Score && score > 0 && best.index >= 0 && rule.rule.ID != best.result.ServiceID {
			tied = true
		}
	}
	if tied {
		return Classification{}
	}
	return best.result
}

func (c *Classifier) protectedIdentity(host, process string) Classification {
	for _, rule := range c.protected {
		if host != "" {
			if _, ok := longestDomainSuffix(host, rule.suffixes); ok {
				return Classification{Matched: true, ServiceID: rule.rule.ID, Evidence: []string{"protected-domain"}}
			}
		}
		if ownsProcess(rule.processNames, process) {
			return Classification{Matched: true, ServiceID: rule.rule.ID, Evidence: []string{"protected-process"}}
		}
	}
	return Classification{}
}

func (r compiledServiceRule) portAllows(network Network, port int) bool {
	if network == NetworkTCP && len(r.tcpPorts) > 0 {
		_, ok := r.tcpPorts[port]
		return ok
	}
	if network == NetworkUDP && (len(r.udpPorts) > 0 || len(r.udpRanges) > 0) {
		if _, ok := r.udpPorts[port]; ok {
			return true
		}
		for _, portRange := range r.udpRanges {
			if port >= portRange.First && port <= portRange.Last {
				return true
			}
		}
		return false
	}
	return true
}

func (r compiledServiceRule) score(host string, address netip.Addr, hasAddress bool, processName string, fingerprints map[string]struct{}, port int) (int, []string, bool) {
	score := 0
	primary := false
	var evidence []string
	hostMatched := false
	fingerprintMatched := false
	processMatched := false
	if _, ok := r.exactHosts[host]; ok && host != "" {
		score += 120
		primary = true
		hostMatched = true
		evidence = append(evidence, "exact-host")
	}
	if host != "" {
		if suffix, matched := longestDomainSuffix(host, r.suffixes); matched {
			score += 90 + min(len(strings.Split(suffix, ".")), 9)
			primary = true
			hostMatched = true
			evidence = append(evidence, "domain-suffix")
		}
	}
	for fingerprint := range fingerprints {
		if _, ok := r.fingerprints[fingerprint]; ok {
			// Generic transports cannot identify a service on a shared edge.
			switch fingerprint {
			case "stun", "tls-client-hello", "http-request", "quic-initial":
				if !hostMatched {
					owned := ownsProcess(r.processNames, processName)
					if host != "" || processName == "" || !owned {
						continue
					}
				}
			}
			score += 110
			primary = true
			fingerprintMatched = true
			evidence = append(evidence, "protocol-fingerprint")
			break
		}
	}
	if processName != "" {
		if ownsProcess(r.processNames, processName) {
			score += 10
			processMatched = true
			evidence = append(evidence, "process")
			if r.rule.ProcessMatchPolicy == ProcessMatchIdentity {
				score += 100
				primary = true
				evidence = append(evidence, "process-identity")
			}
		}
	}
	if hasAddress {
		bestBits := longestIPPrefixBits(address, r.prefixes)
		if bestBits >= 0 {
			allowIP := false
			switch r.rule.IPMatchPolicy {
			case IPMatchRequireContext:
				allowIP = hostMatched || fingerprintMatched || processMatched
			case IPMatchHostless:
				allowIP = host == ""
			}
			if allowIP {
				score += 65 + min(bestBits/8, 20)
				primary = true
				evidence = append(evidence, "destination-cidr")
			}
		}
	}
	if primary {
		score += 2
		evidence = append(evidence, fmt.Sprintf("port:%d", port))
	}
	return score, evidence, primary
}

func longestDomainSuffix(host string, suffixes map[string]struct{}) (string, bool) {
	for candidate := host; candidate != ""; {
		if _, exists := suffixes[candidate]; exists {
			return candidate, true
		}
		dot := strings.IndexByte(candidate, '.')
		if dot < 0 {
			break
		}
		candidate = candidate[dot+1:]
	}
	return "", false
}

func longestIPPrefixBits(address netip.Addr, prefixes map[netip.Prefix]struct{}) int {
	if len(prefixes) == 0 || !address.IsValid() {
		return -1
	}
	for bits := address.BitLen(); bits >= 0; bits-- {
		if _, exists := prefixes[netip.PrefixFrom(address, bits).Masked()]; exists {
			return bits
		}
	}
	return -1
}

func stringSet(values []string, normalize func(string) string) map[string]struct{} {
	result := make(map[string]struct{}, len(values))
	for _, value := range values {
		if normalized := normalize(value); normalized != "" {
			result[normalized] = struct{}{}
		}
	}
	return result
}

func intSet(values []int) map[int]struct{} {
	result := make(map[int]struct{}, len(values))
	for _, value := range values {
		result[value] = struct{}{}
	}
	return result
}

func normalizeHost(value string) string {
	value = strings.TrimSpace(strings.ToLower(value))
	value = strings.TrimSuffix(value, ".")
	value = strings.TrimPrefix(value, ".")
	if value == "" || strings.ContainsAny(value, " /\\\t\r\n") {
		return ""
	}
	return value
}

func normalizeProcessIdentity(value string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(value), "\\", "/"))
}

func ownsProcess(identities map[string]struct{}, process string) bool {
	if process == "" {
		return false
	}
	if _, ok := identities[process]; ok {
		return true
	}
	_, ok := identities[normalizeProcessName(process)]
	return ok
}

func normalizeProcessName(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	// Flow evidence on Windows contains backslash-delimited executable paths.
	// Keep classification deterministic when the same plan/tests are evaluated
	// on Linux or macOS, where filepath.Base only recognizes '/'.
	value = strings.ReplaceAll(value, `\`, "/")
	return strings.ToLower(filepath.Base(value))
}

func normalizeToken(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func domainMatches(host, suffix string) bool {
	return host == suffix || strings.HasSuffix(host, "."+suffix)
}
