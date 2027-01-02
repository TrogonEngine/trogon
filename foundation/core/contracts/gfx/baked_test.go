package gfx

import (
	"errors"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func bakedQuad() *MeshData {
	m := &MeshData{Format: MeshPosNormalUVTangent, Indices: []uint32{0, 1, 2, 0, 2, 3}}
	for _, p := range [][2]float32{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
		m.Vertices = append(m.Vertices, p[0], p[1], 0, 0, 0, 1, p[0], p[1], 1, 0, 0, 1)
	}
	return m
}

func TestBakeSkin(t *testing.T) {
	m := bakedQuad()
	for i := range 4 {
		in := Influence{Weights: [4]float32{1}}
		if i > 1 {
			in = Influence{Joints: [4]uint16{0, 1}, Weights: [4]float32{.5, .5}}
		}
		m.Skin = append(m.Skin, in)
	}
	turn := mgl32.HomogRotate3DY(.7).Mul4(mgl32.Scale3D(1, 2, .5))
	poses := []mgl32.Mat4{mgl32.Ident4(), mgl32.Ident4(), turn, turn, mgl32.Translate3D(0, 0, 4), mgl32.Ident4()}
	out, err := BakeSkin(m, []SkinClip{{Name: "a", Rate: 2, Joints: 2, Matrices: poses[:4]}, {Name: "b", Rate: 30, Loop: true, Joints: 2, Matrices: poses[4:]}})
	if err != nil {
		t.Fatal(err)
	}
	b := out.Baked
	if out.Skin != nil || m.Skin == nil || b.Validate(4) != nil || len(b.Data) != 3*4*BakedWords || b.Clips[1].First != 2 || b.Find("b") != 1 || b.Find("c") != -1 {
		t.Fatalf("baked %+v", b)
	}
	if got := []float32{b.Clips[0].Seconds(), b.Clips[1].Seconds()}; got[0] != .5 || got[1] != 1./30 {
		t.Fatalf("clips last %v", got)
	}
	near := func(what string, a, b mgl32.Vec3, e float32) {
		t.Helper()
		if a.Sub(b).Len() > e {
			t.Fatalf("%s: %v, want %v", what, a, b)
		}
	}
	// The turned step squashes the quad, and its normal stays square to it.
	p, n := b.At(0, 1, 2)
	near("position", p, turn.Mul4x1(mgl32.Vec4{1, 1, 0, 1}).Vec3(), 1e-4)
	near("normal", n, mgl32.Vec3{float32(math.Sin(.7)), 0, float32(math.Cos(.7))}, 1e-4)
	p, _ = b.At(1, 2, 0)
	near("whole weight", p, mgl32.Vec3{-1, -1, 4}, 1e-4)
	p, _ = b.At(1, 2, 3)
	near("half weight", p, mgl32.Vec3{-1, 1, 2}, 1e-4)
	if lo, hi := b.Bounds(); hi[2] != 4 || lo[1] != -2 {
		t.Fatalf("bounds %v to %v", lo, hi)
	}
	tangent := bakedTangent(b.Data[(1*4+2)*BakedWords:])
	near("tangent", tangent, mgl32.Vec3{float32(math.Cos(.7)), 0, -float32(math.Sin(.7))}, 1e-3)
}

func TestBakeRefuses(t *testing.T) {
	m := bakedQuad()
	step := func(int, *VertexStep) error { return nil }
	for name, c := range map[string]VertexClip{
		"no steps": {Rate: 1, Step: step}, "no rate": {Steps: 1, Step: step}, "no source": {Steps: 1, Rate: 1},
		"a failed step": {Steps: 1, Rate: 1, Step: func(int, *VertexStep) error { return errors.New("no") }},
		"a vertex nowhere": {Steps: 1, Rate: 1, Step: func(_ int, out *VertexStep) error {
			out.Positions[1][2] = float32(math.NaN())
			return nil
		}},
		"too few vertices": {Steps: 1, Rate: 1, Step: func(_ int, out *VertexStep) error {
			out.Positions = out.Positions[:2]
			return nil
		}},
	} {
		if _, err := BakeVertices(m, []VertexClip{c}); err == nil {
			t.Errorf("%s was baked", name)
		}
	}
	if _, err := BakeSkin(m, []SkinClip{{Rate: 1, Joints: 1, Matrices: []mgl32.Mat4{{}}}}); err == nil {
		t.Error("a mesh without a skin was baked")
	}
	b, err := BakeVertices(m, []VertexClip{{Steps: 2, Rate: 1, Step: step}})
	if err != nil {
		t.Fatal(err)
	}
	for name, spoil := range map[string]func(*BakedMotion){
		"steps": func(b *BakedMotion) { b.Clips[0].Steps = 3 }, "data": func(b *BakedMotion) { b.Data = b.Data[:7] },
		"rate": func(b *BakedMotion) { b.Clips[0].Rate = 0 }, "box": func(b *BakedMotion) { b.Clips[0].Max[1] = -1 },
		"clips": func(b *BakedMotion) { b.Clips = nil },
	} {
		bad := *b
		bad.Clips = append([]BakedClip(nil), b.Clips...)
		spoil(&bad)
		if bad.Validate(4) == nil {
			t.Errorf("a motion with bad %s is valid", name)
		}
	}
	if b.Validate(5) == nil {
		t.Error("a motion for other vertices is valid")
	}
}

// The turn of the tangent around the normal survives, as the shader decodes
// it.
func TestBakedTangents(t *testing.T) {
	c := BakedClip{Max: mgl32.Vec3{1, 1, 1}}
	for i := range 400 {
		s, z := math.Sincos(float64(i) * 1.7)
		a := float64(i) * 2.399963
		n := mgl32.Vec3{float32(s * math.Cos(a)), float32(s * math.Sin(a)), float32(z)}.Normalize()
		tangent := n.Cross(mgl32.Vec3{float32(math.Cos(a * 3)), .3, float32(math.Sin(a * 5))}).Normalize()
		w := appendBaked(nil, &c, mgl32.Vec3{}, n, tangent)
		got := bakedTangent(w)
		if d := got.Sub(tangent).Len(); d > 3e-4 {
			t.Fatalf("around %v the tangent %v comes back %v", n, tangent, got)
		}
	}
}

func bakedTangent(w []uint32) (t mgl32.Vec3) {
	turn := float64(w[1]>>16) / 16384
	x, y := 1-turn, 1.0
	if turn >= 2 {
		x, y = turn-3, -1
	}
	y *= 1 - math.Abs(x)
	u, v := normalAxes(UnfoldNormal(w[2]))
	for k := range 3 {
		t[k] = float32(u[k]*x + v[k]*y)
	}
	return t.Normalize()
}
