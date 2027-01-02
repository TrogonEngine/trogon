package mixer

import (
	"fmt"

	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// kit carries the buffers a command needs from the producer to the callback,
// which must not allocate. A buffer is made once and then stays in its slot.
type kit struct {
	lines   [a.MaxEffects][]float32
	windows [a.MaxEffects]*window
	reverb  *reverb
}

// made records the buffers already sent. Only the producer touches it.
type made struct {
	lines, windows [a.Buses][a.MaxEffects]bool
	reverbs        [rooms]bool
}

func (m *Mixer) equip(c *a.Command) *kit {
	var k *kit
	need := func() *kit {
		if k == nil {
			k = new(kit)
		}
		return k
	}
	rate := int(m.rate.Load())
	switch c.Kind {
	case a.SetChain:
		if c.Bus >= a.Buses || c.Chain.Validate() != nil {
			return nil // Render counts it as dropped
		}
		for i, e := range c.Chain {
			lines, windows := &m.made.lines[c.Bus][i], &m.made.windows[c.Bus][i]
			if e.Kind == a.Delay && !*lines {
				need().lines[i], *lines = newLine(rate, m.format.Channels), true
			}
			if e.Kind == a.Limiter && !*windows {
				need().windows[i], *windows = newWindow(rate, m.format.Channels), true
			}
		}
	case a.SetReverb:
		if c.Room >= rooms || c.Reverb.Validate() != nil {
			return nil
		}
		if c.Reverb.Wet > 0 && !m.made.reverbs[c.Room] {
			need().reverb, m.made.reverbs[c.Room] = newReverb(rate), true
		}
	}
	return k
}

func newLine(rate, channels int) []float32 { return make([]float32, (a.MaxDelay*rate+1)*channels) }

// SetRate moves the mixer to another device rate. Voices, filters, compressors
// and limiters carry on where they are. Delays and rooms keep their settings
// but lose the echoes and tails in flight, the far ear of the headphones loses
// its delay of under a millisecond, and a gliding parameter jumps to its
// target. Call it while no Render runs, such as between closing a device and
// starting the next. The producer may keep submitting.
func (m *Mixer) SetRate(rate int) error {
	if rate < 8000 || rate > 384000 {
		return fmt.Errorf("mixer: invalid rate %d", rate)
	}
	if rate == m.format.Rate {
		return nil
	}
	var paths *[MaxVoices]spatialPath
	if m.paths != nil {
		var err error
		if paths, err = newPaths(rate, m.mode); err != nil {
			return err
		}
	}
	m.rate.Store(int64(rate))
	// Put the buffers on their way into their slots, to be replaced below.
	m.drain()
	old := m.format.Rate
	if paths != nil {
		// A voice in its last few milliseconds is not aimed again.
		for i := range paths {
			paths[i].cue, paths[i].bus = m.paths[i].cue, m.paths[i].bus
		}
	}
	m.paths = paths
	m.format.Rate = rate
	m.alpha, m.fade = rateConstants(rate)
	m.nextSteal = m.frames
	m.pauseGain.stretch(float64(rate) / float64(old))
	for i := range m.voices {
		v := &m.voices[i]
		v.swellStep *= float64(old) / float64(rate)
		v.pitch.stretch(float64(rate) / float64(old))
		v.send = 0 // the rooms are empty, so each sound fades into its own
	}
	for i := range m.strips {
		for j := range m.strips[i].slots {
			m.strips[i].slots[j].rerate(rate)
		}
	}
	for i, r := range m.reverbs {
		if r != nil {
			n := newReverb(rate)
			n.transmit(m.graph.closed[i], rate)
			n.want = r.want // the shape, which set keeps for a room without Wet
			n.set(r.want, rate)
			m.reverbs[i] = n
		}
	}
	return nil
}
