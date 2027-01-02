// Package surround pans mono PCM to explicitly ordered speaker channels.
// It renders audio samples only. Device mapping and bass management belong
// to the playback host.
package surround

import (
	"errors"
	"math"

	"github.com/trogonengine/trogon/audio/audio3d"
)

// Layout selects a speaker geometry. Angles in these presets are nominal;
// verify the host maps interleaved indices to the same physical speakers.
type Layout uint8

const (
	// Quad has front and rear pairs at +/-45 and +/-135 degrees.
	Quad Layout = iota + 1
	// Surround51 has fronts at +/-30, a center, LFE and surrounds at +/-110.
	Surround51
	// Surround71 has fronts at +/-30, center, LFE, backs at +/-150 and sides at +/-90.
	Surround71
	// Surround714 adds four heights at 45 degrees elevation and the Quad azimuths.
	Surround714
)

// ErrLayout indicates an unknown speaker preset.
var ErrLayout = errors.New("surround: unknown speaker layout")

const radians = math.Pi / 180

type speaker struct {
	angle   float64
	channel int
}

var (
	quad   = []speaker{{-135, 2}, {-45, 0}, {45, 1}, {135, 3}}
	five   = []speaker{{-110, 4}, {-30, 0}, {0, 2}, {30, 1}, {110, 5}}
	seven  = []speaker{{-150, 4}, {-90, 6}, {-30, 0}, {0, 2}, {30, 1}, {90, 7}, {150, 5}}
	height = []speaker{{-135, 10}, {-45, 8}, {45, 9}, {135, 11}}
)

type gains [12]float64

// Panner holds gain history for a single voice. It never feeds LFE.
type Panner struct {
	ring     []speaker
	order    []string
	previous gains
	primed   bool
}

var _ audio3d.Renderer = (*Panner)(nil)

// New creates a panner. Use Channel to verify the exact output order.
func New(layout Layout) (*Panner, error) {
	p := new(Panner)
	switch layout {
	case Quad:
		p.order = []string{"FL", "FR", "BL", "BR"}
		p.ring = quad
	case Surround51:
		p.order = []string{"FL", "FR", "FC", "LFE", "SL", "SR"}
		p.ring = five
	case Surround71, Surround714:
		p.order = []string{"FL", "FR", "FC", "LFE", "BL", "BR", "SL", "SR"}
		p.ring = seven
		if layout == Surround714 {
			p.order = append(p.order, "TFL", "TFR", "TBL", "TBR")
		}
	default:
		return nil, ErrLayout
	}
	return p, nil
}

// Channels returns the interleaved width, including any inactive LFE channel.
func (p *Panner) Channels() int { return len(p.order) }

// Channel returns the speaker label at index i, or an empty string out of range.
func (p *Panner) Channel(i int) string {
	if i < 0 || i >= len(p.order) {
		return ""
	}
	return p.order[i]
}

// Reset discards gain history before reusing this renderer for a different source.
func (p *Panner) Reset() {
	p.primed = false
	p.previous = gains{}
}

// pair finds the two speakers bracketing the azimuth, including the rear
// arc that crosses +/-pi. The gains have a constant sum of squares.
func pair(g *gains, ring []speaker, az, level float64) {
	angle := az / radians
	if angle < ring[0].angle {
		angle += 360
	}
	for i, a := range ring {
		b := ring[(i+1)%len(ring)]
		if i == len(ring)-1 {
			b.angle += 360
		}
		if angle > b.angle {
			continue
		}
		phase := math.Pi / 2 * (angle - a.angle) / (b.angle - a.angle)
		s, c := math.Sincos(phase)
		g[a.channel] = level * c
		g[b.channel] = level * s
		return
	}
}

func (p *Panner) target(c audio3d.Cue) gains {
	var g gains
	if len(p.order) != 12 || c.Elevation <= 0 {
		pair(&g, p.ring, c.Azimuth, c.Gain)
		return g
	}
	if c.Elevation < math.Pi/4 {
		top, bed := math.Sincos(2 * c.Elevation)
		pair(&g, p.ring, c.Azimuth, c.Gain*bed)
		pair(&g, height, c.Azimuth, c.Gain*top)
		return g
	}
	// Above the height ring, converge to an equal ceiling image so the
	// zenith does not depend on azimuth. Renormalize the four gains.
	pair(&g, height, c.Azimuth, 1)
	t := c.Elevation*4/math.Pi - 1
	power := 0.
	for i := 8; i < len(g); i++ {
		g[i] = g[i]*(1-t) + .5*t
		power += g[i] * g[i]
	}
	factor := c.Gain / math.Sqrt(power)
	for i := 8; i < len(g); i++ {
		g[i] *= factor
	}
	return g
}

// Mix adds mono samples to dst, linearly interpolating gain changes across
// the block. The first block after construction or Reset uses the new gains.
func (p *Panner) Mix(dst, mono []float32, c audio3d.Cue) error {
	n := len(p.order)
	if n == 0 || len(dst)%n != 0 || len(dst)/n != len(mono) {
		return audio3d.ErrBuffer
	}
	if !c.Valid() {
		return audio3d.ErrCue
	}
	if len(mono) == 0 {
		return nil
	}
	target := p.target(c)
	if !p.primed {
		p.previous = target
		p.primed = true
	}
	for ch := 0; ch < n; ch++ {
		from, to := p.previous[ch], target[ch]
		if from == 0 && to == 0 {
			continue
		}
		step := (to - from) / float64(len(mono))
		for i, x := range mono {
			dst[i*n+ch] += x * float32(from+step*float64(i+1))
		}
	}
	p.previous = target
	return nil
}
