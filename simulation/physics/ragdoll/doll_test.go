package ragdoll

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// named makes joints without turns from names and places: "name<parent".
func named(list ...any) []Joint {
	var out []Joint
	var at []vec3
	for i := 0; i < len(list); i += 2 {
		name, parent, _ := strings.Cut(list[i].(string), "<")
		j, p := Joint{Name: name, Parent: -1}, list[i+1].(vec3)
		local := p
		for k := range out {
			if out[k].Name == parent {
				j.Parent, local = k, sub(p, at[k])
			}
		}
		j.Rest = world.Transform{Position: local, Rotation: identity(), Scale: vec3{1, 1, 1}}
		out, at = append(out, j), append(at, p)
	}
	return out
}

func two() Doll {
	d := DefaultDoll()
	d.Joints = named("hips", vec3{0, 1, 0}, "leg<hips", vec3{0, .9, 0}, "toe<leg", vec3{0, .1, 0})
	a, b := Capsule(vec3{0, 1, 0}, vec3{0, 1.5, 0}, .1), Capsule(vec3{0, .9, 0}, vec3{0, .2, 0}, .05)
	d.Joints[0].Bone, d.Joints[1].Bone = &a, &b
	return d
}

func TestValidateNamesTheBone(t *testing.T) {
	if d := two(); d.Validate() != nil {
		t.Fatal(d.Validate())
	}
	nan, inf := float32(math.NaN()), float32(math.Inf(1))
	leg := func(set func(*Bone)) func(*Doll) { return func(d *Doll) { set(d.Joints[1].Bone) } }
	for _, c := range []struct {
		name, want string
		set        func(*Doll)
	}{
		{"no joints", "no joints", func(d *Doll) { d.Joints = nil }},
		{"too many", "at most 1024", func(d *Doll) { d.Joints = make([]Joint, MaxJoints+1) }},
		{"no bones", "no joint has a bone", func(d *Doll) { d.Joints[0].Bone, d.Joints[1].Bone = nil, nil }},
		{"mass", "Mass", func(d *Doll) { d.Mass = 0 }},
		{"mass nan", "Mass", func(d *Doll) { d.Mass = nan }},
		{"front", "Front", func(d *Doll) { d.Front = vec3{0, 1, 0} }},
		{"front nan", "Front", func(d *Doll) { d.Front = vec3{nan, 0, 0} }},
		{"friction", "Friction", func(d *Doll) { d.Friction = -1 }},
		{"damping", "damping", func(d *Doll) { d.AngularDamping = inf }},
		{"no name", `joint 2 ""`, func(d *Doll) { d.Joints[2].Name = "" }},
		{"twice", `joint 2 "leg"`, func(d *Doll) { d.Joints[2].Name = "leg" }},
		{"parent", `"leg"`, func(d *Doll) { d.Joints[1].Parent = 2 }},
		{"rest", `"toe"`, func(d *Doll) { d.Joints[2].Rest.Position[0] = nan }},
		{"two tops", `joint 1 "leg": it has no bone above it, and neither has "hips"`, func(d *Doll) { d.Joints[1].Parent = -1 }},
		{"center", `joint 1 "leg": the bone's Center`, leg(func(b *Bone) { b.Center[1] = inf })},
		{"turn", `joint 1 "leg": the bone's Turn`, leg(func(b *Bone) { b.Turn = mgl32.Quat{W: 3} })},
		{"share", `joint 1 "leg": the bone's Share`, leg(func(b *Bone) { b.Share = 0 })},
		{"tiny share", `joint 1 "leg": the bone's Share`, func(d *Doll) {
			d.Joints[0].Bone.Share, d.Joints[1].Bone.Share = math.MaxFloat32, math.SmallestNonzeroFloat32
		}},
		{"light", `joint 0 "hips": the bone weighs 6.82 kg and holds 68.2 kg`, func(d *Doll) { d.Joints[0].Bone.Share, d.Joints[1].Bone.Share = 1, 10 }},
		{"far", `joint 1 "leg": it is too far outside the bone of "hips"`, func(d *Doll) { d.Joints[0].Bone.Center[0] = 2 }},
		{"shape", `joint 1 "leg": a bone is a capsule or a box`, leg(func(b *Bone) { b.Shape = 77 })},
		{"radius", `joint 1 "leg": the bone's Radius`, leg(func(b *Bone) { b.Radius = nan })},
		{"height", `joint 1 "leg": the bone's Radius`, leg(func(b *Bone) { b.Height = -1 })},
		{"box", `joint 1 "leg": the bone's HalfExtents`, leg(func(b *Bone) { b.Shape, b.HalfExtents = physics.ShapeBox, vec3{1, 0, 1} })},
		{"kind", `joint 1 "leg"`, leg(func(b *Bone) { b.Kind = physics.JointSlider })},
		{"axis", `joint 1 "leg"`, leg(func(b *Bone) { b.Axis = vec3{} })},
		{"swing", `joint 1 "leg"`, leg(func(b *Bone) { b.Swing = 4 })},
		{"limits", `joint 1 "leg"`, leg(func(b *Bone) { b.Min, b.Max = 1, -1 })},
		{"limit nan", `joint 1 "leg"`, leg(func(b *Bone) { b.Max = nan })},
		{"middle", `joint 1 "leg"`, leg(func(b *Bone) { b.Middle = mgl32.Quat{W: nan} })},
	} {
		d := two()
		c.set(&d)
		if err := d.Validate(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
}

func TestCompileSharesTheMass(t *testing.T) {
	d := two()
	d.Mass = 60
	d.Joints[0].Bone.Share, d.Joints[1].Bone.Share = 2, 1
	s, err := compile(&d)
	if err != nil {
		t.Fatal(err)
	}
	if a, b := s.bones[0].mass, s.bones[1].mass; a != 40 || b != 20 {
		t.Errorf("%v and %v kg", a, b)
	}
	if s.bones[1].above != 0 || s.bone[2] != -1 {
		t.Error("wrong bones")
	}
	// Neighbours may overlap, for what is joined does not collide.
	if len(s.apart) != 0 {
		t.Errorf("apart %v", s.apart)
	}
}

// Two bones that are in each other at rest and have no joint between them.
func TestMeeting(t *testing.T) {
	d := DefaultDoll()
	d.Joints = named("hips", vec3{0, 1, 0}, "l<hips", vec3{.05, .9, 0}, "r<hips", vec3{-.05, .9, 0}, "far<hips", vec3{.2, .9, 0})
	for i, x := range []float32{0, .05, -.05, .3} {
		b := Capsule(vec3{x, 1, 0}, vec3{x, .5, 0}, .07)
		d.Joints[i].Bone = &b
	}
	s, err := compile(&d)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(s.apart) != "[[1 2]]" {
		t.Errorf("%v", s.apart)
	}
}

func TestBodyIDs(t *testing.T) {
	seen := map[string]bool{}
	for r := range 20 {
		for j := range 50 {
			id := BodyID([16]byte{1, 2, 15: byte(r)}, fmt.Sprint("joint", j))
			if seen[id.String()] {
				t.Fatal("an ID twice")
			}
			seen[id.String()] = true
		}
	}
}

func TestRoleOf(t *testing.T) {
	for _, c := range []struct {
		name string
		want role
		side int
	}{
		{"mixamorig:Hips", hips, 0}, {"pelvis", hips, 0}, {"Hip", hips, 0}, {"Bip01 Pelvis", hips, 0},
		{"spine_01", spine, 0}, {"UpperChest", spine, 0}, {"DEF-spine.003", spine, 0},
		{"Head", head, 0}, {"HeadTop_End", noRole, 0}, {"J_Bip_C_Head", head, 0},
		{"clavicle_l", shoulder, 0}, {"RightShoulder", shoulder, 1},
		{"upperarm_r", upperArm, 1}, {"LeftArm", upperArm, 0}, {"Arm.L", upperArm, 0}, {"rightUpperArm", upperArm, 1},
		{"lowerarm_l", lowerArm, 0}, {"mixamorig:RightForeArm", lowerArm, 1}, {"J_Bip_L_LowerArm", lowerArm, 0},
		{"hand_r", hand, 1}, {"LeftHand", hand, 0}, {"lefthand", hand, 0}, {"LeftHandIndex1", noRole, 0}, {"ik_hand_l", noRole, 0},
		{"LeftUpLeg", upperLeg, 0}, {"thigh_r", upperLeg, 1}, {"DEF-thigh.L", upperLeg, 0}, {"L Hip", upperLeg, 0},
		{"RightLeg", lowerLeg, 1}, {"calf_l", lowerLeg, 0}, {"shin.R", lowerLeg, 1}, {"calf_twist_01_l", noRole, 0},
		{"foot_l", foot, 0}, {"R_Ankle", foot, 1}, {"LeftToeBase", noRole, 0},
		{"tail", noRole, 0}, {"", noRole, 0}, {"__", noRole, 0}, {"left", noRole, 0}, {"hand", noRole, 0},
	} {
		if r, side := roleOf(c.name); r != c.want || side != c.side {
			t.Errorf("%q is the %v of side %d, want %v of %d", c.name, r, side, c.want, c.side)
		}
	}
}

func body() []Joint {
	return named("hips", vec3{0, 1, 0}, "spine<hips", vec3{0, 1.1, 0}, "chest<spine", vec3{0, 1.3, 0}, "head<chest", vec3{0, 1.55, 0},
		"arm.l<chest", vec3{.2, 1.42, 0}, "forearm.l<arm.l", vec3{.48, 1.42, 0}, "arm.r<chest", vec3{-.2, 1.42, 0}, "forearm.r<arm.r", vec3{-.48, 1.42, 0},
		"thigh.l<hips", vec3{.1, .95, 0}, "shin.l<thigh.l", vec3{.1, .5, 0}, "foot.l<shin.l", vec3{.1, .08, 0},
		"thigh.r<hips", vec3{-.1, .95, 0}, "shin.r<thigh.r", vec3{-.1, .5, 0}, "foot.r<shin.r", vec3{-.1, .08, 0})
}

func without(joints []Joint, names ...string) []Joint {
	for i := range joints {
		for _, n := range names {
			if joints[i].Name == n {
				joints[i].Name = fmt.Sprint("helper", i)
			}
		}
	}
	return joints
}

func TestHumanoid(t *testing.T) {
	count := func(d Doll) (n int) {
		for _, j := range d.Joints {
			if j.Bone != nil {
				n++
			}
		}
		return n
	}
	d, err := Humanoid(body())
	if err != nil {
		t.Fatal(err)
	}
	if n := count(d); n != 14 {
		t.Errorf("%d bones", n)
	}
	if d.Front != (vec3{0, 0, 1}) {
		t.Errorf("front %v", d.Front)
	}
	for _, c := range []struct {
		gone []string
		want int
	}{
		{[]string{"chest"}, 13}, {[]string{"spine", "chest"}, 12}, {[]string{"head"}, 13}, {[]string{"foot.l", "foot.r"}, 12},
		{[]string{"arm.l"}, 12}, {[]string{"arm.l", "arm.r", "head", "spine", "chest"}, 7},
	} {
		d, err := Humanoid(without(body(), c.gone...))
		if err != nil {
			t.Errorf("without %v: %v", c.gone, err)
		} else if n := count(d); n != c.want {
			t.Errorf("without %v: %d bones, want %d", c.gone, n, c.want)
		}
	}
	// One that faces another way, or is made in centimetres by its root.
	turned := body()
	for i := range turned {
		p := turned[i].Rest.Position
		turned[i].Rest.Position = vec3{p[2], p[1], -p[0]}
	}
	if d, err := Humanoid(turned); err != nil || length(sub(d.Front, vec3{1, 0, 0})) > 1e-6 {
		t.Errorf("turned: front %v, %v", d.Front, err)
	}

	both := body()
	both[6].Name = "upperarm.l"
	loop := body()
	loop[3].Parent = 9
	flatHips := body()
	flatHips[8].Rest.Position, flatHips[11].Rest.Position = vec3{}, vec3{}
	for _, c := range []struct {
		want   string
		joints []Joint
	}{
		{"no joint for the hips", without(body(), "hips", "spine", "chest")},
		{"right lower leg", without(body(), "shin.r")},
		{`joints "arm.l" and "upperarm.l" both look like the upper arm`, both},
		{`"head"`, loop},
		{"in the same place", flatHips},
		{"no joint for the hips, left upper leg", nil},
	} {
		if _, err := Humanoid(c.joints); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v, want %q", err, c.want)
		}
	}
	// Roles by hand.
	h := Human{Hips: 0, Head: 99, Arms: [2]Limb{{-1, -1, -1}, {-1, -1, -1}}, Legs: [2]Limb{{8, 9, 10}, {11, 12, 13}}}
	if _, err := h.Doll(body()); err == nil || !strings.Contains(err.Error(), "no joint 99") {
		t.Error(err)
	}
	h.Head = -1
	if d, err := h.Doll(body()); err != nil || count(d) != 7 {
		t.Errorf("%d bones, %v", count(d), err)
	}
}

// The second half of a thigh that is in pieces is no second thigh, and the
// first joint of one chain is the hips.
func TestFindHumanRigify(t *testing.T) {
	joints := named("root", vec3{}, "ORG-spine<root", vec3{0, 1, 0}, "DEF-spine<root", vec3{0, 1, 0}, "DEF-spine.001<DEF-spine", vec3{0, 1.2, 0},
		"DEF-thigh.L<DEF-spine", vec3{.1, .9, 0}, "DEF-thigh.L.001<DEF-thigh.L", vec3{.1, .7, 0}, "DEF-shin.L<DEF-thigh.L.001", vec3{.1, .5, 0},
		"DEF-thigh.R<DEF-spine", vec3{-.1, .9, 0}, "DEF-shin.R<DEF-thigh.R", vec3{-.1, .5, 0})
	h, err := FindHuman(joints)
	if err != nil {
		t.Fatal(err)
	}
	if h.Hips != 2 || fmt.Sprint(h.Spine) != "[3]" || h.Legs[0] != (Limb{4, 6, -1}) || h.Legs[1] != (Limb{7, 8, -1}) {
		t.Errorf("%+v", h)
	}
}

func TestEase(t *testing.T) {
	was := float32(0)
	for k := range uint32(31) {
		x := ease(k, 30)
		if x < was || x > 1 {
			t.Errorf("%d: %v after %v", k, x, was)
		}
		was = x
	}
	if ease(0, 30) != 0 || ease(30, 30) != 1 || ease(0, 0) != 1 {
		t.Error("ends")
	}
}

// No description makes it panic.
func FuzzDoll(f *testing.F) {
	f.Add(float32(1), float32(.1), float32(.2), float32(1), uint8(0), uint8(1))
	f.Fuzz(func(t *testing.T, a, b, c, d float32, shape, kind uint8) {
		doll := two()
		bone := doll.Joints[1].Bone
		bone.Radius, bone.Height, bone.HalfExtents, bone.Share = a, b, vec3{a, b, c}, d
		bone.Shape, bone.Kind, bone.Axis, bone.Min, bone.Max, bone.Swing = shape, kind, vec3{a, c, d}, -b, c, d
		bone.Center, bone.Middle = vec3{d, c, b}, quat{W: a, V: vec3{b, c, d}}
		doll.Joints[2].Rest.Scale = vec3{c, d, a}
		if s, err := compile(&doll); err == nil {
			for _, b := range s.bones {
				if !finite(b.mass) || !finite3(b.off) || !finite3(b.anchor) || !finite3(b.axis) || !isUnit(b.rest) {
					t.Fatalf("%+v", b)
				}
			}
		}
	})
}
