package mixer

import (
	"math"

	"github.com/trogonengine/trogon/audio/audio3d"
	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

const (
	// A derived speed above this is a jump, such as a respawn or a cut,
	// and counts as standing still rather than as a burst of pitch.
	teleport = 100 // metres per second
	// dopplerGlide is how long the pitch takes to reach a new ratio.
	dopplerGlide = .03 // seconds
	// lull is how long commands may stay away before the frames count as
	// ticks. A device can ask for a whole buffer at once, and the moves of
	// that time then come late; the longest default buffer is this long.
	lull = .25 // seconds
)

// motion follows the pose of a sound or of the listener, to give it a
// velocity when its commands carry none. Only command ticks enter it while
// commands arrive, so the result does not depend on when the device calls
// Render.
type motion struct {
	at    [3]float32 // the latest position
	tick  uint64     // of at
	span  uint64     // ticks between the last two positions, zero before
	step  [3]float64 // metres per tick over span
	given [3]float32 // the caller's velocity, metres per second
	seen  bool
}

func (t *motion) reset(p a.Pose, tick uint64) {
	*t = motion{at: p.Position, tick: tick, given: p.Velocity, seen: true}
}

// follow takes the next pose. A tick that goes back, as after loading a
// save, starts over; a second pose on the same tick replaces the first.
// limit is the teleport speed in metres per tick.
func (t *motion) follow(p a.Pose, tick uint64, limit float64) {
	if !t.seen || tick < t.tick {
		t.reset(p, tick)
		return
	}
	t.given = p.Velocity
	if tick == t.tick {
		t.at = p.Position
		return
	}
	span := tick - t.tick
	var step [3]float64
	var d2 float64
	for i := range step {
		step[i] = (float64(p.Position[i]) - float64(t.at[i])) / float64(span)
		d2 += step[i] * step[i]
	}
	if d2 > limit*limit {
		step = [3]float64{}
	}
	t.at, t.tick, t.span, t.step = p.Position, tick, span, step
}

// velocity at the tick now, in metres per second, scaled by factor. A
// derived velocity lapses when the pose has not moved for twice its last
// interval: the caller stopped sending moves because the sound stopped.
func (t *motion) velocity(now uint64, rate, factor float64) audio3d.Vec3 {
	if g := t.given; g != [3]float32{} {
		return audio3d.Vec3{X: float64(g[0]) * factor, Y: float64(g[1]) * factor, Z: float64(g[2]) * factor}
	}
	if t.span == 0 || now < t.tick || now-t.tick > 2*t.span {
		return audio3d.Vec3{}
	}
	s := rate * factor
	return audio3d.Vec3{X: t.step[0] * s, Y: t.step[1] * s, Z: t.step[2] * s}
}

// setDoppler takes a checked Doppler command.
func (m *Mixer) setDoppler(d a.Doppler) bool {
	if !finiteSample(d.Factor) || !finiteSample(d.TickRate) || d.Factor < 0 || d.Factor > 4 || d.TickRate < 0 || d.TickRate > 10000 || d.TickRate > 0 && d.TickRate < 1 {
		return false
	}
	if d.TickRate == 0 {
		d.TickRate = 60
	}
	m.doppler = d
	return true
}

// shift is the Doppler playback ratio of a voice, 1 when it has none.
func (m *Mixer) shift(v *voice) float64 {
	if !v.Spatial || v.NoDoppler || m.doppler.Factor == 0 {
		return 1
	}
	rate, factor := float64(m.doppler.TickRate), float64(m.doppler.Factor)
	now := m.now
	if idle := float64(m.frames-m.nowAt)/float64(m.format.Rate) - lull; idle > 0 {
		// The last move may have been the last command too.
		now += uint64(idle * rate)
	}
	heard, moving := m.heard.velocity(now, rate, factor), v.track.velocity(now, rate, factor)
	if heard == (audio3d.Vec3{}) && moving == (audio3d.Vec3{}) {
		return 1
	}
	l := audio3d.Listener{Position: point(m.listener.Position)}
	ratio, err := l.Doppler(audio3d.Point{Position: point(v.Pose.Position)}, heard, moving, 0)
	if err != nil {
		return 1
	}
	return ratio
}

// tune aims the voice's pitch at a new Doppler ratio. The first ratio of a
// voice is immediate; later ones glide, so the waveform never jumps.
func (m *Mixer) tune(v *voice, ratio float64) {
	if !v.tuned {
		v.pitch.aim(ratio, 0)
		v.tuned = true
	} else {
		v.pitch.aim(ratio, max(1, int(dopplerGlide*float64(m.format.Rate))))
	}
	v.retune(m.format.Rate)
}

// retune derives the playback step, and the rate asked of a stream, from
// the authored speed and the Doppler pitch.
func (v *voice) retune(rate int) {
	v.ratio = v.speed * v.pitch.value
	if v.Clip == nil || v.Clip.Stream == nil {
		return
	}
	v.rate = rate
	if v.ratio != 1 {
		v.rate = int(math.Round(float64(rate) / v.ratio))
	}
}
