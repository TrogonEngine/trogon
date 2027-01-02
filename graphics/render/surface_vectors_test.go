package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"testing"
)

// Keep one material and mesh for all three frames. Changing the last slot
// must work even when the first fourteen slots are unused.
func TestSurfaceLiveInputs(t *testing.T) {
	for _, unlit := range []bool{false, true} {
		s := pictured(t)
		g := &gfx.SurfaceGraph{Nodes: []gfx.PixelNode{
			{Op: "uniform", Value: 15}, {Op: "xyz", Inputs: []int{1}},
			{Op: "uniform", Value: 14}, {Op: "xyz", Inputs: []int{3}},
			{Op: "time"}, {Op: "mix", Inputs: []int{2, 4, 5}},
			{Op: "geometric"}, {Op: "normalize", Inputs: []int{7}},
			{Op: "normal"}, {Op: "dot", Inputs: []int{8, 9}},
		}, Outputs: map[string]int{"color": 6, "normal": 8, "occlusion": 10}}
		d := &gfx.MaterialDesc{Surface: g, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{0, 0, 0, 1}, Roughness: .7}}
		if unlit {
			d.Features = []string{"UNLIT"}
		} else {
			g.Outputs["glow"] = 6
		}
		id, err := s.r.CreateMaterial(d)
		if err != nil {
			t.Fatal(err)
		}
		s.add(0, 0, 0, 4, 4).Material = id
		e := &s.p.Environment
		e.ShaderUniforms[15] = mgl32.Vec4{1, 0, 0, 1}
		e.ShaderUniforms[14] = mgl32.Vec4{0, 1, 0, 1}
		first := s.draw(t)(32, 32)
		e.ShaderTime = 1
		second := s.one(t)
		e.ShaderUniforms[14] = e.ShaderUniforms[15]
		third := s.one(t)
		t.Logf("unlit=%t, clock 0 %v, clock 1 %v, changed uniform %v", unlit, first, second, third)
		if !red(first) || !green(second) || !red(third) {
			t.Fatal("live graph input did not reach the existing material")
		}
	}
}

func TestSurfaceVectorOperations(t *testing.T) {
	s := pictured(t)
	g := &gfx.SurfaceGraph{Outputs: map[string]int{}}
	op := func(name string, ids ...int) int {
		g.Nodes = append(g.Nodes, gfx.PixelNode{Op: name, Inputs: ids})
		return len(g.Nodes)
	}
	scalar := func(v float32) int { i := op("parameter"); g.Nodes[i-1].Value = v; return i }
	z, one, two := op("time"), scalar(1), scalar(2)
	good := one
	expect := func(id int, want float32) {
		delta := op("abs", op("subtract", id, scalar(want)))
		good = op("multiply", good, op("step", delta, scalar(.001)))
	}
	x := op("vec3", one, z, z)
	y := op("vec3", z, one, z)
	expect(op("z", op("cross", x, y)), 1)
	expect(op("dot", op("reflect", x, x), x), -1)
	expect(op("distance", x, y), 1.414214)
	expect(op("length", op("normalize", op("world"))), 1)
	expect(op("length", op("normalize", op("multiply", y, z))), 0)
	expect(op("length", op("divide", two, x)), 2)
	expect(op("x", op("mod", op("subtract", z, x), two)), 1)
	expect(op("w", op("vec4", op("x", x), z, two, one)), 1)
	uv := op("vec2", one, z)
	expect(op("y", op("rotate2d", uv, scalar(1.5707963))), 1)
	expect(op("x", op("atan2", uv, z)), 1.5707963)
	expect(op("x", op("smoothstep_range", z, two, x)), .5)
	expect(op("subtract", op("noise2d", op("uv")), op("noise", op("u"), op("v"))), 0)
	g.Outputs["glow.red"] = op("multiply", good, scalar(4))
	id, err := s.r.CreateMaterial(&gfx.MaterialDesc{Surface: g, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{0, 0, 0, 1}, Roughness: 1}})
	if err != nil {
		t.Fatal(err)
	}
	s.add(0, 0, 0, 4, 4).Material = id
	c := s.draw(t)(32, 32)
	t.Logf("%d nodes, result %v", len(g.Nodes), c)
	if !red(c) {
		t.Fatal("vector math mismatch")
	}
}
