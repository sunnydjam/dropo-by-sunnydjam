// Package sourceplan orders verified VPN routes for a single session.
// A Plan belongs to one native monitor worker. UI readers receive copies.
package sourceplan

import (
	"cmp"
	"context"
	"slices"

	"dropocore/ownedprofile"
	"dropocore/sourcehistory"
)

type Route struct {
	ID, Owner, Catalog string
	Preferred          bool
}

type stage struct {
	routes []Route
	ranked bool
}
type Plan struct {
	stages    []stage
	dualStack bool
}

// The second Moscow ingress publishes both A and AAAA. This is only an
// ordering hint. Every candidate still has to pass its transport probe.
func (p *Plan) preference(r Route) int {
	score := 0
	if r.Preferred {
		score = 2
	}
	if p.dualStack && ownedprofile.OnAssignedIngress(r.Catalog, true) {
		score++
	}
	return score
}

// Keep the user's source order (Turbo first by default, Free first if chosen).
// Group by owner before splitting Moscow, regional and residential routes.
func New(routes []Route) *Plan { return NewForNetwork(routes, false) }

func NewForNetwork(routes []Route, dualStack bool) *Plan {
	var owners []string
	byOwner := map[string][4][]Route{}
	var turbo, free string
	for _, r := range routes {
		if _, ok := byOwner[r.Owner]; !ok {
			owners = append(owners, r.Owner)
		}
		switch {
		case r.Catalog == ownedprofile.Boost || ownedprofile.CandidateIngress(ownedprofile.Boost, r.Catalog) != "":
			turbo = r.Owner
		case r.Catalog == ownedprofile.Free || ownedprofile.CandidateIngress(ownedprofile.Free, r.Catalog) != "":
			free = r.Owner
		}
		index := 2
		if ownedprofile.IsMoscowCandidate(r.Catalog) {
			index = 0
		} else if ownedprofile.RegionalIPv6ID(r.Catalog) {
			index = 1
		} else if ownedprofile.IsResidential(r.Catalog) {
			index = 3
		}
		stages := byOwner[r.Owner]
		stages[index] = append(stages[index], r)
		byOwner[r.Owner] = stages
	}
	// When Turbo is selected its next subscription is always Free. A user
	// who explicitly put Free first keeps that choice.
	ti, fi := slices.Index(owners, turbo), slices.Index(owners, free)
	if ti >= 0 && fi > ti+1 {
		copy(owners[ti+2:fi+1], owners[ti+1:fi])
		owners[ti+1] = free
	}
	p := &Plan{dualStack: dualStack}
	for _, owner := range owners {
		for _, rs := range byOwner[owner] {
			if len(rs) > 0 {
				if dualStack && ownedprofile.IsMoscowCandidate(rs[0].Catalog) {
					slices.SortStableFunc(rs, func(a, b Route) int { return cmp.Compare(p.preference(b), p.preference(a)) })
				}
				p.stages = append(p.stages, stage{routes: rs})
			}
		}
	}
	return p
}

func (p *Plan) Order() []string {
	var order []string
	for _, s := range p.stages {
		for _, r := range s.routes {
			order = append(order, r.ID)
		}
	}
	return order
}

// Select verifies candidates in order. A newly reached stage starts forwarding
// on its first usable route. Only that stage's remaining samples are collected
// in parallel. Later failures follow the saved ranking without reracing it.
func (p *Plan) Select(ctx context.Context, failed string, probe func(context.Context, string) int, commit func(string) bool) string {
	for i := range p.stages {
		s := &p.stages[i]
		order := s.routes
		if s.ranked {
			index := slices.IndexFunc(order, func(r Route) bool { return r.ID == failed })
			if index >= 0 {
				order = append(slices.Clone(order[index+1:]), order[:index]...)
			}
		}
		for j, r := range order {
			if ctx.Err() != nil {
				return ""
			}
			if r.ID == failed {
				continue
			}
			delay := probe(ctx, r.ID)
			if ctx.Err() != nil {
				return ""
			}
			if delay <= 0 || !commit(r.ID) {
				continue
			}
			if s.ranked {
				return r.ID
			}
			delays := map[string]int{r.ID: delay}
			sourcehistory.Race(ctx, order[j+1:], 3, func(ctx context.Context, r Route) int {
				if r.ID == failed {
					return 0
				}
				return probe(ctx, r.ID)
			}, func(r Route, d int) { delays[r.ID] = d })
			if ctx.Err() != nil {
				return ""
			}
			slices.SortStableFunc(s.routes, func(a, b Route) int {
				x, y := delays[a.ID], delays[b.ID]
				if x <= 0 || y <= 0 {
					return cmp.Compare(max(y, 0), max(x, 0))
				}
				// Family support is a bootstrap hint, not a measured RTT. A working
				// IPv4 fallback on Moscow 2 must not outrank a faster Moscow 1.
				if a.Preferred != b.Preferred {
					return cmp.Compare(p.preference(b), p.preference(a))
				}
				return cmp.Compare(x, y)
			})
			s.ranked = true
			best := s.routes[0].ID
			if best != r.ID && delays[best] > 0 && commit(best) {
				return best
			}
			return r.ID
		}
	}
	return ""
}
