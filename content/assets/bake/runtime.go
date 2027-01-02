package bake

import (
	"context"
	"fmt"

	"github.com/qmuntal/gltf"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Decoder runs a validated codec request outside the baker. A nil Decoder
// selects the bundled Node process. A non-negative size is the expected
// decoded byte count. FBX has variable length and supplies -1.
type Decoder func(ctx context.Context, kind string, options any, data []byte, size int) ([]byte, error)

// ExpandGeometry expands compressed views and primitives in an in-memory
// document. Buffers must already be resolved. Errors can leave partial data.
func ExpandGeometry(ctx context.Context, d *gltf.Document, limits assets.Limits, decoder Decoder) error {
	if d == nil {
		return corrupt("nil document")
	}
	for _, mesh := range d.Meshes {
		if mesh == nil {
			return corrupt("nil mesh")
		}
		for _, p := range mesh.Primitives {
			if p == nil {
				return corrupt("nil primitive")
			}
		}
	}
	im := gltfImport{ctx: ctx, doc: d, in: &ImportContext{}, lim: limits}
	im.codec.runExternal = decoder
	defer im.codec.close()
	return im.decompress()
}

// DecodeBasisKTX2 transcodes a single 2D Basis texture to tightly packed RGBA.
func DecodeBasisKTX2(ctx context.Context, data []byte, limits assets.Limits, decoder Decoder) ([]byte, int, int, error) {
	c := codecs{runExternal: decoder}
	defer c.close()
	return decodeBasis(ctx, &c, data, limits)
}

// SceneAttachments validates cameras and punctual lights in a runtime glTF.
// Camera indices refer to the document's camera table, lights to node indices.
// Distances are in metres and angles are in radians.
func SceneAttachments(d *gltf.Document, limits assets.Limits) ([]assets.ModelCamera, map[int]*assets.ModelLight, error) {
	if d == nil {
		return nil, nil, corrupt("nil document")
	}
	if len(d.Cameras) > limits.MaxGLTFElements || len(d.Nodes) > limits.MaxGLTFElements {
		return nil, nil, fmt.Errorf("%w: excessive camera or node count", assets.ErrLimit)
	}
	im := gltfImport{doc: d, in: &ImportContext{}, lim: limits, s: GLTFSettings{Scale: 1}}
	if err := im.readAttachments(); err != nil {
		return nil, nil, err
	}
	return im.cameras, im.nodeLights, nil
}

// FilmSurface uses the same thin-film mask channels and factors as the glTF baker.
func FilmSurface(strength, thickness bool, amount, low, high float32) *gfx.SurfaceGraph {
	g := filmGraph(strength, thickness)
	g.Nodes[filmStrength-1].Value = amount
	g.Nodes[filmThinnest-1].Value = low
	g.Nodes[filmThickest-1].Value = high
	return g
}

// QuantizedAttribute reads a bounded integer mesh accessor using the same
// normalization and sparse expansion as the asset importer. Unused components
// are zero. The caller checks the semantic, count and extension declaration.
func QuantizedAttribute(d *gltf.Document, a *gltf.Accessor, components int, name string) ([][4]float32, error) {
	if d == nil || a == nil || components < 2 || components > 4 || a.Count < 1 || a.Count > 2_000_000 {
		return nil, corrupt("invalid quantized attribute")
	}
	im := gltfImport{doc: d}
	return im.dequantize(a, components, name)
}

// TriangleIndices expands a glTF strip or fan without changing winding.
// A triangle list is returned as-is. The caller bounds the expanded count.
func TriangleIndices(mode gltf.PrimitiveMode, indices []uint32) ([]uint32, error) {
	switch mode {
	case gltf.PrimitiveTriangles, gltf.PrimitiveTriangleStrip, gltf.PrimitiveTriangleFan:
		if len(indices) >= 3 && (mode != gltf.PrimitiveTriangles || len(indices)%3 == 0) {
			return triangleList(mode, indices), nil
		}
	}
	return nil, corrupt("invalid triangle primitive")
}
