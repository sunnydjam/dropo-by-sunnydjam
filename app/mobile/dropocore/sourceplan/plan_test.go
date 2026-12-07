package sourceplan

import (
	"context"
	"dropocore/ownedprofile"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestFirstThenFastestWithoutProbingOtherStages(t *testing.T) {
	m := ownedprofile.MoscowCandidateID(ownedprofile.Boost, ownedprofile.XHTTP)
	p := New([]Route{{"a", "turbo", m, false}, {"b", "turbo", m, false}, {"c", "turbo", m, false}, {"direct", "turbo", "", false}, {"free", "free", m, false}})
	hold := make(chan struct{})
	first := make(chan string, 3)
	done := make(chan string, 1)
	go func() {
		done <- p.Select(context.Background(), "", func(_ context.Context, id string) int {
			switch id {
			case "a":
				return 30
			case "b":
				<-hold
				return 10
			case "c":
				return 20
			}
			t.Errorf("unexpected probe %s", id)
			return 0
		}, func(id string) bool { first <- id; return true })
	}()
	select {
	case id := <-first:
		if id != "a" {
			t.Fatal(id)
		}
	case <-time.After(time.Second):
		t.Fatal("first route blocked")
	}
	close(hold)
	if got := <-done; got != "b" {
		t.Fatal(got)
	}
	if !slices.Equal(p.Order(), []string{"b", "c", "a", "direct", "free"}) {
		t.Fatal(p.Order())
	}
	for _, pair := range [][2]string{{"b", "c"}, {"c", "a"}} {
		var visited []string
		got := p.Select(context.Background(), pair[0], func(_ context.Context, id string) int { visited = append(visited, id); return 1 }, func(string) bool { return true })
		if got != pair[1] || !slices.Equal(visited, []string{pair[1]}) {
			t.Fatal(got, visited)
		}
	}
}

func TestAllTurboStagesBeforeFreeAndExhaustion(t *testing.T) {
	m := ownedprofile.MoscowCandidateID(ownedprofile.Boost, ownedprofile.XHTTP)
	p := New([]Route{{"tm", "turbo", m, false}, {"fm", "free", m, false}, {"th", "turbo", ownedprofile.Boost + ownedprofile.ResidentialSuffix, false}, {"td", "turbo", "", false}, {"fd", "free", "", false}})
	var seen []string
	for _, ok := range []string{"td", "th", "fm", "fd", ""} {
		seen = nil
		got := p.Select(context.Background(), "", func(_ context.Context, id string) int {
			seen = append(seen, id)
			if id == ok {
				return 8
			}
			return 0
		}, func(string) bool { return true })
		order := []string{"tm", "td", "th", "fm", "fd"}
		if i := slices.Index(order, ok); i >= 0 {
			order = order[:i+1]
		}
		if got != ok || !slices.Equal(seen, order) {
			t.Fatalf("want %q %v got %q %v", ok, order, got, seen)
		}
	}
}

func TestPinnedRouteCancellationAndFailedCommit(t *testing.T) {
	p := New([]Route{{"assigned", "free", "", false}, {"fast", "free", "", false}, {"pin", "free", "", true}})
	delays := map[string]int{"assigned": 80, "fast": 10, "pin": 90}
	var commits []string
	commit := func(id string) bool { commits = append(commits, id); return id != "pin" }
	probe := func(_ context.Context, id string) int { return delays[id] }
	// A rejected selector update keeps the verified path which actually committed.
	if got := p.Select(context.Background(), "", probe, commit); got != "assigned" {
		t.Fatal(got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := p.Select(ctx, "", probe, func(string) bool { t.Fatal("cancelled selection committed"); return true }); got != "" {
		t.Fatal(got)
	}
	p = New([]Route{{"first", "free", "", false}, {"other", "free", "", false}})
	ctx, cancel = context.WithCancel(context.Background())
	var once sync.Once
	got := p.Select(ctx, "", func(_ context.Context, id string) int {
		if id == "other" {
			once.Do(cancel)
		}
		return 1
	}, func(string) bool { return true })
	if got != "" {
		t.Fatal(got)
	}
}

func TestTurboFallsBackToFreeBeforeImportedSubscription(t *testing.T) {
	routes := []Route{{"turbo", "t", ownedprofile.Boost, false}, {"custom", "p", "", false}, {"free", "f", ownedprofile.Free, false}}
	if got := New(routes).Order(); !slices.Equal(got, []string{"turbo", "free", "custom"}) {
		t.Fatal(got)
	}
	routes[0], routes[2] = routes[2], routes[0]
	if got := New(routes).Order(); got[0] != "free" {
		t.Fatal("explicit choice lost", got)
	}
}
