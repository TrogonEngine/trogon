package render

import (
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestGaussianMoments(t *testing.T) {
	var m splatMoments
	rot := mgl32.QuatRotate(1.1, mgl32.Vec3{1, 2, 3}.Normalize())
	g := Gaussian{Position: mgl32.Vec3{1, 2, 0}, Scale: mgl32.Vec3{.3, .05, .01}, Color: mgl32.Vec4{1, 1, 1, .5}, Rotation: rot, SH: []mgl32.Vec3{{.1, .2, .3}}}
	m.add(g, 1)
	g.Position = mgl32.Vec3{-1, -2, 0}
	m.add(g, 1)
	coarse := m.ellipsoid()
	if coarse.Position.Len() > .0001 || coarse.SH[0] != g.SH[0] {
		t.Fatal(coarse)
	}
	var check splatMoments
	check.add(coarse, 1)
	for i := range 3 {
		for j := range 3 {
			if math.Abs(m.covariance[i][j]-check.covariance[i][j]) > 2e-6 {
				t.Fatal(m.covariance, check.covariance)
			}
		}
	}
	h, err := NewGaussianHierarchy([]Gaussian{g, g})
	if err != nil {
		t.Fatal(err)
	}
	g.SH[0][0] = 1
	p := gfx.FramePacket{Views: []gfx.View{{View: mgl32.Translate3D(1, 2, -1000), Proj: gfx.PerspectiveReverseZ(1, 1, .1), Width: 128, Height: 128}}}
	if err = h.Append(&p, 2); err != nil || len(p.Billboards) != 1 || p.GaussianSH[0][0] != .1 {
		t.Fatal(err, p.GaussianSH)
	}
	p.Views = append(p.Views, p.Views[0])
	p.Views[1].View = mgl32.Translate3D(1, 2, -1)
	p.Billboards = nil
	if err = h.Append(&p, 2); err != nil || len(p.Billboards) != 2 {
		t.Fatal(err, len(p.Billboards))
	}
	if err = h.Append(&p, -1); err == nil || len(p.Billboards) != 2 {
		t.Fatal("invalid radius")
	}
}

func splatBuildings() []Gaussian {
	var cloud []Gaussian
	for row := -1; row <= 1; row++ {
		for col := -2; col <= 2; col++ {
			for i := range 32 * 32 {
				x, y := i%32, i/32
				pos := mgl32.Vec3{float32(col)*.8 + (float32(x)-15.5)*.02, float32(row)*.8 + (float32(y)-15.5)*.02, -.1 * float32(col*col+row*row)}
				tint := mgl32.Vec4{.1, .12, .16, .34}
				if x%8 >= 2 && x%8 <= 5 && y%8 >= 2 && y%8 <= 5 {
					tint = mgl32.Vec4{1, .78, .38, .34}
				}
				cloud = append(cloud, Gaussian{Position: pos, Scale: mgl32.Vec3{.012, .012, .004}, Color: tint})
			}
		}
	}
	return cloud
}

func TestGaussianApproach(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	const side = 160
	s := newStage(t, side, side, Config{AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
	cloud := splatBuildings()
	h, err := NewGaussianHierarchy(cloud)
	if err != nil {
		t.Fatal(err)
	}
	p := s.p
	var prev []int
	var worst, peak float64
	for i := range 26 {
		dist := float32(16 * math.Pow(.87, float64(i)))
		p.Views[0].View = mgl32.Translate3D(0, 0, -dist)
		draw := func(limit float32) ([]byte, int, float64) {
			p.Frame++
			p.Billboards, p.GaussianSH = p.Billboards[:0], p.GaussianSH[:0]
			if err := h.Append(p, limit); err != nil {
				t.Fatal(err)
			}
			pix := s.draw().Pix
			edge := 0.0
			for j := 4; j < len(pix); j += 4 {
				if (j/4)%side != 0 {
					edge += math.Abs(float64(pix[j]) - float64(pix[j-4]))
				}
			}
			return pix, len(s.r.quadOrder), edge
		}
		ref, full, e0 := draw(0)
		lod, count, e1 := draw(1.5)
		delta := make([]int, len(lod)/4)
		var mae, jump float64
		for j := range delta {
			delta[j] = int(lod[4*j]) - int(ref[4*j])
			mae += math.Abs(float64(delta[j]))
			if prev != nil {
				jump += math.Abs(float64(delta[j] - prev[j]))
			}
		}
		prev = delta
		mae /= side * side
		jump /= side * side
		worst = max(worst, mae)
		peak = max(peak, jump)
		t.Logf("%.2f m, %d/%d, edge %.3f, mean error %.3f, transition residual %.3f", dist, count, full, e1/e0, mae, jump)
		if e0 == 0 || e1 < e0*.72 || e1 > e0*1.3 || i == 0 && count > full/2 || i == 25 && (count != full || mae != 0) {
			t.Fatal("detail coverage or contrast", i)
		}
	}
	if worst > 3 || peak > 3 {
		t.Fatal("level transition", worst, peak)
	}
}
