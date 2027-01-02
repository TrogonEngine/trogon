package sense

import (
	"errors"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// Sound is something to hear.
type Sound struct {
	Source uuid.UUID // who made it; its own listener does not hear it, and its collider does not weaken it
	At     mgl32.Vec3
	// Carry is the loudness: how many metres away it is just heard in the
	// open. About 5 for a step and 50 for a shot.
	Carry float64
	Tick  uint64 // when it was made
}

// SoundOf returns what listeners make of a sound that a game plays: a Play of
// a Spatial sound carries as far as its Far, scaled by a Gain below 1. It
// reports false for other commands and for sounds without a Far.
func SoundOf(c audio.Command) (Sound, bool) {
	s := c.Sound
	if c.Kind != audio.Play || !s.Spatial || !(s.Far > 0) || !(s.Gain > 0) {
		return Sound{}, false
	}
	return Sound{Source: s.Entity, At: s.Pose.Position, Carry: float64(s.Far) * float64(min(s.Gain, 1)), Tick: c.Tick}, true
}

// Listener is an agent that hears. The game sets ID and At; Step writes Heard.
type Listener struct {
	ID    uuid.UUID
	At    mgl32.Vec3
	Heard Noise // the last one; the strongest of those made in one tick
}

// Noise is a sound as one listener heard it.
type Noise struct {
	Sound
	// Strength falls evenly from 1 at the source to 0 where the sound is just
	// heard. 0 means that nothing was heard yet.
	Strength float64
}

// MaxSounds is how many sounds a Hearing holds.
const MaxSounds = 256

// Ears says how one kind of agent hears.
type Ears struct {
	// Walls is the physics layers that weaken sounds.
	Walls uint32
	// Through is the share of Carry that is left behind a wall, 0 to 1. More
	// than one wall counts as one.
	Through float64
}

// Hearing brings sounds to the listeners of one kind.
type Hearing struct {
	// Rays is the most rays Step casts, 0 for DefaultRays. A listener needs
	// one only where a wall would decide or weaken what it hears.
	Rays int
	// Queue holds the sounds that some listener has yet to hear, and Next the
	// listener whose turn it is for the first. They are the only state: save
	// them with the listeners.
	Queue []Sound
	Next  int

	ears Ears
}

// NewHearing checks ears and returns a Hearing for them.
func NewHearing(ears Ears) (*Hearing, error) {
	if !(ears.Through >= 0 && ears.Through <= 1) {
		return nil, errors.New("sense: ears need a share through walls between 0 and 1")
	}
	return &Hearing{ears: ears}, nil
}

// Emit queues a sound for the next Step. It reports false, and drops the
// sound, if it is not audible or MaxSounds wait already.
func (h *Hearing) Emit(s Sound) bool {
	if !(s.Carry > 0) || !positive(s.Carry) || len(h.Queue) >= MaxSounds {
		return false
	}
	h.Queue = append(h.Queue, s)
	return true
}

// Step brings the queued sounds to the listeners, which must be in ascending
// order of ID. When the rays run out it goes on in the next tick. A listener
// that joins or leaves in between moves the turn of the others, so one of them
// can miss the first sound or hear it again, which changes nothing.
func (h *Hearing) Step(space Caster, listeners []Listener) error {
	if err := ascending("listeners", len(listeners), func(i int) uuid.UUID { return listeners[i].ID }); err != nil {
		return err
	}
	if h.Next < 0 || h.Next != 0 && len(h.Queue) == 0 {
		return errors.New("sense: invalid next listener for queued sounds")
	}
	if h.Next >= len(listeners) {
		h.Next = 0 // some left, and who had the turn is unknown: start again
	}
	rays := h.Rays
	if rays <= 0 {
		rays = DefaultRays
	}
	done := 0
	for ; done < len(h.Queue); done++ {
		s := &h.Queue[done]
		for ; h.Next < len(listeners); h.Next++ {
			l := &listeners[h.Next]
			far := between(l.At, s.At).len()
			if l.ID == s.Source || far >= s.Carry {
				continue
			}
			carry := s.Carry
			if h.ears.Walls != 0 && far > 0 {
				if rays == 0 {
					h.drop(done)
					return nil
				}
				rays--
				if !open(space, l.At, s.At, far, h.ears.Walls, s.Source) {
					carry *= h.ears.Through
				}
			}
			if far >= carry {
				continue
			}
			n := Noise{*s, 1 - far/carry}
			if l.Heard.Strength == 0 || n.Tick > l.Heard.Tick || n.Tick == l.Heard.Tick && n.Strength > l.Heard.Strength {
				l.Heard = n
			}
		}
		h.Next = 0
	}
	h.drop(done)
	return nil
}

func (h *Hearing) drop(n int) { h.Queue = append(h.Queue[:0], h.Queue[n:]...) }

func (s *Sound) hash(h *core.StateHasher) {
	h.UUID(s.Source)
	h.Value(core.Vec3Value(s.At))
	h.Float64(s.Carry)
	h.Uint64(s.Tick)
}

// Hash feeds the listener to h.
func (l *Listener) Hash(h *core.StateHasher) {
	h.UUID(l.ID)
	h.Value(core.Vec3Value(l.At))
	l.Heard.hash(h)
	h.Float64(l.Heard.Strength)
}

// Hash feeds the waiting sounds to s.
func (h *Hearing) Hash(s *core.StateHasher) {
	s.Int64(int64(h.Next))
	s.Uint64(uint64(len(h.Queue)))
	for i := range h.Queue {
		h.Queue[i].hash(s)
	}
}
