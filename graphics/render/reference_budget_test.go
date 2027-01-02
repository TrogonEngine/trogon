package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"math"
	"os"
	"testing"
)

func TestBudgetAllocation(t *testing.T) {
	const w, h = 11, 13
	for _, batch := range []int{1, 16} {
		for _, variance := range []float64{0, .01, 1e25} {
			for n := 6 * w * h; n <= 24*w*h; n += 11 {
				tiles := []noiseTile{{64, variance}, {24, 0}, {40, variance / 1000}, {15, 0}}
				plan := budgetPaths(tiles, w, h, 24*batch, batch, uint64(n))
				got := 0
				for _, count := range plan {
					if count%uint32(batch) != 0 || count < uint32(2*batch) || count > uint32(20*batch) {
						t.Fatal("bad count", count)
					}
					got += int(count) + batch*budgetProbe
				}
				if got != n*batch {
					t.Fatal(n*batch, got)
				}
			}
		}
	}
}

func brightPrism(t *testing.T, w, h int) *stage {
	t.Helper()
	s := newStage(t, w, h, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true, HardwareRayQueries: true})
	p := s.p
	p.Views[0].Proj = gfx.PerspectiveReverseZ(.05, float32(w)/float32(h), .1)
	white := mgl32.Vec4{1, 1, 1, 1}
	emitter := s.surface(gfx.MaterialParams{BaseColor: white, Emissive: white.Vec3().Mul(10)})
	glass := s.surface(gfx.MaterialParams{BaseColor: white, GlassIOR: 1.5, Optics: gfx.MaterialOptics{SolidGlass: true, AbbeNumber: 10}})
	angle := math.Atan(.6)
	x := float32(-5.4 * math.Tan(math.Asin(1.5*math.Sin(angle))-angle))
	p.Instances = []gfx.Instance{
		{Mesh: s.mesh(shapes.PrismMesh()), Material: glass, Color: white, Transform: mgl32.Translate3D(0, 0, -2)},
		{Mesh: s.mesh(shapes.QuadMesh()), Color: white, Material: emitter, Transform: mgl32.Translate3D(x, 0, -8).Mul4(mgl32.HomogRotate3DX(math.Pi / 2)).Mul4(mgl32.Scale3D(.04, 1, 2))},
	}
	return s
}

func TestBudgetPrism(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	const w, h = 64, 8
	s := brightPrism(t, w, h)
	const total = 192 * w * h
	c := ReferenceSettings{Samples: 1024, Bounces: 3, Seed: 97, Spectral: true, ResetHistory: true}
	dense := captureCaustics(t, s, c)
	var fixedErr, allocatedErr [2]float64
	var minCount, maxCount uint32 = 1024, 0
	for seed := range 4 {
		c.Seed = uint32(seed*93481 + 11)
		c.Samples = 192
		c.PathBudget = 0
		fixed := captureCaustics(t, s, c)
		c.PathBudget = total
		c.Samples = 768
		allocated := captureCaustics(t, s, c)
		var used uint64
		for i, n := range allocated.SampleCounts {
			if n%16 != 0 || n < 96 || n > 768 {
				t.Fatal("bad allocation", i, n)
			}
			minCount, maxCount = min(minCount, n), max(maxCount, n)
			used += uint64(n)
			region := 0
			if i%w >= 24 && i%w < 40 {
				region = 1
			}
			a, b := fixed.Pixels[i].Beauty().Sub(dense.Pixels[i].Beauty()), allocated.Pixels[i].Beauty().Sub(dense.Pixels[i].Beauty())
			fixedErr[region] += float64(a.Dot(a))
			allocatedErr[region] += float64(b.Dot(b))
		}
		if used != total {
			t.Fatal("budget", used, total)
		}
	}
	t.Logf("paths per frame %d, range %d–%d, dark and slit squared error %v to %v", total, minCount, maxCount, fixedErr, allocatedErr)
	if !(allocatedErr[1] < fixedErr[1] && allocatedErr[0] <= fixedErr[0]+1e-4 && minCount < 192 && maxCount > 192) {
		t.Fatal("ineffective redistribution")
	}
}
