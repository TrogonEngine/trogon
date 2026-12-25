package gameui

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Component is a reusable subtree. Bindings inside it name Params, which
// every instance maps to fields of its own scope. An instance replaces the
// ID and Box of Root, so Root needs neither. Root cannot itself be an
// instance; wrap a nested component in a container instead.
type Component struct {
	Params []string
	Root   *Widget
}

// Library names the components a screen may instantiate.
type Library map[string]Component

// validate checks every component, used or not, so that authoring errors
// surface when a screen compiles rather than when a branch first appears.
func (l Library) validate() error {
	names := slices.Sorted(maps.Keys(l))
	for _, name := range names {
		c := l[name]
		if name == "" || strings.Contains(name, "/") {
			return fmt.Errorf("component %q: name must be non-empty and contain no slash", name)
		}
		if c.Root == nil {
			return fmt.Errorf("component %q: missing root", name)
		}
		if c.Root.Use != "" || len(c.Root.Bind) > 0 {
			return fmt.Errorf("component %q: root cannot be an instance of %q", name, c.Root.Use)
		}
		seen := map[string]bool{}
		for _, p := range c.Params {
			if p == "" || seen[p] {
				return fmt.Errorf("component %q: empty or duplicate parameter %q", name, p)
			}
			seen[p] = true
		}
	}
	// Reject cycles before expansion so that it always terminates.
	const (
		visiting = 1
		done     = 2
	)
	state := map[string]int{}
	var stack []string
	var visit func(string) error
	visit = func(name string) error {
		switch state[name] {
		case done:
			return nil
		case visiting:
			start := slices.Index(stack, name)
			path := append(slices.Clone(stack[start:]), name)
			return fmt.Errorf("cyclic component reference %s", strings.Join(path, " -> "))
		}
		state[name] = visiting
		stack = append(stack, name)
		for _, ref := range uses(l[name].Root) {
			if _, ok := l[ref]; !ok {
				return fmt.Errorf("component %q: unknown component %q", name, ref)
			}
			if err := visit(ref); err != nil {
				return err
			}
		}
		stack = stack[:len(stack)-1]
		state[name] = done
		return nil
	}
	for _, name := range names {
		if err := visit(name); err != nil {
			return err
		}
	}
	// Expand each component alone, with its parameters as the only fields.
	for _, name := range names {
		c := l[name]
		bind := make(map[string]string, len(c.Params))
		for _, p := range c.Params {
			bind[p] = p
		}
		fields := maps.Clone(bind)
		probe := &Widget{ID: ID(name), Box: Fill(0), Use: name, Bind: bind}
		if err := l.expand(&Screen{index: map[ID]int{}}, probe, -1, scope{fields: fields}); err != nil {
			return err
		}
	}
	return nil
}

// uses lists component references in document order, once per widget.
func uses(root *Widget) []string {
	var refs []string
	seen := map[*Widget]bool{}
	var walk func(*Widget)
	walk = func(w *Widget) {
		if w == nil || seen[w] {
			return
		}
		seen[w] = true
		if w.Use != "" {
			refs = append(refs, w.Use)
		}
		for _, child := range w.Children {
			walk(child)
		}
	}
	walk(root)
	return refs
}
