package render

import (
	"encoding/binary"
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render/testscene"
)

func TestVulkanEmitterFracture(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	s, d := newParityStage(t, 64, 64, Config{NoBackgroundPrewarm: true, DisableRayTracing: true, AntiAliasing: AAOff})
	white := mgl32.Vec4{1, 1, 1, 1}
	mesh := s.mesh(testscene.CubeMesh())
	mat := s.unlit(white)
	parent := gfx.Instance{Mesh: mesh, Material: mat, Color: white, Transform: mgl32.Translate3D(0, 0, -5).Mul4(mgl32.HomogRotate3DZ(.2))}
	f := gfx.Fracture{Parent: parent, Tick: 10, Lifetime: 90, Velocity: mgl32.Vec3{.25, 0, 0}, AngularVelocity: mgl32.Vec3{0, 0, 2}}
	for _, x := range []float32{-.5, .5} {
		f.Pieces = append(f.Pieces, gfx.Fragment{Mesh: mesh, Local: mgl32.Translate3D(x, 0, 0).Mul4(mgl32.Scale3D(.5, 1, 1)), Interior: mat})
	}
	var start int
	for _, tick := range []uint64{9, 10, 25, 100} {
		s.p.Frame++
		s.p.Tick = tick
		s.p.Instances = nil
		s.p.GPUEmitters = nil
		if err := f.Append(s.p); err != nil {
			t.Fatal(err)
		}
		if tick == 100 {
			if len(s.p.GPUEmitters)+len(s.p.Instances) != 0 {
				t.Fatal("expired")
			}
			continue
		}
		img := s.draw()
		area := 0
		for j := 0; j < len(img.Pix); j += 4 {
			if img.Pix[j] > 120 {
				area++
			}
		}
		if tick == 9 {
			if area < 200 || len(s.p.Instances) != 1 || len(s.p.GPUEmitters) != 0 {
				t.Fatal("intact", area)
			}
			start = area
			continue
		}
		if tick == 10 && (area < start-4 || area > start+4) {
			t.Fatal("shape changed", start, area)
		}
		if len(s.p.GPUEmitters) != 2 || len(s.p.Instances) != 0 {
			t.Fatal("wrong pieces")
		}
		t.Logf("tick %d coverage %d intact %d", tick, area, start)
		dt := float32(tick-10) / 60
		for i, e := range s.p.GPUEmitters {
			var raw [100]byte
			if err := d.ReadBuffer(s.r.views[0].effects.output, uint64(i)*effectBlock, raw[:]); err != nil {
				t.Fatal(err)
			}
			var model mgl32.Mat4
			for j := range model {
				model[j] = math.Float32frombits(binary.LittleEndian.Uint32(raw[j*4:]))
			}
			base := parent.Transform.Mul4(f.Pieces[i].Local)
			offset := base.Col(3).Vec3().Sub(parent.Transform.Col(3).Vec3())
			want := base.Col(3).Vec3().Add(f.Velocity.Add(f.AngularVelocity.Cross(offset)).Mul(dt))
			basis := mgl32.HomogRotate3DZ(2 * dt).Mul4(base)
			if e.Submaterials[1] != mat || model.Col(3).Vec3().Sub(want).Len() > .0001 || basis.Col(0).Sub(model.Col(0)).Len() > .0001 {
				t.Fatal("fragment pose", i, model, basis, want)
			}
		}
	}
}
