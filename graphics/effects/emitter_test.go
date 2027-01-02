package effects_test

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/effects"
)

func ExampleEmitter_Append() {
	steam := effects.Emitter{
		Count: 32, Lifetime: 120,
		Velocity: mgl32.Vec3{0, 2, 0}, Jitter: mgl32.Vec3{.1, 0, .1},
		Start: mgl32.Vec2{.05, .05}, End: mgl32.Vec2{.4, .4},
		Color: mgl32.Vec4{1, 1, 1, .25},
	}
	var frame gfx.FramePacket
	steam.Append(&frame, 60, 0)
	first := frame.Billboards[0]
	fmt.Println(len(frame.Billboards), first.Position.Y(), first.Color.W())
	// Output: 32 2 0.25
}

func TestDisabledEmitterPreservesFrame(t *testing.T) {
	for _, e := range []effects.Emitter{
		{Count: 1, Lifetime: 0},
		{Count: 0, Lifetime: 60},
		{Count: -1, Lifetime: 60},
	} {
		existing := gfx.Billboard{Emitter: 4}
		p := gfx.FramePacket{Billboards: []gfx.Billboard{existing}}
		e.Append(&p, 3, .5)
		if len(p.Billboards) != 1 || p.Billboards[0] != existing {
			t.Fatalf("disabled emitter %+v changed frame", e)
		}
	}
}

func TestMotionSizeAndFade(t *testing.T) {
	// The first particle of emitter zero is born at tick zero.
	e := effects.Emitter{
		Count: 1, Lifetime: 30, Layer: -3,
		Origin: mgl32.Vec3{0, 1, -2}, Velocity: mgl32.Vec3{8, 2, -4},
		Acceleration: mgl32.Vec3{0, -16, 8},
		Start:        mgl32.Vec2{.25, .125}, End: mgl32.Vec2{1.25, .625},
		Color: mgl32.Vec4{1.5, .5, .25, .5},
	}
	var p gfx.FramePacket
	e.Append(&p, 0, 0)
	e.Append(&p, 7, .5) // A quarter of a lifetime, or 1/8 second.
	e.Append(&p, 15, 0)
	e.Append(&p, 30, 0)
	center := mgl32.Vec3{2, 1, -2.75}
	birth := gfx.Billboard{
		Layer: -3, Center: center, Position: e.Origin,
		HalfSize: e.Start, Color: mgl32.Vec4{1.5, .5, .25, 0},
	}
	want := []gfx.Billboard{
		birth,
		{Layer: -3, Center: center, Position: mgl32.Vec3{1, 1.125, -2.4375},
			HalfSize: mgl32.Vec2{.5, .25}, Color: mgl32.Vec4{1.5, .5, .25, .375}},
		{Layer: -3, Center: center, Position: center, HalfSize: mgl32.Vec2{.75, .375}, Color: e.Color},
		birth,
	}
	if !slices.Equal(p.Billboards, want) {
		t.Fatalf("trajectory = %+v, want %+v", p.Billboards, want)
	}
}

func TestSeededSpreadAndJitter(t *testing.T) {
	e := effects.Emitter{
		ID: 8, Count: 3, Lifetime: 151,
		Spread: mgl32.Vec3{1, 2, 3}, Velocity: mgl32.Vec3{2, 0, 1},
		Jitter: mgl32.Vec3{.5, .25, .125},
	}
	// Reference positions lock the particle sequence used by existing scenes.
	want := []mgl32.Vec3{
		{2.6837463, .45051882, -.016642451},
		{3.4027488, -.051028997, .6072904},
		{3.939204, 1.6251577, 1.4967092},
	}
	var p gfx.FramePacket
	e.Append(&p, 21, 0)
	if len(p.Billboards) != len(want) {
		t.Fatalf("got %d particles, want %d", len(p.Billboards), len(want))
	}
	for i, b := range p.Billboards {
		if b.Emitter != e.ID || !b.Position.ApproxEqualThreshold(want[i], 1e-6) {
			t.Fatalf("particle %d = %+v, want emitter %d at %v", i, b, e.ID, want[i])
		}
	}
}

func TestReplayAndTickWrap(t *testing.T) {
	e := effects.Emitter{
		ID: math.MaxUint32, Count: 20, Lifetime: 51,
		Spread: mgl32.Vec3{.13, .02, .08}, Velocity: mgl32.Vec3{0, -.3, 0},
		Acceleration: mgl32.Vec3{0, -9.8, 0}, Color: mgl32.Vec4{.63, .88, 1, .75},
	}
	var p gfx.FramePacket
	e.Append(&p, 42, .5)
	e.Append(&p, math.MaxUint64, .5)
	e.Append(&p, 42, .5)
	e.Append(&p, math.MaxUint64%uint64(e.Lifetime), .5)
	if len(p.Billboards) != 4*e.Count || !slices.Equal(p.Billboards[:2*e.Count], p.Billboards[2*e.Count:]) {
		t.Fatal("seeking or wrapping the simulation clock changed particle output")
	}
}
