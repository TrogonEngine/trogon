package render

import (
	"math"
	"os"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/lighting/dynamicgi"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestGIRegionPlan(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, d)
	id, err := r.CreateMesh(shapes.CubeMesh())
	if err != nil {
		t.Fatal(err)
	}
	p := packet([]gfx.MeshID{id}, 1)
	p.Views[0].View = mgl32.Ident4()
	p.Instances[0].Transform = mgl32.HomogRotate3DY(math.Pi / 4).Mul4(mgl32.Scale3D(.025, 3, 6))
	c := GIConfig{Quality: "low", RefineWalls: true, Cascades: 3}
	a := r.giRegions(p, c, nil)
	if len(a) != 4 || giSpacing(a[0]) > 2.001 || giSpacing(a[1]) != 4 || giSpacing(a[3]) != 16 {
		t.Fatal(a)
	}
	n := func(i int) int { dims := a[i].Res; return dims[0] * dims[1] * dims[2] }
	if n(0)+n(1) >= 13*7*13 {
		t.Fatalf("refinement uses %d probes", n(0)+n(1))
	}
	t.Logf("thin diagonal: %d+%d probes vs %d uniform", n(0), n(1), 13*7*13)
	p.Views = append(p.Views, p.Views[0])
	if !slices.Equal(a, r.giRegions(p, c, nil)) {
		t.Fatal("duplicated a shared grid")
	}
	p.Views[1].View = mgl32.Translate3D(-128, 0, 0)
	b := r.giRegions(p, c, nil)
	slices.Reverse(p.Views)
	if len(b) != 7 || !slices.Equal(b, r.giRegions(p, c, nil)) {
		t.Fatal("camera order changed regions", b)
	}
	if _, err := (GIConfig{Cascades: 5}).normalized(); err == nil {
		t.Fatal("accepted five cascades")
	}
}

func TestVulkanGIRegions(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	c := GIConfig{Enabled: true, Quality: "low", Rays: 8, Bounces: 1, Sweeps: 1, ProbeBudget: 4096, DisableSky: true}
	s, d := newParityStage(t, 64, 64, Config{DynamicGI: c, AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
	p, r := s.p, s.r
	white := mgl32.Vec4{1, 1, 1, 1}
	quad, room := s.mesh(shapes.QuadMesh()), s.mesh(shapes.CubeMesh())
	p.Environment.Intensity = .001
	p.Views = append(p.Views, p.Views[0])
	for i := range 2 {
		x := float32(i) * 96
		mat := defaultMaterialDesc()
		mat.Params.Emissive[i] = 1
		id, err := r.CreateMaterial(&mat)
		if err != nil {
			t.Fatal(err)
		}
		p.Views[i].View = mgl32.Translate3D(-x, 0, 0)
		p.Instances = append(p.Instances, gfx.Instance{Mesh: quad, Transform: mgl32.Translate3D(x, 0, -3).Mul4(mgl32.HomogRotate3DX(math.Pi / 2)), Color: white})
		p.GIProxies = append(p.GIProxies, gfx.Instance{Mesh: room, Material: id, Transform: mgl32.Translate3D(x, 0, 0).Mul4(mgl32.Scale3D(14, 8, 14)), Color: white})
	}
	var old *dynamicgi.Scene
	for i := range 2 {
		p.Frame++
		color := s.draw().NRGBAAt(32, 32)
		t.Logf("room %d receiver %v work %+v", i, color, r.GIWork())
		if i == 0 {
			old = r.autoGI.scene
		}
		if old == nil || r.autoGI.scene != old || r.GIWork().Regions != 2 || r.GIWork().Probes != 392 || d.dispatches[d.probes] != 1 {
			t.Fatalf("automatic coverage changed: %d dispatches", d.dispatches[d.probes])
		}
		rgb := [2]uint8{color.R, color.G}
		if rgb[i] < 130 || rgb[1-i] > 30 {
			t.Fatal("wrong region", color)
		}
		slices.Reverse(p.Views)
	}

	// Freeze the grids and assign different SH to each level. Sweep the
	// receiver across the near boundary without resnapping the camera grid.
	if err := r.SetDynamicGI(GIConfig{}); err != nil {
		t.Fatal(err)
	}
	p.Views = p.Views[:1]
	p.Instances = p.Instances[:1]
	p.GIProxies = nil
	c.Cascades = 2
	regions := r.giRegions(p, c, nil)
	scene, err := dynamicgi.NewRegionScene(regions, 8, 1)
	if err != nil {
		t.Fatal(err)
	}
	r.autoGI.scene, r.autoGI.regions = scene, regions
	v := scene.Volume()
	p.Environment.Irradiance = v
	for i := range v.SH {
		v.SH[i][0][i/196] = 3
	}
	prev := 0
	for step := range 33 {
		x := float32(8) + float32(step)*.25
		p.Views[0].View = mgl32.Translate3D(-x, 0, 0)
		p.Instances[0].Transform = mgl32.Translate3D(x, 0, -3).Mul4(mgl32.HomogRotate3DX(math.Pi / 2))
		p.Frame++
		px := s.draw().NRGBAAt(32, 32)
		diff := int(px.R) - int(px.G)
		if step%8 == 0 {
			t.Logf("x=%g colour %v", x, px)
		}
		if step == 0 && diff < 120 || step == 32 && diff > -120 || step > 0 && (diff > prev+4 || prev-diff > 95) || max(px.R, px.G) < 100 {
			t.Fatalf("cascade discontinuity x=%g prior=%d colour=%v", x, prev, px)
		}
		prev = diff
	}
}
