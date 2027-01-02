package appearance

import (
	"math"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestEyeSurfaces(t *testing.T) {
	for _, bad := range []float32{0, -1, float32(math.NaN())} {
		if _, err := BuildEye(bad, 32); err == nil {
			t.Fatal("invalid radius", bad)
		}
	}
	if _, err := BuildEye(.012, 257); err == nil {
		t.Fatal("unbounded sphere")
	}
	for _, segments := range []int{12, 35, 64} {
		e, err := BuildEye(.012, segments)
		if err != nil {
			t.Fatal(err)
		}
		read := func(m gfx.MeshData, ix uint32, offset int) vec {
			j := int(ix)*gfx.MeshFullVertexFloats + offset
			return vec(m.Vertices[j : j+3])
		}
		for _, m := range []gfx.MeshData{e.Sclera, e.Iris, e.Cornea} {
			if len(m.Indices) == 0 || m.Format != gfx.MeshPosNormalUVTangent {
				t.Fatal("empty mesh", m.Label)
			}
			for i := 0; i < len(m.Indices); i += 3 {
				ix := m.Indices[i : i+3]
				a, b, c := read(m, ix[0], 0), read(m, ix[1], 0), read(m, ix[2], 0)
				n, tangent := read(m, ix[0], 3), read(m, ix[0], 8)
				if !(b.Sub(a).Cross(c.Sub(a)).Dot(n) > 0 && n.LenSqr() > .999 && tangent.LenSqr() > .999 && math.Abs(float64(n.Dot(tangent))) < .0001) {
					t.Fatalf("%s triangle %d invalid winding, area or tangent", m.Label, i/3)
				}
			}
		}
		if e.Cornea.Vertices[2] <= .012 || e.Iris.Vertices[2] >= .012 {
			t.Fatal("expected an iris behind a bulging cornea")
		}
		last := len(e.Cornea.Vertices)/gfx.MeshFullVertexFloats - segments - 1
		for j := range segments + 1 {
			rim := read(e.Sclera, uint32(j), 0)
			if read(e.Iris, uint32(1+j), 0) != rim || read(e.Cornea, uint32(last+j), 0) != rim {
				t.Fatalf("mismatched rim at %d", j)
			}
		}
	}
}

func TestCharacterOpticalDefaults(t *testing.T) {
	mats := FacialMaterials()
	if mats["iris"].Params.Optics.IrisDepth <= 0 || mats["hair"].Params.Optics.Strand == false || mats["skin"].Params.Subsurface[0] <= 0 {
		t.Fatal("character optics disabled")
	}
	for label, m := range mats {
		if !m.Params.ValidSurface() {
			t.Errorf("invalid material %s", label)
		}
	}
	for _, kind := range []Fibre{Brow, Fur, Hair} {
		g, err := ImportGroom(strings.NewReader("v 0 0 0\nv 0 -0.2 0\nl 1 2"), kind, .001)
		if err != nil || !g.Material.Params.Optics.Strand || !g.Material.DoubleSided {
			t.Fatal(kind, err)
		}
		for _, m := range []gfx.MeshData{g.Tubes, g.Cards} {
			if m.Vertices[6] != 0 || m.Vertices[len(m.Vertices)-6] != 1 || m.Vertices[9] != -1 {
				t.Fatalf("wrong root-to-tip direction on %s", m.Label)
			}
		}
	}
}
