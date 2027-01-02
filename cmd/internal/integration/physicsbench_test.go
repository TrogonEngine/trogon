package integration_test

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	physicsplugin "github.com/trogonengine/trogon/simulation/physics"
)

// benchScene is a level for the benchmarks: a floor, static boxes, ramps
// and pillars, moving kinematic platforms, trigger volumes and walking
// characters.
type benchScene struct {
	tb    testing.TB
	app   *core.App
	w     *core.World
	s     world.Store
	sp    physics.Space
	dt    float32
	half  float32
	chars []world.Entity
	kin   []world.Entity
	kin0  []mgl32.Vec3
	tick  int
}

type sceneSize struct {
	name                         string
	half                         float32 // the floor's half size
	statics, chars, kin, trigger int
}

var sceneSizes = []sceneSize{
	{"small", 20, 200, 16, 8, 16},
	{"medium", 40, 1000, 64, 32, 64},
	{"large", 80, 4000, 256, 64, 256},
}

func benchID(n int) uuid.UUID {
	var u uuid.UUID
	u[6], u[8] = 0x70, 0x80
	u[12], u[13], u[14], u[15] = byte(n>>24), byte(n>>16), byte(n>>8), byte(n)
	// Spread the IDs so that their order is not the spawn order.
	u[0] = byte(n * 151)
	return u
}

func newBenchScene(tb testing.TB, z sceneSize) *benchScene {
	tb.Helper()
	app := core.NewApp(store.NewPlugin(), physicsplugin.NewPlugin())
	if err := app.Start(); err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			tb.Errorf("shutdown: %v", err)
		}
	})
	app.Clock().SetPaused(true)
	w, err := app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay})
	if err != nil {
		tb.Fatal(err)
	}
	s, _ := world.StoreOf(w)
	sp, _ := physics.SpaceOf(w)
	bs := &benchScene{tb: tb, app: app, w: w, s: s, sp: sp, dt: 1 / float32(app.Clock().TickRate()), half: z.half}
	r := rand.New(rand.NewPCG(uint64(z.statics), 7))
	f := func(lo, hi float32) float32 { return lo + (hi-lo)*r.Float32() }
	n := 1
	next := func() int { n++; return n }

	bs.collider(next(), mgl32.Vec3{0, -0.5, 0}, mgl32.QuatIdent(), func(c *physics.Collider) {
		c.HalfExtents = mgl32.Vec3{z.half, 0.5, z.half}
	})
	for i := range z.statics {
		pos := mgl32.Vec3{f(-z.half, z.half), 0, f(-z.half, z.half)}
		rot := mgl32.QuatRotate(f(0, 6.28), mgl32.Vec3{0, 1, 0})
		switch i % 5 {
		case 0, 1: // a crate or wall
			h := mgl32.Vec3{f(0.2, 1.5), f(0.1, 1.2), f(0.2, 1.5)}
			pos[1] = h[1]
			bs.collider(next(), pos, rot, func(c *physics.Collider) { c.HalfExtents = h })
		case 2: // a ramp
			h := mgl32.Vec3{f(1, 2.5), 0.1, f(0.5, 1.5)}
			rot = rot.Mul(mgl32.QuatRotate(f(0.1, 0.6), mgl32.Vec3{0, 0, 1}))
			pos[1] = f(0, 0.5)
			bs.collider(next(), pos, rot, func(c *physics.Collider) { c.HalfExtents = h })
		case 3: // a step
			h := mgl32.Vec3{f(0.5, 1.5), f(0.05, 0.17), f(0.5, 1.5)}
			pos[1] = h[1]
			bs.collider(next(), pos, rot, func(c *physics.Collider) { c.HalfExtents = h })
		default: // a pillar or ball
			pos[1] = f(0.3, 1.5)
			bs.collider(next(), pos, mgl32.QuatIdent(), func(c *physics.Collider) {
				c.Shape, c.Radius, c.Height = physics.ShapeCapsule, f(0.2, 0.6), f(0, 2)
				if i%2 == 0 {
					c.Shape = physics.ShapeSphere
				}
			})
		}
	}
	for range z.kin {
		pos := mgl32.Vec3{f(-z.half, z.half), f(0.5, 1.5), f(-z.half, z.half)}
		bs.kin = append(bs.kin, bs.collider(next(), pos, mgl32.QuatIdent(), func(c *physics.Collider) {
			c.Motion = physics.MotionKinematic
			c.HalfExtents = mgl32.Vec3{f(0.5, 1.5), f(0.1, 0.5), f(0.5, 1.5)}
		}))
		bs.kin0 = append(bs.kin0, pos)
	}
	for i := range z.trigger {
		pos := mgl32.Vec3{f(-z.half, z.half), f(0, 2), f(-z.half, z.half)}
		bs.collider(next(), pos, mgl32.QuatIdent(), func(c *physics.Collider) {
			c.Trigger = true
			c.HalfExtents = mgl32.Vec3{f(0.5, 3), f(0.5, 2), f(0.5, 3)}
			if i%3 == 0 {
				c.Shape, c.Radius = physics.ShapeSphere, f(0.5, 3)
			}
		})
	}
	for range z.chars {
		pos := mgl32.Vec3{f(-z.half, z.half) * 0.9, f(0, 3), f(-z.half, z.half) * 0.9}
		e := bs.entity(next(), pos, mgl32.QuatIdent())
		if _, err := s.Add(e, physics.CharacterBodyComponentID); err != nil {
			tb.Fatal(err)
		}
		bs.chars = append(bs.chars, e)
	}
	return bs
}

func (bs *benchScene) entity(n int, pos mgl32.Vec3, rot mgl32.Quat) world.Entity {
	e, err := bs.s.Spawn(benchID(n))
	if err != nil {
		bs.tb.Fatal(err)
	}
	tr, err := bs.s.Add(e, world.TransformComponentID)
	if err != nil {
		bs.tb.Fatal(err)
	}
	*tr.(*world.Transform) = world.Transform{Position: pos, Rotation: rot, Scale: mgl32.Vec3{1, 1, 1}}
	return e
}

func (bs *benchScene) collider(n int, pos mgl32.Vec3, rot mgl32.Quat, set func(*physics.Collider)) world.Entity {
	e := bs.entity(n, pos, rot)
	c, err := bs.s.Add(e, physics.ColliderComponentID)
	if err != nil {
		bs.tb.Fatal(err)
	}
	set(c.(*physics.Collider))
	return e
}

// step drives the characters and platforms as gameplay would, then runs
// one simulation tick.
func (bs *benchScene) step() {
	bs.tick++
	for i, e := range bs.chars {
		b := bs.s.Get(e, physics.CharacterBodyComponentID).(*physics.CharacterBody)
		p := bs.s.Get(e, world.TransformComponentID).(*world.Transform).Position
		a := float64(i)*2.4 + float64(bs.tick)*0.01
		vx, vz := float32(3*math.Cos(a)), float32(3*math.Sin(a))
		if p[0] > bs.half*0.8 {
			vx = -3
		} else if p[0] < -bs.half*0.8 {
			vx = 3
		}
		if p[2] > bs.half*0.8 {
			vz = -3
		} else if p[2] < -bs.half*0.8 {
			vz = 3
		}
		b.Velocity[0], b.Velocity[2] = vx, vz
		b.Velocity[1] -= 9.81 * bs.dt
		if p[1] < -5 { // fell off: put it back
			bs.s.Get(e, world.TransformComponentID).(*world.Transform).Position = mgl32.Vec3{0, 3, 0}
			b.Velocity = mgl32.Vec3{}
		}
	}
	for i, e := range bs.kin {
		t := bs.s.Get(e, world.TransformComponentID).(*world.Transform)
		t.Position = bs.kin0[i].Add(mgl32.Vec3{2 * float32(math.Sin(float64(bs.tick)*0.05+float64(i))), 0, 0})
	}
	bs.app.Clock().RequestTicks(1)
	if err := bs.app.Frame(time.Millisecond); err != nil {
		bs.tb.Fatal(err)
	}
}

// BenchmarkStep is one physics tick of a level with walking characters,
// moving platforms and triggers.
func BenchmarkStep(b *testing.B) {
	for _, z := range sceneSizes {
		b.Run(z.name, func(b *testing.B) {
			bs := newBenchScene(b, z)
			for range 30 {
				bs.step()
			}
			b.ReportAllocs()
			for b.Loop() {
				bs.step()
			}
		})
	}
}

// queryRays returns rays through the level: down onto the floor and
// across it at character height.
func queryRays(half float32, n int) (origins, dirs []mgl32.Vec3) {
	r := rand.New(rand.NewPCG(11, 13))
	f := func(lo, hi float32) float32 { return lo + (hi-lo)*r.Float32() }
	for i := range n {
		o := mgl32.Vec3{f(-half, half), f(0.2, 4), f(-half, half)}
		d := mgl32.Vec3{f(-1, 1), f(-1, 0.2), f(-1, 1)}
		if i%3 == 0 {
			d = mgl32.Vec3{0, -1, 0}
		}
		origins, dirs = append(origins, o), append(dirs, d)
	}
	return origins, dirs
}

// BenchmarkRayCast casts rays of 10 m through the level.
func BenchmarkRayCast(b *testing.B) {
	for _, z := range sceneSizes {
		b.Run(z.name, func(b *testing.B) {
			bs := newBenchScene(b, z)
			bs.step()
			origins, dirs := queryRays(z.half, 256)
			b.ReportAllocs()
			i := 0
			for b.Loop() {
				bs.sp.RayCast(origins[i%256], dirs[i%256], 10, physics.AllLayers)
				i++
			}
		})
	}
}

// BenchmarkSphereCast casts spheres of 0.3 m radius 5 m through the level.
func BenchmarkSphereCast(b *testing.B) {
	for _, z := range sceneSizes {
		b.Run(z.name, func(b *testing.B) {
			bs := newBenchScene(b, z)
			bs.step()
			origins, dirs := queryRays(z.half, 256)
			b.ReportAllocs()
			i := 0
			for b.Loop() {
				bs.sp.SphereCast(origins[i%256], 0.3, dirs[i%256], 5, physics.AllLayers)
				i++
			}
		})
	}
}

// BenchmarkStepStaticMoved is a tick in which one static collider moved,
// as when the editor drags one: the static BVH is rebuilt.
func BenchmarkStepStaticMoved(b *testing.B) {
	for _, z := range sceneSizes {
		b.Run(z.name, func(b *testing.B) {
			bs := newBenchScene(b, z)
			bs.step()
			e, ok := bs.s.Lookup(benchID(3))
			if !ok {
				b.Fatal("no static collider")
			}
			b.ReportAllocs()
			for b.Loop() {
				bs.s.Get(e, world.TransformComponentID).(*world.Transform).Position[0] += 0.001
				bs.step()
			}
		})
	}
}

var _ = fmt.Sprint
