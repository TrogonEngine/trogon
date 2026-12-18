package crowd_test

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/core/contracts/gfx"
)

// Called after b.Loop has stopped the timer and before the renderer is closed.
func recordCrowd(b *testing.B, name string, g *game, from, to gfx.RenderStats, times []time.Duration) {
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	board, err := exec.Command("nvidia-smi", "--query-gpu=name,driver_version,memory.used,memory.total", "--format=csv,noheader,nounits").Output()
	if err != nil {
		b.Fatal(err)
	}
	if to.Frames-from.Frames != uint64(len(times)) || to.JointOverflows != 0 || to.SkippedViews != from.SkippedViews ||
		to.OutputWidth != 1920 || to.OutputHeight != 1080 || to.Device.HeapBudget == 0 {
		b.Fatalf("invalid viewport or frame counters: %dx%d frames %d overflow %d skipped %d budget %d",
			to.OutputWidth, to.OutputHeight, to.Frames-from.Frames, to.JointOverflows, to.SkippedViews-from.SkippedViews, to.Device.HeapBudget)
	}
	record, err := json.Marshal(map[string]any{
		"name": name, "end_tick": g.at.Tick, "end_state": fmt.Sprintf("%016x", g.w.StateHash()),
		"frame_ns": times, "go_heap_bytes": memory.HeapAlloc, "vulkan_heap_bytes": to.Device.HeapUsage,
		"device": strings.TrimSpace(string(board)), "draws": to.Draws - from.Draws,
		"instances": to.Instances - from.Instances, "palettes_last_frame": to.PoseSamples,
		"skipped_draws": to.SkippedDraws - from.SkippedDraws,
	})
	if err != nil {
		b.Fatal(err)
	}
	b.Logf("CROWD_SAMPLE %s", record)
}
