//god3:sim

package ragdoll

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// MaxJoints is the most joints a [Doll] may have.
const MaxJoints = 1024

// Doll describes the bodies of a skeleton: of a person, a dog or a lamp on a
// chain. Start from [DefaultDoll] or [Humanoid].
//
// Places, directions and turns are in the character's space at rest: that of
// its root entity, +Y up, in metres while the root has scale 1. A root of
// another scale has bodies of that scale, and their mass goes with its cube.
type Doll struct {
	// Joints are the skeleton, each after its parent, in the order in which
	// [Config.Joints] gives their entities.
	Joints []Joint
	// Mass is that of all bodies together, in kg.
	Mass float32
	// Front is where the character looks: up when it lies on its back.
	Front mgl32.Vec3

	// The rest is for the physics.body and physics.collider of every bone.
	// Nothing else slows the joints, so AngularDamping is how limp it is.
	Friction, LinearDamping, AngularDamping float32
	Layer, Mask                             uint32
}

// DefaultDoll is a Doll without joints: 75 kg that look along +Z, as glTF
// characters do, on layer 1, and collide with everything.
func DefaultDoll() Doll {
	return Doll{Mass: 75, Front: mgl32.Vec3{0, 0, 1}, Friction: 1, LinearDamping: 0.05, AngularDamping: 4, Layer: 1, Mask: physics.AllLayers}
}

// Joint is a joint of the skeleton.
type Joint struct {
	Name   string
	Parent int // index of the parent, or -1 for the root
	// Rest is where the joint is at rest, relative to its parent.
	Rest world.Transform
	// Bone is the body that moves the joint. Without one it stays as it is
	// on its parent, or as gameplay moves it.
	Bone *Bone
}

// Bone is a body and how it hangs, at its joint, on the bone above: that of
// the nearest joint above that has one. The joint is in that bone, or beside
// it by no more than half its length. One bone has none above it, the
// pelvis of a person, and the root follows that.
type Bone struct {
	// Shape is physics.ShapeCapsule or physics.ShapeBox, Center its middle
	// and Turn its rotation. The zero Turn is none. A capsule is along Y.
	Shape          uint8
	Center         mgl32.Vec3
	Turn           mgl32.Quat
	Radius, Height float32
	HalfExtents    mgl32.Vec3
	// Share is its part of the mass, relative to the others'. It is at least
	// a fifth of that of the bones right below together: the solver cannot
	// hold what is heavy by what is light.
	Share float32

	// Kind is physics.JointBall, JointHinge or JointFixed. The limits are
	// those of a physics.joint: Swing around Axis and a twist from Min to Max
	// about it, or the angle of a hinge.
	Kind     uint8
	Axis     mgl32.Vec3
	Swing    float32
	Min, Max float32
	// Middle is the turn that takes the bone from rest to where its angles
	// are 0, while the bone above is at rest: an arm is not in the middle of
	// what it can do when it is stretched out. The zero Middle is none.
	Middle mgl32.Quat
}

// Capsule is a Bone from one place to another, with the radius of its round
// ends inside, on a ball joint that gives way by 45 degrees. Its mass is as
// its volume.
func Capsule(from, to mgl32.Vec3, radius float32) Bone {
	d, l := normalize(sub(to, from))
	if l == 0 {
		d = vec3{0, 1, 0}
	}
	b := Bone{
		Shape: physics.ShapeCapsule, Center: scale(add(from, to), 0.5), Turn: between(vec3{0, 1, 0}, d),
		Radius: radius, Height: max(0, l-float32(2*radius)),
		Kind: physics.JointBall, Axis: d, Swing: 0.7853982, Min: -0.5, Max: 0.5,
	}
	b.Share = float32(float32(radius*radius) * (b.Height + float32(radius*(4./3))))
	return b
}

// Places returns where the joints of a skeleton are at rest in the
// character's space, or what is wrong with one.
func Places(joints []Joint) ([]world.GlobalTransform, error) {
	out := make([]world.GlobalTransform, len(joints))
	for i := range joints {
		j := &joints[i]
		r := &j.Rest
		var err error
		switch {
		case j.Parent < -1 || j.Parent >= i:
			err = fmt.Errorf("parent %d does not come before it", j.Parent)
		case !finite3(r.Position) || !finite3(r.Scale) || !finite(r.Rotation.W) || !finite3(r.Rotation.V):
			err = errors.New("the rest transform is not finite")
		case !isUnit(r.Rotation):
			err = errors.New("the rest rotation is not of length 1")
		case r.Scale[0] == 0 || r.Scale[1] == 0 || r.Scale[2] == 0:
			err = errors.New("the rest scale is 0")
		}
		if err != nil {
			return nil, fmt.Errorf("joint %d %q: %w", i, j.Name, err)
		}
		parent := world.IdentityGlobal()
		if j.Parent >= 0 {
			parent = out[j.Parent]
		}
		out[i] = world.Compose(parent, *r)
		if !finite3(out[i].Position) || !finite3(out[i].Scale) {
			return nil, fmt.Errorf("joint %d %q: the rest transform is out of range", i, j.Name)
		}
	}
	return out, nil
}

// Validate returns what is wrong with a description, with the name of the
// joint.
func (d *Doll) Validate() error {
	_, err := compile(d)
	return err
}

// spec is a Doll made ready.
type spec struct {
	Doll         // without its joints
	joints []int // each one's parent
	names  []string
	bone   []int // each joint's bone, or -1
	bones  []bone
	apart  [][2]int // pairs of bones, not neighbours, that meet at rest
}

// bone is a [Bone] in the frame of its body, whose origin is the shape's
// middle.
type bone struct {
	joint, above int // in spec.joints, and in spec.bones or -1
	seed         uuid.UUID
	off          vec3 // of the body, in the joint's frame
	turn         quat // of the body from the joint
	anchor       vec3 // of the joint, in the body's frame
	shape        uint8
	radius       float32
	height       float32
	half         vec3
	mass         float32
	large        float32 // of its farthest point from the middle
	up, front    vec3    // the character's, in the body's frame

	kind     uint8
	axis     vec3
	rest     quat
	swing    float32
	min, max float32
}

// compile checks a doll and makes it ready.
func compile(d *Doll) (*spec, error) {
	if len(d.Joints) > MaxJoints {
		return nil, fmt.Errorf("%d joints; at most %d are allowed", len(d.Joints), MaxJoints)
	}
	places, err := Places(d.Joints)
	if err != nil {
		return nil, err
	}
	s := &spec{Doll: *d}
	s.Joints = nil
	front, l := normalize(flat(d.Front))
	switch {
	case len(d.Joints) == 0:
		return nil, errors.New("no joints")
	case !finite(d.Mass) || !(d.Mass > 0):
		return nil, errors.New("Mass must be finite and above 0")
	case l == 0 || !finite3(front):
		return nil, errors.New("Front must be finite and not vertical")
	case !least(d.Friction) || !least(d.LinearDamping) || !least(d.AngularDamping):
		return nil, errors.New("Friction and damping must be finite and at least 0")
	}
	total := float32(0)
	var turns []quat // each bone's body at rest
	for i := range d.Joints {
		j := &d.Joints[i]
		named := func(err error) error { return fmt.Errorf("joint %d %q: %w", i, j.Name, err) }
		if j.Name == "" {
			return nil, named(errors.New("no name"))
		}
		if slices.Contains(s.names, j.Name) {
			return nil, named(errors.New("the name is used twice"))
		}
		s.joints, s.names, s.bone = append(s.joints, j.Parent), append(s.names, j.Name), append(s.bone, -1)
		if j.Bone == nil {
			continue
		}
		in := *j.Bone
		above := s.above(i)
		if len(s.bones) > 0 && above < 0 {
			return nil, named(fmt.Errorf("it has no bone above it, and neither has %q; a doll hangs together from one", s.names[s.bones[0].joint]))
		}
		for _, q := range []*quat{&in.Turn, &in.Middle} {
			if *q == (quat{}) {
				*q = identity()
			}
		}
		if err := in.check(above >= 0); err != nil {
			return nil, named(err)
		}
		at, rot := places[i].Position, unit(places[i].Rotation)
		body := unit(in.Turn)
		b := bone{
			joint: i, above: above, seed: seedOf(j.Name),
			off: unrotate(rot, sub(in.Center, at)), turn: unit(mul(conj(rot), body)), anchor: unrotate(body, sub(at, in.Center)),
			shape: in.Shape, radius: in.Radius, height: in.Height, half: in.HalfExtents, mass: in.Share,
			up: unrotate(body, vec3{0, 1, 0}), front: unrotate(body, front),
			kind: in.Kind, swing: in.Swing, min: in.Min, max: in.Max, rest: identity(), axis: vec3{0, 1, 0},
		}
		if b.large = b.radius + float32(b.height*0.5); b.shape == physics.ShapeBox {
			b.large = length(b.half)
		}
		if above >= 0 {
			b.rest = unit(mul(conj(turns[above]), mul(unit(in.Middle), body)))
			if axis, l := normalize(in.Axis); l > 0 {
				b.axis = unrotate(body, axis)
			}
		}
		total += in.Share
		s.bone[i] = len(s.bones)
		s.bones, turns = append(s.bones, b), append(turns, body)
	}
	if len(s.bones) == 0 {
		return nil, errors.New("no joint has a bone")
	}
	for i := range s.bones {
		b := &s.bones[i]
		if b.mass = d.Mass * (b.mass / total); !finite(b.mass) || !(b.mass > 0) {
			return nil, fmt.Errorf("joint %d %q: the bone's Share leaves it no mass", b.joint, s.names[b.joint])
		}
	}
	hang := make([]float32, len(s.bones)) // the mass that hangs right on each
	for i := len(s.bones) - 1; i >= 0; i-- {
		b := &s.bones[i]
		if !(b.mass >= float32(lightest*hang[i])) {
			return nil, fmt.Errorf("joint %d %q: the bone weighs %.3g kg and holds %.3g kg of others; give it a Share of at least a fifth of theirs", b.joint, s.names[b.joint], b.mass, hang[i])
		}
		if b.above >= 0 {
			hang[b.above] += b.mass
		}
	}
	poses := make([]pose, len(s.bones))
	for i := range s.bones {
		p := &places[s.bones[i].joint]
		poses[i] = s.bones[i].body(pose{p.Position, unit(p.Rotation)}, 1)
	}
	for i := range s.bones {
		b := &s.bones[i]
		if b.above < 0 {
			continue
		}
		if up := &s.bones[b.above]; up.distance(poses[b.above], 1, places[b.joint].Position) > up.large {
			return nil, fmt.Errorf("joint %d %q: it is too far outside the bone of %q to hang on it", b.joint, s.names[b.joint], s.names[up.joint])
		}
	}
	s.apart = s.meeting(poses, 1, 0, nil)
	return s, nil
}

func least(x float32) bool { return finite(x) && x >= 0 }

// above returns the bone above a joint, or -1.
func (s *spec) above(joint int) int {
	for j := s.joints[joint]; j >= 0; j = s.joints[j] {
		if s.bone[j] >= 0 {
			return s.bone[j]
		}
	}
	return -1
}

func (b *Bone) check(hangs bool) error {
	_, axis := normalize(b.Axis)
	switch {
	case !finite3(b.Center):
		return errors.New("the bone's Center is not finite")
	case !finite(b.Turn.W) || !finite3(b.Turn.V) || !isUnit(b.Turn):
		return errors.New("the bone's Turn is not of length 1")
	case !finite(b.Share) || !(b.Share > 0):
		return errors.New("the bone's Share must be finite and above 0")
	case b.Shape != physics.ShapeCapsule && b.Shape != physics.ShapeBox:
		return errors.New("a bone is a capsule or a box")
	case b.Shape == physics.ShapeCapsule && !(b.Radius >= smallest && least(b.Height) && finite(b.Radius)):
		return errors.New("the bone's Radius must be at least 1 mm, and its Height at least 0")
	case b.Shape == physics.ShapeBox && !(min(b.HalfExtents[0], b.HalfExtents[1], b.HalfExtents[2]) >= smallest && finite3(b.HalfExtents)):
		return errors.New("the bone's HalfExtents must be at least 1 mm")
	case !hangs:
		return nil
	case b.Kind != physics.JointBall && b.Kind != physics.JointHinge && b.Kind != physics.JointFixed:
		return errors.New("a bone hangs on a ball joint, a hinge or a fixed joint")
	case !finite(b.Middle.W) || !finite3(b.Middle.V) || !isUnit(b.Middle):
		return errors.New("the bone's Middle is not of length 1")
	case b.Kind == physics.JointFixed:
		return nil
	case !(axis > 0) || !finite(axis):
		return errors.New("the bone's Axis must be finite and not zero")
	case !finite(b.Min, b.Max) || b.Min > b.Max || b.Min < -halfTurn || b.Max > halfTurn:
		return errors.New("the bone's Min and Max must be from -π to π, and Min not above Max")
	case b.Kind == physics.JointBall && !(b.Swing >= 0 && b.Swing <= halfTurn):
		return errors.New("the bone's Swing must be from 0 to π")
	}
	return nil
}

const (
	smallest = 0.001  // m, of a bone
	lightest = 0.2    // of what hangs right on a bone, that it weighs
	halfTurn = 3.1416 // rad, what package physics takes for π
)

// body is where the bone's body is when its joint is at j, at a scale.
func (b *bone) body(j pose, s float32) pose {
	return pose{madd(j.at, rotate(j.rot, b.off), s), unit(mul(j.rot, b.turn))}
}

// jointOf is where the bone's joint is when its body is at p.
func (b *bone) jointOf(p pose, s float32) pose {
	return pose{madd(p.at, rotate(p.rot, b.anchor), s), unit(mul(p.rot, conj(b.turn)))}
}

// core is the segment in the middle of a body and how far around it the body
// reaches: exact for a capsule, and for a box as far as its middle extent.
func (b *bone) core(p pose, s float32) (from, to vec3, radius float32) {
	arm, r := vec3{0, float32(b.height * 0.5), 0}, b.radius
	if b.shape == physics.ShapeBox {
		h := b.half
		long := 0
		for i := range 3 {
			if h[i] > h[long] {
				long = i
			}
		}
		r = max(min(h[0], h[1]), min(max(h[0], h[1]), h[2]))
		arm = vec3{}
		arm[long] = h[long] - r
	}
	arm = scale(rotate(p.rot, arm), s)
	return sub(p.at, arm), add(p.at, arm), float32(r * s)
}

// bottom is the height of the lowest point of a body.
func (b *bone) bottom(p pose, s float32) float32 {
	if b.shape == physics.ShapeBox {
		y := unrotate(p.rot, vec3{0, 1, 0})
		return p.at[1] - float32((float32(abs(y[0])*b.half[0])+float32(abs(y[1])*b.half[1])+float32(abs(y[2])*b.half[2]))*s)
	}
	from, to, r := b.core(p, s)
	return min(from[1], to[1]) - r
}

func abs(x float32) float32 { return max(x, -x) }

// meeting appends the pairs of bones that reach into each other by more than
// a depth, but not those that a joint connects: they never collide.
func (s *spec) meeting(poses []pose, size, depth float32, dst [][2]int) [][2]int {
	for i := range s.bones {
		p1, q1, r1 := s.bones[i].core(poses[i], size)
		for k := i + 1; k < len(s.bones); k++ {
			if s.bones[k].above == i {
				continue
			}
			p2, q2, r2 := s.bones[k].core(poses[k], size)
			if segments(p1, q1, p2, q2) < r1+r2-depth {
				dst = append(dst, [2]int{i, k})
			}
		}
	}
	return dst
}

// seedOf names a bone within any character that has it.
func seedOf(name string) uuid.UUID {
	sum := sha256.Sum256([]byte("bone " + name))
	return uuid.UUID(sum[:16])
}

// bodyID starts with letters that tell the bodies from other entities at a
// glance.
func bodyID(root, seed uuid.UUID) uuid.UUID {
	id := world.SubID(root, seed)
	copy(id[:], "ragdol")
	return id
}

// BodyID returns the stable ID of the body that a joint has while its
// character is down: for an impulse, or to ask for its velocity.
func BodyID(root uuid.UUID, joint string) uuid.UUID { return bodyID(root, seedOf(joint)) }

// label is the text of a name that a component can hold.
func label(name string) (core.Text, error) {
	if name == "" {
		return 0, errors.New("no name")
	}
	return core.NewText(name)
}
