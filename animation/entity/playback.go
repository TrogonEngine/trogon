package entity

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/core/gameplay"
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
		name := st.Get(h, gameplay.AnimationComponentID).(*gameplay.Animation).Clip.String()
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
		if err := a.CheckTarget(st, h); err != nil {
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
		// A complete number of seconds equal to the frame count always
		// returns to the same frame. Bound the product even on restored clocks.
		period := uint64(rate) * uint64(a.frames)
		ticks := link.Elapsed
		if link.Loop {
			ticks %= period
		} else {
			ticks = min(ticks, period)
		}
		frame := ticks * uint64(a.fps) / uint64(rate)
		if link.Loop {
			frame %= uint64(a.frames)
		} else if last := uint64(a.frames - 1); frame >= last {
			// A high frame rate can jump past the last key. Apply it once,
			// then let gameplay take control of the animated fields.
			if ticks > 0 && (ticks-1)*uint64(a.fps)/uint64(rate) >= last {
				return true
			}
			frame = last
		}
		ref := world.RefID(st.ID(h))
		for _, ch := range a.channels {
			if !st.Has(h, ch.component) {
				failure = fmt.Errorf("animation %q lost component %d", link.Clip.String(), ch.component)
				return false
			}
			p.pending.Set(ref, ch.component, ch.field, ch.at(float64(frame)))
		}
		p.pending.Set(ref, gameplay.AnimationComponentID, 3, core.UintValue(ticks+1))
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
	return nil
}
