package render

import (
	"reflect"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

// touch changes the first number it finds in v.
func touch(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		return true
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() && touch(v.Field(i)) {
				return true
			}
		}
	case reflect.Array:
		return touch(v.Index(0))
	case reflect.Float32, reflect.Float64:
		v.SetFloat(3)
		return true
	case reflect.Uint8, reflect.Uint32, reflect.Uint64:
		v.SetUint(3)
		return true
	}
	return false
}

// A scene keeps every part of a packet, and a new array wakes the renderer.
func TestSceneKeepsPacket(t *testing.T) {
	for i := range reflect.TypeFor[gfx.FramePacket]().NumField() {
		name := reflect.TypeFor[gfx.FramePacket]().Field(i).Name
		var p gfx.FramePacket
		s := NewScene(&p)
		before := s.version
		field := reflect.ValueOf(&p).Elem().Field(i)
		if !touch(field) {
			t.Fatalf("%s holds nothing to change", name)
		}
		s.Replace(&p)
		if got := reflect.ValueOf(&s.packet).Elem().Field(i); !reflect.DeepEqual(got.Interface(), field.Interface()) {
			t.Errorf("the scene lost %s", name)
		}
		if name != "Views" && field.Kind() == reflect.Slice && s.version == before {
			t.Errorf("a change of %s does not redraw", name)
		}
	}
}

// The plants bend and swing back while nothing else moves, and then the
// window sleeps.
func TestGrassWakes(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{RedrawOnChange: true, GrassGrid: 128})
	defer closeAll(t, r, d)
	p := scenePacket(t, r, 8)
	p.Grass = gfx.GrassField{Size: 12.8}
	var pk gfx.Packets
	drawn := 0
	run := func(seconds float64, move float32) {
		t.Helper()
		drawn = 0
		for range int(seconds * 60) {
			p.Grass.Seconds += 1. / 60
			if len(p.GrassPushers) > 0 {
				p.GrassPushers = []gfx.GrassPusher{{ID: 1, At: p.GrassPushers[0].At.Add(mgl32.Vec3{move}), Radius: .3}}
			}
			*pk.Back() = *p
			pk.Publish()
			if !r.NeedsFrame(&pk) {
				continue
			}
			q, _ := pk.Front()
			if _, err := r.drawScene(r.publishedScene(&pk, q), q); err != nil {
				t.Fatal(err)
			}
			drawn++
		}
	}
	p.GrassPushers = []gfx.GrassPusher{{ID: 1, At: mgl32.Vec3{-1}, Radius: .3}}
	run(1, 1./60)
	if drawn != 60 {
		t.Errorf("%d of 60 frames show the walk", drawn)
	}
	run(30, 0)
	if drawn > 1200 || len(r.grass.active) == 0 {
		t.Errorf("beside a body at rest %d frames were drawn, and %d plants lean", drawn, len(r.grass.active))
	}
	run(30, 0)
	if drawn != 0 {
		t.Errorf("a body at rest costs %d frames", drawn)
	}
	// After the long rest they swing back from where they are.
	p.GrassPushers = nil
	run(.05, 0)
	if drawn != 3 || len(r.grass.active) == 0 {
		t.Errorf("the freed plants jumped up: %d frames, %d lean", drawn, len(r.grass.active))
	}
	run(30, 0)
	if len(r.grass.active) != 0 || drawn == 0 {
		t.Errorf("%d plants stay bent after %d frames", len(r.grass.active), drawn)
	}
	if run(1, 0); drawn != 0 {
		t.Errorf("plants at rest cost %d frames", drawn)
	}
}

func TestSceneDrawsGrass(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, d)
	p := scenePacket(t, r, 8)
	p.Grass = gfx.GrassField{Size: 20}
	p.GrassPushers = []gfx.GrassPusher{{ID: 1, Radius: .5}}
	if _, err := r.RenderScene(NewScene(p)); err != nil || len(r.grass.active) == 0 {
		t.Errorf("the plants of a retained scene do not bend, %v", err)
	}
}

// A window that only draws changes shows a new track, and each step of the
// snow that covers it. It sleeps between the steps and when the track is gone.
func TestTrailsWake(t *testing.T) {
	s := newStage(t, 64, 64, Config{TrailGrid: 512, DisableRayTracing: true, RedrawOnChange: true})
	needsCompute(t, s.r)
	var pk gfx.Packets
	run := func(seconds float64) (drawn int) {
		t.Helper()
		for range int(seconds * 60) {
			s.p.Trails.Seconds += 1. / 60
			*pk.Back() = *s.p
			pk.Publish()
			if !s.r.NeedsFrame(&pk) {
				continue
			}
			q, _ := pk.Front()
			if _, err := s.r.drawScene(s.r.publishedScene(&pk, q), q); err != nil {
				t.Fatal(err)
			}
			drawn++
		}
		return
	}
	s.p.Trails = gfx.TrailField{Size: 12}
	run(1)
	if n := run(100); n != 0 {
		t.Errorf("ground without tracks costs %d frames", n)
	}
	s.p.TrailStamps = []gfx.TrailStamp{{Serial: 1, Half: mgl32.Vec2{.3}, Depth: .1, Wall: 1}}
	if n := run(100); n != 1 {
		t.Errorf("a new track is drawn %d times", n)
	}
	// The hundred seconds before the snow began take nothing from the track.
	s.p.Trails.Fill = .01
	n := run(4)
	if h, _ := trailMap(t, s.r)(0, 0); n < 14 || n > 20 || h < -.07 || h > -.05 {
		t.Errorf("after 4 s of snow the track is %v deep, in %d frames", h, n)
	}
	run(20)
	if h, _ := trailMap(t, s.r)(0, 0); h != 0 {
		t.Errorf("the track stays %v deep", h)
	}
	if n := run(5); n != 0 {
		t.Errorf("snow without tracks costs %d frames", n)
	}
}
