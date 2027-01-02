package physics_test

import (
	"math/rand/v2"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// BenchmarkGround runs on hills of 1 m cells, in 64 grounds of 33 x 33
// samples and in one of 1025 x 1025: what a query costs depends on the cells
// near it.
func BenchmarkGround(b *testing.B) {
	for _, c := range []struct {
		name  string
		build func(sc *scene)
	}{
		{"64x33", func(sc *scene) {
			for k := range 64 {
				sc.ground(k, ground(float32(k%8-4)*32, float32(k/8-4)*32, 1, 33, 33, hills))
			}
		}},
		{"1x1025", func(sc *scene) { sc.ground(1, ground(-512, -512, 1, 1025, 1025, hills)) }},
	} {
		query := func(name string, f func(sp physics.Space, p vec3)) {
			b.Run(c.name+"/"+name, func(b *testing.B) {
				sc := newScene(b)
				c.build(sc)
				r := rand.New(rand.NewPCG(3, 4))
				var at [256]vec3
				for i := range at {
					x, z := r.Float32()*200-100, r.Float32()*200-100
					at[i] = vec3{x, float32(hills(float64(x), float64(z))) + 1, z}
				}
				b.ReportAllocs()
				for i := 0; b.Loop(); i++ {
					f(sc.sp, at[i%len(at)])
				}
			})
		}
		query("ray_down", func(sp physics.Space, p vec3) { sp.RayCast(p, vec3{0, -1, 0}, 5, 1) })
		query("ray_200m", func(sp physics.Space, p vec3) { sp.RayCast(p.Add(vec3{0, 8, 0}), vec3{1, -.06, .7}, 200, 1) })
		query("sphere_5m", func(sp physics.Space, p vec3) { sp.SphereCast(p, .4, vec3{1, -.2, .5}, 5, 1) })
		ids := make([]uuid.UUID, 0, 8)
		query("overlap", func(sp physics.Space, p vec3) { ids = sp.OverlapSphere(p, 1.5, physics.Filter{Mask: 1}, ids[:0]) })
		b.Run(c.name+"/characters", func(b *testing.B) {
			sc := newScene(b)
			c.build(sc)
			const n = 100
			var es [n]world.Entity
			for i := range es {
				x, z := float32(i%10)*8-40, float32(i/10)*8-40
				es[i] = sc.character(1+i, vec3{x, float32(hills(float64(x), float64(z))) + .1, z})
			}
			b.ReportAllocs()
			for k := 0; b.Loop(); k++ {
				for i, e := range es {
					v := mgl32.QuatRotate(float32(i)+float32(k/60), vec3{0, 1, 0}).Rotate(vec3{4, 0, 0})
					sc.char(e).Velocity = vec3{v[0], sc.char(e).Velocity[1] - 9.81*dt, v[2]}
				}
				sc.tick(1)
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/n, "ns/character")
		})
		b.Run(c.name+"/bodies", func(b *testing.B) {
			sc := newScene(b)
			c.build(sc)
			const n = 200
			for i := range n {
				x, z := float32(i%20)*4-40, float32(i/20)*4-20
				k := []physics.Collider{cube(.4), ball(.4), capsule(.25, .5), box(vec3{.5, .25, .4})}[i%4]
				sc.body(1+i, vec3{x, float32(hills(float64(x), float64(z))) + .6, z}, ident(), k, func(b *physics.RigidBody) {
					b.CanSleep, b.AngularDamping = false, 2
				})
			}
			sc.tick(120)
			b.ReportAllocs()
			for b.Loop() {
				sc.tick(1)
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/n, "ns/body")
		})
	}
	for _, n := range []int{33, 1025} {
		b.Run(map[int]string{33: "set_33", 1025: "set_1025"}[n], func(b *testing.B) {
			sc := newScene(b)
			g := ground(0, 0, 1, n, n, hills)
			for b.Loop() {
				sc.ground(1, g)
			}
		})
	}
}
