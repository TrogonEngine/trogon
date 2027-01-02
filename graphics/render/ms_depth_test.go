package render

import (
	"bytes"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestMSDepthPrepass(t *testing.T) {
	r, dev := newRenderer(t, null.Config{}, Config{AntiAliasing: AAMSAA4x, SampleCoverage: true})
	defer closeAll(t, r, dev)
	r.msDepthPrepass = true
	id, err := r.CreateMesh(cube())
	if err != nil {
		t.Fatal(err)
	}
	masked, err := r.CreateMaterial(&gfx.MaterialDesc{Alpha: gfx.AlphaMask})
	if err != nil {
		t.Fatal(err)
	}
	p := packet([]gfx.MeshID{id}, 2)
	v := &p.Views[0]
	v.Width, v.Height = 1280, 720
	for i := range p.Instances {
		p.Instances[i].Transform = mgl32.Translate3D(0, 0, -3-float32(i))
	}

	check := func(want int) {
		t.Helper()
		p.Frame++
		if err := r.Render(p); err != nil {
			t.Fatal(err)
		}
		list := dev.LastSubmit()
		var priming, color bool
		var draws int
		for _, cmd := range list.Cmds {
			switch cmd.Op {
			case gfx.OpBeginPass:
				pass := list.Passes[cmd.Index]
				priming = pass.Label == "opaque.ms-depth"
				if priming && (color || pass.Color.Target != 0 || pass.Depth.Target != r.views[0].msDepth ||
					pass.Depth.Load != gfx.LoadClear || pass.Depth.Clear != gfx.DepthClearReverseZ) {
					t.Fatalf("wrong depth target or order: %+v", pass)
				}
				if !color && pass.Color.Target == r.views[0].msColor {
					color = true
					if (pass.Depth.Load == gfx.LoadKeep) != (want > 0) {
						t.Fatalf("unexpected opaque depth load: %+v", pass)
					}
				}
			case gfx.OpDrawIndexed:
				if priming {
					draws += int(cmd.Instances)
				}
			}
		}
		if !color || draws != want {
			t.Fatalf("opaque pass %v, primed %d instances, want %d", color, draws, want)
		}
	}
	// A ready depth shader must not hide anything while the colour
	// pipeline is still missing. The ordinary draw can still build it.
	if err := r.Pipelines().Prewarm(multisampled(depthKey(false), true)); err != nil {
		t.Fatal(err)
	}
	check(0)
	if err := r.PrewarmBuiltins(); err != nil {
		t.Fatal(err)
	}
	if err := r.PrewarmMaterials(); err != nil {
		t.Fatal(err)
	}
	check(2)
	p.Instances[1].Material = masked
	check(1)
	p.Instances[0].Fade = -.5
	check(0)
	p.Instances[0].Fade = 0
	p.Instances[0].Transform = mgl32.Translate3D(0, 0, -3).Mul4(mgl32.Scale3D(-1, 1, 1))
	check(1)
	v.Width, v.Height = 320, 180
	check(0)
}

func TestMSDepthPixels(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != string(gfx.BackendVulkan) {
		t.Skip("requires Vulkan MSAA")
	}
	s := newStage(t, 1280, 720, Config{AntiAliasing: AAMSAA4x, SampleCoverage: true, DisableRayTracing: true})
	mesh := s.mesh(shapes.CubeMesh())
	white := mgl32.Vec4{1, 1, 1, 1}
	cubeAt := func(x, z float32, mat gfx.MaterialID) gfx.Instance {
		return gfx.Instance{Mesh: mesh, Material: mat, Color: white,
			Transform: mgl32.Translate3D(x, 0, z).Mul4(mgl32.HomogRotate3DZ(.23))}
	}
	mask, err := s.r.CreateMaterial(&gfx.MaterialDesc{Alpha: gfx.AlphaMask, Features: []string{"UNLIT"},
		Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{0, 0, 1, .1}, AlphaCutoff: .5}})
	if err != nil {
		t.Fatal(err)
	}
	s.p.Instances = []gfx.Instance{
		cubeAt(0, -5, s.unlit(mgl32.Vec4{0, 1, 0, 1})),
		cubeAt(.3, -3, s.unlit(mgl32.Vec4{1, 0, 0, 1})),
		cubeAt(0, -2, mask),
		cubeAt(-.4, -2.5, s.unlit(white)),
	}
	s.p.Instances[3].Fade = -.5
	if err := s.r.PrewarmMaterials(); err != nil {
		t.Fatal(err)
	}
	s.r.msDepthPrepass = false
	before := s.draw()
	s.r.msDepthPrepass = true
	after := s.draw()
	if !bytes.Equal(before.Pix, after.Pix) || after.NRGBAAt(640, 360).R == 0 {
		t.Fatal("priming changed sample coverage or hid the foreground")
	}
}
