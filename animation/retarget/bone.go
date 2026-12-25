package retarget

import "fmt"

// Bone is the role a joint pair plays. Roles decide what transfers besides
// rotation: Root and Hips move, limbs line up with the source's bind pose, and
// legs give the scale of the motion.
type Bone uint8

// Spine and Neck may name several joints, ordered from the hips up. Fingers
// count from the palm.
const (
	None Bone = iota // rotation only
	Root             // ground-level joint above the hips that carries root motion
	Hips
	Spine
	Neck
	Head
	Jaw

	LeftEye
	LeftShoulder
	LeftUpperArm
	LeftLowerArm
	LeftHand
	LeftUpperLeg
	LeftLowerLeg
	LeftFoot
	LeftToes
	LeftThumb1
	LeftThumb2
	LeftThumb3
	LeftIndex1
	LeftIndex2
	LeftIndex3
	LeftMiddle1
	LeftMiddle2
	LeftMiddle3
	LeftRing1
	LeftRing2
	LeftRing3
	LeftLittle1
	LeftLittle2
	LeftLittle3

	RightEye
	RightShoulder
	RightUpperArm
	RightLowerArm
	RightHand
	RightUpperLeg
	RightLowerLeg
	RightFoot
	RightToes
	RightThumb1
	RightThumb2
	RightThumb3
	RightIndex1
	RightIndex2
	RightIndex3
	RightMiddle1
	RightMiddle2
	RightMiddle3
	RightRing1
	RightRing2
	RightRing3
	RightLittle1
	RightLittle2
	RightLittle3

	boneCount
)

const sideBones = RightEye - LeftEye

var boneNames = [...]string{
	"None", "Root", "Hips", "Spine", "Neck", "Head", "Jaw",
	"Eye", "Shoulder", "UpperArm", "LowerArm", "Hand", "UpperLeg", "LowerLeg", "Foot", "Toes", "Thumb1",
	"Thumb2", "Thumb3", "Index1", "Index2", "Index3", "Middle1", "Middle2", "Middle3", "Ring1", "Ring2",
	"Ring3", "Little1", "Little2", "Little3",
}

func (b Bone) String() string {
	switch {
	case b < LeftEye:
		return boneNames[b]
	case b < RightEye:
		return "Left" + boneNames[b]
	case b < boneCount:
		return "Right" + boneNames[b-sideBones]
	}
	return fmt.Sprintf("Bone(%d)", uint8(b))
}

// left folds a right-hand bone onto its left twin.
func (b Bone) left() Bone {
	if b >= RightEye && b < boneCount {
		return b - sideBones
	}
	return b
}

// next is the bone that a limb bone points at, or None.
func (b Bone) next() Bone {
	switch l := b.left(); l {
	case LeftUpperArm, LeftLowerArm, LeftUpperLeg, LeftLowerLeg:
		return b + 1
	default:
		if l >= LeftThumb1 && l <= LeftLittle3 && (l-LeftThumb1)%3 < 2 {
			return b + 1
		}
	}
	return None
}

// limb reports whether intermediate joints below b share its twist.
func (b Bone) limb() bool { l := b.left(); return b.next() != None && l < LeftThumb1 }

func (b Bone) torso() bool  { return b >= Hips && b <= Head }
func (b Bone) repeat() bool { return b == None || b == Spine || b == Neck }
func (b Bone) moves() bool  { return b == Root || b == Hips }

// core bones are always reported when a skeleton lacks them.
func (b Bone) core() bool {
	l := b.left()
	return b == Hips || b == Spine || b == Head || l >= LeftUpperArm && l <= LeftFoot
}

// required bones place and scale the motion.
func (b Bone) required() bool { l := b.left(); return b == Hips || l >= LeftUpperLeg && l <= LeftFoot }
