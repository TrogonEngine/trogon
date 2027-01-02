package person

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"

	anim "github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/actors/characters/presence"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// The walk that the feet are made for. A stride is two steps.
const (
	Duty    = .60       // the part of a stride that a foot is on the ground
	Ahead   = .37       // of the way it goes back there, the part ahead of the hips
	HipSide = hipSide   // from the middle to a foot
	Ball    = ballAhead // from the ankle forward
	Ankle   = ankle     // its height over the sole
)

// Stride is how long one is at a speed, in metres and metres per second.
func Stride(speed float64) float64 { return .50 + float64(.54*speed) }

// Sole is where a foot is. Everything is in the space of the person: from its
// feet, turned and scaled with it.
type Sole struct {
	X, Z   float32    // of the ankle over a flat foot
	Yaw    float32    // relative to the person
	Height float32    // of the ground there
	Normal mgl32.Vec3 // of the ground
	Part   float32    // of the stride: on the ground up to Duty, in the air until 1
}

// Gesture is what the arms and the head do to what is said.
type Gesture struct {
	Hold  [NumGestures]float32 // how far each is taken, 0 to 1
	Pulse float32              // the stress of a syllable, 0 to 1
}

// The gestures.
const (
	Hail  = iota // a hand up in greeting
	Aside        // a hand towards the others
	Self         // a hand on the chest
	Open         // both hands open
	NumGestures
)

// Moment is all that a pose depends on.
type Moment struct {
	Part       float32 // of the stride of the left foot
	Walk       float32 // 0 standing, 1 walking
	Time       float32 // seconds, for breath
	Soles      [2]Sole // left and right
	Eyes, Head mgl32.Vec2
	Gesture
}

// Poser puts people into poses. It holds scratch memory: one serves anyone,
// but not from two goroutines at once.
type Poser struct {
	rig         *anim.Rig
	pose, stand anim.Pose
	feet        anim.FootPlacement
	spread      []float32 // by preset, how far the arms hang from the body
}

const walkTicks = 64

const (
	clipWalk = iota
	clipStand
)

// Poser returns a new one for these people.
func (p *People) Poser() (*Poser, error) {
	r := newRig()
	for _, c := range []struct {
		name string
		at   func(part float64) map[int]mgl32.Quat
	}{{"walk", walking}, {"stand", func(float64) map[int]mgl32.Quat { return standing() }}} {
		tracks := make([]anim.Track, numJoints)
		const keys = 16
		for k := range keys + 1 {
			for j, q := range c.at(float64(k%keys) / keys) {
				tracks[j].Rotation = append(tracks[j].Rotation, anim.Key[mgl32.Quat]{Tick: float32(k) * walkTicks / keys, Value: q})
			}
		}
		r.Clips, r.Tracks = append(r.Clips, anim.Clip{Name: c.name, Duration: walkTicks, Loop: true}), append(r.Tracks, tracks)
	}
	if err := r.Validate(); err != nil {
		return nil, fmt.Errorf("person: %w", err)
	}
	b := &Poser{rig: r, pose: r.NewPose(), stand: r.NewPose()}
	b.feet = anim.FootPlacement{Pelvis: hips, MaxDrop: .6, MaxRise: .6, MaxTilt: .6, Feet: []anim.Foot{
		{Limb: anim.Limb{Upper: thighL, Mid: shinL, End: footL, Pole: mgl32.Vec3{.05, 0, 1}, Soft: .01}, Weight: 1},
		{Limb: anim.Limb{Upper: thighR, Mid: shinR, End: footR, Pole: mgl32.Vec3{-.05, 0, 1}, Soft: .01}, Weight: 1},
	}}
	if err := b.feet.Validate(r); err != nil {
		return nil, fmt.Errorf("person: %w", err)
	}
	for _, l := range looks() {
		b.spread = append(b.spread, float32(max(0, builds()[l.build].waist-1.05, builds()[l.build].seat-1.04)*.6))
	}
	return b, nil
}

func about(axis int, angle float64) mgl32.Quat {
	var v mgl32.Vec3
	v[axis] = 1
	return mgl32.QuatRotate(float32(angle), v)
}

const (
	axisX = iota // positive bows
	axisY        // to the left
	axisZ        // to the right
)

// arm hangs an arm down, swung forward and bent, in radians. Side is 1 for
// the left.
func arm(side, swing, bend, in float64) (upper, fore mgl32.Quat) {
	down := about(axisZ, -side*.60)
	upper = about(axisX, -swing).Mul(down)
	// The elbow turns about the axis across the body, and a little inwards.
	fore = down.Conjugate().Mul(about(axisZ, -side*in)).Mul(about(axisX, -bend)).Mul(down)
	return upper, fore
}

func standing() map[int]mgl32.Quat {
	q := map[int]mgl32.Quat{neck: about(axisX, .02)}
	q[armL], q[foreL] = arm(1, -.02, .22, .06)
	q[armR], q[foreR] = arm(-1, .03, .26, .06)
	return q
}

// walking is the upper body over a stride that starts as the left foot
// lands. Arms go against legs, and the chest against the hips.
func walking(part float64) map[int]mgl32.Quat {
	c := math.Cos(2 * math.Pi * (part - .02)) // 1 as the left foot lands
	s := math.Sin(2 * math.Pi * part)
	q := map[int]mgl32.Quat{
		hips:  about(axisY, -.085*c).Mul(about(axisZ, -.035*s)),
		spine: about(axisX, .035).Mul(about(axisY, .06*c)).Mul(about(axisZ, .025*s)),
		chest: about(axisY, .10*c),
		neck:  about(axisY, -.045*c).Mul(about(axisX, -.015)),
		head:  about(axisY, -.03*c).Mul(about(axisX, -.015+.012*math.Cos(4*math.Pi*part))),
	}
	q[armL], q[foreL] = arm(1, -.40*c+.02, .34-.20*c, .08)
	q[armR], q[foreR] = arm(-1, .40*c+.02, .34+.20*c, .08)
	return q
}

// pitch is how far a foot is tipped, positive on its toes, and how high the
// ball is over the ground, over a stride.
func pitch(part, walk float64) (tip, lift float64) {
	const strike, off = -.28, .82
	u := part / Duty
	switch {
	case u < .16:
		tip = strike * (1 - step(0, .16, u))
	case u < .52:
	case u < 1:
		tip = off * math.Pow((u-.52)/.48, 1.7)
	default:
		w := (part - Duty) / (1 - Duty)
		tip = mix(off*(1-step(0, .52, w)), strike, step(.35, .95, w))
		lift = .042 * math.Pow(math.Sin(math.Pi*w), 2) * (1 + .4*(1-w))
	}
	return tip * walk, lift * mix(.8, 1, walk)
}

// ankleOver is where the ankle of a foot tipped by a pitch is, from the
// ankle over a flat one, forward and up from the ground.
func ankleOver(tip float64) (z, y float64) {
	sin, cos := math.Sincos(tip)
	if tip >= 0 { // about the ball
		return ballAhead - ballAhead*cos + (ankle-ballUp)*sin, ballUp + ballAhead*sin + (ankle-ballUp)*cos
	}
	return -heelBack + heelBack*cos + ankle*sin, ankle*cos - heelBack*sin // about the heel
}

// Contacts returns the heel and ball relative to the planted foot, in
// character space. Include the roll but leave the swing lift to the poser.
// Callers can test both ends against the ground before placing the ankle.
func (s Sole) Contacts(walk float32) (heel, ball mgl32.Vec3) {
	tip, _ := pitch(float64(s.Part), float64(walk))
	z, y := ankleOver(tip)
	at := mgl32.Vec3{0, float32(y), float32(z)}
	q := about(axisX, tip)
	heel = at.Add(q.Rotate(mgl32.Vec3{0, -ankle, -heelBack}))
	ball = at.Add(q.Rotate(mgl32.Vec3{0, ballUp - ankle, ballAhead}))
	ball = ball.Add(about(axisX, min(tip, 0)).Rotate(mgl32.Vec3{0, -ballUp, 0}))
	up := mgl32.Vec3{0, 1, 0}
	orient := mgl32.QuatRotate(s.Yaw, up)
	if s.Normal[1] > 0 {
		orient = mgl32.QuatBetweenVectors(up, s.Normal.Normalize()).Mul(orient)
	}
	return orient.Rotate(heel), orient.Rotate(ball)
}

// Pose writes where the joints are in the world for somebody at a transform,
// in the order of the rig. Preset is the index in [People.Presets].
func (b *Poser) Pose(dst []world.GlobalTransform, at world.Transform, preset int, m *Moment) {
	p, walk := b.pose, float64(m.Walk)
	b.rig.SampleClip(p, clipStand, 0)
	if walk > 0 {
		b.rig.SampleClip(b.stand, clipWalk, uint64(float64(m.Part)*walkTicks*float64(anim.One)))
		p.Blend(b.stand, m.Walk, nil)
	}
	// Breath, and arms that hang clear of a wide body.
	breath := math.Sin(float64(m.Time)*1.7) * (1 - walk)
	turn := func(j int, q mgl32.Quat) { p[j].Rotation = q.Mul(p[j].Rotation) }
	turn(chest, about(axisX, -.012*breath))
	out := float64(b.spread[preset])
	turn(armL, about(axisZ, out+.006*breath))
	turn(armR, about(axisZ, -out-.006*breath))

	b.legs(p, m, walk)
	b.gesture(p, &m.Gesture)

	// The head looks where the script says, the neck takes a part of it.
	nod := float64(m.Pulse) * .075
	part := m.Head.Mul(.35)
	p[neck].Rotation = p[neck].Rotation.Mul(presence.Turn(part)).Mul(about(axisX, nod*.4))
	p[head].Rotation = p[head].Rotation.Mul(presence.Turn(m.Head.Sub(part))).Mul(about(axisX, nod*.6))
	p[eyeL].Rotation, p[eyeR].Rotation = presence.Turn(m.Eyes), presence.Turn(m.Eyes)

	place := anim.Local{Position: at.Position, Rotation: at.Rotation, Scale: at.Scale}
	for i, j := range b.rig.Joints {
		up := place
		if j.Parent >= 0 {
			up = anim.Local{Position: dst[j.Parent].Position, Rotation: dst[j.Parent].Rotation, Scale: dst[j.Parent].Scale}
		}
		l := p[i]
		pos := up.Rotation.Rotate(mgl32.Vec3{l.Position[0] * up.Scale[0], l.Position[1] * up.Scale[1], l.Position[2] * up.Scale[2]}).Add(up.Position)
		dst[i] = world.GlobalTransform{Position: pos, Rotation: up.Rotation.Mul(l.Rotation).Normalize(), Scale: at.Scale}
	}
}

// legs puts the feet on their soles and the hips where both reach.
func (b *Poser) legs(p anim.Pose, m *Moment, walk float64) {
	const reach = .985 * (hipHeight - ankle) // a knee is never quite straight
	var tips [2]float64
	var targets [2]mgl32.Vec3
	drop := 0.0
	for i := range b.feet.Feet {
		f, s := &b.feet.Feet[i], &m.Soles[i]
		tip, lift := pitch(float64(s.Part), walk)
		tips[i] = tip
		z, y := ankleOver(tip)
		y += lift
		// The foot turns with the ground under it, about a point of its sole.
		// FootPlacement keeps the ankle over one place instead, so it gets the
		// place and the height that come to the same.
		n := s.Normal
		if n[1] <= 0 {
			n = mgl32.Vec3{0, 1, 0}
		}
		n = n.Normalize()
		tilt := mgl32.QuatBetweenVectors(mgl32.Vec3{0, 1, 0}, n)
		from := tilt.Rotate(mgl32.QuatRotate(s.Yaw, mgl32.Vec3{0, 1, 0}).Rotate(mgl32.Vec3{0, float32(y), float32(z)}))
		f.Normal = n
		f.Height = s.Height - (n[0]*from[0]+n[2]*from[2])/n[1]
		target := mgl32.Vec3{s.X + from[0], float32(y), s.Z + from[2]}
		side := float32(hipSide)
		if i == 1 {
			side = -side
		}
		dx, dz := float64(target[0]-side), float64(target[2])
		most := y + math.Sqrt(max(reach*reach-dx*dx-dz*dz, 0)) // for this leg
		drop = math.Hypot(drop, max(hipHeight-.012-most, 0))   // smoother than the larger one
		targets[i] = target
	}
	p[hips].Position[1] -= float32(.012 + drop)
	for i := range b.feet.Feet {
		f, s := &b.feet.Feet[i], &m.Soles[i]
		anim.TwoBone{Limb: f.Limb, Target: targets[i], Weight: 1}.Apply(b.rig, p)
		up := b.rig.Global(p, b.rig.Joints[f.End].Parent).Rotation
		p[f.End].Rotation = up.Conjugate().Mul(about(axisY, float64(s.Yaw))).Mul(about(axisX, tips[i]))
		p[f.End+1].Rotation = about(axisX, -max(tips[i], 0)) // the toes stay down
	}
	b.feet.Apply(b.rig, p)

	// FootPlacement has the hips go down with the lowest foot. People on a
	// slope would squat, so they rise again as far as the legs allow.
	drop = 0
	for i := range b.feet.Feet {
		f := &b.feet.Feet[i]
		targets[i] = b.rig.Global(p, f.End).Position
		hip := b.rig.Global(p, f.Upper).Position
		dx, dz := float64(targets[i][0]-hip[0]), float64(targets[i][2]-hip[2])
		most := float64(targets[i][1]) + math.Sqrt(max(reach*reach-dx*dx-dz*dz, 0))
		drop = math.Hypot(drop, max(hipHeight-.012-most, 0))
	}
	p[hips].Position[1] = hipsUp - float32(.012+drop)
	for i := range b.feet.Feet {
		anim.TwoBone{Limb: b.feet.Feet[i].Limb, Target: targets[i], Weight: 1}.Apply(b.rig, p)
	}
}

// hand is where a gesture takes a hand: the wrist, where the fingers point
// and where the palm faces. They are of the left hand.
type hand struct{ at, fingers, palm mgl32.Vec3 }

// frame turns axes into a rotation.
func frame(x, y mgl32.Vec3) mgl32.Quat {
	x = x.Normalize()
	z := x.Cross(y).Normalize()
	y = z.Cross(x)
	return mgl32.Mat4ToQuat(mgl32.Mat4FromCols(x.Vec4(0), y.Vec4(0), z.Vec4(0), mgl32.Vec4{0, 0, 0, 1}))
}

func (b *Poser) gesture(p anim.Pose, g *Gesture) {
	for side, j := range [2]int{armL, armR} {
		var at, fingers, palm mgl32.Vec3
		sum := float32(0)
		add := func(h hand, w float32) {
			at, fingers, palm = at.Add(h.at.Mul(w)), fingers.Add(h.fingers.Mul(w)), palm.Add(h.palm.Mul(w))
			sum += w
		}
		k := g.Pulse
		open := hand{mgl32.Vec3{.235 + .03*k, 1.215 - .035*k, .30 + .02*k}, mgl32.Vec3{.35, .30, .9}, mgl32.Vec3{-.45, .85, -.1}}
		if side == 0 {
			add(hand{mgl32.Vec3{.40 + .03*k, 1.23 - .03*k, .20}, mgl32.Vec3{.8, .35, .55}, mgl32.Vec3{-.2, .9, .35}}, g.Hold[Aside])
		} else { // the other side of the same
			add(hand{mgl32.Vec3{.29 + .02*k, 1.37 + .02*k, .22}, mgl32.Vec3{.12 + .25*k, 1, .12}, mgl32.Vec3{-.1, -.1, 1}}, g.Hold[Hail])
			add(hand{mgl32.Vec3{.115, 1.255 - .02*k, .165 - .010*k}, mgl32.Vec3{-.85, .32, .16}, mgl32.Vec3{-.15, 0, -1}}, g.Hold[Self])
		}
		add(open, g.Hold[Open])
		if sum <= 0 {
			continue
		}
		at, fingers, palm = at.Mul(1/sum), fingers.Mul(1/sum), palm.Mul(1/sum)
		pole := mgl32.Vec3{.55, -1, -.45}
		along, in := mgl32.Vec3{.642, -.767, 0}, mgl32.Vec3{-.767, -.642, 0} // of the hand at rest
		if side == 1 {
			flip := func(v mgl32.Vec3) mgl32.Vec3 { return mgl32.Vec3{-v[0], v[1], v[2]} }
			at, fingers, palm, pole, along, in = flip(at), flip(fingers), flip(palm), flip(pole), flip(along), flip(in)
		}
		w := min(sum, 1)
		anim.TwoBone{Limb: anim.Limb{Upper: j, Mid: j + 1, End: j + 2, Pole: pole, Soft: .05}, Target: at, Weight: w}.Apply(b.rig, p)
		want := frame(fingers, palm).Mul(frame(along, in).Conjugate())
		up := b.rig.Global(p, j+1).Rotation
		p[j+2].Rotation = mgl32.QuatSlerp(mgl32.QuatIdent(), up.Conjugate().Mul(want), w)
	}
}
