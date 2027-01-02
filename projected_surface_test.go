package trogon_test

import (
	"image/color"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/resources/virtualtexture"
)

func TestBlendProjection(t *testing.T) {
	p, err := virtualtexture.NewProjection(-1, -1, 2, 16)
	if err != nil {
		t.Fatal(err)
	}
	p.Write([3][3]float32{{-1, 2, -1}, {2, 2, -1}, {-1, 2, 2}}, func(w [3]float32) color.NRGBA { return color.NRGBA{R: 255, A: 255} })
	src := gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Vertices: make([]float32, 36)}
	src.Vertices[13] = 2
	src.Vertices[24] = 4
	dst, err := terrain.BlendProjected(src, mgl32.Translate3D(0, 2, 0), 1, p.Sample)
	if err != nil || dst.Vertices[15] != 0 || dst.Vertices[33] != 1 || dst.Vertices[51] != 1 {
		t.Fatal(dst.Vertices, err)
	}
}
