package appearance

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// cheek is a square of skin, 4 cm wide, on two joints.
func cheek() *gfx.MeshData {
	m := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Indices: []uint32{0, 1, 2, 0, 2, 3}}
	for i, p := range [4][2]float32{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
		m.Vertices = append(m.Vertices, p[0]*.02, p[1]*.02, 0, 0, 0, 1, (p[0]+1)/2, (p[1]+1)/2, 1, 0, 0, 1)
		m.Skin = append(m.Skin, gfx.Influence{Joints: [4]uint16{uint16(i % 2)}, Weights: [4]float32{1}})
	}
	m.Morphs = []gfx.MorphTarget{{Vertices: []uint32{1, 2}, Position: [][3]float32{{0, 0, .01}, {0, 0, .01}}}}
	return m
}

func fuzzCount(m *gfx.MeshData, in func(p vec) bool) (n int) {
	for i := 0; i < len(m.Vertices); i += 12 * 2 * (fuzzRings + 1) {
		if in(vec(m.Vertices[i:])) {
			n++
		}
	}
	return n
}

func TestFuzzRegions(t *testing.T) {
	left, right := func(p vec) bool { return p[0] < 0 }, func(p vec) bool { return p[0] >= 0 }
	m, mat, err := Fuzz(cheek(), FuzzStyle{Density: 200})
	if err != nil {
		t.Fatal(err)
	}
	if l, r := fuzzCount(m, left), fuzzCount(m, right); l+r < 3190 || l+r > 3210 || max(l-r, r-l) > 200 {
		t.Errorf("%d and %d hairs grow on 16 cm²", l, r)
	}
	if mat.Shader != gfx.ShaderFuzz || mat.Alpha != gfx.AlphaBlend || !mat.NoCastShadows {
		t.Errorf("the material is %+v", mat)
	}
	bare, _, err := Fuzz(cheek(), FuzzStyle{Density: 200, Regions: []FuzzRegion{{Center: vec{-.02, 0, 0}, Radius: .02}, {Center: vec{.02, 0, 0}, Radius: .02, Density: 3, Length: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	near := func(x float32) func(vec) bool {
		return func(p vec) bool { return p.Sub(vec{x, 0, 0}).Len() < .009 }
	}
	if n := fuzzCount(bare, near(-.02)); n != 0 {
		t.Errorf("%d hairs in a bare region", n)
	}
	if a, b := fuzzCount(m, near(.02)), fuzzCount(bare, near(.02)); float64(b) < 2.4*float64(a) || float64(b) > 3.6*float64(a) {
		t.Errorf("%d hairs became %d in a region with three times as many", a, b)
	}
	mask := gfx.TextureData{Width: 2, Height: 1, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{{0, 255, 0, 255, 255, 255, 0, 255}}}
	half, _, err := Fuzz(cheek(), FuzzStyle{Density: 200, Map: &mask})
	if err != nil {
		t.Fatal(err)
	}
	if l, r := fuzzCount(half, left), fuzzCount(half, right); l != 0 || r < 1400 {
		t.Errorf("the map leaves %d and %d hairs", l, r)
	}
	// Hairs stand off the skin, lie down and keep their length.
	for i := 0; i < len(m.Vertices); i += 12 * 2 * (fuzzRings + 1) {
		root, tip := vec(m.Vertices[i:]), vec(m.Vertices[i+12*2*fuzzRings:])
		if l := tip.Sub(root).Len(); tip[2] <= root[2] || l > .0021 || l < .0008 {
			t.Fatalf("a hair goes from %v to %v", root, tip)
		}
	}
	for _, s := range []FuzzStyle{{Density: -1}, {Length: float32(math.NaN())}, {Density: 2000, Regions: []FuzzRegion{{Radius: 1, Density: 100, Length: 1}}}, {Color: vec{2}}, {Map: &gfx.TextureData{}}} {
		if _, _, err := Fuzz(cheek(), s); err == nil {
			t.Errorf("%+v is accepted", s)
		}
	}
}

// The hairs stay on the skin when it bends and smiles.
func TestFuzzFollows(t *testing.T) {
	m, _, err := Fuzz(cheek(), FuzzStyle{Density: 200})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Skin) != len(m.Vertices)/12 || len(m.Morphs) != 1 || len(m.Morphs[0].Vertices) != len(m.Skin) {
		t.Fatalf("%d influences and %d morphs for %d points", len(m.Skin), len(m.Morphs), len(m.Vertices)/12)
	}
	for i, in := range m.Skin {
		root := i - i%(2*(fuzzRings+1))
		// Joint 1 has the right side, and the morph lifts it by a centimetre.
		want := m.Vertices[12*root]/.04 + .5
		var got float32
		for j, w := range in.Weights {
			if in.Joints[j] == 1 {
				got += w
			}
		}
		// The diagonal shares joints in another way than a square would.
		if lift := m.Morphs[0].Position[i][2]; mgl32.Abs(lift-.01*want) > 1e-5 || got < 0 || got > 1.0001 {
			t.Fatalf("at %v the hair rises by %v, and joint 1 has %v", want, lift, got)
		}
	}
	if len(m.LODs) != 2 || len(m.LODs[0].Indices) >= len(m.Indices)/3 || len(m.LODs[1].Indices) >= len(m.LODs[0].Indices)/3 {
		t.Error("the coarse levels do not hold fewer hairs")
	}
	for _, l := range m.LODs {
		for _, i := range l.Indices {
			if rank := m.Vertices[12*i+11]; rank*l.Error > gfx.FuzzPixel*1.2 {
				t.Fatalf("a level with an error of %v holds a hair of rank %v", l.Error, rank)
			}
		}
	}
}
