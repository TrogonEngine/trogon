package render

import (
	"encoding/binary"
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestLensPrescription(t *testing.T) {
	// A 50 mm plano-convex lens at 1 m needs 52.632 mm reduced
	// distance on the sensor side. The 6 mm in glass counts as 4.
	c := ReferenceSettings{Lens: []LensSurface{{Distance: 2, ClearRadius: 10, Index: 1.5}, {Distance: 6, Radius: -25, ClearRadius: 10, Index: 1}}}
	v := gfx.View{Lens: gfx.Lens{FStop: 4, FocusDistance: 1}}
	b, err := c.lensTable(v)
	if err != nil {
		t.Fatal(err)
	}
	gap := math.Float32frombits(binary.LittleEndian.Uint32(b[4:]))
	if math.Abs(float64(gap)-(1000./19-6)) > 1e-4 {
		t.Fatal(gap)
	}
	c.Lens[1].Distance = 1
	if _, err = c.lensTable(v); err == nil {
		t.Fatal("crossing surfaces")
	}
	c.Lens = Doublet()
	v.Lens.FocusDistance = .01
	if _, err = c.lensTable(v); err == nil {
		t.Fatal("focus inside focal distance")
	}
}

func TestPhysicalLens(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	const n = 96
	s := newStage(t, n, n, Config{NoBackgroundPrewarm: true, AntiAliasing: AAOff})
	p := s.p
	p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Transform: mgl32.Translate3D(0, 0, -.201).Mul4(mgl32.Scale3D(.018, .018, .001)), Color: mgl32.Vec4{1, 1, 1, 1}}}
	p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, 0, -1}, Color: mgl32.Vec3{1, 1, 1}}
	c := ReferenceSettings{Mattes: true, Samples: 64, Bounces: 1, Seed: 19}
	camera := StandardCamera()
	camera.Aperture = 4
	trace := func(focus float32) (int, float32) {
		camera.Focus = focus
		if err := camera.Apply(&p.Views[0], 24, nil); err != nil {
			t.Fatal(err)
		}
		frame, err := s.r.TraceReference(t.Context(), p, c)
		if err != nil {
			t.Fatal(err)
		}
		mixed := 0
		for _, hits := range frame.Coverage {
			if len(hits) > 0 && hits[0].Weight > .05 && hits[0].Weight < .95 {
				mixed++
			}
		}
		return mixed, frame.Pixels[n*n/2+n/2].Direct[0]
	}
	_, bare := trace(.2)
	c.Lens = Doublet()
	sharp, centre := trace(.2)
	wide, _ := trace(3)
	camera.Aperture = 12
	narrow, _ := trace(3)
	c.Spectral = true
	spectral, signal := trace(.2)
	t.Logf("partially covered pixels: focused %d, defocused f/4 %d, f/12 %d, spectral %d. On-axis transmission %.4f", sharp, wide, narrow, spectral, centre/bare)
	if !(wide > sharp*2 && narrow < wide && centre/bare > .8 && centre/bare < .87 && signal > 0 && spectral < wide) {
		t.Fatal("unexpected lens response")
	}
}

func TestNearlyFlatLensIntersection(t *testing.T) {
	view := gfx.View{Width: 1280, Height: 720, Proj: gfx.PerspectiveReverseZ(1, 16./9, .1)}
	view.Lens.FocusDistance, view.Lens.FStop = 5, 4
	lens := []LensSurface{
		{Distance: 3, Radius: 1e6, ClearRadius: 100, Index: 1.5, Abbe: 52},
		{Distance: .006, Radius: -1e6, ClearRadius: 100, Index: 1},
	}
	c := ReferenceSettings{Lens: append(lens, Doublet()...)}
	if _, err := c.lensTable(view); err == nil {
		t.Error("accepted crossing surfaces: edge offset 0.010 mm exceeds spacing 0.006 mm")
	}
	c.Lens[1].Distance = .012
	if _, err := c.lensTable(view); err != nil {
		t.Fatal("valid gap", err)
	}
}
