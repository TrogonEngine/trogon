package studio

import (
	"fmt"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Samples are captured at tick boundaries, including when a frame spans
// several ticks. Only Keep publishes a route, after the copy has stopped.
type recording struct {
	samples []map2d.Input
	holds   map2d.Route
	full    bool
}

func (r *recording) sample(s *core.InputSnapshot) {
	var in map2d.Input
	down := func(k platform.Key) bool { return s.Down(core.DeviceKeyboard, k) || s.Pressed(core.DeviceKeyboard, k) }
	left, right := down(platform.KeyLeft), down(platform.KeyRight)
	if left != right {
		if left {
			in = map2d.Left
		} else {
			in = map2d.Right
		}
	}
	// A drop takes precedence over a simultaneous jump.
	if down(platform.KeyDown) {
		in |= map2d.Drop
	} else if down(platform.KeySpace) {
		in |= map2d.Jump
	}
	r.samples = append(r.samples, in)
}

func (r *recording) capture(in map2d.Input) bool {
	if r.full {
		return false
	}
	n := len(r.holds)
	if n > 0 && r.holds[n-1].Input == in {
		r.holds[n-1].Ticks++
		return true
	}
	if n >= map2d.MaxHolds {
		r.full = true
		return false
	}
	r.holds = append(r.holds, map2d.Hold{Ticks: 1, Input: in})
	return true
}

func (e *studio) recordRoute() {
	if !e.mapVisible() || e.play != nil || e.layout != nil || e.conflict != nil || e.current().role != map2d.Player {
		return
	}
	if e.options().SaveBeforePlay && !e.savePending("Recording paused") {
		return
	}
	if _, err := map2d.ReadRoute(e.scene.Document); err != nil {
		e.fail(err)
		return
	}
	e.drag, e.walk = nil, nil
	rec := &recording{}
	run := map2d.NewRun(nil)
	p, err := e.scene.StartPreview(func(st world.Store, tick uint64) error {
		return run.StepInput(st, tick, rec.holds[len(rec.holds)-1].Input)
	})
	if err != nil {
		e.fail(err)
		return
	}
	e.recording, e.route, e.play = rec, run, p
	e.status = "Recording    /    Left and right to move, Space to jump, Down to drop"
}

func (e *studio) stopRecording(keep bool) {
	rec := e.recording
	e.recording = nil
	id := e.current().id
	err := e.toggle()
	e.status = "Recording discarded"
	if err == nil && keep && len(rec.holds) > 0 {
		err = map2d.SetRoute(e.scene.Document, rec.holds)
		e.holdIndex = 0
		e.status = fmt.Sprintf("Recorded %d ticks    /    %d holds    /    %s", rec.holds.Len(), len(rec.holds), e.route.Result().Profile)
	}
	if err != nil {
		e.fail(err)
	}
	e.refresh(id)
	e.remember()
	e.redraw()
}
