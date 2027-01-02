package surfaces

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"math"
	"testing"
)

func TestLeafCycle(t *testing.T) {
	var packet gfx.FramePacket
	var releases int
	level := float32(.4)
	for seed := range 64 {
		x := float32(2*(seed%2)-1) * 3
		p := Plant{Rest: gfx.Instance{Transform: mgl32.Translate3D(x, 2, 3), MotionID: uint64(seed + 1), Color: mgl32.Vec4{.3, .7, .3, 1}}, Seed: uint32(seed)}
		p.Bend.Lean = mgl32.Vec2{.3, .2}
		l := LeafCycle{SecondsPerYear: 100, Wind: mgl32.Vec2{.25, -.1}, Ground: func(x, z float32) (float32, mgl32.Vec3, bool) {
			if x > 0 {
				return level, mgl32.Vec3{0, 1, 0}, true
			}
			return .12 + .04*z, mgl32.Vec3{0, 1, -.04}, false
		}}
		drop := p.DropYear(4)
		see := func(at float64, phase LeafPhase) gfx.Instance {
			packet.Instances = packet.Instances[:0]
			got, first := l.Append(&packet, &p, at, .6)
			if first {
				releases++
			}
			if len(packet.Instances) != 1 || got != phase || packet.Instances[0].MotionID != p.Rest.MotionID {
				t.Fatalf("seed %d time %v got %d phase %d", seed, at, len(packet.Instances), got)
			}
			return packet.Instances[0]
		}
		before := see(math.Nextafter(drop, 0), LeafAttached)
		release := see(drop, LeafAirborne)
		if release.Transform != before.Transform || release.Color != before.Color {
			t.Fatal("popped at release")
		}
		mid := see(drop+.005, LeafAirborne)
		if mid.Transform[13] >= 2 {
			t.Fatal("leaf did not descend")
		}
		p.Rest.Transform[12] += 35
		mode := LeafGrounded
		if x > 0 {
			mode = LeafFloating
		}
		landed := see(drop+.04, mode)
		y, n, _ := l.Ground(landed.Transform[12], landed.Transform[14])
		if landed.Transform[13] != y || mgl32.Abs(landed.Transform.Col(1).Vec3().Normalize().Dot(n.Normalize())) < .9999 {
			t.Fatal("incorrect contact")
		}
		if x > 0 {
			level += .01
			if see(drop+.05, mode).Transform[13] != level {
				t.Fatal("did not follow water")
			}
		}
		if recovered := see(drop+.005, LeafAirborne); recovered.Transform != mid.Transform {
			t.Fatal("scrub changed trajectory")
		}
		see(drop-.02, LeafAttached)
		see(drop, LeafAirborne)
		see(5.3, LeafAttached)
	}
	if releases != 64 {
		t.Fatalf("got %d releases for 64 plants", releases)
	}
	t.Logf("%d releases, 32 terrain and 32 water landings", releases)
}
