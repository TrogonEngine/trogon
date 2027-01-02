package render

import (
	"bytes"
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func splatKeys() []GaussianKey {
	a := Gaussian{Position: mgl32.Vec3{-.45, 0, -3}, Scale: mgl32.Vec3{.1, .055, .06}, Color: mgl32.Vec4{1, .3, .15, .35}}
	b := Gaussian{Position: mgl32.Vec3{.45, 0, -3}, Scale: mgl32.Vec3{.3, .055, .06}, Color: mgl32.Vec4{1, .3, .15, .95}, Rotation: mgl32.QuatRotate(math.Pi/2, mgl32.Vec3{0, 0, 1}).Scale(-1)}
	second := a
	second.Position[1] = .55
	second.Color = mgl32.Vec4{0, .4, .8, .7}
	return []GaussianKey{{0, []uint64{9, 12}, []Gaussian{a, second}}, {2, []uint64{12, 9}, []Gaussian{second, b}}}
}

func TestGaussianSequence(t *testing.T) {
	keys := splatKeys()
	keys[0].Cloud[0].Material = &gfx.GaussianMaterial{Normal: mgl32.Vec3{0, 0, 1}, Roughness: .2}
	keys[1].Cloud[1].Material = &gfx.GaussianMaterial{Normal: mgl32.Vec3{0, 1, 0}, Roughness: .8}
	keys[0].Cloud[0].SH = []mgl32.Vec3{{1, 0, 0}}
	keys[1].Cloud[1].SH = []mgl32.Vec3{{0, 0, 1}}
	seq, err := NewGaussianSequence(keys, 4)
	if err != nil {
		t.Fatal(err)
	}
	keys[0].Cloud[0].Material.Roughness = 1
	keys[0].Cloud[0].SH[0][0] = 2
	var p gfx.FramePacket
	for _, seconds := range []float64{1, 3, -1, 5, 1, 9, 1} {
		p.Reset()
		if err := seq.Append(&p, seconds); err != nil {
			t.Fatal(err)
		}
		a, b := p.Billboards[0], p.Billboards[1]
		if a.MotionID != 9 || b.MotionID != 12 || a.Position[0] != 0 || b.Position[1] != .55 || mgl32.Abs(a.HalfSize[0]-float32(math.Sqrt(.05))) > .00001 ||
			a.Right.Sub(mgl32.Vec3{math.Sqrt2 / 2, math.Sqrt2 / 2, 0}).Len() > .00001 || mgl32.Abs(a.Color[3]-.65) > .00001 {
			t.Fatal(seconds, a, b)
		}
		if len(p.GaussianMaterials) != 1 || p.GaussianMaterials[0].Roughness != .5 || p.GaussianSH[0] != (mgl32.Vec3{.5, 0, .5}) {
			t.Fatal(p.GaussianMaterials, p.GaussianSH)
		}
	}
	if err := seq.Append(&p, math.NaN()); err == nil || len(p.Billboards) != 2 {
		t.Fatal("invalid time")
	}
	keys[1].IDs[0] = 9
	if _, err := NewGaussianSequence(keys, 4); err == nil {
		t.Fatal("duplicate ID")
	}
	keys[1].IDs[0] = 123
	if _, err := NewGaussianSequence(keys, 4); err == nil {
		t.Fatal("missing ID")
	}
	keys = splatKeys()
	keys[1].Cloud[1].Color[3] = 0
	seq, err = NewGaussianSequence(keys, 0)
	if err != nil {
		t.Fatal(err)
	}
	p.Reset()
	if err := seq.Append(&p, 10); err != nil || len(p.Billboards) != 1 || p.Billboards[0].MotionID != 12 {
		t.Fatal("zero opacity did not clamp", err)
	}
}

func TestGaussianPlayback(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	const side = 128
	s := newStage(t, side, side, Config{AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
	keys := splatKeys()
	seq, err := NewGaussianSequence(keys, 4)
	if err != nil {
		t.Fatal(err)
	}
	p := s.p
	mid := Gaussian{Position: mgl32.Vec3{0, 0, -3}, Scale: mgl32.Vec3{float32(math.Sqrt(.05)), .055, .06}, Color: mgl32.Vec4{1, .3, .15, .65}, Rotation: mgl32.QuatRotate(math.Pi/4, mgl32.Vec3{0, 0, 1})}
	if err = AppendGaussians(p, []Gaussian{mid, keys[0].Cloud[1]}); err != nil {
		t.Fatal(err)
	}
	ref := s.draw().Pix
	sample := func(tick float64) []byte {
		p.Frame++
		p.Billboards = p.Billboards[:0]
		if err := seq.Append(p, tick); err != nil {
			t.Fatal(err)
		}
		return s.draw().Pix
	}
	var frames [][]byte
	var worst, seam float64
	for i := range 65 {
		image := sample(float64(i) / 16)
		frames = append(frames, image)
		if i == 16 {
			diff := 0
			for k, v := range image {
				diff += max(int(v)-int(ref[k]), int(ref[k])-int(v))
			}
			if diff > 20 || image[4*(side/2*side+side/2)] < 100 {
				t.Fatal("incorrect midpoint", diff)
			}
		}
		if i > 0 {
			var delta float64
			for k, v := range image {
				delta += math.Abs(float64(v) - float64(frames[i-1][k]))
			}
			delta /= float64(len(image))
			worst = max(worst, delta)
			if i == 64 {
				seam = delta
			}
		}
	}
	for _, i := range []int{31, 3, 47, 15, 0, 64, 23, -9, 128} {
		if !bytes.Equal(frames[(i+64)%64], sample(float64(i)/16)) {
			t.Fatal("seek mismatch", i)
		}
	}
	t.Logf("65 frames, largest mean step %.5f bytes, loop step %.5f", worst, seam)
	if worst > 1.5 || worst <= 0 || seam > 1 || !bytes.Equal(frames[0], frames[64]) {
		t.Fatal("loop discontinuity")
	}
}

func TestGaussianPlaybackMotion(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	const side = 96
	s := newStage(t, side, side, Config{AntiAliasing: AATemporal, DisableRayTracing: true, NoBackgroundPrewarm: true})
	p := s.p
	a := Gaussian{Position: mgl32.Vec3{0, 0, -2}, Scale: mgl32.Vec3{.5, .28, .12}, Color: mgl32.Vec4{1, 1, 1, .98}}
	b := a
	b.Position[0] = .4 / p.Views[0].Proj[0]
	seq, err := NewGaussianSequence([]GaussianKey{{0, []uint64{11}, []Gaussian{a}}, {1, []uint64{11}, []Gaussian{b}}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	sample := func(at float64) (float32, float32) {
		p.Frame++
		p.Billboards = p.Billboards[:0]
		if err := seq.Append(p, at); err != nil {
			t.Fatal(err)
		}
		s.draw()
		buf := make([]byte, 8*side*side)
		if err := s.r.dev.ReadTextureRegion(s.r.views[0].taa.velocity, side, side, buf); err != nil {
			t.Fatal(err)
		}
		raw := buf[8*(side/2*side+side/2):]
		return halfValue(raw), halfValue(raw[6:])
	}
	for range 3 {
		sample(0)
	}
	x, tag := sample(.5)
	reset, v := sample(.25)
	t.Logf("velocity %.5f tag %.5f, backward seek %.5f tag %.5f", x, tag, reset, v)
	if !(mgl32.Abs(x+.1) < .002 && mgl32.Abs(tag-float32(math.Sqrt(.05))) < .002 && reset == 0 && v < 0) {
		t.Fatal("invalid tracked velocity or seek history")
	}
}
