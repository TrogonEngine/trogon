package anim

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// Foot is a leg and the ground under it, in model space. The caller finds the
// ground, for example with a ray cast, and smooths it where it steps.
type Foot struct {
	Limb
	Height float32    // ground height below the ankle, 0 where the clip expects it
	Normal mgl32.Vec3 // any length, upwards
	// Weight 0 ignores the ground. The foot then stays where the animation
	// has it, held against the pelvis while another foot moves that.
	Weight float32
}

// FootPlacement fits feet animated on flat ground at Y zero to real ground.
// It moves the pelvis by the lowest foot's offset, then bends the legs and
// tilts the feet so each sole keeps its animated height over the slope. The
// poles and softness of all legs come in with the largest weight, so the pose
// follows every weight without a jump, down to none.
type FootPlacement struct {
	Pelvis           int
	Feet             []Foot
	MaxDrop, MaxRise float32 // furthest ground followed, down and up
	MaxTilt          float32 // radians, below π/2
}

func (f FootPlacement) Validate(r *Rig) error {
	if !r.has(f.Pelvis) {
		return fmt.Errorf("foot placement has unknown pelvis joint %d", f.Pelvis)
	}
	if len(f.Feet) == 0 {
		return fmt.Errorf("foot placement has no feet")
	}
	if !(f.MaxDrop >= 0 && f.MaxRise >= 0) || !finite(f.MaxDrop, f.MaxRise) || !(f.MaxTilt >= 0 && f.MaxTilt < 1.5) {
		return fmt.Errorf("foot placement limits are out of range")
	}
	for i, foot := range f.Feet {
		if err := foot.Validate(r); err != nil {
			return err
		}
		if foot.Upper == f.Pelvis || !r.descends(foot.Upper, f.Pelvis) {
			return fmt.Errorf("foot %d needs a leg below pelvis joint %d", i, f.Pelvis)
		}
		for j, other := range f.Feet[:i] {
			if r.descends(foot.End, other.Upper) || r.descends(other.End, foot.Upper) {
				return fmt.Errorf("feet %d and %d share a leg", j, i)
			}
		}
	}
	return nil
}

// Validate shadows the limb's, as the ground changes every tick and is
// checked when it is used.
func (f Foot) Validate(r *Rig) error {
	if !finite(f.Weight) {
		return fmt.Errorf("foot at joint %d has weight %v", f.End, f.Weight)
	}
	return f.Limb.Validate(r)
}

func (f FootPlacement) Apply(r *Rig, p Pose) {
	pelvis, active := float32(math.Inf(1)), float32(0)
	for i := range f.Feet {
		pelvis = min(pelvis, f.offset(&f.Feet[i]))
		active = max(active, f.Feet[i].weight())
	}
	if active == 0 {
		return
	}
	parent := r.Global(p, r.Joints[f.Pelvis].Parent)
	lift := parent.Rotation.Conjugate().Rotate(mgl32.Vec3{0, pelvis, 0})
	for i, s := range parent.Scale {
		if mgl32.Abs(s) < 1e-6 {
			return
		}
		lift[i] /= s
	}
	// Every foot hangs from the pelvis, so it shifts them all alike.
	p[f.Pelvis].Position = p[f.Pelvis].Position.Add(lift)
	up := mgl32.Vec3{0, 1, 0}
	for i := range f.Feet {
		foot := &f.Feet[i]
		w := foot.weight()
		ankle := r.Global(p, foot.End).Position
		ankle[1] -= pelvis
		turn, normal := mgl32.QuatIdent(), up
		if n := direction(foot.Normal, up); finiteVec(foot.Normal) && n[1] > 0 {
			turn = arc(up, n, mgl32.Vec3{1, 0, 0})
			if angle := math.Acos(min(1, float64(n[1]))); angle > float64(f.MaxTilt) {
				turn = power(turn, float32(float64(f.MaxTilt)/angle))
			}
			turn = power(turn, w)
			normal = turn.Rotate(up)
		}
		// Measured along the normal, the ankle keeps its height.
		ankle[1] = ankle[1]/normal[1] + f.offset(foot)
		foot.reach(r, p, ankle, turn, 1, active)
	}
}

func (f *Foot) weight() float32 {
	if !(f.Weight > 0) || !finite(f.Height) {
		return 0
	}
	return min(f.Weight, 1)
}

func (f *FootPlacement) offset(foot *Foot) float32 {
	w := foot.weight()
	if w == 0 {
		return 0
	}
	return max(-f.MaxDrop, min(foot.Height, f.MaxRise)) * w
}
