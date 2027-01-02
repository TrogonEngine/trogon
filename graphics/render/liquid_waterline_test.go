package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestVulkanLiquidWaterline(t *testing.T) {
	s := liquidStage(t, Config{AntiAliasing: AAOff})
	s.p.Environment.Intensity = .00001
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, 0, -1}, Color: mgl32.Vec3{2, 2, 2}}
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Material: s.unlit(mgl32.Vec4{0, 0, 0, 1}), Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Translate3D(0, 0, -4).Mul4(mgl32.Scale3D(10, 10, .05))}}
	cfg := LiquidConfig{Min: mgl32.Vec3{-.7, -.7, -1.25}, Max: mgl32.Vec3{.7, .7, -.75}, Particles: 8192, Spacing: .035, Look: gfx.Liquid{Roughness: .65, Absorption: mgl32.Vec3{128, 128, 128}}}
	l := s.liquid(cfg)
	defer l.Close()
	var data []byte
	var particle [16]byte
	for y := -16; y <= 16; y++ {
		for x := -16; x <= 16; x++ {
			if x*3 > y*2 {
				continue
			}
			for layer := range 6 {
				putFloats(particle[:], []float32{float32(x) * cfg.Spacing, float32(y) * cfg.Spacing, -1 - float32(layer)*cfg.Spacing, 15.98})
				data = append(data, particle[:]...)
			}
		}
	}
	buffer, err := s.r.dev.CreateBuffer(&gfx.BufferDesc{Size: uint64(len(data)), Usage: gfx.BufferCopyDst | gfx.BufferVertex})
	if err != nil {
		t.Fatal(err)
	}
	defer s.r.Defer(buffer.Resource())
	if err := s.r.dev.WriteBuffer(buffer, 0, data); err != nil {
		t.Fatal(err)
	}
	l.place, l.used = buffer, uint32(len(data)/16)
	l.Append(s.p)
	for _, rough := range []float32{.06, .65} {
		s.p.Liquids[0].Roughness = rough
		var mse, temporal float64
		var count, flashes int
		var low [8][]mgl32.Vec3
		for _, scale := range []int{1, 4} {
			s.w, s.h = 64*scale, 64*scale
			s.p.Views[0].Width, s.p.Views[0].Height = uint32(s.w), uint32(s.h)
			for frame := range low {
				s.p.Views[0].View = mgl32.Translate3D(float32(frame)*.003, 0, 0)
				img := s.settle(1)
				if scale == 1 {
					low[frame] = img
					continue
				}
				for y := 8; y < 56; y++ {
					for x := 8; x < 56; x++ {
						if math.Abs(float64(x-32)+float64(y-32)*2/3) > 7 {
							continue
						}
						var ref float64
						for dy := range 4 {
							for dx := range 4 {
								ref += float64(img[(y*4+dy)*256+x*4+dx][0]) / 16
							}
						}
						i := y*64 + x
						d := float64(low[frame][i][0]) - ref
						mse += d * d
						if d > .2 {
							flashes++
						}
						if frame > 0 {
							step := d - float64(low[frame-1][i][1])
							temporal += step * step
						}
						low[frame][i][1] = float32(d)
						count++
					}
				}
			}
		}
		rms, change := math.Sqrt(mse/float64(count)), math.Sqrt(temporal/float64(count))
		t.Logf("roughness %.2f waterline vs 4x4 reference RMS %.5f temporal %.5f, %d/%d bright outliers", rough, rms, change, flashes, count)
		if !(rms < .24 && change < .3 && flashes < 140) || rough > .5 && (rms > .065 || change > .038 || flashes > 120) {
			t.Fatal("unstable liquid silhouette")
		}
	}
}
