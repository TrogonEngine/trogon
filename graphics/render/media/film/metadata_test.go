package film

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
)

func exrAttribute(t *testing.T, data []byte, name, kind string) []byte {
	t.Helper()
	b := bytes.NewBuffer(data[8:])
	for b.Len() > 0 {
		field, err := b.ReadString(0)
		if err != nil || field == "\x00" {
			break
		}
		typ, err := b.ReadString(0)
		if err != nil {
			t.Fatal(err)
		}
		payload := b.Next(int(le.Uint32(b.Next(4))))
		if field == name+"\x00" {
			if typ != kind+"\x00" {
				t.Fatal(name, typ)
			}
			return payload
		}
	}
	t.Fatalf("missing attribute %s", name)
	return nil
}

func TestFrameHeader(t *testing.T) {
	s, p := scene()
	s.FPS = 24000. / 1001
	s.Tracks[0].Keys[1].Cut = false
	p.Views[0].Lens.Origin[0] = 12345678.125
	j := Job{Subframes: 4, ShutterResponse: []float64{0, 1}, ShutterPhase: -.5, Readout: -.002, Overscan: 4}
	h, err := s.frameHeader(p, j, 1)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := writeEXR(&buf, &render.ReferenceFrame{Width: 72, Height: 56, Pixels: make([]render.ReferencePixel, 72*56)}, nil, h); err != nil {
		t.Fatal(err)
	}
	attr := func(name, kind string) []byte { return exrAttribute(t, buf.Bytes(), name, kind) }
	rate := attr("framesPerSecond", "rational")
	if le.Uint32(rate) != 24000 || le.Uint32(rate[4:]) != 1001 || math.Float64frombits(le.Uint64(attr("trogonOrigin", "v3d"))) != 12345678.125 {
		t.Fatal("rate or origin")
	}
	seconds := 1/s.FPS + .001 + float64(s.Lens.Shutter)/6
	if math.Abs(math.Float64frombits(le.Uint64(attr("trogonCameraTime", "double")))-seconds) > 1e-10 {
		t.Fatal("response centroid")
	}
	var view, proj mgl32.Mat4
	for key, dst := range map[string]*mgl32.Mat4{"worldToCamera": &view, "trogonProjection": &proj} {
		field := attr(key, "m44f")
		for i := range dst {
			dst[i] = math.Float32frombits(le.Uint32(field[4*i:]))
		}
	}
	sample, _, err := s.capturePose(p, j, seconds*s.FPS)
	if err != nil {
		t.Fatal(err)
	}
	v := sample.Views[0]
	for _, point := range []mgl32.Vec4{{0, 0, -4, 1}, {-.5, .4, -3, 1}, {.8, -.3, -6, 1}} {
		a, b := proj.Mul4(view).Mul4x1(point), v.Proj.Mul4(v.View).Mul4x1(point)
		for axis, half := range []float32{32, 24} {
			if mgl32.Abs(half*a[axis]/a[3]-(half+4)*b[axis]/b[3]) > 1e-4 {
				t.Fatalf("projection %v %v", a, b)
			}
		}
	}
	for _, m := range []int{-1, 1 << 29} {
		j.Overscan = m
		if err := s.Run(t.Context(), nil, p, t.TempDir(), j); err == nil {
			t.Fatal("invalid margin")
		}
	}
}

func checkOverscan(t *testing.T, r *render.Renderer, mesh gfx.MeshID) {
	t.Helper()
	s, base := scene()
	s.Tracks = nil
	base.Instances, base.GPUEmitters, base.Lights = nil, nil, nil
	white := mgl32.Vec4{1, 1, 1, 1}
	mat, err := r.CreateMaterial(&gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: white, Emissive: mgl32.Vec3{6, 2, 1}}})
	if err != nil {
		t.Fatal(err)
	}
	defer r.DestroyMaterial(mat)
	// At z=-3.5 the delivery gate has 20 pixels/metre. Put bright
	// checkerboard squares on both sides of every crop boundary.
	for y := -36; y < 40; y += 8 {
		for x := -44; x < 48; x += 8 {
			if ((x+y)/8)&1 != 0 {
				continue
			}
			base.Instances = append(base.Instances, gfx.Instance{Mesh: mesh, Material: mat, Color: white, Transform: mgl32.Translate3D(float32(x)/20, float32(y)/20, -3.5001).Mul4(mgl32.Scale3D(.2, .2, .0001))})
		}
	}
	renderMargin := func(m int) []float32 {
		dir := t.TempDir()
		j := Job{SceneKey: "checker", Subframes: 1, Samples: 4, Bounces: 1, Overscan: m, CompressEXR: m == 8}
		if err := s.Run(t.Context(), r, base, dir, j); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(dir, "00000000.exr"))
		if err != nil {
			t.Fatal(err)
		}
		for name, want := range map[string][4]int{"dataWindow": {-m, -m, 63 + m, 47 + m}, "displayWindow": {0, 0, 63, 47}} {
			box := exrAttribute(t, data, name, "box2i")
			for k, c := range want {
				if int(int32(le.Uint32(box[4*k:]))) != c {
					t.Fatal(name, k, c)
				}
			}
		}
		if out := os.Getenv("TROGON_OVERSCAN_TEST"); out != "" && m == 8 {
			if err := os.WriteFile(out, data, 0600); err != nil {
				t.Fatal(err)
			}
		}
		return readChannels(t, data, 64+2*m, 48+2*m)["Emission.R"]
	}
	a, b := renderMargin(8), renderMargin(16)
	var peak float32
	outside, lit := 0, 0
	for y := range 48 {
		for x := range 64 {
			dx, dy := (float64(x)-31.5)/32, (float64(y)-23.5)/24
			scale := 1 + .1*(dx*dx+dy*dy)
			u, v := int(math.Round(dx*scale*32+31.5)), int(math.Round(dy*scale*24+23.5))
			if u < 0 || u >= 64 || v < 0 || v >= 48 {
				outside++
				if a[(v+8)*80+u+8] > 1 {
					lit++
				}
			}
			peak = max(peak, mgl32.Abs(a[(v+8)*80+u+8]-b[(v+16)*96+u+16]))
		}
	}
	t.Logf("undistorted crop max difference %.6f, %d samples outside delivery including %d lit", peak, outside, lit)
	if peak > .01 || lit < 50 || lit == outside {
		t.Fatal("edge correction lost overscan detail")
	}
}
