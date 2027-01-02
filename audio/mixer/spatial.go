package mixer

import (
	"fmt"
	"math"

	"github.com/trogonengine/trogon/audio/audio3d"
	"github.com/trogonengine/trogon/audio/audio3d/binaural"
	"github.com/trogonengine/trogon/audio/audio3d/surround"
	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// SpatialChannels validates an output mode before the window or device opens.
// The host must preserve the channel order documented by audio/audio3d/surround.
func SpatialChannels(mode string) (int, error) {
	switch mode {
	case "", "stereo", "headphones":
		return 2, nil
	case "quad":
		return 4, nil
	case "5.1":
		return 6, nil
	case "7.1":
		return 8, nil
	case "7.1.4":
		return 12, nil
	default:
		return 0, fmt.Errorf("unknown audio mode %q", mode)
	}
}

// NewSpatial allocates the entire source history pool before playback.
// Music and UI remain front stereo unless explicitly positioned. Positional
// stereo sources become a single point by averaging the two channels.
func NewSpatial(rate, limit int, mode string) (*Mixer, error) {
	n, err := SpatialChannels(mode)
	if err != nil {
		return nil, err
	}
	if rate < 8000 || rate > 384000 || limit < 1 || limit > MaxVoices {
		return nil, fmt.Errorf("invalid spatial mixer configuration")
	}
	m := New(a.Format{Rate: rate, Channels: n}, limit)
	m.mode = mode
	// Reverb comes from every pair of speakers, never the centre or the LFE.
	switch mode {
	case "quad":
		m.speakers = [][2]uint8{{0, 1}, {2, 3}}
	case "5.1":
		m.speakers = [][2]uint8{{0, 1}, {4, 5}}
	case "7.1":
		m.speakers = [][2]uint8{{0, 1}, {4, 5}, {6, 7}}
	case "7.1.4":
		m.speakers = [][2]uint8{{0, 1}, {4, 5}, {6, 7}, {8, 9}, {10, 11}}
	}
	if m.paths, err = newPaths(rate, mode); err != nil {
		return nil, err
	}
	return m, nil
}

func newPaths(rate int, mode string) (*[MaxVoices]spatialPath, error) {
	paths := new([MaxVoices]spatialPath)
	for i := range paths {
		p := &paths[i]
		var err error
		switch mode {
		case "", "stereo":
			p.renderer = &audio3d.Stereo{}
		case "headphones":
			p.renderer, err = binaural.New(rate)
		case "quad":
			p.renderer, err = surround.New(surround.Quad)
		case "5.1":
			p.renderer, err = surround.New(surround.Surround51)
		case "7.1":
			p.renderer, err = surround.New(surround.Surround71)
		case "7.1.4":
			p.renderer, err = surround.New(surround.Surround714)
		}
		if err != nil {
			return nil, err
		}
		if t, ok := p.renderer.(interface{ TailFrames() int }); ok {
			p.decay = t.TailFrames()
		}
	}
	return paths, nil
}

type spatialPath struct {
	renderer    audio3d.Renderer
	cue         audio3d.Cue
	bus         a.Bus
	decay, tail int
}

func point(p [3]float32) audio3d.Vec3 {
	return audio3d.Vec3{X: float64(p[0]), Y: float64(p[1]), Z: float64(p[2])}
}

// The authored near/far curve, bus gain and room transmission are computed
// once by the voice selector. Locate supplies direction without applying a
// second distance curve.
func (p *spatialPath) aim(l a.Pose, v *voice, sin, cos float64) {
	listener := audio3d.Listener{Position: point(l.Position), Forward: audio3d.Vec3{X: sin, Z: -cos}, Up: audio3d.Vec3{Y: 1}}
	cue, err := listener.Locate(audio3d.Point{Position: point(v.Pose.Position), Gain: float64(v.level), Reference: math.MaxFloat64})
	if err != nil {
		cue = audio3d.Cue{}
	}
	p.cue, p.bus = cue, v.Bus
}

const blockFrames = 128

type mixScratch struct {
	mono  [blockFrames]float32
	left  [blockFrames]float32 // the run of one voice
	right [blockFrames]float32
	duck  [blockFrames]float32               // loudest voice gain in each frame
	buses [a.Buses][blockFrames * 32]float32 // only those split from the mix
	peaks [a.Buses][blockFrames]float32      // only those keying a compressor
}

// Sum each voice in contiguous blocks. The music and voice buses stay
// separate until ducking has been evaluated for every individual frame, and
// so does a bus with effects.
func (m *Mixer) renderBlock(dst []float32) {
	ch := m.format.Channels
	n := len(dst) / ch
	scratch := &m.scratch
	music, duck := scratch.buses[a.Music][:len(dst)], scratch.duck[:n]
	clear(duck)
	for i := a.Music; i < a.Buses; i++ {
		if m.strips[i].split {
			clear(scratch.buses[i][:len(dst)])
		}
	}
	for i := range m.voices {
		v := &m.voices[i]
		var p *spatialPath
		if m.paths != nil && (v.Spatial || m.paths[i].tail > 0) {
			p = &m.paths[i]
		}
		if v.Clip == nil && p == nil {
			continue
		}
		bus := v.Bus
		if p != nil {
			bus = p.bus
			clear(scratch.mono[:n])
		}
		out := dst
		if m.strips[bus].split {
			out = scratch.buses[bus][:len(dst)]
		}
		if m.tap != nil {
			copy(m.tap.before[:], out)
		}
		// A native stream takes its cursors once for the whole block.
		native := v.native
		if native != nil {
			native.begin()
		}
		gliding := v.pitch.left > 0
		last := 0
		for j := 0; j < n && v.Clip != nil; j++ {
			if v.steady() {
				level := v.level * float32(v.swell) // before the voice can end
				var mono []float32
				if p != nil {
					mono = scratch.mono[:n]
				}
				if run := m.renderRun(v, j, out, mono); run > 0 {
					last = j + run
					for k := j; bus == a.Voice && k < last; k++ {
						duck[k] = max(duck[k], level)
					}
				}
				break
			}
			if v.swellStep != 0 && v.faded() {
				*v = voice{}
				break
			}
			if gliding {
				v.pitch.next()
				v.retune(m.format.Rate)
				gliding = v.pitch.left > 0
			}
			if v.place.left > 0 {
				v.place.tick()
			}
			if v.active {
				v.envelope = min(1, v.envelope+m.fade)
			} else {
				v.envelope = max(0, v.envelope-m.fade)
				if v.envelope == 0 {
					if v.stopping {
						*v = voice{}
					} else {
						m.next(v, false)
					}
					continue
				}
			}
			l, r := m.next(v, true)
			if v.Clip == nil {
				break
			}
			// An invalid decoder sample must not poison the IIR
			// or delayed history, or silence another source.
			if !finiteSample(l) {
				l = 0
			}
			if !finiteSample(r) {
				r = 0
			}
			if v.sendLevel > 0 || v.send > 0 {
				m.feed(v, j, l, r)
			}
			l, r = v.muffle(l, r, m.alpha)
			if p != nil {
				scratch.mono[j] = (.5*l + .5*r) * v.envelope * float32(v.swell)
				last = j + 1
			} else {
				l *= float32(v.place.value[0]) * v.envelope * float32(v.swell)
				r *= float32(v.place.value[1]) * v.envelope * float32(v.swell)
				if ch == 1 {
					out[j] += (l + r) * .5
				} else {
					out[j*ch] += l
					out[j*ch+1] += r
				}
			}
			if bus == a.Voice {
				duck[j] = max(duck[j], v.level*float32(v.swell)*v.envelope)
			}
			if v.Clip.Stream == nil {
				v.advance(m.format.Rate)
			}
		}
		if native != nil {
			native.commit()
		}
		if p != nil {
			if last > 0 {
				p.tail = p.decay
			}
			if last > 0 || p.tail > 0 {
				// Shape and cue were verified before playback. No fallible
				// device operation is performed by the renderer.
				if err := p.renderer.Mix(out, scratch.mono[:n], p.cue); err != nil {
					m.dropped.Add(1)
				}
				p.tail = max(0, p.tail-(n-last))
			} else {
				// A virtual voice can return at a different listener pose.
				p.renderer.Reset()
			}
		}
		if m.tap != nil {
			m.tap.take(i, out, bus)
		}
	}
	// Turn the loudest voice into a music gain. Below -40 dB there is
	// no ducking, above -12 dB the full 6 dB. Attack in 5 ms, release
	// in 200 ms, regardless of the device's block size.
	for j, level := range duck {
		depth := min(1, max(0, (level-.01)/.24))
		target := 1 - .498813*depth
		m.duck = min(m.duck+.498813/(.2*float32(m.format.Rate)), max(target, m.duck-.498813*m.fade))
		duck[j] = m.duck
	}
	if m.tap != nil {
		m.tap.end(m, duck)
	}
	m.isolate(len(dst))
	for i := a.Music; i < a.Buses; i++ {
		b := &m.strips[i]
		if !b.busy {
			continue
		}
		x := scratch.buses[i][:len(dst)]
		b.run(x, ch, &scratch.peaks)
		if i != a.Music {
			for j, v := range x {
				dst[j] += v
			}
		}
	}
	for _, r := range m.reverbs {
		if r != nil {
			r.process(dst, ch, m.speakers, m.alpha)
		}
	}
	for j, gain := range duck {
		master := float32(m.master.next())
		m.hush++
		for k := range ch {
			i := j*ch + k
			x := dst[i] + music[i]*gain
			if x != 0 {
				m.hush = 0
			}
			dst[i] = x * master
		}
	}
	if master := &m.strips[a.Master]; master.busy {
		for i, x := range dst {
			dst[i] = tame(x)
		}
		master.run(dst, ch, &scratch.peaks)
	}
	for j := range n {
		gain := float32(m.pauseGain.next())
		for k := range ch {
			i := j*ch + k
			dst[i] = limit(dst[i]) * gain
		}
	}
	m.frames += uint64(n)
}
