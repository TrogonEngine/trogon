package mixer

import (
	"math"
	"testing"

	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

var stereo = a.Format{Rate: 48000, Channels: 2}

func tone(hz float64) *a.Clip {
	c := &a.Clip{PCM: make([]float32, 4800), Format: a.Format{Rate: 48000, Channels: 1}, LoopEnd: 4800}
	for i := range c.PCM {
		c.PCM[i] = .25 * float32(math.Cos(2*math.Pi*hz*float64(i)/48000))
	}
	return c
}
func play(id uint32, b a.Bus, clip *a.Clip) a.Command {
	return a.Command{ID: id, Kind: a.Play, Sound: a.Sound{Clip: clip, Bus: b, Gain: 1}}
}
func rms(data []float32, channel int) float64 {
	var sum float64
	for i := channel; i < len(data); i += 2 {
		sum += float64(data[i] * data[i])
	}
	return math.Sqrt(sum * 2 / float64(len(data)))
}
func TestMixerZeroAllocs(t *testing.T) {
	m := New(stereo, 32)
	for i := range Capacity {
		if !m.Submit(a.Command{Kind: a.Listener, Tick: uint64(i)}) {
			t.Fatal(i)
		}
	}
	if m.Submit(a.Command{}) || m.Dropped() != 1 {
		t.Fatal("command loss was not counted")
	}
	buf := make([]float32, 512)
	m.Render(buf)
	for bus := a.Music; bus < a.Buses; bus++ {
		m.Submit(play(uint32(bus), bus, tone(0)))
	}
	for bus := a.Music; bus < a.Buses; bus++ {
		c := a.Command{Kind: a.Levels}
		c.Gains[a.Master] = .5
		c.Gains[bus] = .5
		m.Submit(c)
		m.Render(buf)
		if math.Abs(float64(buf[510])-.0625) > .001 {
			t.Fatal(bus, buf[510])
		}
	}
	if n := testing.AllocsPerRun(100, func() { m.Submit(a.Command{Kind: a.Listener}); m.Render(buf) }); n != 0 {
		t.Fatal(n)
	}
}
func TestRoomGraphOcclusion(t *testing.T) {
	for _, hz := range []float64{200, 4000} {
		m := New(stereo, 1)
		c := play(1, a.SFX, tone(hz))
		c.Sound.Spatial = true
		c.Sound.Pose.Room = 2
		m.Submit(c)
		door := func(from, to uint8, closed bool) {
			m.Submit(a.Command{Kind: a.Door, From: from, To: to, Closed: closed})
		}
		door(0, 1, false)
		door(1, 2, false)
		buf := make([]float32, 9600)
		level := func() float64 { m.Render(buf); m.Render(buf); return rms(buf, 0) }
		base := level()
		door(0, 1, true)
		one := level()
		door(1, 2, true)
		two := level()
		t.Logf("%.0f Hz one door %.2f dB two %.2f dB", hz, 20*math.Log10(one/base), 20*math.Log10(two/base))
		if !(one > 0 && one <= base*.2512 && two <= one*.2512) {
			t.Fatal(base, one, two)
		}
		door(0, 3, false)
		door(3, 2, false)
		if level() < base*.99 {
			t.Fatal("did not use equally short open path")
		}
	}
}
func TestVoiceFilterZeroAllocs(t *testing.T) {
	m := New(stereo, 32)
	c := play(1, a.SFX, tone(3000))
	c.Sound.Spatial = true
	c.Sound.Pose.Room = 1
	m.Submit(a.Command{Kind: a.Door, From: 0, To: 1, Closed: true})
	m.Submit(c)
	var buf [512]float32
	if n := testing.AllocsPerRun(200, func() { m.Render(buf[:]) }); n != 0 {
		t.Fatal(n)
	}
}
func TestVoiceStealing(t *testing.T) {
	m := New(stereo, 32)
	c := play(0, a.SFX, tone(300))
	for i := range 40 {
		c.ID = uint32(i)
		c.Sound.Gain = float32(i+1) / 40
		if i == 0 {
			c.Sound.Priority = 1
		} else {
			c.Sound.Priority = 0
		}
		m.Submit(c)
	}
	m.Render(make([]float32, 512))
	for i := range 40 {
		if m.voices[i].active != (i == 0 || i >= 9) {
			t.Fatal(i)
		}
	}
}
func TestVoiceStealHysteresis(t *testing.T) {
	m := New(stereo, 1)
	c := play(1, a.SFX, tone(100))
	m.Submit(c)
	b := make([]float32, 960)
	m.Render(b)
	c.ID = 2
	c.Sound.Gain = 1.3
	m.Submit(c)
	m.Render(b)
	if m.Steals() != 0 {
		t.Fatal("stole within 3 dB")
	}
	c.Kind = a.Move
	c.Sound.Gain = 1.5
	m.Submit(c)
	m.Render(b[:238*2])
	if m.voices[0].envelope <= 0 || m.voices[1].envelope >= 1 {
		t.Fatal("fade shorter than 5ms")
	}
	m.Render(b[238*2:])
	for i := range 99 {
		c.Sound.Gain = .1
		if i%2 == 1 {
			c.Sound.Gain = 2
		}
		m.Submit(c)
		m.Render(b)
		if m.voices[0].phase != float64(m.frames%4800) {
			t.Fatal("virtual phase drift")
		}
	}
	if m.Steals() != 2 || !m.voices[0].active {
		t.Fatal(m.Steals())
	}
}

// Without hysteresis every gain swap steals at once; Mixed and Audible
// report the selection.
func TestVoiceStealEager(t *testing.T) {
	for _, eager := range []bool{false, true} {
		m := New(stereo, 1)
		m.SetStealHysteresis(!eager)
		b := make([]float32, 960)
		c := play(1, a.SFX, tone(100))
		m.Submit(c)
		c.ID, c.Sound.Gain = 2, .5
		m.Submit(c)
		m.Render(b)
		if m.Mixed() != 1 || !m.Audible(1) || m.Audible(2) || m.Audible(9) {
			t.Fatal("wrong selection", m.Mixed())
		}
		for i := range 10 {
			c.Kind, c.ID, c.Sound.Gain = a.Move, uint32(1+i%2), 2
			m.Submit(c)
			c.ID, c.Sound.Gain = uint32(2-i%2), .5
			m.Submit(c)
			m.Render(b)
		}
		if want := map[bool]uint64{false: 1, true: 9}[eager]; m.Steals() != want {
			t.Fatalf("eager %v: %d steals, want %d", eager, m.Steals(), want)
		}
	}
}
func TestVoiceDucksMusic(t *testing.T) {
	m := New(stereo, 2)
	b := make([]float32, 960)
	m.Submit(play(1, a.Music, tone(0)))
	m.Render(b)
	base := rms(b[512:], 0)
	c := play(2, a.Voice, tone(0))
	c.Sound.Spatial = true
	c.Sound.Pose.Position[0] = 1
	m.Submit(c)
	m.Render(b)
	if db := 20 * math.Log10(rms(b[512:], 0)/base); math.Abs(db+6) > .01 {
		t.Fatal(db)
	}
	m.Submit(a.Command{Kind: a.Stop, ID: 2})
	for range 10 {
		m.Render(b)
	}
	if x := rms(b, 0) / base; x < .69 || x > .8 {
		t.Fatal(x)
	}
	for range 12 {
		m.Render(b)
	}
	if rms(b, 0) < base*.999 {
		t.Fatal("release")
	}
}
func TestChannelLayouts(t *testing.T) {
	for _, rate := range []int{16000, 44100, 48000, 96000} {
		for _, channels := range []int{1, 2, 6, 8} {
			m := New(a.Format{Rate: rate, Channels: channels}, 2)
			c := &a.Clip{Format: stereo, PCM: []float32{.2, .4}, LoopEnd: 1}
			m.Submit(play(1, a.UI, c))
			buf := make([]float32, channels*960)
			m.Render(buf)
			last := buf[len(buf)-channels:]
			for i, v := range last {
				want := float32(0)
				if channels == 1 {
					want = .3
				} else if i == 0 {
					want = .2
				} else if i == 1 {
					want = .4
				}
				if math.Abs(float64(want-v)) > 1e-5 {
					t.Fatal(rate, channels, i, v)
				}
			}
		}
	}
}
func TestLoopPoints(t *testing.T) {
	m := New(stereo, 1)
	c := &a.Clip{Format: a.Format{Rate: 48000, Channels: 1}, PCM: []float32{0, .1, .2, .3, .4, .5}, LoopStart: 2, LoopEnd: 5}
	m.Submit(play(1, a.SFX, c))
	b := make([]float32, 4096)
	m.Render(b)
	for i := 300; i < len(b)/2; i++ {
		if b[i*2] != c.PCM[2+(i-2)%3] {
			t.Fatal(i, b[i*2])
		}
	}
}

// Important sounds take their voices at once, all of them, however recent the
// last steal was. Equal ones still wait.
func TestPriorityDoesNotWait(t *testing.T) {
	m := New(stereo, 4)
	b := make([]float32, 960)
	for i := range uint32(4) {
		m.Submit(play(i, a.SFX, tone(100)))
	}
	m.Render(b)
	loud := play(10, a.SFX, tone(100))
	loud.Sound.Gain = 2
	m.Submit(loud)
	m.Render(b)
	if m.Steals() != 1 || !m.Audible(10) {
		t.Fatal("no steal to wait for", m.Steals())
	}
	for i := range uint32(3) {
		c := play(20+i, a.Voice, tone(440))
		c.Sound.Priority = 100
		m.Submit(c)
	}
	loud.ID, loud.Sound.Gain = 11, 4
	m.Submit(loud)
	m.Render(b)
	if !m.Audible(20) || !m.Audible(21) || !m.Audible(22) || !m.Audible(10) || m.Audible(11) || m.Steals() != 4 || m.Mixed() != 4 {
		t.Fatal("steals", m.Steals(), "mixed", m.Mixed())
	}
	for range 50 {
		m.Render(b)
	}
	if !m.Audible(11) || m.Audible(10) || m.Steals() != 5 {
		t.Fatal("equal priority never stole", m.Steals())
	}
}

// Near is where a sound has its full level, and nothing is left at Far,
// however short both are.
func TestDistanceLimits(t *testing.T) {
	for _, tc := range []struct{ near, far, at, want float32 }{
		{0, 0, 1, 1}, {0, 0, 5, .2}, {-1, 0, 5, .2}, {.5, 0, .5, 1}, {.5, 0, 5, .1},
		{.2, .8, .2, 1}, {.2, .8, .5, .2}, {.2, .8, .8, 0}, {.2, .8, 5, 0},
		{0, 1, .9, 1}, {0, 1, 1, 0}, {0, 1, 5, 0},
		{3, 2, 1.9, 1}, {3, 2, 2, 0}, {.5, 1.5, 5, 0}, {2, 30, 16, .0625},
	} {
		m := New(stereo, 1)
		c := play(1, a.SFX, tone(0))
		c.Sound.Spatial, c.Sound.Near, c.Sound.Far = true, tc.near, tc.far
		c.Sound.Pose.Position[2] = -tc.at
		m.Submit(c)
		b := make([]float32, 960)
		m.Render(b)
		if got := b[958] / .25; math.Abs(float64(got-tc.want)) > 1e-6 {
			t.Errorf("near %g, far %g: %g at %g m, want %g", tc.near, tc.far, got, tc.at, tc.want)
		}
	}
}
