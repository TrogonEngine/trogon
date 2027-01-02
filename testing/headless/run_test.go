package headless

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestCaptureRejectsOversizedTargets(t *testing.T) {
	limit := int(gfx.BaselineLimits().MaxTextureDimension2D)
	for _, size := range [][2]int{{0, 1}, {1, -1}, {1, limit + 1}, {limit + 1, 1}, {int(^uint(0) >> 1), 4}} {
		if _, err := RenderScene(Options{Backend: gfx.BackendNull, Width: size[0], Height: size[1]}); err == nil {
			t.Errorf("accepted size %v", size)
		}
	}
}

// The null backend runs the whole renderer with no GPU and must not leak
// either.
func TestHeadlessNull(t *testing.T) {
	res, err := RenderScene(Options{Backend: gfx.BackendNull, Width: 64, Height: 36})
	if err != nil {
		t.Fatal(err)
	}
	if res.Shutdown != nil {
		t.Fatal(res.Shutdown)
	}
	// 26 instances in 3 batches, drawn by the depth prepass and the opaque
	// pass; the rest are the fullscreen and environment passes.
	if res.Stats.Frames != 1 || res.Stats.Instances < 2*26 || res.Stats.SkippedDraws != 0 {
		t.Fatalf("stats %+v", res.Stats)
	}
}

// This also runs in a nullbackend build without any GPU libraries.
func TestRunWorld(t *testing.T) {
	out := filepath.Join(t.TempDir(), "world.png")
	if err := Run([]string{"-backend", "null", "-scene", "world", "-width", "64", "-height", "36", "-out", out}); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cfg, err := png.DecodeConfig(f)
	if err != nil || cfg.Width != 64 || cfg.Height != 36 {
		t.Fatalf("PNG %+v, %v", cfg, err)
	}
}
