package audioscan

import (
	"fmt"
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

const (
	// FloorDB is the level reported for silence and for anything below it.
	FloorDB = -120
	// SilenceDB is the level under which a tick counts as silent.
	SilenceDB = -60
	// FullScale is the default level at which a sample counts as clipped.
	FullScale = .999

	onsetsPerSecond = 200 // the blocks the onset detector looks at
	onsetRise       = 6   // dB
	onsetMemory     = 8   // blocks a rise is measured against
	onsetGap        = 10  // blocks between two onsets
)

// Scanner measures PCM as it arrives. Give it whole interleaved frames in
// blocks of any size, then read [Scanner.Facts].
type Scanner struct {
	format   audio.Format
	tickRate int
	ceiling  float32

	frames int64
	tick   []float32 // the frames of the unfinished tick
	mono   []float32
	bands  *Spectrum
	rows   []row
	loud   *LoudnessMeter
	onset  onsetDetector
	last   [2]float32 // for runs of equal samples at the ceiling
	run    [2]int
}

// row is what one tick measured.
type row struct {
	power, tonal float64
	bands        [4]float64
	hz           float64
	peak         float32
	frames       int32
	hot, flat    int32
}

// NewScanner returns a Scanner for mono or stereo sound. It measures one row
// per tick. A sample at or above ceiling counts as hot; zero means FullScale.
func NewScanner(f audio.Format, tickRate int, ceiling float32) (*Scanner, error) {
	loud, err := NewLoudnessMeter(f)
	if err != nil {
		return nil, err
	}
	if tickRate < 10 || tickRate > 240 {
		return nil, fmt.Errorf("audioscan: tick rate %d is not between 10 and 240", tickRate)
	}
	if ceiling == 0 {
		ceiling = FullScale
	}
	if !(ceiling > 0 && ceiling <= 1) {
		return nil, fmt.Errorf("audioscan: ceiling %g is not between 0 and 1", ceiling)
	}
	return &Scanner{format: f, tickRate: tickRate, ceiling: ceiling, loud: loud, bands: NewSpectrum(f.Rate, f.Rate/tickRate+1),
		onset: onsetDetector{size: max(1, f.Rate/onsetsPerSecond)}}, nil
}

// TickFrame is the first frame of a tick counted from zero. Every part of a
// recording uses it, so no part drifts when the rates do not divide.
func TickFrame(tick int64, rate, tickRate int) int64 { return tick * int64(rate) / int64(tickRate) }

// Add measures more sound. Discard the Scanner after an error.
func (s *Scanner) Add(pcm []float32) error {
	if err := s.loud.Add(pcm); err != nil { // also checks the samples
		return err
	}
	ch := s.format.Channels
	for len(pcm) > 0 {
		end := TickFrame(int64(len(s.rows))+1, s.format.Rate, s.tickRate)
		n := min(int64(len(pcm)/ch), end-s.frames)
		s.tick = append(s.tick, pcm[:n*int64(ch)]...)
		s.frames += n
		pcm = pcm[n*int64(ch):]
		if s.frames == end {
			s.rows = append(s.rows, s.measure())
			s.tick = s.tick[:0]
		}
	}
	return nil
}

// measure reads the frames of one tick.
func (s *Scanner) measure() row {
	ch := s.format.Channels
	n := len(s.tick) / ch
	r := row{frames: int32(n), power: meanSquare(s.tick)}
	s.mono = s.mono[:0]
	for i := range n {
		var sum float32
		for c, x := range s.tick[i*ch : (i+1)*ch] {
			sum += x
			level := max(x, -x)
			r.peak = max(r.peak, level)
			if level < s.ceiling {
				s.run[c] = 0
				continue
			}
			r.hot++
			if s.run[c] == 0 || x != s.last[c] {
				s.run[c] = 1
			} else if s.run[c]++; s.run[c] == 3 {
				r.flat++
			}
			s.last[c] = x
		}
		s.mono = append(s.mono, sum/float32(ch))
	}
	s.onset.add(s.tick, ch)
	if r.power < 1e-12 {
		return r
	}
	// Channels in opposite phase cancel here and leave the bands empty.
	s.bands.load(s.mono)
	edges := coarseEdges()
	s.bands.split(s.mono, edges[:], r.bands[:])
	r.hz, r.tonal = s.bands.strongest(n)
	return r
}

// Ticks is the number of ticks measured so far.
func (s *Scanner) Ticks() int { return len(s.rows) }

// onsetDetector finds sudden rises of level, or of the level of the fast
// changes in the signal. The second one finds a click inside a steady hum.
type onsetDetector struct {
	size   int
	n      int // samples in the unfinished block
	sum    [2]float64
	prev   [2]float32
	past   [onsetMemory][2]float64
	blocks int
	found  []onset
	from   [2]float64 // what the latest onset rose from
}

type onset struct {
	block int
	rise  float64
}

func (o *onsetDetector) add(pcm []float32, ch int) {
	for i := 0; i < len(pcm); i += ch {
		for c, x := range pcm[i : i+ch] {
			d := float64(x) - float64(o.prev[c])
			o.sum[0] += float64(x) * float64(x)
			o.sum[1] += d * d
			o.prev[c] = x
		}
		if o.n++; o.n == o.size {
			o.block(float64(o.size * ch))
		}
	}
}

func (o *onsetDetector) block(samples float64) {
	const floor = 1e-6 // SilenceDB
	now := [2]float64{o.sum[0]/samples + floor, o.sum[1]/samples + floor}
	o.sum, o.n = [2]float64{}, 0
	was := [2]float64{floor, floor}
	for _, p := range o.past {
		was[0], was[1] = max(was[0], p[0]), max(was[1], p[1])
	}
	rise := max(now[0]/was[0], now[1]/was[1])
	if k := len(o.found); k > 0 && o.blocks-o.found[k-1].block < onsetGap {
		if o.blocks-o.found[k-1].block < 4 {
			f := &o.found[k-1]
			f.rise = max(f.rise, 10*math.Log10(max(now[0]/o.from[0], now[1]/o.from[1])))
		}
	} else if db := 10 * math.Log10(rise); db >= onsetRise {
		o.found = append(o.found, onset{o.blocks, db})
		o.from = was
	}
	o.past[o.blocks%onsetMemory] = now
	o.blocks++
}

// ratio in dB of a mean square, rounded for reading.
func powerDB(p float64) float64 {
	return tenth(max(FloorDB, 10*math.Log10(p+1e-300)))
}

func tenth(x float64) float64 { return math.Round(x*10)/10 + 0 } // no negative zero
func milli(x float64) float64 { return math.Round(x*1000) / 1000 }
