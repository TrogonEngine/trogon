package render

import (
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Both ribbons have the same orthographic footprint. Their opposite
// slopes exchange the front colour along a rotating line.
func TestGaussianRibbons(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	const side = 128
	s := newStage(t, side, side, Config{AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
	p := s.p
	p.Views[0].Proj = splatOrtho()
	for _, packed := range []bool{false, true} {
		var wrong [3]int
		total := 0
		for j := range 9 {
			angle := float32(j) * math.Pi / 9
			spin := mgl32.QuatRotate(angle, mgl32.Vec3{0, 0, 1})
			cloud := []Gaussian{
				{Position: mgl32.Vec3{0, 0, -3}, Scale: mgl32.Vec3{.62, .13, .035}, Rotation: spin.Mul(mgl32.QuatRotate(.72, mgl32.Vec3{0, 1, 0})), Color: mgl32.Vec4{1, 0, 0, .8}},
				{Position: mgl32.Vec3{0, 0, -3}, Scale: mgl32.Vec3{.62, .13, .035}, Rotation: spin.Mul(mgl32.QuatRotate(-.72, mgl32.Vec3{0, 1, 0})), Color: mgl32.Vec4{0, 0, 1, .8}},
			}
			p.Billboards = nil
			if packed {
				data, err := EncodeCompressedPLY(cloud)
				if err != nil {
					t.Fatal(err)
				}
				id, err := s.r.AppendCompressedPLY(p, data)
				if err != nil {
					t.Fatal(err)
				}
				defer s.r.DestroyTexture(id)
			} else if err := AppendGaussians(p, cloud); err != nil {
				t.Fatal(err)
			}
			for method, size := range []uint32{0, 8, 1} {
				s.r.cfg.SplatTileSize = size
				p.Frame++
				s.finish()
				if size > 0 && (s.r.views[0].splatTiles.size != size || !s.r.quadRuns[0].tiled) {
					t.Fatal("inactive tile sort", size)
				}
				image := s.hdr()
				for k, c := range image {
					x := float32(2*(k%side)+1)/side - 1
					y := 1 - float32(2*(k/side)+1)/side
					uv := spin.Conjugate().Rotate(mgl32.Vec3{x, y, 0})
					if mgl32.Abs(uv[0]) > .54 || mgl32.Abs(uv[1]) > .105 || mgl32.Abs(uv[0]) < .002 {
						continue
					}
					if c[0]+c[2] < .2 {
						t.Fatal("missing tiled sample", packed, j, size, k, c)
					}
					if method == 0 {
						total++
					}
					if (c[0] > c[2]) != (uv[0] < 0) {
						wrong[method]++
					}
				}
			}
		}
		t.Logf("packed %v, %d samples, colour reversals global %d, 8 px %d, 1 px %d", packed, total, wrong[0], wrong[1], wrong[2])
		if wrong[0] < total/3 || wrong[1] > total/16 || wrong[2] > total/1000 {
			t.Fatal("ribbon order")
		}
	}
}
