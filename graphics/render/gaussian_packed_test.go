package render

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func TestPackedPLY(t *testing.T) {
	for _, degree := range []int{0, 1, 4, 9, 16} {
		cloud := make([]Gaussian, 521)
		for i := range cloud {
			u := float32(i%256) / 255
			r := mgl32.Vec4{.11, .2, -.3, .1}
			r[i%4] = -1
			g := Gaussian{Position: mgl32.Vec3{float32(i/256)*100 + u, u * u, -u}, Scale: mgl32.Vec3{.1 + u, .2, .23 - u*.12}, Color: mgl32.Vec4{1, 1, 1, u}, Rotation: mgl32.Quat{W: r[0], V: mgl32.Vec3{r[1], r[2], r[3]}}.Normalize()}
			g.SH = make([]mgl32.Vec3, degree)
			for k := range g.SH {
				g.SH[k] = mgl32.Vec3{float32(k) / 10, u - .4, -.5 * u}
			}
			if degree == 0 {
				g.Color = mgl32.Vec4{u, .2, .6, u}
			}
			cloud[i] = g
		}
		data, err := EncodeCompressedPLY(cloud)
		if err != nil {
			t.Fatal(err)
		}
		got, err := DecodeGaussianPLY(data)
		if err != nil || len(got) != len(cloud) {
			t.Fatal(len(got), err)
		}
		t.Logf("%d coefficients, %d bytes for %d splats", degree, len(data), len(got))
		for i, g := range got {
			a := cloud[i]
			if a.Position.Sub(g.Position).Len() > .001 || a.Scale.Sub(g.Scale).Len() > .001 ||
				mgl32.Abs(a.Rotation.Dot(g.Rotation)) < .99999 || mgl32.Abs(a.Color[3]-g.Color[3]) > .002 ||
				len(g.SH) != max(1, degree) {
				t.Fatal(i, a, g)
			}
			if degree == 0 {
				for k := range 3 {
					c := splatLinear(.5 + gaussianDC*g.SH[0][k])
					if mgl32.Abs(c-a.Color[k]) > .005 {
						t.Fatal("color", i, c, a.Color[k])
					}
				}
			}
			for k, x := range a.SH {
				if x.Sub(g.SH[k]).Len() > .028 {
					t.Fatal("SH", i, k, g.SH[k], x)
				}
			}
		}
	}
}

func TestPackedPLYWords(t *testing.T) {
	// External layout with twelve bounds and no SH stream, constructed
	// directly from the bit fields so errors cannot cancel in a round trip.
	var b bytes.Buffer
	fmt.Fprint(&b, "ply\nformat binary_little_endian 1.0\nelement chunk 1\n")
	for _, name := range packedBounds[:12] {
		fmt.Fprintf(&b, "property float %s\n", name)
	}
	fmt.Fprint(&b, "element vertex 1\nproperty uint packed_position\nproperty uint packed_rotation\nproperty uint packed_scale\nproperty uint packed_color\nend_header\n")
	at := b.Len()
	order := binary.LittleEndian
	for _, x := range []float32{-1, -2, -3, 1, 2, 3, 0, 0, 0, 1, 1, 1} {
		b.Write(order.AppendUint32(nil, math.Float32bits(x)))
	}
	for _, x := range []uint32{2047<<21 | 1023<<11, 2<<30 | 512<<20 | 512<<10 | 512, 2047, 0x00ff0080} {
		b.Write(order.AppendUint32(nil, x))
	}
	data := b.Bytes()
	got, err := DecodeGaussianPLY(data)
	if err != nil {
		t.Fatal(err)
	}
	g := got[0]
	if g.Position != (mgl32.Vec3{1, 2, -3}) || g.Rotation.V[1] < .999 || g.Scale[2] != float32(math.E) || g.Color[3] != 128.0/255 || g.SH[0][1] < 1.77 {
		t.Fatal(g)
	}
	q := bytes.Clone(data)
	order.PutUint32(q[at+52:], 0)
	bad := bytes.Clone(data)
	order.PutUint32(bad[at:], math.Float32bits(float32(math.NaN())))
	for _, p := range [][]byte{q, bad, data[:len(data)-1], append(bytes.Clone(data), 0), bytes.Replace(data, []byte("vertex 1"), []byte("vertex 999999999"), 1), bytes.Replace(data, []byte("packed_position"), []byte("packed_color"), 1)} {
		if _, err := DecodeGaussianPLY(p); err == nil {
			t.Fatal("malformed packed PLY accepted")
		}
	}
}

func TestVulkanPackedGaussian(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	s := newStage(t, 64, 64, Config{AntiAliasing: AAOff, DisableRayTracing: true})
	cloud := make([]Gaussian, 300)
	for i := range cloud {
		g := &cloud[i]
		g.Color = mgl32.Vec4{1, 1, 1, .28}
		g.Scale = mgl32.Vec3{.16, .035, .07}
		g.Position = mgl32.Vec3{float32(i%20-10) * .09, float32(i/20-7) * .09, -3 + float32(i%7)*.05}
		g.Rotation = mgl32.QuatRotate(float32(i)*.11, mgl32.Vec3{0, 0, 1})
		g.SH = make([]mgl32.Vec3, 16)
		g.SH[0] = mgl32.Vec3{.54, 0, -.7}
		g.SH[2] = mgl32.Vec3{.18, -.23, .02}
		g.SH[15] = mgl32.Vec3{.1, 0, .28}
	}
	data, err := EncodeCompressedPLY(cloud)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := DecodeGaussianPLY(data)
	if err != nil {
		t.Fatal(err)
	}
	if err = AppendGaussians(s.p, ref); err != nil {
		t.Fatal(err)
	}
	a := s.draw()
	s.p.Billboards = nil
	s.p.GaussianSH = nil
	id, err := s.r.AppendCompressedPLY(s.p, data)
	if err != nil {
		t.Fatal(err)
	}
	defer s.r.DestroyTexture(id)
	s.p.Frame++
	b := s.draw()
	if s.r.instValid != 4*len(cloud) || len(s.p.GaussianSH) != 0 || s.r.dev.Bytes(id.Resource()) > uint64(len(data)+256) {
		t.Fatal("expanded cloud", s.r.instValid)
	}
	compare := func(expanded, packed []byte) {
		t.Helper()
		delta, signal := 0, 0
		for i, c := range expanded {
			delta += int(math.Abs(float64(c) - float64(packed[i])))
			if i%4 == 0 {
				signal += int(c)
			}
		}
		if delta > len(expanded)/10 || signal < 1000 {
			t.Fatal(delta, signal)
		}
	}
	compare(a.Pix, b.Pix)

	// A regular instance sorted between two runs of indices exercises
	// both stride transitions in the shared vertex buffer.
	marker := Gaussian{Position: mgl32.Vec3{0, 0, -2.875}, Scale: mgl32.Vec3{.4, .4, .1}, Color: mgl32.Vec4{0, 0, 1, .9}}
	if err := AppendGaussians(s.p, []Gaussian{marker}); err != nil {
		t.Fatal(err)
	}
	s.p.Frame++
	mixed := s.draw()
	if len(s.r.quadRuns) != 3 || s.r.instValid != 4*len(cloud)+instanceStride || bytes.Equal(b.Pix, mixed.Pix) {
		t.Fatal("mixed packed and regular instances", len(s.r.quadRuns), s.r.instValid)
	}
	s.p.Billboards = nil
	if err := AppendGaussians(s.p, append(ref, marker)); err != nil {
		t.Fatal(err)
	}
	s.p.Frame++
	compare(s.draw().Pix, mixed.Pix)
}
