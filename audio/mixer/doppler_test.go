package mixer

import (
	"math"
	"strings"
	"testing"

	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// approaching plays a 441 Hz source 60 m in front of the listener.
func approaching(m *Mixer, edit func(*a.Command)) {
	c := play(1, a.SFX, &a.Clip{Format: a.Format{Rate: 44100, Channels: 1}, PCM: sine(441, .25, 44100, 44100), LoopEnd: 44100})
	c.Sound.Spatial, c.Sound.Near = true, 60
	c.Sound.Pose.Position = [3]float32{0, 0, -60}
	if edit != nil {
		edit(&c)
	}
	m.Submit(c)
}

// pitch renders a quarter of a second and measures the left channel.
func pitch(m *Mixer, near float64) float64 {
	b := make([]float32, 2*12000)
	m.Render(b)
	x := make([]float32, 12000)
	for i := range x {
		x[i] = b[2*i]
	}
	return frequency(x, near, 48000)
}

func cents(got, want float64) float64 { return 1200 * math.Log2(got/want) }

// A given velocity toward the listener raises the pitch by c / (c - v).
func TestDopplerGivenVelocity(t *testing.T) {
	const toward = 20.
	want := 441 * 343 / (343 - toward)
	for _, tc := range []struct {
		name   string
		edit   func(*a.Command)
		factor float32
		want   float64
	}{
		{"moving", func(c *a.Command) { c.Sound.Pose.Velocity[2] = toward }, 1, want},
		{"listener", nil, 1, 441 * (343 + toward) / 343},
		{"opt out", func(c *a.Command) { c.Sound.Pose.Velocity[2] = toward; c.Sound.NoDoppler = true }, 1, 441},
		{"off", func(c *a.Command) { c.Sound.Pose.Velocity[2] = toward }, 0, 441},
		{"double", func(c *a.Command) { c.Sound.Pose.Velocity[2] = toward }, 2, 441 * 343 / (343 - 2*toward)},
		{"not spatial", func(c *a.Command) { c.Sound.Pose.Velocity[2] = toward; c.Sound.Spatial = false }, 1, 441},
	} {
		m := New(stereo, 1)
		if !m.Submit(a.Command{Kind: a.SetDoppler, Doppler: a.Doppler{Factor: tc.factor}}) {
			t.Fatal("full queue")
		}
		if tc.name == "listener" {
			m.Submit(a.Command{Kind: a.Listener, Sound: a.Sound{Pose: a.Pose{Velocity: [3]float32{0, 0, -toward}}}})
		}
		approaching(m, tc.edit)
		if got := pitch(m, tc.want); math.Abs(cents(got, tc.want)) > .5 || m.Dropped() != 0 {
			t.Errorf("%s: %.3f Hz, want %.3f (dropped %d)", tc.name, got, tc.want, m.Dropped())
		}
	}
}

func TestDopplerInvalid(t *testing.T) {
	m := New(stereo, 1)
	for _, d := range []a.Doppler{{Factor: -1}, {Factor: 5}, {Factor: float32(math.NaN())}, {TickRate: .5}, {TickRate: 20000}, {TickRate: float32(math.Inf(1))}} {
		m.Submit(a.Command{Kind: a.SetDoppler, Doppler: d})
	}
	approaching(m, func(c *a.Command) { c.Sound.Pose.Velocity[1] = float32(math.NaN()) })
	m.Render(make([]float32, 2))
	if m.Dropped() != 7 || m.doppler != (a.Doppler{Factor: 1, TickRate: 60}) {
		t.Fatal(m.Dropped(), m.doppler)
	}
}

// Without a velocity, the mixer derives one from the moves of each tick,
// ignores a jump, and lets the pitch fall back when the moves stop.
func TestDopplerDerivedVelocity(t *testing.T) {
	const tickRate, speed = 50, 20.
	m := New(stereo, 1)
	m.Submit(a.Command{Kind: a.SetDoppler, Doppler: a.Doppler{Factor: 1, TickRate: tickRate}})
	z, tick := float32(-60), uint64(1)
	approaching(m, func(c *a.Command) { c.Tick = tick })
	b := make([]float32, 2*48000/tickRate)
	x := make([]float32, 0, 12000)
	measure := func(ticks int, move func()) float64 {
		x = x[:0]
		for range ticks {
			tick++
			move()
			m.Submit(a.Command{Kind: a.Listener, Tick: tick})
			m.Render(b)
			for i := 0; i < len(b); i += 2 {
				x = append(x, b[i])
			}
		}
		return 0
	}
	step := func() {
		z += speed / tickRate
		m.Submit(a.Command{Kind: a.Move, ID: 1, Tick: tick, Sound: a.Sound{Gain: 1, Pose: a.Pose{Position: [3]float32{0, 0, z}}}})
	}
	measure(5, step) // let the glide settle
	measure(12, step)
	want := 441 * 343 / (343 - speed)
	if got := frequency(x[len(x)-9600:], want, 48000); math.Abs(cents(got, want)) > .5 {
		t.Fatalf("derived: %.3f Hz, want %.3f", got, want)
	}
	// A cut puts the source 30 m away in one tick: no burst of pitch.
	z -= 30
	measure(1, func() {
		m.Submit(a.Command{Kind: a.Move, ID: 1, Tick: tick, Sound: a.Sound{Gain: 1, Pose: a.Pose{Position: [3]float32{0, 0, z}}}})
	})
	if r := m.voices[0].pitch.target; r != 1 {
		t.Fatal("teleport changed the pitch", r)
	}
	measure(3, step)
	// The moves stop: after twice their interval the source stands still.
	measure(3, func() {})
	measure(12, func() {})
	if got := frequency(x[len(x)-9600:], 441, 48000); math.Abs(cents(got, 441)) > .5 {
		t.Fatalf("stopped: %.3f Hz", got)
	}
	// Ticks that go back, as after a load, start over without a velocity.
	tick = 2
	measure(1, step)
	if r := m.voices[0].pitch.target; r != 1 {
		t.Fatal("a load moved the pitch", r)
	}
}

// The pitch glides to a new ratio: the waveform has no step, and output
// does not depend on how the device splits its buffers.
func TestDopplerGlide(t *testing.T) {
	render := func(chunk int) []float32 {
		m := New(stereo, 1)
		approaching(m, nil)
		out := make([]float32, 0, 2*48000)
		b := make([]float32, 2*chunk)
		for i := range 8 {
			v := [3]float32{0, 0, float32(60 * (i % 2))}
			m.Submit(a.Command{Kind: a.Move, ID: 1, Sound: a.Sound{Gain: 1, Pose: a.Pose{Position: [3]float32{0, 0, -60}, Velocity: v}}})
			for range 4800 / chunk {
				m.Render(b)
				out = append(out, b...)
			}
		}
		return out
	}
	whole := render(4800)
	for _, chunk := range []int{1, 160, 480, 1600} {
		if got := render(chunk); !equal(got, whole) {
			t.Fatalf("buffers of %d frames changed the output", chunk)
		}
	}
	// A 441 Hz sine at 0.25 moves at most 0.0145 per frame; a 20% jump in
	// phase step would move it by up to 0.003 more.
	limit := 2 * math.Pi * 441 * 1.2 / 48000 * .25 * 1.01
	for i := 2; i < len(whole); i += 2 {
		if d := math.Abs(float64(whole[i] - whole[i-2])); d > limit {
			t.Fatalf("frame %d: step %g over %g", i/2, d, limit)
		}
	}
	m := New(stereo, 1)
	approaching(m, nil)
	m.Render(make([]float32, 2))
	m.Submit(a.Command{Kind: a.Move, ID: 1, Sound: a.Sound{Gain: 1, Pose: a.Pose{Position: [3]float32{0, 0, -60}, Velocity: [3]float32{0, 0, 60}}}})
	m.Render(make([]float32, 2*100))
	if p := m.voices[0].pitch; p.value <= 1 || p.value >= p.target || p.left != 1440-100 {
		t.Fatalf("no glide: %+v", p)
	}
}

func equal(x, y []float32) bool {
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if math.Float32bits(x[i]) != math.Float32bits(y[i]) {
			return false
		}
	}
	return true
}

// A stream is asked for samples at the shifted rate.
func TestDopplerStream(t *testing.T) {
	s, err := NewStream(a.Format{Rate: 48000, Channels: 1})
	if err != nil {
		t.Fatal(err)
	}
	s.write.Store(uint64(len(s.data)))
	m := New(stereo, 1)
	c := play(1, a.SFX, &a.Clip{Stream: s})
	c.Sound.Spatial, c.Sound.Pose.Position, c.Sound.Pose.Velocity = true, [3]float32{0, 0, -60}, [3]float32{0, 0, 20}
	m.Submit(c)
	m.Render(make([]float32, 2*48000))
	want := 48000 * 343 / (343 - 20.)
	if got := float64(s.ConsumedFrames()); math.Abs(got-want) > 2 {
		t.Fatalf("consumed %g frames, want %g", got, want)
	}
}

func movingScene(m *Mixer, tick uint64) {
	for i := range 32 {
		z := float32(i%5) - 2 - float32(tick%100)*.3
		m.Submit(a.Command{Kind: a.Move, ID: uint32(i), Tick: tick, Sound: a.Sound{Gain: .01, Pose: a.Pose{Position: [3]float32{float32(i%7) - 3, 0, z}}}})
	}
	m.Submit(a.Command{Kind: a.Listener, Tick: tick, Sound: a.Sound{Pose: a.Pose{Position: [3]float32{0, 0, float32(tick%50) * .1}}}})
}

func TestDopplerCallbackAllocs(t *testing.T) {
	for _, mode := range []string{"stereo", "headphones", "7.1.4"} {
		m := spatialMixer(t, mode, 32)
		loadSpatial(m)
		block := make([]float32, 128*m.format.Channels)
		tick := uint64(1)
		if n := testing.AllocsPerRun(100, func() {
			tick++
			movingScene(m, tick)
			m.Render(block)
		}); n != 0 || m.Dropped() != 0 {
			t.Fatal(mode, n, m.Dropped())
		}
		shifted := 0
		for i := range m.voices {
			if m.voices[i].pitch.target != 1 {
				shifted++
			}
		}
		if shifted == 0 {
			t.Fatal(mode, "no voice was shifted")
		}
	}
}

// BenchmarkDopplerVoices moves every source and the listener on each
// render. The off case is the same scene with Doppler turned off.
func BenchmarkDopplerVoices(b *testing.B) {
	for _, mode := range []string{"stereo", "stereo-off", "headphones", "7.1.4"} {
		b.Run(mode, func(b *testing.B) {
			m := spatialMixer(b, strings.TrimSuffix(mode, "-off"), 32)
			if mode == "stereo-off" {
				m.Submit(a.Command{Kind: a.SetDoppler})
			}
			loadSpatial(m)
			block := make([]float32, 128*m.format.Channels)
			tick := uint64(1)
			b.ReportAllocs()
			for b.Loop() {
				tick++
				movingScene(m, tick)
				m.Render(block)
			}
		})
	}
}

// The last move of a sound may be the last command of the game. The pitch
// falls back all the same, but not while a device fills one long buffer.
func TestDopplerEndsWithoutCommands(t *testing.T) {
	m := New(stereo, 1)
	m.Submit(a.Command{Kind: a.Listener, Tick: 1})
	approaching(m, func(c *a.Command) { c.Tick = 1 })
	b := make([]float32, 2*800)
	for i := range 30 {
		m.Submit(a.Command{Kind: a.Move, ID: 1, Tick: uint64(i + 2), Sound: a.Sound{Gain: 1, Pose: a.Pose{Position: [3]float32{0, 0, -60 + .5*float32(i+1)}}}})
		m.Render(b)
	}
	moving := m.voices[0].pitch.target
	for range 14 {
		m.Render(b)
	}
	if got := m.voices[0].pitch.target; moving < 1.09 || got != moving {
		t.Fatal("ratio", moving, "fell within a buffer to", got)
	}
	for range 10 {
		m.Render(b)
	}
	if got := m.voices[0].pitch.value; got != 1 {
		t.Fatal("ratio 0.4 s after the last move:", got)
	}
}
