package trafficorchestrator

import "testing"

func TestOrdinaryMemoRespectsFullIdentityAndPlanRevision(t *testing.T) {
	plan := testPlan()
	plan.DirectRules = append(plan.DirectRules, DirectRule{ID: "manual", ProcessNames: []string{"manual.exe"}})
	c, err := NewClassifier(plan)
	if err != nil {
		t.Fatal(err)
	}
	f := FlowEvidence{Network: NetworkTCP, Port: 443, Host: "ordinary.example", Destination: "66.22.200.1", ProcessName: "chrome.exe"}
	for range 2 {
		if r := c.Classify(f); r.Matched || r.WorkNetwork || r.Direct {
			t.Fatal(r)
		}
	}
	explicit := f
	explicit.ProcessName = "manual.exe"
	if !c.Classify(explicit).Direct {
		t.Fatal("ordinary cached decision escaped its process")
	}
	for _, change := range []func(*FlowEvidence){func(f *FlowEvidence) { f.Host = "discord.com" }, func(f *FlowEvidence) { f.Destination = "192.168.1.1" }} {
		other := f
		change(&other)
		r := c.Classify(other)
		if !r.Matched && !r.WorkNetwork {
			t.Fatal("cold policy bypassed", other, r)
		}
	}
	plan.Revision++
	plan.WorkNetworks = []WorkNetworkRule{{ID: "office", DomainSuffixes: []string{f.Host}}}
	updated, err := NewClassifier(plan)
	if err != nil {
		t.Fatal(err)
	}
	if !updated.Classify(f).WorkNetwork {
		t.Fatal("stale memo survived policy change")
	}
}
func BenchmarkOrdinaryDecision(b *testing.B) {
	c, err := NewClassifier(testPlan())
	if err != nil {
		b.Fatal(err)
	}
	f := FlowEvidence{Network: NetworkTCP, Port: 443, Host: "assets.ordinary.example", Destination: "8.8.4.4", ProcessName: "browser.exe"}
	b.Run("uncached", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			c.classify(f)
		}
	})
	b.Run("warm", func(b *testing.B) {
		b.ReportAllocs()
		c.Classify(f)
		for b.Loop() {
			c.Classify(f)
		}
	})
}
