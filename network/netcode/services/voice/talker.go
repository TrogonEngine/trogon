package voice

import (
	"sync/atomic"

	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

const (
	// DefaultDelay is how many pieces a [Talker] holds back: 60 ms, for a
	// connection whose delay varies by as much.
	DefaultDelay = 3

	window = 64 // pieces
	given  = 10 // pieces made up while none newer is here, to end a speech: 200 ms
	extra  = 6  // pieces above the delay, before one is left out
)

// Talker is the voice of another player as a sound. One goroutine calls Push,
// and the mixer reads it at the same time:
//
//	t := voice.NewTalker(voice.DefaultDelay)
//	clip := &audio.Clip{Stream: t}
//
// Play the clip once and leave it on: it is silent while the player is. It can
// stay when the player comes back with a new session, or another player gets the
// number.
type Talker struct {
	delay int

	// A slot is written only while its piece lies ahead of next, and read only
	// once next has come to it.
	slots  [window]slot
	next   atomic.Uint32 // the piece to play; kept when a speech ends
	newest atomic.Uint32
	active atomic.Bool
	closed atomic.Bool
	behind atomic.Bool // live speech is too far ahead of next to be kept
	lost   atomic.Uint64

	// The side that calls Push.
	stream uint16 // the Encoder that is heard
	shift  uint32 // from its numbers to those here, which go on over all streams

	// The mixer's side.
	playing bool
	wait    int            // pieces of silence before the speech
	missing int            // pieces made up since the newest one was played
	last    [Frame]float32 // the piece being played
	gain    float32        // of a repeated piece
	at      int
	hist    [4]float32
	phase   float64
}

type slot struct {
	number  atomic.Uint32 // 0: nothing yet
	ends    bool
	samples [Frame]float32
}

var _ audio.Stream = (*Talker)(nil)

// NewTalker returns a silent talker that holds back this many pieces, 1 to 32.
func NewTalker(delay int) *Talker {
	return &Talker{delay: max(1, min(delay, window/2)), at: Frame}
}

// Push takes a piece that arrived. Pieces may come in any order.
func (t *Talker) Push(b []byte) error {
	if err := Check(b); err != nil {
		return err
	}
	if s := stream(b); s != t.stream {
		// A new Encoder counts from 1 again. Its first piece comes after all
		// that is here.
		t.stream, t.shift = s, t.newest.Load()+1-number(b)
	}
	n := number(b) + t.shift
	next := t.next.Load()
	if ahead(n, next) < 0 {
		return nil // too late
	}
	active := t.active.Load()
	if active && n-next >= window {
		// The mixer stood still, as in a pause. What is here is old by now.
		t.behind.Store(true)
		return nil
	}
	s := &t.slots[n%window]
	if s.number.Load() == n && active {
		return nil // twice
	}
	s.number.Store(0)
	decode(b, &s.samples)
	s.ends = b[1]&flagLast != 0
	s.number.Store(n)
	if !active {
		t.behind.Store(false)
		t.newest.Store(n)
		t.next.Store(n)
		t.active.Store(true)
		return nil
	}
	if ahead(n, t.newest.Load()) > 0 {
		t.newest.Store(n)
	}
	if ahead(n, t.next.Load()) >= 0 {
		t.active.Store(true) // the speech before may have ended meanwhile
	}
	return nil
}

// ahead returns how many pieces a comes after b. The numbers may pass the
// largest one, since a player's program can start anywhere.
func ahead(a, b uint32) int { return int(int32(a - b)) }

// Talking reports whether the player speaks now, for a sign on the screen.
func (t *Talker) Talking() bool { return t.active.Load() }

// Lost returns how many pieces had to be made up because they were missing.
func (t *Talker) Lost() uint64 { return t.lost.Load() }

// Close ends the sound, as when the player leaves.
func (t *Talker) Close() { t.closed.Store(true) }

// Next implements [audio.Stream] for the mixer.
func (t *Talker) Next(rate int) (left, right float32, done bool) {
	if t.closed.Load() {
		return 0, 0, true
	}
	if !t.playing && !t.active.Load() && t.at == Frame && t.hist == ([4]float32{}) {
		return 0, 0, false
	}
	if rate > 0 {
		t.phase += Rate / float64(rate)
	}
	for ; t.phase >= 1; t.phase-- {
		t.hist = [4]float32{t.hist[1], t.hist[2], t.hist[3], t.sample()}
	}
	// A curve through the four samples around the place.
	a, b, c, d, x := t.hist[0], t.hist[1], t.hist[2], t.hist[3], float32(t.phase)
	v := b + x/2*(c-a+x*(2*a-5*b+4*c-d+x*(3*(b-c)+d-a)))
	return v, v, false
}

func (t *Talker) sample() float32 {
	if t.at == Frame {
		if !t.advance() {
			return 0
		}
		t.at = 0
	}
	v := t.last[t.at] * t.gain
	t.at++
	return v
}

// advance makes the next piece the one that is played. It reports false while
// there is none to play.
func (t *Talker) advance() bool {
	if t.behind.Load() {
		// Go on with what comes next. The slots are kept from Push until the
		// speech has ended.
		t.next.Store(t.newest.Load() + 1)
		t.end()
		t.behind.Store(false)
		return false
	}
	if !t.playing {
		if !t.active.Load() {
			return false
		}
		t.playing, t.wait, t.missing = true, t.delay, 0
	}
	if t.wait > 0 {
		t.wait--
		clear(t.last[:])
		return true
	}
	n, newest := t.next.Load(), t.newest.Load()
	// Lost ones that were made up before a newer one came are not made up again.
	for ; t.missing > 0 && ahead(newest, n) > 0 && t.slots[n%window].number.Load() != n; t.missing-- {
		n++
	}
	if ahead(newest, n) > t.delay+extra {
		// The other clock runs faster, or a burst came: catch up.
		n++
	}
	s := &t.slots[n%window]
	if s.number.Load() == n {
		t.last, t.gain, t.missing = s.samples, 1, 0
		ends := s.ends
		t.next.Store(n + 1)
		if ends {
			t.end()
			t.resume(n)
		}
		return true
	}
	if ahead(newest, n) >= 0 {
		n++ // lost: later ones are here
	} else if t.missing++; t.missing > given {
		t.next.Store(n)
		t.end()
		return false
	}
	t.lost.Add(1)
	t.gain *= .5 // the piece before, fainter each time
	t.next.Store(n)
	return true
}

func (t *Talker) end() {
	t.playing = false
	t.active.Store(false)
}

// resume goes on with the speech after the one that ended in piece n, if some
// of it is here. A player who pauses for a moment sends it before the end has
// been played. What is here counts as held back.
func (t *Talker) resume(n uint32) {
	held := ahead(t.newest.Load(), n)
	if held <= 0 {
		return
	}
	t.playing, t.wait, t.missing = true, max(0, t.delay-held), 0
	t.active.Store(true)
}
