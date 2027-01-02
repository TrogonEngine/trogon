package core_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

// Types the scheduler tests declare access to. Only their identity matters.
type (
	position  struct{ x, y float32 }
	velocity  struct{ x, y float32 }
	navGrid   struct{ cells int }
	tickClock struct{ tick uint64 }
	hitEvent  struct{ a, b uint32 }
	sfxEvent  struct{ clip uint32 }
)

var allStages = []core.Stage{
	core.PreUpdate, core.FixedUpdate, core.Update, core.PostUpdate, core.Render, core.PostRender,
}

// reg is one system registration in a test table.
type reg struct {
	stage core.Stage
	sys   core.System
}

func noop(*core.SystemCtx) {}

// in returns a registration of a no-op system named name in stage, with opts
// applied to its declaration.
func in(stage core.Stage, name string, opts ...func(*core.System)) reg {
	s := core.System{Name: name, Run: noop}
	for _, o := range opts {
		o(&s)
	}
	return reg{stage: stage, sys: s}
}

// fixed is in(core.FixedUpdate, ...).
func fixed(name string, opts ...func(*core.System)) reg {
	return in(core.FixedUpdate, name, opts...)
}

func after(names ...string) func(*core.System) {
	return func(s *core.System) { s.After = append(s.After, names...) }
}

func before(names ...string) func(*core.System) {
	return func(s *core.System) { s.Before = append(s.Before, names...) }
}

func reads(ids ...core.TypeID) func(*core.System) {
	return func(s *core.System) { s.Reads = append(s.Reads, ids...) }
}

func writes(ids ...core.TypeID) func(*core.System) {
	return func(s *core.System) { s.Writes = append(s.Writes, ids...) }
}

func readsRes(ids ...core.TypeID) func(*core.System) {
	return func(s *core.System) { s.ReadsRes = append(s.ReadsRes, ids...) }
}

func writesRes(ids ...core.TypeID) func(*core.System) {
	return func(s *core.System) { s.WritesRes = append(s.WritesRes, ids...) }
}

func emits(ids ...core.TypeID) func(*core.System) {
	return func(s *core.System) { s.Emits = append(s.Emits, ids...) }
}

func consumes(ids ...core.TypeID) func(*core.System) {
	return func(s *core.System) { s.Consumes = append(s.Consumes, ids...) }
}

func exclusive(s *core.System) { s.Exclusive = true }

func run(f func(*core.SystemCtx)) func(*core.System) {
	return func(s *core.System) { s.Run = f }
}

// newApp returns an unstarted App with regs registered in the order given.
func newApp(t *testing.T, regs []reg) *core.App {
	t.Helper()
	app := core.NewApp()
	for _, r := range regs {
		if err := app.AddSystem(r.stage, r.sys); err != nil {
			t.Fatalf("AddSystem(%s, %q): %v", r.stage, r.sys.Name, err)
		}
	}
	return app
}

// start returns a started App with regs registered in the order given.
func start(t *testing.T, regs []reg) *core.App {
	t.Helper()
	app := newApp(t, regs)
	if err := app.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	return app
}

// logged returns regs with every Run replaced by one that appends the
// system's name to log.
func logged(regs []reg, log *[]string) []reg {
	out := slices.Clone(regs)
	for i := range out {
		out[i].sys.Run = func(c *core.SystemCtx) { *log = append(*log, c.System()) }
	}
	return out
}

// shuffled returns a copy of regs in an order drawn from r.
func shuffled(r *rand.Rand, regs []reg) []reg {
	out := slices.Clone(regs)
	r.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// ranAs runs every stage of app once and returns the names of the systems in
// the order they actually ran, per stage.
func ranAs(t *testing.T, app *core.App, log *[]string) map[core.Stage][]string {
	t.Helper()
	out := make(map[core.Stage][]string)
	for _, st := range allStages {
		*log = (*log)[:0]
		if err := app.RunStage(st); err != nil {
			t.Fatalf("RunStage(%s): %v", st, err)
		}
		out[st] = slices.Clone(*log)
	}
	return out
}

func TestScheduleCanonicalOrder(t *testing.T) {
	tests := []struct {
		name string
		regs []reg
		want map[core.Stage][]string
	}{
		{
			name: "no systems",
			want: map[core.Stage][]string{},
		},
		{
			name: "unconstrained systems run in name order",
			regs: []reg{fixed("c"), fixed("a"), fixed("b")},
			want: map[core.Stage][]string{core.FixedUpdate: {"a", "b", "c"}},
		},
		{
			name: "After beats name",
			regs: []reg{fixed("a", after("b")), fixed("b", after("c")), fixed("c")},
			want: map[core.Stage][]string{core.FixedUpdate: {"c", "b", "a"}},
		},
		{
			name: "Before beats name",
			// "c" must precede "a", so "a" waits; "b" waits for nobody.
			regs: []reg{fixed("a"), fixed("b"), fixed("c", before("a"))},
			want: map[core.Stage][]string{core.FixedUpdate: {"b", "c", "a"}},
		},
		{
			name: "After and Before on the same pair agree",
			regs: []reg{fixed("a", after("b")), fixed("b", before("a"))},
			want: map[core.Stage][]string{core.FixedUpdate: {"b", "a"}},
		},
		{
			name: "repeated names in After are one constraint",
			regs: []reg{fixed("a", after("b", "b", "b")), fixed("b")},
			want: map[core.Stage][]string{core.FixedUpdate: {"b", "a"}},
		},
		{
			name: "diamond: name breaks the tie between the two arms",
			regs: []reg{
				fixed("sink", after("left", "right")),
				fixed("right", after("source")),
				fixed("left", after("source")),
				fixed("source"),
			},
			want: map[core.Stage][]string{core.FixedUpdate: {"source", "left", "right", "sink"}},
		},
		{
			name: "a constraint only delays what it must",
			// "a" waits for "z", but "b" and "c" do not.
			regs: []reg{fixed("a", after("z")), fixed("b"), fixed("c"), fixed("z")},
			want: map[core.Stage][]string{core.FixedUpdate: {"b", "c", "z", "a"}},
		},
		{
			name: "a released system goes back in by name",
			// Once "m" has run, "a" is ready and precedes "n".
			regs: []reg{fixed("a", after("m")), fixed("m"), fixed("n")},
			want: map[core.Stage][]string{core.FixedUpdate: {"m", "a", "n"}},
		},
		{
			name: "stages are ordered independently",
			regs: []reg{
				in(core.Update, "u2"), in(core.Update, "u1", after("u2")),
				in(core.PreUpdate, "p1"),
				fixed("f2"), fixed("f1"),
				in(core.PostRender, "z"),
			},
			want: map[core.Stage][]string{
				core.PreUpdate:   {"p1"},
				core.FixedUpdate: {"f1", "f2"},
				core.Update:      {"u2", "u1"},
				core.PostRender:  {"z"},
			},
		},
		{
			name: "the blueprint's frame pipeline",
			regs: []reg{
				fixed("physics.integrate", after("input.intents"), reads(core.T[velocity]()), writes(core.T[position]())),
				fixed("input.intents", writes(core.T[velocity]())),
				fixed("gameplay.react", after("physics.integrate"), reads(core.T[position]()), consumes(core.T[hitEvent]())),
				fixed("transform.propagate", after("gameplay.react", "physics.integrate"), writes(core.T[position]())),
			},
			want: map[core.Stage][]string{
				core.FixedUpdate: {"input.intents", "physics.integrate", "gameplay.react", "transform.propagate"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The same set, registered in many orders drawn from a fixed
			// seed, must always give the wanted order and the same hash.
			r := rand.New(rand.NewPCG(1, 2))
			var hash uint64
			for round := range 20 {
				var log []string
				regs := logged(tt.regs, &log)
				if round > 0 {
					regs = shuffled(r, regs)
				}
				app := start(t, regs)
				ran := ranAs(t, app, &log)
				for _, st := range allStages {
					want := tt.want[st]
					if got := app.SystemOrder(st); !slices.Equal(got, want) {
						t.Fatalf("round %d: SystemOrder(%s) = %v, want %v", round, st, got, want)
					}
					if got := ran[st]; !slices.Equal(got, want) {
						t.Fatalf("round %d: RunStage(%s) ran %v, want %v", round, st, got, want)
					}
				}
				if round == 0 {
					hash = app.SystemSetHash()
				} else if got := app.SystemSetHash(); got != hash {
					t.Fatalf("round %d: SystemSetHash() = %#x, want %#x", round, got, hash)
				}
			}
		})
	}
}

// referenceOrder is an independent, quadratic statement of the canonical
// order: repeatedly take the smallest name whose predecessors have all run.
func referenceOrder(names []string, mustPrecede map[string][]string) []string {
	names = slices.Clone(names)
	slices.Sort(names)
	done := make(map[string]bool)
	var order []string
	for len(order) < len(names) {
		progressed := false
		for _, n := range names {
			if done[n] || slices.ContainsFunc(mustPrecede[n], func(p string) bool { return !done[p] }) {
				continue
			}
			done[n] = true
			order = append(order, n)
			progressed = true
			break
		}
		if !progressed {
			panic("referenceOrder: cycle")
		}
	}
	return order
}

// TestScheduleOrderIgnoresRegistrationOrder is the determinism gate: one set
// of systems with a random constraint graph, registered in many different
// orders, always gets the same canonical order.
func TestScheduleOrderIgnoresRegistrationOrder(t *testing.T) {
	r := rand.New(rand.NewPCG(20261209, 7))

	// A random acyclic constraint graph: constraints only point backwards
	// along a hidden random ranking of the systems.
	const n = 48
	rank := r.Perm(n)
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("sys.%02d", i)
	}
	base := make([]reg, n)
	for i := range base {
		base[i] = fixed(names[i])
	}
	mustPrecede := make(map[string][]string) // system -> systems that must run before it
	constraints := 0
	for i := range n {
		for j := range n {
			if rank[i] >= rank[j] || r.IntN(100) >= 8 {
				continue
			}
			// i runs before j; say so from either end.
			if r.IntN(2) == 0 {
				base[j].sys.After = append(base[j].sys.After, names[i])
			} else {
				base[i].sys.Before = append(base[i].sys.Before, names[j])
			}
			mustPrecede[names[j]] = append(mustPrecede[names[j]], names[i])
			constraints++
		}
	}
	if constraints < n {
		t.Fatalf("only %d constraints generated; the graph is too sparse to test anything", constraints)
	}
	want := referenceOrder(names, mustPrecede)

	var hash uint64
	distinct := make(map[string]bool) // registration orders actually tried
	for round := range 200 {
		var log []string
		regs := shuffled(r, logged(base, &log))
		distinct[strings.Join(regNames(regs), ",")] = true

		app := start(t, regs)
		got := app.SystemOrder(core.FixedUpdate)
		if !slices.Equal(got, want) {
			t.Fatalf("round %d: SystemOrder = %v\nwant %v", round, got, want)
		}
		if ran := ranAs(t, app, &log)[core.FixedUpdate]; !slices.Equal(ran, want) {
			t.Fatalf("round %d: ran %v\nwant %v", round, ran, want)
		}
		if round == 0 {
			hash = app.SystemSetHash()
		} else if h := app.SystemSetHash(); h != hash {
			t.Fatalf("round %d: SystemSetHash() = %#x, want %#x", round, h, hash)
		}
	}
	if len(distinct) < 190 {
		t.Fatalf("only %d distinct registration orders in 200 rounds; the shuffle is not shuffling", len(distinct))
	}

	// The order respects every constraint (the reference could share a bug).
	at := make(map[string]int)
	for i, name := range want {
		at[name] = i
	}
	for name, preds := range mustPrecede {
		for _, p := range preds {
			if at[p] >= at[name] {
				t.Errorf("%s runs at %d, not before %s at %d", p, at[p], name, at[name])
			}
		}
	}
}

func regNames(regs []reg) []string {
	out := make([]string, len(regs))
	for i, r := range regs {
		out[i] = r.sys.Name
	}
	return out
}

func TestSystemSetHash(t *testing.T) {
	hashOf := func(regs ...reg) uint64 { return start(t, regs).SystemSetHash() }

	if got := core.NewApp().SystemSetHash(); got != 0 {
		t.Errorf("SystemSetHash() before Start = %#x, want 0", got)
	}
	base := hashOf(fixed("a"), fixed("b"))
	if got := hashOf(fixed("b"), fixed("a")); got != base {
		t.Errorf("hash depends on registration order: %#x != %#x", got, base)
	}
	// Access declarations are not part of the hash.
	if got := hashOf(fixed("a", reads(core.T[position]())), fixed("b")); got != base {
		t.Errorf("hash depends on access declarations: %#x != %#x", got, base)
	}
	different := map[string]uint64{
		"empty":        hashOf(),
		"one fewer":    hashOf(fixed("a")),
		"one more":     hashOf(fixed("a"), fixed("b"), fixed("c")),
		"renamed":      hashOf(fixed("a"), fixed("c")),
		"reordered":    hashOf(fixed("a", after("b")), fixed("b")),
		"moved stage":  hashOf(fixed("a"), in(core.Update, "b")),
		"both moved":   hashOf(in(core.Update, "a"), in(core.Update, "b")),
		"names joined": hashOf(fixed("ab")),
	}
	seen := map[uint64]string{base: "base"}
	for name, h := range different {
		if other, dup := seen[h]; dup {
			t.Errorf("system sets %q and %q have the same hash %#x", name, other, h)
		}
		seen[h] = name
	}
}

func TestScheduleConflicts(t *testing.T) {
	p, v, g, h, s := core.T[position](), core.T[velocity](), core.T[navGrid](), core.T[hitEvent](), core.T[sfxEvent]()
	comp := func(id core.TypeID) core.AccessKey { return core.AccessKey{Kind: core.AccessComponent, Type: id} }
	res := func(id core.TypeID) core.AccessKey { return core.AccessKey{Kind: core.AccessResource, Type: id} }

	type conflict struct {
		stage core.Stage
		a, b  string
		keys  []core.AccessKey
	}
	tests := []struct {
		name string
		regs []reg
		want []conflict // nil: Start succeeds
	}{
		// Unordered pairs that conflict.
		{
			name: "write/write on a component",
			regs: []reg{fixed("a", writes(p)), fixed("b", writes(p))},
			want: []conflict{{core.FixedUpdate, "a", "b", []core.AccessKey{comp(p)}}},
		},
		{
			name: "read/write on a component",
			regs: []reg{fixed("a", reads(p)), fixed("b", writes(p))},
			want: []conflict{{core.FixedUpdate, "a", "b", []core.AccessKey{comp(p)}}},
		},
		{
			name: "write/read on a component",
			regs: []reg{fixed("a", writes(p)), fixed("b", reads(p))},
			want: []conflict{{core.FixedUpdate, "a", "b", []core.AccessKey{comp(p)}}},
		},
		{
			name: "write/write on a resource",
			regs: []reg{fixed("a", writesRes(g)), fixed("b", writesRes(g))},
			want: []conflict{{core.FixedUpdate, "a", "b", []core.AccessKey{res(g)}}},
		},
		{
			name: "read/write on a resource",
			regs: []reg{fixed("a", readsRes(g)), fixed("b", writesRes(g))},
			want: []conflict{{core.FixedUpdate, "a", "b", []core.AccessKey{res(g)}}},
		},
		{
			name: "every conflicting key of a pair is listed, by kind then type name; events are not",
			regs: []reg{
				fixed("a", emits(h), writesRes(g), writes(v, p), reads(v)),
				fixed("b", consumes(h), readsRes(g), reads(p, v)),
			},
			want: []conflict{{core.FixedUpdate, "a", "b", []core.AccessKey{comp(p), comp(v), res(g)}}},
		},
		{
			name: "every conflicting pair is reported",
			regs: []reg{
				fixed("a", writes(p)), fixed("b", writes(p)), fixed("c", reads(p)),
				in(core.Update, "u1", writesRes(g)), in(core.Update, "u2", readsRes(g)),
			},
			want: []conflict{
				{core.FixedUpdate, "a", "b", []core.AccessKey{comp(p)}},
				{core.FixedUpdate, "a", "c", []core.AccessKey{comp(p)}},
				{core.FixedUpdate, "b", "c", []core.AccessKey{comp(p)}},
				{core.Update, "u1", "u2", []core.AccessKey{res(g)}},
			},
		},
		{
			name: "an order elsewhere does not cover an unordered pair",
			// a -> b and a -> c are ordered; b and c are not.
			regs: []reg{fixed("a", writes(p)), fixed("b", writes(p), after("a")), fixed("c", writes(p), after("a"))},
			want: []conflict{{core.FixedUpdate, "b", "c", []core.AccessKey{comp(p)}}},
		},
		{
			name: "exclusive against a system that declares access",
			regs: []reg{fixed("a", reads(p)), fixed("b", exclusive)},
			want: []conflict{{core.FixedUpdate, "a", "b", nil}},
		},
		{
			name: "exclusive against a resource reader",
			regs: []reg{fixed("a", exclusive), fixed("b", readsRes(g), emits(s))},
			want: []conflict{{core.FixedUpdate, "a", "b", nil}},
		},
		{
			name: "exclusive against exclusive",
			regs: []reg{fixed("a", exclusive), fixed("b", exclusive)},
			want: []conflict{{core.FixedUpdate, "a", "b", nil}},
		},

		// Pairs that do not conflict.
		{name: "read/read on a component", regs: []reg{fixed("a", reads(p)), fixed("b", reads(p))}},
		{name: "read/read on a resource", regs: []reg{fixed("a", readsRes(g)), fixed("b", readsRes(g))}},
		{name: "writes to different components", regs: []reg{fixed("a", writes(p)), fixed("b", writes(v))}},
		// Events never conflict: they are delivered one tick late.
		{name: "two emitters of one event", regs: []reg{fixed("a", emits(s)), fixed("b", emits(s))}},
		{name: "an emitter and a consumer of one event", regs: []reg{fixed("a", emits(h)), fixed("b", consumes(h))}},
		{name: "exclusive against a system that only uses events", regs: []reg{fixed("a", exclusive), fixed("b", emits(s), consumes(h))}},
		{name: "two consumers of one event", regs: []reg{fixed("a", consumes(h)), fixed("b", consumes(h))}},
		{name: "one system emits and consumes the same event", regs: []reg{fixed("a", emits(h), consumes(h))}},
		{
			name: "the same type as a component and as a resource is two keys",
			regs: []reg{fixed("a", writes(p)), fixed("b", writesRes(p)), fixed("c", emits(p), consumes(p))},
		},
		{
			name: "write/write in different stages",
			regs: []reg{fixed("a", writes(p)), in(core.Update, "b", writes(p))},
		},
		{name: "exclusive against a system that declares nothing", regs: []reg{fixed("a", exclusive), fixed("b")}},
		{name: "exclusive systems in different stages", regs: []reg{fixed("a", exclusive), in(core.Update, "b", exclusive)}},

		// Conflicting pairs that are ordered.
		{name: "ordered by After", regs: []reg{fixed("a", writes(p), after("b")), fixed("b", writes(p))}},
		{name: "ordered by Before", regs: []reg{fixed("a", writes(p), before("b")), fixed("b", writes(p))}},
		{
			name: "ordered through a third system",
			regs: []reg{fixed("a", writes(p)), fixed("m", after("a")), fixed("z", writes(p), after("m"))},
		},
		{
			name: "ordered through a long chain declared from both ends",
			regs: []reg{
				fixed("a", writes(p), before("k1")), fixed("k1"), fixed("k2", after("k1")),
				fixed("k3", after("k2"), before("z")), fixed("z", reads(p)),
			},
		},
		{name: "exclusive, ordered", regs: []reg{fixed("a", exclusive, after("b")), fixed("b", writes(p))}},
		{
			name: "three writers in a chain",
			regs: []reg{fixed("a", writes(p)), fixed("b", writes(p), after("a")), fixed("c", writes(p), after("b"))},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := rand.New(rand.NewPCG(3, 4))
			for round := range 10 {
				regs := tt.regs
				if round > 0 {
					regs = shuffled(r, regs)
				}
				err := newApp(t, regs).Start()
				if tt.want == nil {
					if err != nil {
						t.Fatalf("Start: %v", err)
					}
					continue
				}
				if !errors.Is(err, core.ErrSystemConflict) {
					t.Fatalf("Start error = %v, want ErrSystemConflict", err)
				}
				var got []conflict
				for _, e := range joined(err) {
					var ce *core.ConflictError
					if !errors.As(e, &ce) {
						t.Fatalf("unexpected error %v (%T)", e, e)
					}
					got = append(got, conflict{ce.Stage, ce.Systems[0], ce.Systems[1], ce.Keys})
					// The message names both systems and every key.
					msg := ce.Error()
					for _, part := range append([]string{ce.Systems[0], ce.Systems[1], ce.Stage.String()}, keyStrings(ce.Keys)...) {
						if !strings.Contains(msg, part) {
							t.Errorf("message %q does not mention %q", msg, part)
						}
					}
				}
				if !slices.EqualFunc(got, tt.want, func(a, b conflict) bool {
					return a.stage == b.stage && a.a == b.a && a.b == b.b && slices.Equal(a.keys, b.keys)
				}) {
					t.Fatalf("round %d: conflicts = %v\nwant %v", round, got, tt.want)
				}
			}
		})
	}
}

// joined returns the errors err joins, or err alone.
func joined(err error) []error {
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		return j.Unwrap()
	}
	return []error{err}
}

func keyStrings(keys []core.AccessKey) []string {
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = k.String()
	}
	return out
}

// TestScheduleConflictFailsStartup is the exit gate "an unordered conflicting
// pair of systems fails at startup": Start returns the error before any
// plugin is initialized, and the App never runs.
func TestScheduleConflictFailsStartup(t *testing.T) {
	var j journal
	physics := &fake{id: "physics", j: &j, onBuild: func(app *core.App) error {
		return app.AddSystem(core.FixedUpdate, core.System{
			Name: "physics.integrate", Writes: core.Types(core.T[position]()), Run: noop,
		})
	}}
	ai := &fake{id: "ai", j: &j, onBuild: func(app *core.App) error {
		return app.AddSystem(core.FixedUpdate, core.System{
			Name: "ai.steer", Writes: core.Types(core.T[position]()), Run: noop,
		})
	}}
	app := core.NewApp(physics, ai)

	err := app.Start()
	var ce *core.ConflictError
	if !errors.As(err, &ce) {
		t.Fatalf("Start error = %v, want a *ConflictError", err)
	}
	want := core.ConflictError{
		Stage:   core.FixedUpdate,
		Systems: [2]string{"ai.steer", "physics.integrate"},
		Keys:    []core.AccessKey{{Kind: core.AccessComponent, Type: core.T[position]()}},
	}
	if ce.Stage != want.Stage || ce.Systems != want.Systems || !slices.Equal(ce.Keys, want.Keys) {
		t.Errorf("conflict = %+v, want %+v", *ce, want)
	}
	const wantMsg = `core: unordered conflicting systems: "ai.steer" and "physics.integrate" in FixedUpdate conflict on component core_test.position; order them with After or Before`
	if err.Error() != wantMsg {
		t.Errorf("message = %q\nwant      %q", err.Error(), wantMsg)
	}

	if want := []string{"build:ai", "build:physics"}; !slices.Equal(j.events, want) {
		t.Errorf("lifecycle = %v, want %v (no Init after a failed schedule)", j.events, want)
	}
	if err := app.RunStage(core.FixedUpdate); !errors.Is(err, core.ErrLifecycle) {
		t.Errorf("RunStage after a failed Start = %v, want ErrLifecycle", err)
	}
	if got := app.SystemOrder(core.FixedUpdate); got != nil {
		t.Errorf("SystemOrder after a failed Start = %v, want nil", got)
	}
	if err := app.Shutdown(); err != nil {
		t.Errorf("Shutdown after a failed Start = %v, want nil", err)
	}

	// Ordering the pair is the fix.
	ai.onBuild = func(app *core.App) error {
		return app.AddSystem(core.FixedUpdate, core.System{
			Name: "ai.steer", Writes: core.Types(core.T[position]()), Before: []string{"physics.integrate"}, Run: noop,
		})
	}
	fixedApp := core.NewApp(physics, ai)
	if err := fixedApp.Start(); err != nil {
		t.Fatalf("Start with the pair ordered: %v", err)
	}
	if got, want := fixedApp.SystemOrder(core.FixedUpdate), []string{"ai.steer", "physics.integrate"}; !slices.Equal(got, want) {
		t.Errorf("SystemOrder = %v, want %v", got, want)
	}
}

func TestScheduleCycles(t *testing.T) {
	tests := []struct {
		name string
		regs []reg
		want []core.SystemCycleError
		msg  string // message of the first cycle
	}{
		{
			name: "a system after itself",
			regs: []reg{fixed("a", after("a")), fixed("b")},
			want: []core.SystemCycleError{{Stage: core.FixedUpdate, Systems: []string{"a"}}},
			msg:  "core: system order cycle in FixedUpdate: a after a",
		},
		{
			name: "a system before itself",
			regs: []reg{fixed("a", before("a"))},
			want: []core.SystemCycleError{{Stage: core.FixedUpdate, Systems: []string{"a"}}},
		},
		{
			name: "two systems, by After",
			regs: []reg{fixed("a", after("b")), fixed("b", after("a"))},
			want: []core.SystemCycleError{{Stage: core.FixedUpdate, Systems: []string{"a", "b"}}},
			msg:  "core: system order cycle in FixedUpdate: a after b after a",
		},
		{
			name: "two systems, After against Before",
			regs: []reg{fixed("a", after("b"), before("b")), fixed("b")},
			want: []core.SystemCycleError{{Stage: core.FixedUpdate, Systems: []string{"a", "b"}}},
		},
		{
			name: "three systems, with bystanders on both sides",
			// first -> (a after c after b after a) -> last
			regs: []reg{
				fixed("first"),
				fixed("a", after("c", "first")), fixed("c", after("b")), fixed("b", after("a")),
				fixed("last", after("a")),
			},
			want: []core.SystemCycleError{{Stage: core.FixedUpdate, Systems: []string{"a", "c", "b"}}},
			msg:  "core: system order cycle in FixedUpdate: a after c after b after a",
		},
		{
			name: "one cycle per stage is reported",
			regs: []reg{
				fixed("a", after("b")), fixed("b", after("a")),
				in(core.Render, "x", before("y")), in(core.Render, "y", before("x")),
				in(core.Update, "fine"),
			},
			want: []core.SystemCycleError{
				{Stage: core.FixedUpdate, Systems: []string{"a", "b"}},
				{Stage: core.Render, Systems: []string{"x", "y"}},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := rand.New(rand.NewPCG(5, 6))
			for round := range 10 {
				regs := tt.regs
				if round > 0 {
					regs = shuffled(r, regs)
				}
				err := newApp(t, regs).Start()
				if !errors.Is(err, core.ErrSystemCycle) {
					t.Fatalf("Start error = %v, want ErrSystemCycle", err)
				}
				errs := joined(err)
				if len(errs) != len(tt.want) {
					t.Fatalf("got %d errors (%v), want %d", len(errs), err, len(tt.want))
				}
				for i, e := range errs {
					var ce *core.SystemCycleError
					if !errors.As(e, &ce) {
						t.Fatalf("unexpected error %v (%T)", e, e)
					}
					if ce.Stage != tt.want[i].Stage || !slices.Equal(ce.Systems, tt.want[i].Systems) {
						t.Errorf("round %d: cycle = %+v, want %+v", round, *ce, tt.want[i])
					}
				}
				if tt.msg != "" && errs[0].Error() != tt.msg {
					t.Errorf("message = %q, want %q", errs[0].Error(), tt.msg)
				}
			}
		})
	}
}

func TestScheduleValidation(t *testing.T) {
	tests := []struct {
		name string
		regs []reg
		want []string // "sentinel: substring" of each expected error, in order
	}{
		{
			name: "empty name",
			regs: []reg{{core.Update, core.System{Run: noop}}},
			want: []string{"core: invalid system|registration index 0 (Update) has an empty name"},
		},
		{
			name: "no Run function",
			regs: []reg{{core.FixedUpdate, core.System{Name: "a"}}},
			want: []string{`core: invalid system|"a" has no Run function`},
		},
		{
			name: "stage out of range",
			regs: []reg{in(core.Stage(6), "a"), in(core.Stage(255), "b")},
			want: []string{`core: invalid stage|"a" is registered in Stage(6)`, `core: invalid stage|"b" is registered in Stage(255)`},
		},
		{
			name: "zero TypeID in each declaration",
			regs: []reg{
				fixed("a", reads(core.TypeID{})), fixed("b", writes(core.T[position](), core.TypeID{})),
				fixed("c", readsRes(core.TypeID{})), fixed("d", writesRes(core.TypeID{})),
				fixed("e", emits(core.TypeID{})), fixed("f", consumes(core.TypeID{})),
			},
			want: []string{
				`core: invalid system|"a" lists the zero TypeID in Reads`,
				`core: invalid system|"b" lists the zero TypeID in Writes`,
				`core: invalid system|"c" lists the zero TypeID in ReadsRes`,
				`core: invalid system|"d" lists the zero TypeID in WritesRes`,
				`core: invalid system|"e" lists the zero TypeID in Emits`,
				`core: invalid system|"f" lists the zero TypeID in Consumes`,
			},
		},
		{
			name: "duplicate name in one stage",
			regs: []reg{fixed("a"), fixed("a")},
			want: []string{`core: duplicate system name|"a" is registered more than once (in FixedUpdate and FixedUpdate)`},
		},
		{
			name: "duplicate name across stages",
			regs: []reg{in(core.Render, "a"), fixed("a"), fixed("b")},
			want: []string{`core: duplicate system name|"a" is registered more than once (in FixedUpdate and Render)`},
		},
		{
			name: "three of one name are two duplicates",
			regs: []reg{fixed("a"), fixed("a"), fixed("a")},
			want: []string{"core: duplicate system name|", "core: duplicate system name|"},
		},
		{
			name: "After names an unregistered system",
			regs: []reg{fixed("a", after("ghost"))},
			want: []string{`core: order names an unknown system|"a" (FixedUpdate) lists "ghost" in After, which is not registered`},
		},
		{
			name: "Before names an unregistered system",
			regs: []reg{fixed("a", before("ghost"))},
			want: []string{`core: order names an unknown system|"a" (FixedUpdate) lists "ghost" in Before, which is not registered`},
		},
		{
			name: "After names a system of another stage",
			regs: []reg{in(core.Update, "a", after("b")), fixed("b")},
			want: []string{`core: order names an unknown system|"a" (Update) lists "b" in After, which runs in FixedUpdate`},
		},
		{
			name: "Before names a system of another stage",
			regs: []reg{fixed("a", before("b")), in(core.Update, "b")},
			want: []string{`core: order names an unknown system|"a" (FixedUpdate) lists "b" in Before, which runs in Update`},
		},
		{
			name: "empty name in After and Before",
			regs: []reg{fixed("a", after(""), before(""))},
			want: []string{`core: invalid system|"a" lists an empty name in After`, `core: invalid system|"a" lists an empty name in Before`},
		},
		{
			name: "a name that is itself invalid is reported once, not also as unknown",
			regs: []reg{fixed("a", after("b")), {core.FixedUpdate, core.System{Name: "b"}}, fixed("c", before("d")), in(core.Stage(9), "d")},
			want: []string{`core: invalid system|"b" has no Run function`, `core: invalid stage|"d" is registered in Stage(9)`},
		},
		{
			name: "everything wrong is reported together, in name order",
			regs: []reg{
				fixed("z", after("ghost")),
				{core.FixedUpdate, core.System{Name: "m"}},
				fixed("d"), in(core.Update, "d"),
				{core.Render, core.System{Run: noop}},
			},
			want: []string{
				"core: invalid system|registration index 4 (Render) has an empty name",
				`core: duplicate system name|"d"`,
				`core: invalid system|"m" has no Run function`,
				`core: order names an unknown system|"z" (FixedUpdate) lists "ghost" in After`,
			},
		},
		{
			name: "validation errors hide cycles and conflicts until fixed",
			regs: []reg{
				fixed("a", after("b"), writes(core.T[position]())), fixed("b", after("a")),
				fixed("c", writes(core.T[position]())), fixed("d", after("ghost")),
			},
			want: []string{`core: order names an unknown system|"d"`},
		},
		{
			name: "cycles hide conflicts until fixed",
			regs: []reg{
				fixed("a", after("b")), fixed("b", after("a")),
				in(core.Update, "c", writes(core.T[position]())), in(core.Update, "d", writes(core.T[position]())),
			},
			want: []string{"core: system order cycle|in FixedUpdate: a after b after a"},
		},
	}
	sentinels := []core.Error{
		core.ErrInvalidSystem, core.ErrInvalidStage, core.ErrDuplicateSystem,
		core.ErrUnknownSystem, core.ErrSystemCycle, core.ErrSystemConflict,
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := newApp(t, tt.regs)
			err := app.Start()
			if err == nil {
				t.Fatal("Start succeeded")
			}
			errs := joined(err)
			if len(errs) != len(tt.want) {
				t.Fatalf("got %d errors, want %d:\n%v", len(errs), len(tt.want), err)
			}
			for i, e := range errs {
				sentinel, substr, _ := strings.Cut(tt.want[i], "|")
				for _, s := range sentinels {
					if got, want := errors.Is(e, s), string(s) == sentinel; got != want {
						t.Errorf("error %d (%v): errors.Is(%q) = %v, want %v", i, e, s, got, want)
					}
				}
				if !strings.Contains(e.Error(), substr) {
					t.Errorf("error %d = %q, want it to contain %q", i, e, substr)
				}
			}
			if got := app.SystemOrder(core.FixedUpdate); got != nil {
				t.Errorf("SystemOrder after a failed Start = %v, want nil", got)
			}
		})
	}
}

func TestSystemLifecycle(t *testing.T) {
	t.Run("systems are registered in Build, not Init", func(t *testing.T) {
		var initErr error
		p := &fake{
			id: "p",
			onBuild: func(app *core.App) error {
				return app.AddSystem(core.Update, core.System{Name: "built", Run: noop})
			},
			onInit: func(app *core.App) error {
				initErr = app.AddSystem(core.Update, core.System{Name: "late", Run: noop})
				return nil
			},
		}
		app := core.NewApp(p)
		if err := app.AddSystem(core.Update, core.System{Name: "root", Run: noop}); err != nil {
			t.Fatalf("AddSystem before Start: %v", err)
		}
		if got := app.SystemOrder(core.Update); got != nil {
			t.Errorf("SystemOrder before Start = %v, want nil", got)
		}
		if err := app.Start(); err != nil {
			t.Fatalf("Start: %v", err)
		}
		if !errors.Is(initErr, core.ErrLifecycle) {
			t.Errorf("AddSystem in Init = %v, want ErrLifecycle", initErr)
		}
		if err := app.AddSystem(core.Update, core.System{Name: "later", Run: noop}); !errors.Is(err, core.ErrLifecycle) {
			t.Errorf("AddSystem after Start = %v, want ErrLifecycle", err)
		}
		if got, want := app.SystemOrder(core.Update), []string{"built", "root"}; !slices.Equal(got, want) {
			t.Errorf("SystemOrder = %v, want %v", got, want)
		}
		if err := app.Shutdown(); err != nil {
			t.Fatalf("Shutdown: %v", err)
		}
		if err := app.AddSystem(core.Update, core.System{Name: "dead", Run: noop}); !errors.Is(err, core.ErrLifecycle) {
			t.Errorf("AddSystem after Shutdown = %v, want ErrLifecycle", err)
		}
	})

	t.Run("RunStage needs a running app and a real stage", func(t *testing.T) {
		ran := 0
		app := newApp(t, []reg{fixed("a", run(func(*core.SystemCtx) { ran++ }))})
		if err := app.RunStage(core.FixedUpdate); !errors.Is(err, core.ErrLifecycle) {
			t.Errorf("RunStage before Start = %v, want ErrLifecycle", err)
		}
		if err := app.Start(); err != nil {
			t.Fatalf("Start: %v", err)
		}
		for _, st := range []core.Stage{6, 200} {
			if err := app.RunStage(st); !errors.Is(err, core.ErrInvalidStage) {
				t.Errorf("RunStage(%s) = %v, want ErrInvalidStage", st, err)
			}
			if got := app.SystemOrder(st); got != nil {
				t.Errorf("SystemOrder(%s) = %v, want nil", st, got)
			}
		}
		for range 3 {
			if err := app.RunStage(core.FixedUpdate); err != nil {
				t.Fatalf("RunStage: %v", err)
			}
		}
		if err := app.RunStage(core.Render); err != nil { // a stage with no systems
			t.Fatalf("RunStage(Render): %v", err)
		}
		if ran != 3 {
			t.Errorf("system ran %d times, want 3", ran)
		}
		if err := app.Shutdown(); err != nil {
			t.Fatalf("Shutdown: %v", err)
		}
		if err := app.RunStage(core.FixedUpdate); !errors.Is(err, core.ErrLifecycle) {
			t.Errorf("RunStage after Shutdown = %v, want ErrLifecycle", err)
		}
		if ran != 3 {
			t.Errorf("system ran after Shutdown")
		}
	})

	t.Run("systems do not run during Init", func(t *testing.T) {
		var initErr error
		p := &fake{id: "p", onInit: func(app *core.App) error {
			initErr = app.RunStage(core.FixedUpdate)
			return nil
		}}
		app := core.NewApp(p)
		if err := app.Start(); err != nil {
			t.Fatalf("Start: %v", err)
		}
		if !errors.Is(initErr, core.ErrLifecycle) {
			t.Errorf("RunStage in Init = %v, want ErrLifecycle", initErr)
		}
	})

	t.Run("RunStage is not re-entrant", func(t *testing.T) {
		var app *core.App
		var inner error
		innerRan := false
		app = newApp(t, []reg{
			fixed("outer", run(func(*core.SystemCtx) { inner = app.RunStage(core.Update) })),
			in(core.Update, "inner", run(func(*core.SystemCtx) { innerRan = true })),
		})
		if err := app.Start(); err != nil {
			t.Fatalf("Start: %v", err)
		}
		if err := app.RunStage(core.FixedUpdate); err != nil {
			t.Fatalf("RunStage: %v", err)
		}
		if !errors.Is(inner, core.ErrLifecycle) || innerRan {
			t.Errorf("RunStage from inside a system = %v (ran: %v), want ErrLifecycle and no run", inner, innerRan)
		}
		// The refused call did not poison the schedule.
		if err := app.RunStage(core.Update); err != nil || !innerRan {
			t.Errorf("RunStage(Update) afterwards = %v (ran: %v), want nil and a run", err, innerRan)
		}
	})

	t.Run("a panicking system poisons the schedule", func(t *testing.T) {
		var log []string
		app := start(t, []reg{
			fixed("a", run(func(*core.SystemCtx) { log = append(log, "a") })),
			fixed("b", run(func(*core.SystemCtx) { panic("boom") })),
			fixed("c", run(func(*core.SystemCtx) { log = append(log, "c") })),
		})
		got := func() (v any) {
			defer func() { v = recover() }()
			_ = app.RunStage(core.FixedUpdate)
			return nil
		}()
		if got != "boom" {
			t.Fatalf("recovered %v, want the system's own panic value", got)
		}
		if want := []string{"a"}; !slices.Equal(log, want) {
			t.Errorf("ran %v, want %v (nothing runs after the panic)", log, want)
		}
		for _, st := range allStages {
			if err := app.RunStage(st); !errors.Is(err, core.ErrLifecycle) {
				t.Errorf("RunStage(%s) after a panic = %v, want ErrLifecycle", st, err)
			}
		}
		if len(log) != 1 {
			t.Errorf("systems ran on a poisoned schedule: %v", log)
		}
		if err := app.Shutdown(); err != nil {
			t.Errorf("Shutdown of a poisoned app = %v, want nil", err)
		}
	})

	t.Run("the App keeps its own copy of the declarations", func(t *testing.T) {
		afterList := []string{"b"}
		writeList := core.Types(core.T[position]())
		app := core.NewApp()
		sys := core.System{Name: "a", After: afterList, Writes: writeList, Run: noop}
		if err := app.AddSystem(core.FixedUpdate, sys); err != nil {
			t.Fatal(err)
		}
		afterList[0] = "ghost"
		writeList[0] = core.TypeID{}
		if err := app.AddSystem(core.FixedUpdate, core.System{Name: "b", Run: noop}); err != nil {
			t.Fatal(err)
		}
		if err := app.Start(); err != nil {
			t.Fatalf("Start: %v", err)
		}
		if got, want := app.SystemOrder(core.FixedUpdate), []string{"b", "a"}; !slices.Equal(got, want) {
			t.Errorf("SystemOrder = %v, want %v", got, want)
		}
	})
}

func TestStageString(t *testing.T) {
	want := []string{"PreUpdate", "FixedUpdate", "Update", "PostUpdate", "Render", "PostRender"}
	for i, st := range allStages {
		if int(st) != i {
			t.Errorf("%s = %d, want %d: the constants are the frame order", st, st, i)
		}
		if st.String() != want[i] {
			t.Errorf("Stage(%d).String() = %q, want %q", i, st, want[i])
		}
	}
	if got := core.Stage(6).String(); got != "Stage(6)" {
		t.Errorf("Stage(6).String() = %q", got)
	}
}

// frameApp returns a started App with systems in every stage that read and
// write resources through their contexts, the way real systems will.
func frameApp(tb testing.TB, checks bool, workers int) (*core.App, *tickClock) {
	tb.Helper()
	app := core.NewApp()
	if err := app.SetAccessChecks(checks); err != nil {
		tb.Fatal(err)
	}
	if err := app.SetSystemWorkers(workers); err != nil {
		tb.Fatal(err)
	}
	c := &tickClock{}
	app.SetResource(c)
	app.SetResource(&navGrid{})

	tick := func(ctx *core.SystemCtx) { ctx.MustResource[*tickClock]().tick++ }
	look := func(ctx *core.SystemCtx) {
		if g, ok := ctx.Resource[*navGrid](); ok && ctx.HasResource[*tickClock]() {
			_ = g.cells
		}
		ctx.CheckRead(core.AccessKey{Kind: core.AccessComponent, Type: core.T[position]()})
		ctx.CheckWrite(core.AccessKey{Kind: core.AccessEvent, Type: core.T[hitEvent]()})
	}
	swap := func(ctx *core.SystemCtx) { ctx.SetResource(ctx.MustResource[*navGrid]()) }
	for _, st := range allStages {
		prefix := strings.ToLower(st.String())
		add := func(s core.System) {
			tb.Helper()
			if err := app.AddSystem(st, s); err != nil {
				tb.Fatal(err)
			}
		}
		add(core.System{Name: prefix + ".tick", WritesRes: core.Types(core.T[*tickClock]()), Run: tick})
		add(core.System{
			Name:     prefix + ".look",
			After:    []string{prefix + ".tick", prefix + ".swap"},
			ReadsRes: core.Types(core.T[*navGrid](), core.T[*tickClock]()),
			Reads:    core.Types(core.T[position]()),
			Emits:    core.Types(core.T[hitEvent]()),
			Run:      look,
		})
		add(core.System{Name: prefix + ".swap", WritesRes: core.Types(core.T[*navGrid]()), Run: swap})
		add(core.System{Name: prefix + ".world", Exclusive: true, After: []string{prefix + ".look"}, Run: tick})
	}
	if err := app.Start(); err != nil {
		tb.Fatalf("Start: %v", err)
	}
	tb.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			tb.Error(err)
		}
	})
	return app, c
}

// TestRunStageZeroAllocs is the allocation gate for the run path, serial
// and parallel: a frame's worth of stages allocates nothing once the
// schedule is built, with checks off (the release path) and, as it
// happens, with checks on.
func TestRunStageZeroAllocs(t *testing.T) {
	for _, tc := range []struct {
		checks  bool
		workers int
	}{{false, 1}, {true, 1}, {false, 4}, {true, 4}} {
		t.Run(fmt.Sprintf("checks=%v/workers=%d", tc.checks, tc.workers), func(t *testing.T) {
			app, c := frameApp(t, tc.checks, tc.workers)
			const runs = 200
			allocs := testing.AllocsPerRun(runs, func() {
				for _, st := range allStages {
					if err := app.RunStage(st); err != nil {
						panic(err)
					}
				}
			})
			if allocs != 0 {
				t.Errorf("a frame of RunStage calls allocates %v times, want 0", allocs)
			}
			// AllocsPerRun calls the function once more to warm up; two
			// systems per stage tick the clock.
			if want := uint64((runs + 1) * len(allStages) * 2); c.tick != want {
				t.Errorf("clock ticked %d times, want %d: the systems did not all run", c.tick, want)
			}
		})
	}
}

// BenchmarkRunStage times a stage of four trivial systems, two of which
// share a batch: with workers=4 it measures what running a batch on the
// pool costs over running it serially.
func BenchmarkRunStage(b *testing.B) {
	for _, tc := range []struct {
		checks  bool
		workers int
	}{{false, 1}, {true, 1}, {false, 4}} {
		name := fmt.Sprintf("checks=%v", tc.checks)
		if tc.workers > 1 {
			name += fmt.Sprintf("/workers=%d", tc.workers)
		}
		b.Run(name, func(b *testing.B) {
			app, _ := frameApp(b, tc.checks, tc.workers)
			b.ReportAllocs()
			for b.Loop() {
				if err := app.RunStage(core.FixedUpdate); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
