// Package staticlight builds directional lightmaps for rigid scene meshes.
package staticlight

import (
	"context"
	"fmt"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/content/assets/bake/gi"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/surfaces"
)

// Object uses a constant diffuse reflectance and emissive radiance per mesh.
type Object struct {
	Mesh             *gfx.MeshData
	Transform        mgl32.Mat4
	Albedo, Emission mgl32.Vec3
}

// Scene holds static occluders shared by the receivers in a bake.
type Scene struct{ gi.Scene }

// Add includes an object without modifying its mesh or retaining GPU handles.
func (s *Scene) Add(o Object) error {
	m := o.Mesh
	if m == nil || m.Format > gfx.MeshPosNormalUVTangentUV1Color || len(m.Indices)%3 != 0 || len(m.Indices) == 0 || len(m.Vertices)%m.Format.Floats() != 0 {
		return fmt.Errorf("invalid static mesh")
	}
	stride := m.Format.Floats()
	base := uint32(len(s.Positions))
	pos := make([][3]float32, len(m.Vertices)/stride)
	for i := range pos {
		v := m.Vertices[i*stride:]
		p := o.Transform.Mul4x1(mgl32.Vec4{v[0], v[1], v[2], 1}).Vec3()
		if !(p.LenSqr() < 1e30) {
			return fmt.Errorf("invalid world vertex %d", i)
		}
		pos[i] = p
	}
	for _, id := range m.Indices {
		if uint64(id) >= uint64(len(pos)) {
			return fmt.Errorf("invalid mesh index %d", id)
		}
	}
	if len(s.Emissive) == 0 && len(s.Triangles) > 0 {
		s.Emissive = make([][3]float32, len(s.Triangles))
	}
	s.Positions = append(s.Positions, pos...)
	flip := o.Transform.Det() < 0
	for i := 0; i < len(m.Indices); i += 3 {
		a, b, c := m.Indices[i], m.Indices[i+1], m.Indices[i+2]
		if flip {
			b, c = c, b
		}
		s.Triangles = append(s.Triangles, [3]uint32{base + a, base + b, base + c})
		s.Albedo = append(s.Albedo, o.Albedo)
		s.Emissive = append(s.Emissive, o.Emission)
	}
	return nil
}

// Unwrap gives each face a nonoverlapping chart with a texel of padding.
// Duplicating corners preserves seams, UV0, vertex colours and draw ranges.
func Unwrap(m *gfx.MeshData, size int) (*gfx.MeshData, error) {
	if m == nil || len(m.Skin) > 0 || len(m.Morphs) > 0 || m.Baked != nil || len(m.Indices) == 0 || len(m.Indices)%3 != 0 || size < 4 || size > 4096 || m.Format > gfx.MeshPosNormalUVTangentUV1Color {
		return nil, fmt.Errorf("expected rigid triangles and atlas size 4..4096")
	}
	side := int(math.Ceil(math.Sqrt(float64(len(m.Indices) / 3))))
	cell := size / side
	if cell < 4 {
		return nil, fmt.Errorf("atlas too small for %d charts, need at least %d pixels per side", len(m.Indices)/3, side*4)
	}
	step := m.Format.Floats()
	if len(m.Vertices)%step != 0 {
		return nil, fmt.Errorf("incomplete vertex")
	}
	out := &gfx.MeshData{Label: m.Label, Format: gfx.MeshPosNormalUVTangentUV1Color, Submeshes: slices.Clone(m.Submeshes), Indices: make([]uint32, len(m.Indices)), Vertices: make([]float32, len(m.Indices)*gfx.MeshExtraVertexFloats)}
	for i, index := range m.Indices {
		if uint64(index) >= uint64(len(m.Vertices)/step) {
			return nil, fmt.Errorf("invalid index %d", index)
		}
		v := out.Vertices[i*gfx.MeshExtraVertexFloats:][:gfx.MeshExtraVertexFloats]
		for k := 14; k < 18; k++ {
			v[k] = 1
		}
		copy(v, m.Vertices[int(index)*step:][:step])
		if step == 6 {
			n := mgl32.Vec3{v[3], v[4], v[5]}
			axis := mgl32.Vec3{1, 0, 0}
			if math.Abs(float64(n[0])) > .8 {
				axis = mgl32.Vec3{0, 1, 0}
			}
			t := n.Cross(axis).Normalize()
			copy(v[8:], t[:])
			v[11] = 1
		}
		x, y := (i/3%side)*cell+1, (i/3/side)*cell+1
		if i%3 == 1 {
			x += cell - 3
		}
		if i%3 == 2 {
			y += cell - 3
		}
		v[12], v[13] = (float32(x)+.5)/float32(size), (float32(y)+.5)/float32(size)
		out.Indices[i] = uint32(i)
	}
	return out, nil
}

// Result pairs the replacement mesh and the two textures for surfaces.BindLightmap.
type Result struct {
	Mesh *gfx.MeshData
	Maps surfaces.Lightmap
}

// Bake generates UV1 and traces at every covered texel. Add the receiver
// to the scene as well if it should cast shadows on itself.
func (s *Scene) Bake(o Object, size int, options gi.Options) (Result, error) {
	return s.BakeContext(context.Background(), o, size, options)
}

// BakeContext stops tracing when ctx is cancelled.
func (s *Scene) BakeContext(ctx context.Context, o Object, size int, options gi.Options) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	m, err := Unwrap(o.Mesh, size)
	if err != nil {
		return Result{}, err
	}
	if !(math.Abs(float64(o.Transform.Det())) > 1e-12) {
		return Result{}, fmt.Errorf("singular receiver transform")
	}
	tracer, err := gi.NewSurfaceTracer(&s.Scene, options)
	if err != nil {
		return Result{}, err
	}
	normal := o.Transform.Inv().Transpose()
	maps, err := surfaces.BakeLightmapContext(ctx, m, size, func(p, n mgl32.Vec3) (mgl32.Vec3, mgl32.Vec3) {
		return tracer.Sample(o.Transform.Mul4x1(p.Vec4(1)).Vec3(), normal.Mul4x1(n.Vec4(0)).Vec3())
	})
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	if err != nil {
		return Result{}, err
	}
	return Result{m, maps}, nil
}
