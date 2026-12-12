package sourceplan

import (
	"context"
	"dropocore/ownedprofile"
	"slices"
	"testing"
)

func TestRegionalIPv6PrecedesFasterIPv4AfterMoscow(t *testing.T) {
	v4 := ownedprofile.Free + ownedprofile.MainSuffix
	v6 := v4 + ownedprofile.IPv6Suffix
	m := ownedprofile.MoscowCandidateID(ownedprofile.Free, ownedprofile.XHTTP)
	p := New([]Route{{"v4", "f", v4, false}, {"v6", "f", v6, false}, {"msk", "f", m, false}})
	var tried []string
	probe := func(_ context.Context, id string) int {
		tried = append(tried, id)
		return map[string]int{"v6": 100, "v4": 5}[id]
	}
	commit := func(string) bool { return true }
	if got := p.Select(context.Background(), "", probe, commit); got != "v6" || !slices.Equal(tried, []string{"msk", "v6"}) {
		t.Fatal(got, tried)
	}
	tried = nil
	if got := p.Select(context.Background(), "v6", probe, commit); got != "v4" || !slices.Equal(tried, []string{"msk", "v4"}) {
		t.Fatal(got, tried)
	}
}

func TestMoscowDualStackPriority(t *testing.T) {
	first := ownedprofile.MoscowCandidateID(ownedprofile.Boost, ownedprofile.XHTTP)
	second := ownedprofile.SecondaryCandidateID(ownedprofile.Boost, ownedprofile.XHTTP)
	for _, tc := range []struct {
		capable, manual, reachable bool
		want                       string
	}{
		{true, false, true, "a"}, {true, true, true, "a"}, {false, false, true, "a"}, {true, false, false, "a"},
	} {
		plan := NewForNetwork([]Route{{"a", "owner", first, tc.manual}, {"b", "owner", second, false}}, tc.capable)
		if tc.capable && !tc.manual && plan.Order()[0] != "b" {
			t.Fatal("first attempt", plan.Order())
		}
		got := plan.Select(context.Background(), "", func(_ context.Context, id string) int {
			if id == "a" {
				return 10
			}
			if tc.reachable {
				return 30
			}
			return 0
		}, func(string) bool { return true })
		if got != tc.want {
			t.Error(tc, got)
		}
	}
}
