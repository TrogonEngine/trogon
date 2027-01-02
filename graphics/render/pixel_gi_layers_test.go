package render

import (
	"slices"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

type readableGIBands struct{ gfx.Device }

func (d readableGIBands) CreateTexture(desc *gfx.TextureDesc) (gfx.TextureID, error) {
	c := *desc
	if strings.HasSuffix(c.Label, ".rt_reflections") {
		c.Usage |= gfx.TextureCopySrc
	}
	return d.Device.CreateTexture(&c)
}

// Three levels with differently coloured luminous ceilings. A narrow
// opening through all three lets the camera see every pane.
func TestPixelGILayers(t *testing.T) {
	const w = 80
	s := causticStage(t, w, w, Config{PixelGI: true})
	s.looksDown(4)
	dev := s.r.dev
	s.r.dev = readableGIBands{dev}
	defer func() { s.r.dev = dev }()
	material, err := s.r.CreateMaterial(&gfx.MaterialDesc{Alpha: gfx.AlphaBlend, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, .35}, Roughness: 1}})
	if err != nil {
		t.Fatal(err)
	}
	pane := gfx.Instance{Mesh: s.mesh(shapes.QuadMesh()), Color: mgl32.Vec4{1, 1, 1, 1}, Material: material}
	var panes []gfx.Instance
	for k := range 3 {
		y := float32(2 - k)
		panel := matte(0)
		panel.Emissive[k] = 3
		for _, x := range []float32{-1.11, 1.11} {
			s.put(shapes.CubeMesh(), panel, mgl32.Vec3{x, y + .83, 0}, mgl32.Vec3{.9, .02, 2})
		}
		pane.Transform = mgl32.Translate3D(0, y, 0).Mul4(mgl32.Scale3D(.18, 1, .34))
		panes = append(panes, pane)
	}
	static := slices.Clone(s.p.Instances)
	type band struct {
		rgb   mgl32.Vec3
		depth float32
	}
	render := func(order []gfx.Instance, count int) ([3]band, mgl32.Vec3) {
		t.Helper()
		s.p.Instances = append(slices.Clone(static), order...)
		s.p.Views[0].Lens.Cut = true
		s.settle(1)
		s.p.Views[0].Lens.Cut = false
		hdr := s.settle(48)
		view := &s.r.views[0]
		if got := view.indirect.layers; int(got) != count || !view.indirect.on {
			t.Fatalf("got %d GI layers (on %v, allocated %dx%d), want %d", got, view.indirect.on, view.bw, view.bh, count)
		}
		rows := int(view.bh) * (pixelGIBands + count)
		raw := make([]byte, 8*w*rows)
		if err := dev.ReadTextureRegion(view.rtRefl, w, uint32(rows), raw); err != nil {
			t.Fatal(err)
		}
		var result [3]band
		for i := range count {
			for y := w/2 - 2; y <= w/2+2; y++ {
				for x := w/2 - 2; x <= w/2+2; x++ {
					at := 8 * ((pixelGIBands+i)*int(view.bh)*w + y*w + x)
					for j := range 3 {
						result[i].rgb[j] += halfValue(raw[at+2*j:]) / 25
					}
					result[i].depth += halfValue(raw[at+6:]) / 25
				}
			}
		}
		return result, around(hdr, w*w/2+w/2, w, 2)
	}
	var single [3]band
	for i := range 3 {
		bands, _ := render(panes[i:i+1], 1)
		single[i] = bands[0]
	}
	stack, a := render(panes, 3)
	slices.Reverse(panes)
	reverse, b := render(panes, 3)
	for i := range 3 {
		c := single[i].rgb
		error1 := stack[i].rgb.Sub(c).Len() / c.Len()
		error2 := reverse[i].rgb.Sub(c).Len() / c.Len()
		t.Logf("depth %.3f, isolated %v, stacked %v, reversed %v, relative errors %.4f %.4f", stack[i].depth, c, stack[i].rgb, reverse[i].rgb, error1, error2)
		if !(c[i] > 1 && c[i] > .7*c.Len() && error1 < .12 && error2 < .12 && mgl32.Abs(stack[i].depth-float32(i+2)) < .01) {
			t.Error("lighting or depth leaked across panes", i)
		}
	}
	t.Log("composite", a, b)
	if a.Sub(b).Len() > .1*a.Len() {
		t.Error("composite changed with submission order")
	}
	for i := range 3 {
		if !(a[i] > .05 && b[i] > .05) {
			t.Error("missing light in composite", i)
		}
	}
	// An allocation for two layers should retain those in front.
	v := &s.r.views[0]
	s.r.limits.MaxStorageBufferBindingSize = pixelGIBlendBytes(v.bw, v.bh, 2)
	reduced, _ := render(panes, 2)
	if !(reduced[0].rgb[0] > 1 && reduced[1].rgb[1] > 1) {
		t.Fatal("wrong reduced layers")
	}
}

// Glass that comes and goes, here behind the camera, leaves the light that
// the opaque scene has gathered alone.
func TestPixelGIKeepsLightWithNewLayers(t *testing.T) {
	s := newIndirectStage(t, 160, 120, Config{NoBackgroundPrewarm: true, AntiAliasing: AAOff, PixelGI: true})
	indirectRoom(s)
	glass, err := s.r.CreateMaterial(&gfx.MaterialDesc{Alpha: gfx.AlphaBlend, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, .3}, Roughness: 1}})
	if err != nil {
		t.Fatal(err)
	}
	room := slices.Clone(s.p.Instances)
	ref := s.settle(96)
	gap := func() float32 {
		var d, sum float32
		for i, c := range s.settle(1) {
			d, sum = d+c.Sub(ref[i]).Len(), sum+ref[i].Len()
		}
		return d / sum
	}
	steady := max(gap(), gap(), gap())
	view := &s.r.views[0].indirect
	pane := room[0]
	pane.Material = glass
	for _, count := range []int{1, 3, 0} {
		s.p.Instances = slices.Clone(room)
		for k := range count {
			pane.Transform = mgl32.Translate3D(float32(k), 0, 30).Mul4(mgl32.Scale3D(.1, .1, .1))
			s.p.Instances = append(s.p.Instances, pane)
		}
		if count == 0 {
			view.spare = pixelGISpare // the wait is over
		}
		if e := max(gap(), gap()); e > 2*steady+.005 || int(view.layers) != count {
			t.Errorf("%d panes, %d layers: error %.4f, was %.4f", count, view.layers, e, steady)
		}
	}
	pane.Transform = mgl32.Translate3D(0, 0, 30)
	s.p.Instances = append(slices.Clone(room), pane)
	s.settle(1)
	s.p.Instances = room
	buf := view.buf
	if s.settle(1); view.buf != buf || view.layers != 1 {
		t.Error("made new targets when the pane went away for a moment")
	}
}

func TestPixelGILayerLimits(t *testing.T) {
	var r Renderer
	target := &viewTargets{bw: 1280, bh: 720}
	r.blended = []batch{{count: pixelGIMaxBlend + 1}}
	r.limits.MaxBufferSize = 256 << 20
	for n := uint32(0); n <= pixelGIMaxBlend; n++ {
		for _, limit := range []string{"storage", "height", "dispatch"} {
			r.limits.MaxStorageBufferBindingSize = r.limits.MaxBufferSize
			r.limits.MaxTextureDimension2D = 8192
			r.limits.MaxComputeWorkgroupsPerDimension = 65535
			switch limit {
			case "storage":
				r.limits.MaxStorageBufferBindingSize = pixelGIBlendBytes(target.bw, target.bh, n)
			case "height":
				r.limits.MaxTextureDimension2D = uint64(target.bh) * (pixelGIBands + uint64(n))
			case "dispatch":
				r.limits.MaxComputeWorkgroupsPerDimension = uint64(1 + n)
			}
			if got := r.pixelGILayers(target); got != n {
				t.Fatalf("%s allows %d layers, got %d", limit, n, got)
			}
		}
	}
}
