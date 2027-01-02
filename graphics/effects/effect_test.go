package effects_test

import (
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/effects"
)

func ExampleSystem() {
	sparks, err := effects.Preset("sparks")
	if err != nil {
		panic(err)
	}
	sys, err := effects.New(sparks)
	if err != nil {
		panic(err)
	}
	hit := effects.Play{ID: 100, Start: 600, Pose: effects.Pose{Position: mgl32.Vec3{0, 1, 0}}}
	for _, tick := range []uint64{599, 600, 700} {
		var frame gfx.FramePacket
		sys.Append(&frame, hit, tick, 0)
		fmt.Println(tick, len(frame.Billboards))
	}
	// Output:
	// 599 0
	// 600 48
	// 700 0
}

// source is a minimal valid source: one particle at tick zero of each second.
func source(change func(*effects.Source)) effects.Source {
	s := effects.Source{
		Name: "s", Bursts: []effects.Burst{{Count: 1}}, Duration: 60, Lifetime: 60,
		Size: mgl32.Vec2{1, 1}, Color: mgl32.Vec4{1, 1, 1, 1},
	}
	if change != nil {
		change(&s)
	}
	return s
}

func system(t testing.TB, s ...effects.Source) *effects.System {
	t.Helper()
	sys, err := effects.New(effects.Effect{Name: "test", Budget: 1 << 20, Sources: s})
	if err != nil {
		t.Fatal(err)
	}
	return sys
}

func frame(sys *effects.System, play effects.Play, tick uint64, alpha float32) []gfx.Billboard {
	var p gfx.FramePacket
	sys.Append(&p, play, tick, alpha)
	return p.Billboards
}

func near(a, b mgl32.Vec3, tol float32) bool { return a.Sub(b).Len() <= tol }

func TestEmissionTiming(t *testing.T) {
	stream := func(s *effects.Source) { s.Bursts, s.Count, s.Duration, s.Lifetime = nil, 6, 60, 10 }
	for _, c := range []struct {
		name   string
		change func(*effects.Source)
		play   effects.Play
		want   map[uint64]int
	}{
		{"stream", stream, effects.Play{Start: 100}, map[uint64]int{99: 0, 100: 1, 109: 1, 110: 1, 160: 1, 1000: 1}},
		{"even rate", func(s *effects.Source) { stream(s); s.Count = 60 }, effects.Play{}, map[uint64]int{0: 1, 4: 5, 9: 10, 500: 10}},
		{"fractional", func(s *effects.Source) { stream(s); s.Count, s.Lifetime = 240, 1 }, effects.Play{}, map[uint64]int{0: 1, 1: 4, 70: 4}},
		{"burst", func(s *effects.Source) {
			s.Bursts = []effects.Burst{{At: 5, Count: 3}, {At: 8, Count: 4}}
			s.Lifetime = 10
		},
			effects.Play{}, map[uint64]int{4: 0, 5: 3, 7: 3, 8: 7, 14: 7, 15: 4, 17: 4, 18: 0, 65: 3}},
		{"pause", func(s *effects.Source) { s.Duration, s.Pause, s.Lifetime = 10, 20, 5 },
			effects.Play{}, map[uint64]int{0: 1, 4: 1, 5: 0, 10: 0, 29: 0, 30: 1, 34: 1, 35: 0}},
		{"loops", func(s *effects.Source) { s.Duration, s.Lifetime, s.Loops = 10, 10, 2 },
			effects.Play{}, map[uint64]int{0: 1, 10: 1, 19: 1, 20: 0, 1000: 0}},
		{"overlapping cycles", func(s *effects.Source) { s.Duration, s.Lifetime = 10, 35 },
			effects.Play{}, map[uint64]int{0: 1, 10: 2, 30: 4, 34: 4, 35: 3, 40: 4, 4000: 4}},
		{"prewarm", func(s *effects.Source) { s.Duration, s.Lifetime, s.Prewarm = 10, 35, 100 },
			effects.Play{Start: 7}, map[uint64]int{6: 0, 7: 4}},
		{"stop", func(s *effects.Source) { s.Duration, s.Lifetime = 10, 15 },
			effects.Play{Start: 5, Stop: 25}, map[uint64]int{5: 1, 15: 2, 24: 1, 25: 1, 29: 1, 30: 0}},
		{"stop before start", nil, effects.Play{Start: 5, Stop: 5}, map[uint64]int{5: 0, 6: 0}},
	} {
		sys := system(t, source(c.change))
		for tick, want := range c.want {
			if got := len(frame(sys, c.play, tick, 0)); got != want {
				t.Errorf("%s: tick %d has %d particles, want %d", c.name, tick, got, want)
			}
		}
	}
}

// Every particle found at a tick was there a moment before or was just born,
// so no jump in time misses one.
func TestSeekFindsEveryParticle(t *testing.T) {
	sys := system(t, source(func(s *effects.Source) {
		s.Count, s.Duration, s.Pause, s.Lifetime = 37, 41, 9, 130
		s.Bursts = []effects.Burst{{At: 3, Count: 5}, {At: 40, Count: 2}}
		s.Vary.Lifetime = .5
		s.Loops = 6
	}))
	// Counting births and deaths one tick at a time gives the population.
	seen := map[mgl32.Vec3]bool{}
	total := 0
	still := system(t, source(func(s *effects.Source) {
		s.Count, s.Duration, s.Pause, s.Lifetime = 37, 41, 9, 130
		s.Bursts = []effects.Burst{{At: 3, Count: 5}, {At: 40, Count: 2}}
		s.Vary.Lifetime = .5
		s.Loops = 6
		s.Shape = effects.Shape{Kind: effects.Box, Half: mgl32.Vec3{1, 1, 1}}
	}))
	last := map[mgl32.Vec3]bool{}
	for tick := range uint64(600) {
		now := map[mgl32.Vec3]bool{}
		for _, b := range frame(still, effects.Play{}, tick, 0) {
			now[b.Position] = true
			if !seen[b.Position] {
				total++
			} else if !last[b.Position] {
				t.Fatalf("tick %d: a particle came back", tick)
			}
			seen[b.Position] = true
		}
		last = now
		if got := len(frame(sys, effects.Play{}, tick, 0)); got != len(now) || got > sys.Peak() {
			t.Fatalf("tick %d: %d particles, want %d and at most %d", tick, got, len(now), sys.Peak())
		}
	}
	if want := 6 * (37 + 5 + 2); total != want || len(last) != 0 {
		t.Fatalf("%d particles were born and %d never died, want %d and 0", total, len(last), want)
	}
}

func TestMotion(t *testing.T) {
	const tick = 30 // Half a second.
	for _, c := range []struct {
		name   string
		change func(*effects.Source)
		want   mgl32.Vec3
	}{
		{"still", nil, mgl32.Vec3{}},
		{"ballistic", func(s *effects.Source) {
			s.Offset, s.Direction, s.Speed, s.Acceleration = mgl32.Vec3{1, 0, 0}, mgl32.Vec3{0, 0, 5}, 4, mgl32.Vec3{0, -8, 0}
		}, mgl32.Vec3{1, -1, 2}},
		{"drag", func(s *effects.Source) { s.Direction, s.Speed, s.Drag = mgl32.Vec3{1, 0, 0}, 3, 2 },
			mgl32.Vec3{float32(3 * (1 - math.Exp(-1)) / 2), 0, 0}},
		{"terminal wind", func(s *effects.Source) { s.Drag, s.Wind = 1000, mgl32.Vec3{0, 0, 2} }, mgl32.Vec3{0, 0, .998}},
		{"tiny drag", func(s *effects.Source) { s.Direction, s.Speed, s.Drag = mgl32.Vec3{1, 0, 0}, 3, 1e-7 }, mgl32.Vec3{1.5, 0, 0}},
	} {
		got := frame(system(t, source(c.change)), effects.Play{}, tick, 0)
		if len(got) != 1 || !near(got[0].Position, c.want, 1e-5) {
			t.Errorf("%s: %+v, want %v", c.name, got, c.want)
		}
	}
}

// The closed form must agree with integrating the same forces in small steps,
// on both sides of the switch to the series for little drag.
func TestDragMatchesIntegration(t *testing.T) {
	for _, k := range []float32{1e-5, 9e-5, 1.1e-4, .01, 1, 7} {
		sys := system(t, source(func(s *effects.Source) {
			s.Direction, s.Speed, s.Drag = mgl32.Vec3{1, 0, 0}, 5, k
			s.Acceleration, s.Wind = mgl32.Vec3{0, -9.81, 0}, mgl32.Vec3{0, 0, 3}
		}))
		x, v := [3]float64{}, [3]float64{5, 0, 0}
		a, w := [3]float64{0, -9.81, 0}, [3]float64{0, 0, 3}
		const steps = 20000
		h := .9 / steps
		for range steps {
			for j := range 3 {
				mid := v[j] + h/2*(a[j]-float64(k)*(v[j]-w[j]))
				x[j] += h * mid
				v[j] += h * (a[j] - float64(k)*(mid-w[j]))
			}
		}
		want := mgl32.Vec3{float32(x[0]), float32(x[1]), float32(x[2])}
		if got := frame(sys, effects.Play{}, 54, 0)[0].Position; !near(got, want, 1e-4) {
			t.Errorf("drag %v: %v, want %v", k, got, want)
		}
	}
}

func TestFloor(t *testing.T) {
	drop := func(f effects.Floor) *effects.System {
		return system(t, source(func(s *effects.Source) {
			// From 5 m under 10 m/s²: lands after one second at 10 m/s.
			s.Offset, s.Acceleration = mgl32.Vec3{0, 6, 0}, mgl32.Vec3{0, -10, 0}
			s.Duration, s.Lifetime, s.Loops, s.Floor = 1, 600, 1, &f
		}))
	}
	height := func(sys *effects.System, tick uint64) float32 {
		return frame(sys, effects.Play{}, tick, 0)[0].Position[1]
	}
	bouncy := drop(effects.Floor{Height: 1, Bounce: .5})
	for tick, want := range map[uint64]float32{0: 6, 30: 4.75, 60: 1, 90: 2.25, 120: 1, 135: 1.3125, 500: 1} {
		if got := height(bouncy, tick); math.Abs(float64(got-want)) > 1e-4 {
			t.Errorf("bounce: height %v at tick %d, want %v", got, tick, want)
		}
	}
	kill := drop(effects.Floor{Height: 1, Kill: true})
	if a, b := len(frame(kill, effects.Play{}, 59, 0)), len(frame(kill, effects.Play{}, 61, 0)); a != 1 || b != 0 {
		t.Errorf("kill: %d particles before landing and %d after, want 1 and 0", a, b)
	}
	slide := system(t, source(func(s *effects.Source) {
		s.Direction, s.Speed, s.Acceleration = mgl32.Vec3{1, 0, 0}, 2, mgl32.Vec3{0, -10, 0}
		s.Offset, s.Floor = mgl32.Vec3{0, 1.25, 0}, &effects.Floor{Friction: 1, Bounce: .5}
	}))
	// Lands after half a second, one metre along, and loses all its speed.
	if got := frame(slide, effects.Play{}, 45, 0)[0].Position; math.Abs(float64(got[0]-1)) > 1e-5 {
		t.Errorf("friction: %v, want x = 1", got)
	}
}

func TestCurves(t *testing.T) {
	sys := system(t, source(func(s *effects.Source) {
		s.Size, s.Color = mgl32.Vec2{2, 4}, mgl32.Vec4{2, 4, 8, .5}
		s.SizeOver = []effects.SizeKey{{At: .25, Scale: 1, Smooth: true}, {At: .75, Scale: 3}, {At: 1, Scale: 0}}
		s.ColorOver = []effects.ColorKey{{At: 0, Color: mgl32.Vec4{1, 1, 1, 0}}, {At: .5, Color: mgl32.Vec4{0, 1, .5, 1}}}
	}))
	for _, c := range []struct {
		tick  uint64
		size  float32
		color mgl32.Vec4
	}{
		{0, 1, mgl32.Vec4{2, 4, 8, 0}},
		{15, 1, mgl32.Vec4{1, 4, 6, .25}},
		{20, 1 + 4./27, mgl32.Vec4{2. / 3, 4, 16. / 3, 1. / 3}},
		{30, 2, mgl32.Vec4{0, 4, 4, .5}},
		{45, 3, mgl32.Vec4{0, 4, 4, .5}},
		{54, 1.2, mgl32.Vec4{0, 4, 4, .5}},
	} {
		b := frame(sys, effects.Play{}, c.tick, 0)[0]
		if !b.HalfSize.ApproxEqualThreshold(mgl32.Vec2{2, 4}.Mul(c.size), 1e-5) || !b.Color.ApproxEqualThreshold(c.color, 1e-5) {
			t.Errorf("tick %d: size %v color %v, want scale %v color %v", c.tick, b.HalfSize, b.Color, c.size, c.color)
		}
	}
}

// Births must fill each shape evenly. The share inside half the radius
// separates a uniform volume or area from one crowded at the centre.
func TestShapesAreUniform(t *testing.T) {
	const n = 40000
	for _, c := range []struct {
		name   string
		shape  effects.Shape
		inside func(p mgl32.Vec3) bool
		within func(p mgl32.Vec3) bool
		want   float64
	}{
		{"sphere", effects.Shape{Kind: effects.Sphere, Radius: 2},
			func(p mgl32.Vec3) bool { return p.Len() <= 2.0001 }, func(p mgl32.Vec3) bool { return p.Len() < 1 }, .125},
		{"shell", effects.Shape{Kind: effects.Sphere, Radius: 2, Hollow: 1},
			func(p mgl32.Vec3) bool { return math.Abs(float64(p.Len()-2)) < 1e-4 }, func(p mgl32.Vec3) bool { return p[1] > 1 }, .25},
		{"disc", effects.Shape{Kind: effects.Disc, Radius: 2},
			func(p mgl32.Vec3) bool { return p.Len() <= 2.0001 && p[1] == 0 }, func(p mgl32.Vec3) bool { return p.Len() < 1 }, .25},
		{"ring", effects.Shape{Kind: effects.Disc, Radius: 2, Hollow: .5},
			func(p mgl32.Vec3) bool { return p.Len() >= .9999 && p.Len() <= 2.0001 }, func(p mgl32.Vec3) bool { return p.Len() < 1.5 }, 1.25 / 3},
		{"box", effects.Shape{Kind: effects.Box, Half: mgl32.Vec3{1, 2, 0}},
			func(p mgl32.Vec3) bool {
				return math.Abs(float64(p[0])) <= 1 && math.Abs(float64(p[1])) <= 2 && p[2] == 0
			},
			func(p mgl32.Vec3) bool { return p[0] > .5 && p[1] < 0 }, .125},
		{"point", effects.Shape{}, func(p mgl32.Vec3) bool { return p.Len() == 0 }, func(p mgl32.Vec3) bool { return true }, 1},
	} {
		sys := system(t, source(func(s *effects.Source) { s.Shape, s.Bursts[0].Count = c.shape, n }))
		hits := 0
		var mean mgl32.Vec3
		for _, b := range frame(sys, effects.Play{ID: 3}, 0, 0) {
			if !c.inside(b.Position) {
				t.Fatalf("%s: born outside at %v", c.name, b.Position)
			}
			if c.within(b.Position) {
				hits++
			}
			mean = mean.Add(b.Position.Mul(1. / n))
		}
		if got := float64(hits) / n; math.Abs(got-c.want) > .01 {
			t.Errorf("%s: share %v, want %v", c.name, got, c.want)
		}
		if mean.Len() > .05 {
			t.Errorf("%s: centred at %v", c.name, mean)
		}
	}
}

func TestDirections(t *testing.T) {
	const n = 20000
	// One second at 1 m/s from a point: the position is the direction.
	flight := func(change func(*effects.Source)) []gfx.Billboard {
		return frame(system(t, source(func(s *effects.Source) {
			s.Bursts[0].Count, s.Speed, s.Duration, s.Lifetime = n, 1, 120, 120
			change(s)
		})), effects.Play{}, 60, 0)
	}
	for _, axis := range []mgl32.Vec3{{0, 1, 0}, {0, 0, -1}, {0, 0, 1}, {1, -2, .5}} {
		unit, inner := axis.Normalize(), 0
		for _, b := range flight(func(s *effects.Source) { s.Direction, s.Spread = axis, 1 }) {
			dot := float64(b.Position.Dot(unit))
			if math.Abs(float64(b.Position.Len()-1)) > 1e-5 || dot < math.Cos(1)-1e-5 {
				t.Fatalf("axis %v: direction %v leaves the cone", axis, b.Position)
			}
			if dot > math.Cos(.5) {
				inner++
			}
		}
		// Caps grow with 1-cos, so this is the share of a uniform cone.
		want := (1 - math.Cos(.5)) / (1 - math.Cos(1))
		if got := float64(inner) / n; math.Abs(got-want) > .015 {
			t.Errorf("axis %v: share %v in the inner cone, want %v", axis, got, want)
		}
	}
	for _, b := range flight(func(s *effects.Source) { s.Shape = effects.Shape{Kind: effects.Cone, Radius: 1e-6, Angle: .4} }) {
		if float64(b.Position[1]) < math.Cos(.4)-1e-4 {
			t.Fatalf("cone: %v opens wider than its angle", b.Position)
		}
	}
	for _, b := range flight(func(s *effects.Source) { s.Shape = effects.Shape{Kind: effects.Sphere, Radius: 1, Hollow: 1} }) {
		if math.Abs(float64(b.Position.Len()-2)) > 1e-4 {
			t.Fatalf("sphere: %v did not leave outward", b.Position)
		}
	}
}

func TestMovingPose(t *testing.T) {
	follow := func(tick float64) effects.Pose {
		return effects.Pose{Position: mgl32.Vec3{float32(tick) / 10, 0, 0}, Rotation: mgl32.QuatRotate(math.Pi/2, mgl32.Vec3{0, 0, 1})}
	}
	change := func(local bool) func(*effects.Source) {
		return func(s *effects.Source) {
			s.Direction, s.Speed, s.Local = mgl32.Vec3{1, 0, 0}, 2, local
			s.Bursts[0].At = 10
		}
	}
	play := effects.Play{Start: 100, Follow: follow}
	// Born at tick 110 where the pose was then; local X points up.
	if got := frame(system(t, source(change(false))), play, 140, 0)[0].Position; !near(got, mgl32.Vec3{11, 1, 0}, 1e-5) {
		t.Errorf("world: %v, want [11 1 0]", got)
	}
	if got := frame(system(t, source(change(true))), play, 140, 0)[0].Position; !near(got, mgl32.Vec3{14, 1, 0}, 1e-5) {
		t.Errorf("local: %v, want [14 1 0]", got)
	}
	fixed := effects.Play{Pose: effects.Pose{Position: mgl32.Vec3{0, 0, 3}, Rotation: mgl32.Quat{W: 2}}}
	if got := frame(system(t, source(change(false))), fixed, 40, 0)[0].Position; !near(got, mgl32.Vec3{1, 0, 3}, 1e-5) {
		t.Errorf("fixed: %v, want [1 0 3] with a rotation that is not normalised", got)
	}
}

func TestPlaysAndSourcesDiffer(t *testing.T) {
	wide := func(name string) effects.Source {
		return source(func(s *effects.Source) {
			s.Name, s.Shape = name, effects.Shape{Kind: effects.Box, Half: mgl32.Vec3{1, 1, 1}}
		})
	}
	sys := system(t, wide("a"), wide("b"))
	if sys.Sources() != 2 {
		t.Fatalf("%d sources, want 2", sys.Sources())
	}
	a, again, b := frame(sys, effects.Play{ID: 10}, 5, .5), frame(sys, effects.Play{ID: 10}, 5, .5), frame(sys, effects.Play{ID: 12}, 5, .5)
	if !slices.Equal(a, again) {
		t.Fatal("the same play changed")
	}
	if a[0].Emitter != 10 || a[1].Emitter != 11 || a[0].Position == a[1].Position || a[0].Position == b[0].Position {
		t.Fatalf("sources or plays repeat: %+v and %+v", a, b)
	}
	if next := frame(sys, effects.Play{ID: 10}, 65, .5); next[0].Position == a[0].Position {
		t.Fatal("the second cycle repeats the first")
	}
}

func TestNewCopiesTheEffect(t *testing.T) {
	s := source(func(s *effects.Source) {
		s.SizeOver = []effects.SizeKey{{Scale: 1}}
		s.Acceleration, s.Floor = mgl32.Vec3{0, -1, 0}, &effects.Floor{Height: -9}
	})
	sys := system(t, s)
	before := frame(sys, effects.Play{}, 59, 0)
	s.SizeOver[0].Scale, s.Bursts[0].Count, s.Floor.Height = 5, 9, 0
	if !slices.Equal(before, frame(sys, effects.Play{}, 59, 0)) {
		t.Fatal("editing the effect changed a system")
	}
}

func TestValidation(t *testing.T) {
	nan := float32(math.NaN())
	for _, c := range []struct {
		want   string
		change func(*effects.Source)
	}{
		{"name is empty", func(s *effects.Source) { s.Name = "" }},
		{"emits nothing", func(s *effects.Source) { s.Bursts = nil }},
		{"count:", func(s *effects.Source) { s.Count = -1 }},
		{"duration:", func(s *effects.Source) { s.Duration = 0 }},
		{"lifetime:", func(s *effects.Source) { s.Lifetime = 1 << 30 }},
		{"bursts[0].count:", func(s *effects.Source) { s.Bursts[0].Count = 0 }},
		{"bursts[0].at:", func(s *effects.Source) { s.Bursts[0].At = 60 }},
		{"bursts[1].at:", func(s *effects.Source) { s.Bursts = append(s.Bursts, s.Bursts[0]) }},
		{"offset.1:", func(s *effects.Source) { s.Offset[1] = nan }},
		{"speed:", func(s *effects.Source) { s.Speed = float32(math.Inf(1)) }},
		{"color.3:", func(s *effects.Source) { s.Color[3] = 2 }},
		{"vary.speed:", func(s *effects.Source) { s.Vary.Speed = 1 }},
		{"spread: needs", func(s *effects.Source) { s.Spread = 1 }},
		{"direction: too short", func(s *effects.Source) { s.Direction[0] = 1e-9 }},
		{"wind: needs drag", func(s *effects.Source) { s.Wind[0] = 1 }},
		{"shape.kind:", func(s *effects.Source) { s.Shape.Kind = "torus" }},
		{"shape.radius: not used", func(s *effects.Source) { s.Shape.Radius = 1 }},
		{"shape.half: not used", func(s *effects.Source) { s.Shape = effects.Shape{Kind: effects.Disc, Half: mgl32.Vec3{0, 1, 0}} }},
		{"shape.hollow: not used", func(s *effects.Source) { s.Shape.Hollow = 1 }},
		{"shape.angle: not used", func(s *effects.Source) { s.Shape.Angle = 1 }},
		{"floor: needs an acceleration", func(s *effects.Source) { s.Floor = &effects.Floor{} }},
		{"floor.height:", func(s *effects.Source) { s.Floor = &effects.Floor{Height: nan} }},
		{"floor.bounce:", func(s *effects.Source) { s.Floor = &effects.Floor{Bounce: 2} }},
		{"floor.friction:", func(s *effects.Source) { s.Floor = &effects.Floor{Friction: -1} }},
		{"floor: kill excludes", func(s *effects.Source) { s.Floor = &effects.Floor{Kill: true, Bounce: 1} }},
		{"floor: excludes drag", func(s *effects.Source) {
			s.Floor, s.Acceleration, s.Drag = &effects.Floor{}, mgl32.Vec3{0, -1, 0}, 1
		}},
		{"size_over[0].scale:", func(s *effects.Source) { s.SizeOver = []effects.SizeKey{{Scale: nan}} }},
		{"size_over[1].at:", func(s *effects.Source) { s.SizeOver = []effects.SizeKey{{At: .5}, {At: .5}} }},
		{"color_over[0].at:", func(s *effects.Source) { s.ColorOver = []effects.ColorKey{{At: 2}} }},
		{"color_over[0].color:", func(s *effects.Source) { s.ColorOver = []effects.ColorKey{{Color: mgl32.Vec4{0, 0, 0, 2}}} }},
		{"over the budget", func(s *effects.Source) { s.Count = 1000 }},
	} {
		_, err := effects.New(effects.Effect{Name: "fx", Budget: 100, Sources: []effects.Source{source(c.change)}})
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), `effect "fx"`) {
			t.Errorf("error %v, want one about %q", err, c.want)
		}
	}
	ok := source(nil)
	for want, e := range map[string]effects.Effect{
		"name is empty":    {Sources: []effects.Source{ok}},
		"0 sources":        {Name: "fx"},
		"budget -1":        {Name: "fx", Budget: -1, Sources: []effects.Source{ok}},
		"name is used twi": {Name: "fx", Sources: []effects.Source{ok, ok}},
	} {
		if _, err := effects.New(e); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v, want one about %q", err, want)
		}
	}
}

func TestPresetsSaveAndLoad(t *testing.T) {
	for _, name := range effects.Presets() {
		e, err := effects.Preset(name)
		if err != nil {
			t.Fatal(err)
		}
		data, err := e.Save()
		if err != nil {
			t.Fatal(err)
		}
		back, err := effects.Load(data)
		if err != nil || !reflect.DeepEqual(e, back) {
			t.Fatalf("%s: loaded %+v, %v, want %+v", name, back, err, e)
		}
		sys, err := effects.New(e)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(frame(sys, effects.Play{}, 0, 0)); n == 0 || n > sys.Peak() {
			t.Errorf("%s: starts with %d particles, want 1 to %d", name, n, sys.Peak())
		}
	}
	if _, err := effects.Preset("lava"); err == nil {
		t.Error("an unknown preset was accepted")
	}
	if _, err := (effects.Effect{}).Save(); err == nil {
		t.Error("an invalid effect was saved")
	}
}

func TestLoadIsStrict(t *testing.T) {
	const good = `{"name":"fx","sources":[{"name":"s","count":1,"duration":60,"lifetime":60,"size":[1,1],"color":[1,1,1,1]}]}`
	if _, err := effects.Load([]byte(good)); err != nil {
		t.Fatal(err)
	}
	for _, r := range [][2]string{
		{`"count"`, `"cuont"`}, {`"size":[1,1]`, `"size":[1]`}, {`"size":[1,1]`, `"size":[1,1,1]`},
		{`"count":1`, `"count":1,"count":2`}, {`"lifetime":60`, `"lifetime":-1`}, {`"lifetime":60`, `"lifetime":0`}, {`}]}`, `}]} {}`},
	} {
		if bad := strings.Replace(good, r[0], r[1], 1); bad == good {
			t.Fatalf("%q is not in the document", r[0])
		} else if _, err := effects.Load([]byte(bad)); err == nil {
			t.Errorf("loaded %s", bad)
		}
	}
}

// random returns a valid source built from a seed.
func random(r *rand.Rand, name string) effects.Source {
	f := func(limit float32) float32 { return r.Float32() * limit }
	v := func(limit float32) mgl32.Vec3 {
		return mgl32.Vec3{f(2*limit) - limit, f(2*limit) - limit, f(2*limit) - limit}
	}
	s := effects.Source{
		Name: name, Count: r.IntN(30), Bursts: []effects.Burst{{At: r.Uint32N(5), Count: 1 + r.IntN(9)}},
		Duration: 5 + r.Uint32N(90), Pause: r.Uint32N(30), Loops: r.Uint32N(4), Prewarm: r.Uint32N(90),
		Local: r.IntN(2) == 0, Offset: v(5), Speed: f(9), Acceleration: v(9), Lifetime: 1 + r.Uint32N(150),
		Size: mgl32.Vec2{f(1), f(1)}, Color: mgl32.Vec4{f(1), f(1), f(1), f(1)},
		Vary: effects.Vary{Lifetime: f(.9), Speed: f(.9), Size: f(.9), Brightness: f(.9)},
	}
	s.Shape = []effects.Shape{
		{}, {Kind: effects.Sphere, Radius: f(3), Hollow: f(1)}, {Kind: effects.Box, Half: mgl32.Vec3{f(3), f(3), f(3)}},
		{Kind: effects.Disc, Radius: f(3), Hollow: f(1)}, {Kind: effects.Cone, Radius: f(3), Hollow: f(1), Angle: f(1.5)},
	}[r.IntN(5)]
	if r.IntN(2) == 0 {
		s.Direction, s.Spread = v(1), f(math.Pi)
	}
	if r.IntN(2) == 0 {
		s.SizeOver = []effects.SizeKey{{At: f(.5), Scale: f(3), Smooth: true}, {At: .6 + f(.4), Scale: f(3)}}
	}
	if r.IntN(3) == 0 {
		s.Acceleration = mgl32.Vec3{0, -.1 - f(20), 0}
		s.Floor = &effects.Floor{Height: f(10) - 5, Bounce: f(1), Friction: f(1)}
		if r.IntN(2) == 0 {
			s.Floor = &effects.Floor{Height: f(10) - 5, Kill: true}
		}
		return s
	}
	s.Drag, s.Wind, s.Wobble = f(5)+.001, v(6), effects.Wobble{Amplitude: mgl32.Vec3{f(1), f(1), f(1)}, Frequency: f(3)}
	return s
}

func FuzzBoundsHoldEveryParticle(f *testing.F) {
	for i := range uint64(400) {
		f.Add(i)
	}
	f.Fuzz(func(t *testing.T, seed uint64) {
		r := rand.New(rand.NewPCG(seed, 1))
		sys := system(t, random(r, "a"), random(r, "b"))
		pose := effects.Pose{
			Position: mgl32.Vec3{r.Float32() * 100, r.Float32() * 100, r.Float32() * 100},
			Rotation: mgl32.Quat{W: r.Float32(), V: mgl32.Vec3{r.Float32(), r.Float32(), r.Float32()}},
		}
		lo, hi := sys.Bounds(pose)
		play := effects.Play{ID: uint32(seed), Start: 50, Pose: pose}
		for range 20 {
			tick, alpha := 50+r.Uint64N(400), r.Float32()
			all := frame(sys, play, tick, alpha)
			if len(all) > sys.Peak() {
				t.Fatalf("tick %d: %d particles, over the peak of %d", tick, len(all), sys.Peak())
			}
			for _, b := range all {
				size := b.HalfSize.Len()
				for j := range 3 {
					if !(b.Position[j]-size >= lo[j] && b.Position[j]+size <= hi[j]) {
						t.Fatalf("tick %d: %+v leaves the box %v to %v", tick, b, lo, hi)
					}
				}
			}
		}
	})
}

func TestAppendDoesNotAllocate(t *testing.T) {
	sys := heavy(t, 1000)
	p := gfx.FramePacket{Billboards: make([]gfx.Billboard, 0, sys.Peak())}
	play := effects.Play{Follow: func(tick float64) effects.Pose { return effects.Pose{Position: mgl32.Vec3{float32(tick)}} }}
	if n := testing.AllocsPerRun(20, func() {
		p.Billboards = p.Billboards[:0]
		sys.Append(&p, play, 500, .5)
	}); n != 0 || len(p.Billboards) == 0 {
		t.Fatalf("%v allocations for %d particles, want 0", n, len(p.Billboards))
	}
}

func heavy(t testing.TB, live int) *effects.System {
	return system(t, source(func(s *effects.Source) {
		s.Bursts, s.Count, s.Duration, s.Lifetime = nil, live, 60, 60
		s.Shape = effects.Shape{Kind: effects.Sphere, Radius: 1}
		s.Direction, s.Spread, s.Speed, s.Drag = mgl32.Vec3{0, 1, 0}, .5, 3, 1
		s.Wobble = effects.Wobble{Amplitude: mgl32.Vec3{1, 1, 1}, Frequency: 1}
		s.SizeOver = []effects.SizeKey{{Scale: 0}, {At: 1, Scale: 1}}
		s.ColorOver = []effects.ColorKey{{}, {At: 1, Color: mgl32.Vec4{1, 1, 1, 1}}}
	}))
}

func BenchmarkAppend10000(b *testing.B) {
	sys := heavy(b, 10000)
	p := gfx.FramePacket{Billboards: make([]gfx.Billboard, 0, sys.Peak())}
	b.ReportAllocs()
	for b.Loop() {
		p.Billboards = p.Billboards[:0]
		sys.Append(&p, effects.Play{}, 5000, .5)
	}
}

func TestParticleMotionIdentity(t *testing.T) {
	sys := system(t, source(func(s *effects.Source) { s.Bursts[0].Count = 12 }))
	play := effects.Play{ID: 11}
	a := frame(sys, play, 0, 0)
	later := frame(sys, play, 15, .25)
	play.ID++
	second := frame(sys, play, 0, 0)
	if len(a) != 12 || len(later) != len(a) || len(second) != len(a) {
		t.Fatal("missing particles")
	}
	seen := map[uint64]bool{}
	for i, b := range a {
		if b.MotionID != later[i].MotionID || b.Seconds >= later[i].Seconds {
			t.Fatal("lost identity over time", i)
		}
		for _, id := range []uint64{b.MotionID, second[i].MotionID} {
			if id == 0 || seen[id] {
				t.Fatal("missing or shared ID", i, id)
			}
			seen[id] = true
		}
	}
}
