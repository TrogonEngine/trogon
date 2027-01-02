package surfaces

import (
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestHeightLayersAndDisplacement(t *testing.T) {
	base, _ := Generate(Clay, 32)
	coat, _ := Generate(Brass, 32)
	mask := make([]byte, 32*32)
	mask[1] = 255
	mask[2], mask[3] = 128, 128
	base.Packed.Mips[0][8], coat.Packed.Mips[0][8] = 0, 255
	base.Packed.Mips[0][12], coat.Packed.Mips[0][12] = 255, 0
	mixed, err := base.Blend(Layer{coat, mask, 1, 1})
	if err != nil {
		t.Fatal(err)
	}
	packed := mixed.Packed.Mips[0]
	if packed[2] != 0 || packed[6] != 255 || packed[10] != 255 || packed[14] != 0 || len(mixed.Normal.Mips) != 6 {
		t.Fatal("height mask", packed[:16])
	}
	if _, err = base.Blend(Layer{coat, mask[:4], 1, 1}); err == nil {
		t.Fatal("accepted short mask")
	}
	src := gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Indices: []uint32{0, 1, 2}}
	for i, p := range []mgl32.Vec3{{}, {0, 0, 1}, {1, 0, 0}} {
		src.Vertices = append(src.Vertices, p[0], p[1], p[2], 0, 1, 0, (float32(i)+.5)/32, .5/32, 1, 0, 0, 1)
	}
	rest := slices.Clone(src.Vertices)
	displaced, err := mixed.Displace(src, .1, 0)
	if err != nil || !slices.Equal(src.Vertices, rest) || displaced.Vertices[25] != .1 {
		t.Fatal("displacement", displaced, err)
	}
	v := displaced.Vertices
	n := mgl32.Vec3(v[3:6])
	if mgl32.Abs(n.Len()-1) > 1e-5 || mgl32.Abs(n.Dot(mgl32.Vec3(v[8:11]))) > 1e-5 {
		t.Fatal("basis", v[:12])
	}
	src.Indices[0] = 100
	if _, err = mixed.Displace(src, 1, 0); err == nil {
		t.Fatal("invalid index")
	}
}

// The vertices of a UV seam keep one normal, those of a hard edge their own.
func TestDisplaceKeepsSeamsSmooth(t *testing.T) {
	grey := make([]byte, 4*32*32)
	for i := range grey {
		grey[i] = 128
	}
	flat, err := SquareTexture("flat", 32, grey, false)
	if err != nil {
		t.Fatal(err)
	}
	tube, block := gfx.MeshData{Format: gfx.MeshPosNormalUVTangent}, gfx.MeshData{Format: gfx.MeshPosNormalUVTangent}
	if err := (Tube{Path: []vec{{}, {1, 0, 0}, {2, 0, 0}}, Radius: .5, Sides: 16}).AppendTo(&tube); err != nil {
		t.Fatal(err)
	}
	if err := (RoundedBlock{Half: vec{1, 1, 1}, Radius: .1}).AppendTo(&block); err != nil {
		t.Fatal(err)
	}
	// Two sides of a folded sheet.
	fold := gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Indices: []uint32{0, 1, 2, 3, 4, 5}}
	for i, p := range []vec{{}, {0, 0, 1}, {1, 0, 0}, {}, {0, 1, 0}, {0, 0, 1}} {
		n := vec{0, 1, 0}
		if i > 2 {
			n = vec{1, 0, 0}
		}
		fold.Vertices = append(fold.Vertices, p[0], p[1], p[2], n[0], n[1], n[2], 0, 0, 0, 0, 1, 1)
	}
	for name, src := range map[string]gfx.MeshData{"tube": tube, "block": block, "fold": fold} {
		src.LODs = nil
		out, err := (Set{Packed: flat}).Displace(src, .05, .25)
		if err != nil {
			t.Fatal(err)
		}
		pairs := 0
		for i := 0; i < len(src.Vertices); i += 12 {
			for j := 0; j < i; j += 12 {
				a, b := src.Vertices[i:], src.Vertices[j:]
				if vec(a[:3]).Sub(vec(b[:3])).Len() > 1e-5 {
					continue
				}
				pairs++
				before := vec(a[3:6]).Dot(vec(b[3:6]))
				after := vec(out.Vertices[i+3 : i+6]).Dot(vec(out.Vertices[j+3 : j+6]))
				if (before > .9999) != (after > .9999) {
					t.Fatalf("%s: two normals at %v had the cosine %v, now %v", name, a[:3], before, after)
				}
			}
		}
		if pairs == 0 {
			t.Fatalf("%s has no seam", name)
		}
	}
}

func TestSeasonalPlant(t *testing.T) {
	plant := Plant{Seed: 42, Rest: gfx.Instance{Transform: mgl32.Ident4(), MotionID: 53, Color: mgl32.Vec4{1, 1, 1, 1}}}
	plant.Step(.08, []Sweep{{From: mgl32.Vec2{0, -2}, To: mgl32.Vec2{0, 2}, Radius: .3}})
	var p gfx.FramePacket
	plant.Append(&p, .25, .7)
	if p.Instances[0].Transform[6] <= 0 || plant.Rest.Transform != mgl32.Ident4() {
		t.Fatal("missed swept contact")
	}
	plant.Step(3, nil)
	for _, season := range []float64{.61, .8, 1.25} {
		plant.Append(&p, season, .7)
	}
	if len(p.Instances) != 3 || p.Instances[1].Color[1] >= .75 || p.Instances[2] != plant.Rest {
		t.Fatal(p.Instances)
	}
	plant.Evergreen = true
	plant.Append(&p, .8, .7)
	if len(p.Instances) != 4 {
		t.Fatal("evergreen shed foliage")
	}
}

func TestPlantInCurrent(t *testing.T) {
	p := Plant{Rest: gfx.Instance{Transform: mgl32.Ident4()}}
	p.StepWithCurrent(1, nil, mgl32.Vec2{0, 1}, 1)
	if mgl32.Abs(p.Bend.Lean[1]-.5) > .001 {
		t.Fatal(p.Bend)
	}
	p.StepWithCurrent(1, []Sweep{{From: mgl32.Vec2{-1, 0}, To: mgl32.Vec2{1, 0}, Radius: .5}}, mgl32.Vec2{0, 1}, 1)
	if p.Bend.Lean[0] < .999 || mgl32.Abs(p.Bend.Lean[1]) > .001 {
		t.Fatal("contact", p.Bend)
	}
	p.StepWithCurrent(2, nil, mgl32.Vec2{0, 1}, 0)
	if p.Bend.Lean != (mgl32.Vec2{}) {
		t.Fatal("recovery", p.Bend)
	}
}

// A bumpy finish must stay rough in its smaller mips after a blend too.
func TestBlendKeepsDistantRoughness(t *testing.T) {
	const n = 4
	pix := func(a, b [4]byte) []byte {
		out := make([]byte, 0, 4*n*n)
		for i := range n * n {
			if i%2 == 0 {
				out = append(out, a[:]...)
			} else {
				out = append(out, b[:]...)
			}
		}
		return out
	}
	grey := pix([4]byte{128, 40, 0, 255}, [4]byte{128, 40, 0, 255})
	bumpy := Set{squareTexture("c", n, grey, true), squareTexture("p", n, grey, false), squareTexture("n", n, pix([4]byte{218, 128, 218, 255}, [4]byte{38, 128, 218, 255}), false)}
	out, err := bumpy.Blend()
	if err != nil {
		t.Fatal(err)
	}
	for level := 1; level < len(out.Packed.Mips); level++ {
		if rough, normal := out.Packed.Mips[level][1], out.Normal.Mips[level]; rough < 100 || normal[2] < 254 {
			t.Errorf("mip %d: roughness %d, normal %v", level, rough, normal[:3])
		}
	}
	if out.Packed.Mips[0][1] != 40 {
		t.Error("the full size changed", out.Packed.Mips[0][:4])
	}
}
