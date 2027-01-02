package render

import (
	"reflect"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// The wall blocks the flash while moonlight continues to light the floor.
func TestStrikeLight(t *testing.T) {
	s := newStage(t, 64, 64, Config{AntiAliasing: AAOff, DisableRayTracing: true})
	s.p.Environment.Intensity = 1e-6
	mat, err := s.r.CreateMaterial(&gfx.MaterialDesc{Label: "floor", Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: 1}})
	if err != nil {
		t.Fatal(err)
	}
	mesh := s.mesh(shapes.CubeMesh())
	s.p.Instances = []gfx.Instance{{Mesh: mesh, Material: mat, Color: mgl32.Vec4{1, 1, 1, 1}, Transform: placed(mgl32.Vec3{0, -.5, 0}, mgl32.Vec3{200, 1, 200})},
		{Mesh: mesh, Material: mat, Color: mgl32.Vec4{1, 1, 1, 1}, Transform: placed(mgl32.Vec3{0, 5, -12}, mgl32.Vec3{20, 10, 1})}}
	s.look(mgl32.Vec3{0, 8, -8}, mgl32.Vec3{0, 0, -8.5})
	moon := gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{.05, 0, 0}}
	s.p.Moon = moon
	s.p.Strikes = []weather.Strike{{From: mgl32.Vec3{0, 900, -900}, To: mgl32.Vec3{0, 0, -700}, Seed: 3, Age: -.4}}
	at := func(age float32) *mgl32.Vec3 {
		s.p.Strikes[0].Age = age
		s.draw()
		if s.p.Moon != moon || len(s.p.Lights) != 0 {
			t.Fatal("the packet's moon is not given back")
		}
		c := s.middle()
		return &c
	}
	before := *at(-.4)
	if before[0] < .02 || before[2] > .01 {
		t.Errorf("before the strike the floor is %v", before)
	}
	// The wall stands between the floor and the strike.
	if behind := *at(weather.StrikeLeader); behind[2] > .05 || behind[0] < .95*before[0] {
		t.Errorf("behind a wall the flash leaves %v", behind)
	}
	s.p.Instances = s.p.Instances[:1]
	if open := *at(weather.StrikeLeader); open[2] < .5 {
		t.Errorf("the flash leaves %v", open)
	}
	if after := *at(5); after.Sub(before).Len() > .01 {
		t.Errorf("after the strike the floor is %v, before %v", after, before)
	}
	// Look at the bolt.
	s.look(mgl32.Vec3{0, 300, 1000}, mgl32.Vec3{0, 300, 0})
	shines := func() (n int) {
		for _, c := range s.hdr() {
			if c[2] > .5 {
				n++
			}
		}
		return n
	}
	at(weather.StrikeLeader)
	if n := shines(); n < 15 || n > 500 {
		t.Errorf("%d pixels of the bolt shine", n)
	}
	s.p.Strikes[0].NoBolt = true
	at(weather.StrikeLeader)
	if n := shines(); n != 0 {
		t.Errorf("%d pixels shine without a bolt", n)
	}
}

func TestMoonStrike(t *testing.T) {
	sideBySide(t)
	for _, paged := range []bool{false, true} {
		s := newLightStage(t, paged)
		s.add(0, 0, 0, 8, 8)
		s.add(0, 1.5, 0, 1, 1)
		s.p.Moon = gfx.DirectionalLight{Direction: mgl32.Vec3{1.3, -1, 0}, Color: mgl32.Vec3{0, 0, 1}, Shadows: true, Angle: -1}
		s.p.Strikes = []weather.Strike{{From: mgl32.Vec3{13, 12, 0}, To: mgl32.Vec3{13, 8, 0}, NoBolt: true, Age: -.1, Power: .5, Color: mgl32.Vec3{1, 0, 0}}}
		before := s.draw(t)
		s.p.Strikes[0].Age = weather.StrikeLeader
		at := s.draw(t)
		s.p.Strikes[0].Age = 2
		after := s.draw(t)
		t.Logf("paged %v, before %v/%v during %v/%v and open %v, after %v/%v", paged, before(16, 32), before(48, 32), at(16, 32), at(48, 32), at(32, 12), after(16, 32), after(48, 32))
		wantHue(t, "moon alone under lightning shadow", at(16, 32), false, false, true)
		wantHue(t, "flash in moon shadow", at(48, 32), true, false, false)
		wantHue(t, "both", at(32, 12), true, false, true)
		for _, x := range []int{16, 48} {
			if before(x, 32) != after(x, 32) || before(x, 32)[2] != at(x, 32)[2] {
				t.Error("strike disturbed lunar shadow")
			}
		}
	}
}

func TestBoltShape(t *testing.T) {
	from, to := mgl32.Vec3{0, 1000, 0}, mgl32.Vec3{100, 0, 50}
	shapes := map[int]bool{}
	for seed := range uint32(30) {
		var a, b boltShape
		a.shape(from, to, seed)
		b.shape(from, to, seed)
		if !reflect.DeepEqual(a.pieces, b.pieces) {
			t.Fatal("one seed gives two shapes")
		}
		if a.pieces[0].a != from || a.pieces[boltTrunk-1].b != to {
			t.Errorf("the trunk goes from %v to %v", a.pieces[0].a, a.pieces[boltTrunk-1].b)
		}
		if n := len(a.pieces); n <= boltTrunk || n > 2048 {
			t.Errorf("seed %d has %d pieces", seed, n)
		}
		for i, p := range a.pieces {
			if !finite(p.a[:]...) || !finite(p.b[:]...) || p.thick <= 0 || p.thick > 1 || p.reach < 0 || p.reach > 1.5 {
				t.Fatalf("piece %d: %+v", i, p)
			}
		}
		shapes[len(a.pieces)] = true
	}
	if len(shapes) < 5 {
		t.Error("all bolts have the same branches")
	}
}

// Clouds glow around a strike, at once and not after some frames.
func TestStrikeInClouds(t *testing.T) {
	s := cloudStage(t)
	s.p.Sun = gfx.DirectionalLight{}
	s.p.Environment.Intensity = .02
	s.p.Views[0].Lens.Cut = false
	s.look(mgl32.Vec3{9000, 2, 0}, mgl32.Vec3{9000, 1000, 1})
	strike := weather.Strike{From: mgl32.Vec3{9000, 1500, 0}, To: mgl32.Vec3{9100, 1700, 0}, NoBolt: true, Age: -.5}
	s.p.Strikes = []weather.Strike{strike}
	for range 20 {
		s.draw()
	}
	dark := s.middle()
	s.p.Strikes[0].Age = weather.StrikeLeader + .005
	s.draw()
	s.draw()
	bright := s.middle()
	if bright[2] < 5*dark[2] || bright[2] < .2 {
		t.Errorf("a flash takes the cloud from %v to %v", dark, bright)
	}
	s.p.Strikes = nil
	for range 3 {
		s.draw()
	}
	if c := s.middle(); c[2] > .25*bright[2] {
		t.Errorf("three frames after the end the cloud is still %v", c)
	}
}
