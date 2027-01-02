package render

import (
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestOceanSurfaceAndReflectionLifetime(t *testing.T) {
	r, dev := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, dev)
	for _, n := range []uint32{1, 63, 4097} {
		if _, err := r.NewOcean(OceanConfig{ReflectionSize: n}); err == nil {
			t.Fatal("unexpected mirror size", n)
		}
	}
	for _, n := range []uint32{0, 256} {
		o, err := r.NewOcean(OceanConfig{ReflectionSize: n, Grid: 64, Radius: 70, Amplitude: .64})
		if err != nil {
			t.Fatal(err)
		}
		m, _ := r.material(o.mat)
		if (m.mirror == nil) != (n == 0) {
			t.Fatal("mirror must be opt-in")
		}
		var target gfx.TextureID
		if n != 0 {
			target = m.mirror.color
		}
		if _, ok := o.HeightAt(0, 0); ok {
			t.Fatal("sample before first frame")
		}
		f := OceanFrame{Center: mgl32.Vec3{3, 9, -8}, Seconds: 2.3}
		if err := o.Append(&gfx.FramePacket{}, f); err != nil {
			t.Fatal(err)
		}
		w := len(o.axis)
		point := func(k int) mgl32.Vec3 { return readStreamVec(o.data[k*meshVertexStride:]).Add(f.Center) }
		k := w * w / 2
		for _, corner := range []int{k + 1, k + w} {
			sample := point(k).Mul(.26).Add(point(corner).Mul(.37)).Add(point(k + w + 1).Mul(.37))
			if y, ok := o.HeightAt(sample[0], sample[2]); !ok || mgl32.Abs(y-sample[1]) > 1e-4 {
				t.Fatalf("wrong triangle height %v: %v %v", sample, y, ok)
			}
		}
		if _, ok := o.HeightAt(300, 300); ok {
			t.Fatal("sample beyond ocean")
		}
		before := point(k)
		f.Waterline = func(x, z float32) float32 { return x - f.Center[0] }
		if err := o.Append(&gfx.FramePacket{}, f); err != nil {
			t.Fatal(err)
		}
		got := readStreamFloat(o.data[k*meshVertexStride+11*4:])
		if point(k) != before || mgl32.Abs(got-f.Waterline(before[0], before[2])) > 1e-5 {
			t.Fatalf("contact must follow the displaced sample without moving it: %v / %v, distance %v", before, point(k), got)
		}
		if err := o.Close(); err != nil {
			t.Fatal(err)
		}
		if _, ok := r.textures[target]; target != 0 && ok {
			t.Fatal("leaked mirror")
		}
	}
}

func TestMirrorClipsAtWaterline(t *testing.T) {
	f := gpuFrame{View: mgl32.LookAtV(mgl32.Vec3{0, 2, 0}, mgl32.Vec3{0, 0, -5}, mgl32.Vec3{0, 1, 0}), Proj: gfx.PerspectiveReverseZ(1, 2, .1), CameraPos: mgl32.Vec4{0, 2, 0, 0}}
	vp := f.Proj.Mul4(f.View)
	reflectCamera(&f, -.25, 512)
	for _, y := range []float32{-1, -.25, .3, 1} {
		p := f.ViewProj.Mul4x1(mgl32.Vec4{1, y, -7, 1})
		q := vp.Mul4x1(mgl32.Vec4{1, -.5 - y, -7, 1})
		if mgl32.Abs(p[0]-mirrorScale*q[0])+mgl32.Abs(p[1]-mirrorScale*q[1])+mgl32.Abs(p[3]-q[3]) > 1e-4 || (p[2] > p[3]+1e-5) != (y < -.25) {
			t.Fatal("reflection or clipping at", y, p, q)
		}
	}
}

func TestVulkanOceanMirror(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	s := newStage(t, 192, 108, Config{AntiAliasing: AAOff, DisableRayTracing: true})
	o, err := s.r.NewOcean(OceanConfig{ReflectionSize: 256, Radius: 80, Grid: 96, Amplitude: .05})
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	p := s.p
	p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 1.35, 0}, mgl32.Vec3{0, 0, -6}, mgl32.Vec3{0, 1, 0})
	cube := gfx.Instance{Mesh: s.mesh(shapes.CubeMesh()), Material: s.unlit(mgl32.Vec4{4, 0, 0, 1}), Color: mgl32.Vec4{1, 1, 1, 1}}
	for _, x := range []float32{-2, 0, 2} {
		cube.Transform = mgl32.Translate3D(x, 1, -6).Mul4(mgl32.Scale3D(.67, 1, .67))
		p.Instances = append(p.Instances, cube)
	}
	if err := o.Append(p, OceanFrame{}); err != nil {
		t.Fatal(err)
	}
	before := s.draw()
	p.Instances[1].ReflectInWater = true
	after := s.draw()
	changed, outside := 0, 0
	for y := 60; y < 108; y++ {
		for x := 0; x < 192; x++ {
			if int(after.NRGBAAt(x, y).R)-int(before.NRGBAAt(x, y).R) > 18 {
				if x >= 78 && x < 114 {
					changed++
				} else {
					outside++
				}
			}
		}
	}
	if changed < 50 || outside > 10 {
		t.Fatalf("selective reflection changed %d central pixels and %d outside", changed, outside)
	}
}

func TestChannelReflection(t *testing.T) {
	s := newStage(t, 96, 64, Config{AntiAliasing: AAOff, DisableRayTracing: true})
	o, err := s.r.NewOcean(OceanConfig{ReflectionSize: 128, Grid: 64, Radius: 70, Amplitude: .05})
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	p := s.p
	p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 2, 0}, mgl32.Vec3{0, 0, -6}, mgl32.Vec3{0, 1, 0})
	d := defaultMaterialDesc()
	d.Alpha = gfx.AlphaBlend
	d.Params.BaseColor[3] = .6
	pane, err := s.r.CreateMaterial(&d)
	if err != nil {
		t.Fatal(err)
	}
	p.Instances = []gfx.Instance{{ReflectInWater: true, Mesh: s.mesh(shapes.CubeMesh()), Material: pane, Transform: mgl32.Translate3D(0, 1, -6), Color: mgl32.Vec4{1, 1, 1, 1}}}
	p.Lights = []gfx.Light{{Position: mgl32.Vec3{0, 1, -3}, Intensity: 50, Range: 12, Color: mgl32.Vec3{1, 0, 0}}}
	f := OceanFrame{Channel: []WaterNode{{Center: mgl32.Vec2{0, -8}, Level: .5, Width: 4}, {Center: mgl32.Vec2{0, -2}, Width: 4}}}
	if err = o.Append(p, f); err != nil {
		t.Fatal(err)
	}
	s.draw()
	mat, _ := s.r.material(o.mat)
	if mat.mirror.reaches[0].from.Level != .5 || mat.mirror.local[0] == nil || s.r.views[0].waterLights.len() != 1 {
		t.Fatal("missing channel lighting")
	}
	count := func() int {
		n := 0
		for _, pass := range s.r.cmds.Passes {
			if pass.Label == "ocean.reflection" {
				n++
			}
		}
		return n
	}
	if count() != 2 {
		t.Fatal("missing second capture", count())
	}
	p.Instances = p.Instances[:1]
	if err = o.Append(p, OceanFrame{}); err != nil {
		t.Fatal(err)
	}
	s.draw()
	if count() != 1 {
		t.Fatal("flat water captured twice")
	}
}

func TestVulkanOceanLampShadows(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	for _, paged := range []bool{false, true} {
		s := newStage(t, 128, 64, Config{AntiAliasing: AAOff, DisableRayTracing: true, VirtualShadows: paged})
		o, err := s.r.NewOcean(OceanConfig{ReflectionSize: 128, Grid: 64, Radius: 70, Amplitude: .05})
		if err != nil {
			t.Fatal(err)
		}
		defer o.Close()
		p := s.p
		p.Environment.Intensity = .00001
		s.look(mgl32.Vec3{0, 1.6, 0}, mgl32.Vec3{0, 0, -6})
		s.put(shapes.CubeMesh(), matte(.9), mgl32.Vec3{0, 1.1, -6}, mgl32.Vec3{2, 2, .2})
		p.Instances[0].ReflectInWater = true
		s.put(shapes.CubeMesh(), matte(.1), mgl32.Vec3{0, 1.1, -4}, mgl32.Vec3{2, 2, .2})
		p.Lights = []gfx.Light{{Position: mgl32.Vec3{0, 1, -2.5}, Intensity: 45, Range: 10, Color: mgl32.Vec3{1, 0, 0}, Shadows: true}}
		if err = o.Append(p, OceanFrame{}); err != nil {
			t.Fatal(err)
		}
		mat, _ := s.r.material(o.mat)
		read := func(x float32) float32 {
			p.Instances[1].Transform[12] = x
			s.settle(2)
			raw := make([]byte, 128*64*8)
			if err := s.r.dev.ReadTextureRegion(mat.mirror.color, 128, 64, raw); err != nil {
				t.Fatal(err)
			}
			var red float32
			for j := 0; j < len(raw); j += 8 {
				red += halfValue(raw[j:])
			}
			return red
		}
		open, blocked := read(6), read(0)
		p.Lights[0].Shadows = false
		control := read(0)
		t.Logf("paged %v red energy %.2f blocked %.2f disabled %.2f", paged, open, blocked, control)
		if min(open, control) < 10 || blocked > .2*min(open, control) {
			t.Fatal("mirror shadow missing or retained")
		}
	}
}

func TestRiverPlaneContact(t *testing.T) {
	f := OceanFrame{Channel: []WaterNode{{Center: mgl32.Vec2{0, -12}, Level: 2, Width: 3}, {Center: mgl32.Vec2{0, -8}, Level: .75, Width: 3}, {Center: mgl32.Vec2{2, -4}, Width: 3}}}
	reaches := visibleReaches(f, nil)
	for _, reach := range reaches[:2] {
		plane := reach.plane
		for _, z := range []float32{0, -2, -3} {
			frame := gpuFrame{CameraPos: mgl32.Vec4{0, 4, z, 1}, View: mgl32.LookAtV(mgl32.Vec3{0, 4, z}, mgl32.Vec3{0, 0, -8}, mgl32.Vec3{0, 1, 0}), Proj: gfx.PerspectiveReverseZ(1, 2, .1)}
			main := frame.Proj.Mul4(frame.View)
			reflectSlope(&frame, 0, 256, plane)
			for _, node := range []WaterNode{reach.from, reach.to} {
				base := mgl32.Vec4{node.Center[0], node.Level, node.Center[1], 1}
				clip := frame.ViewProj.Mul4x1(base)
				p := main.Mul4x1(base)
				if mgl32.Abs(clip[2]-clip[3]) > 1e-4 || mgl32.Abs(clip[0]-p[0]*mirrorScale) > 1e-4 || mgl32.Abs(clip[1]-p[1]*mirrorScale) > 1e-4 {
					t.Fatal("pillar moved off waterline", node, clip, p)
				}
				base[1] -= .1
				below := frame.ViewProj.Mul4x1(base)
				if below[2] <= below[3] {
					t.Fatal("submerged part visible")
				}
			}
		}
	}
}

func TestRiverBends(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	s := newStage(t, 240, 128, Config{AntiAliasing: AAOff, DisableRayTracing: true})
	o, err := s.r.NewOcean(OceanConfig{ReflectionSize: 256, CellSize: .25, Grid: 128})
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	p := s.p
	p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 4, 1}, mgl32.Vec3{0, .4, -9}, mgl32.Vec3{0, 1, 0})
	nodes := []WaterNode{{mgl32.Vec2{-3, -14}, 2, 1.5}, {mgl32.Vec2{1, -11}, 2, 1.25}, {mgl32.Vec2{-1, -7}, 2, .35}, {mgl32.Vec2{3, -4}, 2, 0}}
	for k, a := range nodes[:3] {
		b := nodes[k+1]
		xz := a.Center.Add(b.Center).Mul(.5)
		var color mgl32.Vec4
		color[k], color[3] = 3, 1
		p.Instances = append(p.Instances, gfx.Instance{Mesh: s.mesh(shapes.CubeMesh()), Material: s.unlit(color), Color: mgl32.Vec4{1, 1, 1, 1}, ReflectInWater: true, Transform: mgl32.Translate3D(xz[0], (a.Level+b.Level)*.5+.6, xz[1]).Mul4(mgl32.Scale3D(.12, .8, .12))})
	}
	mat, _ := s.r.material(o.mat)
	draw := func(channel []WaterNode) {
		p.Frame++
		p.Instances = p.Instances[:3]
		if err := o.Append(p, OceanFrame{Center: mgl32.Vec3{0, channel[len(channel)-1].Level, -9}, Channel: channel}); err != nil {
			t.Fatal(err)
		}
		s.finish()
	}
	center := func(k int) mgl32.Vec2 {
		for i, q := range mat.mirror.reaches {
			if q.from != nodes[k] {
				continue
			}
			raw := make([]byte, 256*128*8)
			if err := s.r.dev.ReadTextureRegion(mat.mirror.local[i].color, 256, 128, raw); err != nil {
				t.Fatal(err)
			}
			var sum mgl32.Vec2
			var mass float32
			for j := range 256 * 128 {
				v := halfValue(raw[j*8+2*k:])
				sum = sum.Add(mgl32.Vec2{float32(j % 256), float32(j / 256)}.Mul(v))
				mass += v
			}
			if !(mass > 1) {
				t.Fatal("missing pole", k, mass)
			}
			return sum.Mul(1 / mass)
		}
		t.Fatal("missing bend", k)
		return mgl32.Vec2{}
	}
	draw(nodes)
	combined := [3]mgl32.Vec2{center(0), center(1), center(2)}
	for k, want := range combined {
		draw(nodes[k : k+2])
		offset := center(k).Sub(want).Len()
		t.Logf("pole %d at %v, deviation %.4f pixels", k, want, offset)
		if !(offset < .25) {
			t.Error("river plane mismatch")
		}
	}
}
