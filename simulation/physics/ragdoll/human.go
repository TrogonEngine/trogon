//god3:sim

package ragdoll

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Human says which joints of a skeleton are whose, by their index, -1 for one
// that is not there. Without hips, upper and lower legs there is no doll; the
// rest may be missing, and its bodies are then too, or reach further.
type Human struct {
	Hips  int
	Spine []int // from the hips up
	Head  int
	// Arms and Legs are the left one, then the right one.
	Arms, Legs [2]Limb
}

// Limb is the joints of an arm or a leg: shoulder, elbow and wrist, or hip,
// knee and ankle.
type Limb struct{ Upper, Lower, End int }

// Humanoid describes a person of 75 kg from the rest pose of a skeleton and
// the names of its joints, see [FindHuman]: hips, up to two pieces of trunk,
// head, arms and legs with feet, with the limits of a person. Hands go with
// the forearms: one as light as that gives way when a person lies on it.
// Change what the character needs in the result, such as Mass.
func Humanoid(joints []Joint) (Doll, error) {
	h, err := FindHuman(joints)
	if err != nil {
		return Doll{}, err
	}
	return h.Doll(joints)
}

type role uint8

const (
	noRole role = iota
	hips
	spine
	head
	shoulder
	upperArm
	lowerArm
	hand
	upperLeg
	lowerLeg
	foot
	roles
)

func (r role) String() string {
	return [...]string{"nothing", "hips", "spine", "head", "shoulder", "upper arm", "lower arm", "hand", "upper leg", "lower leg", "foot"}[r]
}

// FindHuman finds the joints of a person by their names: those of Mixamo,
// Unreal, Blender and VRM, and plain ones. It fails when two joints claim to
// be the same one, or the hips or a leg are missing.
func FindHuman(joints []Joint) (Human, error) {
	h := Human{Hips: -1, Head: -1}
	for i := range 2 {
		h.Arms[i], h.Legs[i] = Limb{-1, -1, -1}, Limb{-1, -1, -1}
	}
	if _, err := Places(joints); err != nil {
		return h, err
	}
	// Rigs with joints to deform and joints to control name the former.
	deform := slices.ContainsFunc(joints, func(j Joint) bool { return strings.HasPrefix(j.Name, "DEF-") })
	var found [roles][2]int
	for r := range found {
		found[r] = [2]int{-1, -1}
	}
	above := func(a, b int) bool {
		for b = joints[b].Parent; b > a; b = joints[b].Parent {
		}
		return a == b
	}
	for i := range joints {
		if deform && !strings.HasPrefix(joints[i].Name, "DEF-") {
			continue
		}
		r, side := roleOf(joints[i].Name)
		if r == noRole {
			continue
		}
		if r == spine {
			h.Spine = append(h.Spine, i)
			continue
		}
		if was := found[r][side]; was < 0 {
			found[r][side] = i
		} else if !above(was, i) { // the second half of one that is in pieces
			return h, fmt.Errorf("joints %q and %q both look like the %s", joints[was].Name, joints[i].Name, r)
		}
	}
	for i := range h.Spine[min(1, len(h.Spine)):] {
		if a, b := h.Spine[i], h.Spine[i+1]; !above(a, b) {
			return h, fmt.Errorf("joints %q and %q both look like the spine", joints[a].Name, joints[b].Name)
		}
	}
	for i := range 2 {
		if found[upperArm][i] < 0 {
			found[upperArm][i] = found[shoulder][i]
		}
		h.Arms[i] = Limb{found[upperArm][i], found[lowerArm][i], found[hand][i]}
		h.Legs[i] = Limb{found[upperLeg][i], found[lowerLeg][i], found[foot][i]}
	}
	h.Hips, h.Head = found[hips][0], found[head][0]
	if l, r := h.Legs[0].Upper, h.Legs[1].Upper; h.Hips < 0 && len(h.Spine) > 0 && l >= 0 && r >= 0 && above(h.Spine[0], l) && above(h.Spine[0], r) {
		h.Hips, h.Spine = h.Spine[0], h.Spine[1:] // one chain from the hips to the head
	}
	return h, h.check(joints)
}

func (h *Human) check(joints []Joint) error {
	in := func(i int) bool { return i >= 0 && i < len(joints) }
	var missing []string
	need := func(i int, what string) {
		if !in(i) {
			missing = append(missing, what)
		}
	}
	need(h.Hips, "hips")
	for i, side := range [2]string{"left ", "right "} {
		need(h.Legs[i].Upper, side+"upper leg")
		need(h.Legs[i].Lower, side+"lower leg")
	}
	if len(missing) > 0 {
		return errors.New("no joint for the " + strings.Join(missing, ", "))
	}
	for _, i := range slices.Concat(h.Spine, []int{h.Head, h.Arms[0].Upper, h.Arms[0].Lower, h.Arms[0].End,
		h.Arms[1].Upper, h.Arms[1].Lower, h.Arms[1].End, h.Legs[0].End, h.Legs[1].End}) {
		if i >= len(joints) {
			return fmt.Errorf("there is no joint %d", i)
		}
	}
	return nil
}

// roleOf reads a name. The side is 0 for the left and for what has none.
func roleOf(name string) (role, int) {
	if i := strings.LastIndexAny(name, ":|/"); i >= 0 {
		name = name[i+1:]
	}
	stem, side := "", -1
	r := []rune(name)
	for i := 0; i < len(r); {
		k := i + 1
		switch {
		case !unicode.IsLetter(r[i]):
			i = k // digits and separators
			continue
		default:
			for k < len(r) && unicode.IsLetter(r[k]) && !(unicode.IsUpper(r[k]) && unicode.IsLower(r[k-1])) {
				k++
			}
		}
		t := strings.ToLower(string(r[i:k]))
		i = k
		switch t {
		case "l", "left":
			side = 0
		case "r", "right":
			side = 1
		case "def", "bip", "j", "jnt", "joint", "bone", "bind", "c", "mixamorig":
		case "ik", "fk", "pole", "ctrl", "org", "mch", "twist", "roll", "end", "nub", "tip", "target", "socket", "helper":
			return noRole, 0
		default:
			stem += t
		}
	}
	if side < 0 {
		for i, s := range [2]string{"left", "right"} {
			if rest, ok := strings.CutPrefix(stem, s); ok {
				stem, side = rest, i
			} else if rest, ok := strings.CutSuffix(stem, s); ok {
				stem, side = rest, i
			}
		}
	}
	if side < 0 {
		switch stem {
		case "hips", "hip", "pelvis":
			return hips, 0
		case "spine", "chest", "upperchest", "torso", "abdomen", "waist":
			return spine, 0
		case "head":
			return head, 0
		}
		return noRole, 0
	}
	switch stem {
	case "shoulder", "clavicle", "collar":
		return shoulder, side
	case "arm", "upperarm", "uparm":
		return upperArm, side
	case "forearm", "lowerarm", "elbow":
		return lowerArm, side
	case "hand", "wrist":
		return hand, side
	case "hip", "upleg", "upperleg", "thigh":
		return upperLeg, side
	case "leg", "lowerleg", "calf", "shin", "knee":
		return lowerLeg, side
	case "foot", "ankle":
		return foot, side
	}
	return noRole, 0
}

// Doll is [Humanoid] for joints that were found already. Thickness goes by
// the length of the limbs, and mass by what the parts of a person weigh.
func (h Human) Doll(joints []Joint) (Doll, error) {
	d := DefaultDoll()
	places, err := Places(joints)
	if err != nil {
		return d, err
	}
	if err := h.check(joints); err != nil {
		return d, err
	}
	d.Joints = slices.Clone(joints)
	for i := range d.Joints {
		d.Joints[i].Bone = nil
	}
	m := &modeler{places: places, d: &d, up: vec3{0, 1, 0}}
	left, l := normalize(flat(sub(m.at(h.Legs[0].Upper), m.at(h.Legs[1].Upper))))
	if l == 0 {
		return d, fmt.Errorf("joints %q and %q are in the same place", joints[h.Legs[0].Upper].Name, joints[h.Legs[1].Upper].Name)
	}
	m.left, m.front = left, cross(left, m.up)
	d.Front = m.front
	m.build(&h)
	return d, d.Validate()
}

// modeler makes the bones of a person.
type modeler struct {
	places          []world.GlobalTransform
	d               *Doll
	left, up, front vec3
	size            float32 // about the height of the person
}

func (m *modeler) at(i int) vec3 { return m.places[i].Position }

func (m *modeler) build(h *Human) {
	leg := length(sub(m.at(h.Legs[0].Lower), m.at(h.Legs[0].Upper)))
	m.size = float32(leg * 4)

	thigh := float32(leg * 0.16)
	hipsAt := scale(add(m.at(h.Legs[0].Upper), m.at(h.Legs[1].Upper)), 0.5)
	width := float32(length(sub(m.at(h.Legs[0].Upper), m.at(h.Legs[1].Upper)))*0.5) + thigh
	depth := float32(m.size * 0.06)

	// The trunk ends at the shoulders, or short of the head.
	end := hipsAt[1] + float32(m.size*0.3)
	if h.Head >= 0 {
		end = m.at(h.Head)[1] - float32(m.size*0.06)
	}
	broad := width
	if a, b := h.Arms[0].Upper, h.Arms[1].Upper; a >= 0 && b >= 0 {
		end = float32((m.at(a)[1]+m.at(b)[1])*0.5) + float32(m.size*0.02)
		arm := float32(0.02 * m.size)
		broad = max(float32(length(flat(sub(m.at(a), m.at(b))))*0.5)-arm, float32(width*0.7))
	}
	// It bends at the first joint of the spine, and at the one that is
	// nearest to the middle of the rest.
	waist, chest := -1, -1
	if len(h.Spine) > 0 {
		waist = h.Spine[0]
		mid := m.at(waist)[1] + float32((end-m.at(waist)[1])*0.4)
		for _, i := range h.Spine[1:] {
			if chest < 0 || abs(m.at(i)[1]-mid) < abs(m.at(chest)[1]-mid) {
				chest = i
			}
		}
	}
	low := hipsAt[1] - thigh
	high := end
	if waist >= 0 {
		high = m.at(waist)[1]
	}
	m.box(h.Hips, low, high, width, depth, 0.142)
	if waist >= 0 {
		to, share := end, float32(0.355)
		if chest >= 0 {
			to, share = m.at(chest)[1], 0.139
		}
		b := m.box(waist, high, to, float32((width+broad)*0.5), depth, share)
		b.Axis, b.Swing, b.Min, b.Max = m.up, 0.45, -0.4, 0.4
	}
	if chest >= 0 {
		b := m.box(chest, m.at(chest)[1], end, broad, float32(depth*1.1), 0.216)
		b.Axis, b.Swing, b.Min, b.Max = m.up, 0.35, -0.4, 0.4
	}
	if h.Head >= 0 {
		r := float32(m.size * 0.055)
		from := m.at(h.Head)
		b := m.capsule(h.Head, from, madd(from, m.up, float32(m.size*0.14)), r, 0.081)
		b.Axis, b.Swing, b.Min, b.Max = m.up, 0.7, -0.9, 0.9
	}
	for i := range 2 {
		out := m.left
		if i == 1 {
			out = neg(out)
		}
		m.arm(&h.Arms[i], out)
		m.leg(&h.Legs[i], out, thigh)
	}
}

// box makes the trunk between two heights.
func (m *modeler) box(joint int, low, high, width, depth, share float32) *Bone {
	low, high = min(low, high), max(low, high)
	half := max(float32((high-low)*0.5), float32(m.size*0.02))
	c := m.at(joint)
	c[1] = float32((low + high) * 0.5)
	b := &Bone{
		Shape: physics.ShapeBox, Center: c, Turn: basis(m.left, m.up, m.front), HalfExtents: vec3{width, half, depth},
		Share: share, Kind: physics.JointBall, Axis: m.up,
	}
	m.d.Joints[joint].Bone = b
	return b
}

func (m *modeler) capsule(joint int, from, to vec3, radius, share float32) *Bone {
	b := Capsule(from, to, radius)
	b.Share = share
	m.d.Joints[joint].Bone = &b
	return &b
}

// limb makes the two long bones of a limb. The lower one goes on beyond the
// last joint by more.
func (m *modeler) limb(l *Limb, more, thick, thin, upper, lower float32) (a, b *Bone) {
	from, knee := m.at(l.Upper), m.at(l.Lower)
	long := length(sub(knee, from))
	end := madd(knee, sub(knee, from), 0.9)
	if l.End >= 0 {
		end = m.at(l.End)
	}
	along, _ := normalize(sub(end, knee))
	end = madd(end, along, more)
	a = m.capsule(l.Upper, from, knee, float32(thick*long), upper)
	b = m.capsule(l.Lower, knee, end, float32(thin*long), lower)
	return a, b
}

// bend makes a hinge of a bone below another one. It goes from straight to
// most, towards a direction.
func bend(above, b *Bone, towards vec3, most float32) {
	axis, l := normalize(cross(b.Axis, towards))
	if l < 0.1 { // it points there already
		axis, _ = normalize(cross(b.Axis, vec3{0, 1, 0}))
		if axis == (vec3{}) {
			axis = vec3{1, 0, 0}
		}
	}
	// What it is bent at rest, which counts as 0.
	now := clamp(dot(cross(above.Axis, b.Axis), axis), -0.5, 1)
	b.Kind, b.Axis, b.Min, b.Max = physics.JointHinge, axis, -now, most-now
}

func (m *modeler) arm(l *Limb, out vec3) {
	if l.Upper < 0 || l.Lower < 0 {
		return
	}
	a, b := m.limb(l, float32(m.size*0.07), 0.16, 0.13, 0.028, 0.03)
	// An arm reaches up, down and across, less to the back.
	mid, _ := normalize(add(madd(scale(out, 0.6), m.up, -0.35), scale(m.front, 0.7)))
	a.Middle, a.Swing, a.Min, a.Max = between(a.Axis, mid), 1.75, -1.4, 1.4
	bend(a, b, m.front, 2.4)
}

func (m *modeler) leg(l *Limb, out vec3, thigh float32) {
	a, b := m.limb(l, 0, 0.16, 0.12, 0.1, 0.0465)
	mid, _ := normalize(add(madd(scale(out, 0.2), m.up, -1), scale(m.front, 0.5)))
	a.Middle, a.Swing, a.Min, a.Max = between(a.Axis, mid), 1.1, -0.6, 0.6
	bend(a, b, neg(m.front), 2.4)
	if l.End < 0 {
		return
	}
	// The sole is at the ground that the skeleton stands on, if it does.
	end := m.at(l.End)
	high := float32(m.size * 0.05)
	if y := end[1]; y > float32(m.size*0.02) && y < float32(m.size*0.1) {
		high = y
	}
	foot := float32(m.size * 0.03)
	c := madd(madd(end, m.front, foot), m.up, float32(high*-0.5))
	m.d.Joints[l.End].Bone = &Bone{
		Shape: physics.ShapeBox, Center: c, Turn: basis(m.left, m.up, m.front),
		HalfExtents: vec3{float32(m.size * 0.026), float32(high * 0.5), float32(m.size * 0.07)},
		Share:       0.03, Kind: physics.JointHinge, Axis: m.left, Min: -0.5, Max: 0.9,
	}
}
