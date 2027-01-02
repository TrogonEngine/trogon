// Package mixer mixes immutable PCM clips on a single device thread.
package mixer

import (
	"math"
	"sync/atomic"

	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

const (
	Capacity  = 256
	MaxVoices = 128
)

type voice struct {
	a.Sound
	id                         uint32
	phase                      float64
	level                      float32
	place                      glide // left and right gain, and the share of the door's filter
	filter                     [2]float32
	envelope                   float32
	active, filtered, stopping bool

	native    *Stream // the clip's own Stream, read in blocks
	speed     float64 // phase steps per frame, relative to the clip's own rate
	ratio     float64 // speed with the Doppler pitch
	rate      int     // what a stream is asked for
	track     motion  // the pose, for a velocity the commands leave out
	pitch     ramp    // the Doppler ratio
	tuned     bool    // pitch has its first ratio
	swell     float64 // authored fade, on top of the envelope
	swellStep float64
	rank      float32 // level with the fade, for choosing voices
	looped    bool

	room, sendRoom  uint8 // where the send belongs, and where it still goes
	send, sendLevel float32
	wired           bool // send has its first level
}
type Mixer struct {
	paths                 *[MaxVoices]spatialPath
	tap                   *tap // a Recorder listens to each voice
	scratch               mixScratch
	queue                 [Capacity]a.Command
	kits                  [Capacity]*kit
	made                  made
	strips                [a.Buses]strip
	reverbs               [rooms]*reverb
	speakers              [][2]uint8
	mode                  string
	rate                  atomic.Int64 // format.Rate, for the producer
	read, write           atomic.Uint64
	dropped, steals, gaps atomic.Uint64
	mixed                 atomic.Int32
	format                a.Format
	listener              a.Pose
	heard                 motion // the listener's
	doppler               a.Doppler
	now, nowAt            uint64 // the tick of the latest command that has one, and its frame
	graph                 graph
	gains                 [a.Buses]float32
	pauseGain             ramp   // final fade before freezing playback
	master                ramp   // the level of the master bus on its way to gains
	hush                  uint64 // frames since the mix last had a sound in it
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
	m := &Mixer{format: f, limit: limit, duck: 1, doppler: a.Doppler{Factor: 1, TickRate: 60}}
	m.alpha, m.fade = rateConstants(f.Rate)
	m.master.aim(1, 0)
	m.pauseGain.aim(1, 0)
	m.hush = 1 << 40
	for i := range m.gains {
		m.gains[i] = 1
	}
	m.graph.update(0)
	m.rate.Store(int64(f.Rate))
	m.speakers = [][2]uint8{{0, 1}}
	m.strips[a.Music].split = true // ducked on its own
	return m
}

// rateConstants returns the 1 kHz occlusion filter and the 5 ms voice fade.
func rateConstants(rate int) (alpha, fade float32) {
	return float32(1 - math.Exp(-2*math.Pi*1000/float64(rate))), 1 / float32(fadeFrames(rate))
}

func fadeFrames(rate int) int { return (rate + 199) / 200 }

// Submit is single producer, nonblocking. Render is the only consumer. The
// first delay or limiter in a slot and the first reverb of a room allocate
// here, in the producer.
func (m *Mixer) Submit(c a.Command) bool {
	w := m.write.Load()
	if w-m.read.Load() >= Capacity {
		m.dropped.Add(1)
		return false
	}
	m.queue[w%Capacity] = c
	m.kits[w%Capacity] = m.equip(&m.queue[w%Capacity])
	m.write.Store(w + 1)
	return true
}
func (m *Mixer) Dropped() uint64 { return m.dropped.Load() }

// Mixed is the number of voices mixed in the latest Render.
func (m *Mixer) Mixed() int { return int(m.mixed.Load()) }

// Audible reports whether the voice id was mixed in the latest Render.
// Call it from the goroutine that renders.
func (m *Mixer) Audible(id uint32) bool {
	v := m.find(id)
	return v != nil && v.active
}

// SetStealHysteresis turns off the 3 dB margin and the half-second spacing
// between steals of equal priority when on is false. Offline checks use it to
// show that the hysteresis is what keeps steals rare; call it before rendering.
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

func (m *Mixer) apply(c *a.Command, k *kit) {
	s := &c.Sound
	if c.Kind == a.Play || c.Kind == a.Move || c.Kind == a.Listener {
		p, u := s.Pose.Position, s.Pose.Velocity
		if !finiteSample(s.Pose.Yaw) || !finiteSample(p[0]) || !finiteSample(p[1]) || !finiteSample(p[2]) ||
			!finiteSample(u[0]) || !finiteSample(u[1]) || !finiteSample(u[2]) {
			m.dropped.Add(1)
			return
		}
	}
	// Commands may reuse a Sound. Check only fields read by this kind.
	if (c.Kind == a.Play || c.Kind == a.Move) && (!finiteSample(s.Gain) || !finiteSample(s.Send) || !finiteSample(s.Speed) || s.Speed < 0) ||
		c.Kind == a.Play && (!finiteSample(s.Near) || !finiteSample(s.Far) || !finiteSample(s.FadeIn)) ||
		(c.Kind == a.Play || c.Kind == a.Stop) && !finiteSample(s.FadeOut) {
		m.dropped.Add(1)
		return
	}
	if c.Tick != 0 {
		m.now, m.nowAt = c.Tick, m.frames
	}
	switch c.Kind {
	case a.Pause:
		if c.Paused == m.paused {
			return
		}
		m.paused = c.Paused
		if !m.paused {
			m.pauseGain.aim(1, fadeFrames(m.format.Rate))
			return
		}
		// With no playing voice, freeze immediately. In particular, keep
		// any delayed headphone samples for the first frame after resume.
		for i := range m.voices {
			if m.voices[i].envelope > 0 {
				m.pauseGain.aim(0, fadeFrames(m.format.Rate))
				return
			}
		}
		m.pauseGain.aim(1, 0)
	case a.SetDoppler:
		if !m.setDoppler(c.Doppler) {
			m.dropped.Add(1)
		}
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
		frames := fadeFrames(m.format.Rate)
		if m.hush >= uint64(frames) {
			frames = 0 // nothing to click, and a sound played next must not slip through
		}
		m.master.aim(float64(m.gains[a.Master]), frames)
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
		m.transmit()
	case a.Listener:
		if c.Sound.Pose.Room >= rooms {
			return
		}
		if m.listener.Room != c.Sound.Pose.Room {
			m.graph.update(c.Sound.Pose.Room)
			m.transmit()
		}
		m.listener = c.Sound.Pose
		m.heard.follow(c.Sound.Pose, c.Tick, m.teleport())
	case a.SetChain:
		m.setChain(c, k)
	case a.SetReverb:
		m.setReverb(c, k)
	case a.Stop:
		if v := m.find(c.ID); v != nil {
			m.stop(v, s.FadeOut)
		}
	case a.Move:
		if v := m.find(c.ID); v != nil && s.Pose.Room < rooms {
			v.Pose = s.Pose
			v.track.follow(s.Pose, c.Tick, m.teleport())
			v.Gain = s.Gain
			v.Send = s.Send
			v.setSpeed(s.Speed)
		}
	case a.Play:
		if !m.start(c) {
			m.dropped.Add(1)
		}
	}
}

// find returns the voice that commands with this ID reach. One in its last
// few milliseconds has left its ID to the next sound.
func (m *Mixer) find(id uint32) *voice {
	for i := range m.voices {
		if v := &m.voices[i]; v.Clip != nil && v.id == id && !v.stopping {
			return v
		}
	}
	return nil
}

// start gives a sound a voice, and reports false if it cannot have one.
func (m *Mixer) start(c *a.Command) bool {
	s := &c.Sound
	if !valid(s.Clip) || s.Bus >= a.Buses || s.Bus == a.Master || s.Pose.Room >= rooms {
		return false
	}
	consumer, native := s.Clip.Stream.(*Stream)
	if native && consumer == nil {
		return false
	}
	free, old, reader, ending := -1, -1, -1, -1
	for i := range m.voices {
		v := &m.voices[i]
		if v.Clip == nil {
			// Leave delayed headphone samples intact when another
			// slot is available for a new source.
			if free < 0 || m.paths != nil && m.paths[free].tail > 0 && m.paths[i].tail == 0 {
				free = i
			}
			continue
		}
		same := v.id == c.ID && !v.stopping
		if same {
			old = i
		}
		if s.Clip.Stream != nil && (v.Clip == s.Clip || native && v.Clip.Stream == consumer) {
			// Two voices cannot read one stream, not even while one ends.
			if !same && !v.stopping {
				return false
			}
			reader = i
		}
		if v.stopping && (ending < 0 || v.envelope < m.voices[ending].envelope) {
			ending = i
		}
	}
	switch {
	case reader >= 0:
		free = reader
	case old >= 0 && (free < 0 || m.voices[old].envelope == 0):
		free = old
	case free < 0:
		// A new sound matters more than the last milliseconds of an old one.
		free = ending
	}
	if free < 0 {
		// With every slot occupied, reclaim only a silent virtual voice.
		// At equal priority an existing sound keeps its cursor.
		for i := range m.voices {
			v := &m.voices[i]
			if v.active || v.envelope > 0 || v.Priority >= s.Priority {
				continue
			}
			if free < 0 || better(&m.voices[free], v) {
				free = i
			}
		}
		if free < 0 {
			return false
		}
	}
	if old >= 0 && old != free {
		// The sound that had the ID fades out beside the new one.
		m.voices[old].stopping, m.voices[old].active = true, false
	}
	if m.paths != nil {
		p := &m.paths[free]
		p.renderer.Reset()
		p.tail = 0
	}
	v := &m.voices[free]
	*v = voice{id: c.ID, Sound: *s, swell: 1, native: consumer}
	v.track.reset(s.Pose, c.Tick)
	v.pitch = ramp{value: 1, target: 1}
	v.setSpeed(s.Speed)
	if s.FadeIn > 0 {
		v.swell, v.swellStep = 0, m.fadeStep(s.FadeIn)
	}
	return true
}

func (m *Mixer) spatial(v *voice, sin, cos float64) {
	gain := max(0, v.Gain) * m.gains[v.Bus]
	v.filtered = false
	pan := float32(0)
	v.room = m.listener.Room
	sent := gain
	if v.Spatial {
		v.room = v.Pose.Room
		p, q := v.Pose.Position, m.listener.Position
		x, y, z := float64(p[0]-q[0]), float64(p[1]-q[1]), float64(p[2]-q[2])
		dist := math.Sqrt(x*x + y*y + z*z)
		near, away := v.Near, float32(dist)
		if near <= 0 {
			near = 1
		}
		gain *= near / max(near, away)
		if v.Far > 0 && away >= v.Far {
			gain = 0
		} else if v.Far > near {
			gain *= min(1, (v.Far-away)/(v.Far-near))
		}
		if dist > 0 {
			pan = float32((x*cos + z*sin) / dist)
		}
		// Doors act on the room's reverb as a whole, not on what enters it.
		sent = gain
		if n := m.graph.closed[v.Pose.Room]; n != 0 {
			v.filtered = true
			gain *= .25
			if n > 1 {
				gain *= .25
			}
		}
	}
	v.sendLevel = 0
	if v.Send > 0 && m.reverbs[v.room].live() {
		v.sendLevel = min(16, sent*min(1, v.Send))
	}
	if !v.wired {
		v.send, v.sendRoom, v.wired = v.sendLevel, v.room, true
	}
	v.level = gain
	goal := [5]float64{float64(gain * min(1, 1-pan)), float64(gain * min(1, 1+pan))}
	if m.paths != nil && v.Spatial {
		goal = [5]float64{} // the path's renderer moves the gain
	}
	if v.filtered {
		goal[2] = 1
	}
	// A jump of the level would click. A silent voice has nothing to hide.
	frames := fadeFrames(m.format.Rate)
	if v.envelope == 0 {
		frames = 0
	}
	v.place.aim(goal, frames)
}

// teleport is the fastest derived motion, in metres per tick.
func (m *Mixer) teleport() float64 { return teleport / float64(m.doppler.TickRate) }

func better(x, y *voice) bool {
	return x.Priority > y.Priority || x.Priority == y.Priority && x.rank > y.rank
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
		v.rank = v.level * float32(v.swell)
		m.tune(v, m.shift(v))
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
		// Spacing and margin keep voices of one priority from swapping back
		// and forth. A higher priority never waits.
		if best.Priority == worst.Priority {
			margin := float32(1.412538)
			if m.eager {
				margin = 1
			}
			if !m.eager && m.frames < m.nextSteal || best.rank <= worst.rank*margin {
				m.mixed.Store(int32(active))
				return
			}
			m.nextSteal = m.frames + uint64(m.format.Rate/2)
		} else if best.Priority < worst.Priority {
			m.mixed.Store(int32(active))
			return
		}
		worst.active = false
		best.active = true
		m.steals.Add(1)
	}
}
func (m *Mixer) next(v *voice, audible bool) (float32, float32) {
	if stream := v.Clip.Stream; stream != nil {
		rate := v.rate
		var l, r float32
		var done bool
		if s := v.native; s != nil {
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
		v.advance(m.format.Rate)
		return 0, 0
	}
	// A mono clip reads the same frame for both sides.
	if v.ratio != 1 {
		l := v.cubic(0)
		if v.Clip.Channels == 1 {
			return l, l
		}
		return l, v.cubic(1)
	}
	l := v.sample(0)
	if v.Clip.Channels == 1 {
		return l, l
	}
	return l, v.sample(1)
}

func (v *voice) advance(rate int) {
	c := v.Clip
	v.phase += float64(c.Rate) / float64(rate) * v.ratio
	if c.LoopEnd > 0 && v.phase >= float64(c.LoopEnd) {
		v.phase = float64(c.LoopStart) + math.Mod(v.phase-float64(c.LoopEnd), float64(c.LoopEnd-c.LoopStart))
		v.looped = true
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

func (m *Mixer) drain() {
	for r, w := m.read.Load(), m.write.Load(); r < w; r++ {
		i := r % Capacity
		m.apply(&m.queue[i], m.kits[i])
		m.queue[i], m.kits[i] = a.Command{}, nil
		m.read.Store(r + 1)
	}
}

// Render fills interleaved float PCM. Virtual loops keep their sample
// clock while bypassing decode, filters and accumulation.
func (m *Mixer) Render(dst []float32) {
	clear(dst)
	m.drain()
	channels := m.format.Channels
	if m.paused {
		if m.pauseGain.left == 0 {
			return
		}
		dst = dst[:min(len(dst), m.pauseGain.left*channels)]
	}
	m.selectVoices()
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
