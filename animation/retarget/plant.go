package retarget

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// Contact says when a source foot counts as planted. Lengths are fractions of
// the source's leg, so one setting fits every rig. Zero fields take defaults.
// A planted foot lifts off at one and a half times the limits.
type Contact struct {
	Height float32 // rise of the ankle above its bind height; default 0.08
	Speed  float32 // over the ground, per second; default 0.35
	Blend  float32 // ticks to return to the plain motion after lift-off; default 8
}

func (c Contact) defaults() (Contact, error) {
	for _, v := range []struct {
		name  string
		field *float32
		def   float32
	}{{"height", &c.Height, .08}, {"speed", &c.Speed, .35}, {"blend", &c.Blend, 8}} {
		if *v.field == 0 {
			*v.field = v.def
		}
		if !finite(*v.field) || *v.field < 0 {
			return c, fmt.Errorf("contact %s is %g", v.name, *v.field)
		}
	}
	return c, nil
}

// leg holds the joints of one leg. part tells what carries a target joint along
// when the leg bends: 1 thigh, 2 shin, 3 foot.
type leg struct {
	source             int // ankle
	thigh, shin, ankle int
	joints             []int
	part               []uint8
	unit, length       float32 // of the source and target leg
	rise, floor        float32 // bind height of the source and target ankle
	front              mgl32.Vec3
	thighBind          mgl32.Quat
}

func (r *Retargeter) plantable(m Mapping, by *[boneCount]int, sb, tb []mgl32.Mat4) {
	at := func(b Bone) Pair { return m[by[b]-1] }
	feet := [2]int{at(LeftFoot).Target, at(RightFoot).Target}
	axes, ok := frame(tb, [2]int{at(LeftUpperLeg).Target, at(RightUpperLeg).Target}, feet)
	if !ok {
		return
	}
	for side := range Bone(2) {
		side *= sideBones
		l := leg{source: at(LeftFoot + side).Source, thigh: at(LeftUpperLeg + side).Target,
			shin: at(LeftLowerLeg + side).Target, ankle: at(LeftFoot + side).Target, front: axes.Col(2)}
		hip, knee := position(&sb[at(LeftUpperLeg+side).Source]), position(&sb[at(LeftLowerLeg+side).Source])
		l.unit = hip.Sub(knee).Len() + knee.Sub(position(&sb[l.source])).Len()
		hip, knee = r.joints[l.thigh].origin, r.joints[l.shin].origin
		l.length = hip.Sub(knee).Len() + knee.Sub(r.joints[l.ankle].origin).Len()
		l.rise = r.align.Rotate(position(&sb[l.source]))[1]
		l.floor = r.joints[l.ankle].origin[1]
		l.thighBind = r.joints[l.thigh].bind
		part := make([]uint8, len(r.joints))
		for i := l.thigh; i < len(part); i++ {
			switch i {
			case l.thigh:
				part[i] = 1
			case l.shin:
				part[i] = 2
			case l.ankle:
				part[i] = 3
			default:
				if p := r.joints[i].parent; p >= 0 {
					part[i] = part[p]
				}
			}
			if part[i] > 0 {
				l.joints, l.part = append(l.joints, i), append(l.part, part[i])
			}
		}
		r.legs = append(r.legs, l)
	}
}

// CanPlant reports whether both legs are paired, which foot planting needs.
func (r *Retargeter) CanPlant() bool { return len(r.legs) == 2 }

// Step is how the target character moved since the previous pose: Move in its
// own model space before the turn, then Turn in radians about +Y. A clip that
// walks in place needs it to tell a planted foot from a sliding one.
type Step struct {
	Ticks float32 // 60 Hz clip ticks since the previous pose
	Move  mgl32.Vec3
	Turn  float32
}

// Slide measures how far a foot drifted along the ground while its source foot
// was planted, in target units.
type Slide struct {
	Contacts int
	Ticks    float32 // planted in total
	Max      float32 // largest drift from where a contact began
	Plain    float32 // the same for the pose without planting
}

// Plant is the memory of one character's feet. The zero value starts fresh.
// Reset it after a teleport or a cut to another clip.
type Plant struct {
	started bool
	feet    [2]foot
}

type foot struct {
	planted     bool
	last        mgl32.Vec3 // source ankle at the last look, in aligned source space
	wait        float32    // ticks since then
	lock, plain mgl32.Vec3 // where the contact began, with and without planting
	off         mgl32.Vec3 // correction when the foot lifted
	fade        float32    // ticks left of it
	slide       Slide
}

// Slide returns the drift of the left (0) or right (1) foot so far.
func (p *Plant) Slide(side int) Slide { return p.feet[side].slide }

// PosePlanted is [Retargeter.Pose] followed by foot correction: ankles keep the
// source's height in proportion, and a planted ankle stays where it landed as
// far as the leg reaches. Calls must follow playback order. Without
// [Retargeter.CanPlant] it equals Pose. It does not allocate.
func (r *Retargeter) PosePlanted(p *Plant, s Step, src, model, skin []mgl32.Mat4) {
	r.Pose(src, model, nil)
	if !finite(s.Ticks, s.Turn) || !finite(s.Move[:]...) || s.Ticks < 0 {
		s, p.started = Step{}, false
	}
	var back mgl32.Quat
	if s.Turn != 0 {
		back = mgl32.QuatRotate(-s.Turn, up)
	} else {
		back = mgl32.QuatIdent()
	}
	for i := range r.legs {
		r.plant(&r.legs[i], &p.feet[i], p.started, s, back, src, model)
	}
	p.started = true
	r.skin(model, skin)
}

func (r *Retargeter) plant(l *leg, f *foot, started bool, s Step, back mgl32.Quat, src, model []mgl32.Mat4) {
	now, plain := r.align.Rotate(position(&src[l.source])), position(&model[l.ankle])
	if !finite(now[:]...) || !finite(plain[:]...) {
		f.planted, f.fade = false, 0
		return
	}
	move := flat(s.Move)
	if !started {
		*f = foot{last: now, slide: f.slide}
	} else {
		f.lock, f.plain = back.Rotate(f.lock.Sub(move)), back.Rotate(f.plain.Sub(move))
		f.last = back.Rotate(f.last.Sub(move.Mul(1 / r.scale)))
		f.off = back.Rotate(f.off)
		f.wait += s.Ticks
		f.fade = max(0, f.fade-s.Ticks)
	}
	off := mgl32.Vec3{}
	if f.planted {
		off = flat(f.lock.Sub(plain))
	} else if f.fade > 0 {
		t := f.fade / r.contact.Blend
		off = f.off.Mul(t * t * (3 - 2*t))
	}
	if f.wait >= .5 {
		limit := float32(1)
		if f.planted {
			limit = 1.5
		}
		on := now[1]-l.rise < limit*r.contact.Height*l.unit &&
			now.Sub(f.last).Len()*60 < limit*r.contact.Speed*l.unit*f.wait &&
			off.Len() < .3*l.length // beyond that, the character does not follow the clip
		switch {
		case on && !f.planted:
			f.lock, f.plain = plain.Add(off), plain
			f.slide.Contacts++
		case !on && f.planted:
			f.off, f.fade = off, r.contact.Blend
		}
		f.planted = on
		f.last, f.wait = now, 0
	}
	goal := plain.Add(off)
	goal[1] = l.floor + r.scale*(now[1]-l.rise)
	l.reach(goal, model)
	if f.planted {
		f.slide.Ticks += s.Ticks
		f.slide.Max = max(f.slide.Max, flat(position(&model[l.ankle]).Sub(f.lock)).Len())
		f.slide.Plain = max(f.slide.Plain, flat(plain.Sub(f.plain)).Len())
	}
}

// reach bends the leg so that the ankle meets goal, or points at it when it is
// too far. The knee keeps its side and the foot its rotation.
func (l *leg) reach(goal mgl32.Vec3, model []mgl32.Mat4) {
	hip, knee, ankle := position(&model[l.thigh]), position(&model[l.shin]), position(&model[l.ankle])
	upper, lower := knee.Sub(hip), ankle.Sub(knee)
	a, b := float64(upper.Len()), float64(lower.Len())
	line, want := ankle.Sub(hip), goal.Sub(hip)
	size := a + b
	if !(a > 1e-9 && b > 1e-9) || goal.Sub(ankle).Len() < 1e-6*float32(size) || float64(want.Len()) < 1e-6*size {
		return
	}
	dir := want.Normalize()
	d := min(max(float64(want.Len()), math.Abs(a-b)*1.0001, 1e-6*size), size*.99995)

	// The side the knee bends to, carried over to the new line.
	q, ok := rotation(&model[l.thigh])
	if !ok {
		return
	}
	side := upper.Sub(line.Mul(upper.Dot(line) / max(line.Dot(line), 1e-12)))
	if side.Len() < 1e-3*float32(a) {
		side = q.Mul(l.thighBind.Conjugate()).Rotate(l.front)
	}
	side = between(line, want).Rotate(side)
	side = side.Sub(dir.Mul(side.Dot(dir)))
	if side.Len() < 1e-6*float32(size) {
		side = between(up, dir).Rotate(l.front)
	}
	side = side.Normalize()
	x := (d*d + a*a - b*b) / (2 * d)
	y := math.Sqrt(max(0, a*a-x*x))
	knee2 := hip.Add(dir.Mul(float32(x))).Add(side.Mul(float32(y)))
	ankle2 := hip.Add(dir.Mul(float32(d)))

	q1 := between(upper, knee2.Sub(hip))
	q2 := between(q1.Rotate(lower), ankle2.Sub(knee2)).Mul(q1).Normalize()
	one := mgl32.Vec3{1, 1, 1}
	t := [4]mgl32.Mat4{
		1: compose(q1, one, hip.Sub(q1.Rotate(hip))),
		2: compose(q2, one, knee2.Sub(q2.Rotate(knee))),
		3: compose(mgl32.QuatIdent(), one, ankle2.Sub(ankle)),
	}
	for i, j := range l.joints {
		model[j] = t[l.part[i]].Mul4(model[j])
	}
}
