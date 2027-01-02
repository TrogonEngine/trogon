package project

import (
	"errors"
	"fmt"
	"runtime/debug"
	"time"

	"github.com/trogonengine/trogon/actors/animation/entity"
	"github.com/trogonengine/trogon/content/mods/scripting"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
)

// Step is one tick of a preview's behaviour. It may change the running
// copy freely; tick counts from 1.
type Step func(st world.Store, tick uint64) error

// Preview is a running copy of a scene: the world [Scene.Play] forks and
// the behaviour that steps it. It never writes the document, its journal
// or an editor session, so Stop or a failure leaves the scene as authored.
type Preview struct {
	World   *core.World // nil once stopped
	Tick    uint64      // ticks completed
	Failure error       // why the preview ended on its own, if it did
	// Graphs is optional for hosts driving the simulation manually.
	// Leave nil when gameplay.Plugin already runs the world's fixed ticks.
	Graphs     *gameplay.Runner
	Animations *entity.Player
	// Scripts holds manually driven instances. A handler fault pauses one
	// entity and leaves the rest of the preview running.
	Scripts     *scripting.Bindings
	ScriptFault error
	step        Step
}

// StartPreview forks the scene with Play. step may be nil for a copy that
// only propagates transforms.
func (s *Scene) StartPreview(step Step) (*Preview, error) {
	w, err := s.Play()
	if err != nil {
		return nil, err
	}
	p := &Preview{World: w, step: step}
	p.Animations, _ = w.Resource[*entity.Player]()
	if !w.HasResource[*scripting.Bindings]() {
		scripts, err := readSceneScripts(s.Root, p.Store())
		if err == nil && len(scripts) > 0 {
			p.Scripts, err = scripting.NewManualBindings(w)
			if err == nil {
				err = bindScripts(p.Scripts, scripts)
			}
		}
		if err != nil {
			return nil, errors.Join(err, p.Stop())
		}
		if p.Scripts != nil {
			p.Store().Propagate()
		}
	}
	return p, nil
}

// Store returns the running copy's entities.
func (p *Preview) Store() world.Store {
	st, _ := world.StoreOf(p.World)
	return st
}

// Step advances the copy by one tick. A step that returns an error or
// panics ends the preview: the copy is destroyed, Failure holds the cause
// with any panic's stack, and Step returns it. Like Stop, Step must run
// between frames, never from a system.
func (p *Preview) Step() (err error) {
	if p.Failure != nil {
		return p.Failure
	}
	if p.World == nil || !p.World.Alive() {
		return errors.New("preview stopped")
	}
	tick := p.Tick + 1
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("preview tick %d: panic: %v\n%s", tick, v, debug.Stack())
		}
		if err != nil {
			p.Failure = err
			err = errors.Join(err, p.Stop())
		}
	}()
	st := p.Store()
	if err := p.Animations.Step(st, p.World.App().Clock().TickRate()); err != nil {
		return fmt.Errorf("preview tick %d: %w", tick, err)
	}
	if p.step != nil {
		if err := p.step(st, tick); err != nil {
			return fmt.Errorf("preview tick %d: %w", tick, err)
		}
	}
	if p.Graphs != nil {
		if err := p.Graphs.Step(st, tick); err != nil {
			return fmt.Errorf("preview tick %d: %w", tick, err)
		}
	}
	if p.Scripts != nil {
		dt := time.Second / time.Duration(p.World.App().Clock().TickRate())
		p.ScriptFault = p.Scripts.Step(dt)
	}
	st.Propagate()
	p.Tick = tick
	return nil
}

// Stop destroys the running copy. Calling it again does nothing.
func (p *Preview) Stop() error {
	w := p.World
	p.World = nil
	if w == nil || !w.Alive() {
		return nil
	}
	var err error
	if p.Scripts != nil {
		err = p.Scripts.Close()
		p.Scripts = nil
	}
	return errors.Join(err, w.App().DestroyWorld(w))
}
