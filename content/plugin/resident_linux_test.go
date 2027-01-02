package plugin_test

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/trogonengine/trogon/content/plugin"
	"github.com/trogonengine/trogon/foundation/core"
)

var heap []byte

func TestResidentChild(t *testing.T) {
	if os.Getenv("TROGON_TEST_RSS") == "" {
		return
	}
	grow := func() {
		heap = make([]byte, 64<<20)
		for i := 0; i < len(heap); i += 4096 {
			heap[i] = 1
		}
	}
	err := plugin.Serve(os.Stdin, os.Stdout, func(op uint32, _ []byte) ([]byte, error) {
		switch op {
		case 3:
			grow()
		case 4:
			grow()
			time.Sleep(time.Minute)
		case 5:
			go func() { time.Sleep(100 * time.Millisecond); grow() }()
		}
		return []byte("ok"), nil
	})
	if err != nil {
		os.Exit(32)
	}
	os.Exit(0)
}

func TestPluginResidentBudget(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	spawn := func(id string, limit uint64) *plugin.Process {
		t.Helper()
		p, err := plugin.New(plugin.Config{ID: id, Path: exe, Args: []string{"-test.run=^TestResidentChild$"}, Env: []string{"TROGON_TEST_RSS=1", "GORACE=atexit_sleep_ms=0"}, MaxResidentBytes: limit})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	tiny := spawn("startup", 1)
	if err := tiny.Init(nil); !errors.Is(err, plugin.ErrMemoryLimit) {
		t.Fatal("startup", err)
	}
	const budget = 48 << 20
	small, large := spawn("small", budget), spawn("large", 192<<20)
	if _, ok := small.Memory(); ok {
		t.Fatal("unexpected sample before start")
	}
	app := core.NewApp(small, large)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	check := func(p *plugin.Process, op uint32) {
		t.Helper()
		if got, err := p.Call(t.Context(), op, nil); err != nil || string(got) != "ok" {
			t.Fatal(p.ID(), op, err)
		}
	}
	check(large, 3)
	if m, ok := large.Memory(); !ok || m.ResidentBytes < 60<<20 || m.PeakResidentBytes < m.ResidentBytes {
		t.Fatal(m)
	}
	for _, op := range []uint32{3, 4, 5} {
		if m, ok := small.Memory(); !ok || m.PeakResidentBytes > budget {
			t.Fatal("stale sample", m)
		}
		if op == 5 {
			check(small, op)
			deadline := time.Now().Add(3 * time.Second)
			for {
				m, _ := small.Memory()
				if m.PeakResidentBytes > budget {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("idle worker was not monitored", m)
				}
				time.Sleep(time.Millisecond)
			}
			op = 2
		}
		if _, err := small.Call(t.Context(), op, nil); !errors.Is(err, plugin.ErrMemoryLimit) {
			t.Fatal("expected limit", op, err)
		}
		assertClosed(t, small)
		usage, ok := small.Memory()
		if !ok || usage.PeakResidentBytes <= budget {
			t.Fatal("lost final sample", usage)
		}
		t.Logf("small plugin stopped at %d resident bytes with %d byte budget", usage.PeakResidentBytes, budget)
		check(large, 2)
		if err := small.Restart(); err != nil {
			t.Fatal(err)
		}
		check(small, 2)
	}
	if err := app.Shutdown(); err != nil {
		t.Fatal(err)
	}
}

func TestOptionalResidentStartup(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p, err := plugin.New(plugin.Config{
		ID: "tiny", Path: exe, Args: []string{"-test.run=^TestResidentChild$"},
		Env:      []string{"TROGON_TEST_RSS=1", "GORACE=atexit_sleep_ms=0"},
		Optional: true, MaxResidentBytes: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	good := sibling(t, "healthy", "echo", 0)
	app := core.NewApp(p, good)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	for range 2 {
		if _, err := p.Call(t.Context(), 2, nil); !errors.Is(err, plugin.ErrMemoryLimit) || !errors.Is(err, plugin.ErrClosed) {
			t.Fatal("startup limit lost", err)
		}
		if m, ok := p.Memory(); !ok || m.PeakResidentBytes <= 1 {
			t.Fatal("missing peak", m)
		}
		if got, err := good.Call(t.Context(), 2, []byte("ok")); err != nil || string(got) != "ok" {
			t.Fatal(got, err)
		}
		if err := p.Restart(); !errors.Is(err, plugin.ErrMemoryLimit) {
			t.Fatal("restart escaped budget", err)
		}
	}
}
