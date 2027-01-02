package core_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

// spec describes a plugin's declarations compactly for table tests.
type spec struct {
	id                        string
	provides, requires, after []string
}

func build(specs []spec) []core.Plugin {
	ps := make([]core.Plugin, len(specs))
	for i, s := range specs {
		ps[i] = &fake{id: s.id, provides: caps(s.provides...), requires: caps(s.requires...), after: caps(s.after...)}
	}
	return ps
}

func TestResolveOrder(t *testing.T) {
	tests := []struct {
		name  string
		specs []spec
		want  []string
	}{
		{name: "empty", specs: nil, want: []string{}},
		{name: "single", specs: []spec{{id: "a"}}, want: []string{"a"}},
		{
			name:  "independent plugins sort by ID",
			specs: []spec{{id: "c"}, {id: "a"}, {id: "b"}},
			want:  []string{"a", "b", "c"},
		},
		{
			name: "chain listed backwards",
			specs: []spec{
				{id: "game", requires: []string{"ui"}},
				{id: "ui", provides: []string{"ui"}, requires: []string{"gfx.renderer"}},
				{id: "render", provides: []string{"gfx.renderer"}, requires: []string{"platform.window"}},
				{id: "window", provides: []string{"platform.window"}},
			},
			want: []string{"window", "render", "ui", "game"},
		},
		{
			name: "dependency beats ID order",
			specs: []spec{
				{id: "a", requires: []string{"z.cap"}},
				{id: "z", provides: []string{"z.cap"}},
			},
			want: []string{"z", "a"},
		},
		{
			name: "diamond with ties broken by ID",
			specs: []spec{
				{id: "top", requires: []string{"left", "right"}},
				{id: "right", provides: []string{"right"}, requires: []string{"base"}},
				{id: "left", provides: []string{"left"}, requires: []string{"base"}},
				{id: "base", provides: []string{"base"}},
			},
			want: []string{"base", "left", "right", "top"},
		},
		{
			name: "ready set is re-sorted as plugins unlock",
			specs: []spec{
				{id: "b", provides: []string{"b"}},
				{id: "a", requires: []string{"b"}},
				{id: "c"},
			},
			// "a" becomes ready after "b" and must come before "c".
			want: []string{"b", "a", "c"},
		},
		{
			name: "several capabilities from one provider",
			specs: []spec{
				{id: "user", requires: []string{"x", "y"}},
				{id: "multi", provides: []string{"x", "y", "x"}},
			},
			want: []string{"multi", "user"},
		},
		{
			name: "OptionalAfter honoured when provider present",
			specs: []spec{
				{id: "a", after: []string{"debug.overlay"}},
				{id: "overlay", provides: []string{"debug.overlay"}},
			},
			want: []string{"overlay", "a"},
		},
		{
			name: "OptionalAfter ignored when provider absent",
			specs: []spec{
				{id: "b"},
				{id: "a", after: []string{"debug.overlay"}},
			},
			want: []string{"a", "b"},
		},
		{
			name: "OptionalAfter and Requires on the same provider",
			specs: []spec{
				{id: "a", requires: []string{"p"}, after: []string{"p"}},
				{id: "p", provides: []string{"p"}},
			},
			want: []string{"p", "a"},
		},
		{
			name: "swappable provider satisfies the same Requires",
			specs: []spec{
				{id: "game", requires: []string{"gfx.renderer"}},
				{id: "render/null", provides: []string{"gfx.renderer"}},
			},
			want: []string{"render/null", "game"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := core.Resolve(build(tt.specs))
			if err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			if g := ids(got); !slices.Equal(g, tt.want) {
				t.Errorf("order = %v, want %v", g, tt.want)
			}
		})
	}
}

// TestResolveIsDeterministic checks that every permutation of the input
// yields the same order.
func TestResolveIsDeterministic(t *testing.T) {
	specs := []spec{
		{id: "window", provides: []string{"platform.window"}},
		{id: "render", provides: []string{"gfx.renderer"}, requires: []string{"platform.window"}},
		{id: "audio", provides: []string{"audio.device"}},
		{id: "ui", provides: []string{"ui"}, requires: []string{"gfx.renderer"}, after: []string{"audio.device"}},
		{id: "game", requires: []string{"ui", "audio.device"}},
		{id: "stats"},
	}
	want := []string{"audio", "stats", "window", "render", "ui", "game"}

	var permute func(k int)
	n := 0
	permute = func(k int) {
		if k == len(specs) {
			n++
			got, err := core.Resolve(build(specs))
			if err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			if g := ids(got); !slices.Equal(g, want) {
				t.Fatalf("input %v: order = %v, want %v", specIDs(specs), g, want)
			}
			return
		}
		for i := k; i < len(specs); i++ {
			specs[k], specs[i] = specs[i], specs[k]
			permute(k + 1)
			specs[k], specs[i] = specs[i], specs[k]
		}
	}
	permute(0)
	if n != 720 {
		t.Fatalf("checked %d permutations, want 720", n)
	}
}

func specIDs(specs []spec) []string {
	out := make([]string, len(specs))
	for i, s := range specs {
		out[i] = s.id
	}
	return out
}

func TestResolveErrors(t *testing.T) {
	tests := []struct {
		name    string
		plugins []core.Plugin
		is      []error  // every sentinel the error must match
		substrs []string // every fragment the message must contain
	}{
		{
			name: "missing provider",
			plugins: build([]spec{
				{id: "game", requires: []string{"gfx.renderer"}},
			}),
			is:      []error{core.ErrMissingProvider},
			substrs: []string{`plugin "game" requires "gfx.renderer", which no plugin provides`},
		},
		{
			name: "duplicate provider",
			plugins: build([]spec{
				{id: "render/wgpu", provides: []string{"gfx.renderer"}},
				{id: "render/null", provides: []string{"gfx.renderer"}},
			}),
			is:      []error{core.ErrDuplicateProvider},
			substrs: []string{`"gfx.renderer" is provided by both "render/null" and "render/wgpu"`},
		},
		{
			name: "duplicate plugin ID",
			plugins: build([]spec{
				{id: "a"}, {id: "a"},
			}),
			is:      []error{core.ErrDuplicatePluginID},
			substrs: []string{`"a"`},
		},
		{
			name:    "nil plugin",
			plugins: []core.Plugin{&fake{id: "a"}, nil},
			is:      []error{core.ErrInvalidPlugin},
			substrs: []string{"index 1 is nil"},
		},
		{
			name:    "empty ID",
			plugins: []core.Plugin{&fake{}},
			is:      []error{core.ErrInvalidPlugin},
			substrs: []string{"empty ID"},
		},
		{
			name: "empty capabilities",
			plugins: build([]spec{
				{id: "a", provides: []string{""}, requires: []string{""}, after: []string{""}},
			}),
			is:      []error{core.ErrInvalidPlugin},
			substrs: []string{"provides an empty capability", "requires an empty capability", "empty capability in OptionalAfter"},
		},
		{
			name: "every problem reported at once",
			plugins: build([]spec{
				{id: "a", provides: []string{"x"}, requires: []string{"missing"}},
				{id: "b", provides: []string{"x"}},
			}),
			is:      []error{core.ErrMissingProvider, core.ErrDuplicateProvider},
			substrs: []string{`"missing"`, `"x" is provided by both "a" and "b"`},
		},
		{
			name: "two-plugin cycle",
			plugins: build([]spec{
				{id: "a", provides: []string{"x"}, requires: []string{"y"}},
				{id: "b", provides: []string{"y"}, requires: []string{"x"}},
			}),
			is:      []error{core.ErrCycle},
			substrs: []string{"core: plugin dependency cycle: a --requires y--> b --requires x--> a"},
		},
		{
			name: "three-plugin cycle prints the full chain from the smallest ID",
			plugins: build([]spec{
				{id: "render", provides: []string{"gfx.renderer"}, requires: []string{"platform.window"}},
				{id: "window", provides: []string{"platform.window"}, requires: []string{"ui"}},
				{id: "ui", provides: []string{"ui"}, requires: []string{"gfx.renderer"}},
			}),
			is: []error{core.ErrCycle},
			substrs: []string{"render --requires platform.window--> window --requires ui--> ui " +
				"--requires gfx.renderer--> render"},
		},
		{
			name: "cycle through OptionalAfter",
			plugins: build([]spec{
				{id: "a", provides: []string{"x"}, after: []string{"y"}},
				{id: "b", provides: []string{"y"}, requires: []string{"x"}},
			}),
			is:      []error{core.ErrCycle},
			substrs: []string{"a --after y--> b --requires x--> a"},
		},
		{
			name: "self dependency",
			plugins: build([]spec{
				{id: "a", provides: []string{"x"}, requires: []string{"x"}},
			}),
			is:      []error{core.ErrCycle},
			substrs: []string{"a --requires x--> a"},
		},
		{
			name: "cycle reached from an acyclic tail names only the cycle",
			plugins: build([]spec{
				{id: "a", requires: []string{"b"}},
				{id: "b", provides: []string{"b"}, requires: []string{"c"}},
				{id: "c", provides: []string{"c"}, requires: []string{"d"}},
				{id: "d", provides: []string{"d"}, requires: []string{"c"}},
				{id: "e"},
			}),
			is:      []error{core.ErrCycle},
			substrs: []string{"dependency cycle: c --requires d--> d --requires c--> c"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			order, err := core.Resolve(tt.plugins)
			if err == nil {
				t.Fatalf("Resolve succeeded with order %v; want error", ids(order))
			}
			if order != nil {
				t.Errorf("order = %v on error, want nil", ids(order))
			}
			for _, target := range tt.is {
				if !errors.Is(err, target) {
					t.Errorf("errors.Is(err, %q) = false; err = %v", target, err)
				}
			}
			for _, s := range tt.substrs {
				if !strings.Contains(err.Error(), s) {
					t.Errorf("error %q does not contain %q", err, s)
				}
			}
		})
	}
}

func TestCycleErrorLinks(t *testing.T) {
	_, err := core.Resolve(build([]spec{
		{id: "b", provides: []string{"y"}, requires: []string{"x"}},
		{id: "a", provides: []string{"x"}, after: []string{"y"}},
	}))
	var ce *core.CycleError
	if !errors.As(err, &ce) {
		t.Fatalf("error %v is not a *CycleError", err)
	}
	want := []core.CycleLink{
		{From: "a", To: "b", Capability: "y", Optional: true},
		{From: "b", To: "a", Capability: "x"},
	}
	if !slices.Equal(ce.Links, want) {
		t.Errorf("Links = %+v, want %+v", ce.Links, want)
	}
}

// TestResolveReadsDeclarationsOnce guards against a plugin whose declaration
// methods return different answers on each call producing an inconsistent
// graph.
func TestResolveReadsDeclarationsOnce(t *testing.T) {
	c := &countingPlugin{id: "a"}
	if _, err := core.Resolve([]core.Plugin{c}); err != nil {
		t.Fatal(err)
	}
	if c.provides != 1 || c.requires != 1 || c.after != 1 {
		t.Errorf("Provides/Requires/OptionalAfter called %d/%d/%d times, want 1/1/1", c.provides, c.requires, c.after)
	}
}

type countingPlugin struct {
	core.BasePlugin
	id                        string
	provides, requires, after int
}

func (c *countingPlugin) ID() string { return c.id }
func (c *countingPlugin) Provides() []core.Capability {
	c.provides++
	return nil
}
func (c *countingPlugin) Requires() []core.Capability {
	c.requires++
	return nil
}
func (c *countingPlugin) OptionalAfter() []core.Capability {
	c.after++
	return nil
}
