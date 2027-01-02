package diagnostics_test

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
	"github.com/trogonengine/trogon/foundation/diagnostics"
)

// A host can keep its own frame history after the diagnostics ring wraps.
func TestSourceSnapshotsAreIndependent(t *testing.T) {
	app := core.NewApp(diagnostics.NewPlugin(diagnostics.Config{
		Dir: t.TempDir(), RingFrames: 2, HangLimit: -1, HitchThreshold: -1,
	}))
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	}()
	src, ok := app.Resource[perf.Source]()
	if !ok {
		t.Fatal("missing perf.Source")
	}
	driver := core.ManualDriver{}
	step := func() {
		t.Helper()
		if err := driver.Step(app); err != nil {
			t.Fatal(err)
		}
	}
	step()
	step()
	// A frame closes when its successor starts.
	step()
	first := src.Frames([]perf.FrameStats{{Frame: 99}})
	if len(first) != 3 || first[0].Frame != 99 || first[1].Frame != 1 || first[2].Frame != 2 {
		t.Fatalf("expected a prefix followed by frames 1 and 2, got %v", first)
	}
	first[2].Frame = 42
	step()
	next := src.Frames(nil)
	if len(next) != 2 || next[0].Frame != 2 || next[1].Frame != 3 {
		t.Fatalf("expected frames 2 and 3 after wrap, got %v", next)
	}
	if first[1].Frame != 1 || first[2].Frame != 42 || src.Stats().Frames != 3 {
		t.Fatal("ring wrap corrupted the caller's copy or cumulative count")
	}
}
