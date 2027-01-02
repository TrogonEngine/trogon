package speech

import (
	"math"
	"sync/atomic"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// Voice plays a line in time with a simulation. The simulation is the clock:
// each frame it says with [Voice.Follow] where in the line it is, and the
// sound keeps to that.
//
// A sound card and a simulation never run at the same speed for long: frames
// are uneven, a slow one makes the simulation fall behind, and the clocks
// differ. So the voice compares where it is with where it should be, and
// runs a few percent faster or slower until they agree, which nobody hears.
// Where they are too far apart for that, after a hitch, it fades, jumps and
// comes back. Without news from the simulation, which then stands still, it
// holds its breath.
//
// Follow and Pause belong to the simulation and Next to the audio thread.
type Voice struct {
	sound []float32
	news  atomic.Uint64 // pause bit, 23-bit sequence, 40-bit microseconds
	at    atomic.Uint64 // microseconds, for [Voice.At]

	// Of the audio thread.
	seen  uint64
	pos   float64 // in samples of sound
	want  float64 // where the simulation is now, on from its last word
	quiet float64 // seconds since that
	off   float64 // how far pos is ahead, in seconds, smoothed
	gain  float64
}

var _ audio.Stream = (*Voice)(nil)

// How a voice follows.
const (
	paused  = uint64(1 << 63)
	hold    = .120 // s without news until it holds
	far     = .070 // s off, from which on it jumps
	bend    = .03  // the most it changes its speed by
	fade    = .012 // s
	settles = .080 // s in which the smoothed offset takes up the real one
)

// NewVoice returns a voice that waits for its first word.
func NewVoice(l Line) *Voice { return &Voice{sound: l.Sound} }

// Follow says where in the line the sound that is made now should be.
func (v *Voice) Follow(at time.Duration) {
	n := (v.news.Load()&^paused)>>40 + 1
	if n == 1<<23 {
		n = 1 // zero is the initial wait for the first Follow
	}
	v.news.Store(n<<40 | uint64(max(at, 0)/time.Microsecond)&(1<<40-1))
}

// Pause fades to silence while the simulation holds its pose. Repeating
// Pause each frame keeps the voice quiet until Follow resumes the line.
func (v *Voice) Pause() { v.news.Or(paused) }

// At is where in the line the voice is.
func (v *Voice) At() time.Duration { return time.Duration(v.at.Load()) * time.Microsecond }

// Next implements [audio.Stream].
func (v *Voice) Next(rate int) (left, right float32, done bool) {
	dt := 1 / float64(max(rate, 1))
	if n := v.news.Load(); n != v.seen {
		v.seen = n
		v.want, v.quiet = float64(n&(1<<40-1))/1e6, 0
		if n&paused != 0 {
			v.quiet = hold + dt
		}
	} else {
		v.quiet += dt
		v.want += dt
	}
	if v.gain <= 0 { // nobody hears what happens now
		if v.seen == 0 || v.quiet > hold {
			return 0, 0, false
		}
		v.pos, v.off = v.want*Rate, 0
	}
	off := v.pos/Rate - v.want
	v.off += (off - v.off) * dt / settles
	speed := 1 - min(max(v.off*1.2, -bend), bend)
	target := 1.0
	if math.Abs(v.off) > far || v.quiet > hold {
		target = 0
	}
	v.gain += min(max(target-v.gain, -dt/fade), dt/fade)

	i := int(v.pos)
	if i+1 >= len(v.sound) {
		if v.seen&paused != 0 {
			v.gain = 0
			return 0, 0, false
		}
		return 0, 0, true
	}
	t := float32(v.pos - float64(i))
	s := (v.sound[i]*(1-t) + v.sound[i+1]*t) * float32(v.gain)
	v.pos += speed * Rate * dt
	v.at.Store(uint64(v.pos / Rate * 1e6))
	return s, s, false
}
