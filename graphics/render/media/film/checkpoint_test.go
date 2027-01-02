package film

import (
	"bytes"
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
)

func TestCheckpointIsolation(t *testing.T) {
	frame, err := newFrameStrips(filepath.Join(t.TempDir(), "shot"), [32]byte{1})
	if err != nil {
		t.Fatal(err)
	}
	s := stripSample{frame, scanBand{rows: 8, top: 1}, 2}
	data := []byte{1, 2, 3, 4, 5}
	if err := s.SaveStrip(1, 0, 8, 7, data); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(data))
	try := func(part stripSample, seed uint32, want bool) {
		t.Helper()
		ok, err := part.RestoreStrip(1, 0, 8, seed, got)
		if err != nil || ok != want || ok && !bytes.Equal(got, data) {
			t.Fatal(ok, err, got)
		}
	}
	try(s, 7, true)
	try(s, 8, false)
	alt := s
	alt.band.top = 2
	try(alt, 7, false)
	alt = s
	alt.sample++
	try(alt, 7, false)
	if err := os.Truncate(frame.used[0], 12); err != nil {
		t.Fatal(err)
	}
	try(s, 7, false)
	if err := frame.cleanup(); err != nil {
		t.Fatal(err)
	}
}

// Interrupt on an exact checkpoint boundary without racing a timer.
type stopAtStrip struct {
	context.Context
	cancel context.CancelFunc
	dir    string
	limit  int
	files  []string
}

func (c *stopAtStrip) Err() error {
	if c.Context.Err() == nil {
		c.files, _ = filepath.Glob(filepath.Join(c.dir, "*.parts", "*.strip"))
		if len(c.files) >= c.limit {
			c.cancel()
		}
	}
	return c.Context.Err()
}

func checkInterruptedFrame(t *testing.T, s Sequence, r *render.Renderer, p *gfx.FramePacket) {
	t.Helper()
	dir := t.TempDir()
	job := Job{SceneKey: "recover spectral", Subframes: 2, Samples: 192, Bounces: 2, DenoisePasses: 2, Adaptive: .05, Spectral: true, Sobol: true, Mattes: true, CheckpointRows: 8, CompressEXR: true}
	stop := func(n int) []string {
		t.Helper()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		watcher := &stopAtStrip{Context: ctx, cancel: cancel, dir: dir, limit: n}
		if err := s.Run(watcher, r, p, dir, job); !errors.Is(err, context.Canceled) || len(watcher.files) != n {
			t.Fatalf("stopped after %d/%d strips: %v", len(watcher.files), n, err)
		}
		return watcher.files
	}
	first := stop(12)
	info, err := os.Stat(first[0])
	if err != nil {
		t.Fatal(err)
	}
	path := first[1]
	part, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	part[len(part)-1] ^= 1
	if err := os.WriteFile(path, part, 0600); err != nil {
		t.Fatal(err)
	}
	stop(15)
	again, err := os.Stat(first[0])
	if err != nil || !os.SameFile(again, info) {
		t.Fatal("retraced valid strip", err)
	}
	restored, err := os.ReadFile(path)
	// Unused GPU slots (for example the barycentrics of a sky miss)
	// can have different bytes. Validate the repaired payload, then
	// compare every exported channel with the uninterrupted capture.
	if err != nil || len(restored) != len(part) || bytes.Equal(restored, part) || [32]byte(restored[:32]) != stripDigest(path, restored[32:]) {
		t.Fatal("damaged strip not repaired", err)
	}
	finish := func(dir string) []byte {
		t.Helper()
		if err := s.Run(t.Context(), r, p, dir, job); err != nil {
			t.Fatal(err)
		}
		if files, _ := filepath.Glob(filepath.Join(dir, "*.parts")); len(files) != 0 {
			t.Fatal("left checkpoints after publish")
		}
		b, err := os.ReadFile(filepath.Join(dir, "00000000.exr"))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	resumed := finish(dir)
	job.CheckpointRows = 0
	full := finish(t.TempDir())
	if !bytes.Equal(resumed, full) {
		t.Fatal("resumed spectral EXR changed")
	}
	var paths uint64
	for _, sample := range readChannels(t, resumed, 64, 48)["Samples"] {
		paths += uint64(math.Float32bits(sample))
	}
	if paths == 0 {
		t.Fatal("lost adaptive sample counts")
	}
	t.Logf("resumed at 12 and 15 strips, repaired one damaged strip, %d paths, %d identical bytes", paths, len(full))
	// Two shutter samples, two denoise passes, one nonuniform remainder.
	dir = t.TempDir()
	job.Adaptive = 0
	job.PathBudget = 64*48*2*2*144 + 16
	job.SeparatePasses = true
	job.Confidence = true
	job.CheckpointRows = 8
	stop(9)
	resumed = finish(dir)
	job.CheckpointRows = 0
	full = finish(t.TempDir())
	if !bytes.Equal(resumed, full) {
		t.Fatal("budget changed on resume")
	}
	paths = 0
	for _, sample := range readChannels(t, resumed, 64, 48)["Samples"] {
		paths += uint64(math.Float32bits(sample))
	}
	channels := readChannels(t, resumed, 64, 48)
	for i, n := range channels["EffectiveSamples"] {
		if !(n >= 4 && n <= float32(math.Float32bits(channels["Samples"][i]))/16+.001 && channels["Variance.R"][i] >= 0) {
			t.Fatal("invalid confidence channel", i, n)
		}
	}
	if len(channels["EffectiveSamples"]) != 64*48 {
		t.Fatal("missing confidence layer")
	}
	if paths != job.PathBudget {
		t.Fatalf("budget %d, recorded %d", job.PathBudget, paths)
	}
	t.Logf("resumed frame budget %d paths, %d identical bytes", paths, len(full))
}
