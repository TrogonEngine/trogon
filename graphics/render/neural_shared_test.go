package render

import (
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/resources/neuraltexture"
)

func propTextures() []*gfx.TextureData {
	props := make([]*gfx.TextureData, 256)
	for i := range props {
		p := make([]byte, 16*16*4)
		for j := range 16 * 16 {
			x, y := j%16, j/16
			p[j*4] = byte(5 + 11*(i%16) + 4*x)
			p[j*4+1] = byte(16 + i/16*10 + 3*y)
			p[j*4+2] = byte(200 - 3*y - 2*x + int(9*math.Cos(float64(i%3+x+y)*.6)))
			p[j*4+3] = 255
		}
		props[i] = &gfx.TextureData{Width: 16, Height: 16, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{p}}
	}
	return props
}

func TestNeuralShared(t *testing.T) {
	props := propTextures()
	data, e := neuraltexture.CompressShared(props)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = neuraltexture.OpenShared(data[:len(data)-1]); e == nil {
		t.Fatal("truncated")
	}
	s, e := neuraltexture.OpenShared(data)
	if e != nil || s.Len() != len(props) {
		t.Fatal(e)
	}
	if _, e = s.Channel(len(props)); e == nil {
		t.Fatal("overrun")
	}
	var total int
	var peak, a, b float64
	for i, p := range props {
		encoded, e := neuraltexture.Compress(p)
		if e != nil {
			t.Fatal(e)
		}
		total += len(encoded)
		independent, e := neuraltexture.Decode(encoded)
		if e != nil {
			t.Fatal(e)
		}
		member, e := s.Channel(i)
		if e != nil {
			t.Fatal(e)
		}
		shared, e := neuraltexture.Decode(member)
		if e != nil {
			t.Fatal(e)
		}
		a += neuralRMS(independent.Mips[0], p.Mips[0])
		diff := neuralRMS(shared.Mips[0], p.Mips[0])
		b += diff
		peak = max(peak, diff)
	}
	t.Logf("%d props: %d to %d bytes, mean RGB RMS %.4f to %.4f, worst shared %.4f", len(props), total, len(data), a/256, b/256, peak)
	if 2*len(data) >= total || peak > 3 {
		t.Fatal("poor shared decoder")
	}
}

func TestNeuralSharedProps(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	s := newStage(t, 256, 256, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	r, p := s.r, s.p
	p.Views[0].Proj = orthoReverseZ(8, 8, .1, 100)
	mesh := neuralSquare(s)
	props := propTextures()
	data, e := neuraltexture.CompressShared(props)
	if e != nil {
		t.Fatal(e)
	}
	shared, e := r.UploadNeuralShared("library", data)
	if e != nil {
		t.Fatal(e)
	}
	if len(r.neural.used) != 1 {
		t.Fatal("duplicated shared payload")
	}
	storage := r.dev.Bytes(r.neural.atlas.Resource())
	lib, e := neuraltexture.OpenShared(data)
	if e != nil {
		t.Fatal(e)
	}
	for _, id := range shared {
		storage += r.dev.Bytes(id.Resource())
	}
	var control []gfx.TextureID
	var bytes uint64
	for i := range props {
		member, e := lib.Channel(i)
		if e != nil {
			t.Fatal(e)
		}
		id, e := r.UploadNeuralBaseColor("split", member)
		if e != nil {
			t.Fatal(e)
		}
		control = append(control, id)
		bytes += uint64(len(member)) + r.dev.Bytes(id.Resource())
	}
	draw := func(ids []gfx.TextureID) ([]byte, int, *ReferenceFrame) {
		p.Instances = nil
		for i, id := range ids {
			d := defaultMaterialDesc()
			d.Features = []string{"UNLIT"}
			d.Textures.BaseColor = id
			m, e := r.CreateMaterial(&d)
			if e != nil {
				t.Fatal(e)
			}
			defer r.DestroyMaterial(m)
			model := mgl32.Translate3D(float32(i%16)-7.5, 7.5-float32(i/16), -3).Mul4(mgl32.Scale3D(.5, .5, 1))
			p.Instances = append(p.Instances, gfx.Instance{Mesh: mesh, Material: m, Transform: model, Color: mgl32.Vec4{1, 1, 1, 1}})
		}
		if e = r.PrewarmMaterials(); e != nil {
			t.Fatal(e)
		}
		p.Frame++
		image := s.draw()
		binds := 0
		for _, c := range r.cmds.Cmds {
			if c.Op == gfx.OpSetBindGroup && c.Slot == groupMaterial {
				binds++
			}
		}
		f, e := r.TraceReference(t.Context(), p, ReferenceSettings{Samples: 1, Bounces: 1, Centred: true, Scene: true})
		if e != nil {
			t.Fatal(e)
		}
		return image.Pix, binds, f
	}
	a, base, ref := draw(control)
	b, used, frame := draw(shared)
	var peak float32
	for i, v := range ref.Pixels {
		peak = max(peak, v.Albedo.Sub(frame.Pixels[i].Albedo).Len())
	}
	t.Logf("resident shared %d vs %d standalone bytes before atlas slack, group-2 binds %d to %d, raster RMS %.5f, ray delta %.6f", storage, bytes, base, used, neuralRMS(a, b), peak)
	if base < 256 || used != base || storage*2 >= bytes || neuralRMS(a, b) > .01 || peak > 1e-5 {
		t.Fatal("incorrect library addresses or binding cost")
	}
	for i, id := range shared {
		if err := r.DestroyTexture(id); err != nil {
			t.Fatal(err)
		}
		if i < 255 && len(r.neural.used) != 257 {
			t.Fatal("premature decoder release")
		}
	}
	if len(r.neural.used) != 256 {
		t.Fatal("leaked shared range")
	}
}
