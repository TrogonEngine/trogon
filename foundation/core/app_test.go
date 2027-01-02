package core_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

// chain returns plugins p0 <- p1 <- ... <- p(n-1), each requiring the
// previous one's capability, listed in reverse so that only resolution can
// produce the expected order.
func chain(j *journal, n int) []*fake {
	ps := make([]*fake, n)
	for i := range n {
		f := &fake{id: fmt.Sprintf("p%d", i), provides: caps(fmt.Sprintf("cap%d", i)), j: j}
		if i > 0 {
			f.requires = caps(fmt.Sprintf("cap%d", i-1))
		}
		ps[n-1-i] = f
	}
	return ps
}

func asPlugins(fs []*fake) []core.Plugin {
	out := make([]core.Plugin, len(fs))
	for i, f := range fs {
		out[i] = f
	}
	return out
}

func find(fs []*fake, id string) *fake {
	for _, f := range fs {
		if f.id == id {
			return f
		}
	}
	panic("no plugin " + id)
}

func TestLifecycleOrder(t *testing.T) {
	var j journal
	app := core.NewApp(asPlugins(chain(&j, 3))...)
	if err := app.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if got, want := app.Order(), []string{"p0", "p1", "p2"}; !slices.Equal(got, want) {
		t.Errorf("Order() = %v, want %v", got, want)
	}
	if err := app.Shutdown(); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	want := []string{
		"build:p0", "build:p1", "build:p2",
		"init:p0", "init:p1", "init:p2",
		"shutdown:p2", "shutdown:p1", "shutdown:p0",
	}
	if !slices.Equal(j.events, want) {
		t.Errorf("events =\n  %v\nwant\n  %v", j.events, want)
	}
}

// TestReverseShutdownKeepsLayering checks the blueprint's example: shutdown
// runs game -> editor -> ui -> render -> window, so GPU resources go before
// the surface.
func TestReverseShutdownKeepsLayering(t *testing.T) {
	var j journal
	app := core.NewApp(
		&fake{id: "window", provides: caps("platform.window"), j: &j},
		&fake{id: "game", requires: caps("editor"), j: &j},
		&fake{id: "render", provides: caps("gfx.renderer"), requires: caps("platform.window"), j: &j},
		&fake{id: "editor", provides: caps("editor"), requires: caps("ui"), j: &j},
		&fake{id: "ui", provides: caps("ui"), requires: caps("gfx.renderer"), j: &j},
	)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	j.events = nil
	if err := app.Shutdown(); err != nil {
		t.Fatal(err)
	}
	want := []string{"shutdown:game", "shutdown:editor", "shutdown:ui", "shutdown:render", "shutdown:window"}
	if !slices.Equal(j.events, want) {
		t.Errorf("shutdown order = %v, want %v", j.events, want)
	}
}

func TestInitFailureUnwinds(t *testing.T) {
	const n = 4
	for k := range n {
		t.Run(fmt.Sprintf("fail at p%d", k), func(t *testing.T) {
			var j journal
			ps := chain(&j, n)
			errInit := errors.New("init boom")
			find(ps, fmt.Sprintf("p%d", k)).initErr = errInit
			app := core.NewApp(asPlugins(ps)...)

			err := app.Start()
			if !errors.Is(err, errInit) {
				t.Fatalf("Start error = %v, want it to wrap %v", err, errInit)
			}
			if want := fmt.Sprintf(`core: init plugin "p%d": init boom`, k); !strings.Contains(err.Error(), want) {
				t.Errorf("error %q does not contain %q", err, want)
			}

			var want []string
			for i := range n {
				want = append(want, fmt.Sprintf("build:p%d", i))
			}
			for i := 0; i <= k; i++ {
				want = append(want, fmt.Sprintf("init:p%d", i))
			}
			// Only plugins that finished Init are shut down; the failing one
			// cleans up after itself.
			for i := k - 1; i >= 0; i-- {
				want = append(want, fmt.Sprintf("shutdown:p%d", i))
			}
			if !slices.Equal(j.events, want) {
				t.Errorf("events =\n  %v\nwant\n  %v", j.events, want)
			}

			// The app is finished: Shutdown is a no-op, Start cannot retry.
			j.events = nil
			if err := app.Shutdown(); err != nil {
				t.Errorf("Shutdown after failed Start = %v, want nil", err)
			}
			if err := app.Start(); !errors.Is(err, core.ErrLifecycle) {
				t.Errorf("second Start = %v, want ErrLifecycle", err)
			}
			if len(j.events) != 0 {
				t.Errorf("lifecycle methods called after failed Start: %v", j.events)
			}
		})
	}
}

func TestInitFailureJoinsShutdownErrors(t *testing.T) {
	var j journal
	ps := chain(&j, 4)
	errInit := errors.New("init p3")
	errStop0 := errors.New("stop p0")
	errStop1 := errors.New("stop p1")
	find(ps, "p3").initErr = errInit
	find(ps, "p0").stopErr = errStop0
	find(ps, "p1").stopErr = errStop1

	err := core.NewApp(asPlugins(ps)...).Start()
	for _, target := range []error{errInit, errStop0, errStop1} {
		if !errors.Is(err, target) {
			t.Errorf("errors.Is(err, %v) = false; err = %v", target, err)
		}
	}
	// A failing Shutdown does not stop the unwinding.
	want := []string{"shutdown:p2", "shutdown:p1", "shutdown:p0"}
	if got := j.events[len(j.events)-3:]; !slices.Equal(got, want) {
		t.Errorf("unwind = %v, want %v", got, want)
	}
}

func TestShutdownCollectsEveryError(t *testing.T) {
	var j journal
	ps := chain(&j, 3)
	errStop2 := errors.New("stop p2")
	errStop0 := errors.New("stop p0")
	find(ps, "p2").stopErr = errStop2
	find(ps, "p0").stopErr = errStop0
	app := core.NewApp(asPlugins(ps)...)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	j.events = nil

	err := app.Shutdown()
	if !errors.Is(err, errStop2) || !errors.Is(err, errStop0) {
		t.Fatalf("Shutdown error = %v, want both %v and %v", err, errStop2, errStop0)
	}
	for _, s := range []string{`core: shutdown plugin "p2": stop p2`, `core: shutdown plugin "p0": stop p0`} {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("error %q does not contain %q", err, s)
		}
	}
	if want := []string{"shutdown:p2", "shutdown:p1", "shutdown:p0"}; !slices.Equal(j.events, want) {
		t.Errorf("events = %v, want %v", j.events, want)
	}

	// Shutdown is idempotent.
	j.events = nil
	if err := app.Shutdown(); err != nil {
		t.Errorf("second Shutdown = %v, want nil", err)
	}
	if len(j.events) != 0 {
		t.Errorf("second Shutdown called plugins: %v", j.events)
	}
}

func TestBuildFailureStopsBeforeInit(t *testing.T) {
	var j journal
	ps := chain(&j, 3)
	errBuild := errors.New("build boom")
	find(ps, "p1").buildErr = errBuild
	app := core.NewApp(asPlugins(ps)...)

	err := app.Start()
	if !errors.Is(err, errBuild) {
		t.Fatalf("Start = %v, want it to wrap %v", err, errBuild)
	}
	if !strings.Contains(err.Error(), `core: build plugin "p1"`) {
		t.Errorf("error %q does not name the plugin", err)
	}
	if want := []string{"build:p0", "build:p1"}; !slices.Equal(j.events, want) {
		t.Errorf("events = %v, want %v (no Init, no Shutdown)", j.events, want)
	}
	if err := app.Shutdown(); err != nil || len(j.events) != 2 {
		t.Errorf("Shutdown after failed Build = %v with events %v; want nil and no calls", err, j.events)
	}
}

func TestResolutionFailureCallsNoLifecycleMethod(t *testing.T) {
	var j journal
	app := core.NewApp(
		&fake{id: "a", requires: caps("nothing"), j: &j},
		&fake{id: "b", j: &j},
	)
	if err := app.Start(); !errors.Is(err, core.ErrMissingProvider) {
		t.Fatalf("Start = %v, want ErrMissingProvider", err)
	}
	if len(j.events) != 0 {
		t.Errorf("lifecycle methods called: %v", j.events)
	}
}

func TestLifecycleMisuse(t *testing.T) {
	t.Run("Shutdown before Start is a no-op", func(t *testing.T) {
		var j journal
		app := core.NewApp(&fake{id: "a", j: &j})
		if err := app.Shutdown(); err != nil || len(j.events) != 0 {
			t.Errorf("Shutdown = %v, events %v; want nil and none", err, j.events)
		}
		// Start still works afterwards.
		if err := app.Start(); err != nil {
			t.Errorf("Start after early Shutdown = %v", err)
		}
	})
	t.Run("Start twice", func(t *testing.T) {
		app := core.NewApp()
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		if err := app.Start(); !errors.Is(err, core.ErrLifecycle) {
			t.Errorf("second Start = %v, want ErrLifecycle", err)
		}
	})
	t.Run("AddPlugins after Start", func(t *testing.T) {
		app := core.NewApp()
		if err := app.AddPlugins(&fake{id: "a"}); err != nil {
			t.Fatalf("AddPlugins before Start = %v", err)
		}
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		if got := app.Order(); !slices.Equal(got, []string{"a"}) {
			t.Errorf("Order() = %v, want [a]", got)
		}
		if err := app.AddPlugins(&fake{id: "b"}); !errors.Is(err, core.ErrLifecycle) {
			t.Errorf("AddPlugins after Start = %v, want ErrLifecycle", err)
		}
	})
	t.Run("Shutdown from Init", func(t *testing.T) {
		var inner error
		app := core.NewApp(&fake{id: "a", onInit: func(app *core.App) error {
			inner = app.Shutdown()
			return nil
		}})
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		if !errors.Is(inner, core.ErrLifecycle) {
			t.Errorf("Shutdown inside Init = %v, want ErrLifecycle", inner)
		}
	})
	t.Run("zero App", func(t *testing.T) {
		var app core.App
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		if err := app.Shutdown(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestNewAppCopiesPluginSlice(t *testing.T) {
	ps := []core.Plugin{&fake{id: "a"}}
	app := core.NewApp(ps...)
	ps[0] = &fake{id: "b"}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	if got := app.Order(); !slices.Equal(got, []string{"a"}) {
		t.Errorf("Order() = %v, want [a]", got)
	}
}

// TestTwoPhaseStart checks that Build sees resources from plugins earlier in
// the order, and Init sees resources from every plugin, including later ones.
func TestTwoPhaseStart(t *testing.T) {
	type renderer struct{ name string }
	type overlay struct{ name string }

	var sawRendererInBuild, sawOverlayInInit, hasOverlayCap, hasMissingCap bool
	app := core.NewApp(
		&fake{
			id: "game", requires: caps("gfx.renderer"), after: caps("debug.overlay"),
			onBuild: func(app *core.App) error {
				_, sawRendererInBuild = app.Resource[*renderer]()
				return nil
			},
		},
		&fake{
			id: "zoverlay", provides: caps("debug.overlay"),
			onBuild: func(app *core.App) error {
				app.SetResource(&overlay{name: "overlay"})
				return nil
			},
		},
		&fake{
			id: "render", provides: caps("gfx.renderer"),
			onBuild: func(app *core.App) error {
				app.SetResource(&renderer{name: "null"})
				return nil
			},
		},
		&fake{
			id: "late", requires: caps("gfx.renderer"),
			onInit: func(app *core.App) error {
				hasOverlayCap = app.HasCapability("debug.overlay")
				hasMissingCap = app.HasCapability("not.there")
				_, sawOverlayInInit = app.Resource[*overlay]()
				return nil
			},
		},
	)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	if got, want := app.Order(), []string{"render", "late", "zoverlay", "game"}; !slices.Equal(got, want) {
		t.Errorf("Order() = %v, want %v", got, want)
	}
	if !sawRendererInBuild {
		t.Error("game's Build did not see the renderer resource built before it")
	}
	if !sawOverlayInInit {
		t.Error("late's Init did not see the overlay resource built after it")
	}
	if !hasOverlayCap || hasMissingCap {
		t.Errorf("HasCapability = %v/%v, want true/false", hasOverlayCap, hasMissingCap)
	}
}

func TestBasePluginIsNoOp(t *testing.T) {
	var b core.BasePlugin
	if b.Provides() != nil || b.Requires() != nil || b.OptionalAfter() != nil {
		t.Error("BasePlugin declarations are not nil")
	}
	if b.Build(nil) != nil || b.Init(nil) != nil || b.Shutdown(nil) != nil {
		t.Error("BasePlugin lifecycle methods returned errors")
	}
}

type clock struct{ core.BasePlugin }

func (clock) ID() string                  { return "clock" }
func (clock) Provides() []core.Capability { return []core.Capability{"time.clock"} }

func ExampleApp() {
	app := core.NewApp(clock{})
	if err := app.Start(); err != nil {
		fmt.Println(err)
		return
	}
	defer func() {
		if err := app.Shutdown(); err != nil {
			fmt.Println(err)
		}
	}()
	fmt.Println(app.Order(), app.HasCapability("time.clock"))
	// Output: [clock] true
}
