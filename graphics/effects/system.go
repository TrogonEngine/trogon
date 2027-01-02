package effects

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Pose places an effect in the world. A zero Rotation is no rotation.
type Pose struct {
	Position mgl32.Vec3
	Rotation mgl32.Quat
}

// Play is one playback of a System.
type Play struct {
	// ID seeds the particles and orders the sources for the renderer. Source i
	// draws as emitter ID+i, so leave a gap of System.Sources between plays.
	ID uint32
	// Start is the tick of the first cycle. Stop, when set, is the tick from
	// which nothing more is born; particles already alive finish.
	Start, Stop uint64
	Pose        Pose
	// Follow, when set, replaces Pose for a moving effect. It must be a pure
	// function of the tick: it is asked for past ticks, where particles were
	// born, and during a prewarm for ticks before Start, even negative ones.
	Follow func(tick float64) Pose
	// Modify, when set, changes each particle before it is drawn. It must be a
	// pure function of the particle it is given, or pauses and replays differ.
	// Bounds does not know about it.
	Modify func(Particle) Particle
	// Weather samples world-space flow and terrain before Modify. Include
	// the extra drift and ripple radius when culling by Bounds.
	Weather *Weather
	// WeatherCache, when set, makes frames that follow each other cheaper to
	// sample under Weather. It never changes the picture.
	WeatherCache *WeatherCache
	// Textures returns the renderer's texture of a look's texture name, or
	// 0 when it has none yet. It is called once per source and frame.
	Textures func(name string) gfx.TextureID
}

// Particle is one live particle, as [Play.Modify] sees it.
type Particle struct {
	Source string
	// Age is the share of its life that has passed, Seconds the time since its
	// birth, and Seed a number in [0, 1) that stays with it.
	Age, Seconds, Seed float32
	// Position and Velocity are in world space.
	Position, Velocity mgl32.Vec3
	HalfSize           mgl32.Vec2
	Spin               float32
	Color              mgl32.Vec4
	Hide               bool
}

// System is a validated Effect. It holds no particles: a frame depends only
// on the Play, tick and alpha. It is safe for concurrent use.
type System struct {
	effect Effect
	peak   int
}

// New validates an effect and copies it into a System.
func New(e Effect) (*System, error) {
	if err := e.Validate(); err != nil {
		return nil, err
	}
	sys := &System{effect: e.clone()}
	for i := range sys.effect.Sources {
		s := &sys.effect.Sources[i]
		if s.Direction != (mgl32.Vec3{}) {
			s.Direction = s.Direction.Normalize()
		}
		sys.peak += s.peak()
	}
	return sys, nil
}

// Sources returns the number of sources, and so of emitter IDs, per Play.
func (sys *System) Sources() int { return len(sys.effect.Sources) }

// Peak bounds the number of live particles in one Play. Reserve that many
// extra Billboards. Looks and Lights need their own capacity for up to one
// look per source and one light per glow. Weather ripples need one extra look.
func (sys *System) Peak() int { return sys.peak }

// Append adds the particles alive at a simulation tick and fractional tick
// alpha in [0, 1), their looks and the lights of the effect's glows. The renderer sorts them, so their order carries no meaning,
// but it is the same for the same arguments.
func (sys *System) Append(p *gfx.FramePacket, play Play, tick uint64, alpha float32) {
	var trails []sourceTrails
	var epoch uint64
	if c := play.WeatherCache; c != nil && play.Weather != nil && c.begin(play.Weather, len(sys.effect.Sources)) {
		defer c.mu.Unlock()
		trails, epoch = c.sources, c.epoch
	}
	for i := range sys.effect.Sources {
		s := &sys.effect.Sources[i]
		var st *sourceTrails
		if trails != nil && s.weathered(play.Weather, sys.effect.Flat) {
			st = &trails[i]
			st.bind(s, epoch)
		}
		s.append(p, &play, play.ID+uint32(i), tick, alpha, sys.effect.Flat, st)
	}
	for i := range sys.effect.Glows {
		sys.effect.Glows[i].append(p, &play, play.ID+uint32(i), float64(tick)+float64(alpha))
	}
}

func (play *Play) at(tick float64) Pose {
	pose := play.Pose
	if play.Follow != nil {
		pose = play.Follow(tick)
	}
	if pose.Rotation == (mgl32.Quat{}) {
		pose.Rotation = mgl32.QuatIdent()
	} else {
		pose.Rotation = pose.Rotation.Normalize()
	}
	return pose
}

func (s *Source) append(p *gfx.FramePacket, play *Play, id uint32, tick uint64, alpha float32, flat bool, trails *sourceTrails) {
	if tick < play.Start {
		return
	}
	// Source time counts whole ticks from the start of the first cycle.
	now := tick - play.Start + uint64(s.Prewarm)
	stop := uint64(math.MaxUint64)
	if play.Stop != 0 {
		if play.Stop <= play.Start {
			return
		}
		stop = play.Stop - play.Start + uint64(s.Prewarm)
	}
	pose := play.at(float64(tick) + float64(alpha))
	e := emission{s: s, p: p, play: play, id: id, flat: flat, weather: s.weathered(play.Weather, flat), trails: trails, pose: pose, center: pose.apply(s.middle()),
		origin: float64(play.Start) - float64(s.Prewarm)}

	period, life := s.period(), s.maxLife()
	last := now / period
	if s.Loops > 0 {
		last = min(last, uint64(s.Loops)-1)
	}
	first := uint64(0)
	if reach := uint64(math.Ceil(life)) + uint64(s.Duration); now > reach {
		first = (now - reach) / period
	}
	for c := first; c <= last; c++ {
		start := c * period
		if start >= stop {
			break
		}
		e.cycle, e.start = c, start
		e.until = float64(stop - start)
		e.now = float64(now-start) + float64(alpha)
		if s.Count > 0 {
			// One extra at each end absorbs rounding; emit checks the age.
			step := float64(s.Duration) / float64(s.Count)
			lo := max(0, int(math.Floor((e.now-life)/step)))
			hi := min(s.Count-1, int(min(e.now/step, float64(s.Count)))+1)
			for k := lo; k <= hi; k++ {
				if trails != nil {
					e.trail = trails.ofStream(c, k)
				}
				e.emit(0, uint32(k), float64(k)*step)
			}
		}
		before := 0 // Particles of the earlier bursts.
		for b, burst := range s.Bursts {
			slot := before
			before += burst.Count
			if age := e.now - float64(burst.At); age < 0 || age >= life {
				continue
			}
			for k := range burst.Count {
				if trails != nil {
					e.trail = trails.ofBurst(c, slot+k)
				}
				e.emit(uint32(b)+1, uint32(k), float64(burst.At))
			}
		}
	}
}

// emission is one source's cycle being sampled.
type emission struct {
	s            *Source
	p            *gfx.FramePacket
	play         *Play
	id           uint32
	look         uint32 // Index in the packet plus one; set by the first particle.
	looked, flat bool
	weather      bool // Whether Play.Weather moves this source.
	trails       *sourceTrails
	trail        *trail // Of the particle to emit; nil without a cache.
	pose         Pose
	center       mgl32.Vec3
	origin       float64 // Tick at which the first cycle starts.
	cycle, start uint64
	now, until   float64 // Ticks since start.
}

func (e *emission) emit(stream, index uint32, birth float64) {
	s := e.s
	age := e.now - birth
	if age < 0 || birth >= e.until {
		return
	}
	r := seed(e.id, e.cycle, stream, index)
	motionID, identity := uint64(r)+1, r
	life := float64(s.Lifetime) * (1 + float64(s.Vary.Lifetime)*r.signed())
	if age >= life {
		return
	}
	speed := float64(s.Speed) * (1 + float64(s.Vary.Speed)*r.signed())
	size := float32(1 + float64(s.Vary.Size)*r.signed())
	bright := float32(1 + float64(s.Vary.Brightness)*r.signed())
	pos, dir := s.Shape.born(&r, e.flat)
	if s.Direction != (mgl32.Vec3{}) {
		if dir = vec(s.Direction); e.flat {
			dir = dir.fan(float64(s.Spread), &r)
		} else {
			dir = dir.tilt(float64(s.Spread), &r)
		}
	}
	pos = pos.add(vec(s.Offset))
	at := Pose{Rotation: mgl32.QuatIdent()}
	if !s.Local {
		at = e.pose
		if e.play.Follow != nil {
			at = e.play.at(e.origin + float64(e.start) + birth)
		}
		pos = vec(at.apply(pos.f32()))
		dir = vec(at.Rotation.Rotate(dir.f32()))
	}
	t := age / 60
	var phase vec3
	if s.Wobble.Frequency > 0 {
		for j := range phase {
			phase[j] = 2 * math.Pi * r.unit()
		}
	}
	var hit impact
	var vel vec3
	var ok bool
	if e.weather {
		born := e.origin + float64(e.start) + birth
		if e.trail != nil {
			e.trail.own(identity, born, at, e.trails.epoch)
		}
		pos, vel, hit, ok = e.play.Weather.trace(s, pos, dir.mul(speed), phase, born, t, life/60, e.trail)
	} else {
		pos, vel, ok = s.flight(pos, dir.mul(speed), phase, t)
	}
	if !ok {
		return
	}
	if s.Swirl != 0 {
		axis := mgl32.Vec3{0, 1, 0}
		if e.flat {
			axis = mgl32.Vec3{0, 0, 1}
		}
		around, centre := vec(at.Rotation.Rotate(axis)), vec(at.apply(s.Offset))
		rate := float64(s.Swirl)
		arm := pos.add(centre.mul(-1)).turn(around, rate*t)
		pos = centre.add(arm)
		vel = vel.turn(around, rate*t).add(around.cross(arm).mul(rate))
	}
	var spin float64
	if s.Spin != (Spin{}) {
		spin = float64(s.Spin.Angle)*r.signed() + float64(s.Spin.Rate)*r.signed()*t
	}
	u := float32(age / life)
	color := s.Color
	for j, f := range colorAt(s.ColorOver, u) {
		color[j] *= f
	}
	for j := range 3 {
		color[j] *= bright
	}
	q := Particle{Source: s.Name, Age: u, Seconds: float32(t), Seed: min(float32(r.unit()), 1-1./(1<<24)),
		Position: pos.f32(), Velocity: vel.f32(),
		HalfSize: s.Size.Mul(size * sizeAt(s.SizeOver, u)), Spin: float32(spin), Color: color}
	if s.Local {
		q.Position, q.Velocity = e.pose.apply(q.Position), e.pose.Rotation.Rotate(q.Velocity)
	}
	if e.play.Modify != nil {
		if q = e.play.Modify(q); q.Hide {
			return
		}
	}
	if hit.ripple {
		hit.append(e.p, e.id, s.Layer, q)
		return
	}
	if !e.looked {
		e.look, e.looked = s.Look.index(e.p, e.play.Textures), true
	}
	b := gfx.Billboard{MotionID: motionID,
		Position: q.Position, Center: e.center, HalfSize: q.HalfSize, Color: q.Color, Emitter: e.id, Layer: s.Layer,
		Look: e.look, Age: q.Age, Seconds: q.Seconds, Seed: q.Seed, Spin: q.Spin,
	}
	switch {
	case s.Facing == FaceGround:
		sin, cos := math.Sincos(float64(q.Spin))
		rotation := at.Rotation
		if s.Local {
			rotation = e.pose.Rotation
		}
		b.Right = rotation.Rotate(mgl32.Vec3{float32(cos), 0, -float32(sin)})
		b.Up = rotation.Rotate(mgl32.Vec3{-float32(sin), 0, -float32(cos)})
	case s.Stretch > 0:
		if v := q.Velocity.Len(); v > 1e-4 {
			b.Up = q.Velocity.Mul(1 / v)
			b.HalfSize[1] += v * s.Stretch
		}
	}
	e.p.Billboards = append(e.p.Billboards, b)
}

// weathered reports whether w moves the particles of the source.
func (s *Source) weathered(w *Weather, flat bool) bool {
	return w != nil && !flat && !s.Local && s.Floor == nil && s.Swirl == 0 && (w.Height != nil || w.Flow != nil)
}

func (s *Source) flight(p, v, phase vec3, t float64) (vec3, vec3, bool) {
	pos, vel, ok := s.move(p, v, t)
	if s.Wobble.Frequency > 0 {
		for j, a := range s.Wobble.Amplitude {
			if a != 0 {
				pos[j] += float64(a) * (math.Sin(2*math.Pi*float64(s.Wobble.Frequency)*t+phase[j]) - math.Sin(phase[j]))
			}
		}
	}
	return pos, vel, ok
}

// move returns a particle's position and velocity t seconds after birth, and
// false once a killing floor has taken it.
func (s *Source) move(p, v vec3, t float64) (pos, vel vec3, alive bool) {
	if s.Floor != nil {
		return s.Floor.move(p, v, -float64(s.Acceleration[1]), t)
	}
	k := float64(s.Drag)
	f, g := drag(k, t)
	a := s.pull()
	for j := range p {
		p[j] += v[j]*f + a[j]*g
		v[j] += (a[j] - k*v[j]) * f // From the integral of v' = a - k*v.
	}
	return p, v, true
}

// pull is the acceleration of a particle at rest: wind acts through drag.
func (s *Source) pull() vec3 { return vec(s.Acceleration).add(vec(s.Wind).mul(float64(s.Drag))) }

// drag returns the factors of the initial velocity and of a constant
// acceleration in the solution of v' = a - k*v after t seconds.
func drag(k, t float64) (f, g float64) {
	x := k * t
	if x < 1e-4 {
		return t * (1 - x/2 + x*x/6), t * t * (.5 - x/6 + x*x/24)
	}
	f = -math.Expm1(-x) / k
	return f, (t - f) / k
}

// move follows the ballistic arcs between bounces under gravity g.
func (fl *Floor) move(p, v vec3, g, t float64) (pos, vel vec3, alive bool) {
	floor := float64(fl.Height)
	p[1] = max(p[1], floor)
	h := p[1] - floor
	hit := math.Sqrt(v[1]*v[1] + 2*g*h) // Speed of the first impact.
	span := (v[1] + hit) / g
	for n := 0; t >= span; n++ {
		if fl.Kill {
			return p, v, false
		}
		p[0] += v[0] * span
		p[2] += v[2] * span
		p[1], t = floor, t-span
		hit *= float64(fl.Bounce)
		v = vec3{v[0] * (1 - float64(fl.Friction)), hit, v[2] * (1 - float64(fl.Friction))}
		span = 2 * hit / g
		if n == maxBounces-1 || span < 1./240 {
			return p, vec3{}, true
		}
	}
	p[0] += v[0] * t
	p[2] += v[2] * t
	p[1] = max(floor, p[1]+v[1]*t-.5*g*t*t)
	v[1] -= g * t
	return p, v, true
}

// middle is the average position half way through a life, before the pose. All
// of a source's particles share it, so the renderer keeps them together.
func (s *Source) middle() mgl32.Vec3 {
	f, g := drag(float64(s.Drag), float64(s.Lifetime)/120)
	v := vec(s.Direction)
	if s.Shape.Kind == Cone && s.Direction == (mgl32.Vec3{}) {
		v = vec3{0, 1, 0}
	}
	return vec(s.Offset).add(v.mul(float64(s.Speed) * f)).add(s.pull().mul(g)).f32()
}

// Bounds returns a box that holds the unmodified billboards of a Play at
// pose, before Weather and Modify. For a moving Play, join the boxes of the poses it
// had over the longest particle life.
func (sys *System) Bounds(pose Pose) (lo, hi mgl32.Vec3) {
	pose = (&Play{Pose: pose}).at(0)
	inf := float32(math.Inf(1))
	lo, hi = mgl32.Vec3{inf, inf, inf}, mgl32.Vec3{-inf, -inf, -inf}
	for i := range sys.effect.Sources {
		a, b := sys.effect.Sources[i].bounds(pose)
		for j := range 3 {
			lo[j], hi[j] = min(lo[j], a[j]), max(hi[j], b[j])
		}
	}
	return lo, hi
}

func (s *Source) bounds(pose Pose) (lo, hi mgl32.Vec3) {
	at := pose
	if s.Local {
		at = Pose{Rotation: mgl32.QuatIdent()}
	}
	t := s.maxLife() / 60
	f, g := drag(float64(s.Drag), t)
	a, origin := s.pull(), vec(at.apply(s.Offset))
	speed := float64(s.Speed) * (1 + float64(s.Vary.Speed))
	reach := float64(s.Shape.Radius) + vec(s.Shape.Half).len()
	axis, spread := vec(s.Direction), float64(s.Spread)
	if s.Direction == (mgl32.Vec3{}) {
		axis, spread = vec3{0, 1, 0}, math.Pi
		if s.Shape.Kind == Cone {
			spread = float64(s.Shape.Angle)
		}
	}
	if speed < 0 {
		axis, speed = axis.mul(-1), -speed
	}
	axis = vec(at.Rotation.Rotate(axis.f32()))
	var min3, max3 vec3
	for j := range 3 {
		// The range of one component over the cone of directions.
		angle := math.Acos(min(1, max(-1, axis[j])))
		vmin := speed * math.Cos(min(math.Pi, angle+spread))
		vmax := speed * math.Cos(max(0, angle-spread))
		lowest, highest := origin[j]-reach, origin[j]+reach
		if fl := s.Floor; fl != nil && j == 1 {
			down := -a[1]
			floor := float64(fl.Height)
			highest = max(highest, floor)
			top := max(vmax, 0)
			if !fl.Kill && fl.Bounce > 0 {
				top = max(top, -vmin)
			}
			highest += top * top / (2 * down)
			lowest = floor
		} else {
			sway := 2 * float64(s.Wobble.Amplitude[j])
			lowest += min(0, vmin*f) + min(0, a[j]*g) - sway
			highest += max(0, vmax*f) + max(0, a[j]*g) + sway
		}
		min3[j], max3[j] = lowest, highest
	}
	grow := float32(0)
	for _, k := range s.SizeOver {
		grow = max(grow, k.Scale)
	}
	if len(s.SizeOver) == 0 {
		grow = 1
	}
	size := float64(s.Size.Len() * grow * (1 + s.Vary.Size))
	if s.Swirl != 0 {
		// Swirl keeps the distance from its axis: take the ball around it.
		var far vec3
		for j := range far {
			far[j] = max(math.Abs(min3[j]-origin[j]), math.Abs(max3[j]-origin[j]))
		}
		for j, r := 0, far.len(); j < 3; j++ {
			min3[j], max3[j] = origin[j]-r, origin[j]+r
		}
	}
	if s.Stretch > 0 {
		// No particle is faster than its birth speed and all it is given.
		fast := speed + a.len()*t + math.Abs(float64(s.Swirl))*max3.add(min3.mul(-1)).len()
		size += fast * float64(s.Stretch)
	}
	mid, half := min3.add(max3).mul(.5), max3.add(min3.mul(-1)).mul(.5)
	if s.Local {
		mid = vec(pose.apply(mid.f32()))
		var turned vec3
		for j := range 3 {
			var unit mgl32.Vec3
			unit[j] = float32(half[j])
			for k, v := range pose.Rotation.Rotate(unit) {
				turned[k] += math.Abs(float64(v))
			}
		}
		half = turned
	}
	for j := range 3 {
		// Billboards hold float32 positions: leave room for their rounding.
		slack := size + 1e-6*(math.Abs(mid[j])+half[j]+1)
		lo[j], hi[j] = float32(mid[j]-half[j]-slack), float32(mid[j]+half[j]+slack)
	}
	return lo, hi
}

func (p Pose) apply(v mgl32.Vec3) mgl32.Vec3 { return p.Position.Add(p.Rotation.Rotate(v)) }
