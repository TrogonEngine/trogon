package core

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
)

// Resolve validates plugins and returns them in lifecycle order.
//
// The rules are:
//
//   - every plugin is non-nil and has a unique, non-empty ID;
//   - every capability has exactly one provider;
//   - every capability in a Requires list has a provider, which is ordered
//     before the plugin that requires it;
//   - a capability in an OptionalAfter list orders its provider first only if
//     a provider is present;
//   - the graph is acyclic; a cycle is reported as a *[CycleError] with the
//     full chain.
//
// The order is topological, with ties broken by plugin ID, so it is the same
// whatever order plugins are listed in. Validation errors are collected and
// returned together with [errors.Join]; each wraps one of the package's
// sentinel errors.
//
// Resolve calls each plugin's ID, Provides, Requires and OptionalAfter
// methods. It never calls lifecycle methods.
func Resolve(plugins []Plugin) ([]Plugin, error) {
	r, err := resolve(plugins)
	if err != nil {
		return nil, err
	}
	return r.order, nil
}

// resolution is the output of resolve.
type resolution struct {
	order     []Plugin
	providers map[Capability]string // capability -> provider ID
	deps      map[string][]string   // plugin ID -> IDs of the plugins it comes after, sorted
}

// decl is a plugin together with its declarations, read once.
type decl struct {
	p        Plugin
	id       string
	provides []Capability
	requires []Capability
	after    []Capability
}

// dep is a dependency edge from a plugin to the provider of cap.
type dep struct {
	cap      Capability
	optional bool
}

// better reports whether d should replace e as the label of an edge between
// the same two plugins. A hard edge beats a soft one; otherwise the smaller
// capability wins, so labels do not depend on declaration order.
func (d dep) better(e dep) bool {
	if d.optional != e.optional {
		return !d.optional
	}
	return d.cap < e.cap
}

func resolve(plugins []Plugin) (resolution, error) {
	var errs []error

	// Read declarations once and validate identities.
	decls := make([]decl, 0, len(plugins))
	seen := make(map[string]bool, len(plugins))
	for i, p := range plugins {
		if p == nil {
			errs = append(errs, fmt.Errorf("%w: plugin at index %d is nil", ErrInvalidPlugin, i))
			continue
		}
		id := p.ID()
		switch {
		case id == "":
			errs = append(errs, fmt.Errorf("%w: plugin at index %d (%T) has an empty ID", ErrInvalidPlugin, i, p))
			continue
		case seen[id]:
			errs = append(errs, fmt.Errorf("%w: %q", ErrDuplicatePluginID, id))
			continue
		}
		seen[id] = true
		decls = append(decls, decl{
			p:        p,
			id:       id,
			provides: p.Provides(),
			requires: p.Requires(),
			after:    p.OptionalAfter(),
		})
	}
	// Node indices follow ID order, so "smallest index" means "smallest ID"
	// everywhere below.
	slices.SortFunc(decls, func(a, b decl) int { return cmp.Compare(a.id, b.id) })

	// Exactly one provider per capability.
	provider := make(map[Capability]int)
	for i, d := range decls {
		for _, c := range d.provides {
			if c == "" {
				errs = append(errs, fmt.Errorf("%w: plugin %q provides an empty capability", ErrInvalidPlugin, d.id))
				continue
			}
			if j, ok := provider[c]; ok {
				if j != i {
					errs = append(errs, fmt.Errorf("%w: %q is provided by both %q and %q",
						ErrDuplicateProvider, c, decls[j].id, d.id))
				}
				continue
			}
			provider[c] = i
		}
	}

	// Dependency edges: deps[i][j] means plugin i must come after plugin j.
	deps := make([]map[int]dep, len(decls))
	addEdge := func(i, j int, d dep) {
		if deps[i] == nil {
			deps[i] = make(map[int]dep)
		}
		if old, ok := deps[i][j]; !ok || d.better(old) {
			deps[i][j] = d
		}
	}
	for i, d := range decls {
		for _, c := range d.requires {
			if c == "" {
				errs = append(errs, fmt.Errorf("%w: plugin %q requires an empty capability", ErrInvalidPlugin, d.id))
				continue
			}
			j, ok := provider[c]
			if !ok {
				errs = append(errs, fmt.Errorf("%w: plugin %q requires %q, which no plugin provides",
					ErrMissingProvider, d.id, c))
				continue
			}
			addEdge(i, j, dep{cap: c})
		}
		for _, c := range d.after {
			if c == "" {
				errs = append(errs, fmt.Errorf("%w: plugin %q lists an empty capability in OptionalAfter", ErrInvalidPlugin, d.id))
				continue
			}
			if j, ok := provider[c]; ok {
				addEdge(i, j, dep{cap: c, optional: true})
			}
		}
	}
	if len(errs) > 0 {
		return resolution{}, errors.Join(errs...)
	}

	// Kahn's algorithm; the ready set is kept sorted so the smallest ID is
	// always emitted first.
	pending := make([]int, len(decls))      // unmet dependencies per plugin
	dependents := make([][]int, len(decls)) // reverse edges
	for i := range decls {
		pending[i] = len(deps[i])
		for j := range deps[i] {
			dependents[j] = append(dependents[j], i)
		}
	}
	var ready []int
	for i := range decls {
		if pending[i] == 0 {
			ready = append(ready, i)
		}
	}
	order := make([]Plugin, 0, len(decls))
	for len(ready) > 0 {
		i := ready[0]
		ready = ready[1:]
		order = append(order, decls[i].p)
		for _, k := range dependents[i] {
			pending[k]--
			if pending[k] == 0 {
				at, _ := slices.BinarySearch(ready, k)
				ready = slices.Insert(ready, at, k)
			}
		}
	}
	if len(order) < len(decls) {
		return resolution{}, findCycle(decls, deps, pending)
	}

	providers := make(map[Capability]string, len(provider))
	for c, i := range provider {
		providers[c] = decls[i].id
	}
	after := make(map[string][]string)
	for i, m := range deps {
		for j := range m {
			after[decls[i].id] = append(after[decls[i].id], decls[j].id)
		}
		slices.Sort(after[decls[i].id])
	}
	return resolution{order: order, providers: providers, deps: after}, nil
}

// findCycle returns the cycle reached by walking from the smallest unresolved
// plugin along its smallest unresolved dependency. Every unresolved plugin
// has at least one unresolved dependency, so the walk must revisit a node.
func findCycle(decls []decl, deps []map[int]dep, pending []int) *CycleError {
	next := func(i int) int {
		best := -1
		for j := range deps[i] {
			if pending[j] > 0 && (best < 0 || j < best) {
				best = j
			}
		}
		return best
	}
	start := slices.IndexFunc(pending, func(n int) bool { return n > 0 })
	pos := make(map[int]int) // node -> position in path
	var path []int
	for i := start; ; i = next(i) {
		if at, ok := pos[i]; ok {
			path = path[at:]
			break
		}
		pos[i] = len(path)
		path = append(path, i)
	}
	// Rotate so the chain starts at its smallest ID, for a canonical message.
	m := slices.Index(path, slices.Min(path))
	path = slices.Concat(path[m:], path[:m])

	links := make([]CycleLink, len(path))
	for k, i := range path {
		j := path[(k+1)%len(path)]
		d := deps[i][j]
		links[k] = CycleLink{From: decls[i].id, To: decls[j].id, Capability: d.cap, Optional: d.optional}
	}
	return &CycleError{Links: links}
}
