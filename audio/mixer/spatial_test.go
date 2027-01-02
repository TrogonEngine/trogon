package mixer

import (
	"math"
	"slices"
	"testing"

	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

func spatialMixer(t testing.TB, mode string, limit int) *Mixer {
	t.Helper()
	m, err := NewSpatial(48000, limit, mode)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func emitter(id uint32, x, y, z float32) a.Command {
	cmd := play(id, a.SFX, tone(0))
	cmd.Sound.Spatial = true
	cmd.Sound.Pose.Position = [3]float32{x, y, z}
	return cmd
}

func TestSpeakerDirections(t *testing.T) {
	if _, err := NewSpatial(48000, 1, "5.2"); err == nil {
		t.Fatal("invalid mode")
	}
	for _, tc := range []struct {
		mode       string
		n          int
		directions []float64
	}{
		{"stereo", 2, []float64{-90, 90}},
		{"quad", 4, []float64{-45, 45, -135, 135}},
		{"5.1", 6, []float64{-30, 30, 0, 999, -110, 110}},
		{"7.1", 8, []float64{-30, 30, 0, 999, -150, 150, -90, 90}},
		{"7.1.4", 12, []float64{-30, 30, 0, 999, -150, 150, -90, 90, -45, 45, -135, 135}},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			m := spatialMixer(t, tc.mode, 32)
			if m.format.Channels != tc.n {
				t.Fatal(m.format)
			}
			buf := make([]float32, tc.n*500+1)
			for want, angle := range tc.directions {
				if angle == 999 {
					continue
				}
				az := angle * math.Pi / 180
				y := float32(0)
				if want >= 8 {
					y = 1
				}
				cmd := emitter(1, float32(math.Sin(az)), y, -float32(math.Cos(az)))
				cmd.Sound.Near = 2
				m.Submit(cmd)
				buf[len(buf)-1] = .9
				m.Render(buf)
				if buf[len(buf)-1] != 0 {
					t.Fatal("partial frame")
				}
				for ch, v := range buf[499*tc.n : 500*tc.n] {
					expected := 0.
					if ch == want {
						expected = .25
					}
					if math.Abs(float64(v)-expected) > 1e-5 {
						t.Fatalf("source channel %d, got channel %d=%v", want, ch, v)
					}
				}
			}
			m.Submit(play(1, a.Music, tone(0)))
			m.Render(buf)
			for ch, v := range buf[499*tc.n : 500*tc.n] {
				if ch < 2 && v != .25 || ch >= 2 && v != 0 {
					t.Fatalf("front music ch%d=%g", ch, v)
				}
			}
		})
	}
}

func TestHeadphonesImpulseTail(t *testing.T) {
	// The final dry sample lands at a block boundary. It must still
	// reach the far ear in the next callback, even across a pause.
	for _, dir := range []float32{-1, 1} {
		m := spatialMixer(t, "headphones", 1)
		cmd := emitter(1, dir, 0, 0)
		cmd.Sound.Clip.LoopEnd = 0
		cmd.Sound.Clip.PCM = make([]float32, 512)
		cmd.Sound.Clip.PCM[511] = .5
		m.Submit(cmd)
		near := 0
		if dir > 0 {
			near = 1
		}
		buf := make([]float32, 1024)
		m.Render(buf)
		if buf[1022+near] != .5 || buf[1023-near] != 0 {
			t.Fatal(buf[1022:])
		}
		// Reusing a slot too early would cut off the far ear.
		m.Submit(play(2, a.UI, &a.Clip{Format: stereo, PCM: []float32{0, 0}}))
		m.Submit(a.Command{Kind: a.Pause, Paused: true})
		m.Render(buf)
		if slices.Max(buf) != 0 || slices.Min(buf) != 0 {
			t.Fatal("pause leaked")
		}
		m.Submit(a.Command{Kind: a.Pause})
		m.Render(buf[:2*15])
		if slices.Max(buf[:2*15]) != 0 {
			t.Fatal("early echo")
		}
		m.Render(buf)
		peak := slices.Max(buf)
		offset := slices.Index(buf, peak)
		if peak <= .05 || offset%2 == near || 15+offset/2 < 30 || 15+offset/2 > 33 {
			t.Fatal(peak, offset)
		}
		t.Logf("near ear %d, far ear delayed by %d frames", near, 15+offset/2)
		m.Render(buf)
		if slices.Max(buf) != 0 || slices.Min(buf) != 0 {
			t.Fatal("tail did not finish")
		}
	}
}

func TestSpatialMotionAndIsolation(t *testing.T) {
	m := spatialMixer(t, "headphones", 2)
	c := emitter(11, 1, 0, 0)
	c.Sound.Clip = tone(3000)
	c.Sound.Far = 10
	m.Submit(c)
	buf := make([]float32, 4800)
	level := func() (float64, float64) { m.Render(buf); return rms(buf[2048:], 0), rms(buf[2048:], 1) }
	l, r := level()
	if l <= 0 || r < 1.5*l {
		t.Fatal(l, r)
	}
	m.Submit(a.Command{Kind: a.Listener, Sound: a.Sound{Pose: a.Pose{Yaw: math.Pi}}})
	l2, r2 := level()
	if math.Abs(l-r2) > .001 || math.Abs(r-l2) > .001 {
		t.Fatal(l2, r2)
	}
	c.Kind = a.Move
	c.Sound.Pose.Room = 1
	m.Submit(c)
	m.Submit(a.Command{Kind: a.Door, From: 0, To: 1, Closed: true})
	muffled, _ := level()
	if muffled <= 0 || muffled >= .25*l2 {
		t.Fatal(muffled, l2)
	}
	c.Sound.Pose.Position[0] = 10
	m.Submit(c)
	l, r = level()
	if l != 0 || r != 0 {
		t.Fatal("outside cutoff", l, r)
	}
	c.Kind = a.Play
	c.Sound.Pose.Position[0] = 1
	m.Submit(c)
	hush := &a.Clip{Format: stereo, PCM: []float32{0, 0}, LoopEnd: 1}
	for i := range uint32(MaxVoices - 1) { // leave no other slot for the last sound
		m.Submit(play(100+i, a.UI, hush))
	}
	m.Render(buf)
	m.Submit(play(11, a.UI, hush))
	m.Render(buf)
	if slices.Max(buf) != 0 || slices.Min(buf) != 0 {
		t.Fatal("old delay line leaked to reused slot")
	}
}

func loadSpatial(m *Mixer) {
	for i := range 32 {
		c := emitter(uint32(i), float32(i%7)-3, float32(i%5)-2, -1)
		c.Sound.Gain = .01
		m.Submit(c)
	}
}
func TestSpatialCallbackAllocs(t *testing.T) {
	for _, mode := range []string{"stereo", "headphones", "quad", "5.1", "7.1", "7.1.4"} {
		m := spatialMixer(t, mode, 32)
		loadSpatial(m)
		block := make([]float32, 128*m.format.Channels)
		var yaw float32
		if n := testing.AllocsPerRun(100, func() {
			yaw += .05
			m.Submit(a.Command{Kind: a.Listener, Sound: a.Sound{Pose: a.Pose{Yaw: yaw}}})
			m.Render(block)
		}); n != 0 || m.Dropped() != 0 {
			t.Fatal(mode, n, m.Dropped())
		}
	}
}
func BenchmarkSpatialVoices(b *testing.B) {
	for _, mode := range []string{"stereo", "headphones", "5.1", "7.1.4"} {
		b.Run(mode, func(b *testing.B) {
			m := spatialMixer(b, mode, 32)
			loadSpatial(m)
			block := make([]float32, 128*m.format.Channels)
			var yaw float32
			b.ReportAllocs()
			for b.Loop() {
				yaw += .01
				m.Submit(a.Command{Kind: a.Listener, Sound: a.Sound{Pose: a.Pose{Yaw: yaw}}})
				m.Render(block)
			}
		})
	}
}

func TestSpatialInvalidSampleIsolation(t *testing.T) {
	m := spatialMixer(t, "headphones", 2)
	bad := emitter(1, 1, 0, 0)
	bad.Sound.Clip.PCM[700] = float32(math.NaN())
	bad.Sound.Clip.PCM[710] = float32(math.Inf(1))
	m.Submit(bad)
	m.Submit(play(2, a.Music, tone(0)))
	m.Submit(a.Command{Kind: a.Listener, Sound: a.Sound{Pose: a.Pose{Yaw: float32(math.NaN())}}})
	m.Submit(a.Command{Kind: a.Levels, Gains: [a.Buses]float32{1, 1, float32(math.NaN())}})
	buf := make([]float32, 4096)
	m.Render(buf)
	for i, x := range buf[1024:] {
		if !finiteSample(x) || x < .24 {
			t.Fatal(i, x)
		}
	}
	if m.Dropped() != 2 {
		t.Fatal(m.Dropped())
	}
}
