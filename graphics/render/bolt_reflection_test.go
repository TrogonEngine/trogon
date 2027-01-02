package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"os"
	"testing"
)

func TestBoltReflections(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	for _, lake := range []bool{true, false} {
		t.Run(map[bool]string{true: "lake", false: "mirror"}[lake], func(t *testing.T) {
			const side = 128
			s := newStage(t, side, side, Config{AntiAliasing: AAOff, HardwareRayQueries: !lake, DisableRayTracing: lake})
			p := s.p
			p.Sun = gfx.DirectionalLight{}
			p.Environment.Intensity = .0001
			p.Environment.RayTracing = !lake
			p.Views[0].View = mgl32.Ident4()
			p.Views[0].Proj = gfx.PerspectiveReverseZ(1, 1, .1)
			k := weather.Strike{From: mgl32.Vec3{0, 4, 2}, To: mgl32.Vec3{0, -4, 2}, Color: mgl32.Vec3{0, 0, 1}, Power: .00001, Width: .075, Seed: 17, Age: -1}
			block := gfx.Instance{Mesh: s.mesh(shapes.CubeMesh()), Material: s.unlit(mgl32.Vec4{0, 0, 0, 1}), Color: mgl32.Vec4{1, 1, 1, 1}, ReflectInWater: true, Transform: placed(mgl32.Vec3{0, 0, .25}, mgl32.Vec3{4, 6, .05})}
			if lake {
				o, err := s.r.NewOcean(OceanConfig{ReflectionSize: 256, Radius: 80, Grid: 96, Amplitude: .02})
				if err != nil {
					t.Fatal(err)
				}
				defer o.Close()
				s.look(mgl32.Vec3{0, 1.35, 0}, mgl32.Vec3{0, 0, -6})
				if err = o.Append(p, OceanFrame{}); err != nil {
					t.Fatal(err)
				}
				k.From, k.To = mgl32.Vec3{0, 5, -9}, mgl32.Vec3{0, .05, -9}
				block.Transform = placed(mgl32.Vec3{0, 3, -6}, mgl32.Vec3{4, 3, .05})
			} else {
				s.put(shapes.CubeMesh(), gfx.MaterialParams{BaseColor: block.Color, Metallic: 1, Roughness: .04}, mgl32.Vec3{0, 0, -4}, mgl32.Vec3{3, 3, .1})
			}
			p.Strikes = []weather.Strike{k}
			measure := func(age float32) (energy float32) {
				p.Strikes[0].Age = age
				p.Frame++
				s.finish()
				for i, c := range s.hdr() {
					if lake && i/side < 70 {
						continue
					}
					energy += max(0, c[2]-c[0]-.015)
				}
				return
			}
			before := measure(-1)
			leader := measure(.9*weather.StrikeLeader) - before
			full := measure(weather.StrikeLeader) - before
			n := s.r.strikes.count
			p.Instances = append(p.Instances, block)
			blocked := measure(weather.StrikeLeader) - before
			p.Instances = p.Instances[:len(p.Instances)-1]
			after := measure(3) - before
			t.Logf("segments %d background %.3f leader %.3f flash %.3f blocked %.3f after %.3f", n, before, leader, full, blocked, after)
			if n <= boltTrunk || leader < .05 || full < 5*leader || blocked > .1*full || mgl32.Abs(after) > .05*full {
				t.Fatal("reflected channel out of step or missing depth test")
			}
		})
	}
}
