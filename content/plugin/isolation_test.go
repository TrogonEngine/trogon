package plugin_test

import (
	"bytes"
	"errors"
	"os"
	"testing"

	"github.com/trogonengine/trogon/content/plugin"
	"github.com/trogonengine/trogon/foundation/core"
)

func sibling(t *testing.T, id, mode string, limit uint64) *plugin.Process {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p, err := plugin.New(plugin.Config{ID: id, Path: exe, Args: []string{"-test.run=^TestPeer$"}, Env: []string{"TROGON_TEST_PEER=" + mode, "GORACE=atexit_sleep_ms=0"}, MaxMemoryBytes: limit})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSiblingIsolation(t *testing.T) {
	bad, good := sibling(t, "bad", "crash", 0), sibling(t, "good", "echo", 0)
	if !errors.Is(bad.Restart(), plugin.ErrClosed) {
		t.Fatal("restart before init")
	}
	app := core.NewApp(bad, good)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	if good.Restart() == nil {
		t.Fatal("replaced a healthy process")
	}
	for i := range 2 {
		if _, err := bad.Call(t.Context(), 2, nil); err == nil {
			t.Fatal("expected crash")
		}
		assertClosed(t, bad)
		if got, err := good.Call(t.Context(), 2, []byte("ok")); err != nil || !bytes.Equal(got, []byte("ok")) {
			t.Fatal(got, err)
		}
		if err := app.Frame(1); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			if err := bad.Restart(); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := app.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(bad.Restart(), plugin.ErrClosed) {
		t.Fatal("restart after shutdown")
	}
}

type counter struct {
	core.BasePlugin
	ticks byte
}

func (*counter) ID() string { return "counter" }
func (c *counter) Build(app *core.App) error {
	return app.AddSystem(core.FixedUpdate, core.System{Name: "counter.tick", Run: func(*core.SystemCtx) { c.ticks++ }})
}

func TestIsolatedChild(t *testing.T) {
	if os.Getenv("TROGON_TEST_COUNTER") == "" {
		return
	}
	c := &counter{}
	app := core.NewApp(c)
	err := plugin.ServeApp(os.Stdin, os.Stdout, app, func(op uint32, _ []byte) ([]byte, error) {
		if op == 3 {
			panic("counter plugin failed")
		}
		err := (core.ManualDriver{}).Step(app)
		return []byte{c.ticks}, err
	})
	if err != nil {
		os.Exit(42)
	}
	os.Exit(0)
}

func TestIsolatedCorePlugin(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	spawn := func(id string) *plugin.Process {
		p, err := plugin.New(plugin.Config{ID: id, Path: exe, Args: []string{"-test.run=^TestIsolatedChild$"}, Env: []string{"TROGON_TEST_COUNTER=yes", "GORACE=atexit_sleep_ms=0"}})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b := spawn("left"), spawn("right")
	app := core.NewApp(a, b)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	tick := func(p *plugin.Process, n byte) {
		t.Helper()
		got, err := p.Call(t.Context(), 2, nil)
		if err != nil || !bytes.Equal(got, []byte{n}) {
			t.Fatalf("%s tick %d: %v %v", p.ID(), n, got, err)
		}
	}
	tick(a, 1)
	tick(b, 1)
	if _, err := a.Call(t.Context(), 3, nil); err == nil {
		t.Fatal("child panic went unnoticed")
	}
	tick(b, 2)
	if err := a.Restart(); err != nil {
		t.Fatal(err)
	}
	tick(a, 1)
	tick(b, 3)
	if err := app.Shutdown(); err != nil {
		t.Fatal(err)
	}
}

// The child fails before answering hello until its dependency is available.
func TestOptionalChild(t *testing.T) {
	path := os.Getenv("TROGON_TEST_DEPENDENCY")
	if path == "" {
		return
	}
	if _, err := os.Stat(path); err != nil {
		panic("service failed during startup")
	}
	if err := plugin.Serve(os.Stdin, os.Stdout, func(_ uint32, b []byte) ([]byte, error) {
		return b, nil
	}); err != nil {
		os.Exit(43)
	}
	os.Exit(0)
}

func TestOptionalStartup(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := t.TempDir() + "/dependency"
	cfg := plugin.Config{
		ID: "optional", Path: exe, Args: []string{"-test.run=^TestOptionalChild$"},
		Env: []string{"TROGON_TEST_DEPENDENCY=" + path, "GORACE=atexit_sleep_ms=0"},
	}
	required, err := plugin.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := required.Init(nil); err == nil {
		t.Fatal("required service failed silently")
	}
	cfg.Optional = true
	p, err := plugin.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	good := sibling(t, "healthy", "echo", 0)
	app := core.NewApp(good, p)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	check := func(proc *plugin.Process) {
		t.Helper()
		if got, err := proc.Call(t.Context(), 2, []byte("ok")); err != nil || string(got) != "ok" {
			t.Fatal(proc.ID(), got, err)
		}
	}
	for range 2 {
		if _, err := p.Call(t.Context(), 2, nil); !errors.Is(err, plugin.ErrClosed) || err == plugin.ErrClosed {
			t.Fatal("missing startup cause", err)
		}
		check(good)
		if err := app.Frame(1); err != nil {
			t.Fatal(err)
		}
		if err := p.Restart(); err == nil {
			t.Fatal("failed restart returned success")
		}
	}
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := p.Restart(); err != nil {
		t.Fatal(err)
	}
	check(p)
	check(good)
	if err := app.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(p.Restart(), plugin.ErrClosed) {
		t.Fatal("restarted after shutdown")
	}
}
