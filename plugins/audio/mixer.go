// Package audio mixes immutable PCM clips on a single device thread.
package audio

import (
	"math"
	"sync/atomic"

	a "github.com/trogonengine/core/contracts/audio"
)

const (
	Capacity  = 256
	MaxVoices = 128
)

type voice struct {
	a.Sound
	id                         uint32
	phase                      float64
	left, right, level         float32
	filter                     [2]float32
	envelope                   float32
	active, filtered, stopping bool
}
type Mixer struct {
	paths                 *[MaxVoices]spatialPath
	scratch               mixScratch
	queue                 [Capacity]a.Command
	read, write           atomic.Uint64
	dropped, steals, gaps atomic.Uint64
	mixed                 atomic.Int32
	format                a.Format
	listener              a.Pose
	graph                 graph
	gains                 [a.Buses]float32
	voices                [MaxVoices]voice
	limit                 int
	paused, eager         bool
	duck, alpha, fade     float32
	frames, nextSteal     uint64
}

func New(f a.Format, limit int) *Mixer {
	if f.Rate < 8000 || f.Rate > 384000 || f.Channels < 1 || f.Channels > 32 || limit < 1 || limit > MaxVoices {
		panic("invalid mixer configuration")
	}
	m := &Mixer{format: f, limit: limit, duck: 1, alpha: float32(1 - math.Exp(-2*math.Pi*1000/float64(f.Rate))), fade: 1 / float32((f.Rate+199)/200)}
	for i := range m.gains {
		m.gains[i] = 1
	}
	m.graph.update(0)
	return m
}

// Submit is single producer, nonblocking. Render is the only consumer.
func (m *Mixer) Submit(c a.Command) bool {
	w := m.write.Load()
	if w-m.read.Load() >= Capacity {
		m.dropped.Add(1)
		return false
	}
	m.queue[w%Capacity] = c
	m.write.Store(w + 1)
	return true
}
func (m *Mixer) Dropped() uint64 { return m.dropped.Load() }

// Mixed is the number of voices mixed in the latest Render.
func (m *Mixer) Mixed() int { return int(m.mixed.Load()) }

// Audible reports whether the voice id was mixed in the latest Render.
// Call it from the goroutine that renders.
func (m *Mixer) Audible(id uint32) bool {
	for i := range m.voices {
		v := &m.voices[i]
		if v.Clip != nil && v.id == id {
			return v.active && !v.stopping
		}
	}
	return false
}

// SetStealHysteresis turns off the 3 dB margin and the half-second spacing
// between steals when on is false. Offline checks use it to show that the
// hysteresis is what keeps steals rare; call it before rendering.
func (m *Mixer) SetStealHysteresis(on bool) { m.eager = !on }

func (m *Mixer) Steals() uint64 { return m.steals.Load() }

// Starvations counts distinct empty-buffer intervals for built-in streams
// consumed by this mixer. It includes virtual cursors and excludes EOF.
func (m *Mixer) Starvations() uint64 { return m.gaps.Load() }

func valid(clip *a.Clip) bool {
	if clip != nil && clip.Stream != nil {
		return len(clip.PCM) == 0 && clip.LoopStart == 0 && clip.LoopEnd == 0
	}
	if clip == nil || clip.Rate < 1 || clip.Rate > 384000 || clip.Channels < 1 || clip.Channels > 2 || len(clip.PCM) == 0 || len(clip.PCM)%clip.Channels != 0 {
		return false
	}
	return clip.LoopEnd == 0 || clip.LoopStart >= 0 && clip.LoopStart < clip.LoopEnd && clip.LoopEnd <= len(clip.PCM)/clip.Channels
}
func finiteSample(x float32) bool { return x >= -math.MaxFloat32 && x <= math.MaxFloat32 }

func (m *Mixer) apply(c a.Command) {
	if c.Kind == a.Play || c.Kind == a.Move || c.Kind == a.Listener {
		s := c.Sound
		p := s.Pose.Position
		if !finiteSample(s.Pose.Yaw) || !finiteSample(p[0]) || !finiteSample(p[1]) || !finiteSample(p[2]) || !finiteSample(s.Gain) || !finiteSample(s.Near) || !finiteSample(s.Far) {
			m.dropped.Add(1)
			return
		}
	}
	switch c.Kind {
	case a.Pause:
		m.paused = c.Paused
	case a.Levels:
		for _, g := range c.Gains {
			if !finiteSample(g) {
				m.dropped.Add(1)
				return
			}
		}
		for i, g := range c.Gains {
			m.gains[i] = min(1, max(0, g))
		}
	case a.Door:
		if c.From >= rooms || c.To >= rooms {
			return
		}
		edge := uint8(1)
		if c.Closed {
			edge = 2
		}
		m.graph.links[c.From][c.To], m.graph.links[c.To][c.From] = edge, edge
		m.graph.update(m.listener.Room)
	case a.Listener:
		if c.Sound.Pose.Room >= rooms {
			return
		}
		if m.listener.Room != c.Sound.Pose.Room {
			m.graph.update(c.Sound.Pose.Room)
		}
		m.listener = c.Sound.Pose
	case a.Stop, a.Play, a.Move:
		var free *voice
		var slot int
		for i := range m.voices {
			v := &m.voices[i]
			if v.Clip == nil {
				// Leave delayed headphone samples intact when another
				// slot is available for a new source.
				if free == nil || m.paths != nil && m.paths[slot].tail > 0 && m.paths[i].tail == 0 {
					free = v
					slot = i
				}
				continue
			}
			if v.id != c.ID {
				continue
			}
			if c.Kind == a.Stop {
				v.stopping = true
				v.active = false
				return
			}
			if c.Kind == a.Move {
				if c.Sound.Pose.Room < rooms {
					v.Pose = c.Sound.Pose
					v.Gain = c.Sound.Gain
				}
				return
			}
			free = v
			slot = i
			break
		}
		if c.Kind != a.Play {
			return
		}
		if free == nil || !valid(c.Sound.Clip) || c.Sound.Bus >= a.Buses || c.Sound.Bus == a.Master || c.Sound.Pose.Room >= rooms {
			m.dropped.Add(1)
			return
		}
		if c.Sound.Clip.Stream != nil {
			consumer, native := c.Sound.Clip.Stream.(*Stream)
			if native && consumer == nil {
				m.dropped.Add(1)
				return
			}
			for i := range m.voices {
				v := &m.voices[i]
				if v == free || v.Clip == nil {
					continue
				}
				if v.Clip == c.Sound.Clip || (consumer != nil && v.Clip.Stream == consumer) {
					m.dropped.Add(1)
					return
				}
			}
		}
		if m.paths != nil {
			p := &m.paths[slot]
			p.renderer.Reset()
			p.tail = 0
		}
		*free = voice{id: c.ID, Sound: c.Sound}
	}
}
func (m *Mixer) spatial(v *voice, sin, cos float64) {
	gain := max(0, v.Gain) * m.gains[v.Bus]
	v.filtered = false
	pan := float32(0)
	if v.Spatial {
		p, q := v.Pose.Position, m.listener.Position
		x, y, z := float64(p[0]-q[0]), float64(p[1]-q[1]), float64(p[2]-q[2])
		dist := math.Sqrt(x*x + y*y + z*z)
		near := max(1, v.Near)
		gain *= near / max(near, float32(dist))
		if v.Far > near {
			gain *= min(1, max(0, (v.Far-float32(dist))/(v.Far-near)))
		}
		if dist > 0 {
			pan = float32((x*cos + z*sin) / dist)
		}
		if n := m.graph.closed[v.Pose.Room]; n != 0 {
			v.filtered = true
			gain *= .25
			if n > 1 {
				gain *= .25
			}
		}
	}
	v.level = gain
	v.left = gain * min(1, 1-pan)
	v.right = gain * min(1, 1+pan)
}
func better(x, y *voice) bool {
	return x.Priority > y.Priority || x.Priority == y.Priority && x.level > y.level
}
func (m *Mixer) selectVoices() {
	sin, cos := math.Sincos(float64(m.listener.Yaw))
	active := 0
	for i := range m.voices {
		v := &m.voices[i]
		if v.Clip == nil || v.stopping {
			continue
		}
		m.spatial(v, sin, cos)
		if m.paths != nil && v.Spatial {
			m.paths[i].aim(m.listener, v, sin, cos)
		}
		if v.active {
			active++
		}
	}
	for {
		var best, worst *voice
		for i := range m.voices {
			v := &m.voices[i]
			if v.Clip == nil || v.stopping {
				continue
			}
			if v.active {
				if worst == nil || better(worst, v) {
					worst = v
				}
			} else if best == nil || better(v, best) {
				best = v
			}
		}
		if best == nil {
			m.mixed.Store(int32(active))
			return
		}
		if active < m.limit {
			best.active = true
			active++
			continue
		}
		margin := float32(1.412538)
		if m.eager {
			margin = 1
		}
		if !m.eager && m.frames < m.nextSteal || best.Priority < worst.Priority || best.Priority == worst.Priority && best.level <= worst.level*margin {
			m.mixed.Store(int32(active))
			return
		}
		worst.active = false
		best.active = true
		m.nextSteal = m.frames + uint64(m.format.Rate/2)
		m.steals.Add(1)
		if !m.eager {
			m.mixed.Store(int32(active))
			return
		}
	}
}
func (m *Mixer) next(v *voice, audible bool) (float32, float32) {
	rate := m.format.Rate
	if stream := v.Clip.Stream; stream != nil {
		var l, r float32
		var done bool
		if s, ok := stream.(*Stream); ok {
			l, r, done = s.next(rate, &m.gaps)
		} else {
			l, r, done = stream.Next(rate)
		}
		if done {
			*v = voice{}
		}
		return l, r
	}
	if !audible {
		v.advance(rate)
		return 0, 0
	}
	return v.sample(0), v.sample(1)
}

func (v *voice) advance(rate int) {
	c := v.Clip
	v.phase += float64(c.Rate) / float64(rate)
	if c.LoopEnd > 0 && v.phase >= float64(c.LoopEnd) {
		v.phase = float64(c.LoopStart) + math.Mod(v.phase-float64(c.LoopEnd), float64(c.LoopEnd-c.LoopStart))
	} else if v.phase >= float64(len(c.PCM)/c.Channels) {
		*v = voice{}
	}
}
func (v *voice) sample(channel int) float32 {
	c := v.Clip
	i := int(v.phase)
	j := i + 1
	if j == c.LoopEnd {
		j = c.LoopStart
	} else if j >= len(c.PCM)/c.Channels {
		j = i
	}
	k := min(channel, c.Channels-1)
	x, y := c.PCM[i*c.Channels+k], c.PCM[j*c.Channels+k]
	return x + (y-x)*float32(v.phase-float64(i))
}

// Render fills interleaved float PCM. Virtual loops keep their sample
// clock while bypassing decode, filters and accumulation.
func (m *Mixer) Render(dst []float32) {
	clear(dst)
	for r, w := m.read.Load(), m.write.Load(); r < w; r++ {
		i := r % Capacity
		m.apply(m.queue[i])
		m.queue[i] = a.Command{}
		m.read.Store(r + 1)
	}
	if m.paused {
		return
	}
	m.selectVoices()
	channels := m.format.Channels
	for len(dst) >= channels {
		n := min(blockFrames, len(dst)/channels) * channels
		m.renderBlock(dst[:n])
		dst = dst[n:]
	}
}
func limit(x float32) float32 {
	if !finiteSample(x) {
		return 0
	}
	if x < -.9 {
		return -limit(-x)
	}
	if x <= .9 {
		return x
	}
	return .9 + .1*(x-.9)/(.1+x-.9)
}
