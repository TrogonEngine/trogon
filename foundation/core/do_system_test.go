package core_test

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/trogonengine/trogon/foundation/core"
)

// doFromSystem runs one frame whose Update system calls app.Do after
// recursing depth times, and returns what the frame panicked with.
func doFromSystem(t *testing.T, depth int) (recovered any) {
	t.Helper()
	var app *core.App
	var deep func(n int)
	deep = func(n int) {
		if n > 0 {
			deep(n - 1)
			return
		}
		_ = app.Do(t.Context(), func() error { return nil })
	}
	app = start(t, []reg{in(core.Update, "caller", run(func(*core.SystemCtx) { deep(depth) }))})
	defer func() { recovered = recover() }()
	_ = app.Frame(0)
	return nil
}

// app.Do from a system would wait for a safe point that cannot come while
// the system runs: it panics with ErrDoDeadlock (blueprint §5.5), also from
// deep inside the system, where the stack it reads is long.
func TestDoFromSystemPanics(t *testing.T) {
	for _, depth := range []int{0, 2000} {
		t.Run(fmt.Sprint("depth ", depth), func(t *testing.T) {
			r := doFromSystem(t, depth)
			err, ok := r.(error)
			if !ok || !errors.Is(err, core.ErrDoDeadlock) {
				t.Fatalf("Do from a system panicked with %v, want ErrDoDeadlock", r)
			}
		})
	}
}

// A goroutine that is not a system may call Do while a system runs: it
// waits for the next safe point as usual.
func TestDoDuringASystemFromAnotherGoroutine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var app *core.App
		var wg sync.WaitGroup
		var doErr error
		ran, spawned := false, false
		app = start(t, []reg{in(core.Update, "spawner", run(func(*core.SystemCtx) {
			if spawned {
				return
			}
			spawned = true
			wg.Go(func() { doErr = app.Do(t.Context(), func() error { ran = true; return nil }) })
			synctest.Wait() // the goroutine is waiting in Do, with this system running
		}))})
		if err := app.Frame(0); err != nil {
			t.Fatal(err)
		}
		if ran {
			t.Fatal("the thunk ran while a system was running")
		}
		if err := app.Frame(0); err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		if doErr != nil || !ran {
			t.Fatalf("Do = %v, ran %v; want nil and true", doErr, ran)
		}
	})
}

// sysLog is a SystemObserver that records what it is told.
type sysLog struct{ events []string }

func (l *sysLog) SystemStart(c *core.SystemCtx) {
	l.events = append(l.events, fmt.Sprintf("start %s %s %d", c.System(), c.Plugin(), c.ID()))
}
func (l *sysLog) SystemEnd(c *core.SystemCtx) { l.events = append(l.events, "end "+c.System()) }

// The observer is told about every system, in the order they run, with the
// plugin whose Build registered it and a schedule-wide ID.
func TestSystemObserver(t *testing.T) {
	obs := &sysLog{}
	noop := func(*core.SystemCtx) {}
	p := &fake{id: "physics", onBuild: func(app *core.App) error {
		if err := app.SetSystemObserver(obs); err != nil {
			return err
		}
		if err := app.AddSystem(core.FixedUpdate, core.System{Name: "physics.step", Run: noop}); err != nil {
			return err
		}
		return app.AddSystem(core.Update, core.System{Name: "physics.sync", Run: noop})
	}}
	app := core.NewApp(p)
	if err := app.AddSystem(core.PreUpdate, core.System{Name: "loose", Run: noop}); err != nil {
		t.Fatal(err)
	}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Shutdown() })
	if n := app.SystemCount(); n != 3 {
		t.Fatalf("SystemCount = %d, want 3", n)
	}
	if err := app.RunStage(core.Update); err != nil {
		t.Fatal(err)
	}
	if err := app.RunStage(core.PreUpdate); err != nil {
		t.Fatal(err)
	}
	if err := app.RunStage(core.FixedUpdate); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"start physics.sync physics 2", "end physics.sync",
		"start loose  0", "end loose",
		"start physics.step physics 1", "end physics.step",
	}
	if fmt.Sprint(obs.events) != fmt.Sprint(want) {
		t.Fatalf("observer saw %q\nwant %q", obs.events, want)
	}
	if err := app.SetSystemObserver(nil); !errors.Is(err, core.ErrLifecycle) {
		t.Fatalf("SetSystemObserver after Start = %v, want ErrLifecycle", err)
	}
}

type nopObserver struct{}

func (nopObserver) SystemStart(*core.SystemCtx) {}
func (nopObserver) SystemEnd(*core.SystemCtx)   {}

// An observer adds no allocation to a frame.
func TestSystemObserverZeroAllocs(t *testing.T) {
	app := newApp(t, []reg{in(core.Update, "a", run(func(*core.SystemCtx) {})), in(core.PostUpdate, "b", run(func(*core.SystemCtx) {}))})
	if err := app.SetSystemObserver(nopObserver{}); err != nil {
		t.Fatal(err)
	}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Shutdown() })
	if n := testing.AllocsPerRun(100, func() { _ = app.Frame(0) }); n != 0 {
		t.Fatalf("a frame with an observer allocates %v times", n)
	}
}
