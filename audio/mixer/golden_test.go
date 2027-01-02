package mixer

import (
	"encoding/binary"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"testing"

	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// fused reports a build whose compiler contracts x*y+z (arm64, GOAMD64=v3).
// The goldens were recorded without contraction.
func fused() bool {
	x, y := 1+math.Ldexp(1, -27), -(1 + math.Ldexp(1, -26))
	return x*x+y != 0
}

// goldenScene drives every feature that predates the effects: loops,
// streams, stealing, ducking, doors, levels, pause and clipping.
func goldenScene(m *Mixer) uint64 {
	r := rand.New(rand.NewPCG(1, 2))
	f := func(lo, hi float32) float32 { return lo + (hi-lo)*r.Float32() }
	clips := make([]*a.Clip, 6)
	for i := range clips {
		c := &a.Clip{Format: a.Format{Rate: []int{48000, 44100, 22050}[i%3], Channels: 1 + i%2}}
		c.PCM = make([]float32, 4000*c.Channels)
		for j := range c.PCM {
			c.PCM[j] = f(-.8, .8)
		}
		if i > 1 {
			c.LoopStart, c.LoopEnd = 100*i, 4000-i
		}
		clips[i] = c
	}
	s, err := NewStream(a.Format{Rate: 32000, Channels: 2})
	if err != nil {
		panic(err)
	}
	for i := range s.data {
		s.data[i] = f(-.5, .5)
	}
	s.write.Store(20000)
	m.Submit(a.Command{Kind: a.Play, ID: 100, Sound: a.Sound{Clip: &a.Clip{Stream: s}, Bus: a.Music, Gain: .7, Priority: 9}})
	h := fnv.New64a()
	var word [4]byte
	for step := range 500 {
		for range r.IntN(5) {
			c := a.Command{Kind: a.Kind(r.IntN(3)), ID: uint32(r.IntN(20))}
			c.Sound = a.Sound{Clip: clips[r.IntN(len(clips))], Bus: a.Music + a.Bus(r.IntN(4)), Gain: f(0, 1.5), Priority: r.IntN(3), Spatial: r.IntN(3) > 0, Near: f(0, 3), Far: f(0, 20)}
			c.Sound.Pose = a.Pose{Position: [3]float32{f(-9, 9), f(-4, 4), f(-9, 9)}, Room: uint8(r.IntN(4))}
			m.Submit(c)
		}
		switch step % 10 {
		case 2:
			m.Submit(a.Command{Kind: a.Listener, Sound: a.Sound{Pose: a.Pose{Position: [3]float32{f(-2, 2), 0, f(-2, 2)}, Yaw: f(-3, 3), Room: uint8(r.IntN(4))}}})
		case 5:
			m.Submit(a.Command{Kind: a.Door, From: uint8(r.IntN(4)), To: uint8(r.IntN(4)), Closed: r.IntN(2) == 0})
		case 8:
			m.Submit(a.Command{Kind: a.Levels, Gains: [a.Buses]float32{f(.5, 1), f(.5, 1), f(.5, 1), f(.5, 1), f(.5, 1)}})
		case 9:
			m.Submit(a.Command{Kind: a.Pause, Paused: step%20 == 9})
		}
		buf := make([]float32, m.format.Channels*(1+r.IntN(900)))
		m.Render(buf)
		for _, x := range buf {
			binary.LittleEndian.PutUint32(word[:], math.Float32bits(x))
			h.Write(word[:])
		}
	}
	return h.Sum64()
}

// A mixer that never receives an effect, reverb, fade or speed must reproduce
// these samples to the bit. Record them again only for a change to what it
// plays, never for a faster way to play it.
func TestUnconfiguredOutputGolden(t *testing.T) {
	if fused() {
		t.Skip("goldens need a build without fused multiply-add")
	}
	want := map[string]uint64{
		"stereo":       0xaf1e5f2485d88cdd,
		"headphones":   0xeec73b18c1bf1beb,
		"quad":         0x6cae80342dd5119f,
		"5.1":          0xb53a8cd9175632cd,
		"7.1":          0xfa1e5391e7e0dd6d,
		"7.1.4":        0x89c2275144e6e623,
		"plain mono":   0x86824dd0c2f104fc,
		"plain stereo": 0xa7c79c1a4e571434,
	}
	check := func(name string, m *Mixer) {
		if got := goldenScene(m); got != want[name] {
			t.Errorf("%s: output changed: %#x, want %#x", name, got, want[name])
		}
		if m.Steals() == 0 || m.Starvations() == 0 {
			t.Errorf("%s: scene no longer steals or starves", name)
		}
	}
	for _, mode := range []string{"stereo", "headphones", "quad", "5.1", "7.1", "7.1.4"} {
		check(mode, spatialMixer(t, mode, 4))
	}
	check("plain mono", New(a.Format{Rate: 44100, Channels: 1}, 4))
	check("plain stereo", New(a.Format{Rate: 96000, Channels: 2}, 4))
}
