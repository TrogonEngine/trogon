package anim

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// Footing is a [FootPlacement] that finds the ground and remembers it, so
// that feet follow slopes exactly and take steps in the ground smoothly. It
// only changes the pose: At is read, so the character stays where the
// simulation has it.
//
// Each tick set At and Airborne, call Probe, then evaluate the character with
// the Footing among its solvers. Probe may use what belongs to one goroutine,
// such as a physics space. Apply does not, so it may run in a
// [CharacterBatch]. Each character needs its own Footing.
type Footing struct {
	// FootPlacement has the limits and the legs. Height and Normal of its
	// feet are not used. Their Weight is the most that the ground gets.
	FootPlacement
	// At is the character in the world, upright: turned about Y only.
	At Motion
	// Airborne lets go of the ground, as in a jump.
	Airborne bool
	// HalfLife is the time in ticks in which half of a step in the ground,
	// or of taking or leaving it, is made up for. At 0 that is at once.
	HalfLife float32
	// Steps is all that is remembered, one for each foot. Copy it to take a
	// snapshot. Empty starts anew.
	Steps []Step

	feet []Foot // scratch
}

// Step is what a Footing remembers of a foot. The zero Step is a new one: it
// takes the ground at once if there is any.
type Step struct {
	Ankle  mgl32.Vec3 // in the animated pose, in model space
	Point  mgl32.Vec3 // on the ground, in the world
	Normal mgl32.Vec3 // there
	Tilt   mgl32.Vec3 // Normal, smoothed
	Offset float32    // from the ground to where the foot takes it to be
	Weight float32
}

// Cast looks for the ground straight down from a point in the world, no
// further than reach.
type Cast func(from mgl32.Vec3, reach float32) (point, normal mgl32.Vec3, ok bool)

func (f *Footing) Validate(r *Rig) error {
	if !(f.HalfLife >= 0) || !finite(f.HalfLife) {
		return fmt.Errorf("footing has half-life %v", f.HalfLife)
	}
	if n := len(f.Steps); n != 0 && n != len(f.Feet) {
		return fmt.Errorf("footing remembers %d of %d feet", n, len(f.Feet))
	}
	for i, s := range f.Steps {
		if !finiteVec(s.Ankle) || !finiteVec(s.Point) || !finiteVec(s.Normal) || !finiteVec(s.Tilt) || !finite(s.Offset) || !(s.Weight >= 0 && s.Weight <= 1) {
			return fmt.Errorf("footing remembers foot %d as %+v", i, s)
		}
	}
	return f.FootPlacement.Validate(r)
}

// Probe looks for the ground under each foot, from MaxRise above the
// character to MaxDrop below it. A foot over nothing goes back to the
// animation. Call it once a tick.
func (f *Footing) Probe(cast Cast) {
	if len(f.Steps) != len(f.Feet) {
		f.Steps = make([]Step, len(f.Feet))
	}
	keep := float32(0)
	if f.HalfLife > 0 {
		keep = float32(math.Exp2(-1 / float64(f.HalfLife)))
	}
	reach := f.MaxRise + f.MaxDrop
	for i := range f.Steps {
		s := &f.Steps[i]
		from := f.world(s.Ankle)
		from[1] = f.At.Translation[1] + f.MaxRise
		var point, normal mgl32.Vec3
		ok := false
		if !f.Airborne && finiteVec(from) {
			point, normal, ok = cast(from, reach)
			normal = direction(normal, mgl32.Vec3{})
			ok = ok && finiteVec(point) && finiteVec(normal) && normal[1] > 0
		}
		if !ok {
			if s.Weight *= keep; s.Weight < 1e-3 {
				s.Weight = 0
			}
			if s.Normal == (mgl32.Vec3{}) {
				s.Normal[1], s.Tilt[1] = 1, 1 // it starts in the air
			}
			continue
		}
		// The ground known so far goes on as a plane. Only where the new
		// ground leaves it is there a step to make up for.
		step := s.height(point) - point[1]
		if s.Weight == 0 || !(mgl32.Abs(step) <= reach) {
			s.Offset, s.Tilt = 0, normal
		} else {
			s.Offset = (s.Offset + step) * keep
			s.Tilt = direction(lerp(normal, s.Tilt, keep), normal)
		}
		first := s.Normal == (mgl32.Vec3{})
		s.Point, s.Normal = point, normal
		if s.Weight = 1 - (1-s.Weight)*keep; first || s.Weight > 1-1e-3 {
			s.Weight = 1
		}
	}
}

func (f *Footing) Apply(r *Rig, p Pose) {
	if len(f.Steps) != len(f.Feet) {
		return
	}
	back := f.At.Rotation.Conjugate()
	f.feet = append(f.feet[:0], f.Feet...)
	for i := range f.feet {
		s, foot := &f.Steps[i], &f.feet[i]
		s.Ankle = r.Global(p, foot.End).Position
		foot.Height = s.height(f.world(s.Ankle)) + s.Offset - f.At.Translation[1]
		foot.Normal = back.Rotate(s.Tilt)
		foot.Weight = min(foot.Weight, 1) * s.Weight
	}
	placed := f.FootPlacement
	placed.Feet = f.feet
	placed.Apply(r, p)
}

func (f *Footing) world(model mgl32.Vec3) mgl32.Vec3 {
	return f.At.Translation.Add(f.At.Rotation.Rotate(model))
}

// height is that of the ground's plane at a point. One steeper than 60° is
// taken as level, as the plane of a wall says nothing about what is next.
func (s *Step) height(at mgl32.Vec3) float32 {
	if s.Normal[1] < .5 {
		return s.Point[1]
	}
	return s.Point[1] - (s.Normal[0]*(at[0]-s.Point[0])+s.Normal[2]*(at[2]-s.Point[2]))/s.Normal[1]
}
