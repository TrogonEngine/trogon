package diagnostics

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

func TestNativeCapture(t *testing.T) {
	if runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("CPU sampling needs a native process")
	}
	cfg := quietConfig(t)
	cfg.MeasureSystems = true
	cfg.ExactAllocs = true
	d := NewPlugin(cfg)
	app := core.NewApp(d)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	root := t.TempDir()
	if _, err := d.Record(root, 0); err == nil {
		t.Fatal("zero duration accepted")
	}
	capture, err := d.Record(root, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Record(root, time.Second); err == nil {
		t.Fatal("overlapped native captures")
	}
	if d.LatestCapture() != capture {
		t.Fatal("lost first recording")
	}
	if _, ok := capture.Totals(); ok {
		t.Fatal("partial recording published")
	}
	for range 3 {
		if err := app.Frame(time.Second / 60); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if done, err := capture.Result(); !done || err != nil {
		t.Fatal("profile did not flush", done, err)
	}
	totals, ok := capture.Totals()
	if !ok || !totals.Shortened || totals.Requested != time.Minute {
		t.Fatal(totals)
	}
	for _, file := range []string{"cpu.pprof", "before.pprof", "after.pprof"} {
		f, err := os.Open(filepath.Join(capture.Dir, file))
		if err != nil {
			t.Fatal(err)
		}
		z, err := gzip.NewReader(f)
		if err != nil {
			t.Fatal(err)
		}
		n, err := io.Copy(io.Discard, z)
		if err != nil || n == 0 {
			t.Fatal(file, n, err)
		}
		z.Close()
		f.Close()
	}
	var saved ProfileTotals
	if raw, err := os.ReadFile(filepath.Join(capture.Dir, "process.json")); err != nil || json.Unmarshal(raw, &saved) != nil || saved != totals {
		t.Fatal(saved, err)
	}
	var window recordedSystems
	if raw, err := os.ReadFile(filepath.Join(capture.Dir, "systems.json")); err != nil || json.Unmarshal(raw, &window) != nil || window.Capacity < 1 || window.Omitted != 0 {
		t.Fatal(window, err)
	}
}
