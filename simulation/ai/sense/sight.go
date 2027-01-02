package sense

import (
	"bytes"
	"errors"
	"math"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/exact"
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
	if len(targets) == 0 {
		for i := range watchers {
			s.forget(now, &watchers[i])
		}
		return nil
	}
	// Visit targets in runs for one watcher, starting at Next. When the
	// cursor wraps, finish the first watcher with the run before Next.
	for pair, left := s.Next, pairs; left > 0; {
		w := &watchers[pair/len(targets)]
		start := pair % len(targets)
		n := min(left, len(targets)-start)
		rays = s.watch(now, space, w, targets[start:start+n], pair, rays)
		if start == 0 { // the last run for this watcher
			s.forget(now, w)
		}
		pair, left = pair+n, left-n
		if pair == pairs {
			pair = 0
		}
	}
	return nil
}

func (s *Sight) watch(now uint64, space Caster, w *Watcher, targets []Target, pair, rays int) int {
	if rays == 0 && len(w.Seen) == 0 {
		return 0
	}
	forward := between(mgl32.Vec3{}, w.Forward)
	length := forward.len()
	for i := range targets {
		if rays == 0 {
			s.refresh(now, w, targets[i:], forward, length)
			break
		}
		t := &targets[i]
		if w.ID == t.ID {
			continue
		}
		far, in := s.inCone(w, t, forward, length)
		if !in {
			continue // forget closes it
		}
		rays--
		s.Next = pair + i + 1
		if !open(space, w.Eye, t.At, far, s.eyes.Walls, t.ID) {
			continue
		}
		at, known := w.find(t.ID)
		if !known {
			w.Seen = slices.Insert(w.Seen, at, Sighting{Target: t.ID})
		}
		s.record(now, &w.Seen[at], t)
	}
	return rays
}

// With no rays left, only visible targets can still be seen. Match these
// to their current positions in ID order and check the cone again.
func (s *Sight) refresh(now uint64, w *Watcher, targets []Target, forward vec, length float64) {
	for i := range w.Seen {
		m := &w.Seen[i]
		if !m.Visible {
			continue
		}
		if len(targets) == 0 {
			break
		}
		// Jump across gaps when the watcher sees only a few of the targets.
		if targets[0].ID != m.Target {
			at, found := slices.BinarySearchFunc(targets, m.Target, func(t Target, id uuid.UUID) int {
				return bytes.Compare(t.ID[:], id[:])
			})
			targets = targets[at:]
			if !found {
				continue
			}
		}
		t := &targets[0]
		targets = targets[1:]
		if _, in := s.inCone(w, t, forward, length); in && t.ID != w.ID {
			s.record(now, m, t)
		}
	}
}

func (s *Sight) record(now uint64, m *Sighting, t *Target) {
	if !m.Visible {
		m.Visible, m.Since = true, now
	}
	m.At, m.Last = t.At, now
	m.Noticed = m.Noticed || now-m.Since >= uint64(s.eyes.Notice)
}

func (s *Sight) inCone(w *Watcher, t *Target, forward vec, length float64) (far float64, in bool) {
	d := between(w.Eye, t.At)
	far = d.len()
	if far <= s.eyes.Near {
		return far, true
	}
	return far, far <= s.eyes.Range && d.dot(forward) >= s.cos*far*length
}

func (s *Sight) forget(now uint64, w *Watcher) {
	kept := 0
	for i := range w.Seen {
		m := &w.Seen[i]
		m.Visible = m.Last == now
		if !m.Visible && (!m.Noticed || now-m.Last > uint64(s.eyes.Forget)) {
			continue
		}
		if kept != i {
			w.Seen[kept] = *m
		}
		kept++
	}
	clear(w.Seen[kept:])
	w.Seen = w.Seen[:kept]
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
