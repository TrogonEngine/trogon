package core_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

func componentKey(id core.TypeID) core.AccessKey {
	return core.AccessKey{Kind: core.AccessComponent, Type: id}
}

func resourceKey(id core.TypeID) core.AccessKey {
	return core.AccessKey{Kind: core.AccessResource, Type: id}
}

func eventKey(id core.TypeID) core.AccessKey {
	return core.AccessKey{Kind: core.AccessEvent, Type: id}
}

// runSystem starts an App holding one system, "probe", with the given
// declaration and body, plus a *navGrid and a *tickClock resource, and runs
// it once. It returns what the run panicked with, or nil.
func runSystem(t *testing.T, checks bool, decl func(*core.System), body func(*core.SystemCtx)) (app *core.App, panicked any) {
	t.Helper()
	app = core.NewApp()
	if err := app.SetAccessChecks(checks); err != nil {
		t.Fatal(err)
	}
	app.SetResource(&navGrid{cells: 4})
	app.SetResource(&tickClock{})
	sys := core.System{Name: "probe", Run: body}
	if decl != nil {
		decl(&sys)
	}
	if err := app.AddSystem(core.FixedUpdate, sys); err != nil {
		t.Fatal(err)
	}
	if err := app.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { panicked = recover() }()
	if err := app.RunStage(core.FixedUpdate); err != nil {
		t.Fatalf("RunStage: %v", err)
	}
	return app, nil
}

// TestUndeclaredAccess is the exit gate "undeclared access is caught": in
// checked mode a system that touches something outside its declaration
// panics with an *AccessError naming the system and the key, and a system
// that stays inside its declaration does not.
func TestUndeclaredAccess(t *testing.T) {
	grid, clock := core.T[*navGrid](), core.T[*tickClock]()
	pos, vel := core.T[position](), core.T[velocity]()
	hit, sfx := core.T[hitEvent](), core.T[sfxEvent]()

	type violation struct {
		key   core.AccessKey
		write bool
		field string // the System field the message must point at
	}
	tests := []struct {
		name string
		decl func(*core.System)
		body func(*core.SystemCtx)
		want *violation // nil: the access is allowed
	}{
		// Resources, through the SystemCtx accessors.
		{
			name: "Resource with nothing declared",
			body: func(c *core.SystemCtx) { c.Resource[*navGrid]() },
			want: &violation{resourceKey(grid), false, "ReadsRes"},
		},
		{
			name: "MustResource with nothing declared",
			body: func(c *core.SystemCtx) { c.MustResource[*navGrid]() },
			want: &violation{resourceKey(grid), false, "ReadsRes"},
		},
		{
			name: "HasResource with nothing declared",
			body: func(c *core.SystemCtx) { c.HasResource[*navGrid]() },
			want: &violation{resourceKey(grid), false, "ReadsRes"},
		},
		{
			name: "SetResource with nothing declared",
			body: func(c *core.SystemCtx) { c.SetResource(&navGrid{}) },
			want: &violation{resourceKey(grid), true, "WritesRes"},
		},
		{
			name: "RemoveResource with nothing declared",
			body: func(c *core.SystemCtx) { c.RemoveResource[*navGrid]() },
			want: &violation{resourceKey(grid), true, "WritesRes"},
		},
		{
			name: "reading a resource other than the one declared",
			decl: readsRes(clock),
			body: func(c *core.SystemCtx) { c.MustResource[*navGrid]() },
			want: &violation{resourceKey(grid), false, "ReadsRes"},
		},
		{
			name: "a resource is not the type it points to",
			decl: readsRes(core.T[navGrid]()),
			body: func(c *core.SystemCtx) { c.MustResource[*navGrid]() },
			want: &violation{resourceKey(grid), false, "ReadsRes"},
		},
		{
			name: "a component declaration does not cover the resource of the same type",
			decl: writes(grid),
			body: func(c *core.SystemCtx) { c.MustResource[*navGrid]() },
			want: &violation{resourceKey(grid), false, "ReadsRes"},
		},
		{
			name: "SetResource with only a read declared",
			decl: readsRes(grid),
			body: func(c *core.SystemCtx) { c.SetResource(&navGrid{}) },
			want: &violation{resourceKey(grid), true, "WritesRes"},
		},
		{
			name: "RemoveResource with only a read declared",
			decl: readsRes(grid),
			body: func(c *core.SystemCtx) { c.RemoveResource[*navGrid]() },
			want: &violation{resourceKey(grid), true, "WritesRes"},
		},
		{
			name: "the violation is caught after allowed accesses",
			decl: readsRes(grid),
			body: func(c *core.SystemCtx) {
				c.MustResource[*navGrid]()
				c.MustResource[*tickClock]()
			},
			want: &violation{resourceKey(clock), false, "ReadsRes"},
		},
		{
			name: "reads with a read declared",
			decl: readsRes(grid),
			body: func(c *core.SystemCtx) {
				g, ok := c.Resource[*navGrid]()
				if !ok || g.cells != 4 || !c.HasResource[*navGrid]() || c.MustResource[*navGrid]() != g {
					panic("the accessors did not return the App's resource")
				}
			},
		},
		{
			name: "reads and writes with a write declared",
			decl: writesRes(grid),
			body: func(c *core.SystemCtx) {
				c.MustResource[*navGrid]().cells++
				next := &navGrid{cells: 9}
				c.SetResource(next)
				if c.MustResource[*navGrid]() != next {
					panic("SetResource did not replace the resource")
				}
				if !c.RemoveResource[*navGrid]() || c.HasResource[*navGrid]() {
					panic("RemoveResource did not remove the resource")
				}
			},
		},
		{
			name: "a type listed for both reading and writing may be written",
			decl: func(s *core.System) { readsRes(grid)(s); writesRes(grid)(s) },
			body: func(c *core.SystemCtx) { c.SetResource(c.MustResource[*navGrid]()) },
		},
		{
			name: "reading an unset resource that was declared is not a violation",
			decl: readsRes(core.T[*settings]()),
			body: func(c *core.SystemCtx) {
				if _, ok := c.Resource[*settings](); ok || c.HasResource[*settings]() {
					panic("an unset resource reads as present")
				}
			},
		},

		// Components and events, through the generic checks a world view or
		// an event bus wrapper will call.
		{
			name: "component read with nothing declared",
			body: func(c *core.SystemCtx) { c.CheckRead(componentKey(pos)) },
			want: &violation{componentKey(pos), false, "Reads"},
		},
		{
			name: "component write with only a read declared",
			decl: reads(pos),
			body: func(c *core.SystemCtx) { c.CheckWrite(componentKey(pos)) },
			want: &violation{componentKey(pos), true, "Writes"},
		},
		{
			name: "component write of a type other than the one declared",
			decl: writes(pos),
			body: func(c *core.SystemCtx) { c.CheckWrite(componentKey(vel)) },
			want: &violation{componentKey(vel), true, "Writes"},
		},
		{
			name: "a resource declaration does not cover the component of the same type",
			decl: writesRes(pos),
			body: func(c *core.SystemCtx) { c.CheckRead(componentKey(pos)) },
			want: &violation{componentKey(pos), false, "Reads"},
		},
		{
			name: "component read and write with a write declared",
			decl: writes(pos),
			body: func(c *core.SystemCtx) {
				c.CheckRead(componentKey(pos))
				c.CheckWrite(componentKey(pos))
			},
		},
		{
			name: "component read with a read declared",
			decl: reads(pos, vel),
			body: func(c *core.SystemCtx) {
				c.CheckRead(componentKey(pos))
				c.CheckRead(componentKey(vel))
			},
		},
		{
			name: "emit with nothing declared",
			body: func(c *core.SystemCtx) { c.CheckWrite(eventKey(hit)) },
			want: &violation{eventKey(hit), true, "Emits"},
		},
		{
			name: "consume with nothing declared",
			body: func(c *core.SystemCtx) { c.CheckRead(eventKey(hit)) },
			want: &violation{eventKey(hit), false, "Consumes"},
		},
		{
			name: "emit with only Consumes declared",
			decl: consumes(hit),
			body: func(c *core.SystemCtx) { c.CheckWrite(eventKey(hit)) },
			want: &violation{eventKey(hit), true, "Emits"},
		},
		{
			name: "consume with only Emits declared",
			decl: emits(hit),
			body: func(c *core.SystemCtx) { c.CheckRead(eventKey(hit)) },
			want: &violation{eventKey(hit), false, "Consumes"},
		},
		{
			name: "emit of an event other than the one declared",
			decl: emits(hit),
			body: func(c *core.SystemCtx) { c.CheckWrite(eventKey(sfx)) },
			want: &violation{eventKey(sfx), true, "Emits"},
		},
		{
			name: "emit and consume with both declared",
			decl: func(s *core.System) { emits(hit)(s); consumes(hit, sfx)(s) },
			body: func(c *core.SystemCtx) {
				c.CheckWrite(eventKey(hit))
				c.CheckRead(eventKey(hit))
				c.CheckRead(eventKey(sfx))
			},
		},

		// Exclusive systems.
		{
			name: "an exclusive system may touch anything",
			decl: exclusive,
			body: func(c *core.SystemCtx) {
				c.MustResource[*navGrid]().cells++
				c.SetResource(&tickClock{})
				c.RemoveResource[*navGrid]()
				c.CheckWrite(componentKey(pos))
				c.CheckRead(componentKey(vel))
				c.CheckWrite(eventKey(hit))
				c.CheckRead(eventKey(sfx))
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, got := runSystem(t, true, tt.decl, tt.body)
			if tt.want == nil {
				if got != nil {
					t.Fatalf("panicked with %v, want the access allowed", got)
				}
				return
			}
			err, ok := got.(error)
			if !ok {
				t.Fatalf("panicked with %v (%T), want an error", got, got)
			}
			if !errors.Is(err, core.ErrUndeclaredAccess) {
				t.Errorf("errors.Is(%v, ErrUndeclaredAccess) = false", err)
			}
			var ae *core.AccessError
			if !errors.As(err, &ae) {
				t.Fatalf("panicked with %v (%T), want an *AccessError", err, err)
			}
			want := core.AccessError{System: "probe", Stage: core.FixedUpdate, Key: tt.want.key, Write: tt.want.write}
			if *ae != want {
				t.Errorf("AccessError = %+v, want %+v", *ae, want)
			}
			verb := map[core.AccessKind][2]string{
				core.AccessComponent: {"reads", "writes"},
				core.AccessResource:  {"reads", "writes"},
				core.AccessEvent:     {"consumes", "emits"},
			}[tt.want.key.Kind]
			wantMsg := fmt.Sprintf(`core: undeclared access: system "probe" (FixedUpdate) %s %s; declare it in %s`,
				verb[map[bool]int{false: 0, true: 1}[tt.want.write]], tt.want.key, tt.want.field)
			if ae.Error() != wantMsg {
				t.Errorf("message = %q\nwant      %q", ae.Error(), wantMsg)
			}
		})
	}
}

// TestUndeclaredAccessNamesTheSystem runs several systems and checks that the
// one at fault is the one named, that the systems before it ran, and that the
// ones after it did not.
func TestUndeclaredAccessNamesTheSystem(t *testing.T) {
	var log []string
	note := func(c *core.SystemCtx) { log = append(log, c.System()) }
	app := core.NewApp()
	app.SetResource(&navGrid{})
	for _, r := range []reg{
		in(core.Update, "a.reader", readsRes(core.T[*navGrid]()), run(func(c *core.SystemCtx) {
			note(c)
			c.MustResource[*navGrid]()
		})),
		in(core.Update, "b.rebuild", readsRes(core.T[*navGrid]()), after("a.reader"), run(func(c *core.SystemCtx) {
			note(c)
			c.SetResource(&navGrid{cells: 1}) // declared as a read only
		})),
		in(core.Update, "c.later", after("b.rebuild"), run(note)),
	} {
		if err := app.AddSystem(r.stage, r.sys); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}

	got := func() (v any) {
		defer func() { v = recover() }()
		_ = app.RunStage(core.Update)
		return nil
	}()
	ae, ok := got.(*core.AccessError)
	if !ok {
		t.Fatalf("panicked with %v (%T), want an *AccessError", got, got)
	}
	want := core.AccessError{
		System: "b.rebuild", Stage: core.Update, Write: true,
		Key: core.AccessKey{Kind: core.AccessResource, Type: core.T[*navGrid]()},
	}
	if *ae != want {
		t.Errorf("AccessError = %+v, want %+v", *ae, want)
	}
	const wantMsg = `core: undeclared access: system "b.rebuild" (Update) writes resource *core_test.navGrid; declare it in WritesRes`
	if ae.Error() != wantMsg {
		t.Errorf("message = %q\nwant      %q", ae.Error(), wantMsg)
	}
	if want := []string{"a.reader", "b.rebuild"}; !slices.Equal(log, want) {
		t.Errorf("ran %v, want %v", log, want)
	}
	// The refused write did not happen.
	if g := app.MustResource[*navGrid](); g.cells != 0 {
		t.Errorf("the undeclared SetResource went through: cells = %d", g.cells)
	}
	// The world may be torn, so the schedule stays stopped.
	if err := app.RunStage(core.Update); !errors.Is(err, core.ErrLifecycle) {
		t.Errorf("RunStage after an undeclared access = %v, want ErrLifecycle", err)
	}
}

// TestAccessChecksOff proves the switch: with checks off nothing is checked,
// and the accessors still do their work.
func TestAccessChecksOff(t *testing.T) {
	next := &navGrid{cells: 7}
	app, got := runSystem(t, false, nil, func(c *core.SystemCtx) {
		c.MustResource[*navGrid]().cells++
		c.SetResource(next)
		c.RemoveResource[*tickClock]()
		c.CheckRead(componentKey(core.T[position]()))
		c.CheckWrite(componentKey(core.T[position]()))
		c.CheckWrite(eventKey(core.T[hitEvent]()))
	})
	if got != nil {
		t.Fatalf("panicked with %v with checks off", got)
	}
	if app.MustResource[*navGrid]() != next || app.HasResource[*tickClock]() {
		t.Error("the accessors did not reach the App's registry")
	}

	started := core.NewApp()
	if err := started.Start(); err != nil {
		t.Fatal(err)
	}
	if err := started.SetAccessChecks(false); !errors.Is(err, core.ErrLifecycle) {
		t.Errorf("SetAccessChecks after Start = %v, want ErrLifecycle", err)
	}
}

func TestSystemCtxIdentity(t *testing.T) {
	type seen struct {
		name  string
		stage core.Stage
	}
	var got []seen
	note := run(func(c *core.SystemCtx) { got = append(got, seen{c.System(), c.Stage()}) })
	app := start(t, []reg{in(core.Render, "draw", note), in(core.PreUpdate, "pump", note), in(core.Render, "cull", note, before("draw"))})
	for _, st := range allStages {
		if err := app.RunStage(st); err != nil {
			t.Fatal(err)
		}
	}
	want := []seen{{"pump", core.PreUpdate}, {"cull", core.Render}, {"draw", core.Render}}
	if !slices.Equal(got, want) {
		t.Errorf("contexts = %v, want %v", got, want)
	}
}

func TestTypeID(t *testing.T) {
	if core.T[position]() != core.T[position]() {
		t.Error("T[position]() != T[position]()")
	}
	distinct := []core.TypeID{
		core.T[position](), core.T[*position](), core.T[velocity](), core.T[[]position](),
		core.T[meters](), core.T[seconds](), core.T[float32](), core.T[error](), core.T[any](), {},
	}
	for i, a := range distinct {
		for j, b := range distinct {
			if (a == b) != (i == j) {
				t.Errorf("%v == %v is %v", a, b, a == b)
			}
		}
	}
	names := map[core.TypeID]string{
		core.T[position]():  "core_test.position",
		core.T[*position](): "*core_test.position",
		core.T[float32]():   "float32",
		core.T[error]():     "error",
		{}:                  "<no type>",
	}
	for id, want := range names {
		if got := id.String(); got != want {
			t.Errorf("TypeID.String() = %q, want %q", got, want)
		}
	}
	if got := core.Types(); len(got) != 0 {
		t.Errorf("Types() = %v, want empty", got)
	}
	if got, want := core.Types(core.T[position](), core.T[velocity]()), []core.TypeID{core.T[position](), core.T[velocity]()}; !slices.Equal(got, want) {
		t.Errorf("Types(...) = %v, want %v", got, want)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		if core.T[position]() == core.T[velocity]() {
			panic("distinct types compare equal")
		}
	}); allocs != 0 {
		t.Errorf("T allocates %v times, want 0", allocs)
	}
}

func TestAccessKeyString(t *testing.T) {
	tests := []struct {
		key  core.AccessKey
		want string
	}{
		{componentKey(core.T[position]()), "component core_test.position"},
		{resourceKey(core.T[*navGrid]()), "resource *core_test.navGrid"},
		{eventKey(core.T[hitEvent]()), "event core_test.hitEvent"},
		{core.AccessKey{}, "AccessKind(0) <no type>"},
	}
	for _, tt := range tests {
		if got := tt.key.String(); got != tt.want {
			t.Errorf("AccessKey.String() = %q, want %q", got, tt.want)
		}
	}
	// The same type under different kinds is different keys.
	if componentKey(core.T[position]()) == resourceKey(core.T[position]()) {
		t.Error("a component key equals the resource key of the same type")
	}
}
