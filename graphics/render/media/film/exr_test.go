package film

import (
	"bytes"
	"compress/zlib"
	"io"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/graphics/render"
)

// Read the channel list and block offsets from the actual EXR file.
// Keep ID as bits so the test catches an accidental conversion to FLOAT.
func readChannels(t *testing.T, data []byte, w, h int) map[string][]float32 {
	t.Helper()
	var names []string
	ymin := 0
	block := 1
	header := bytes.NewBuffer(data[8:])
	for {
		name, err := header.ReadString(0)
		if err != nil {
			t.Fatal(err)
		}
		if name == "\x00" {
			break
		}
		if _, err = header.ReadString(0); err != nil {
			t.Fatal(err)
		}
		attr := bytes.NewBuffer(header.Next(int(le.Uint32(header.Next(4)))))
		if name == "dataWindow\x00" {
			ymin = int(int32(le.Uint32(attr.Bytes()[4:])))
		}
		if name == "compression\x00" && attr.Bytes()[0] == 3 {
			block = 16
		}
		if name != "channels\x00" {
			continue
		}
		for attr.Len() > 1 {
			channel, err := attr.ReadString(0)
			if err != nil {
				t.Fatal(err)
			}
			channel = strings.TrimSuffix(channel, "\x00")
			kind := le.Uint32(attr.Next(16))
			integer := channel == "ID" || channel == "Glass.ID" || channel == "Samples"
			if integer && kind != 0 || !integer && kind != 2 {
				t.Fatalf("wrong EXR pixel type for %s", channel)
			}
			names = append(names, channel)
		}
	}
	if len(names) == 0 || !slices.IsSorted(names) {
		t.Fatal("invalid EXR channel order", names)
	}
	result := make(map[string][]float32)
	for y := 0; y < h; y += block {
		line := data[le.Uint64(header.Next(8)):]
		size := int(le.Uint32(line[4:]))
		rawSize := 4 * w * len(names) * min(block, h-y)
		if int(int32(le.Uint32(line))) != y+ymin || size > rawSize || block == 1 && size != rawSize {
			t.Fatal("invalid EXR scanline", y)
		}
		line = line[8 : 8+size]
		if size < rawSize {
			z, err := zlib.NewReader(bytes.NewReader(line))
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := io.ReadAll(z)
			if err != nil || z.Close() != nil || len(decoded) != rawSize {
				t.Fatal("decode", len(decoded), err)
			}
			line = make([]byte, rawSize)
			var last byte
			for i, b := range decoded {
				if i == 0 {
					last = b
				} else {
					last += b - 128
				}
				line[2*(i%(rawSize/2))+i/(rawSize/2)] = last
			}
		}
		for range min(block, h-y) {
			for _, name := range names {
				for range w {
					result[name] = append(result[name], math.Float32frombits(le.Uint32(line)))
					line = line[4:]
				}
			}
		}
	}
	return result
}

func TestSeparatePasses(t *testing.T) {
	rgb := func(v float32) mgl32.Vec3 { return mgl32.Vec3{v, v, v} }
	f := &render.ReferenceFrame{Width: 1, Height: 1,
		Pixels: []render.ReferencePixel{{Direct: rgb(1), Indirect: rgb(121), Emission: rgb(5)}},
		Passes: []render.ReferencePasses{{PrimaryMesh: rgb(1), SecondaryMesh: rgb(7), Environment: rgb(16), Scattering: rgb(32), PhotonGather: rgb(64)}},
	}
	var buf bytes.Buffer
	if err := EXR(&buf, f); err != nil {
		t.Fatal(err)
	}
	c := readChannels(t, buf.Bytes(), 1, 1)
	for i, name := range []string{"Direct", "Indirect", "LampEmission", "MeshEmission", "Environment", "Scattering", "PhotonGather"} {
		for _, ch := range []string{"R", "G", "B"} {
			if c[name+"."+ch][0] != float32(uint32(1)<<i) || c[ch][0] != 127 {
				t.Fatalf("%s.%s %+v", name, ch, c)
			}
		}
	}
	f.Passes = f.Passes[:0]
	if err := EXR(&buf, f); err == nil {
		t.Fatal("accepted missing pass data")
	}
}

func TestEXRZIP(t *testing.T) {
	f := &render.ReferenceFrame{Width: 61, Height: 33}
	for i := range f.Width * f.Height {
		f.Pixels = append(f.Pixels, render.ReferencePixel{Object: 0xff800000 + uint32(i), Direct: mgl32.Vec3{float32(i) / 7, -.2, 1048}, Depth: math.Float32frombits(uint32(i)), Sun: 1})
		f.SampleCounts = append(f.SampleCounts, uint32(i+1))
		f.Denoised = append(f.Denoised, mgl32.Vec3{float32(i), .125, -2})
	}
	var plain bytes.Buffer
	if err := EXR(&plain, f); err != nil {
		t.Fatal(err)
	}
	name := t.TempDir() + "/frame.exr"
	if err := publish(name, f, receipt{}, true, frameHeader{}); err != nil {
		t.Fatal(err)
	}
	if ok, err := completed(name, [32]byte{}); !ok || err != nil {
		t.Fatal("compressed receipt", ok, err)
	}
	data, err := os.ReadFile(name)
	if err != nil || len(data) >= plain.Len() {
		t.Fatal("compression", len(data), plain.Len(), err)
	}
	got := readChannels(t, data, f.Width, f.Height)
	for channel, want := range readChannels(t, plain.Bytes(), f.Width, f.Height) {
		if !slices.EqualFunc(got[channel], want, func(a, b float32) bool { return math.Float32bits(a) == math.Float32bits(b) }) {
			t.Fatal("changed channel", channel)
		}
	}
	t.Logf("lossless %d to %d bytes", plain.Len(), len(data))
	var z exrZIP
	incompressible := []byte{4, 3, 2, 1}
	b, err := z.pack(incompressible)
	if err != nil || !bytes.Equal(b, incompressible) {
		t.Fatal("missing raw fallback")
	}
}

func TestDenoisedEXR(t *testing.T) {
	f := &render.ReferenceFrame{Width: 2, Height: 2, Pixels: make([]render.ReferencePixel, 4)}
	for i := range f.Pixels {
		f.Pixels[i] = render.ReferencePixel{
			Direct: mgl32.Vec3{2, 3, 4}, Indirect: mgl32.Vec3{.5, float32(i), 2},
			Emission: mgl32.Vec3{5, 4, .25}, Object: uint32(123456789 + i),
		}
	}
	write := func() map[string][]float32 {
		t.Helper()
		var buf bytes.Buffer
		if err := EXR(&buf, f); err != nil {
			t.Fatal(err)
		}
		return readChannels(t, buf.Bytes(), f.Width, f.Height)
	}
	plain := write()
	f.Denoised = []mgl32.Vec3{{7, 8, 9}, {10, 11, 12}, {13, 14, 15}, {16, 17, 18}}
	clean := write()
	if len(plain) != 27 || len(clean) != 30 {
		t.Fatal("unexpected channel counts", len(plain), len(clean))
	}
	for i, pixel := range f.Pixels {
		for k, name := range []string{"R", "G", "B"} {
			if plain[name][i] != pixel.Beauty()[k] || clean["Raw."+name][i] != plain[name][i] || clean[name][i] != f.Denoised[i][k] {
				t.Fatal("beauty mismatch", i, name)
			}
		}
		if math.Float32bits(clean["ID"][i]) != pixel.Object {
			t.Fatal("lost object ID", i)
		}
	}
	for name, values := range plain {
		if name != "R" && name != "G" && name != "B" && !slices.Equal(values, clean[name]) {
			t.Fatal("changed channel", name)
		}
	}
	f.Denoised = f.Denoised[:3]
	var buf bytes.Buffer
	if EXR(&buf, f) == nil || buf.Len() != 0 {
		t.Fatal("wrote mismatched beauty and raw dimensions")
	}
}

func TestAdaptiveEXR(t *testing.T) {
	f := &render.ReferenceFrame{Width: 2, Height: 1, Pixels: make([]render.ReferencePixel, 2), SampleCounts: []uint32{160, 1 << 24}}
	for range 2 {
		var out bytes.Buffer
		if err := EXR(&out, f); err != nil {
			t.Fatal(err)
		}
		ch := readChannels(t, out.Bytes(), 2, 1)
		for i, want := range f.SampleCounts {
			if got := math.Float32bits(ch["Samples"][i]); got != want {
				t.Fatalf("pixel %d got %d paths, want %d", i, got, want)
			}
		}
		f.Denoised = make([]mgl32.Vec3, 2)
	}
	f.SampleCounts = f.SampleCounts[:1]
	if EXR(&bytes.Buffer{}, f) == nil {
		t.Fatal("accepted incomplete count buffer")
	}
	s, p := scene()
	for _, x := range []float32{-1, 1.1, float32(math.NaN())} {
		err := s.Run(t.Context(), nil, p, t.TempDir(), Job{Adaptive: x})
		if err == nil || !strings.Contains(err.Error(), "adaptive") {
			t.Fatal("invalid adaptive setting", x, err)
		}
	}
}

func TestDenoisePassCount(t *testing.T) {
	s, p := scene()
	for _, job := range []Job{
		{DenoisePasses: -1, Samples: 16},
		{DenoisePasses: 65, Samples: 16},
		{DenoisePasses: 1, Samples: 1},
		{DenoisePasses: 1, Samples: 16, Spectral: true},
	} {
		job.SceneKey, job.Subframes, job.Bounces = "invalid", 1, 2
		if err := s.Run(t.Context(), &render.Renderer{}, p, t.TempDir(), job); err == nil || !strings.Contains(err.Error(), "denoising") {
			t.Fatal("invalid denoise parameters", job, err)
		}
	}
}

func TestGlassChannels(t *testing.T) {
	f := &render.ReferenceFrame{Width: 1, Height: 1, Pixels: []render.ReferencePixel{{Object: 3, Depth: 8}},
		Glass:        []render.ReferenceGlass{{Object: 0xf0123456, Depth: 2, Normal: mgl32.Vec3{0, .6, .8}, Motion: mgl32.Vec2{-4, 3}}},
		SampleCounts: []uint32{5}, Denoised: []mgl32.Vec3{{1, 2, 3}}, Passes: []render.ReferencePasses{{Environment: mgl32.Vec3{7, 0, 0}}}}
	var b bytes.Buffer
	if err := EXR(&b, f); err != nil {
		t.Fatal(err)
	}
	c := readChannels(t, b.Bytes(), 1, 1)
	for name, want := range map[string]float32{"Z": 8, "Motion.X": 0, "Glass.Z": 2, "Glass.N.X": 0, "Glass.N.Y": .6, "Glass.N.Z": .8, "Glass.Motion.X": -4, "Glass.Motion.Y": 3, "Environment.R": 7} {
		if len(c[name]) != 1 || c[name][0] != want {
			t.Errorf("%s: %v, want %g", name, c[name], want)
		}
	}
	if math.Float32bits(c["ID"][0]) != 3 || math.Float32bits(c["Glass.ID"][0]) != f.Glass[0].Object {
		t.Error("wrong identities", c["ID"], c["Glass.ID"])
	}
	f.Glass = nil
	b.Reset()
	if err := EXR(&b, f); err != nil {
		t.Fatal(err)
	}
	if c := readChannels(t, b.Bytes(), 1, 1); c["Glass.ID"] != nil {
		t.Error("glass channels in a scene without glass")
	}
	f.Glass = make([]render.ReferenceGlass, 2)
	if EXR(&b, f) == nil {
		t.Error("accepted glass of another size")
	}
}
