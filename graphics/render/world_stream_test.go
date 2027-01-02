package render

import (
	"bytes"
	"errors"
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

type travelSource struct {
	loads map[WorldKey]int
	data  func(WorldKey) []gfx.Instance
	wait  bool
}

func (s *travelSource) Acquire(k WorldKey) ([]gfx.Instance, bool, error) {
	s.loads[k]++
	if s.wait && (s.loads[k] == 1 || k.X == -1) {
		return nil, false, nil
	}
	return s.data(k), true, nil
}
func (s *travelSource) Release(k WorldKey) { delete(s.loads, k) }

func TestWorldStreamLayers(t *testing.T) {
	r, dev := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, dev)
	src := &travelSource{map[WorldKey]int{}, func(WorldKey) []gfx.Instance { return nil }, true}
	w, err := r.NewWorldStream(WorldStreamConfig{Size: 16, Lookahead: 1, Capacity: 16, Polls: 1}, src)
	if err != nil {
		t.Fatal(err)
	}
	f := []WorldFocus{{Position: [3]float64{-1, 0, 0}, Velocity: [3]float64{40, 0, 20}}, {Position: [3]float64{128, 0, 32}}}
	for range 30 {
		st, err := w.Update(f, 3)
		if err != nil || st.Polled > 1 {
			t.Fatal(st, err)
		}
	}
	if len(src.loads) != 12 || src.loads[WorldKey{8, 2, 1}] != 2 || src.loads[WorldKey{1, 1, 0}] != 2 {
		t.Fatal("starved loads", src.loads)
	}
	if st, err := w.Update(f, 1); err != nil || st.Evicted != 6 || st.Resident != 5 {
		t.Fatal(st, err)
	}
	w.Invalidate(WorldKey{1, 1, 0})
	if _, err = w.Update(f, 1); err != nil || src.loads[WorldKey{1, 1, 0}] != 1 {
		t.Fatal(src.loads, err)
	}
	f[0].Position[0] = math.NaN()
	if _, err = w.Update(f, 1); err == nil || len(src.loads) != 6 {
		t.Fatal("invalid update evicted data")
	}
	w.Close()
	if len(src.loads) != 0 {
		t.Fatal("leaked cell requests")
	}
}

type damagedCells struct {
	loads map[WorldKey]int
	bad   map[WorldKey]bool
}

func (s *damagedCells) Acquire(k WorldKey) ([]gfx.Instance, bool, error) {
	s.loads[k]++
	if s.bad[k] {
		return nil, false, errors.New("damaged cell")
	}
	return nil, true, nil
}
func (s *damagedCells) Release(WorldKey) {}

// Cells that never load are tried again, but hold no other cell back.
func TestWorldStreamDamagedCells(t *testing.T) {
	for _, polls := range []int{1, 2, 64} {
		r, dev := newRenderer(t, null.Config{}, Config{})
		src := &damagedCells{map[WorldKey]int{}, map[WorldKey]bool{{}: true, {X: 1}: true, {Z: 1}: true}}
		w, err := r.NewWorldStream(WorldStreamConfig{Size: 16, Capacity: 64, Polls: polls}, src)
		if err != nil {
			t.Fatal(err)
		}
		f := []WorldFocus{{Position: [3]float64{1, 0, 1}, Radius: 2}}
		var st WorldStreamStats
		for range 40 {
			st, err = w.Update(f, 1)
		}
		if err == nil || st.Resident != 22 || st.Pending != 3 || st.Requested != 25 || st.Polled != min(polls, 3) {
			t.Errorf("polls %d: %+v %v", polls, st, err)
		}
		for k := range src.bad {
			if src.loads[k] < 2 {
				t.Errorf("polls %d: cell %v was not tried again", polls, k)
			}
		}
		// A repaired cell loads at once when the game says so.
		clear(src.bad)
		w.Invalidate(WorldKey{})
		before := src.loads[WorldKey{}]
		if _, err := w.Update(f, 1); err != nil || src.loads[WorldKey{}] != before+1 {
			t.Errorf("polls %d: the repaired cell waits: %v", polls, err)
		}
		if _, err := w.Update(nil, 1); err != nil || len(w.attempted) != 0 {
			t.Errorf("polls %d: %d cells left behind: %v", polls, len(w.attempted), err)
		}
		w.Close()
		closeAll(t, r, dev)
	}
}

// A far box is lit and mirrored like the parts it stands for, so only parts
// alike in that share one.
func TestWorldStreamProxyFlags(t *testing.T) {
	r, dev := newRenderer(t, null.Config{}, Config{DisableRayTracing: true})
	defer closeAll(t, r, dev)
	mesh, err := r.CreateMesh(cube())
	if err != nil {
		t.Fatal(err)
	}
	var items []gfx.Instance
	for i, flags := range []gfx.Instance{{Channels: 2, ReflectInWater: true}, {Channels: 2}, {Channels: 4}} {
		for j := range 2 {
			flags.Mesh, flags.Color, flags.Transform = mesh, mgl32.Vec4{1, 1, 1, 1}, mgl32.Translate3D(float32(i+1), float32(j), 2)
			items = append(items, flags)
		}
	}
	src := &travelSource{loads: map[WorldKey]int{}, data: func(WorldKey) []gfx.Instance { return items }}
	w, err := r.NewWorldStream(WorldStreamConfig{Size: 16, Capacity: 4, Polls: 4, Proxy: mesh, Near: 20, Far: 30, GroupSize: 8}, src)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if _, err := w.Update([]WorldFocus{{Position: [3]float64{1, 0, 1}}}, 1); err != nil {
		t.Fatal(err)
	}
	p := packet(nil, 0)
	p.Views[0].View = mgl32.Ident4()
	if _, err := w.Append(p, [3]float64{2, 0, 60}, nil); err != nil {
		t.Fatal(err)
	}
	if len(p.Instances) != 3 {
		t.Fatalf("%d boxes, want 3", len(p.Instances))
	}
	for i, in := range p.Instances {
		if want := items[2*i]; in.Channels != want.Channels || in.ReflectInWater != want.ReflectInWater {
			t.Errorf("box %d: channels %d water %v, want %d %v", i, in.Channels, in.ReflectInWater, want.Channels, want.ReflectInWater)
		}
	}
}

func TestVulkanWorldTravel(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	s := newStage(t, 128, 96, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true, DisableRayTracing: true, VirtualSunShadows: true})
	cube := s.mesh(shapes.CubeMesh())
	tree := s.mesh(shapes.SphereMesh(8, 10))
	const base = 1 << 34
	p := s.p
	p.Sun = gfx.DirectionalLight{Color: mgl32.Vec3{1, 1, 1}, Direction: mgl32.Vec3{.3, -1, -.6}, Shadows: true, Ambient: .2}
	colors := [3]mgl32.Vec4{{1, .05, .03, 1}, {.08, .32, .9, 1}, {.09, .82, .13, 1}}
	src := &travelSource{loads: map[WorldKey]int{}}
	src.data = func(k WorldKey) []gfx.Instance {
		if k.X != base/16 {
			return nil
		}
		zone := 0
		if k.Z < 0 {
			zone = 1
		}
		if k.Z < -4 {
			zone = 2
		}
		instance := func(mesh gfx.MeshID, x, y, z, w, h, d float32) gfx.Instance {
			return gfx.Instance{Mesh: mesh, Color: colors[zone], Transform: mgl32.Translate3D(x, y, z).Mul4(mgl32.Scale3D(w, h, d))}
		}
		out := []gfx.Instance{instance(cube, 8, -.25, 8, 8, .25, 8)}
		for _, x := range []float32{3, 13} {
			for i := range 4 {
				z := float32(i*4 + 2)
				switch zone {
				case 0:
					out = append(out, instance(cube, x, 1.5, z, .25, 1.5, 2))
				case 1:
					h := float32(2 + i%3)
					out = append(out, instance(cube, x, h, z, 1.9, h, 1.65))
				case 2:
					out = append(out, instance(cube, x, 1, z, .18, 1, .18), instance(tree, x, 2.4, z, 1.4, 1.65, 1.4))
				}
			}
		}
		return out
	}
	w, err := s.r.NewWorldStream(WorldStreamConfig{Size: 16, Lookahead: 1, Capacity: 64, Polls: 64, Proxy: cube, Near: 21, Far: 31, GroupSize: 8}, src)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	var start []byte
	totalReduced, evictions := 0, 0
	for i := range 36 {
		z := float64(12 - i*4)
		if i == 34 {
			z = -4096
		}
		if i == 35 {
			z = 12
		}
		origin := [3]float64{base + 8.125, 0, z}
		f := WorldFocus{Position: origin, Velocity: [3]float64{0, 0, -32}, Radius: 3}
		st, err := w.Update([]WorldFocus{f}, 1)
		if err != nil || st.Resident != 63 || st.Pending != 0 {
			t.Fatal("trip load", st, err)
		}
		evictions += st.Evicted
		p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 1.5, 0}, mgl32.Vec3{0, .9, -4}, mgl32.Vec3{0, 1, 0})
		p.Instances = p.Instances[:0]
		colliders := 0
		stats, err := w.Append(p, origin, func(k WorldKey, in gfx.Instance) {
			if in.Transform[12] != -.125 && in.Transform[12] != -5.125 && in.Transform[12] != 4.875 {
				t.Fatal("precision", in.Transform[12])
			}
			colliders++
		})
		if err != nil || colliders != stats.Source || stats.Reduced == 0 || p.Views[0].Lens.Origin != origin {
			t.Fatal("world", stats, colliders, err)
		}
		totalReduced += stats.Reduced
		img := s.draw()
		if i == 0 {
			start = bytes.Clone(img.Pix)
		}
		if i == 35 && !bytes.Equal(start, img.Pix) {
			t.Fatal("different return image")
		}
		sample := img.NRGBAAt(64, 86)
		if max(sample.R, sample.G, sample.B) < 60 {
			t.Fatal("missing floor", i, sample)
		}
		if i == 0 || i == 10 || i == 28 {
			rgb := [3]byte{sample.R, sample.G, sample.B}
			if rgb[map[int]int{0: 0, 10: 2, 28: 1}[i]] != max(sample.R, sample.G, sample.B) {
				t.Fatal("zone tint", i, sample)
			}
			t.Log("frame, floor, cell selection, collision records", i, sample, stats, colliders)
		}
	}
	t.Log("36 frames, reduced cells and evictions", totalReduced, evictions)
}
