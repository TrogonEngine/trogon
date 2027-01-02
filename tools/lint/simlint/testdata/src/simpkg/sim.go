// Package simpkg is a simulation package: every rule applies to all of it.
//
//god3:sim
package simpkg

import (
	"cmp"
	crand "crypto/rand"
	"maps"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/mlange-42/ark/ecs"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/vec"
	"github.com/trogonengine/trogon/graphics/render" // want `simlint: simulation code may not import github.com/trogonengine/trogon/graphics/render, which holds render or UI state`
	"github.com/trogonengine/trogon/graphics/render/scene/camera"
)

var packet = gfx.Last() // want `simlint: simulation code may not read gfx.Last, which is render or UI state`

var _ = render.Frames

// interpolation state is simulation data: stepping it is allowed.
func interpolation(s *gfx.Interpolated, n float32) float32 {
	s.Step(gfx.Pose{Position: [3]float32{n, 0, 0}, Scale: 1})
	s.Warp(gfx.IdentityPose())
	_ = gfx.NewInterpolated(s.Curr)
	_ = s.Pose(0.5)   // want `simlint: simulation code may not read gfx.Interpolated.Pose, which is render or UI state`
	_ = s.Curr.Mat4() // want `simlint: simulation code may not read gfx.Pose.Mat4, which is render or UI state`
	return s.Prev.Position[0] + s.Curr.Scale
}

// Components are world state, and the camera is made for simulations.
func components(l *gfx.SceneLight, f *camera.Follow) int {
	l.Intensity = f.Update()
	l.Dim()
	return gfx.SceneLightComponentID
}

func maps1(m map[int]int) (sum int) {
	for k, v := range m { // want `simlint: range over a map; map order is random`
		sum += k + v
	}
	for k := range maps.Keys(m) { // want `simlint: maps.Keys iterates in random order`
		sum += k
	}
	for _, k := range slices.Sorted(maps.Keys(m)) { // allowed: sorted first
		sum += m[k] // indexing a map is fine
	}
	return sum
}

func clock() {
	_ = time.Now()               // want `simlint: time.Now reads the wall clock`
	_ = time.Since(time.Time{})  // want `simlint: time.Since reads the wall clock`
	time.Sleep(time.Millisecond) // want `simlint: time.Sleep reads the wall clock`
	_ = time.Duration(3) * time.Second
}

func random(seed uint64) {
	_ = rand.IntN(3) // want `simlint: rand.IntN uses the global random generator`
	r := rand.New(rand.NewPCG(seed, 1))
	_ = r.IntN(3) // a seeded generator is fine
	var b [4]byte
	_, _ = crand.Read(b[:]) // want `simlint: crypto/rand is not deterministic`
}

func concurrency(ch chan int) {
	go func() {}() // want `simlint: go statement`
	ch <- 1        // want `simlint: channel send`
	<-ch           // want `simlint: channel receive`
	select {       // want `simlint: select statement`
	case v := <-ch:
		ch <- v // want `simlint: channel send`
	default:
	}
	for range ch { // want `simlint: range over a channel`
	}
	_ = len(ch) // want `simlint: len on a channel`
	close(ch)   // want `simlint: close on a channel`
}

func kernels(dst, a, b []vec.Mat4) {
	vec.MulMat4Batch(dst, a, b) // want `simlint: vec.MulMat4Batch may run on a vector tier`
	vec.MulMat4BatchScalar(dst, a, b)
}

func presentation(app *core.App, t core.FrameTime, store world.Store) uint64 {
	_ = t.Alpha                           // want `simlint: core.FrameTime.Alpha is presentation data`
	_ = t.Delta                           // want `simlint: core.FrameTime.Delta is presentation data`
	_ = app.Clock().Alpha()               // want `simlint: core.Clock.Alpha is presentation state`
	_ = app.Rendering()                   // want `simlint: core.App.Rendering is presentation state`
	_, _ = store.Previous(world.Entity{}) // want `simlint: world.Store.Previous is presentation state`
	_ = store.Teleport(world.Entity{})
	_ = packet.Instances // want `simlint: simulation code may not read gfx.Packet.Instances, which is render or UI state`
	return t.Tick + uint64(t.TickRate) + app.Clock().Tick()
}

func rounding(x, y, z float32, d float64, n int) float32 {
	a := x*y + z          // want `simlint: floating-point product feeding \+ may be fused`
	b := z - x*y          // want `simlint: floating-point product feeding - may be fused`
	c := (-(x * y)) + z   // want `simlint: floating-point product feeding \+ may be fused`
	e := float32(x*y) + z // rounded: fine
	f := float32(x*y) * z // no addition: fine
	g := d*d + 1          // want `simlint: floating-point product feeding \+ may be fused`
	a += x * y            // want `simlint: floating-point product in \+= may be fused`
	h := n*n + 1          // integers do not fuse
	const k = 2.0*3.0 + 1 // constants are exact
	return a + b + c + e + f + float32(g) + float32(h) + k
}

func entities(a, b ecs.Entity, es []ecs.Entity, ids []uint64) bool {
	_ = a.ID() < b.ID()             // want `simlint: ordering on a runtime entity handle`
	_ = uint64(a.ID()) >= 3         // want `simlint: ordering on a runtime entity handle`
	_ = cmp.Compare(a.ID(), b.ID()) // want `simlint: cmp.Compare on a runtime entity handle`
	_ = max(a.ID(), 1)              // want `simlint: max on a runtime entity handle`
	slices.SortFunc(es, func(x, y ecs.Entity) int {
		return int(x.ID()) - int(y.ID())
	})
	slices.Sort(ids) // stable IDs may be sorted
	return a == b    // equality is fine
}
