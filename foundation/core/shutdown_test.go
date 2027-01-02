package core_test

import (
	"bytes"
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

// syncLog records events from several goroutines in the order they happen.
type syncLog struct {
	mu     sync.Mutex
	events []string
}

func (l *syncLog) add(event string) {
	l.mu.Lock()
	l.events = append(l.events, event)
	l.mu.Unlock()
}

func (l *syncLog) get() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.events)
}

// goid returns the ID of the calling goroutine, from its stack header.
func goid() string {
	var buf [64]byte
	n := runtime.Stack(buf[:], false)
	id, _, _ := bytes.Cut(bytes.TrimPrefix(buf[:n], []byte("goroutine ")), []byte(" "))
	return string(id)
}

// simPlugin is a plugin whose system blocks the simulation the way a
// pipelined frame does: at the hand-off to a renderer that stopped
// consuming, or at the join of an async job whose result never comes. Its
// task group runs that job, and a task that waits in app.Do for a frame
// that never comes. It implements Drainer and records every step of the
// shutdown in log.
type simPlugin struct {
	core.BasePlugin
	t       *testing.T
	log     *syncLog
	block   string        // "handoff" or "join"
	blocked chan struct{} // closed when the system starts waiting
	group   *core.TaskGroup
	main    string // goroutine expected to run Shutdown
}

func (*simPlugin) ID() string { return "sim" }

func (p *simPlugin) Build(app *core.App) error {
	handoff := make(chan int)    // the renderer's packet channel: nobody receives
	results := make(chan string) // the async job's result: never sent
	return app.AddSystem(core.Update, core.System{Name: "sim.wait", Run: func(ctx *core.SystemCtx) {
		close(p.blocked)
		switch p.block {
		case "handoff":
			select {
			case handoff <- 1:
				p.t.Error("the packet was taken")
			case <-ctx.Context().Done():
				p.log.add("system released from the hand-off")
			}
		case "join":
			select {
			case r := <-results:
				p.t.Errorf("job result %q", r)
			case <-ctx.Context().Done():
				p.log.add("system released from the join")
			}
		}
	}})
}

func (p *simPlugin) Init(app *core.App) error {
	g, err := app.NewTaskGroup("jobs", nil)
	if err != nil {
		return err
	}
	p.group = g
	_ = g.Go("job", func(ctx context.Context) error {
		<-ctx.Done()
		p.log.add("job cancelled")
		return ctx.Err()
	})
	_ = g.Go("caller", func(ctx context.Context) error {
		<-p.blocked
		err := app.Do(ctx, func() error {
			p.t.Error("a thunk ran after the simulation stopped")
			return nil
		})
		if !errors.Is(err, core.ErrDoQueueClosed) {
			p.t.Errorf("Do at shutdown = %v, want ErrDoQueueClosed", err)
		}
		p.log.add("Do released")
		return nil
	})
	return nil
}

func (p *simPlugin) Drain(ctx context.Context, app *core.App) error {
	if p.group.Context().Err() != nil {
		p.t.Error("the task group was cancelled before the hand-offs drained")
	}
	if app.Context().Err() == nil {
		p.t.Error("hand-offs drained before the simulation stopped")
	}
	// Let every released goroutine run on: a task still waiting in Do
	// would log after "drain" and fail the order.
	synctest.Wait()
	p.log.add("drain")
	return nil
}

func (p *simPlugin) Shutdown(*core.App) error {
	if goid() != p.main {
		p.t.Error("plugin Shutdown ran on another goroutine than the one that called App.Shutdown")
	}
	p.log.add("shutdown")
	return nil
}

// TestShutdownReleasesBlockedSimulation is the §15.3 edge case "simulation
// blocked at the hand-off or an async join during shutdown". A frame runs on
// a simulation goroutine and blocks in a system; the main goroutine stops
// the simulation, which releases it, and then shuts the App down. Every
// step must come in order: stop simulation, drain the hand-offs, cancel the
// task groups, then plugin Shutdown on the main goroutine.
func TestShutdownReleasesBlockedSimulation(t *testing.T) {
	for _, block := range []string{"handoff", "join"} {
		t.Run(block, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				log := &syncLog{}
				p := &simPlugin{t: t, log: log, block: block, blocked: make(chan struct{}), main: goid()}
				app := core.NewApp(p)
				if err := app.Start(); err != nil {
					t.Fatal(err)
				}

				var sim sync.WaitGroup
				var frameErr error
				sim.Go(func() { frameErr = app.Frame(time.Second / 60) })
				synctest.Wait() // the system, the job and the Do caller are all blocked
				if got := log.get(); len(got) != 0 {
					t.Fatalf("events before stopping: %v", got)
				}

				app.Stop() // the main thread ends the run (the window closed)
				sim.Wait()
				if frameErr != nil {
					t.Fatalf("Frame: %v", frameErr)
				}
				if !app.QuitRequested() {
					t.Error("Stop did not request quit")
				}

				start := time.Now()
				if err := app.Shutdown(); err != nil {
					t.Fatalf("Shutdown: %v", err)
				}
				if waited := time.Since(start); waited != 0 {
					t.Errorf("Shutdown waited %v; every blocked operation should have let go at once", waited)
				}
				want := []string{
					"system released from the " + map[string]string{"handoff": "hand-off", "join": "join"}[block],
					"Do released",
					"drain",
					"job cancelled",
					"shutdown",
				}
				if got := log.get(); !slices.Equal(got, want) {
					t.Fatalf("shutdown ran\n  %q\nwant\n  %q", got, want)
				}
			})
		})
	}
}

// TestShutdownStopsTheSimulationFirst checks the order without a blocked
// frame, and that Shutdown itself cancels the run context when nobody
// called Stop.
func TestShutdownStopsTheSimulationFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		log := &syncLog{}
		p := &simPlugin{t: t, log: log, blocked: make(chan struct{}), main: goid()}
		app := core.NewApp(p)
		if app.Context().Err() != nil {
			t.Fatal("the run context of a new App is cancelled")
		}
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		ctx := app.Context()
		close(p.blocked) // let the Do caller wait for a frame that will not come
		synctest.Wait()
		if err := app.Shutdown(); err != nil {
			t.Fatalf("Shutdown: %v", err)
		}
		if ctx.Err() == nil {
			t.Error("Shutdown left the run context live")
		}
		want := []string{"Do released", "drain", "job cancelled", "shutdown"}
		if got := log.get(); !slices.Equal(got, want) {
			t.Fatalf("shutdown ran %q, want %q", got, want)
		}
	})
}

func TestAppNewTaskGroupOnlyInInit(t *testing.T) {
	app := core.NewApp(&fake{id: "a", onInit: func(app *core.App) error {
		g, err := app.NewTaskGroup("ok", nil)
		if err != nil || g.Name() != "ok" {
			t.Errorf("NewTaskGroup in Init = %v, %v", g, err)
		}
		return nil
	}, onBuild: func(app *core.App) error {
		if _, err := app.NewTaskGroup("early", nil); !errors.Is(err, core.ErrLifecycle) {
			t.Errorf("NewTaskGroup in Build = %v, want ErrLifecycle", err)
		}
		return nil
	}})
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := app.NewTaskGroup("late", nil); !errors.Is(err, core.ErrLifecycle) {
		t.Errorf("NewTaskGroup after Start = %v, want ErrLifecycle", err)
	}
	if err := app.Shutdown(); err != nil {
		t.Fatal(err)
	}
}

// TestShutdownSkipsPluginsAStuckTaskMayUse is the §15.3 edge case "TaskGroup
// timeout while a goroutine is stuck in a system or FFI call". The stuck
// task's plugin is not shut down, nor is the device plugin it depends on:
// a live goroutine may still touch what they hold. Unrelated plugins still
// shut down, and the error names the stuck group, its task and the plugins
// skipped.
func TestShutdownSkipsPluginsAStuckTaskMayUse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		j := &journal{}
		var mu sync.Mutex
		add := func(e string) { mu.Lock(); j.add(e); mu.Unlock() }
		release := make(chan struct{})
		var stopped sync.WaitGroup
		stopped.Add(1)

		device := &fake{id: "device", provides: caps("gfx.device")}
		renderer := &fake{id: "renderer", requires: caps("gfx.device"), onInit: func(app *core.App) error {
			g, err := app.NewTaskGroup("upload", nil)
			if err != nil {
				return err
			}
			return g.Go("driver-call", func(context.Context) error {
				defer stopped.Done()
				<-release // ignores cancellation, like a call into the driver that never returns
				return nil
			})
		}}
		audio := &fake{id: "audio", onInit: func(app *core.App) error {
			g, err := app.NewTaskGroup("mixer", nil)
			if err != nil {
				return err
			}
			return g.Go("stream", func(ctx context.Context) error {
				<-ctx.Done()
				add("mixer stopped")
				return nil
			})
		}}
		for _, f := range []*fake{device, renderer, audio} {
			f.j = j
		}
		app := core.NewApp(device, renderer, audio)
		app.SetShutdownTimeout(2 * time.Second)
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		mu.Lock()
		j.events = nil
		mu.Unlock()

		start := time.Now()
		err := app.Shutdown()
		if waited := time.Since(start); waited != 2*time.Second {
			t.Errorf("Shutdown took %v, want the 2s timeout", waited)
		}
		if !errors.Is(err, core.ErrTaskTimeout) {
			t.Fatalf("Shutdown = %v, want ErrTaskTimeout", err)
		}
		var te *core.TaskTimeoutError
		if !errors.As(err, &te) || te.Group != "upload" || !slices.Equal(te.Tasks, []string{"driver-call"}) {
			t.Fatalf("timeout error = %+v; want group upload, tasks [driver-call]", te)
		}
		for _, want := range []string{
			`shutdown plugin "renderer" skipped, nothing it holds was released: its task group upload is stuck`,
			`shutdown plugin "device" skipped, nothing it holds was released: plugin "renderer" depends on it`,
		} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("Shutdown error does not say %q:\n%v", want, err)
			}
		}
		mu.Lock()
		got := slices.Clone(j.events)
		mu.Unlock()
		if want := []string{"mixer stopped", "shutdown:audio"}; !slices.Equal(got, want) {
			t.Errorf("shutdown ran %v, want %v (renderer and device skipped)", got, want)
		}

		close(release) // the bubble must end with no goroutine left
		stopped.Wait()
	})
}

// TestShutdownUnwindsTaskGroupsOfAFailedInit checks that an Init failure
// takes the same path: groups created before the failure, the failing
// plugin's own included, are cancelled before the earlier plugins shut down.
func TestShutdownUnwindsTaskGroupsOfAFailedInit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		log := &syncLog{}
		group := func(name string) func(*core.App) error {
			return func(app *core.App) error {
				g, err := app.NewTaskGroup(name, nil)
				if err != nil {
					return err
				}
				return g.Go("task", func(ctx context.Context) error {
					<-ctx.Done()
					log.add(name + " cancelled")
					return nil
				})
			}
		}
		a := &fake{id: "a", onInit: group("a-tasks")}
		b := &fake{id: "b", requires: nil, after: caps("a.cap"), onInit: func(app *core.App) error {
			if err := group("b-tasks")(app); err != nil {
				return err
			}
			return errors.New("no device")
		}}
		a.provides = caps("a.cap")
		j := &journal{}
		a.j, b.j = j, j
		err := core.NewApp(a, b).Start()
		if err == nil || !strings.Contains(err.Error(), "no device") {
			t.Fatalf("Start = %v, want the Init error", err)
		}
		got := log.get()
		slices.Sort(got) // the two groups are cancelled together
		if want := []string{"a-tasks cancelled", "b-tasks cancelled"}; !slices.Equal(got, want) {
			t.Fatalf("cancelled %v, want %v", got, want)
		}
		if want := []string{"init:a", "init:b", "shutdown:a"}; !slices.Equal(j.events[len(j.events)-3:], want) {
			t.Fatalf("lifecycle %v, want it to end with %v", j.events, want)
		}
	})
}
