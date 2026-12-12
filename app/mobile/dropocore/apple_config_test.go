package dropocore

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBuildAppleSingBoxConfig(t *testing.T) {
	mu.Lock()
	previous := current
	current = defaultState()
	current.BasePath = t.TempDir()
	current.Subscription = "vless://00000000-0000-0000-0000-000000000001@example.com:443?security=tls#test"
	mu.Unlock()
	t.Cleanup(func() {
		mu.Lock()
		current = previous
		mu.Unlock()
	})

	catalogDirectory := t.TempDir()
	var result struct {
		Success    bool
		Config     string
		SourcePlan string
		Error      string
	}
	if err := json.Unmarshal([]byte(BuildAppleSingBoxConfig(catalogDirectory)), &result); err != nil {
		t.Fatal(err)
	}
	if !result.Success {
		t.Fatalf("configuration failed: %s", result.Error)
	}
	var config struct {
		Inbounds []map[string]any
		Route    struct {
			Rules    []map[string]any
			RuleSets []map[string]any `json:"rule_set"`
			Final    string
		}
	}
	if err := json.Unmarshal([]byte(result.Config), &config); err != nil {
		t.Fatal(err)
	}
	if len(config.Inbounds) != 1 || config.Inbounds[0]["stack"] != "system" {
		t.Fatalf("incorrect Apple tunnel inbound: %v", config.Inbounds)
	}
	if config.Route.Final != "direct" || len(config.Route.Rules) < 3 ||
		config.Route.Rules[2]["ip_is_private"] != true || config.Route.Rules[2]["outbound"] != "direct" {
		t.Fatal("Apple configuration must preserve the direct local-network priority and default")
	}
	if strings.Contains(result.Config, `"package_name"`) || !strings.Contains(result.Config, `"openai.com"`) {
		t.Fatal("Apple configuration must retain protected domains and omit Android identities")
	}
	for _, name := range []string{"refilter_domains.srs", "refilter_ips.srs"} {
		found := false
		for _, set := range config.Route.RuleSets {
			found = found || set["path"] == filepath.Join(catalogDirectory, name)
		}
		if !found {
			t.Errorf("missing provider-side path for %s", name)
		}
	}
	if InstallAppleSourcePlan(result.Config, `{"candidates":[{"id":"x","tag":"direct","nodeId":"x"}]}`) {
		t.Fatal("accepted mismatched extension plan")
	}
	if !InstallAppleSourcePlan(result.Config, result.SourcePlan) {
		t.Fatal("provider refused the plan for the generated selector")
	}
	var session struct {
		Success    bool
		Candidates []androidSourceCandidate
	}
	if json.Unmarshal([]byte(BeginAndroidSourceSession()), &session) != nil || !session.Success || len(session.Candidates) == 0 {
		t.Fatal("extension did not start the shared selection worker's session")
	}
	if !strings.Contains(BuildSingBoxConfig(), `package_name`) {
		t.Fatal("Apple projection must not alter the Android configuration cached by the shared builder")
	}
}

func TestAppleTunnelConfigDiscardsWholePackageDependentRule(t *testing.T) {
	const original = `{
		"inbounds": [{"type":"tun", "stack":"gvisor"}],
		"route": {"rules": [
			{"type":"logical", "mode":"and", "rules":[
				{"package_name_regex":["example"], "invert":true},
				{"ip_cidr":["198.51.100.0/24"]}
			], "action":"route", "outbound":"proxy"},
			{"domain_suffix":["example.test"], "action":"route", "outbound":"proxy"}
		]},
		"dns": {"rules": [{"package_name":["example"], "action":"route", "server":"dns-remote"}]}
	}`
	result, err := appleTunnelConfig(original, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(result, `"ip_cidr"`) || strings.Contains(result, `"package_name`) ||
		!strings.Contains(result, `"domain_suffix"`) {
		t.Fatalf("unsafe projection of an Android-package rule: %s", result)
	}
}

func TestAppleProviderSelectionStatusCrossesProcessBoundary(t *testing.T) {
	mu.Lock()
	saved := current
	current = defaultState()
	mu.Unlock()
	t.Cleanup(func() { mu.Lock(); current = saved; mu.Unlock() })
	const config = `{"outbounds":[{"type":"selector","tag":"proxy","outbounds":["vpn-a","vpn-b"]}]}`
	cs := []androidSourceCandidate{{ID: "route-a", OwnerID: "turbo", Tag: "vpn-a", NodeID: "n1", Label: "Turbo MSC1", Ingress: "moscow-xhttp"}, {ID: "route-b", OwnerID: "turbo", Tag: "vpn-b", NodeID: "n2", Label: "Turbo MSC2", Ingress: "moscow2-tcp"}}
	if !InstallAppleSourcePlan(config, encode(appleSourcePlan{Candidates: cs, Automatic: true})) {
		t.Fatal("plan was refused")
	}
	var session struct{ Generation int64 }
	json.Unmarshal([]byte(BeginAndroidSourceSession()), &session)
	commit := func(idx int) bool {
		c := cs[idx]
		r := androidSourceResponse{State: "ok", SourceID: c.ID, NodeID: c.NodeID, LatencyMS: 10, CheckedAt: time.Now().UTC().Format(time.RFC3339Nano), SessionGeneration: session.Generation}
		return CommitAndroidSourceProbeBatch(session.Generation, encode([]androidSourceResponse{r}), c.ID, appleTestSelector{})
	}
	if !commit(0) {
		t.Fatal("no initial selection")
	}
	SetMobileRoutePhase(session.Generation, "recovering", nil)
	if !commit(1) {
		t.Fatal("no replacement")
	}
	SetMobileRoutePhase(session.Generation, "ok", []string{"route-b", "route-a"})
	var snapshot struct {
		SourceVerification, RouteSwitchLabel string
		RouteSwitchID                        int64
		SourceViews                          map[string]struct {
			Active bool
			Queue  []struct {
				ID     string
				Active bool
			} `json:"route_queue"`
		}
	}
	if err := json.Unmarshal([]byte(AppleRouteSnapshot()), &snapshot); err != nil {
		t.Fatal(err)
	}
	view := snapshot.SourceViews["turbo"]
	if snapshot.SourceVerification != "ok" || snapshot.RouteSwitchID == 0 || snapshot.RouteSwitchLabel != "Turbo MSC1 → Turbo MSC2" || !view.Active || len(view.Queue) != 2 || view.Queue[0].ID != "route-b" || !view.Queue[0].Active {
		t.Fatalf("%+v", snapshot)
	}
	EndAndroidSourceSession(session.Generation)
	if commit(0) {
		t.Fatal("late Apple result revived a stopped session")
	}
}

type appleTestSelector struct{}

func (appleTestSelector) SelectSourceTag(string) bool { return true }
