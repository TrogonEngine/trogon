package sense

import (
	"bytes"
	"errors"
	"math"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/exact"
)

// Eyes says how one kind of agent sees. Distances are in metres.
type Eyes struct {
	Range float64 // how far
	Angle float64 // the whole width of the cone, in radians, up to 2π
	// Near is the distance within which it notices a target on any side.
	Near float64
	// Notice is how many ticks a target must stay in sight to be noticed.
	Notice int
	// Forget is how many ticks after it lost a noticed target it still
	// remembers where that was.
	Forget int
	// Walls is the physics layers that block sight. Leave out the layers of
	// the agents and targets themselves.
	Walls uint32
}

// Watcher is an agent that sees. The game sets ID, Eye and Forward; Step
// writes Seen.
type Watcher struct {
	ID      uuid.UUID
	Eye     mgl32.Vec3
	Forward mgl32.Vec3 // any length but zero
	Seen    []Sighting // by ascending Target
}

// Target is something to see, at one point: the chest or the head, say.
type Target struct {
	ID uuid.UUID
	At mgl32.Vec3
}

// Sighting is what a watcher knows of one target. One that was lost before it
// was noticed is dropped at once.
type Sighting struct {
	Target  uuid.UUID
	Visible bool       // in sight now
	Noticed bool       // was in sight for long enough
	At      mgl32.Vec3 // where it was seen last
	Since   uint64     // the tick in which it came into sight
	Last    uint64     // the last tick in which it was in sight
}

// Sight steps the watchers of one kind.
type Sight struct {
	// Rays is the most rays Step casts, 0 for DefaultRays. A pair of watcher
	// and target needs one only while the target is in the watcher's cone.
	// Until a pair gets its next ray, what the last one found stands.
	Rays int
	// Next is the pair whose turn it is. It is the only state: save it with
	// the watchers.
	Next int

	eyes Eyes
	cos  float64
}

// NewSight checks eyes and returns a Sight for them.
func NewSight(eyes Eyes) (*Sight, error) {
	if !positive(eyes.Range) || !positive(eyes.Near) || !(eyes.Angle >= 0 && eyes.Angle <= 2*math.Pi) || eyes.Notice < 0 || eyes.Forget < 0 {
		return nil, errors.New("sense: eyes need an angle up to 2π and no negative distance or time")
	}
	s := &Sight{eyes: eyes, cos: exact.Cos(eyes.Angle / 2)}
	if eyes.Angle == 2*math.Pi {
		s.cos = -2 // rounding must not leave a blind spot
	}
	return s, nil
}

// Step updates what every watcher has seen by tick now. Call it once in each
// tick, with watchers and targets in ascending order of ID. A watcher does not
// see itself.
func (s *Sight) Step(now uint64, space Caster, watchers []Watcher, targets []Target) error {
	if err := ascending("watchers", len(watchers), func(i int) uuid.UUID { return watchers[i].ID }); err != nil {
		return err
	}
	if err := ascending("targets", len(targets), func(i int) uuid.UUID { return targets[i].ID }); err != nil {
		return err
	}
	rays := s.Rays
	if rays <= 0 {
		rays = DefaultRays
	}
	pairs := len(watchers) * len(targets)
	if s.Next < 0 || s.Next >= pairs {
		s.Next = 0
	}
	first := s.Next
	for k := range pairs {
		pair := first + k
		if pair >= pairs {
			pair -= pairs
		}
		w, t := &watchers[pair/len(targets)], &targets[pair%len(targets)]
		if w.ID == t.ID {
			continue
		}
		far, in := s.inCone(w, t)
		if !in {
			continue // forget closes it
		}
		i, known := w.find(t.ID)
		visible := known && w.Seen[i].Visible
		if rays > 0 {
			rays--
			s.Next = pair + 1
			visible = open(space, w.Eye, t.At, far, s.eyes.Walls)
		}
		if !visible {
			continue
		}
		if !known {
			w.Seen = slices.Insert(w.Seen, i, Sighting{Target: t.ID, Since: now})
		}
		m := &w.Seen[i]
		if !m.Visible {
			m.Visible, m.Since = true, now
		}
		m.At, m.Last = t.At, now
		m.Noticed = m.Noticed || now-m.Since >= uint64(s.eyes.Notice)
	}
	for i := range watchers {
		s.forget(now, &watchers[i])
	}
	return nil
}

func (s *Sight) inCone(w *Watcher, t *Target) (far float64, in bool) {
	d := between(w.Eye, t.At)
	far = d.len()
	if far <= s.eyes.Near {
		return far, true
	}
	f := between(mgl32.Vec3{}, w.Forward)
	return far, far <= s.eyes.Range && d.dot(f) >= s.cos*far*f.len()
}

func (s *Sight) forget(now uint64, w *Watcher) {
	w.Seen = slices.DeleteFunc(w.Seen, func(m Sighting) bool {
		return m.Last != now && (!m.Noticed || now-m.Last > uint64(s.eyes.Forget))
	})
	for i := range w.Seen {
		w.Seen[i].Visible = w.Seen[i].Last == now
	}
}

func (w *Watcher) find(target uuid.UUID) (int, bool) {
	return slices.BinarySearchFunc(w.Seen, target, func(m Sighting, id uuid.UUID) int { return bytes.Compare(m.Target[:], id[:]) })
}

// Noticed returns the noticed target that matters most: the nearest in sight,
// or else the one lost last.
func (w *Watcher) Noticed() (Sighting, bool) {
	var best Sighting
	var near float64
	for _, m := range w.Seen {
		if !m.Noticed {
			continue
		}
		far := between(w.Eye, m.At).len()
		if !best.Noticed || m.Last > best.Last || m.Last == best.Last && far < near {
			best, near = m, far
		}
	}
	return best, best.Noticed
}

// Hash feeds what the watcher has seen to h, and where it looks.
func (w *Watcher) Hash(h *core.StateHasher) {
	h.UUID(w.ID)
	h.Value(core.Vec3Value(w.Eye))
	h.Value(core.Vec3Value(w.Forward))
	h.Uint64(uint64(len(w.Seen)))
	for _, m := range w.Seen {
		h.UUID(m.Target)
		h.Bool(m.Visible)
		h.Bool(m.Noticed)
		h.Value(core.Vec3Value(m.At))
		h.Uint64(m.Since)
		h.Uint64(m.Last)
	}
}

// CopyFrom makes w equal to src, reusing its memory.
func (w *Watcher) CopyFrom(src *Watcher) {
	seen := append(w.Seen[:0], src.Seen...)
	*w = *src
	w.Seen = seen
}
