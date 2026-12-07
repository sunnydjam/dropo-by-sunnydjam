package dropocore

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
)

// SetAppleCatalogDirectory points catalog search and the shared route compiler
// at the read-only catalogs shipped in the app instead of the state directory.
func SetAppleCatalogDirectory(directory string) {
	if filepath.IsAbs(directory) {
		androidRuleDirectory.Store(directory)
	}
}

// BuildAppleSingBoxConfig reuses the mobile source selection and routing policy.
// catalogDirectory is the directory containing the two bundled rule sets as
// seen by the packet-tunnel provider, which runs in a separate process.
func BuildAppleSingBoxConfig(catalogDirectory string) string {
	if !filepath.IsAbs(catalogDirectory) {
		return androidSourceError("Не найден каталог правил для Apple VPN.")
	}
	result := BuildSingBoxConfig()
	var response map[string]any
	if err := json.Unmarshal([]byte(result), &response); err != nil {
		return androidSourceError("Не удалось подготовить конфигурацию Apple VPN.")
	}
	if response["success"] != true {
		return result
	}
	content, _ := response["config"].(string)
	config, err := AppleTunnelConfig(content, catalogDirectory)
	if err != nil {
		return androidSourceError("Не удалось подготовить конфигурацию Apple VPN.")
	}
	mu.Lock()
	plan := appleSourcePlan{Candidates: append([]androidSourceCandidate(nil), current.preparedSources...), Automatic: current.VPNSourceAutoSelect}
	mu.Unlock()
	response["sourcePlan"] = encode(plan)
	response["config"] = config
	return encode(response)
}

// AppleTunnelConfig also runs in the VPN extension, whose bundle has its own
// resource path. Applying this projection twice preserves the routing policy.
func AppleTunnelConfig(content, catalogDirectory string) (string, error) {
	if !filepath.IsAbs(catalogDirectory) {
		return "", errors.New("missing Apple VPN catalog directory")
	}
	return appleTunnelConfig(content, catalogDirectory)
}

func appleTunnelConfig(content, catalogDirectory string) (string, error) {
	var config map[string]any
	decoder := json.NewDecoder(strings.NewReader(content))
	decoder.UseNumber()
	if err := decoder.Decode(&config); err != nil {
		return "", err
	}
	inbounds, _ := config["inbounds"].([]any)
	if len(inbounds) != 1 {
		return "", errors.New("expected one mobile tunnel inbound")
	}
	tunnel, _ := inbounds[0].(map[string]any)
	if tunnel["type"] != "tun" {
		return "", errors.New("expected a TUN inbound")
	}
	tunnel["stack"] = "system"
	for _, key := range []string{"route", "dns"} {
		options, _ := config[key].(map[string]any)
		rules, ok := options["rules"].([]any)
		if !ok {
			return "", errors.New("missing mobile routing policy")
		}
		filtered := make([]any, 0, len(rules))
		for _, rule := range rules {
			if !androidIdentityRule(rule) {
				filtered = append(filtered, rule)
			}
		}
		options["rules"] = filtered
	}
	route := config["route"].(map[string]any)
	catalogs, _ := route["rule_set"].([]any)
	for _, entry := range catalogs {
		catalog, _ := entry.(map[string]any)
		switch catalog["tag"] {
		case "refilter-domains":
			catalog["path"] = filepath.Join(catalogDirectory, "refilter_domains.srs")
		case "refilter-ips":
			catalog["path"] = filepath.Join(catalogDirectory, "refilter_ips.srs")
		}
	}
	data, err := json.Marshal(config)
	return string(data), err
}

// Remove a package-dependent rule as a unit. Removing only an identity field
// could turn a service IP range or a negated match into a global route.
func androidIdentityRule(value any) bool {
	rule, _ := value.(map[string]any)
	for _, field := range []string{"package_name", "package_name_regex"} {
		if _, present := rule[field]; present {
			return true
		}
	}
	children, _ := rule["rules"].([]any)
	for _, child := range children {
		if androidIdentityRule(child) {
			return true
		}
	}
	return false
}

// Apple creates the routing graph in the host app and owns sockets in a separate
// extension process. Transfer only candidate metadata for this exact selector.
type appleSourcePlan struct {
	Candidates []androidSourceCandidate `json:"candidates"`
	Automatic  bool                     `json:"automatic"`
}

func InstallAppleSourcePlan(content, payload string) bool {
	var cfg struct {
		Outbounds []struct {
			Tag, Type string
			Outbounds []string
		}
	}
	var plan appleSourcePlan
	if len(payload) > 128*1024 || json.Unmarshal([]byte(payload), &plan) != nil || len(plan.Candidates) == 0 || len(plan.Candidates) > maxAndroidRuntimeSourceCandidates || json.Unmarshal([]byte(content), &cfg) != nil {
		return false
	}
	var tags []string
	for _, out := range cfg.Outbounds {
		if out.Tag == "proxy" && out.Type == "selector" {
			tags = out.Outbounds
		}
	}
	if len(tags) != len(plan.Candidates) {
		return false
	}
	seen := map[string]bool{}
	for i, c := range plan.Candidates {
		if c.ID == "" || c.NodeID == "" || seen[c.ID] || c.Tag != tags[i] || c.Tag == "direct" || c.Tag == "block" {
			return false
		}
		seen[c.ID] = true
	}
	mu.Lock()
	defer mu.Unlock()
	current.preparedSources = plan.Candidates
	current.VPNSourceAutoSelect = plan.Automatic
	current.sourceWorkCancelled = false
	applyServiceStateLocked("connected", "", "")
	return true
}

func AppleRouteSnapshot() string {
	mu.Lock()
	defer mu.Unlock()
	return encode(map[string]any{"sourceVerification": current.sourcePhase, "routeSwitchId": current.sourceSwitchID, "routeSwitchLabel": current.sourceSwitchLabel,
		"vpnResponse": androidSourceResponseLocked(current.activeSourceID), "sourceViews": mobileRouteViewsLocked()})
}
