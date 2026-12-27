package voice

import (
	"encoding/binary"
	"math"
	"math/rand/v2"
)

// DefaultGate is the level below which a player counts as silent: -40 dB.
const DefaultGate = .01

// hang is how many pieces go on after the player fell silent, so that the ends
// of words are not cut off.
const hang = 15

// Encoder turns recorded samples into pieces. Make one for each session. It is
// not safe for concurrent use.
type Encoder struct {
	// Gate is the level, from 0 to 1, that opens the microphone.
	// DefaultGate when 0. A negative one keeps it open, which suits a key.
	Gate float32

	state   adpcm
	number  uint32
	stream  uint16 // drawn with the first piece
	left    int    // pieces until it closes
	pending [Frame]float32
	n       int
	before  [Frame]float32 // the piece before, for the start of a word
	hasOld  bool
	out     [pieceSize]byte
}

// Talking reports whether the last piece was sent.
func (e *Encoder) Talking() bool { return e.left > 0 }

// Push takes mono samples at [Rate] and calls send for each piece that is ready.
// The bytes are valid during the call.
func (e *Encoder) Push(samples []float32, send func(piece []byte)) {
	for len(samples) > 0 {
		n := copy(e.pending[e.n:], samples)
		samples = samples[n:]
		if e.n += n; e.n == Frame {
			e.n = 0
			e.frame(send)
		}
	}
}

// Stop ends the speech at once, as when the player lets go of the key.
func (e *Encoder) Stop(send func(piece []byte)) {
	if e.left > 0 {
		clear(e.pending[e.n:])
		e.emit(&e.pending, flagLast, send)
	}
	e.left, e.n, e.hasOld = 0, 0, false
}

func (e *Encoder) frame(send func([]byte)) {
	gate := e.Gate
	if gate == 0 {
		gate = DefaultGate
	}
	var sum float64
	for _, v := range e.pending {
		sum += float64(v) * float64(v)
	}
	loud := gate < 0 || sum >= float64(gate)*float64(gate)*Frame
	was := e.left > 0
	switch {
	case loud:
		e.left = hang + 1
	case was:
		e.left--
	}
	if e.left == 0 && !was {
		e.before, e.hasOld = e.pending, true
		return
	}
	if !was && e.hasOld {
		e.emit(&e.before, 0, send)
	}
	e.hasOld = false
	flags := byte(0)
	if e.left == 0 {
		flags = flagLast
	}
	e.emit(&e.pending, flags, send)
}

func (e *Encoder) emit(samples *[Frame]float32, flags byte, send func([]byte)) {
	if e.number == 0 {
		e.stream = uint16(rand.Uint32())
	}
	e.number++
	b := e.out[:]
	clear(b)
	b[1] = flags
	binary.BigEndian.PutUint32(b[2:], e.number)
	binary.BigEndian.PutUint16(b[6:], uint16(int16(e.state.value)))
	b[8] = byte(e.state.index)
	binary.BigEndian.PutUint16(b[9:], e.stream)
	for i, v := range samples {
		if v != v {
			v = 0
		}
		s := int32(math.Round(float64(max(-1, min(v, 1))) * 32767))
		b[headSize+i/2] |= e.state.encode(s) << (4 * (i & 1))
	}
	send(b)
}
