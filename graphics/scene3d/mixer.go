package scene3d

import (
	"math"
	"sort"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	anim "github.com/trogonengine/trogon/actors/animation"
)

// Clip describes an animation on the active GLB scene. Times are seconds.
type Clip struct {
	Name     string
	Duration float32
}

type binding struct {
	node                               *Object
	first, count                       int
	position, rotation, scale, weights bool
}

type playback struct {
	index            int
	time             float32
	pose             anim.Pose
	weights, scratch []float32
}

// Mixer plays a base clip with optional transitions and animation layers. Speed defaults to 1.
// Use a negative speed for reverse playback. All methods run on the frame thread.
type Mixer struct {
	Loop             bool
	Speed            float32
	rig              anim.Rig
	clips            []Clip
	targets          []binding
	curves           [][]spline
	active, previous playback
	layers           []mixerLayer
	overlay          playback
	reference        anim.Pose
	playing, frozen  bool
	fade, elapsed    float32
}

func (m *Mixer) Clips() []Clip { return append([]Clip(nil), m.clips...) }
func (m *Mixer) Current() int  { return m.active.index }
func (m *Mixer) Time() float32 { return m.active.time }
func (m *Mixer) Playing() bool { return m.playing }
func (m *Mixer) Pause()        { m.playing = false }
func (m *Mixer) Resume()       { m.playing = true }

// Play starts the selected clip immediately. Invalid indices leave playback alone.
func (m *Mixer) Play(index int) bool { return m.CrossFade(index, 0) }

// CrossFade also supports interruption. In that case the outgoing pose is
// held at the current blend so it never snaps to either original clip.
func (m *Mixer) CrossFade(index int, seconds float32) bool {
	if index < 0 || index >= len(m.clips) || !finite(seconds) || seconds < 0 {
		return false
	}
	m.frozen = m.fade > 0
	m.previous, m.active = m.active, m.previous
	m.fade, m.elapsed = seconds, 0
	m.active.index, m.active.time = index, 0
	if m.Speed < 0 {
		m.active.time = m.clips[index].Duration
	}
	m.playing = true
	if seconds == 0 {
		m.seekLayers(m.active.time)
		if m.Speed < 0 {
			for i, l := range m.layers {
				m.layers[i].Time = m.clips[l.Clip].Duration
			}
		}
	}
	m.apply()
	return true
}

// Seek cancels any transition and clamps time to the clip endpoints.
func (m *Mixer) Seek(seconds float32) {
	if !finite(seconds) {
		return
	}
	m.fade = 0
	m.seekLayers(seconds)
	m.active.time = max(0, min(seconds, m.clips[m.active.index].Duration))
	m.apply()
}

func (m *Mixer) advance(p *playback, delta float32) bool {
	length := m.clips[p.index].Duration
	t := p.time + delta
	if length == 0 {
		return !m.Loop
	}
	if m.Loop {
		t = float32(math.Mod(float64(t), float64(length)))
		if t < 0 {
			t += length
		}
	}
	p.time = max(0, min(length, t))
	return !m.Loop && (delta > 0 && t >= length || delta < 0 && t <= 0)
}

func (m *Mixer) Update(seconds float32) {
	if !m.playing || seconds <= 0 || !finite(seconds) || !finite(seconds*m.Speed) {
		return
	}
	delta := seconds * m.Speed
	end := m.advance(&m.active, delta)
	for i, l := range m.layers {
		p := playback{index: l.Clip, time: l.Time}
		end = m.advance(&p, delta) && end
		m.layers[i].Time = p.time
	}
	if m.fade > 0 {
		if !m.frozen {
			m.advance(&m.previous, delta)
		}
		m.elapsed += seconds
		if m.elapsed >= m.fade {
			m.fade = 0
		}
	}
	m.apply()
	if end && m.fade == 0 {
		m.playing = false
	}
}

func (m *Mixer) sample(p *playback) {
	m.rig.SampleClipAt(p.pose, p.weights, uint16(p.index), float64(p.time))
	for _, c := range m.curves[p.index] {
		c.apply(p)
	}
}

func (m *Mixer) apply() {
	a := &m.active
	m.sample(a)
	if m.fade > 0 {
		b := &m.previous
		if !m.frozen {
			m.sample(b)
		}
		w := 1 - m.elapsed/m.fade
		a.pose.Blend(b.pose, w, nil)
		for j := range a.weights {
			a.weights[j] += (b.weights[j] - a.weights[j]) * w
		}
	}
	for i, b := range m.targets {
		o, v := b.node, a.pose[i]
		if b.position {
			o.Position = v.Position
		}
		if b.scale {
			o.Scale = v.Scale
		}
		if b.rotation {
			o.Rotation = v.Rotation
		}
		if b.weights {
			copy(o.Weights, a.weights[b.first:b.first+b.count])
		}
	}
	m.applyLayers()
}

// glTF cubic keys are triples of incoming tangent, value and outgoing
// tangent. Tangents are derivatives per second, including for quaternions.
type spline struct {
	target      int
	path        gltf.TRSProperty
	times, data []float32
	components  int
	set         func(*playback, []float32)
}

func (c spline) apply(p *playback) {
	t, n := p.time, c.components
	j := sort.Search(len(c.times), func(i int) bool { return c.times[i] >= t })
	if j == 0 || j == len(c.times) {
		offset := (min(j, len(c.times)-1)*3 + 1) * n
		c.set(p, c.data[offset:offset+n])
		return
	}
	dt := c.times[j] - c.times[j-1]
	u := (t - c.times[j-1]) / dt
	v := 1 - u
	a := c.data[(3*j-2)*n:]
	out := p.scratch[:n]
	for i := range n {
		out[i] = (1+2*u)*v*v*a[i] + u*v*v*dt*a[n+i] - u*u*v*dt*a[2*n+i] + (1+2*v)*u*u*a[3*n+i]
	}
	c.set(p, out[:n])
}

func quaternion(v []float32) mgl32.Quat {
	return mgl32.Quat{V: Vec3(v[:3]), W: v[3]}.Normalize()
}
