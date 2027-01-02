//go:build trogonruntime

package diagnostics

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

var systemBytes []byte

func TestSystemProfileAllocations(t *testing.T) {
	cfg := quietConfig(t)
	cfg.MeasureSystems = true
	cfg.RingFrames = 2
	d := NewPlugin(cfg)
	a := start(t, d, &systemsPlugin{systems: map[core.Stage][]core.System{
		core.Update: {{Name: "game.allocate", Run: func(*core.SystemCtx) { systemBytes = make([]byte, 103) }}},
	}})
	d.BeginScene("test")
	for range 6 {
		if err := (core.ManualDriver{}).Step(a); err != nil {
			t.Fatal(err)
		}
	}
	report := d.SystemProfile()
	if len(report.Systems) != 1 {
		t.Fatal(report.Systems)
	}
	r := report.Systems[0]
	if r.Calls != 2 || r.Allocs != 2 || r.AllocBytes != 206 {
		t.Fatal(r)
	}
}
