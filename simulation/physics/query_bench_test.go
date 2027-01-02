package physics

import (
	"math/rand/v2"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

// benchScene is 400 random static shapes, 32 characters, 16 box triggers
// and 16 cube mesh triggers over a 20 m square, with 256 query points.
func benchScene() (*space, []vec3) {
	r := rand.New(rand.NewPCG(21, 22))
	statics := randomShapes(r, 400)
	var dyn, trig []shape
	for i := range 32 {
		dyn = append(dyn, charShape(byte(i), vec3{r.Float32()*20 - 10, 0, r.Float32()*20 - 10}, .3, 1.2))
		dyn[i].id[2] = 0xd0
	}
	for i := range 16 {
		c := vec3{r.Float32()*20 - 10, 1, r.Float32()*20 - 10}
		b := boxShape(byte(i), c, vec3{1, 1, 1}, ident())
		b.id[2] = 0xe0
		m := cubeMesh(byte(i), add(c, vec3{0, 0, 2}), vec3{1, 1, 1})
		for k := range m {
			m[k].id[2] = 0xf0
		}
		trig = append(append(trig, b), m...)
	}
	pts := make([]vec3, 256)
	for i := range pts {
		pts[i] = vec3{r.Float32()*20 - 10, r.Float32()*4 - 1, r.Float32()*20 - 10}
	}
	return newSpace(statics, dyn, asTrigger(trig)), pts
}

func BenchmarkRayCast(b *testing.B) {
	sp, pts := benchScene()
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		sp.RayCast(pts[i%len(pts)], vec3{1, -.2, .5}, 10, physics.AllLayers)
	}
}

func BenchmarkRayCastAll(b *testing.B) {
	sp, pts := benchScene()
	dst := make([]physics.Hit, 0, 64)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		dst = sp.RayCastAll(pts[i%len(pts)], vec3{1, -.2, .5}, 10, all, dst[:0])
	}
}

func BenchmarkSphereCast(b *testing.B) {
	sp, pts := benchScene()
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		sp.SphereCast(pts[i%len(pts)], .3, vec3{1, -.2, .5}, 5, physics.AllLayers)
	}
}

func BenchmarkCapsuleCast(b *testing.B) {
	sp, pts := benchScene()
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		p := pts[i%len(pts)]
		sp.CapsuleCast(p, add(p, vec3{0, 1.2, 0}), .3, vec3{1, -.2, .5}, 5, physics.AllLayers)
	}
}

func BenchmarkOverlapSphere(b *testing.B) {
	sp, pts := benchScene()
	dst := make([]uuid.UUID, 0, 64)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		dst = sp.OverlapSphere(pts[i%len(pts)], 1.5, all, dst[:0])
	}
}

func BenchmarkOverlapCapsule(b *testing.B) {
	sp, pts := benchScene()
	dst := make([]uuid.UUID, 0, 64)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		p := pts[i%len(pts)]
		dst = sp.OverlapCapsule(p, add(p, vec3{0, 1.2, 0}), .5, all, dst[:0])
	}
}

func BenchmarkOverlapBox(b *testing.B) {
	sp, pts := benchScene()
	dst := make([]uuid.UUID, 0, 64)
	rot := mgl32.QuatRotate(.6, vec3{0, 1, 0})
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		dst = sp.OverlapBox(pts[i%len(pts)], rot, vec3{1.5, 1, .5}, all, dst[:0])
	}
}

// BenchmarkTriggers is the step's trigger pass: 32 characters against 16
// box and 16 cube mesh triggers.
func BenchmarkTriggers(b *testing.B) {
	sp, _ := benchScene()
	b.ReportAllocs()
	for b.Loop() {
		sp.triggers()
	}
}
