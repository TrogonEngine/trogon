package studio

import (
	"errors"
	"maps"
	"slices"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
)

// markRuntime runs between frames. The preview and the physics app have
// separate clocks and worlds. Neither the edit world nor the live socket
// belongs to the checkpoint.
func (e *studio) markRuntime(l *runtimeLink) (func() error, error) {
	p := l.preview
	if e.runtimeMCP != l || p != e.play || l.current != nil || e.walk != nil || e.drag != nil {
		return nil, errors.New("finish the current action before marking Play")
	}
	cp, err := p.World.CheckpointResources()
	if err != nil {
		return nil, err
	}
	restore := func() error { return p.World.RestoreResources(cp) }
	if p.Scripts != nil {
		restore = p.Scripts.Checkpoint(restore)
	}
	var route *map2d.Run
	if e.route != nil {
		route, err = e.route.Clone()
		if err != nil {
			return nil, err
		}
	}
	if p.Tick == 0 && !e.playFlat && e.sim == nil && e.simulation() != nil {
		if err := e.prepareSimulation(); err != nil {
			return nil, err
		}
	}
	if e.sim != nil {
		restore, err = e.sim.checkpoint(restore)
		if err != nil {
			return nil, err
		}
	}
	tape, editedRun := slices.Clip(e.tape), e.editedRun
	graphs := graphView(p.Graphs)
	tick, fault, sim, run, flat := p.Tick, p.ScriptFault, e.sim, e.route, e.flat
	camera, edited := e.view.camera3D(), maps.Clone(e.byHand)
	status, failed := e.status, e.failed
	report, history, fell := l.report.liveSnapshot(), l.history.branch(), l.fell
	return func() error {
		if e.runtimeMCP != l || e.play != p || !e.canShareRuntime() || e.sim != sim || e.route != run || e.flat != flat || e.drag != nil {
			return errors.New("the Play session or active view changed")
		}
		var next *map2d.Run
		if route != nil {
			var err error
			next, err = route.Clone()
			if err != nil {
				return err
			}
		}
		if err := restore(); err != nil {
			return err
		}
		if next != nil {
			// Preview.Step closes over the original run.
			*run = *next
		}
		e.tape, e.editedRun = tape, editedRun
		p.Graphs = graphView(graphs)
		p.Tick, p.ScriptFault = tick, fault
		e.view.setCamera3D(camera)
		e.byHand = maps.Clone(edited)
		e.status, e.failed = status, failed
		*l.report = report.liveSnapshot()
		l.restoreHistory(history)
		l.stopProfiling()
		e.beginDiagnosis()
		l.fell, l.restored = fell, true
		e.refresh(e.current().id)
		e.redraw()
		return nil
	}, nil
}

// Graph state lives in the world. Preserve only the last step's debug
// view, leaving the new runner to bind its own visitors and program cache.
func graphView(g *gameplay.Runner) *gameplay.Runner {
	if g == nil {
		return nil
	}
	return &gameplay.Runner{
		Watch: g.Watch, Visited: g.Visited, Passed: g.Passed,
		Count: g.Count, Sent: g.Sent, Traces: maps.Clone(g.Traces),
	}
}

func (s *sim3D) checkpoint(restorePreview func() error) (func() error, error) {
	cp, err := s.w.CheckpointResources()
	if err != nil {
		return nil, err
	}
	tick, events := s.app.Clock().Tick(), s.w.Events().Checkpoint()
	saved := *s
	saved.tiles = maps.Clone(s.tiles)
	// Both stores recreate handles. Force a full push on the next tick
	// so every moving body is looked up again by its stable ID.
	saved.moving, saved.seen = nil, playMark{}
	saved.inputs = simInputs{}
	saved.keys, saved.leap = 0, false
	return func() error {
		if err := restorePreview(); err != nil {
			return err
		}
		if err := s.w.RestoreResources(cp); err != nil {
			return err
		}
		*s = saved
		s.tiles = maps.Clone(saved.tiles)
		s.app.Clock().Restore(tick)
		events()
		return nil
	}, nil
}
