package mixer

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"testing"
	"uuid"

	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio/audioscan"
)

func toneClip(name string, hz, gain, delay, seconds float64) *a.Clip {
	c := &a.Clip{Name: name, Format: a.Format{Rate: 48000, Channels: 1}, PCM: make([]float32, int((delay+seconds)*48000))}
	for i := int(delay * 48000); i < len(c.PCM); i++ {
		c.PCM[i] = float32(gain * math.Sin(2*math.Pi*hz*float64(i)/48000))
	}
	return c
}

func loop(c *a.Clip) *a.Clip { c.LoopEnd = len(c.PCM); return c }

// record runs a game of 120 ticks from tick 1.
func record(t *testing.T, m *Mixer, game func(r *Recorder, tick uint64)) *audioscan.Recording {
	t.Helper()
	r, err := NewRecorder(m, 60, 1)
	if err != nil {
		t.Fatal(err)
	}
	for tick := uint64(1); tick <= 120; tick++ {
		game(r, tick)
		if err := r.EndTick(); err != nil {
			t.Fatal(err)
		}
	}
	return r.Recording()
}

func playing(id uint32, s a.Sound) a.Command { return a.Command{Kind: a.Play, ID: id, Sound: s} }

func TestRecorderDelayedSound(t *testing.T) {
	door := uuid.UUID{7}
	rec := record(t, New(stereo, 8), func(r *Recorder, tick uint64) {
		switch tick {
		case 30:
			r.Event(audioscan.Event{Tick: 30, Name: "open", Entity: door, Clip: "door"})
		case 33: // three ticks late, and the clip has 100 ms of silence in front
			r.Submit(playing(1, a.Sound{Clip: toneClip("door", 440, .5, .1, .3), Gain: 1, Bus: a.SFX, Entity: door}))
		case 100:
			r.Event(audioscan.Event{Tick: 100, Name: "open", Entity: door})
		}
	})
	e := rec.Match()
	if e[0].Verdict != audioscan.Heard || e[0].By != audioscan.ByClip || *e[0].StartLate != 3 || math.Abs(*e[0].HeardLate-150) > 1 {
		t.Errorf("the late event: %+v", e[0])
	}
	if e[1].Verdict != audioscan.NoSound {
		t.Errorf("the silent event: %+v", e[1])
	}
	v := rec.Voices[0]
	if v.End != "finished" || v.Start != 33 || v.Stop != 56 || *v.HeardTick != 39 || *v.Margin != aloneMargin || math.Abs(v.Level+9) > .2 {
		t.Errorf("voice %+v", v)
	}
	// The signal says the same as the mixer.
	rep, err := rec.Report(audioscan.View{})
	if err != nil {
		t.Fatal(err)
	}
	if on := rep.Mix.Onsets; len(on) != 1 || on[0].Tick != 39 && on[0].Tick != 38 {
		t.Errorf("onsets %+v", on)
	}
}

func TestRecorderVerdicts(t *testing.T) {
	quiet := func(s a.Sound) a.Sound { s.Gain = 1; s.Bus = a.SFX; return s }
	for _, tt := range []struct {
		name string
		mix  func() *Mixer
		game []a.Command // at tick 10, and effects at tick 1
		want string      // of the last voice
		by   int
	}{
		{"alone", nil, []a.Command{playing(1, quiet(a.Sound{Clip: toneClip("a", 440, .3, 0, .5)}))}, audioscan.Heard, 0},
		{"covered", nil, []a.Command{playing(1, quiet(a.Sound{Clip: toneClip("loud", 440, .5, 0, 1)})),
			playing(2, quiet(a.Sound{Clip: toneClip("soft", 450, .05, 0, .5)}))}, audioscan.Masked, 1},
		{"another band", nil, []a.Command{playing(1, quiet(a.Sound{Clip: toneClip("loud", 440, .5, 0, 1)})),
			playing(2, quiet(a.Sound{Clip: toneClip("soft", 6000, .05, 0, .5)}))}, audioscan.Heard, 0},
		{"far", nil, []a.Command{playing(1, quiet(a.Sound{Clip: toneClip("a", 440, .3, 0, .5), Spatial: true, Near: 1, Far: 10,
			Pose: a.Pose{Position: [3]float32{0, 0, -12}}}))}, audioscan.TooQuiet, 0},
		{"no voice left", func() *Mixer { return New(stereo, 1) }, []a.Command{
			playing(1, quiet(a.Sound{Clip: toneClip("a", 440, .3, 0, 1), Priority: 1})),
			playing(2, quiet(a.Sound{Clip: toneClip("b", 3000, .3, 0, .5)}))}, audioscan.VoiceLimit, 0},
		{"filtered out", nil, []a.Command{
			{Kind: a.SetChain, Bus: a.SFX, Chain: a.Chain{{Kind: a.LowPass, Frequency: 100}}},
			playing(1, quiet(a.Sound{Clip: toneClip("a", 8000, .3, 0, .5)}))}, audioscan.NotInMix, 0},
		{"muted", nil, []a.Command{{Kind: a.Levels, Gains: [a.Buses]float32{0, 1, 1, 1, 1}},
			playing(1, quiet(a.Sound{Clip: toneClip("a", 440, .3, 0, .5)}))}, audioscan.TooQuiet, 0},
		{"refused", nil, []a.Command{playing(1, quiet(a.Sound{Clip: &a.Clip{Name: "empty"}}))}, audioscan.Refused, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := New(stereo, 8)
			if tt.mix != nil {
				m = tt.mix()
			}
			rec := record(t, m, func(r *Recorder, tick uint64) {
				for i := range tt.game {
					if tick == 10 || tick == 1 && tt.game[i].Kind == a.SetChain {
						r.Submit(tt.game[i])
					}
				}
			})
			if v := rec.Voices[len(rec.Voices)-1]; v.Verdict != tt.want || v.MaskedBy != tt.by {
				t.Errorf("%+v, want %s by %d", v, tt.want, tt.by)
			}
		})
	}
}

func TestRecorderEnds(t *testing.T) {
	hum := loop(toneClip("hum", 200, .2, 0, 1))
	rec := record(t, New(stereo, 8), func(r *Recorder, tick uint64) {
		switch tick {
		case 1:
			r.Submit(playing(1, a.Sound{Clip: hum, Gain: 1, Bus: a.Music}))
			r.Submit(playing(2, a.Sound{Clip: hum, Gain: 1, Bus: a.SFX}))
			r.Submit(playing(3, a.Sound{Clip: toneClip("short", 900, .2, 0, .25), Gain: 1, Bus: a.SFX}))
		case 20:
			r.Submit(playing(2, a.Sound{Clip: hum, Gain: 1, Bus: a.SFX}))
		case 50:
			r.Submit(a.Command{Kind: a.Stop, ID: 2, Sound: a.Sound{FadeOut: .1}})
		}
	})
	for i, want := range []struct {
		end  string
		stop uint64
	}{{"playing", 120}, {"replaced", 19}, {"finished", 15}, {"stopped", 55}} {
		if v := rec.Voices[i]; v.End != want.end || v.Stop < want.stop || v.Stop > want.stop+1 {
			t.Errorf("voice %d: %+v, want %+v", i+1, v, want)
		}
	}
}

// busy submits the same random game to any output.
func busy(out a.Output, tick uint64, r *rand.Rand, clips []*a.Clip) {
	for range r.IntN(3) {
		c := a.Command{Kind: a.Kind(r.IntN(3)), ID: uint32(r.IntN(12)), Tick: tick}
		c.Sound = a.Sound{Clip: clips[r.IntN(len(clips))], Bus: a.Music + a.Bus(r.IntN(4)), Gain: r.Float32(), Spatial: r.IntN(2) == 0, Near: 1, Far: 20,
			Speed: .5 + r.Float32(), Send: r.Float32()}
		c.Sound.Pose.Position = [3]float32{r.Float32() * 9, 0, r.Float32() * 9}
		out.Submit(c)
	}
	if tick == 20 {
		out.Submit(a.Command{Kind: a.SetChain, Bus: a.SFX, Chain: a.Chain{{Kind: a.LowPass, Frequency: 3000}}})
		out.Submit(a.Command{Kind: a.SetReverb, Room: 0, Reverb: a.Reverb{Decay: 1, Wet: .5}})
	}
}

// Listening must not change a bit of the mix, and two runs must agree.
func TestRecorderIsExactAndDeterministic(t *testing.T) {
	clips := []*a.Clip{toneClip("a", 300, .5, 0, .3), loop(toneClip("b", 900, .4, 0, .5)), toneClip("c", 4000, .6, .02, .2)}
	for _, mode := range []string{"plain", "stereo", "headphones"} {
		fresh := func() *Mixer {
			if mode == "plain" {
				return New(stereo, 4)
			}
			m, err := NewSpatial(48000, 4, mode)
			if err != nil {
				t.Fatal(err)
			}
			return m
		}
		var reports [2]string
		for run := range reports {
			rec, err := NewRecorder(fresh(), 60, 1)
			if err != nil {
				t.Fatal(err)
			}
			bare := fresh()
			r, s := rand.New(rand.NewPCG(5, 6)), rand.New(rand.NewPCG(5, 6))
			want := make([]float32, 1600)
			for tick := uint64(1); tick <= 180; tick++ {
				busy(rec, tick, r, clips)
				busy(bare, tick, s, clips)
				if err := rec.EndTick(); err != nil {
					t.Fatal(err)
				}
				bare.Render(want)
				for i, x := range rec.pcm {
					if !same(x, want[i]) {
						t.Fatalf("%s: tick %d sample %d: %g with a recorder, %g without", mode, tick, i, x, want[i])
					}
				}
			}
			rep, err := rec.Recording().Report(audioscan.View{Rows: 1000})
			if err != nil {
				t.Fatal(err)
			}
			b, err := json.Marshal(rep)
			if err != nil {
				t.Fatal(err)
			}
			reports[run] = string(b)
		}
		if reports[0] != reports[1] {
			t.Errorf("%s: two runs differ", mode)
		}
	}
}

func TestRecorderNeedsFreshMixer(t *testing.T) {
	used := New(stereo, 1)
	used.Render(make([]float32, 64))
	wide, err := NewSpatial(48000, 1, "5.1")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []*Mixer{nil, used, wide} {
		if _, err := NewRecorder(m, 60, 0); err == nil {
			t.Error("accepted")
		}
	}
	if _, err := NewRecorder(New(stereo, 1), 0, 0); err == nil {
		t.Error("accepted a tick rate of zero")
	}
}

// BenchmarkRecorder is one second of a game with 32 voices.
func BenchmarkRecorder(b *testing.B) {
	r, err := NewRecorder(New(stereo, 32), 60, 1)
	if err != nil {
		b.Fatal(err)
	}
	for i := range 32 {
		r.Submit(playing(uint32(i), a.Sound{Clip: loop(toneClip("t", 100*float64(i+1), .02, 0, 1)), Gain: 1, Bus: a.SFX}))
	}
	for b.Loop() {
		for range 60 {
			if err := r.EndTick(); err != nil {
				b.Fatal(err)
			}
		}
	}
}
