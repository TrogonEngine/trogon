package entity

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
)

// Library contains shared, immutable clips for one scene. Resolve every
// link before starting the scene so a missing file cannot interrupt Play.
type Library map[string]*Animation

// Names returns the clip names in a stable order for dependency tracking.
func (lib Library) Names() []string { return slices.Sorted(maps.Keys(lib)) }

func (p *Player) Names() []string {
	if p == nil {
		return nil
	}
	return p.clips.Names()
}

func Prepare(st world.Store, read func(string) (Clip, error)) (Library, error) {
	if _, ok := st.Types().ByID(gameplay.AnimationComponentID); !ok {
		return nil, nil
	}
	var lib Library
	var failure error
	st.Each([]core.ComponentID{gameplay.AnimationComponentID}, func(h world.Entity) bool {
		link := st.Get(h, gameplay.AnimationComponentID).(*gameplay.Animation)
		name := link.Clip.String()
		a := lib[name]
		if a == nil {
			c, err := read(name)
			if err == nil {
				a, err = c.Bind(st.Types())
			}
			if err != nil {
				failure = fmt.Errorf("animation %q on %s: %w", name, st.ID(h), err)
				return false
			}
			if lib == nil {
				lib = make(Library)
			}
			lib[name] = a
		}
		target, err := a.ForTarget(link.Target.String())
		if err == nil {
			err = target.CheckTarget(st, h)
		}
		if err != nil {
			failure = fmt.Errorf("animation %q on %s: %w", name, st.ID(h), err)
			return false
		}
		return true
	})
	if failure != nil {
		return nil, failure
	}
	return lib, nil
}

// CheckTarget verifies the channels before attaching an automatic player.
// File links and hierarchy changes require rebuilding the scene bindings.
func (a *Animation) CheckTarget(st world.Store, h world.Entity) error {
	for _, ch := range a.channels {
		ct, ok := st.Types().ByID(ch.component)
		if !ok {
			return errors.New("component registry changed")
		}
		switch ch.component {
		case gameplay.AnimationComponentID, gameplay.ScriptComponentID, world.ParentComponentID:
			return fmt.Errorf("automatic playback cannot change %s", ct.Name())
		}
		if !st.Has(h, ch.component) {
			return fmt.Errorf("missing %s", ct.Name())
		}
	}
	return nil
}

// Player owns only scratch storage. Playback clocks live in the world so
// snapshots, replay and multiple instances keep independent time.
type Player struct {
	clips   Library
	pending world.CommandBuffer
	events  []Event
}

// Fork shares the immutable tracks with a new world and drops scratch data.
func (p *Player) Fork() *Player {
	if p == nil {
		return nil
	}
	return p.clips.NewPlayer()
}

func (lib Library) NewPlayer() *Player {
	if len(lib) == 0 {
		return nil
	}
	return &Player{clips: lib}
}

// Step samples at the world's fixed tick rate before transform propagation.
// All writes are buffered until iteration ends. Nil players are idle.
func (p *Player) Step(st world.Store, rate int) error {
	if p == nil {
		return nil
	}
	events := p.events[:0]
	p.events = nil
	if rate <= 0 || uint64(rate) > 1<<32 {
		return errors.New("invalid animation tick rate")
	}
	var failure error
	p.pending.Reset()
	st.Each([]core.ComponentID{gameplay.AnimationComponentID}, func(h world.Entity) bool {
		link := st.Get(h, gameplay.AnimationComponentID).(*gameplay.Animation)
		a := p.clips[link.Clip.String()]
		if a == nil {
			failure = fmt.Errorf("animation %q was not loaded", link.Clip.String())
			return false
		}
		a, failure = a.ForTarget(link.Target.String())
		if failure != nil {
			return false
		}
		mode := Playback{Loop: link.Loop, PingPong: link.PingPong}
		before, now, next, active := a.tick(link.Elapsed, uint64(rate), mode)
		if !active {
			return true
		}
		frame := a.frame(now, mode)
		events, failure = a.crossed(events, st.ID(h), before, now, mode)
		if failure != nil {
			return false
		}
		ref := world.RefID(st.ID(h))
		for _, ch := range a.channels {
			if !st.Has(h, ch.component) {
				failure = fmt.Errorf("animation %q lost component %d", link.Clip.String(), ch.component)
				return false
			}
			p.pending.Set(ref, ch.component, ch.field, ch.at(float64(frame)))
		}
		p.pending.Set(ref, gameplay.AnimationComponentID, 3, core.UintValue(next))
		return true
	})
	if failure != nil {
		return failure
	}
	if p.pending.Len() > 0 {
		if result := p.pending.Flush(st, 0); result.Missing != 0 {
			return fmt.Errorf("animation could not write %d fields", result.Missing)
		}
	}
	p.events = events
	return nil
}
