package audioscan

import (
	"math"
	"math/rand/v2"
	"reflect"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// clip builds a mono clip of a second or so from a function of time.
func clip(rate int, seconds float64, f func(t float64) float64) *audio.Clip {
	c := &audio.Clip{Format: audio.Format{Rate: rate, Channels: 1}, PCM: make([]float32, int(seconds*float64(rate)))}
	for i := range c.PCM {
		c.PCM[i] = float32(f(float64(i) / float64(rate)))
	}
	return c
}

func scan(t *testing.T, c *audio.Clip) Facts {
	t.Helper()
	f, err := ScanClip(c, 60, View{})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func near(x, want, by float64) bool { return math.Abs(x-want) <= by }

func TestSine(t *testing.T) {
	for _, rate := range []int{22050, 44100, 48000} {
		for _, hz := range []float64{440, 1000, 5000} {
			f := scan(t, clip(rate, 2, func(t float64) float64 { return .5 * math.Sin(2*math.Pi*hz*t) }))
			// A sine lies 3.01 dB under its peak.
			if !near(f.RMS, -9.03, .1) || !near(f.Peak, -6.02, .1) || !near(f.ToneHz, hz, 8) || f.SilentShare != 0 || f.Seconds != 2 {
				t.Errorf("%g Hz at %d: %+v", hz, rate, f)
			}
			if len(f.Onsets) != 1 || f.Onsets[0].Tick != 0 || f.Hot.Samples != 0 || f.Tempo != nil || f.LUFS == nil {
				t.Errorf("%g Hz at %d: onsets %v hot %v tempo %v lufs %v", hz, rate, f.Onsets, f.Hot, f.Tempo, f.LUFS)
			}
			band := f.Bands.Mid
			if hz > 2000 {
				band = f.Bands.High
			}
			if !near(band, f.RMS, .2) || f.Bands.Low > -30 || f.Bands.Air > -40 {
				t.Errorf("%g Hz at %d: bands %+v", hz, rate, f.Bands)
			}
			if len(f.Timeline) != 30 || f.Timeline[29].Tick != 116 {
				t.Errorf("timeline: %d rows, last %+v", len(f.Timeline), f.Timeline[len(f.Timeline)-1])
			}
		}
	}
}

func TestSilence(t *testing.T) {
	f := scan(t, clip(48000, 1, func(float64) float64 { return 0 }))
	if f.RMS != FloorDB || f.Peak != FloorDB || f.SilentShare != 1 || f.LUFS != nil || f.ToneHz != 0 || len(f.Onsets) != 0 {
		t.Errorf("%+v", f)
	}
	if !reflect.DeepEqual(f.Silences, []Span{{0, 59}}) {
		t.Errorf("silences %v", f.Silences)
	}
}

func TestClick(t *testing.T) {
	// One sample in silence, and one inside a louder steady hum.
	for _, hum := range []float64{0, .3} {
		c := clip(48000, 2, func(t float64) float64 { return hum * math.Sin(2*math.Pi*100*t) })
		c.PCM[60000] += .5 // 1.25 s
		f := scan(t, c)
		last := f.Onsets[len(f.Onsets)-1]
		if last.Tick != 75 || !near(last.Seconds, 1.25, .005) {
			t.Errorf("hum %g: onsets %v", hum, f.Onsets)
		}
		if want := 1; hum == 0 && len(f.Onsets) != want || hum > 0 && len(f.Onsets) != 2 {
			t.Errorf("hum %g: onsets %v", hum, f.Onsets)
		}
	}
}

func TestClipped(t *testing.T) {
	loud := scan(t, clip(48000, 1, func(t float64) float64 { return max(-1, min(1, 2*math.Sin(2*math.Pi*440*t))) }))
	if loud.Hot.FlatRuns < 870 || loud.Hot.Samples < 30000 || loud.Hot.First == nil || *loud.Hot.First != 0 {
		t.Errorf("clipped: %+v", loud.Hot)
	}
	if full := scan(t, clip(48000, 1, func(t float64) float64 { return math.Sin(2 * math.Pi * 440 * t) })); full.Hot.FlatRuns != 0 {
		t.Errorf("a clean full-scale sine: %+v", full.Hot)
	}
}

func TestTempo(t *testing.T) {
	beat := func(at func(i int) float64) *audio.Clip {
		c := clip(48000, 12, func(float64) float64 { return 0 })
		for i := range 23 {
			start := int(at(i) * 48000)
			for j := range 2000 {
				c.PCM[start+j] = float32(.5 * math.Exp(-float64(j)/300) * math.Sin(float64(j)/5))
			}
		}
		return c
	}
	f := scan(t, beat(func(i int) float64 { return .5 * float64(i) }))
	if f.Tempo == nil || !near(f.Tempo.BPM, 120, 1) || f.Tempo.Regular != 1 {
		t.Errorf("120 BPM: %+v from %v", f.Tempo, f.Onsets)
	}
	r := rand.New(rand.NewPCG(1, 2))
	if f := scan(t, beat(func(i int) float64 { return .5*float64(i) + .35*r.Float64() })); f.Tempo != nil {
		t.Errorf("irregular hits have a tempo: %+v", f.Tempo)
	}
}

// The size of the blocks a scanner gets must not change what it measures.
func TestBlocksDoNotMatter(t *testing.T) {
	f := audio.Format{Rate: 44100, Channels: 2}
	r := rand.New(rand.NewPCG(3, 4))
	pcm := make([]float32, 2*44100)
	for i := range pcm {
		pcm[i] = (r.Float32() - .5) * float32(i/20000)
	}
	var want Facts
	for i, size := range []int{len(pcm), 2, 254, 1470, 9000} {
		s, err := NewScanner(f, 60, 0)
		if err != nil {
			t.Fatal(err)
		}
		for at := 0; at < len(pcm); at += size {
			if err := s.Add(pcm[at:min(at+size, len(pcm))]); err != nil {
				t.Fatal(err)
			}
		}
		got, err := s.Facts(7, View{})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			want = got
		} else if !reflect.DeepEqual(got, want) {
			t.Errorf("blocks of %d: %+v, want %+v", size, got, want)
		}
	}
}

func TestView(t *testing.T) {
	c := clip(48000, 2, func(t float64) float64 { return .5 * math.Sin(2*math.Pi*440*t) })
	clear(c.PCM[48000:])
	f, err := ScanClip(c, 60, View{From: 60, To: 89, Buckets: 3})
	if err != nil || f.RMS != FloorDB || f.Seconds != .5 || len(f.Timeline) != 3 || f.Timeline[1].Tick != 70 || len(f.Silences) != 1 {
		t.Errorf("%+v, %v", f, err)
	}
	for _, bad := range []View{{From: 9, To: 3}, {Rows: -1}, {Rows: 1001}, {Buckets: 5000}, {From: 500}} {
		if _, err := ScanClip(c, 60, bad); err == nil {
			t.Errorf("%+v was accepted", bad)
		}
	}
	for _, bad := range []*audio.Clip{nil, {}, {Format: audio.Format{Rate: 48000, Channels: 2}, PCM: make([]float32, 3)}, {Format: audio.Format{Rate: 1, Channels: 1}, PCM: make([]float32, 3)}} {
		if _, err := ScanClip(bad, 60, View{}); err == nil {
			t.Errorf("clip %+v was accepted", bad)
		}
	}
}

func TestMatch(t *testing.T) {
	door, cat := uuid.UUID{1}, uuid.UUID{2}
	tick := func(n uint64) *uint64 { return &n }
	r := Recording{TickRate: 60, First: 1, Events: []Event{
		{Tick: 10, Name: "open", Entity: door},
		{Tick: 10, Name: "meow", Entity: cat},
		{Tick: 50, Name: "open", Entity: door, Clip: "door"},
		{Tick: 90, Name: "score"},
		{Tick: 200, Name: "open", Entity: door},
	}, Voices: []Voice{
		{Voice: 1, Clip: "hum", Start: 1, Verdict: Heard},
		{Voice: 2, Clip: "door", Entity: door, Start: 12, Verdict: Heard, HeardTick: tick(13), HeardSeconds: .2},
		{Voice: 3, Clip: "creak", Entity: door, Start: 14, Verdict: Heard},
		{Voice: 4, Clip: "creak", Entity: door, Start: 50, Verdict: Heard},
		{Voice: 5, Clip: "door", Entity: door, Start: 51, Verdict: Masked},
		{Voice: 6, Clip: "ding", Start: 88, Verdict: Heard},
		{Voice: 7, Clip: "door", Entity: door, Start: 230, Verdict: Heard},
	}}
	got := r.Match()
	type row struct {
		verdict, by string
		voice       int
	}
	for i, want := range []row{{Heard, ByEntity, 2}, {NoSound, "", 0}, {Masked, ByClip, 5}, {Heard, ByTime, 6}, {NoSound, "", 0}} {
		if e := got[i]; (row{e.Verdict, e.By, e.Voice}) != want {
			t.Errorf("event %d: %+v, want %+v", i, e, want)
		}
	}
	if e := got[0]; *e.StartLate != 2 || !near(*e.HeardLate, 50, .1) || !reflect.DeepEqual(e.Also, []int{3}) {
		t.Errorf("first event: %+v", e)
	}
	if e := got[3]; *e.StartLate != -2 {
		t.Errorf("an early sound: %+v", e)
	}
}

// Of repeated events, such as steps, one without a sound is reported as such
// and does not take the sound of the next. A steady delay moves no match.
func TestMatchRepeated(t *testing.T) {
	me := uuid.UUID{1}
	for _, clip := range []string{"step", ""} {
		for _, entity := range []uuid.UUID{me, {}} {
			for _, tc := range []struct{ apart, late, missing int }{
				{12, 0, 0}, {12, 0, 3}, {12, 0, 5}, {12, 3, 0}, {6, 4, 2}, {6, 4, 9}, {12, -2, 9}, {6, -1, 0}, {1, 0, 2},
			} {
				r := Recording{TickRate: 60, First: 1}
				for i := range 6 {
					at := uint64(10 + tc.apart*i)
					r.Events = append(r.Events, Event{Tick: at, Name: "step", Entity: me, Clip: clip})
					if i != tc.missing {
						r.Voices = append(r.Voices, Voice{Voice: i + 1, Clip: "step", Entity: entity, Start: at + uint64(tc.late), Verdict: Heard})
					}
				}
				for i, e := range r.Match() {
					if i == tc.missing {
						if e.Verdict != NoSound {
							t.Errorf("%+v, clip %q: step %d took voice %d", tc, clip, i, e.Voice)
						}
					} else if e.Voice != i+1 || *e.StartLate != int64(tc.late) {
						t.Errorf("%+v, clip %q: step %d has voice %d", tc, clip, i, e.Voice)
					}
				}
			}
		}
	}
}
