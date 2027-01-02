package physics_test

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	physicsplugin "github.com/trogonengine/trogon/simulation/physics"
	"github.com/trogonengine/trogon/simulation/physics/ragdoll"
)

// The tests of package ragdoll are here, for it may not import the physics
// plugin that it needs.

// node is a joint by where it is in the character's space.
type node struct {
	name, parent string
	at           vec3
}

// person is a skeleton of 1.75 m that faces +Z with its arms out, soles on
// the ground. Its neck, shoulders, toes and a finger have no body.
func person() []node {
	nodes := []node{
		{"root", "", vec3{}},
		{"mixamorig:Hips", "root", vec3{0, .98, 0}},
		{"mixamorig:Spine", "mixamorig:Hips", vec3{0, 1.08, -.01}},
		{"mixamorig:Spine1", "mixamorig:Spine", vec3{0, 1.2, -.01}},
		{"mixamorig:Spine2", "mixamorig:Spine1", vec3{0, 1.32, 0}},
		{"mixamorig:Neck", "mixamorig:Spine2", vec3{0, 1.47, 0}},
		{"mixamorig:Head", "mixamorig:Neck", vec3{0, 1.56, .01}},
	}
	for _, side := range []struct {
		name string
		s    float32
	}{{"Left", 1}, {"Right", -1}} {
		n := func(name, parent string, x, y, z float32) {
			nodes = append(nodes, node{"mixamorig:" + side.name + name, "mixamorig:" + parent, vec3{x * side.s, y, z}})
		}
		n("Shoulder", "Spine2", .05, 1.42, 0)
		n("Arm", side.name+"Shoulder", .18, 1.42, 0)
		n("ForeArm", side.name+"Arm", .46, 1.42, -.01)
		n("Hand", side.name+"ForeArm", .71, 1.42, 0)
		n("HandIndex1", side.name+"Hand", .8, 1.42, .02)
		n("UpLeg", "Hips", .1, .93, 0)
		n("Leg", side.name+"UpLeg", .1, .5, .01)
		n("Foot", side.name+"Leg", .1, .09, -.01)
		n("ToeBase", side.name+"Foot", .1, .02, .13)
	}
	return nodes
}

// skeleton turns nodes into joints whose frames point anywhere.
func skeleton(nodes []node) []ragdoll.Joint {
	out := make([]ragdoll.Joint, len(nodes))
	at := map[string]int{"": -1}
	places := make([]world.GlobalTransform, len(nodes))
	for i, n := range nodes {
		places[i] = world.GlobalTransform{Position: n.at, Rotation: mgl32.QuatRotate(float32(i), vec3{1, float32(i % 3), .5}.Normalize()), Scale: vec3{1, 1, 1}}
		parent := world.IdentityGlobal()
		if k := at[n.parent]; k >= 0 {
			parent = places[k]
		} else {
			places[i].Rotation = ident()
		}
		local, _, err := world.KeepWorld(parent, places[i])
		if err != nil {
			panic(err)
		}
		out[i] = ragdoll.Joint{Name: n.name, Parent: at[n.parent], Rest: local}
		at[n.name] = i
	}
	return out
}

// puppets are characters that can fall, in a scene of their own.
type puppets struct {
	*scene
	doll  ragdoll.Doll
	dolls *ragdoll.Dolls
	count int
	// animate writes the pose of a character before world.propagate, when set.
	animate func(root world.Entity, joints []world.Entity)
}

func rootID(n int) uuid.UUID     { return id(10000 + 100*n) }
func jointID(n, i int) uuid.UUID { return id(10000 + 100*n + 1 + i) }

// animator is the plugin that moves the joints.
type animator struct {
	core.BasePlugin
	run func()
}

func (*animator) ID() string                  { return "test.animator" }
func (*animator) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (a *animator) Build(app *core.App) error {
	systems, _ := app.Resource[world.Systems]()
	return systems.AddSystem(core.FixedUpdate, world.System{
		Decl: core.System{Name: "test.animate", Before: []string{"world.propagate"}, Writes: core.Types(core.T[world.Transform]())},
		Run:  func(*core.SystemCtx, *core.World, world.Store) { a.run() },
	})
}

// newPuppets takes the Joints and the Log of a Config, if there is one.
func newPuppets(t testing.TB, doll ragdoll.Doll, with ...ragdoll.Config) *puppets {
	t.Helper()
	p := &puppets{doll: doll}
	cfg := ragdoll.Config{
		Joints: func(_ *core.World, root uuid.UUID, dst []world.Entity) []world.Entity {
			return p.joints(p.number(root), dst)
		},
	}
	if len(with) > 0 {
		cfg = with[0]
	}
	cfg.Dolls, cfg.After = map[string]ragdoll.Doll{"person": doll}, []string{"test.animate"}
	p.scene = newScene(t, ragdoll.NewPlugin(cfg), &animator{run: func() {
		for n := range p.count {
			if e, ok := p.s.Lookup(rootID(n)); ok && p.animate != nil {
				p.animate(e, p.joints(n, nil))
			}
		}
	}})
	var ok bool
	if p.dolls, ok = ragdoll.Of(p.w); !ok {
		t.Fatal("no Dolls on the world")
	}
	return p
}

func (p *puppets) number(root uuid.UUID) int {
	for n := range p.count {
		if rootID(n) == root {
			return n
		}
	}
	return -1
}

func (p *puppets) joints(n int, dst []world.Entity) []world.Entity {
	for i := range p.doll.Joints {
		e, _ := p.s.Lookup(jointID(n, i))
		dst = append(dst, e)
	}
	return dst
}

// stand adds a character at rest.
func (p *puppets) stand(at vec3, turn quat) int {
	p.t.Helper()
	n := p.count
	p.count++
	root := p.entity(10000+100*n, at, turn)
	*add[physics.CharacterBody](p.scene, root, physics.CharacterBodyComponentID) = physics.DefaultCharacterBody()
	add[ragdoll.Ragdoll](p.scene, root, ragdoll.RagdollComponentID).Doll = core.MustText("person")
	for i := range p.doll.Joints {
		j := &p.doll.Joints[i]
		e := p.entity(10000+100*n+1+i, j.Rest.Position, j.Rest.Rotation)
		p.xf(e).Scale = j.Rest.Scale
		up := rootID(n)
		if j.Parent >= 0 {
			up = jointID(n, j.Parent)
		}
		add[world.Parent](p.scene, e, world.ParentComponentID).Entity = up
	}
	return n
}

func (p *puppets) at(u uuid.UUID) world.Entity {
	p.t.Helper()
	e, ok := p.s.Lookup(u)
	if !ok {
		p.t.Fatalf("no entity %s", u)
	}
	return e
}

func (p *puppets) state(n int) *ragdoll.Ragdoll {
	return p.s.Get(p.at(rootID(n)), ragdoll.RagdollComponentID).(*ragdoll.Ragdoll)
}

func (p *puppets) fall(n int, b ragdoll.Blow) {
	p.t.Helper()
	if err := p.dolls.Fall(rootID(n), b); err != nil {
		p.t.Fatal(err)
	}
}

// bodies are the entities of the bones that have one, by the joint's index.
func (p *puppets) bodies(n int) map[int]world.Entity {
	out := map[int]world.Entity{}
	for i, j := range p.doll.Joints {
		if j.Bone != nil {
			out[i] = p.at(ragdoll.BodyID(rootID(n), j.Name))
		}
	}
	return out
}

// excess is how far the joint of a body is beyond its limits, in radians.
func (p *puppets) excess(e world.Entity) float32 {
	j, _ := p.s.Get(e, physics.JointComponentID).(*physics.Joint)
	if j == nil {
		return 0
	}
	a, b := p.xf(e).Rotation, p.xf(p.at(j.Other)).Rotation
	rel := b.Mul(j.Rest).Conjugate().Mul(a)
	if rel.W < 0 {
		rel = rel.Scale(-1)
	}
	axis := j.Axis.Normalize()
	twist := 2 * float32(math.Atan2(float64(rel.V.Dot(axis)), float64(rel.W)))
	worst := max(j.Min-twist, twist-j.Max, 0)
	if j.Kind == physics.JointBall {
		lean := float32(math.Acos(float64(mgl32.Clamp(rel.Rotate(axis).Dot(axis), -1, 1))))
		worst = max(worst, lean-j.Swing)
	}
	return worst
}

// low is the lowest point of a body above a height.
func (p *puppets) low(e world.Entity) float32 {
	c, x := p.s.Get(e, physics.ColliderComponentID).(*physics.Collider), p.xf(e)
	if c.Shape == physics.ShapeCapsule {
		return x.Position[1] - float32(math.Abs(float64(x.Rotation.Rotate(vec3{0, c.Height / 2, 0})[1]))) - c.Radius
	}
	y := x.Rotation.Conjugate().Rotate(vec3{0, 1, 0})
	low := x.Position[1]
	for i := range 3 {
		low -= float32(math.Abs(float64(y[i]))) * c.HalfExtents[i]
	}
	return low
}

func humanoid(t testing.TB) ragdoll.Doll {
	t.Helper()
	d, err := ragdoll.Humanoid(skeleton(person()))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// What the falls of the tests keep to. Blows move a joint further for a tick
// or two; at rest it is within leanTol.
const (
	leanTol  = 0.07 // rad beyond a limit, at rest
	leanMost = 0.6  // and in the worst moment of a fall
	gapTol   = 0.01 // m between the ends of a joint, at rest
	gapMost  = 0.08
	deepMost = 0.04 // m into the ground
	stirred  = 100  // J that closing joints may give back of the 700 that a person falls with
)

// grounds build what people fall on, on layer 2, and say where to stand.
var grounds = map[string]func(*puppets) vec3{
	"flat": func(p *puppets) vec3 {
		p.ground(1, vec3{0, -.5, 0}, ident(), vec3{50, .5, 50})
		return vec3{}
	},
	"slope": func(p *puppets) vec3 {
		p.ground(1, vec3{}, mgl32.QuatRotate(math.Pi/6, vec3{1, 0, 0}), vec3{50, 1, 50})
		return vec3{0, 1 / float32(math.Cos(math.Pi/6)), 0}
	},
	"stairs": func(p *puppets) vec3 {
		p.ground(1, vec3{0, -.5, 0}, ident(), vec3{50, .5, 50})
		for i := range 12 {
			h := float32(i+1) * .09
			p.ground(2+i, vec3{0, h, -float32(i) * .3}, ident(), vec3{3, h, .15})
		}
		p.ground(20, vec3{0, 1.08, -6.45}, ident(), vec3{3, 1.08, 3})
		return vec3{0, 2.16, -3.5}
	},
}

func (p *puppets) ground(n int, at vec3, turn quat, half vec3) {
	c := box(half)
	c.Layer = 2
	p.solid(n, at, turn, c)
}

// sunk reports whether a body is further in the ground than by some depth.
func (p *puppets) sunk(e world.Entity, by float32) bool {
	c, x := p.s.Get(e, physics.ColliderComponentID).(*physics.Collider), p.xf(e)
	f := physics.Filter{Mask: 2}
	if c.Shape == physics.ShapeCapsule {
		up := x.Rotation.Rotate(vec3{0, c.Height / 2, 0})
		return len(p.sp.OverlapCapsule(x.Position.Sub(up), x.Position.Add(up), c.Radius-by, f, nil)) > 0
	}
	for k := range 8 { // its corners
		at := c.HalfExtents
		for i := range 3 {
			if at[i] -= by; k>>i&1 == 1 {
				at[i] = -at[i]
			}
		}
		if len(p.sp.OverlapSphere(x.Position.Add(x.Rotation.Rotate(at)), 1e-3, f, nil)) > 0 {
			return true
		}
	}
	return false
}

// energy is that of moving, turning and of height. It takes a capsule for a
// cylinder.
func (p *puppets) energy(bodies map[int]world.Entity) float32 {
	sum := float32(0)
	for _, e := range bodies {
		b, c := p.rigid(e), p.s.Get(e, physics.ColliderComponentID).(*physics.Collider)
		w := p.xf(e).Rotation.Conjugate().Rotate(b.AngularVelocity)
		h := c.HalfExtents
		turn := vec3{h[1]*h[1] + h[2]*h[2], h[0]*h[0] + h[2]*h[2], h[0]*h[0] + h[1]*h[1]}.Mul(1. / 3)
		if c.Shape == physics.ShapeCapsule {
			r, l := c.Radius*c.Radius, c.Height+1.5*c.Radius
			turn = vec3{r/4 + l*l/12, r / 2, r/4 + l*l/12}
		}
		sum += b.Mass * (b.LinearVelocity.LenSqr()/2 + 9.81*p.pos(e)[1])
		for i := range 3 {
			sum += b.Mass * turn[i] * w[i] * w[i] / 2
		}
	}
	return sum
}

func TestFallComesToRest(t *testing.T) {
	doll := humanoid(t)
	for _, c := range []struct {
		ground string
		within int // ticks
	}{{"flat", 300}, {"stairs", 480}, {"slope", 720}} {
		t.Run(c.ground, func(t *testing.T) {
			for k, push := range []float32{0, 0, 0, 40, 40, 80, 80} {
				p := newPuppets(t, doll)
				at := grounds[c.ground](p)
				turn := float32(k) * 2.4
				p.stand(at, mgl32.QuatRotate(turn, vec3{0, 1, 0}))
				p.tick(3)
				sin, cos := math.Sincos(float64(turn * 1.7))
				p.fall(0, ragdoll.Blow{Impulse: vec3{push * float32(sin), 0, push * float32(cos)}, Point: at.Add(vec3{0, 1.3, 0})})
				p.tick(1)
				bodies := p.bodies(0)
				most := p.energy(bodies) + push*push/(2*doll.Mass)*8 + stirred // what a blow to one bone gives at most
				ticks, lean, gap := 0, float32(0), float32(0)
				for ; !p.dolls.Asleep(rootID(0)); ticks++ {
					if ticks == c.within {
						t.Fatalf("fall %d: still awake after %d ticks", k, ticks)
					}
					p.tick(1)
					if e := p.energy(bodies); ticks > 0 && e > most {
						t.Fatalf("fall %d, tick %d: %v J, up from %v", k, ticks, e, most)
					} else if ticks > 0 {
						most = min(most, e+stirred)
					}
					for i, e := range bodies {
						if p.sunk(e, deepMost) {
							t.Fatalf("fall %d, tick %d: %s is more than %v m in the ground", k, ticks, doll.Joints[i].Name, deepMost)
						}
						lean, gap = max(lean, p.excess(e)), max(gap, p.apart([]world.Entity{e}))
					}
				}
				if lean > leanMost || gap > gapMost {
					t.Errorf("fall %d: a joint was %v rad beyond its limit or %v m apart", k, lean, gap)
				}
				for i, e := range bodies {
					if x, g := p.excess(e), p.apart([]world.Entity{e}); x > leanTol || g > gapTol {
						t.Errorf("fall %d: %s lies %v rad beyond its limit, %v m apart", k, doll.Joints[i].Name, x, g)
					}
				}
				t.Logf("fall %d: %d ticks, at most %.2f rad, %.3f m", k, ticks, lean, gap)
				// At rest for good, and nobody writes.
				at0 := map[int]world.Transform{}
				for i, e := range bodies {
					at0[i] = *p.xf(e)
				}
				for tick := range 60 {
					p.tick(1)
					for i, e := range bodies {
						if *p.xf(e) != at0[i] {
							t.Fatalf("fall %d: %s moves in its sleep, after %d ticks", k, doll.Joints[i].Name, tick)
						}
					}
				}
				p.noneRefused()
			}
		})
	}
}

// wave moves the arms and the trunk, as an animation would.
func (p *puppets) wave(n int) func(world.Entity, []world.Entity) {
	tick := 0
	return func(root world.Entity, joints []world.Entity) {
		if p.s.ID(root) != rootID(n) {
			return
		}
		tick++
		a := float32(math.Sin(float64(tick) * .15))
		for i, j := range p.doll.Joints {
			x := p.xf(joints[i])
			x.Position, x.Rotation = j.Rest.Position, j.Rest.Rotation
			switch i % 5 {
			case 2:
				x.Rotation = x.Rotation.Mul(mgl32.QuatRotate(a*.4, vec3{1, 0, 0}))
			case 3:
				x.Rotation = x.Rotation.Mul(mgl32.QuatRotate(a*.5, vec3{0, .6, .8}))
			}
		}
	}
}

// The bodies start with the speeds of the bones, and a blow adds what it is.
func TestFallKeepsTheSpeed(t *testing.T) {
	doll := humanoid(t)
	for _, blow := range []vec3{{}, {30, 10, -50}} {
		p := newPuppets(t, doll)
		p.animate = p.wave(0)
		n := p.stand(vec3{0, 5, 0}, mgl32.QuatRotate(1, vec3{0, 1, 0}))
		char := p.char(p.at(rootID(n)))
		char.Velocity = vec3{2, 1, -3}
		p.tick(10)
		// Where the joints are drawn.
		body := func(i int) world.GlobalTransform {
			return *p.s.Get(p.at(jointID(n, i)), world.GlobalTransformComponentID).(*world.GlobalTransform)
		}
		was := map[int]world.GlobalTransform{}
		for i := range doll.Joints {
			was[i] = body(i)
		}
		p.fall(n, ragdoll.Blow{Impulse: blow, Point: p.pos(p.at(rootID(n))).Add(vec3{0, 1.2, 0})})
		p.tick(1)
		var momentum, want vec3
		for i, e := range p.bodies(n) {
			now, r := body(i), p.rigid(e)
			// The body is fixed to the joint: off is the same before and now.
			off := now.Rotation.Conjugate().Rotate(p.pos(e).Sub(now.Position))
			v := now.Position.Add(now.Rotation.Rotate(off)).Sub(was[i].Position.Add(was[i].Rotation.Rotate(off))).Mul(1 / dt)
			if d := r.LinearVelocity.Sub(v).Len(); d > .01 {
				t.Errorf("%s moves at %v, its bone at %v", doll.Joints[i].Name, r.LinearVelocity, v)
			}
			turn := now.Rotation.Mul(was[i].Rotation.Conjugate()).Normalize()
			if turn.W < 0 {
				turn = turn.Scale(-1)
			}
			if d := r.AngularVelocity.Sub(turn.V.Mul(2 / dt)).Len(); d > .02 {
				t.Errorf("%s turns at %v, its bone at %v", doll.Joints[i].Name, r.AngularVelocity, turn.V.Mul(2/dt))
			}
			want = want.Add(v.Mul(r.Mass))
		}
		p.tick(1) // the blow, and a tick of gravity
		for _, e := range p.bodies(n) {
			momentum = momentum.Add(p.rigid(e).LinearVelocity.Mul(p.rigid(e).Mass))
		}
		want = want.Add(blow).Add(vec3{0, -9.81 * dt * doll.Mass, 0})
		if d := momentum.Sub(want).Len(); d > .02*want.Len() {
			t.Errorf("blow %v: momentum %v, want %v", blow, momentum, want)
		}
	}
}

// places are those of all joints in the world.
func (p *puppets) places(n int) []world.GlobalTransform {
	var out []world.GlobalTransform
	for i := range p.doll.Joints {
		g, _ := world.WorldTransform(p.s, p.at(jointID(n, i)))
		out = append(out, g)
	}
	return out
}

// speed is that of the fastest body that is left.
func (p *puppets) speed(bodies map[int]world.Entity) float32 {
	most := float32(0)
	for _, e := range bodies {
		if b, _ := p.s.Get(e, physics.RigidBodyComponentID).(*physics.RigidBody); b != nil {
			most = max(most, b.LinearVelocity.Len())
		}
	}
	return most
}

func (p *puppets) parts() int {
	n := 0
	p.s.Each([]core.ComponentID{ragdoll.PartComponentID}, func(world.Entity) bool { n++; return true })
	return n
}

// sleep waits until a character is at rest.
func (p *puppets) sleep(n int) {
	p.t.Helper()
	for range 1200 {
		if p.tick(1); p.dolls.Asleep(rootID(n)) {
			return
		}
	}
	p.t.Fatalf("character %d is still awake", n)
}

func TestGetUp(t *testing.T) {
	doll := humanoid(t)
	for k, c := range []struct {
		push vec3
		lie  ragdoll.Lie
	}{{vec3{0, 0, -60}, ragdoll.OnBack}, {vec3{0, 0, 120}, ragdoll.OnFace}} {
		p := newPuppets(t, doll)
		p.floor()
		p.animate = p.wave(0)
		n := p.stand(vec3{}, ident())
		root := p.at(rootID(n))
		layer, mask := p.char(root).Layer, p.char(root).Mask
		p.tick(5)
		p.fall(n, ragdoll.Blow{Impulse: c.push, Point: vec3{0, 1.35, 0}})
		p.tick(1)
		if ch := p.char(root); ch.Layer != 0 || ch.Mask != 0 || p.state(n).State != ragdoll.Down {
			t.Fatalf("down, the capsule is on layer %d with mask %d, state %d", ch.Layer, ch.Mask, p.state(n).State)
		}
		p.sleep(n)
		bodies := p.bodies(n)
		front := p.places(n)[1].Rotation.Mul(doll.Joints[1].Rest.Rotation.Conjugate()).Rotate(vec3{0, 0, 1})
		lie, err := p.dolls.Rise(rootID(n), time.Second)
		if err != nil || lie != c.lie || (front[1] > 0) != (lie == ragdoll.OnBack) {
			t.Fatalf("fall %d: lies on its %v with its front to %v, %v", k, lie, front, err)
		}
		was := p.places(n)
		step := func() float32 {
			p.tick(1)
			now, most := p.places(n), float32(0)
			for i := 1; i < len(now); i++ { // joint 0 is the root's own
				most = max(most, now[i].Position.Sub(was[i].Position).Len())
			}
			was = now
			return most
		}
		for tick := range 3 {
			if d := step(); d > .01 {
				t.Errorf("fall %d: a joint jumps by %v m in tick %d of getting up", k, d, tick)
			}
		}
		for _, e := range bodies {
			if p.s.Alive(e) {
				t.Fatal("bodies stay")
			}
		}
		if ch := p.char(root); ch.Layer != layer || ch.Mask != mask {
			t.Errorf("up, the capsule is on layer %d with mask %d", ch.Layer, ch.Mask)
		}
		if y := p.pos(root)[1]; y < 0 || y > .02 {
			t.Errorf("it stands at a height of %v", y)
		}
		ticks := 3
		for ; p.state(n).State == ragdoll.Rising; ticks++ {
			if d := step(); d > .12 {
				t.Errorf("fall %d: a joint moves %v m in a tick of getting up", k, d)
			}
		}
		if ticks < 60 || ticks > 62 {
			t.Errorf("up after %d ticks", ticks)
		}
		p.animate(root, p.joints(n, nil)) // what it writes next
		want := make([]world.Transform, len(doll.Joints))
		for i := range want {
			want[i] = *p.xf(p.at(jointID(n, i)))
		}
		old := p.animate
		p.animate = nil
		p.tick(1)
		p.animate = old
		for i := range want {
			if got := *p.xf(p.at(jointID(n, i))); got != want[i] {
				t.Errorf("%s is not the animation's", doll.Joints[i].Name)
			}
		}
		if n := p.parts(); n != 0 {
			t.Errorf("%d parts are left", n)
		}
	}
}

// Rise in no time hands the pose over: for one tick the links say how it lay,
// and then the joints are what the animation writes, also where that is just
// how it lay, or how it lay where nothing writes.
func TestGetUpHandsOver(t *testing.T) {
	doll := humanoid(t)
	for _, writes := range []bool{true, false} {
		p := newPuppets(t, doll)
		p.floor()
		n := p.stand(vec3{}, ident())
		p.animate = p.wave(n)
		p.tick(5)
		p.fall(n, ragdoll.Blow{Impulse: vec3{0, 0, -60}, Point: vec3{0, 1.35, 0}})
		p.sleep(n)
		if _, err := p.dolls.Rise(rootID(n), 0); err != nil {
			t.Fatal(err)
		}
		p.tick(1)
		if rd := p.state(n); rd.State != ragdoll.Rising || rd.Ticks != 0 || rd.Length != 1 {
			t.Fatalf("handed over, state %d after %d of %d ticks", rd.State, rd.Ticks, rd.Length)
		}
		lay := make([]world.Transform, len(doll.Joints))
		for i := range lay {
			e := p.at(jointID(n, i))
			lay[i] = *p.xf(e)
			link := p.s.Get(e, ragdoll.LinkComponentID).(*ragdoll.Link)
			if link.FromAt != lay[i].Position || link.FromTurn != lay[i].Rotation {
				t.Fatalf("%s lies at %v, its link says %v", doll.Joints[i].Name, lay[i], link)
			}
		}
		// The animation starts where it lay: what it writes is the pose in
		// the links for some joints, and another for the rest.
		p.animate = nil
		if writes {
			p.animate = func(_ world.Entity, joints []world.Entity) {
				for i, e := range joints {
					if i%2 == 1 {
						p.xf(e).Position = lay[i].Position.Add(vec3{0, .01, 0})
					}
				}
			}
		}
		p.tick(1)
		if rd := p.state(n); rd.State != ragdoll.Up || rd.Length != 0 {
			t.Fatalf("after the hand-over, state %d of %d ticks", rd.State, rd.Length)
		}
		for i := range lay {
			e := p.at(jointID(n, i))
			want := lay[i]
			if writes && i%2 == 1 {
				want.Position = want.Position.Add(vec3{0, .01, 0})
			}
			if got := *p.xf(e); got != want {
				t.Errorf("%s is at %v, want %v", doll.Joints[i].Name, got, want)
			}
			if link := p.s.Get(e, ragdoll.LinkComponentID).(*ragdoll.Link); link.FromTurn != (quat{}) || link.ToTurn != (quat{}) {
				t.Errorf("%s still remembers %v", doll.Joints[i].Name, link)
			}
		}
	}
}

// A blow in the tick of the hand-over lets it fall again from where it lay,
// whatever the animation writes in that tick, and at rest.
func TestFallWhileHandedOver(t *testing.T) {
	doll := humanoid(t)
	for _, writes := range []bool{false, true} {
		p := newPuppets(t, doll)
		p.floor()
		n := p.stand(vec3{}, ident())
		if writes {
			p.animate = p.wave(n)
		}
		p.tick(2)
		p.fall(n, ragdoll.Blow{Impulse: vec3{0, 0, -60}, Point: vec3{0, 1.35, 0}})
		p.sleep(n)
		if _, err := p.dolls.Rise(rootID(n), 0); err != nil {
			t.Fatal(err)
		}
		p.tick(1)
		was := p.places(n)
		p.fall(n, ragdoll.Blow{})
		p.tick(1)
		if rd := p.state(n); rd.State != ragdoll.Down {
			t.Fatalf("animated %v: state %d", writes, rd.State)
		}
		p.keeps(n, was)
	}
}

// keeps checks that no joint left its place and that no body has a speed.
func (p *puppets) keeps(n int, was []world.GlobalTransform) {
	p.t.Helper()
	for i, g := range p.places(n)[1:] { // joint 0 is the root's own
		if d := g.Position.Sub(was[i+1].Position).Len(); d > .01 {
			p.t.Errorf("%s jumps %v m as it falls", p.doll.Joints[i+1].Name, d)
		}
	}
	if v := p.speed(p.bodies(n)); v > 1 {
		p.t.Errorf("a body leaves at %v m/s", v)
	}
}

// A joint that is lost ends the fall. Once it is there again, the next fall
// starts from where the character stands by then.
func TestFallAfterALostJoint(t *testing.T) {
	doll := humanoid(t)
	p := newPuppets(t, doll)
	p.floor()
	n := p.stand(vec3{}, ident())
	p.animate = func(_ world.Entity, joints []world.Entity) {
		for i, e := range joints {
			if x, _ := p.s.Get(e, world.TransformComponentID).(*world.Transform); x != nil {
				*x = doll.Joints[i].Rest
			}
		}
	}
	p.tick(5)
	p.fall(n, ragdoll.Blow{Impulse: vec3{0, 0, -60}, Point: vec3{0, 1.35, 0}})
	p.sleep(n)
	last := len(doll.Joints) - 1 // a toe
	if err := p.s.Destroy(p.at(jointID(n, last))); err != nil {
		t.Fatal(err)
	}
	p.tick(1)
	if s := p.state(n).State; s != ragdoll.Up {
		t.Fatalf("state %d without a joint", s)
	}
	j := doll.Joints[last]
	add[world.Parent](p.scene, p.entity(10000+100*n+1+last, j.Rest.Position, j.Rest.Rotation), world.ParentComponentID).Entity = jointID(n, j.Parent)
	p.tick(30)
	was := p.places(n)
	p.fall(n, ragdoll.Blow{})
	p.tick(1)
	p.keeps(n, was)
}

// Bodies that wait for a mesh are not at rest: the fall goes on once it is
// there.
func TestFallWaitsForAMesh(t *testing.T) {
	g := uuid.UUID{8}
	m := meshes(g, quad(5))
	m.Hold(true)
	doll := humanoid(t)
	p := &puppets{doll: doll}
	p.scene = newScene(t, m, ragdoll.NewPlugin(ragdoll.Config{
		Dolls: map[string]ragdoll.Doll{"person": doll},
		Joints: func(_ *core.World, root uuid.UUID, dst []world.Entity) []world.Entity {
			return p.joints(p.number(root), dst)
		},
	}))
	p.dolls, _ = ragdoll.Of(p.w)
	p.floor()
	n := p.stand(vec3{}, ident())
	p.tick(2)
	p.fall(n, ragdoll.Blow{})
	p.tick(3)
	speed := p.speed(p.bodies(n))
	c := physics.DefaultCollider()
	c.Shape, c.Mesh = physics.ShapeMesh, g
	p.solid(7, vec3{500, 0, 0}, ident(), c)
	p.tick(90)
	if p.sp.Loading() == 0 {
		t.Fatal("the mesh is there")
	}
	if p.dolls.Asleep(rootID(n)) {
		t.Error("asleep in the air")
	}
	if v := p.speed(p.bodies(n)); v != speed || v == 0 {
		t.Errorf("a body has %v m/s after the wait, and had %v", v, speed)
	}
	m.Hold(false)
	p.sleep(n)
	if y := p.pos(p.bodies(n)[1])[1]; y > .3 {
		t.Errorf("the hips rest at %v m", y)
	}
}

func TestGetUpNeedsRoom(t *testing.T) {
	doll := humanoid(t)
	lying := func(t *testing.T) (*puppets, vec3) {
		p := newPuppets(t, doll)
		p.ground(1, vec3{0, -.5, 0}, ident(), vec3{50, .5, 50})
		p.stand(vec3{}, ident())
		p.tick(2)
		p.fall(0, ragdoll.Blow{Impulse: vec3{0, 0, -60}, Point: vec3{0, 1.3, 0}})
		p.sleep(0)
		return p, p.pos(p.bodies(0)[1])
	}
	stays := func(t *testing.T, p *puppets, want error) {
		t.Helper()
		if _, err := p.dolls.Rise(rootID(0), time.Second); !errors.Is(err, want) {
			t.Errorf("%v, want %v", err, want)
		}
		p.tick(2)
		if p.state(0).State != ragdoll.Down || p.parts() == 0 || p.char(p.at(rootID(0))).Layer != 0 {
			t.Error("it does not stay down")
		}
	}
	t.Run("low ceiling", func(t *testing.T) {
		p, at := lying(t)
		lid := p.solid(50, at.Add(vec3{0, .8, 0}), ident(), box(vec3{3, .1, 3}))
		p.tick(1)
		stays(t, p, ragdoll.ErrNoRoom)
		if err := p.s.Destroy(lid); err != nil {
			t.Fatal(err)
		}
		p.tick(1)
		if _, err := p.dolls.Rise(rootID(0), time.Second); err != nil {
			t.Error(err)
		}
	})
	t.Run("a step aside", func(t *testing.T) {
		p, at := lying(t)
		p.solid(50, at.Add(vec3{.45, .9, 0}), ident(), box(vec3{.3, .5, 3})) // a ledge over half of it
		p.tick(1)
		if _, err := p.dolls.Rise(rootID(0), 0); err != nil {
			t.Fatal(err)
		}
		p.tick(1)
		if x := p.pos(p.at(rootID(0)))[0] - at[0]; x > -.14 || x < -.6 {
			t.Errorf("it stands %v m from where it lay", x)
		}
	})
	t.Run("no ground", func(t *testing.T) {
		p, _ := lying(t)
		e := p.at(id(1))
		if err := p.s.Destroy(e); err != nil {
			t.Fatal(err)
		}
		p.tick(1)
		stays(t, p, ragdoll.ErrNoGround)
	})
	t.Run("too steep", func(t *testing.T) {
		p, _ := lying(t)
		p.char(p.at(rootID(0))).MaxSlope = 0
		p.xf(p.at(id(1))).Rotation = mgl32.QuatRotate(.1, vec3{1, 0, 0})
		p.tick(1)
		stays(t, p, ragdoll.ErrNoGround)
	})
	t.Run("on stairs and a slope", func(t *testing.T) {
		for _, ground := range []string{"stairs", "slope"} {
			p := newPuppets(t, doll)
			at := grounds[ground](p)
			p.stand(at, ident())
			p.tick(2)
			p.fall(0, ragdoll.Blow{Impulse: vec3{0, 0, 60}, Point: at.Add(vec3{0, 1.2, 0})})
			p.sleep(0)
			if _, err := p.dolls.Rise(rootID(0), 100*time.Millisecond); err != nil {
				t.Errorf("%s: %v", ground, err)
			}
			p.tick(10)
			root := p.at(rootID(0))
			c := p.char(root)
			// It stands free, and walks from there.
			from := p.pos(root)
			if low := from.Add(vec3{0, c.Radius, 0}); len(p.sp.OverlapCapsule(low, low.Add(vec3{0, c.Height, 0}), c.Radius, physics.Filter{Mask: 2}, nil)) > 0 {
				t.Errorf("%s: it stands in the ground", ground)
			}
			p.walk(root, vec3{0, 0, 1.5}, 30)
			if d := p.pos(root).Sub(from); d[2] < .4 {
				t.Errorf("%s: it walked %v", ground, d)
			}
		}
	})
}

// A tick takes what the last one left and nothing else.
func TestFallReplays(t *testing.T) {
	doll := humanoid(t)
	run := func(workers int) []uint64 {
		defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(workers))
		p := newPuppets(t, doll)
		p.animate = p.wave(0)
		p.floor()
		for i := range 5 {
			p.stand(vec3{float32(i) * .5, float32(i) * .4, 0}, mgl32.QuatRotate(float32(i), vec3{0, 1, 0}))
		}
		p.tick(4)
		var out []uint64
		for tick := range 420 {
			if n := tick / 10; tick%10 == 0 && n < 5 {
				p.fall(n, ragdoll.Blow{Impulse: vec3{20, 0, 30}, Point: vec3{0, 1, 0}})
			}
			if n := (tick - 300) / 10; tick >= 300 && tick%10 == 0 && n < 5 {
				_, _ = p.dolls.Rise(rootID(n), time.Second/2)
			}
			p.tick(1)
			out = append(out, p.w.StateHash())
		}
		return out
	}
	want := run(1)
	if got := run(8); !slices.Equal(got, want) {
		t.Error("eight processors fall another way than one")
	}
}

func TestFallCheckpoint(t *testing.T) {
	p := newPuppets(t, humanoid(t))
	p.floor()
	p.stand(vec3{0, .5, 0}, ident())
	p.stand(vec3{.4, 1, 0}, mgl32.QuatRotate(1, vec3{0, 1, 0}))
	// An animation that has no state of its own.
	p.animate = func(_ world.Entity, joints []world.Entity) {
		a := float32(p.app.Clock().Tick()%64) / 64
		p.xf(joints[4]).Rotation = mgl32.QuatRotate(a, vec3{0, 0, 1})
		p.xf(joints[9]).Rotation = mgl32.QuatRotate(a, vec3{1, 0, 0})
	}
	again := func(when string) {
		t.Helper()
		saved, err := p.w.CheckpointResources()
		if err != nil {
			t.Fatal(when, err)
		}
		tick := p.app.Clock().Tick()
		run := func() (out []uint64) {
			for k := range 120 {
				if k == 60 {
					_, _ = p.dolls.Rise(rootID(0), time.Second/4)
				}
				p.tick(1)
				out = append(out, p.w.StateHash())
			}
			return out
		}
		want := run()
		for range 2 {
			if err := p.w.RestoreResources(saved); err != nil {
				t.Fatal(when, err)
			}
			p.app.Clock().Restore(tick)
			if got := run(); !slices.Equal(got, want) {
				t.Fatalf("%s: the restored branch went another way", when)
			}
		}
		if err := p.w.RestoreResources(saved); err != nil {
			t.Fatal(when, err)
		}
		p.app.Clock().Restore(tick)
	}
	p.tick(3)
	p.fall(0, ragdoll.Blow{Impulse: vec3{0, 0, 40}, Point: vec3{0, 1.5, 0}})
	again("about to fall")
	p.tick(1)
	again("with new bodies")
	p.fall(1, ragdoll.Blow{})
	p.tick(25)
	again("in the middle of a fall")
	p.sleep(0)
	p.sleep(1)
	again("asleep")
	if _, err := p.dolls.Rise(rootID(0), time.Second); err != nil {
		t.Fatal(err)
	}
	again("about to get up")
	p.tick(20)
	again("getting up")
	p.fall(0, ragdoll.Blow{})
	again("about to fall while getting up")
}

// Ten people on one heap, and it stays a heap.
func TestPeopleFallOnEachOther(t *testing.T) {
	p := newPuppets(t, humanoid(t))
	p.ground(1, vec3{0, -.5, 0}, ident(), vec3{50, .5, 50})
	for i := range 10 {
		p.stand(vec3{float32(i%3) * .3, float32(i) * .9, float32(i%2) * .3}, mgl32.QuatRotate(float32(i)*1.3, vec3{0, 1, 0}))
	}
	p.tick(2)
	for i := range 10 {
		p.fall(i, ragdoll.Blow{})
	}
	p.tick(1)
	var all []map[int]world.Entity
	for i := range 10 {
		all = append(all, p.bodies(i))
	}
	for tick := range 900 {
		p.tick(1)
		for i, bodies := range all {
			for k, e := range bodies {
				// From 10 m up nothing is faster than this.
				if v, at := p.rigid(e).LinearVelocity.Len(), p.pos(e); !(v < 25) || !(at.Len() < 20) || at[1] < -.1 {
					t.Fatalf("tick %d: %s of person %d at %v, at %v m/s", tick, p.doll.Joints[k].Name, i, at, v)
				}
			}
		}
	}
	for i, bodies := range all {
		for k, e := range bodies {
			if v := p.rigid(e).LinearVelocity.Len(); v > .5 {
				t.Errorf("after 15 s the %s of person %d still moves at %v m/s", p.doll.Joints[k].Name, i, v)
			}
			if g := p.apart([]world.Entity{e}); g > .03 {
				t.Errorf("the %s of person %d is %v m from its joint", p.doll.Joints[k].Name, i, g)
			}
		}
	}
	p.noneRefused()
}

func TestFallAllocatesNothing(t *testing.T) {
	p := newPuppets(t, humanoid(t))
	p.floor()
	for i := range 4 {
		p.stand(vec3{float32(i), 1, 0}, ident())
	}
	p.tick(10)
	none := func(when string, ticks int) {
		t.Helper()
		if n := testing.AllocsPerRun(ticks, func() { p.tick(1) }); n != 0 {
			t.Errorf("a tick %s allocates %v times", when, n)
		}
	}
	none("of people who stand", 50)
	// The first fall and the first rise make room.
	for range 2 {
		for i := range 4 {
			p.fall(i, ragdoll.Blow{})
		}
		p.tick(60)
		none("of a fall", 30)
		for i := range 4 {
			p.sleep(i)
		}
		none("of people who lie", 50)
		for i := range 4 {
			if _, err := p.dolls.Rise(rootID(i), time.Second); err != nil {
				t.Fatal(err)
			}
		}
		p.tick(3)
		none("of getting up", 40)
		p.tick(30)
	}
}

func TestScaledAndParentedRoots(t *testing.T) {
	doll := humanoid(t)
	setup := func(t *testing.T, scale, under vec3) *puppets {
		p := newPuppets(t, doll)
		p.floor()
		p.stand(vec3{}, ident())
		root := p.at(rootID(0))
		p.xf(root).Scale = scale
		if under != (vec3{}) {
			up := p.entity(70, vec3{3, 0, 1}, mgl32.QuatRotate(.7, vec3{0, 1, 0}))
			p.xf(up).Scale = under
			add[world.Parent](p.scene, root, world.ParentComponentID).Entity = id(70)
		}
		p.tick(2)
		return p
	}
	for _, c := range []struct {
		name         string
		scale, under vec3
		size         float32
	}{
		{"half", vec3{.5, .5, .5}, vec3{}, .5},
		{"double", vec3{2, 2, 2}, vec3{}, 2},
		{"under a scaled parent", vec3{.6, .6, .6}, vec3{2, 2, 2}, 1.2},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := setup(t, c.scale, c.under)
			was := p.places(0)
			p.fall(0, ragdoll.Blow{Impulse: vec3{0, 0, -40 * c.size * c.size * c.size}, Point: was[4].Position})
			p.tick(1)
			stay := func(when string, most float32) {
				t.Helper()
				now := p.places(0)
				for i := 1; i < len(now); i++ {
					if d := now[i].Position.Sub(was[i].Position).Len(); d > most {
						t.Errorf("%s moves %s by %v m", when, doll.Joints[i].Name, d)
					}
				}
				was = now
			}
			stay("falling", 1e-4)
			mass := float32(0)
			for i, e := range p.bodies(0) {
				mass += p.rigid(e).Mass
				// The bone is still where the joint is.
				if d := p.pos(e).Sub(p.places(0)[i].Position).Len(); d > .4*c.size {
					t.Errorf("%s is %v m from its joint", doll.Joints[i].Name, d)
				}
			}
			if want := doll.Mass * c.size * c.size * c.size; !near(mass, want, want*1e-4) {
				t.Errorf("%v kg, want %v", mass, want)
			}
			p.sleep(0)
			// The joints are where the bodies are, through root and parent.
			for i, e := range p.bodies(0) {
				g, _ := world.WorldTransform(p.s, p.at(jointID(0, i)))
				rest, _ := ragdoll.Places(doll.Joints)
				want := p.xf(e).Rotation.Mul(doll.Joints[i].Bone.Turn.Conjugate()).Rotate(doll.Joints[i].Bone.Center.Sub(rest[i].Position).Mul(c.size))
				if d := p.pos(e).Sub(want).Sub(g.Position).Len(); d > 1e-3 {
					t.Errorf("%s is %v m from its body", doll.Joints[i].Name, d)
				}
			}
			was = p.places(0)
			if _, err := p.dolls.Rise(rootID(0), time.Second/2); err != nil {
				t.Fatal(err)
			}
			p.tick(1)
			stay("getting up", 1e-3)
			p.tick(1)
			stay("getting up", .01*c.size)
			p.tick(40)
			root := p.at(rootID(0))
			if g, _ := world.WorldTransform(p.s, root); p.xf(root).Scale != c.scale || g.Position[1] < 0 || g.Position[1] > .05 {
				t.Errorf("it stands at %v with scale %v", g.Position, p.xf(root).Scale)
			}
		})
	}
	nan := float32(math.NaN())
	for _, c := range []struct {
		scale, under vec3
		want         string
	}{
		{vec3{1, 2, 1}, vec3{}, "the same on every axis"},
		{vec3{1, 1, 1}, vec3{1, 1, 3}, "the same on every axis"},
		{vec3{-1, -1, -1}, vec3{}, "from 0.01 to 100"},
		{vec3{}, vec3{}, "from 0.01 to 100"},
		{vec3{nan, 1, 1}, vec3{}, "scale"},
	} {
		p := setup(t, c.scale, c.under)
		err := p.dolls.Fall(rootID(0), ragdoll.Blow{})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("scale %v under %v: %v, want %q", c.scale, c.under, err, c.want)
		}
		p.tick(2)
		if p.state(0).State != ragdoll.Up || p.parts() != 0 {
			t.Error("a refused fall begins")
		}
	}
}

func TestFallRefusals(t *testing.T) {
	doll := humanoid(t)
	p := newPuppets(t, doll)
	p.floor()
	p.stand(vec3{}, ident())
	root := p.at(rootID(0))
	fails := func(what, want string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", what, err, want)
		}
	}
	nan := float32(math.NaN())
	fails("before a tick", "after the next tick", p.dolls.Fall(rootID(0), ragdoll.Blow{}))
	p.tick(2)
	if err := p.dolls.Err(rootID(0)); err != nil {
		t.Error(err)
	}
	fails("nobody", "does not exist", p.dolls.Fall(id(77), ragdoll.Blow{}))
	fails("a wall", "no physics.ragdoll", p.dolls.Err(id(9000)))
	fails("a blow", "not finite", p.dolls.Fall(rootID(0), ragdoll.Blow{Impulse: vec3{nan, 0, 0}}))
	_, err := p.dolls.Rise(rootID(0), time.Second)
	if !errors.Is(err, ragdoll.ErrNotDown) {
		t.Error(err)
	}
	fails("a place", "no place", p.dolls.Put(rootID(0), vec3{0, nan, 0}, ident()))
	fails("a turn", "no place", p.dolls.Put(rootID(0), vec3{}, quat{}))

	rd := p.state(0)
	rd.Doll = core.MustText("bear")
	p.tick(1)
	fails("a doll", `unknown doll "bear"`, p.dolls.Err(rootID(0)))
	rd.Doll = core.Text(0)
	p.tick(1)
	fails("no doll", "names no doll", p.dolls.Err(rootID(0)))
	rd.Doll = core.MustText("person")
	p.tick(1)

	// A joint below another one than the doll says, then none.
	arm := p.at(jointID(0, 9))
	link := p.s.Get(arm, world.ParentComponentID).(*world.Parent)
	was := link.Entity
	link.Entity = jointID(0, 2)
	p.w.Restarted()
	fails("a joint", `"mixamorig:LeftForeArm" is not below`, p.dolls.Err(rootID(0)))
	link.Entity = was
	if err := p.dolls.Err(rootID(0)); err != nil {
		t.Error(err)
	}

	// One that goes during the fall ends it, with its capsule as it was.
	p.fall(0, ragdoll.Blow{})
	p.tick(20)
	_, err = p.dolls.Rise(rootID(0), -time.Second)
	fails("a time", "no time", err)
	if err := p.s.Destroy(arm); err != nil {
		t.Fatal(err)
	}
	p.tick(2)
	if c := p.char(root); c.Layer == 0 || c.Mask == 0 || p.state(0).State != ragdoll.Up || p.parts() != 0 {
		t.Errorf("without an arm: layer %d, state %d, %d parts", c.Layer, p.state(0).State, p.parts())
	}
	fails("a missing joint", `"mixamorig:LeftForeArm" is not there`, p.dolls.Fall(rootID(0), ragdoll.Blow{}))
}

// Whoever makes the joints may take its time, and only a fall without them is
// worth a line in the log.
func TestJointsComeLater(t *testing.T) {
	var said strings.Builder
	there := false
	doll := humanoid(t)
	var p *puppets
	p = newPuppets(t, doll, ragdoll.Config{Log: slog.New(slog.NewTextHandler(&said, nil)),
		Joints: func(_ *core.World, root uuid.UUID, dst []world.Entity) []world.Entity {
			if !there {
				return append(dst, make([]world.Entity, len(doll.Joints))...)
			}
			return p.joints(p.number(root), dst)
		}})
	p.floor()
	n := p.stand(vec3{}, ident())
	p.tick(3)
	if err := p.dolls.Err(rootID(n)); core.CodeOf(err) != core.CodeNotFound {
		t.Errorf("Err without joints: %v", err)
	}
	if said.Len() > 0 {
		t.Errorf("logged: %s", said.String())
	}
	there = true
	p.tick(2)
	p.fall(n, ragdoll.Blow{})
	p.tick(2)
	if p.state(n).State != ragdoll.Down {
		t.Fatal("it does not fall")
	}
	there = false
	if err := p.s.Destroy(p.at(jointID(n, 3))); err != nil {
		t.Fatal(err)
	}
	p.tick(2)
	if !strings.Contains(said.String(), "is not there") {
		t.Errorf("a joint went in the fall, logged: %q", said.String())
	}
}

func TestFallEnds(t *testing.T) {
	doll := humanoid(t)
	falling := func(t *testing.T) *puppets {
		p := newPuppets(t, doll)
		p.floor()
		p.stand(vec3{}, ident())
		p.stand(vec3{4, 0, 0}, ident())
		p.tick(2)
		p.fall(0, ragdoll.Blow{})
		p.fall(1, ragdoll.Blow{})
		p.tick(30)
		return p
	}
	t.Run("root goes", func(t *testing.T) {
		p := falling(t)
		n := p.parts()
		if err := p.s.Destroy(p.at(rootID(0))); err != nil {
			t.Fatal(err)
		}
		p.tick(2)
		if p.parts() != n/2 {
			t.Errorf("%d parts of %d are left", p.parts(), n)
		}
	})
	t.Run("body goes", func(t *testing.T) {
		p := falling(t)
		if err := p.s.Destroy(p.bodies(0)[1]); err != nil {
			t.Fatal(err)
		}
		p.tick(2)
		if p.state(0).State != ragdoll.Up || p.state(1).State != ragdoll.Down {
			t.Errorf("states %d and %d", p.state(0).State, p.state(1).State)
		}
	})
	t.Run("put", func(t *testing.T) {
		p := falling(t)
		turn := mgl32.QuatRotate(1, vec3{0, 1, 0})
		for _, n := range []int{0, 1} {
			if n == 1 { // in the middle of getting up
				p.sleep(1)
				if _, err := p.dolls.Rise(rootID(1), time.Second); err != nil {
					t.Fatal(err)
				}
				p.tick(20)
			}
			if err := p.dolls.Put(rootID(n), vec3{9, 1, float32(n)}, turn); err != nil {
				t.Fatal(err)
			}
			p.tick(1)
			root := p.at(rootID(n))
			if x := p.xf(root); x.Position != (vec3{9, 1, float32(n)}) || x.Rotation != turn || p.char(root).Layer == 0 || p.state(n).State != ragdoll.Up {
				t.Errorf("put at %v, layer %d, state %d", x, p.char(root).Layer, p.state(n).State)
			}
			for i, j := range doll.Joints {
				if got := *p.xf(p.at(jointID(n, i))); got != j.Rest {
					t.Errorf("person %d: %s is at %v, want the animation's %v", n, j.Name, got, j.Rest)
				}
			}
			// From there it falls without the speed of the jump.
			p.fall(n, ragdoll.Blow{})
			p.tick(1)
			if v := p.rigid(p.bodies(n)[1]).LinearVelocity.Len(); v > .5 {
				t.Errorf("put and let go, it flies at %v m/s", v)
			}
		}
	})
	t.Run("falls again", func(t *testing.T) {
		p := falling(t)
		p.sleep(0)
		for _, after := range []int{0, 1, 25} {
			if _, err := p.dolls.Rise(rootID(0), time.Second); err != nil {
				t.Fatal(err)
			}
			p.tick(after)
			was := p.places(0)
			p.fall(0, ragdoll.Blow{})
			p.tick(1)
			for i, g := range p.places(0)[1:] {
				if d := g.Position.Sub(was[i+1].Position).Len(); d > .1 {
					t.Errorf("after %d ticks of getting up %s jumps by %v m", after, doll.Joints[i+1].Name, d)
				}
			}
			if p.state(0).State != ragdoll.Down {
				t.Errorf("after %d ticks: state %d", after, p.state(0).State)
			}
			p.sleep(0)
		}
		// The animation's pose is not lost over all that.
		if _, err := p.dolls.Rise(rootID(0), time.Second/2); err != nil {
			t.Fatal(err)
		}
		p.tick(40)
		for i, j := range doll.Joints {
			if got := *p.xf(p.at(jointID(0, i))); got != j.Rest {
				t.Errorf("%s is at %v, want %v", j.Name, got, j.Rest)
			}
		}
	})
	t.Run("a kick wakes", func(t *testing.T) {
		p := falling(t)
		p.sleep(0)
		foot := p.bodies(0)[14]
		at := p.pos(foot)
		p.fall(0, ragdoll.Blow{Impulse: vec3{0, 20, 0}, Point: at})
		p.tick(10)
		if d := p.pos(foot).Sub(at).Len(); d < .05 {
			t.Errorf("a kick moves the foot by %v m", d)
		}
		p.sleep(0)
	})
}

// Whoever lies there is in nobody's way but as bodies, and the capsule of one
// that lies does not keep the bodies awake.
func TestFallenCapsuleIsNotThere(t *testing.T) {
	p := newPuppets(t, humanoid(t))
	p.floor()
	p.stand(vec3{}, ident())
	root := p.at(rootID(0))
	c := p.char(root)
	mid := func() []uuid.UUID {
		at := p.pos(root).Add(vec3{0, 1.6, 0})
		return p.sp.OverlapSphere(at, .1, physics.Filter{Mask: physics.AllLayers}, nil)
	}
	p.tick(2)
	if !slices.Contains(mid(), rootID(0)) {
		t.Fatal("no capsule before the fall")
	}
	p.fall(0, ragdoll.Blow{Impulse: vec3{0, 0, -50}, Point: vec3{0, 1.2, 0}})
	p.sleep(0)
	if len(mid()) != 0 {
		t.Error("the capsule stands over the fallen")
	}
	// Who hits a bone learns whose it is.
	for _, e := range p.bodies(0) {
		if part, _ := p.s.Get(e, ragdoll.PartComponentID).(*ragdoll.Part); part == nil || part.Root != rootID(0) {
			t.Fatal("a body without its root")
		}
	}
	c.Velocity = vec3{1, 0, 0} // gravity and input of a controller go on
	p.tick(1)
	if c.Velocity != (vec3{}) || !p.dolls.Asleep(rootID(0)) {
		t.Errorf("velocity %v, asleep %v", c.Velocity, p.dolls.Asleep(rootID(0)))
	}
}

// Any skeleton will do, here one with four legs, a tail and a fixed neck.
func dog() ragdoll.Doll {
	d := ragdoll.DefaultDoll()
	d.Mass = 30
	nodes := []node{{"body", "", vec3{0, .5, -.25}}, {"chest", "body", vec3{0, .5, .1}}, {"head", "chest", vec3{0, .65, .4}}, {"tail", "body", vec3{0, .55, -.35}}}
	bones := []ragdoll.Bone{
		ragdoll.Capsule(vec3{0, .5, -.3}, vec3{0, .5, .08}, .11),
		ragdoll.Capsule(vec3{0, .5, .05}, vec3{0, .52, .35}, .13),
		ragdoll.Capsule(vec3{0, .65, .38}, vec3{0, .65, .62}, .08),
		ragdoll.Capsule(vec3{0, .55, -.35}, vec3{0, .6, -.7}, .025),
	}
	bones[2].Kind = physics.JointFixed
	for i, at := range []vec3{{.1, .42, .25}, {-.1, .42, .25}, {.1, .42, -.22}, {-.1, .42, -.22}} {
		up := []string{"chest", "chest", "body", "body"}[i]
		name := string(rune('a' + i))
		knee := vec3{at[0], .22, at[2] + .03}
		nodes = append(nodes, node{"thigh " + name, up, at}, node{"shin " + name, "thigh " + name, knee})
		shin := ragdoll.Capsule(knee, vec3{at[0], .03, at[2]}, .025)
		shin.Kind, shin.Axis, shin.Min, shin.Max = physics.JointHinge, vec3{1, 0, 0}, 0, 2
		bones = append(bones, ragdoll.Capsule(at, knee, .04), shin)
	}
	d.Joints = skeleton(nodes)
	for i := range bones {
		d.Joints[i].Bone = &bones[i]
	}
	return d
}

func TestDogFalls(t *testing.T) {
	p := newPuppets(t, dog())
	p.floor()
	p.stand(vec3{0, .2, 0}, mgl32.QuatRotate(.4, vec3{0, 0, 1}))
	p.tick(3)
	p.fall(0, ragdoll.Blow{Impulse: vec3{30, 0, 0}, Point: vec3{0, .8, 0}})
	p.sleep(0)
	for i, e := range p.bodies(0) {
		if x := p.excess(e); p.low(e) < -.02 || x > leanTol {
			t.Errorf("%s lies at %v, %v rad beyond its limit", p.doll.Joints[i].Name, p.low(e), x)
		}
	}
	if _, err := p.dolls.Rise(rootID(0), time.Second/4); err != nil {
		t.Fatal(err)
	}
	p.tick(20)
	if s := p.state(0).State; s != ragdoll.Up {
		t.Errorf("state %d", s)
	}
}

func TestRagdollConfig(t *testing.T) {
	good := ragdoll.DefaultDoll()
	bone := ragdoll.Capsule(vec3{}, vec3{0, 1, 0}, .1)
	good.Joints = []ragdoll.Joint{{Name: "hips", Parent: -1, Rest: world.Transform{Rotation: ident(), Scale: vec3{1, 1, 1}}, Bone: &bone}}
	bad := good
	thin := bone
	thin.Radius = -1
	bad.Joints = []ragdoll.Joint{{Name: "hips", Parent: -1, Rest: world.Transform{Rotation: ident(), Scale: vec3{1, 1, 1}}, Bone: &thin}}
	joints := func(*core.World, uuid.UUID, []world.Entity) []world.Entity { return nil }
	for _, c := range []struct {
		cfg  ragdoll.Config
		want string
	}{
		{ragdoll.Config{}, "no Config.Joints"},
		{ragdoll.Config{Joints: joints, Dolls: map[string]ragdoll.Doll{"guard": good, "thief": bad}}, `doll "thief": joint 0 "hips": the bone's Radius`},
		{ragdoll.Config{Joints: joints, Dolls: map[string]ragdoll.Doll{strings.Repeat("x", 1000): good}}, `doll "xxx`},
	} {
		app := core.NewApp(store.NewPlugin(), physicsplugin.NewPlugin(), ragdoll.NewPlugin(c.cfg))
		if err := app.Start(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v, want %q", err, c.want)
		}
		_ = app.Shutdown()
	}
	// Joints of another number than the doll's.
	p := newPuppets(t, good, ragdoll.Config{Joints: joints, Log: slog.New(slog.DiscardHandler)})
	p.stand(vec3{}, ident())
	p.tick(3)
	if err := p.dolls.Fall(rootID(0), ragdoll.Blow{}); err == nil || !strings.Contains(err.Error(), "gave 0 joints") {
		t.Error(err)
	}
}

// Whatever tree of capsules is a valid doll, it falls, keeps no speed and gets
// up.
func FuzzFall(f *testing.F) {
	f.Add(uint64(0), uint8(5))
	f.Add(uint64(10), uint8(14))
	f.Add(uint64(3), uint8(29))
	f.Fuzz(func(t *testing.T, seed uint64, count uint8) {
		r := rand.New(rand.NewPCG(seed, 1))
		f := func(lo, hi float32) float32 { return lo + r.Float32()*(hi-lo) }
		d := ragdoll.DefaultDoll()
		n := 1 + int(count)%30
		// Each hangs somewhere along the bone above, or a little beside it.
		nodes, tips := []node{{"0", "", vec3{0, 1, 0}}}, []vec3{{f(-.3, .3), 1.3, 0}}
		for i := 1; i < n; i++ {
			up := r.IntN(i)
			at := nodes[up].at.Add(tips[up].Sub(nodes[up].at).Mul(f(0, 1.1))).Add(vec3{f(-.04, .04), f(-.04, .04), f(-.04, .04)})
			nodes = append(nodes, node{fmt.Sprint(i), fmt.Sprint(up), at})
			tips = append(tips, at.Add(vec3{f(-.3, .3), f(-.3, .3), f(-.3, .3)}))
		}
		d.Joints = skeleton(nodes)
		for i := range d.Joints {
			if i > 0 && r.IntN(5) == 0 {
				continue
			}
			b := ragdoll.Capsule(nodes[i].at, tips[i], f(.02, .15))
			b.Kind = []uint8{physics.JointBall, physics.JointHinge, physics.JointFixed}[r.IntN(3)]
			b.Min, b.Max, b.Swing = -f(0, 1), f(0, 1), f(0, 1.5)
			d.Joints[i].Bone = &b
		}
		hang := make([]float32, n)
		for i := n - 1; i >= 0; i-- {
			b := d.Joints[i].Bone
			if b == nil {
				continue
			}
			b.Share = max(b.Share, hang[i]*.21)
			for up := d.Joints[i].Parent; up >= 0; up = d.Joints[up].Parent {
				if d.Joints[up].Bone != nil {
					hang[up] += b.Share
					break
				}
			}
		}
		if err := d.Validate(); err != nil {
			t.Skip(err)
		}
		p := newPuppets(t, d)
		p.floor()
		p.stand(vec3{0, f(0, 2), 0}, mgl32.QuatRotate(f(0, 3), vec3{0, 1, 0}))
		p.tick(2)
		p.fall(0, ragdoll.Blow{Impulse: vec3{f(-99, 99), f(-99, 99), f(-99, 99)}, Point: vec3{f(-1, 1), f(0, 2), f(-1, 1)}})
		p.tick(1)
		all := p.bodies(0)
		most := float32(30) // m/s, and what the blow may do to the lightest bone
		for _, e := range all {
			most = max(most, 30+2*99*2/p.rigid(e).Mass)
		}
		for range 240 {
			p.tick(1)
			for i, e := range all {
				if v := p.rigid(e).LinearVelocity.Len(); !(v < most) || !(p.pos(e).Len() < 5*most) {
					t.Fatalf("joint %d at %v with %v m/s", i, p.pos(e), v)
				}
			}
		}
		was, speed := p.places(0), p.speed(all)
		if speed > 10 {
			t.Errorf("after 4 s it still moves at %v m/s", speed)
		}
		if _, err := p.dolls.Rise(rootID(0), time.Second/4); err != nil {
			if !errors.Is(err, ragdoll.ErrNoRoom) && !errors.Is(err, ragdoll.ErrNoGround) {
				t.Fatal(err)
			}
			return
		}
		p.tick(1)
		for i, g := range p.places(0) {
			if moved := g.Position.Sub(was[i].Position).Len(); d.Joints[i].Bone != nil && !(moved < .05+10*speed*dt) {
				t.Errorf("joint %d jumps by %v", i, moved)
			}
		}
		p.tick(20)
		if p.state(0).State != ragdoll.Up || p.parts() != 0 {
			t.Errorf("state %d, %d parts", p.state(0).State, p.parts())
		}
	})
}

func BenchmarkRagdolls(b *testing.B) {
	doll := humanoid(b)
	for _, n := range []int{1, 20} {
		for _, state := range []string{"up", "falling", "asleep"} {
			b.Run(fmt.Sprintf("%d/%s", n, state), func(b *testing.B) {
				p := newPuppets(b, doll)
				p.floor()
				for i := range n {
					p.stand(vec3{float32(i%5) * 1.2, 0, float32(i/5) * 1.2}, mgl32.QuatRotate(float32(i), vec3{0, 1, 0}))
				}
				p.tick(3)
				fall := func() {
					for i := range n {
						if p.state(i).State == ragdoll.Down {
							if err := p.dolls.Put(rootID(i), vec3{float32(i%5) * 1.2, 0, float32(i/5) * 1.2}, ident()); err != nil {
								b.Fatal(err)
							}
						}
					}
					p.tick(2)
					for i := range n {
						p.fall(i, ragdoll.Blow{Impulse: vec3{0, 0, 30}, Point: vec3{0, 1.2, 0}})
					}
					p.tick(1)
				}
				if state == "asleep" {
					fall()
					for i := range n {
						p.sleep(i)
					}
				}
				b.ReportAllocs()
				b.ResetTimer()
				for k := range b.N {
					if state == "falling" && k%90 == 0 {
						b.StopTimer()
						fall()
						b.StartTimer()
					}
					p.tick(1)
				}
			})
		}
	}
}

// One that came to rest falls on like any other when the floor goes, also
// when it was about to rest.
func TestNoFloorNoRest(t *testing.T) {
	for _, after := range []int{0, 30, 60, 90, 120, 1200} {
		p := newPuppets(t, humanoid(t))
		p.floor()
		p.stand(vec3{}, ident())
		p.tick(2)
		p.fall(0, ragdoll.Blow{})
		for k := 0; k < after && !p.dolls.Asleep(rootID(0)); k++ {
			p.tick(1)
		}
		p.tick(1)
		if after > 1000 { // also when the plugin put it to sleep
			p.state(0).Ticks = 60
		}
		hips := p.bodies(0)[1]
		at, v := p.pos(hips)[1], p.rigid(hips).LinearVelocity[1]
		if err := p.s.Destroy(p.at(id(9000))); err != nil {
			t.Fatal(err)
		}
		p.tick(60)
		want := v - 9.81/2
		if got := p.pos(hips)[1] - at; got > want*.75 {
			t.Errorf("%d ticks after the start the floor goes: a second later it is %v m lower, want %v", after, -got, -want)
		}
	}
}
