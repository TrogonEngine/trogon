package audioscan

import (
	"fmt"
	"math"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// ClipTickRate is the tick rate a clip is measured at when nothing else says
// which one the game has.
const ClipTickRate = 60

// View selects what a report shows. The zero View shows everything there is
// room for.
type View struct {
	// From and To are the first and the last tick; zero leaves a side open.
	From, To uint64
	// Rows caps each list, 1 to 1000. Zero means 100. A report says how
	// many rows it left out.
	Rows int
	// Buckets is the length of the timeline, up to 1000. Zero means 30.
	Buckets int
}

func (v View) limits() (View, error) {
	if v.To != 0 && v.To < v.From {
		return v, fmt.Errorf("audioscan: the view ends at tick %d, before it starts at %d", v.To, v.From)
	}
	if v.Rows < 0 || v.Rows > 1000 || v.Buckets < 0 || v.Buckets > 1000 {
		return v, fmt.Errorf("audioscan: rows and buckets go up to 1000")
	}
	if v.Rows == 0 {
		v.Rows = 100
	}
	if v.Buckets == 0 {
		v.Buckets = 30
	}
	return v, nil
}

// Facts are the measurements of one sound: a clip, or the mix of a game.
// They cover the ticks of the view, except LUFS and Tempo.
type Facts struct {
	SampleRate int     `json:"sample_rate"`
	Channels   int     `json:"channels"`
	Seconds    float64 `json:"seconds"`
	RMS        float64 `json:"rms_dbfs"`
	Peak       float64 `json:"peak_dbfs"`
	// LUFS is the integrated loudness of the whole sound (ITU-R BS.1770).
	// It is missing under 400 ms and for silence.
	LUFS *float64 `json:"lufs,omitempty"`
	// SilentShare is the part of the ticks under SilenceDB.
	SilentShare float64 `json:"silent_share"`
	// Silences lists the quiet stretches of a quarter second or more.
	Silences []Span  `json:"silences,omitempty"`
	Hot      Hot     `json:"hot"`
	Bands    Bands   `json:"bands_dbfs"`
	ToneHz   float64 `json:"tone_hz,omitempty"` // see Bucket
	// Onsets are sudden rises of level by 6 dB or more. Slow fades and
	// quiet sounds under a loud mix have none.
	Onsets   []Onset  `json:"onsets,omitempty"`
	Tempo    *Tempo   `json:"tempo,omitempty"`
	Timeline []Bucket `json:"timeline,omitempty"`
	Omitted  int      `json:"omitted_rows,omitempty"` // silences and onsets past the row cap
}

// Span is a stretch of ticks, both ends included.
type Span struct {
	From uint64 `json:"from_tick"`
	To   uint64 `json:"to_tick"`
}

// Hot counts the samples that reach a ceiling.
type Hot struct {
	Ceiling float64 `json:"ceiling_dbfs"`
	Samples int     `json:"samples"`
	// FlatRuns counts runs of three or more equal samples at the ceiling,
	// which is what clipping leaves in a recording.
	FlatRuns int     `json:"flat_runs"`
	First    *uint64 `json:"first_tick,omitempty"`
}

// Bands are the levels of four wide bands of the channels' average.
type Bands struct {
	Low  float64 `json:"under_250_hz"`
	Mid  float64 `json:"250_to_2000_hz"`
	High float64 `json:"2000_to_8000_hz"`
	Air  float64 `json:"over_8000_hz"`
}

// Onset is where a sound seems to start, to about 5 ms.
type Onset struct {
	Tick    uint64  `json:"tick"`
	Seconds float64 `json:"seconds"`
	Rise    float64 `json:"rise_db"`
}

// Tempo is reported only when most onsets sit on one regular grid. The beat
// may be half or twice the one a person taps.
type Tempo struct {
	BPM float64 `json:"bpm"`
	// Regular is the share of the gaps that fit the grid.
	Regular float64 `json:"regular_share"`
}

// Bucket is one row of the timeline.
type Bucket struct {
	Tick    uint64  `json:"tick"`
	Seconds float64 `json:"seconds"`
	RMS     float64 `json:"rms_dbfs"`
	Peak    float64 `json:"peak_dbfs"`
	Bands   Bands   `json:"bands_dbfs"`
	// ToneHz is the strongest frequency of the loudest tick, given only
	// where one tone holds over half of the power. It is not always the
	// pitch a person hears, and is coarse under about 150 Hz.
	ToneHz float64 `json:"tone_hz,omitempty"`
	Onsets int     `json:"onsets,omitempty"`
}

// ScanClip measures a resident clip once through, without its loop, from
// tick 0 of a clock of tickRate ticks a second.
func ScanClip(c *audio.Clip, tickRate int, v View) (Facts, error) {
	if c == nil || c.Stream != nil || c.Channels < 1 || len(c.PCM) == 0 || len(c.PCM)%c.Channels != 0 {
		return Facts{}, fmt.Errorf("audioscan: expected a resident clip")
	}
	s, err := NewScanner(c.Format, tickRate, 0)
	if err != nil {
		return Facts{}, err
	}
	if err := s.Add(c.PCM); err != nil {
		return Facts{}, err
	}
	if len(s.tick) > 0 {
		s.rows = append(s.rows, s.measure())
		s.tick = s.tick[:0]
	}
	return s.Facts(0, v)
}

// clamp returns the rows of a view, as indexes. first is the tick of row 0.
func (v View) clamp(first uint64, rows int) (from, to int) {
	to = rows
	if v.From > first {
		from = int(min(v.From-first, uint64(rows)))
	}
	if v.To != 0 {
		to = 0
		if v.To >= first {
			to = int(min(v.To-first, uint64(rows)-1)) + 1
		}
	}
	return from, max(from, to)
}

// Facts sums up the finished ticks. first is the tick of the first one.
func (s *Scanner) Facts(first uint64, v View) (Facts, error) {
	v, err := v.limits()
	if err != nil {
		return Facts{}, err
	}
	if len(s.rows) == 0 {
		return Facts{}, fmt.Errorf("audioscan: no sound was measured")
	}
	from, to := v.clamp(first, len(s.rows))
	if from == to {
		return Facts{}, fmt.Errorf("audioscan: no ticks in the view; there are %d from tick %d", len(s.rows), first)
	}
	all := s.sum(from, to)
	f := Facts{SampleRate: s.format.Rate, Channels: s.format.Channels, Seconds: milli(float64(all.frames) / float64(s.format.Rate)),
		RMS: all.RMS, Peak: all.Peak, Bands: all.Bands, ToneHz: all.ToneHz, Hot: Hot{Ceiling: tenth(20 * math.Log10(float64(s.ceiling)))}}
	if lufs, err := s.loud.Integrated(); err == nil {
		lufs = tenth(lufs)
		f.LUFS = &lufs
	}
	silent, start := 0, -1
	for i := from; i <= to; i++ {
		if i < to && s.rows[i].power < 1e-6 {
			if silent++; start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 && 4*(i-start) >= s.tickRate {
			f.Silences = append(f.Silences, Span{first + uint64(start), first + uint64(i-1)})
		}
		start = -1
	}
	f.SilentShare = milli(float64(silent) / float64(to-from))
	for i, r := range s.rows[from:to] {
		if r.hot > 0 && f.Hot.First == nil {
			tick := first + uint64(from+i)
			f.Hot.First = &tick
		}
		f.Hot.Samples += int(r.hot)
		f.Hot.FlatRuns += int(r.flat)
	}
	for _, o := range s.onset.found {
		if i := s.onsetTick(o); i >= from && i < to {
			f.Onsets = append(f.Onsets, Onset{Tick: first + uint64(i), Seconds: s.onsetTime(o), Rise: tenth(o.rise)})
		}
	}
	f.Tempo = s.tempo()
	step := (to - from + v.Buckets - 1) / v.Buckets
	for i := from; i < to; i += step {
		b := s.sum(i, min(i+step, to))
		b.Tick, b.Seconds = first+uint64(i), milli(float64(i)/float64(s.tickRate))
		for _, o := range f.Onsets {
			if o.Tick >= b.Tick && o.Tick < b.Tick+uint64(step) {
				b.Onsets++
			}
		}
		f.Timeline = append(f.Timeline, b.Bucket)
	}
	f.Omitted = max(0, len(f.Silences)-v.Rows) + max(0, len(f.Onsets)-v.Rows)
	f.Silences = f.Silences[:min(len(f.Silences), v.Rows)]
	f.Onsets = f.Onsets[:min(len(f.Onsets), v.Rows)]
	return f, nil
}

type total struct {
	Bucket
	frames int64
}

// sum adds up rows, each weighted by its length.
func (s *Scanner) sum(from, to int) (t total) {
	var power float64
	var bands [4]float64
	var peak float32
	loudest := s.rows[from]
	for _, r := range s.rows[from:to] {
		n := float64(r.frames)
		t.frames += int64(r.frames)
		power += r.power * n
		for i, b := range r.bands {
			bands[i] += b * n
		}
		peak = max(peak, r.peak)
		if r.power > loudest.power {
			loudest = r
		}
	}
	n := float64(max(1, t.frames))
	t.RMS, t.Peak = powerDB(power/n), powerDB(float64(peak)*float64(peak))
	t.Bands = Bands{powerDB(bands[0] / n), powerDB(bands[1] / n), powerDB(bands[2] / n), powerDB(bands[3] / n)}
	if loudest.tonal > .5 && loudest.power >= 1e-6 {
		t.ToneHz = math.Round(loudest.hz)
	}
	return t
}

func (s *Scanner) onsetFrame(o onset) int64 { return int64(o.block) * int64(s.onset.size) }
func (s *Scanner) onsetTime(o onset) float64 {
	return milli(float64(s.onsetFrame(o)) / float64(s.format.Rate))
}

// onsetTick is the row whose frames hold the onset.
func (s *Scanner) onsetTick(o onset) int {
	f := s.onsetFrame(o)
	i := f * int64(s.tickRate) / int64(s.format.Rate)
	for TickFrame(i+1, s.format.Rate, s.tickRate) <= f {
		i++
	}
	return int(i)
}

// tempo looks for one grid that most gaps between onsets fit.
func (s *Scanner) tempo() *Tempo {
	const least = 8 // gaps
	var gaps []float64
	for i := 1; i < len(s.onset.found); i++ {
		gaps = append(gaps, float64(s.onset.found[i].block-s.onset.found[i-1].block))
	}
	if len(gaps) < least {
		return nil
	}
	beat := slices.Sorted(slices.Values(gaps))[len(gaps)/2]
	fit, sum, beats := 0, 0., 0.
	for _, g := range gaps {
		k := math.Round(g / beat)
		if k >= 1 && math.Abs(g-k*beat) <= .06*beat+1 {
			fit++
			sum += g
			beats += k
		}
	}
	share := float64(fit) / float64(len(gaps))
	if share < .8 {
		return nil
	}
	bpm := 60 * float64(s.format.Rate) / float64(s.onset.size) * beats / sum
	for bpm >= 200 {
		bpm /= 2
	}
	for bpm < 50 {
		bpm *= 2
	}
	return &Tempo{BPM: tenth(bpm), Regular: milli(share)}
}
