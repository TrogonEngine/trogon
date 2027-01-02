package render

import (
	"encoding/binary"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// 2x1 red/blue image with an intentionally different green final mip.
// Exercise slot 31 including its top mask bit and independent filtering.
func TestGraphTextureReads(t *testing.T) {
	s := pictured(t)
	const slot = 31
	data := make([]byte, 32*23*4)
	for i, x := range []uint32{65538, 16, 704, 706} {
		binary.LittleEndian.PutUint32(data[4*(22*slot+i):], x)
	}
	copy(data[4*704:], []byte{255, 0, 0, 255, 0, 0, 255, 128, 0, 255, 0, 255})
	id, err := s.r.UploadTexture(&gfx.TextureData{Width: 32, Height: 23, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{data}})
	if err != nil {
		t.Fatal(err)
	}
	g := &gfx.SurfaceGraph{Outputs: map[string]int{}}
	add := func(op string, value float32, ids ...int) int {
		g.Nodes = append(g.Nodes, gfx.PixelNode{Op: op, Value: value, Inputs: ids})
		return len(g.Nodes)
	}
	zero, one := add("parameter", 0), add("parameter", 1)
	uv := add("vec2", 0, add("parameter", 1.25), zero)
	dx, dy := add("vec2", 0, one, zero), add("vec2", 0, zero, zero)
	automatic := add("sample", slot, uv)
	manual := add("sample_lod", slot, uv, one)
	grad := add("sample_grad", slot, uv, dx, dy)
	size := add("texture_size", slot, zero)
	pixel := add("texel_fetch", slot, add("subtract", 0, size, one), zero)
	outside := add("texel_fetch", slot, size, zero)
	// Red iff the automatic read repeats, level 1 and dx=(1,0)
	// select green, and the last pixel has blue and half alpha.
	pass := add("x", 0, automatic)
	for _, channel := range []int{add("y", 0, manual), add("y", 0, grad), add("z", 0, pixel), add("invert", 0, add("w", 0, outside))} {
		pass = add("multiply", 0, pass, channel)
	}
	alphaErr := add("abs", 0, add("subtract", 0, add("w", 0, pixel), add("parameter", 128.0/255)))
	bad := add("saturate", 0, add("multiply", 0, alphaErr, add("parameter", 100)))
	result := add("vec3", 0, pass, bad, add("invert", 0, pass))
	g.Outputs["color"] = result
	d := &gfx.MaterialDesc{Surface: g, Textures: gfx.MaterialTextures{Occlusion: id}, Features: []string{"UNLIT"}, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}}}
	if _, err := s.r.CreateMaterial(d); err == nil {
		t.Fatal("missing atlas accepted")
	}
	d.LayerAtlas = &gfx.LayerAtlas{Sampled: 1}
	if _, err := s.r.CreateMaterial(d); err == nil {
		t.Fatal("wrong descriptor accepted")
	}
	d.LayerAtlas.Sampled = 1 << slot
	mat, err := s.r.CreateMaterial(d)
	if err != nil {
		t.Fatal(err)
	}
	s.add(0, 0, 0, 4, 4).Material = mat
	c := s.draw(t)(32, 32)
	t.Logf("sample, LOD, gradient, size and exact reads at slot %d: %v", slot, c)
	if !red(c) || c[1] > 8 || c[2] > 8 {
		t.Fatal("unexpected texture reads")
	}
}
