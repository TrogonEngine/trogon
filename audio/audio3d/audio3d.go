// Package audio3d defines a device-independent interface for rendering a
// positioned mono signal into a shared, interleaved float32 mix.
package audio3d

import (
	"errors"
	"math"
)

// Cue is the direction and linear amplitude of one source at the listener.
// Angles are radians. Azimuth is clockwise from straight ahead, with right
// at +pi/2 and rear at +/-pi. Elevation increases toward the ceiling.
// The zero value is muted. Use Gain: 1 for unity gain.
type Cue struct {
	Azimuth   float64
	Elevation float64
	Gain      float64
}

// Valid reports whether the angles and gain are finite and within range.
func (c Cue) Valid() bool {
	return c.Azimuth >= -math.Pi && c.Azimuth <= math.Pi &&
		c.Elevation >= -math.Pi/2 && c.Elevation <= math.Pi/2 &&
		c.Gain >= 0 && c.Gain <= math.MaxFloat32
}

// Errors returned by renderers before mutating output or filter state.
var (
	ErrBuffer = errors.New("audio3d: invalid interleaved buffer size")
	ErrCue    = errors.New("audio3d: invalid direction or gain")
)

// Renderer owns per-source history. Use one per voice from a single audio
// goroutine. Inputs are finite mono PCM in [-1,1]. Mix adds to dst and
// neither clears nor clamps it. Buffers must not overlap. The caller owns
// final limiting and output. A nil or empty input has no effect on history.
type Renderer interface {
	Channels() int
	Mix(dst, mono []float32, cue Cue) error
	Reset()
}

// Reader is a structural match for a float PCM source, including
// github.com/gogpu/audio.ReadFloat32er. Counts are samples, not frames.
type Reader interface {
	ReadFloat32s([]float32) (int, error)
}
