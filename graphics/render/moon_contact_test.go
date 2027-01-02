package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// A low sole and a row of grass blades project opposite contacts for
// the two lights. Inspect the raw contact factor before cascaded shadows
// can conceal a missing or cross-wired channel.
func TestMoonContacts(t *testing.T) {
	const n = 128
	s := newStage(t, n, n, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true, DisableRayTracing: true})
	s.looksDown(2)
	s.p.Environment.NoContactShadows = false
	s.p.Environment.Intensity = .00001
	ground := s.mesh(plate())
	add := func(x, y, z, w, h float32) {
		s.p.Instances = append(s.p.Instances, gfx.Instance{Mesh: ground, Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Translate3D(x, y, z).Mul4(mgl32.Scale3D(w, 1, h))})
	}
	add(0, 0, 0, 6, 6)
	add(0, .065, 0, .16, .34)
	for i := -3; i <= 3; i++ {
		add(float32(i)*.07, .04, -.43, .018, .14)
	}
	s.p.Moon = gfx.DirectionalLight{Direction: mgl32.Vec3{1, -.4, 0}, Color: mgl32.Vec3{0, 0, 1}, Shadows: true, Angle: -1, ShadowDistance: 100}
	read := func(pair bool) ([4]float64, float64) {
		s.p.Sun = gfx.DirectionalLight{}
		if pair {
			s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{-1, -.4, 0}, Color: mgl32.Vec3{1, 0, 0}, Shadows: true, Angle: -1, ShadowDistance: 100}
		}
		s.settle(1)
		data := make([]byte, n*n*4)
		if err := s.r.dev.ReadTextureRegion(s.r.views[0].ao, n, n, data); err != nil {
			t.Fatal(err)
		}
		var avg [4]float64
		var grass float64
		for y := 0; y < n; y++ {
			for x := 0; x < n; x++ {
				code := data[(y*n+x)*4+1]
				moon, sun := float64(code)/255, 1.0
				if pair {
					moon, sun = float64(code>>4)/15, float64(code&15)/15
				}
				if y >= 55 && y < 73 && (x >= 52 && x < 57 || x >= 71 && x < 76) {
					k := 0
					if x > 64 {
						k = 2
					}
					avg[k] += moon / 90
					avg[k+1] += sun / 90
				}
				if y >= 28 && y < 35 && x >= 45 && x < 83 {
					grass += (1 - moon) / (7 * 38)
				}
				if y > 94 && (moon < .999 || sun < .999) {
					t.Fatal("contact beyond reach", x, y)
				}
			}
		}
		return avg, grass
	}
	solo, grass := read(false)
	pair, both := read(true)
	t.Logf("moon only %v, paired %v (moon, sun per side), grass %.4f %.4f", solo, pair, grass, both)
	if !(solo[0] > .99 && solo[2] < .7 && pair[0] > .99 && pair[2] < .7 && pair[1] < .7 && pair[3] > .99 && grass > .05 && both > .05) {
		t.Error("moon contacts or channel isolation")
	}
	// Restrict only the moon. Its contact rays must see the floor
	// through the sole and grass while the sun still sees both.
	s.p.Moon.Channels = 1
	for i := 1; i < len(s.p.Instances); i++ {
		s.p.Instances[i].Channels = 2
	}
	masked, empty := read(true)
	if masked[2] < .99 || masked[1] > .7 || empty > .01 {
		t.Errorf("filtered contacts %v, grass %.4f", masked, empty)
	}
	s.p.Environment.NoContactShadows = true
	s.settle(1)
	if s.r.views[0].aoOn {
		t.Error("disabled contacts still drew a pass")
	}
}
