package audioscan

import (
	"math"
	"math/bits"
)

// CriticalBands is the number of bands [Spectrum.Critical] splits a sound
// into. They follow the Bark scale: two sounds in one band hide each other
// far more than two sounds in different ones.
const CriticalBands = 25

func criticalEdges() [CriticalBands - 1]float64 {
	return [...]float64{100, 200, 300, 400, 510, 630, 770, 920, 1080, 1270, 1480, 1720,
		2000, 2320, 2700, 3150, 3700, 4400, 5300, 6400, 7700, 9500, 12000, 15500}
}

// coarseEdges separate the bands of [Bands].
func coarseEdges() [3]float64 { return [3]float64{250, 2000, 8000} }

// Spectrum measures the power of short blocks of one channel by frequency.
// It is not safe for concurrent use.
type Spectrum struct {
	rate    int
	x       []complex128
	twiddle []complex128
	window  []float64
	power   []float64 // of the bins up to half the rate, for the latest block
	total   float64
}

// NewSpectrum returns a Spectrum for blocks of up to frames samples.
func NewSpectrum(rate, frames int) *Spectrum {
	n := 256
	for n < frames {
		n *= 2
	}
	s := &Spectrum{rate: rate, x: make([]complex128, n), twiddle: make([]complex128, n/2), power: make([]float64, n/2+1)}
	for i := range s.twiddle {
		sin, cos := math.Sincos(-2 * math.Pi * float64(i) / float64(n))
		s.twiddle[i] = complex(cos, sin)
	}
	return s
}

// load transforms a block. A block shorter than the transform is padded.
func (s *Spectrum) load(mono []float32) {
	n := len(s.x)
	mono = mono[:min(len(mono), n)]
	if len(s.window) != len(mono) {
		s.window = make([]float64, len(mono))
		for i := range s.window {
			s.window[i] = .5 - .5*math.Cos(2*math.Pi*(float64(i)+.5)/float64(len(mono)))
		}
	}
	clear(s.x)
	shift := bits.LeadingZeros64(uint64(n)) + 1
	for i, v := range mono {
		s.x[bits.Reverse64(uint64(i))>>shift] = complex(float64(v)*s.window[i], 0)
	}
	for size := 2; size <= n; size *= 2 {
		half, step := size/2, n/size
		for at := 0; at < n; at += size {
			for k := range half {
				a, b := s.x[at+k], s.x[at+k+half]*s.twiddle[k*step]
				s.x[at+k], s.x[at+k+half] = a+b, a-b
			}
		}
	}
	s.total = 0
	for i := range s.power {
		re, im := real(s.x[i]), imag(s.x[i])
		s.power[i] = re*re + im*im
		s.total += s.power[i]
	}
}

// split shares the block's mean square between bands, so that they add up to
// it whatever the window did to the level.
func (s *Spectrum) split(mono []float32, edges, dst []float64) {
	clear(dst)
	if s.total == 0 {
		return
	}
	scale := meanSquare(mono) / s.total
	band := 0
	for i, p := range s.power {
		for f := s.hz(float64(i)); band < len(edges) && f >= edges[band]; {
			band++
		}
		dst[band] += p * scale
	}
}

func (s *Spectrum) hz(bin float64) float64 { return bin * float64(s.rate) / float64(len(s.x)) }

// Critical returns the mean square of a block in each critical band.
func (s *Spectrum) Critical(mono []float32) (out [CriticalBands]float64) {
	s.load(mono)
	edges := criticalEdges()
	s.split(mono, edges[:], out[:])
	return out
}

// strongest returns the frequency of the highest peak and the share of the
// power that lies in it. A share near 1 is one steady tone.
func (s *Spectrum) strongest(frames int) (hz, share float64) {
	if s.total == 0 {
		return 0, 0
	}
	best := 1
	for i := 1; i < len(s.power)-1; i++ {
		if s.power[i] > s.power[best] {
			best = i
		}
	}
	// The window spreads a tone over two block lengths' worth of bins.
	reach := 2*len(s.x)/max(1, frames) + 1
	var sum float64
	for _, p := range s.power[max(0, best-reach):min(len(s.power), best+reach+1)] {
		sum += p
	}
	at := float64(best)
	l, c, r := math.Log(s.power[best-1]+1e-300), math.Log(s.power[best]+1e-300), math.Log(s.power[best+1]+1e-300)
	if d := l - 2*c + r; d < 0 {
		at += max(-.5, min(.5, .5*(l-r)/d))
	}
	return s.hz(at), sum / s.total
}

func meanSquare(x []float32) float64 {
	var sum float64
	for _, v := range x {
		sum += float64(v) * float64(v)
	}
	return sum / float64(max(1, len(x)))
}
