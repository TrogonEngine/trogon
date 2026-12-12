package audio

import (
	"fmt"
	"math"

	"github.com/trogonengine/audio3d"
	"github.com/trogonengine/audio3d/binaural"
	"github.com/trogonengine/audio3d/surround"
	a "github.com/trogonengine/trogon/contracts/audio"
)

// SpatialChannels validates an output mode before the window or device opens.
// The host must preserve the channel order documented by audio3d/surround.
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
	m.paths = new([MaxVoices]spatialPath)
	for i := range m.paths {
		p := &m.paths[i]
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
	return m, nil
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
	music [blockFrames * 32]float32
	duck  [blockFrames]bool
}

// Sum each voice in contiguous blocks. The music and voice buses stay
// separate until ducking has been evaluated for every individual frame.
func (m *Mixer) renderBlock(dst []float32) {
	ch := m.format.Channels
	n := len(dst) / ch
	scratch := &m.scratch
	music, duck := scratch.music[:len(dst)], scratch.duck[:n]
	clear(music)
	clear(duck)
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
		if bus == a.Music {
			out = music
		}
		last := 0
		for j := 0; j < n && v.Clip != nil; j++ {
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
			if v.filtered {
				v.filter[0] += m.alpha * (l - v.filter[0])
				v.filter[1] += m.alpha * (r - v.filter[1])
				l, r = v.filter[0], v.filter[1]
			}
			if p != nil {
				scratch.mono[j] = (.5*l + .5*r) * v.envelope
				last = j + 1
			} else {
				l *= v.left * v.envelope
				r *= v.right * v.envelope
				if ch == 1 {
					out[j] += (l + r) * .5
				} else {
					out[j*ch] += l
					out[j*ch+1] += r
				}
			}
			if bus == a.Voice && v.level > 0 {
				duck[j] = true
			}
			if v.Clip.Stream == nil {
				v.advance(m.format.Rate)
			}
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
	}
	for j, speaking := range duck {
		if speaking {
			m.duck = .501187
		} else {
			m.duck = min(1, m.duck+.498813/(.2*float32(m.format.Rate)))
		}
		for k := range ch {
			i := j*ch + k
			dst[i] = limit((dst[i] + music[i]*m.duck) * m.gains[a.Master])
		}
	}
	m.frames += uint64(n)
}
