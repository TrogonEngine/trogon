package map2d

import (
	"fmt"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/simulation/physics/flat"
)

// Motion is the state after a tick. The player's position is at its feet.
type Motion struct {
	ID                        uuid.UUID
	Position, Velocity        mgl32.Vec2
	Rotation, AngularVelocity float32
	Sleeping                  bool
}

// Sample retains a bounded diagnostic even in scenes with many contacts.
// Body is the first differing movable tile in entity order, if any.
// Contact is the first differing contact, or the first one if all agree.
type Sample struct {
	Input                                  Input
	Ended                                  bool // the run had already ended before this tick
	Player, Body                           Motion
	Floor                                  uuid.UUID
	OnFloor, OnWall, OnCeiling             bool
	FloorNormal, WallNormal, FloorVelocity mgl32.Vec2
	Contacts                               int
	Contact                                flat.ContactEvent
	Result                                 Result
}

// Checkpoint compares two runs at one tick, including input-only differences.
type Checkpoint struct {
	Tick                                        uint64
	Base, Edited                                Sample
	InputChanged, StateChanged, ContactsChanged bool
}

// Comparison runs only on request. It owns two private copies of one map.
// First, FirstState and FirstBody are one-based tick numbers, zero if equal.
type Comparison struct {
	First, FirstState, FirstBody uint64
	Frames                       []Checkpoint
	every, tick                  uint64
	worlds                       [2]world.Store
	runs                         [2]*Run
}

// NewComparison retains a checkpoint every interval ticks. Zero keeps only
// the first divergences and the final tick. One allows single-step scrubbing.
func NewComparison(source world.Store, base, edited Route, interval uint64) (*Comparison, error) {
	if err := base.validate(); err != nil {
		return nil, fmt.Errorf("base: %w", err)
	}
	if err := edited.validate(); err != nil {
		return nil, fmt.Errorf("edited: %w", err)
	}
	snapshot := world.AppendWorld(nil, source, core.SnapshotPersist)
	c := &Comparison{every: interval}
	for i, route := range [2]Route{base, edited} {
		st := store.NewStore(source.Types())
		if err := world.LoadWorld(st, snapshot, core.SnapshotPersist); err != nil {
			return nil, err
		}
		c.worlds[i] = st
		c.runs[i] = NewRun(slices.Clone(route))
	}
	return c, nil
}

// Done reports that both runs finished or the comparison failed.
func (c *Comparison) Done() bool { return c.runs[0] == nil }

// Step compares one full simulation tick. Release both stores on failure
// or completion so inspecting history doesn't retain the live physics spaces.
func (c *Comparison) Step() (err error) {
	if c.Done() {
		return nil
	}
	c.tick++
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("comparison tick %d: panic: %v", c.tick, v)
		}
		if err != nil || c.runs[0].Done() && c.runs[1].Done() {
			c.runs = [2]*Run{}
			c.worlds = [2]world.Store{}
		}
	}()
	f := Checkpoint{Tick: c.tick}
	for i, s := range [2]*Sample{&f.Base, &f.Edited} {
		r := c.runs[i]
		if r.Done() {
			s.Ended = true
			s.Result = r.Result()
			continue
		}
		s.Input = r.route.At(c.tick)
		if err := r.Step(c.worlds[i], c.tick); err != nil {
			return fmt.Errorf("comparison tick %d: %w", c.tick, err)
		}
		c.worlds[i].Propagate()
		p := r.player[0]
		s.Player = Motion{ID: p.ID, Position: p.Position, Velocity: p.Velocity}
		s.Floor, s.OnFloor, s.OnWall, s.OnCeiling = p.Floor, p.OnFloor, p.OnWall, p.OnCeiling
		s.FloorNormal, s.WallNormal, s.FloorVelocity = p.FloorNormal, p.WallNormal, p.FloorVelocity
		s.Result = r.Result()
		s.Contacts = len(r.space.Contacts())
		if s.Contacts > 0 {
			s.Contact = r.space.Contacts()[0]
		}
	}
	a, b := c.runs[0], c.runs[1]
	f.InputChanged = f.Base.Input != f.Edited.Input || f.Base.Ended != f.Edited.Ended
	if !f.Base.Ended && !f.Edited.Ended {
		// The maps are identical and Run never creates or removes tiles.
		for _, id := range a.m.Bodies {
			x, y := motion(a, id), motion(b, id)
			if x != y {
				f.Base.Body, f.Edited.Body = x, y
				break
			}
		}
		left, right := a.space.Contacts(), b.space.Contacts()
		for i := 0; i < max(len(left), len(right)); i++ {
			if i < len(left) && i < len(right) && left[i] == right[i] {
				continue
			}
			f.ContactsChanged = true
			f.Base.Contact, f.Edited.Contact = flat.ContactEvent{}, flat.ContactEvent{}
			if i < len(left) {
				f.Base.Contact = left[i]
			}
			if i < len(right) {
				f.Edited.Contact = right[i]
			}
			break
		}
		f.ContactsChanged = f.ContactsChanged || !slices.Equal(a.space.Events(), b.space.Events()) || !slices.Equal(a.space.Crushed(), b.space.Crushed())
	}
	// The cumulative hash includes previous differences even after convergence.
	x, y := f.Base, f.Edited
	x.Input = y.Input
	x.Result.Hash = y.Result.Hash
	f.StateChanged = x != y || f.ContactsChanged
	if c.First == 0 && (f.InputChanged || f.StateChanged) {
		c.First = c.tick
	}
	if c.FirstState == 0 && f.StateChanged {
		c.FirstState = c.tick
	}
	if c.FirstBody == 0 && f.Base.Body.ID != (uuid.UUID{}) {
		c.FirstBody = c.tick
	}
	if c.tick == c.First || c.tick == c.FirstState || c.tick == c.FirstBody || a.Done() && b.Done() || c.every != 0 && c.tick%c.every == 0 {
		c.Frames = append(c.Frames, f)
	}
	return nil
}

func motion(r *Run, id uuid.UUID) Motion {
	b, _ := r.space.Body(id)
	return Motion{ID: id, Position: b.Position, Velocity: b.Velocity, Rotation: b.Rotation, AngularVelocity: b.AngularVelocity, Sleeping: b.Sleeping}
}
