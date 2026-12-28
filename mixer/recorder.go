package mixer

import (
	"fmt"
	"math"

	a "github.com/trogonengine/trogon/core/contracts/audio"
	"github.com/trogonengine/trogon/core/contracts/audio/audioscan"
)

const (
	audiblePower = 1e-6 // audioscan.SilenceDB as a mean square
	audibleLevel = 1e-3 // the same as a sample
	maskedUnder  = -6   // dB against the other voices in the best band
	aloneMargin  = 60
	// A voice counts as present in the output if its best band there has at
	// least this share of its power, which leaves room for bus effects.
	presentShare = 1. / 16
	limiterKnee  = .9 // where limit starts to bend the output
)

// Recorder plays the commands of a game into a mixer without a device, tick
// by tick and as fast as it can, and keeps what an agent needs to check the
// sound: the measured mix, how each voice fared in it and the game's events.
//
// Give it to the game as its [a.Output]. Run a tick of the game, call EndTick,
// and repeat. The same commands give the same recording. Use it from one
// goroutine at a time.
type Recorder struct {
	mix    *Mixer
	tap    tap
	rec    audioscan.Recording
	bands  *audioscan.Spectrum
	tick   uint64
	frame  int64
	pcm    []float32
	mono   []float32
	open   [MaxVoices]int // the voice of each slot, as an index plus one
	live   []heard
	stream bool
	err    error
}

// heard is the state of a voice that a report has no use for.
type heard struct {
	stopped, unmixed, covered, lost bool
	coveredBy                       int
	margin                          float64
	power                           float64
}

var _ a.Output = (*Recorder)(nil)

// NewRecorder takes over a mixer that has played nothing yet, with one or two
// channels. first is the game's first tick.
func NewRecorder(m *Mixer, tickRate int, first uint64) (*Recorder, error) {
	if m == nil || m.format.Channels > 2 || m.frames != 0 || m.write.Load() != 0 {
		return nil, fmt.Errorf("mixer: a recorder needs a fresh mono or stereo mixer")
	}
	scan, err := audioscan.NewScanner(m.format, tickRate, limiterKnee)
	if err != nil {
		return nil, err
	}
	r := &Recorder{mix: m, tick: first, bands: audioscan.NewSpectrum(m.format.Rate, m.format.Rate/tickRate+1),
		rec: audioscan.Recording{TickRate: tickRate, First: first, Mix: scan}}
	m.tap = &r.tap
	return r, nil
}

// Tick is the tick whose sound EndTick renders next.
func (r *Recorder) Tick() uint64 { return r.tick }

// Event notes something that happened in the game, so that a report can say
// whether it was heard. The tick may lie in the past.
func (r *Recorder) Event(e audioscan.Event) { r.rec.Events = append(r.rec.Events, e) }

// Submit implements [a.Output]. A command takes effect at once, so the queue
// never fills up here, as it can when a game sends over [Capacity] commands
// between two callbacks of a device.
func (r *Recorder) Submit(c a.Command) bool {
	m := r.mix
	dropped := m.Dropped()
	old := r.slot(c.ID) // the voice of the ID until now
	if !m.Submit(c) {
		return false
	}
	m.drain()
	refused := m.Dropped() != dropped
	switch c.Kind {
	case a.Play:
		r.play(&c, old, refused)
	case a.Stop:
		if old >= 0 && !refused && r.open[old] != 0 {
			r.live[r.open[old]-1].stopped = true
		}
	}
	return true
}

// slot finds the voice that commands with this ID reach.
func (r *Recorder) slot(id uint32) int {
	for i := range r.mix.voices {
		if v := &r.mix.voices[i]; v.Clip != nil && v.id == id && !v.stopping {
			return i
		}
	}
	return -1
}

func (r *Recorder) play(c *a.Command, old int, refused bool) {
	s := &c.Sound
	v := audioscan.Voice{Voice: len(r.rec.Voices) + 1, ID: c.ID, Entity: s.Entity, Bus: s.Bus.String(),
		Start: r.tick, Stop: r.tick, End: audioscan.Refused, Verdict: audioscan.Refused, Level: audioscan.FloorDB}
	if s.Clip != nil {
		v.Clip, v.Loop = s.Clip.Name, s.Clip.LoopEnd > 0
	}
	if s.Spatial && !refused {
		p, q := s.Pose.Position, r.mix.listener.Position
		v.Position = &p
		x, y, z := float64(p[0]-q[0]), float64(p[1]-q[1]), float64(p[2]-q[2])
		v.Distance = math.Round(100*math.Sqrt(x*x+y*y+z*z)) / 100
	}
	if !refused {
		if old >= 0 {
			r.close(old, "replaced")
		}
		i := r.slot(c.ID)
		r.close(i, "stopped") // a voice whose last milliseconds had to make room
		v.End, v.Verdict = "playing", ""
		r.open[i] = v.Voice
		r.stream = r.stream || s.Clip.Stream != nil
	}
	r.rec.Voices = append(r.rec.Voices, v)
	r.live = append(r.live, heard{margin: math.Inf(-1)})
}

func (r *Recorder) close(slot int, why string) {
	if n := r.open[slot]; n != 0 {
		r.rec.Voices[n-1].End = why
		r.open[slot] = 0
	}
}

// EndTick renders the sound of the current tick and moves to the next one.
func (r *Recorder) EndTick() error {
	if r.err != nil {
		return r.err
	}
	f := r.mix.format
	end := audioscan.TickFrame(int64(r.tick-r.rec.First)+1, f.Rate, r.rec.TickRate)
	n := int(end - r.frame)
	if cap(r.pcm) < n*f.Channels {
		r.pcm = make([]float32, (n+1)*f.Channels)
	}
	r.pcm = r.pcm[:n*f.Channels]
	r.tap.reset(f.Channels)
	r.mix.Render(r.pcm)
	if r.err = r.rec.Mix.Add(r.pcm); r.err != nil {
		return r.err
	}
	r.judge()
	for i := range r.open {
		n := r.open[i]
		if n == 0 {
			continue
		}
		v := &r.rec.Voices[n-1]
		v.Stop = r.tick
		if r.mix.voices[i].Clip == nil {
			why := "finished"
			if r.live[n-1].stopped {
				why = "stopped"
			}
			r.close(i, why)
		}
	}
	r.frame = end
	r.tick++
	return nil
}

// judge measures what each voice gave to the tick and what covered it.
func (r *Recorder) judge() {
	ch := r.mix.format.Channels
	var bands [MaxVoices][audioscan.CriticalBands]float64
	var sum, out [audioscan.CriticalBands]float64
	any := false
	for i := range r.tap.voices {
		if t := &r.tap.voices[i]; t.power > 0 {
			any = true
			bands[i] = r.bands.Critical(r.average(t.pcm, ch))
			for b, p := range bands[i] {
				sum[b] += p
			}
		}
	}
	if any {
		out = r.bands.Critical(r.average(r.pcm, ch))
	}
	for i, n := range r.open {
		if n == 0 {
			continue
		}
		v, h, t := &r.rec.Voices[n-1], &r.live[n-1], &r.tap.voices[i]
		if s := &r.mix.voices[i]; !r.mix.paused && s.Clip != nil && !s.active && !s.stopping {
			v.VirtualTicks++
		}
		power := t.power / float64(max(1, len(r.pcm)))
		if power > h.power {
			h.power = power
			v.Level = math.Round(10*max(audioscan.FloorDB, 10*math.Log10(power))) / 10
		}
		if power < audiblePower {
			continue
		}
		margin, best := math.Inf(-1), 0
		for b, p := range bands[i] {
			if p < power/100 {
				continue // too little of the sound to know it by
			}
			if d := 10 * math.Log10(p/max(sum[b]-p, p*1e-6)); d > margin {
				margin, best = d, b
			}
		}
		if math.IsInf(margin, -1) {
			continue // opposite channels, which the average cancels
		}
		if margin > h.margin {
			h.margin = margin
			shown := math.Round(10*min(margin, aloneMargin)) / 10
			v.Margin = &shown
			h.coveredBy = r.loudest(&bands, i, best)
		}
		switch {
		case margin < maskedUnder:
			h.covered = true
		case out[best] < presentShare*bands[i][best]:
			h.lost = true
		default:
			if v.HeardTicks++; v.HeardTick == nil {
				tick := r.tick
				v.HeardTick = &tick
				v.HeardSeconds = float64(r.frame+int64(t.first(ch))) / float64(r.mix.format.Rate)
			}
		}
	}
}

// loudest is the voice with the most power in a band, other than one slot.
func (r *Recorder) loudest(bands *[MaxVoices][audioscan.CriticalBands]float64, not, band int) (voice int) {
	var most float64
	for i, n := range r.open {
		if i != not && n != 0 && bands[i][band] > most {
			most, voice = bands[i][band], n
		}
	}
	return voice
}

func (r *Recorder) average(pcm []float32, ch int) []float32 {
	if ch == 1 {
		return pcm
	}
	r.mono = r.mono[:0]
	for i := 0; i+1 < len(pcm); i += 2 {
		r.mono = append(r.mono, .5*pcm[i]+.5*pcm[i+1])
	}
	return r.mono
}

// Recording returns what was recorded up to the last finished tick. The
// recorder may go on afterwards; the recording then keeps its voices and
// events, but its Mix grows.
func (r *Recorder) Recording() *audioscan.Recording {
	out := r.rec
	out.Events = append([]audioscan.Event(nil), r.rec.Events...)
	out.Voices = append([]audioscan.Voice(nil), r.rec.Voices...)
	for i := range out.Voices {
		v, h := &out.Voices[i], &r.live[i]
		if v.Verdict == audioscan.Refused {
			continue
		}
		switch {
		case v.HeardTicks > 0:
			v.Verdict = audioscan.Heard
		case h.lost:
			v.Verdict = audioscan.NotInMix
		case h.covered:
			v.Verdict, v.MaskedBy = audioscan.Masked, h.coveredBy
		case v.VirtualTicks > 0 && h.power < audiblePower:
			v.Verdict = audioscan.VoiceLimit
		default:
			v.Verdict = audioscan.TooQuiet
		}
	}
	out.Notes = []string{fmt.Sprintf("the mix bends samples over %.1f dBFS, so \"hot\" counts where its limiter worked", 20*math.Log10(limiterKnee))}
	if r.stream {
		out.Notes = append(out.Notes, fmt.Sprintf("streamed clips load in the background, so two runs can differ; the mixer ran out of data %d times", r.mix.Starvations()))
	}
	return &out
}

// tap keeps each voice's own part of a tick apart from the mix. It reads the
// difference a voice makes to its bus, so the mix keeps every bit.
type tap struct {
	before [blockFrames * 2]float32
	ch, at int
	gain   float32 // ducking of the music at the start of the block
	voices [MaxVoices]tapped
}

type tapped struct {
	pcm   []float32
	power float64
	bus   a.Bus
}

func (t *tap) reset(ch int) {
	t.ch, t.at = ch, 0
	for i := range t.voices {
		t.voices[i].pcm, t.voices[i].power = t.voices[i].pcm[:0], 0
	}
}

// take keeps what the voice in a slot added to out.
func (t *tap) take(slot int, out []float32, bus a.Bus) {
	v := &t.voices[slot]
	v.bus = bus
	for len(v.pcm) < t.at {
		v.pcm = append(v.pcm, 0)
	}
	for i, x := range out {
		v.pcm = append(v.pcm, x-t.before[i])
	}
}

// end applies the levels that come after the buses are summed.
func (t *tap) end(m *Mixer, duck []bool) {
	n := len(duck) * t.ch
	var music, master [blockFrames]float32
	g, level := t.gain, m.master
	for j, speaking := range duck {
		if speaking {
			g = .501187
		} else {
			g = min(1, g+.498813/(.2*float32(m.format.Rate)))
		}
		master[j] = float32(level.next())
		music[j] = g * master[j]
	}
	for i := range t.voices {
		v := &t.voices[i]
		if len(v.pcm) <= t.at {
			// Keep the parts of one tick aligned for a voice that has ended.
			for len(v.pcm) > 0 && len(v.pcm) < t.at+n {
				v.pcm = append(v.pcm, 0)
			}
			continue
		}
		for j := range v.pcm[t.at:] {
			g := master[j/t.ch]
			if v.bus == a.Music {
				g = music[j/t.ch]
			}
			x := v.pcm[t.at+j] * g
			v.pcm[t.at+j] = x
			v.power += float64(x) * float64(x)
		}
	}
	t.at += n
}

// first is the first frame a person could hear.
func (t *tapped) first(ch int) int {
	for i, x := range t.pcm {
		if x > audibleLevel || x < -audibleLevel {
			return i / ch
		}
	}
	return 0
}
