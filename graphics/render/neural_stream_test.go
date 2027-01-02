package render

import (
	"bytes"
	"errors"
	"image"
	"io"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/resources/neuraltexture"
)

type neuralCountingReader struct {
	*bytes.Reader
	read int
	fail bool
}

func (r *neuralCountingReader) ReadAt(b []byte, at int64) (int, error) {
	if r.fail {
		return 0, io.ErrUnexpectedEOF
	}
	n, err := r.Reader.ReadAt(b, at)
	r.read += n
	return n, err
}

func TestNeuralStream(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	const side = 1024
	tex := gfx.TextureData{Width: side, Height: side, Format: gfx.FormatRGBA8Unorm}
	for w := side; w > 0; w /= 2 {
		pixels := make([]byte, w*w*4)
		for i := range w * w {
			x, y := i%w, i/w
			copy(pixels[i*4:], []byte{byte(3*x + 7*y), byte(2*x ^ y), byte(x/4 + y/3), 255})
		}
		tex.Mips = append(tex.Mips, pixels)
	}
	payload, err := neuraltexture.Compress(&tex)
	if err != nil {
		t.Fatal(err)
	}
	source := &neuralCountingReader{Reader: bytes.NewReader(payload)}
	s := newStage(t, 64, 64, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	r, p := s.r, s.p
	p.Views[0].Proj = orthoReverseZ(1, 1, .1, 100)
	stream, err := r.NewNeuralStream("terrain", source, 12)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	initial := source.read
	if initial > 8000 || len(r.neural.resident[stream.id].words) > len(payload)/25 {
		t.Fatal("dense startup", initial)
	}
	if _, err = stream.UpdateRegions([]image.Rectangle{image.Rect(-1, 0, 4, 4)}, 0, 1); err == nil {
		t.Fatal("invalid region")
	}
	a := []image.Rectangle{image.Rect(12, 76, 60, 124)}
	pre, err := stream.UpdateRegions(a, 0, 0)
	if err != nil || pre.Pending == 0 || source.read != initial {
		t.Fatal(pre, err)
	}
	source.fail = true
	if bad, e := stream.UpdateRegions(a, 0, 1); !errors.Is(e, io.ErrUnexpectedEOF) || bad.UploadBytes != 0 || bad.Resident != 0 {
		t.Fatal(bad, e)
	}
	source.fail = false
	all, err := r.UploadNeuralBaseColor("all", payload)
	if err != nil {
		t.Fatal(err)
	}
	defer r.DestroyTexture(all)
	white := mgl32.Vec4{1, 1, 1, 1}
	material := func(id gfx.TextureID) gfx.MaterialID {
		d := defaultMaterialDesc()
		d.Features = []string{"UNLIT"}
		d.Textures.BaseColor = id
		m, e := r.CreateMaterial(&d)
		if e != nil {
			t.Fatal(e)
		}
		return m
	}
	fine, full := material(stream.Texture()), material(all)
	defer r.DestroyMaterial(fine)
	defer r.DestroyMaterial(full)
	if err = r.PrewarmMaterials(); err != nil {
		t.Fatal(err)
	}
	var loaded, evicted, worst, changed int
	var upload uint64
	var peak float32
	for frame := range 16 {
		x := 12 + frame*32
		a[0] = image.Rect(x, 76, x+48, 124)
		x0, x1, y0, y1 := float32(x)/side, float32(x+48)/side, float32(76)/side, float32(124)/side
		mesh := s.mesh(&gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Vertices: []float32{
			-1, -1, 0, 0, 0, 1, x0, y1, 1, 0, 0, 1, 1, -1, 0, 0, 0, 1, x1, y1, 1, 0, 0, 1,
			1, 1, 0, 0, 0, 1, x1, y0, 1, 0, 0, 1, -1, 1, 0, 0, 0, 1, x0, y0, 1, 0, 0, 1,
		}, Indices: []uint32{0, 1, 2, 0, 2, 3}})
		draw := func(m gfx.MaterialID) []byte {
			p.Instances = []gfx.Instance{{Mesh: mesh, Material: m, Color: white, Transform: mgl32.Translate3D(0, 0, -2)}}
			p.Frame++
			return s.draw().Pix
		}
		var coarse []byte
		if frame == 0 {
			coarse = draw(fine)
		}
		for step := 0; ; step++ {
			st, e := stream.UpdateRegions(a, 0, 2)
			if e != nil || st.Loaded > 2 || st.Mip != 0 || step > 8 || st.Resident > 12 || st.UploadBytes > 2*(neuralPageBytes+8) {
				t.Fatal(frame, st, e)
			}
			loaded += st.Loaded
			evicted += st.Evicted
			upload += st.UploadBytes
			if st.Pending == 0 {
				break
			}
		}
		repeat, e := stream.UpdateRegions(a, 0, 12)
		if e != nil || repeat.Faults != 0 || repeat.UploadBytes != 0 {
			t.Fatal(repeat, e)
		}
		ref := func() ReferenceFrame {
			f, e := r.TraceReference(t.Context(), p, ReferenceSettings{Samples: 1, Bounces: 1, Scene: true, Centred: true})
			if e != nil {
				t.Fatal(e)
			}
			return *f
		}
		checkRay := frame == 0 || frame == 15
		got := draw(fine)
		var rays ReferenceFrame
		if checkRay {
			rays = ref()
		}
		want := draw(full)
		if checkRay {
			reference := ref()
			for j, v := range rays.Pixels {
				peak = max(peak, v.Albedo.Sub(reference.Pixels[j].Albedo).Len())
			}
		}
		for j, b := range got {
			diff := int(b) - int(want[j])
			worst = max(worst, diff, -diff)
			if frame == 0 && b != coarse[j] {
				changed++
			}
		}
	}
	t.Logf("16 views: %d/%d bytes at startup, %d faults, %d evictions, %d bytes uploaded, largest raster delta %d, ray delta %.7f, %d changed channels", initial, len(payload), loaded, evicted, upload, worst, peak, changed)
	if loaded < 16 || evicted == 0 || source.read != initial+loaded*neuralPageBytes || upload > uint64(len(payload)/8) || worst > 1 || peak > 1e-5 || changed < 3000 {
		t.Fatal("incorrect streaming")
	}
	st, err := stream.UpdateRegions([]image.Rectangle{image.Rect(0, 0, side, side)}, 0, 12)
	if err != nil || st.Mip == 0 || st.Pending != 0 {
		t.Fatal(st, err)
	}
}
