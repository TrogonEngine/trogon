package core_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

// releasePlugin says on stdout when its Shutdown releases what it holds.
type releasePlugin struct {
	core.BasePlugin
	id                 string
	provides, requires []core.Capability
	onInit             func(*core.App) error
}

func (p *releasePlugin) ID() string                  { return p.id }
func (p *releasePlugin) Provides() []core.Capability { return p.provides }
func (p *releasePlugin) Requires() []core.Capability { return p.requires }

func (p *releasePlugin) Init(app *core.App) error {
	if p.onInit != nil {
		return p.onInit(app)
	}
	return nil
}

func (p *releasePlugin) Shutdown(*core.App) error {
	fmt.Println("released", p.id)
	return nil
}

// stuckShutdownMain is the composition root the helper process runs: a
// driver plugin whose task is blocked in a system call when the App shuts
// down. Like every composition root, it reports a shutdown error and exits
// with a non-zero status.
func stuckShutdownMain() {
	inCall := make(chan struct{})
	device := &releasePlugin{id: "device", provides: caps("gfx.device")}
	driver := &releasePlugin{id: "driver", requires: caps("gfx.device"), onInit: func(app *core.App) error {
		g, err := app.NewTaskGroup("driver-io", nil)
		if err != nil {
			return err
		}
		return g.Go("blocking-read", func(context.Context) error {
			close(inCall)
			blockInSyscall()
			return nil
		})
	}}
	journal := &releasePlugin{id: "journal"}

	app := core.NewApp(device, driver, journal)
	app.SetShutdownTimeout(200 * time.Millisecond)
	if err := app.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "god3:", err)
		os.Exit(2)
	}
	if err := (core.ManualDriver{Frames: 3}).Drive(context.Background(), app); err != nil {
		fmt.Fprintln(os.Stderr, "god3:", err)
		os.Exit(2)
	}
	<-inCall
	time.Sleep(50 * time.Millisecond) // let the read reach the kernel
	if err := app.Shutdown(); err != nil {
		fmt.Fprintln(os.Stderr, "god3:", err)
		os.Exit(1)
	}
	os.Exit(0)
}

// TestStuckTaskShutdownExitsProcess is the §15.3 edge case "TaskGroup
// timeout while a goroutine is stuck in a system or FFI call", end to end:
// it runs this test binary as a program whose driver task never comes back
// from a read(2). Shutdown must give up after its timeout, release nothing
// the stuck task may use (the driver and the device it depends on), still
// shut down the unrelated journal, and the process must exit non-zero with
// a report naming the stuck group.
func TestStuckTaskShutdownExitsProcess(t *testing.T) {
	if os.Getenv("GOD3_STUCK_HELPER") != "" {
		stuckShutdownMain()
	}
	if testing.Short() {
		t.Skip("starts a process")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestStuckTaskShutdownExitsProcess$")
	cmd.Env = append(os.Environ(), "GOD3_STUCK_HELPER=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	start := time.Now()
	err := cmd.Run()
	took := time.Since(start)
	t.Logf("helper exited after %v: %v\nstdout:\n%s\nstderr:\n%s", took, err, stdout.String(), stderr.String())

	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("helper ended with %v, want exit status 1", err)
	}
	if ctx.Err() != nil {
		t.Fatal("the helper did not exit; it was killed at the test's deadline")
	}
	if got := stdout.String(); got != "released journal\n" {
		t.Errorf("released %q, want only the journal (driver and device skipped)", got)
	}
	report := stderr.String()
	for _, want := range []string{
		"group driver-io: blocking-read",
		`shutdown plugin "driver" skipped, nothing it holds was released: its task group driver-io is stuck`,
		`shutdown plugin "device" skipped, nothing it holds was released: plugin "driver" depends on it`,
	} {
		if !strings.Contains(report, want) {
			t.Errorf("report does not say %q", want)
		}
	}
}
