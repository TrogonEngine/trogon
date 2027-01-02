package retarget_test

import (
	"math"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/actors/animation/retarget"
)

// body describes a synthetic humanoid. All lengths are metres before unit.
type body struct {
	legs, arms float32
	spine      int     // joints between hips and neck
	droop      float32 // arm angle below horizontal in the bind pose: 0 is a T-pose
	spread     float32 // sideways angle of the legs in the bind pose
	roll       float32 // extra turn of every joint's own axes
	unit       float32 // model units per metre
	root       anim.Local
	twists     bool // joints halfway along arms and shins
	fingers    bool
	shin       float32 // share of the leg below the knee, default .48
}

func human() body {
	return body{legs: 1, arms: 1, spine: 3, unit: 1, root: anim.Identity()}
}

func (b body) build(tb testing.TB) retarget.Skeleton {
	tb.Helper()
	if b.shin == 0 {
		b.shin = .48
	}
	type node struct {
		name, parent string
		at           mgl32.Vec3
	}
	leg := .9 * b.legs
	hip := leg + .08
	nodes := []node{{"Hips", "", mgl32.Vec3{0, hip, 0}}}
	prev := "Hips"
	for i := range b.spine {
		name := "Spine"
		if i > 0 {
			name += string(rune('0' + i))
		}
		nodes = append(nodes, node{name, prev, mgl32.Vec3{0, hip + .1 + .35*float32(i)/float32(max(1, b.spine-1)), 0}})
		prev = name
	}
	chest := prev
	nodes = append(nodes, node{"Neck", chest, mgl32.Vec3{0, hip + .55, 0}}, node{"Head", "Neck", mgl32.Vec3{0, hip + .65, .01}})
	sn, cs := math.Sincos(float64(b.droop))
	for _, s := range []struct {
		name string
		x    float32
	}{{"Left", 1}, {"Right", -1}} {
		shoulder := mgl32.Vec3{s.x * .18, hip + .5, 0}
		along := func(d float32) mgl32.Vec3 {
			return shoulder.Add(mgl32.Vec3{s.x * float32(cs), -float32(sn), 0}.Mul(d * b.arms))
		}
		nodes = append(nodes, node{s.name + "Shoulder", chest, mgl32.Vec3{s.x * .05, hip + .48, 0}}, node{s.name + "Arm", s.name + "Shoulder", shoulder})
		elbow := s.name + "Arm"
		if b.twists {
			nodes = append(nodes, node{s.name + "ArmTwist", elbow, along(.14)})
			elbow = s.name + "ArmTwist"
		}
		nodes = append(nodes, node{s.name + "ForeArm", elbow, along(.28)})
		wrist := s.name + "ForeArm"
		if b.twists {
			nodes = append(nodes, node{s.name + "ForeArmTwist", wrist, along(.4)})
			wrist = s.name + "ForeArmTwist"
		}
		nodes = append(nodes, node{s.name + "Hand", wrist, along(.53)})
		if b.fingers {
			for f, n := range []string{"Thumb", "Index", "Middle", "Ring", "Pinky"} {
				parent := s.name + "Hand"
				for k := range 3 {
					name := s.name + "Hand" + n + string(rune('1'+k))
					nodes = append(nodes, node{name, parent, along(.6 + .03*float32(k)).Add(mgl32.Vec3{0, 0, .02 * float32(2-f)})})
					parent = name
				}
			}
		}
		x := s.x * .1
		sin, cos := math.Sincos(float64(b.spread))
		down := func(d float32) mgl32.Vec3 { return mgl32.Vec3{x + s.x*float32(sin)*d, hip - float32(cos)*d, 0} }
		nodes = append(nodes,
			node{s.name + "UpLeg", "Hips", mgl32.Vec3{x, hip, 0}},
			node{s.name + "Leg", s.name + "UpLeg", down(leg * (1 - b.shin))},
			node{s.name + "Foot", s.name + "Leg", down(leg)},
			node{s.name + "ToeBase", s.name + "Foot", down(leg).Add(mgl32.Vec3{0, -.06, .13})})
	}
	out := retarget.Skeleton{Names: []string{"Armature"}, Joints: []anim.Joint{{Parent: -1, Bind: b.root}}}
	world := []mgl32.Mat4{b.root.Matrix()}
	index := map[string]int{"": 0}
	for i, n := range nodes {
		p := index[n.parent]
		index[n.name] = len(out.Joints)
		// Every joint gets its own axes.
		q := mgl32.QuatRotate(b.roll*float32(i%5), mgl32.Vec3{1, float32(i % 3), .5}.Normalize())
		m := mgl32.Translate3D(n.at[0]*b.unit, n.at[1]*b.unit, n.at[2]*b.unit).Mul4(q.Mat4()).Mul4(mgl32.Scale3D(b.root.Scale[0], b.root.Scale[0], b.root.Scale[0]))
		local := world[p].Inv().Mul4(m)
		scale := mgl32.Vec3{local.Col(0).Len(), local.Col(1).Len(), local.Col(2).Len()}
		turn := mgl32.Mat4ToQuat(local.Mul4(mgl32.Scale3D(1/scale[0], 1/scale[1], 1/scale[2]))).Normalize()
		bind := anim.Local{Position: local.Col(3).Vec3(), Scale: scale, Rotation: turn}
		out.Names = append(out.Names, n.name)
		world = append(world, world[p].Mul4(bind.Matrix()))
		out.Joints = append(out.Joints, anim.Joint{Parent: p, Bind: bind, InverseBind: world[len(world)-1].Inv()})
	}
	out.Joints[0].InverseBind = world[0].Inv()
	if err := out.Validate(); err != nil {
		tb.Fatal(err)
	}
	return out
}

func find(tb testing.TB, s retarget.Skeleton, name string) int {
	tb.Helper()
	i, err := s.Find(name)
	if err != nil {
		tb.Fatal(err)
	}
	return i
}

func bindPose(s retarget.Skeleton) []mgl32.Mat4 {
	rig := anim.Rig{Joints: s.Joints}
	out := make([]mgl32.Mat4, len(s.Joints))
	rig.Pose(anim.Clock{}, out, nil)
	return out
}

func rot(m mgl32.Mat4) mgl32.Quat {
	x, y := m.Col(0).Vec3().Normalize(), m.Col(1).Vec3().Normalize()
	z := x.Cross(y)
	return mgl32.Mat4ToQuat(mgl32.Mat4{x[0], x[1], x[2], 0, y[0], y[1], y[2], 0, z[0], z[1], z[2], 0, 0, 0, 0, 1}).Normalize()
}

func apart(a, b mgl32.Quat) float64 {
	d := a.Conjugate().Mul(b)
	return 2 * math.Atan2(float64(d.V.Len()), math.Abs(float64(d.W)))
}

// near compares every element. mathgl's own comparison is relative, which is
// useless around zero.
func near(a, b mgl32.Mat4, tol float32) bool {
	for i := range a {
		if !(a[i]-b[i] <= tol && b[i]-a[i] <= tol) {
			return false
		}
	}
	return true
}

func at(m mgl32.Mat4) mgl32.Vec3 { return m.Col(3).Vec3() }

// animate builds a one-clip rig from model-space turns away from the bind pose,
// so that one motion can be written once for any skeleton. Joints not turned
// follow their parent. shift moves the hips.
func animate(tb testing.TB, s retarget.Skeleton, name string, ticks int, loop bool, motion func(tick float32) (turn map[string]mgl32.Quat, shift mgl32.Vec3)) *anim.Rig {
	tb.Helper()
	r := &anim.Rig{Joints: s.Joints, Clips: []anim.Clip{{Name: name, Duration: uint16(ticks), Loop: loop}}, Tracks: [][]anim.Track{make([]anim.Track, len(s.Joints))}}
	bind := bindPose(s)
	hips := find(tb, s, "Hips")
	model := make([]mgl32.Mat4, len(bind))
	for t := range ticks + 1 {
		turn, shift := motion(float32(t))
		total := make([]mgl32.Quat, len(bind))
		for i, j := range s.Joints {
			total[i] = mgl32.QuatIdent()
			parent := mgl32.Ident4()
			if j.Parent >= 0 {
				total[i], parent = total[j.Parent], model[j.Parent]
			}
			if q, ok := turn[s.Names[i]]; ok {
				total[i] = q
			}
			l := j.Bind
			if j.Parent >= 0 {
				l.Rotation = rot(parent).Conjugate().Mul(total[i]).Mul(rot(bind[i])).Normalize()
			}
			if i == hips {
				l.Position = parent.Inv().Mul4x1(at(bind[i]).Add(shift).Vec4(1)).Vec3()
				r.Tracks[0][i].Position = append(r.Tracks[0][i].Position, anim.Key[mgl32.Vec3]{Tick: float32(t), Value: l.Position})
			}
			r.Tracks[0][i].Rotation = append(r.Tracks[0][i].Rotation, anim.Key[mgl32.Quat]{Tick: float32(t), Value: l.Rotation})
			model[i] = parent.Mul4(l.Matrix())
		}
	}
	if err := r.Validate(); err != nil {
		tb.Fatal(err)
	}
	return r
}

// dance turns everything at once, with no regard for the ground.
func dance(t float32) (map[string]mgl32.Quat, mgl32.Vec3) {
	s := func(k, phase float32) float32 { return float32(math.Sin(float64(t/60*2*math.Pi*k + phase))) }
	q := func(a float32, x, y, z float32) mgl32.Quat {
		return mgl32.QuatRotate(a, mgl32.Vec3{x, y, z}.Normalize())
	}
	m := map[string]mgl32.Quat{"Hips": q(.4*s(1, 0), .2, 1, .1)}
	m["Spine"] = m["Hips"].Mul(q(.2*s(1, 1), 1, 0, .3))
	chest := m["Hips"].Mul(q(.5*s(1, 1), 1, 0, .3))
	m["Chest"] = chest
	m["Neck"] = chest.Mul(q(.2*s(2, 0), 0, 1, 0))
	m["Head"] = chest.Mul(q(.5*s(2, 0), .3, 1, 0))
	for i, side := range []string{"Left", "Right"} {
		p := float32(i) * 2
		m[side+"Shoulder"] = chest.Mul(q(.1*s(1, p), 0, 0, 1))
		m[side+"Arm"] = chest.Mul(q(1.1*s(1, p), 0, 1, 1))
		m[side+"ForeArm"] = m[side+"Arm"].Mul(q(.9+.8*s(2, p), 0, 1, .2))
		m[side+"Hand"] = m[side+"ForeArm"].Mul(q(.6*s(1, p), 1, 0, 0))
		m[side+"UpLeg"] = m["Hips"].Mul(q(.9*s(1, p), 1, 0, .2))
		m[side+"Leg"] = m[side+"UpLeg"].Mul(q(.8+.7*s(1, p), 1, 0, 0))
		m[side+"Foot"] = m[side+"Leg"].Mul(q(.3*s(1, p), 1, 0, 0))
	}
	return m, mgl32.Vec3{.1 * s(1, 0), .05 * s(2, 0), .3 * s(1, 1)}
}

// chestOf renames the top spine's turn for a skeleton with n spine joints.
func chestOf(n int, f func(float32) (map[string]mgl32.Quat, mgl32.Vec3)) func(float32) (map[string]mgl32.Quat, mgl32.Vec3) {
	return func(t float32) (map[string]mgl32.Quat, mgl32.Vec3) {
		m, d := f(t)
		if n > 1 {
			m["Spine"+string(rune('0'+n-1))] = m["Chest"]
		}
		return m, d
	}
}

const (
	cycle  = 64           // ticks
	stride = float32(1.1) // metres per cycle
)

// walk keeps each foot still on the ground for 60% of the cycle. It solves the
// legs of a source with human proportions in the sagittal plane.
func walk(travel bool) func(float32) (map[string]mgl32.Quat, mgl32.Vec3) {
	const thigh, shin = .9 * .52, .9 * .48
	return func(t float32) (map[string]mgl32.Quat, mgl32.Vec3) {
		phase := t / cycle
		forward := stride * phase
		drop := float32(-.1 + .015*math.Cos(4*math.Pi*float64(phase)))
		m := map[string]mgl32.Quat{"Hips": mgl32.QuatIdent(), "Chest": mgl32.QuatRotate(.1*float32(math.Sin(2*math.Pi*float64(phase))), mgl32.Vec3{0, 1, 0})}
		for i, side := range []string{"Left", "Right"} {
			p := phase + .5*float32(i)
			step := float32(math.Floor(float64(p)))
			u := p - step
			// Where the foot is, relative to the hips, along the walk.
			var z, y float32
			const stance = .6
			if u < stance {
				z = stride * (stance/2 - u)
			} else {
				v := (u - stance) / (1 - stance)
				ease := v * v * (3 - 2*v)
				z = stride * (-stance/2 + stance*ease)
				y = .1 * float32(math.Sin(math.Pi*float64(v)))
			}
			dy := -.9 - drop + y // hip to ankle
			d := math.Hypot(float64(z), float64(dy))
			lean := math.Atan2(float64(z), float64(-dy))
			a := math.Acos((thigh*thigh + d*d - shin*shin) / (2 * thigh * d))
			b := math.Acos((shin*shin + d*d - thigh*thigh) / (2 * shin * d))
			x := mgl32.Vec3{-1, 0, 0}
			m[side+"UpLeg"] = mgl32.QuatRotate(float32(lean+a), x)
			m[side+"Leg"] = mgl32.QuatRotate(float32(lean-b), x)
			m[side+"Foot"] = mgl32.QuatIdent()
			m[side+"Arm"] = m["Chest"].Mul(mgl32.QuatRotate(.5*float32(math.Cos(2*math.Pi*float64(p))), x))
		}
		if !travel {
			forward = 0
		}
		return m, mgl32.Vec3{0, drop, forward}
	}
}

func auto(tb testing.TB, s, t retarget.Skeleton) retarget.Mapping {
	tb.Helper()
	m, report, err := retarget.Auto(s, t)
	if err == nil {
		err = report.Err()
	}
	if err != nil {
		tb.Fatal(err)
	}
	return m
}

func mustNew(tb testing.TB, s, t retarget.Skeleton, o retarget.Options) *retarget.Retargeter {
	tb.Helper()
	r, err := retarget.New(s, t, auto(tb, s, t), o)
	if err != nil {
		tb.Fatal(err)
	}
	return r
}

func play(rig *anim.Rig, clip int, tick float32) []mgl32.Mat4 {
	out := make([]mgl32.Mat4, len(rig.Joints))
	rig.Pose(anim.Clock{Current: uint16(clip), Previous: uint16(clip), Time: uint64(tick * float32(anim.One)), Blended: rig.Clips[clip].Fade, Started: true}, out, nil)
	return out
}

func wantErr(t *testing.T, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error, want %q", parts)
	}
	for _, p := range parts {
		if !strings.Contains(err.Error(), p) {
			t.Errorf("error %q does not mention %q", err, p)
		}
	}
}
