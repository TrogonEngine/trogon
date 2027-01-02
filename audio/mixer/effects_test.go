package mixer

import (
	"fmt"
	"math"
	"math/cmplx"
	"math/rand/v2"
	"testing"

	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// newInsert runs one effect by itself, already faded in.
func newInsert(e a.Effect, rate, ch int) *insert {
	s := &insert{width: ch, line: newLine(rate, ch), window: newWindow(rate, ch)}
	s.set(e, rate)
	s.mix.aim(1, 0)
	return s
}

func sine(hz, amp float64, rate, frames int) []float32 {
	x := make([]float32, frames)
	for i := range x {
		x[i] = float32(amp * math.Sin(2*math.Pi*hz*float64(i)/float64(rate)))
	}
	return x
}

func constant(v float32, frames int) []float32 {
	x := make([]float32, frames)
	for i := range x {
		x[i] = v
	}
	return x
}

// cookbook evaluates the transfer function of the RBJ biquads, which are
// derived independently of the state-variable form the mixer runs.
func cookbook(e a.Effect, rate, hz float64) float64 {
	w0 := 2 * math.Pi * float64(e.Frequency) / rate
	cos, alpha := math.Cos(w0), math.Sin(w0)/(2*float64(e.Q))
	A := math.Pow(10, float64(e.Gain)/40)
	r := 2 * math.Sqrt(A) * alpha
	var b, d [3]float64
	switch e.Kind {
	case a.LowPass:
		b, d = [3]float64{(1 - cos) / 2, 1 - cos, (1 - cos) / 2}, [3]float64{1 + alpha, -2 * cos, 1 - alpha}
	case a.HighPass:
		b, d = [3]float64{(1 + cos) / 2, -1 - cos, (1 + cos) / 2}, [3]float64{1 + alpha, -2 * cos, 1 - alpha}
	case a.BandPass:
		b, d = [3]float64{alpha, 0, -alpha}, [3]float64{1 + alpha, -2 * cos, 1 - alpha}
	case a.Peaking:
		b, d = [3]float64{1 + alpha*A, -2 * cos, 1 - alpha*A}, [3]float64{1 + alpha/A, -2 * cos, 1 - alpha/A}
	case a.LowShelf:
		b = [3]float64{A * (A + 1 - (A-1)*cos + r), 2 * A * (A - 1 - (A+1)*cos), A * (A + 1 - (A-1)*cos - r)}
		d = [3]float64{A + 1 + (A-1)*cos + r, -2 * (A - 1 + (A+1)*cos), A + 1 + (A-1)*cos - r}
	case a.HighShelf:
		b = [3]float64{A * (A + 1 + (A-1)*cos + r), -2 * A * (A - 1 + (A+1)*cos), A * (A + 1 + (A-1)*cos - r)}
		d = [3]float64{A + 1 - (A-1)*cos + r, 2 * (A - 1 - (A+1)*cos), A + 1 - (A-1)*cos - r}
	}
	z := cmplx.Exp(complex(0, -2*math.Pi*hz/rate))
	at := func(c [3]float64) complex128 {
		return complex(c[0], 0) + complex(c[1], 0)*z + complex(c[2], 0)*z*z
	}
	return cmplx.Abs(at(b) / at(d))
}

func TestFilterResponse(t *testing.T) {
	for _, rate := range []int{16000, 44100, 96000} {
		for kind := a.LowPass; kind <= a.HighShelf; kind++ {
			for _, e := range []a.Effect{
				{Frequency: 120, Q: .7071, Gain: 9},
				{Frequency: 1000, Q: 4, Gain: -12},
				{Frequency: 6000, Q: .4, Gain: 3},
			} {
				e.Kind = kind
				h := make([]float32, 2*rate)
				h[0] = 1
				newInsert(e, rate, 1).run(h, 1, nil)
				for _, hz := range []float64{50, 120, 500, 1000, 3000, 6000, 7500} {
					var sum complex128
					step := cmplx.Exp(complex(0, -2*math.Pi*hz/float64(rate)))
					phase := complex(1, 0)
					for _, v := range h {
						sum += complex(float64(v), 0) * phase
						phase *= step
					}
					// Compare amplitudes, so that a notch does not turn
					// float32 rounding into decibels.
					got, want := cmplx.Abs(sum), cookbook(e, float64(rate), hz)
					if math.Abs(got-want) > 1e-3*max(1, want) {
						t.Errorf("%d Hz kind %d %+v at %g Hz: gain %.5f, want %.5f", rate, kind, e, hz, got, want)
					}
				}
			}
		}
	}
}

func TestEffectParametersAreClamped(t *testing.T) {
	huge := float32(math.MaxFloat32)
	for _, rate := range []int{8000, 48000} {
		for _, x := range []float32{-huge, huge, 0} {
			e := clampEffect(a.Effect{Frequency: x, Q: x, Gain: x, Threshold: x, Ratio: x, Knee: x, Attack: x, Release: x, Time: x, Feedback: x, Damping: x, Wet: x}, rate)
			if e.Frequency < 10 || e.Frequency >= float32(rate)/2 || e.Q < .1 || e.Q > 30 || e.Ratio < 1 || e.Attack <= 0 || e.Release <= 0 ||
				e.Feedback*e.Feedback >= 1 || e.Time < 0 || e.Time > a.MaxDelay {
				t.Fatalf("%g: %+v", x, e)
			}
		}
	}
	// The extremes of every kind stay finite on full-scale noise.
	r := rand.New(rand.NewPCG(3, 4))
	for kind := a.LowPass; kind < a.EffectKinds; kind++ {
		for _, x := range []float32{-huge, 0, huge} {
			s := newInsert(a.Effect{Kind: kind, Frequency: x, Q: huge, Gain: huge, Threshold: x, Ratio: huge, Feedback: huge, Wet: 1, Time: x}, 8000, 2)
			b := make([]float32, 16000)
			for i := range b {
				b[i] = 2*r.Float32() - 1
			}
			s.run(b, 2, nil)
			for _, v := range b {
				if !finiteSample(v) {
					t.Fatal("not finite", kind, x)
				}
			}
		}
	}
}

func TestCompressorStaticCurve(t *testing.T) {
	const rate = 48000
	for _, tc := range []struct{ threshold, ratio, knee, makeup float64 }{
		{-20, 4, 0, 0}, {-20, 4, 12, 6}, {-30, 100, 6, 0}, {-10, 1, 0, 3}, {-24, 2, 40, 0},
	} {
		for in := -60.; in <= 0; in += 5 {
			s := newInsert(a.Effect{
				Kind: a.Compressor, Threshold: float32(tc.threshold), Ratio: float32(tc.ratio), Knee: float32(tc.knee),
				Gain: float32(tc.makeup), Attack: .001, Release: .01,
			}, rate, 2)
			x := constant(float32(decibels(in)), rate)
			s.run(x, 2, nil)
			// The textbook curve: unity, a parabola inside the knee, 1/ratio.
			want, over := in, in-tc.threshold
			if 2*over >= tc.knee {
				want = tc.threshold + over/tc.ratio
			} else if 2*over > -tc.knee {
				want = in + (1/tc.ratio-1)*(over+tc.knee/2)*(over+tc.knee/2)/(2*tc.knee)
			}
			want += tc.makeup
			if got := 20 * math.Log10(float64(x[len(x)-1])); math.Abs(got-want) > .01 {
				t.Errorf("%+v: %g dB in, %.3f dB out, want %.3f", tc, in, got, want)
			}
		}
	}
}

func TestCompressorTiming(t *testing.T) {
	const rate = 48000
	for _, tc := range []struct{ attack, release float64 }{{.01, .2}, {.1, 1}, {.001, .05}} {
		s := newInsert(a.Effect{Kind: a.Compressor, Threshold: -40, Ratio: 2, Attack: float32(tc.attack), Release: float32(tc.release)}, rate, 1)
		// 0 dBFS is reduced by 20 dB, 63% of it after one attack time.
		loud := constant(1, int(10*tc.attack*rate))
		s.run(loud, 1, nil)
		cross := func(x []float32, level, db float64, falling bool) float64 {
			for i, v := range x {
				if now := 20 * math.Log10(float64(v)/level); falling && now <= db || !falling && now >= db {
					return float64(i) / rate
				}
			}
			return math.Inf(1)
		}
		if got := cross(loud, 1, -20*(1-1/math.E), true); math.Abs(got-tc.attack) > .05*tc.attack {
			t.Errorf("attack %gs, want %gs", got, tc.attack)
		}
		// Below the threshold the reduction recovers by 63% after a release.
		// The attack smooths the knee of that curve, so allow for its delay.
		soft := constant(.001, int(10*tc.release*rate))
		s.run(soft, 1, nil)
		if got := cross(soft, .001, -20/math.E, false); got < .98*tc.release || got > 1.05*tc.release+1.2*tc.attack {
			t.Errorf("release %gs, want %gs", got, tc.release)
		}
	}
}

func TestSideChainDucking(t *testing.T) {
	m := New(stereo, 4)
	b := make([]float32, 9600)
	music := play(1, a.Music, tone(0))
	music.Sound.Gain = .4
	m.Submit(music)
	m.Submit(a.Command{Kind: a.SetChain, Bus: a.Music, Chain: a.Chain{{Kind: a.Compressor, SideChain: a.SFX, Threshold: -40, Ratio: 4, Attack: .005, Release: .1}}})
	m.Render(b)
	if base := b[len(b)-1]; math.Abs(float64(base)-.1) > 1e-6 {
		t.Fatal("ducked by itself", base)
	}
	// An insert that silences SFX must not change what the detector hears.
	m.Submit(a.Command{Kind: a.SetChain, Bus: a.SFX, Chain: a.Chain{{Kind: a.HighPass, Frequency: 5000}}})
	m.Submit(play(2, a.SFX, tone(0)))
	m.Render(b)
	m.Render(b)
	// .25 is -12.04 dBFS: 27.96 dB over the threshold, cut to a quarter.
	want := .1 * decibels(-(40+20*math.Log10(.25))*.75)
	if got := float64(b[len(b)-1]); math.Abs(got-want) > 1e-4 {
		t.Fatalf("music at %g under SFX, want %g", got, want)
	}
	m.Submit(a.Command{Kind: a.Stop, ID: 2})
	for range 15 {
		m.Render(b)
	}
	if got := b[len(b)-1]; math.Abs(float64(got)-.1) > 1e-4 {
		t.Fatal("no recovery", got)
	}
}

func TestLimiterCeiling(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	signals := map[string]func(i int) float64{
		"noise":     func(int) float64 { return 8 * (2*r.Float64() - 1) },
		"impulses":  func(i int) float64 { return map[bool]float64{true: 100, false: .1}[r.IntN(200) == 0] },
		"nyquist":   func(i int) float64 { return 4 * float64(1-2*(i&1)) },
		"steps":     func(i int) float64 { return float64(1 + i/37%9*(1-2*(i/500&1))) },
		"growing":   func(i int) float64 { return math.Exp(float64(i%4000)/400) * math.Sin(float64(i)) },
		"one frame": func(i int) float64 { return map[bool]float64{true: loudest, false: 0}[i%73 == 0] },
	}
	for name, f := range signals {
		for _, ch := range []int{1, 2, 12} {
			for _, rate := range []int{8000, 48000} {
				for _, db := range []float32{0, -1, -18} {
					s := newInsert(a.Effect{Kind: a.Limiter, Threshold: db, Release: .05}, rate, ch)
					x := make([]float32, ch*20000)
					for i := range x {
						x[i] = float32(f(i/ch)) * (1 - .5*float32(i%ch)/float32(ch))
					}
					warm := lookAhead(rate) * ch
					s.run(x, ch, nil)
					ceiling := decibels(float64(db)) * (1 + 1e-6)
					var top float64
					for _, v := range x[warm:] {
						top = max(top, math.Abs(float64(v)))
					}
					if top > ceiling || top < .5*ceiling && name != "impulses" && name != "one frame" {
						t.Errorf("%s, %d channels at %d Hz: peak %g under a ceiling of %g", name, ch, rate, top, ceiling)
					}
				}
			}
		}
	}
}

// The clamp behind the limiter's gain only trims rounding: the gain by itself
// is already down when a peak leaves the window.
func TestLimiterGainArrivesInTime(t *testing.T) {
	r := rand.New(rand.NewPCG(15, 16))
	for _, rate := range []int{8000, 11025} {
		w := newWindow(rate, 1)
		var need []float64
		for i := range 20000 {
			x := 1.
			if r.IntN(30) == 0 {
				x = r.Float64()
			}
			need = append(need, x)
			got := w.next(x, .1)
			if late := i - len(w.gains) + 1; late >= 0 && got > need[late] {
				t.Fatalf("gain %g on the frame that needs %g", got, need[late])
			}
		}
	}
}

// Below the ceiling a limiter is a pure delay, and after a peak it returns
// to one at its release speed.
func TestLimiterTransparency(t *testing.T) {
	const rate = 48000
	s := newInsert(a.Effect{Kind: a.Limiter, Threshold: -6, Release: .1}, rate, 1)
	dry := sine(300, .4, rate, rate)
	x := append([]float32(nil), dry...)
	s.run(x, 1, nil)
	late := lookAhead(rate) - 1
	for i := late + 1; i < len(x); i++ {
		if math.Abs(float64(x[i]-dry[i-late])) > 1e-9 {
			t.Fatal("changed a quiet signal at", i, x[i], dry[i-late])
		}
	}
	s.run(constant(10, 4800), 1, nil)
	x = constant(.1, rate)
	s.run(x, 1, nil)
	hit := decibels(-6) / 10
	want := 1 - (1-hit)/math.E
	if got := float64(x[2*late+int(.1*rate)-late/2]) / .1; math.Abs(got-want) > .02 {
		t.Fatalf("gain %.3f one release after a peak, want %.3f", got, want)
	}
}

// Full scale on every bus used to be bent by the soft clipper. With a limiter
// the sum keeps its shape under the ceiling.
func TestMasterLimiterInALoudScene(t *testing.T) {
	m := New(stereo, 32)
	m.Submit(a.Command{Kind: a.SetChain, Bus: a.Master, Chain: a.Chain{{Kind: a.Limiter, Threshold: -1, Release: 1}}})
	for i := range 32 {
		c := play(uint32(i), a.SFX, tone(100))
		c.Sound.Gain = .5
		m.Submit(c)
	}
	b := make([]float32, 2*48000)
	m.Render(b)
	m.Render(b)
	var top float64
	for _, v := range b {
		top = max(top, math.Abs(float64(v)))
	}
	if want := decibels(-1); top > want+1e-6 || top < .99*want {
		t.Fatal("peak", top)
	}
	// A 100 Hz cosine stays one: its third harmonic is far below.
	mono := make([]float32, len(b)/2)
	for i := range mono {
		mono[i] = b[2*i]
	}
	if d := amplitude(mono, 300, 48000) / amplitude(mono, 100, 48000); d > .01 {
		t.Fatalf("%.1f%% third harmonic", 100*d)
	}
}

// amplitude correlates with one frequency; use whole periods.
func amplitude(x []float32, hz float64, rate int) float64 {
	var s, c float64
	for i, v := range x {
		sin, cos := math.Sincos(2 * math.Pi * hz * float64(i) / float64(rate))
		s += float64(v) * sin
		c += float64(v) * cos
	}
	return 2 * math.Hypot(s, c) / float64(len(x))
}

func TestDelayEchoes(t *testing.T) {
	const rate = 48000
	for _, ch := range []int{1, 2, 6} {
		s := newInsert(a.Effect{Kind: a.Delay, Time: .05, Feedback: -.5, Wet: .8}, rate, ch)
		x := make([]float32, ch*rate/2)
		x[0] = 1
		s.run(x, ch, nil)
		for i := range len(x) / ch {
			want := 0.
			if i == 0 {
				want = 1
			} else if i%2400 == 0 {
				want = .8 * math.Pow(-.5, float64(i/2400-1))
			}
			if math.Abs(float64(x[i*ch])-want) > 1e-6 {
				t.Fatalf("frame %d: %g, want %g", i, x[i*ch], want)
			}
			for _, v := range x[i*ch+1 : (i+1)*ch] {
				if v != 0 {
					t.Fatal("echo crossed channels")
				}
			}
		}
	}
	// Damping takes the top off each echo and leaves its steady level.
	s := newInsert(a.Effect{Kind: a.Delay, Time: .02, Damping: .7, Wet: 1}, rate, 1)
	low, high := sine(50, .5, rate, rate), sine(9000, .5, rate, rate)
	dry := amplitude(high, 9000, rate)
	s.run(low, 1, nil)
	if got := amplitude(low[rate/10:], 50, rate); got < .95 {
		t.Fatal("damping reached 50 Hz", got)
	}
	s = newInsert(a.Effect{Kind: a.Delay, Time: 1. / 9000 * 90, Damping: .7, Wet: 1}, rate, 1)
	s.run(high, 1, nil)
	if got := amplitude(high[rate/10:], 9000, rate) - dry; math.Abs(got) > .1 {
		t.Fatal("undamped echo at 9 kHz", got)
	}
}

func TestSaturatorCurve(t *testing.T) {
	s := newInsert(a.Effect{Kind: a.Saturator, Gain: 12}, 48000, 1)
	x := []float32{0, .01, .25, .5, 1, -1, -.25, 50}
	s.run(x, 1, nil)
	if x[0] != 0 || math.Abs(float64(x[4])-1) > 1e-6 || x[5] != -x[4] || x[6] != -x[2] || x[7] > 1.01 {
		t.Fatal("curve", x)
	}
	for i := 1; i < 4; i++ {
		if x[i] >= x[i+1] {
			t.Fatal("not monotonic", x)
		}
	}
	// Small signals rise by the drive over the full-scale normalization.
	if got := float64(x[1]) / .01; got < 3.9 || got > 4.1 {
		t.Fatal("drive", got)
	}
}

// roughness is the largest second difference: a step of height h in a
// smooth low tone reads as h, whatever the tone does.
func roughness(x []float32, ch int) float64 {
	var top float64
	for i := 2 * ch; i < len(x); i++ {
		top = max(top, math.Abs(float64(x[i])-2*float64(x[i-ch])+float64(x[i-2*ch])))
	}
	return top
}

func TestParameterChangesDoNotClick(t *testing.T) {
	const rate, step = 48000, 4801
	chains := map[string][]a.Chain{
		"filter sweep":   {{{Kind: a.LowPass, Frequency: 60}}, {{Kind: a.LowPass, Frequency: 15000, Q: 4}}},
		"filter type":    {{{Kind: a.LowPass, Frequency: 300}}, {{Kind: a.HighPass, Frequency: 300}}, {{Kind: a.BandPass, Frequency: 90}}},
		"equalizer":      {{{Kind: a.Peaking, Frequency: 100, Gain: 9}}, {{Kind: a.LowShelf, Frequency: 400, Gain: -20}}, {{Kind: a.HighShelf, Frequency: 50, Gain: 6}}},
		"on and off":     {{{Kind: a.LowPass, Frequency: 60}}, {}},
		"swap":           {{{Kind: a.LowPass, Frequency: 60}}, {{Kind: a.Saturator, Gain: 3}}, {{Kind: a.Delay, Time: .0301, Wet: 1}}, {{Kind: a.Limiter, Threshold: -20, Release: 1}}},
		"delay time":     {{{Kind: a.Delay, Time: .0101, Wet: 1, Feedback: .3}}, {{Kind: a.Delay, Time: .0353, Wet: .5, Feedback: .6}}},
		"delay off":      {{{Kind: a.Delay, Time: .0101, Wet: 1, Feedback: .3}}, {}},
		"makeup":         {{{Kind: a.Compressor, Threshold: -30, Ratio: 2, Attack: .05, Release: .2}}, {{Kind: a.Compressor, Threshold: -10, Ratio: 8, Gain: 6, Attack: .05, Release: .2}}},
		"drive":          {{{Kind: a.Saturator}}, {{Kind: a.Saturator, Gain: 12}}},
		"ceiling":        {{{Kind: a.Limiter, Threshold: -20, Release: 1}}, {{Kind: a.Limiter, Threshold: -3, Release: 1}}},
		"limiter on/off": {{{Kind: a.Limiter, Threshold: -3, Release: 1}}, {}},
	}
	for name, states := range chains {
		// The waveform at 79 Hz has a second difference of 3e-5. Sharp onsets
		// of 10 and 20 ms ramps are allowed, an edge in the signal is not.
		m := New(a.Format{Rate: rate, Channels: 2}, 1)
		clip := &a.Clip{Format: a.Format{Rate: rate, Channels: 1}, PCM: sine(79, .3, rate, rate), LoopEnd: rate}
		m.Submit(play(1, a.SFX, clip))
		m.Render(make([]float32, 2*step))
		var out []float32
		for i := range 4 * len(states) {
			m.Submit(a.Command{Kind: a.SetChain, Bus: a.SFX, Chain: states[i%len(states)]})
			b := make([]float32, 2*step)
			m.Render(b)
			out = append(out, b...)
		}
		// Also change faster than the glides and crossfades can follow.
		for i := range 60 {
			m.Submit(a.Command{Kind: a.SetChain, Bus: a.SFX, Chain: states[i%len(states)]})
			b := make([]float32, 2*(100+i*37%700))
			m.Render(b)
			out = append(out, b...)
		}
		if got := roughness(out, 2); got > 2.5e-3 {
			t.Errorf("%s: an edge of %g", name, got)
		}
	}
	// The measure does catch the step an unsmoothed change makes.
	x := sine(79, .3, rate, 1000)
	for i := 500; i < len(x); i++ {
		x[i] *= .9
	}
	if roughness(x, 1) < 5e-3 {
		t.Fatal("blind detector")
	}
}

func TestInvalidEffectCommands(t *testing.T) {
	nan := float32(math.NaN())
	m := New(stereo, 1)
	for i, c := range []a.Command{
		{Kind: a.SetChain, Bus: a.Buses},
		{Kind: a.SetChain, Chain: a.Chain{{Kind: a.Delay, Time: nan}}},
		{Kind: a.SetChain, Chain: a.Chain{3: {Kind: a.EffectKinds}}},
		{Kind: a.SetChain, Chain: a.Chain{{Kind: a.Compressor, SideChain: a.Buses}}},
		{Kind: a.SetReverb, Room: rooms, Reverb: a.Hall},
		{Kind: a.SetReverb, Reverb: a.Reverb{Wet: 1, Decay: nan}},
		{Kind: a.Play, Sound: a.Sound{Clip: tone(0), Bus: a.SFX, Speed: -1}},
		{Kind: a.Play, Sound: a.Sound{Clip: tone(0), Bus: a.SFX, Send: nan}},
		{Kind: a.Stop, Sound: a.Sound{FadeOut: nan}},
	} {
		m.Submit(c)
		m.Render(make([]float32, 2))
		if m.Dropped() != uint64(i+1) {
			t.Fatalf("accepted %+v", c)
		}
	}
	// A refused command must not have used up the buffers of its slot.
	m.Submit(a.Command{Kind: a.SetChain, Chain: a.Chain{{Kind: a.Delay, Time: .5, Wet: 1}}})
	m.Submit(a.Command{Kind: a.SetReverb, Reverb: a.Hall})
	m.Render(make([]float32, 2))
	if m.strips[a.Master].slots[0].line == nil || m.reverbs[0] == nil || m.Dropped() != 9 {
		t.Fatal("missing buffers")
	}
}

// Effects on one bus leave the samples of the others alone.
func TestChainStaysOnItsBus(t *testing.T) {
	m := New(stereo, 4)
	m.Submit(a.Command{Kind: a.SetChain, Bus: a.SFX, Chain: a.Chain{{Kind: a.LowPass, Frequency: 500}, {Kind: a.LowPass, Frequency: 500}}})
	m.Submit(play(1, a.SFX, tone(4000)))
	m.Submit(play(2, a.UI, tone(3000)))
	m.Submit(play(3, a.Music, tone(2000)))
	m.Render(make([]float32, 9600))
	b := make([]float32, 9600)
	m.Render(b)
	left := make([]float32, len(b)/2)
	for i := range left {
		left[i] = b[2*i]
	}
	for hz, want := range map[float64]float64{4000: .25 * math.Pow(cookbook(a.Effect{Kind: a.LowPass, Frequency: 500, Q: math.Sqrt2 / 2}, 48000, 4000), 2), 3000: .25, 2000: .25} {
		if got := amplitude(left, hz, 48000); math.Abs(got-want) > 1e-4 {
			t.Errorf("%g Hz at %g, want %g", hz, got, want)
		}
	}
}

// A gain that overflows float32 on the bus must not leave an infinity, or
// the NaN that follows it, in a filter, a delay line or a room.
func TestOverflowDoesNotPoisonEffects(t *testing.T) {
	for _, buses := range []a.Bus{1, a.Buses} { // Master alone, then all
		var level [2]float64
		for overflow := range level {
			m := New(stereo, 4)
			for bus := range buses {
				m.Submit(a.Command{Kind: a.SetChain, Bus: bus, Chain: a.Chain{{Kind: a.LowPass, Frequency: 900}, {Kind: a.Delay, Time: .003, Feedback: .5, Wet: .3}, {Kind: a.Compressor, Threshold: -20, Ratio: 4}}})
			}
			m.Submit(a.Command{Kind: a.SetReverb, Reverb: a.SmallRoom})
			c := play(0, a.UI, tone(100))
			c.Sound.Send = 1
			m.Submit(c)
			b := make([]float32, 9600)
			for i := range uint32(3 * overflow) {
				const x = math.MaxFloat32
				c := play(i+1, a.SFX, &a.Clip{Format: a.Format{Rate: 48000, Channels: 1}, PCM: []float32{x, x, -x, -x}, LoopEnd: 4})
				c.Sound.Gain, c.Sound.Send = x, 1
				m.Submit(c)
			}
			m.Render(b)
			for i := range uint32(3) {
				m.Submit(a.Command{Kind: a.Stop, ID: i + 1})
			}
			for range 40 {
				m.Render(b)
			}
			level[overflow] = power(b)
		}
		if level[0] == 0 || math.Abs(level[1]/level[0]-1) > 1e-3 {
			t.Fatal("level without and after the overflow", level)
		}
	}
}

// A decaying feedback line or filter goes silent before it reaches denormals.
func TestDenormalsAreFlushed(t *testing.T) {
	for kind := a.LowPass; kind < a.EffectKinds; kind++ {
		s := newInsert(a.Effect{Kind: kind, Frequency: 200, Q: 1, Gain: 6, Threshold: -20, Ratio: 4, Attack: .001, Release: .005, Time: .002, Feedback: .5, Damping: .5, Wet: 1}, 8000, 2)
		x := constant(.5, 8000)
		s.run(x, 2, nil)
		for range 4 {
			x = constant(0, 8000)
			s.run(x, 2, nil)
		}
		for _, v := range x {
			if v != 0 && math.Abs(float64(v)) < 1e-30 || math.Abs(float64(v)) > 1e-20 {
				t.Fatalf("kind %d still rings at %g", kind, v)
			}
		}
		for _, z := range append(s.state[:], s.comp) {
			for _, v := range z {
				if v != 0 && math.Abs(v) < 1e-30 {
					t.Fatalf("kind %d decays towards denormals: %g", kind, v)
				}
			}
		}
	}
}

func ExampleMixer_Submit_effects() {
	m := New(a.Format{Rate: 48000, Channels: 2}, 32)
	// Muffle the music, and keep a loud scene under -1 dBFS.
	m.Submit(a.Command{Kind: a.SetChain, Bus: a.Music, Chain: a.Chain{{Kind: a.LowPass, Frequency: 600}}})
	m.Submit(a.Command{Kind: a.SetChain, Bus: a.Master, Chain: a.Chain{{Kind: a.Limiter, Threshold: -1, Release: .2}}})
	// Room 2 is a cave. This sound plays in it, an octave down, and fades out when stopped.
	m.Submit(a.Command{Kind: a.SetReverb, Room: 2, Reverb: a.Cave})
	clip := &a.Clip{Format: a.Format{Rate: 48000, Channels: 1}, PCM: make([]float32, 48000)}
	m.Submit(a.Command{Kind: a.Play, ID: 1, Sound: a.Sound{
		Clip: clip, Bus: a.SFX, Gain: 1, Spatial: true, Pose: a.Pose{Room: 2},
		Send: .5, Speed: .5, FadeOut: 2,
	}})
	m.Render(make([]float32, 1024))
	fmt.Println(m.Mixed(), m.Dropped())
	// Output: 1 0
}
