package render

import (
	"errors"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// A planar glass shadow can recover UVs from a light-space coordinate
// without another attachment. Verify the affine map against every vertex.
// UV seams and warped mappings retain the regular coverage shadow.
type sheetMapping struct {
	p  [3]mgl32.Vec3
	uv mgl32.Mat3
}

func mapSheet(m *gfx.MeshData, half mgl32.Vec3) *sheetMapping {
	if m.Format != gfx.MeshPosNormalUVTangent || len(m.Indices) < 3 {
		return nil
	}
	axis := 0
	for axis < 3 && half[axis] != 0 {
		axis++
	}
	if axis == 3 {
		return nil
	}
	plane := func(p mgl32.Vec3) mgl32.Vec3 { return mgl32.Vec3{p[(axis+1)%3], p[(axis+2)%3], 1} }
	var local mgl32.Mat3
	var out sheetMapping
	stride := m.Format.Floats()
	for i, index := range m.Indices[:3] {
		v := m.Vertices[int(index)*stride:]
		out.p[i] = mgl32.Vec3(v[:3])
		local.SetCol(i, plane(out.p[i]))
		out.uv.SetCol(i, mgl32.Vec3{v[6], v[7], 1})
	}
	if math.Abs(float64(local.Det())) < 1e-10 {
		return nil
	}
	uv := out.uv.Mul3(local.Inv())
	for i := 0; i < len(m.Vertices); i += stride {
		v := m.Vertices[i:]
		q := uv.Mul3x1(plane(mgl32.Vec3(v[:3])))
		if !(q.Vec2().Sub(mgl32.Vec2{v[6], v[7]}).LenSqr() < 1e-8) {
			return nil
		}
	}
	return &out
}

// Reuse the lit pass storage table and ray texture downsampler, including
// when ray tracing is disabled. Reserve before view bind groups are built.
type glassImages struct {
	first uint64
	jobs  []rayTile
}

func (g *glassImages) offset(tex gfx.TextureID) uint64 {
	for _, j := range g.jobs {
		if j.source.texture == tex {
			return j.offset
		}
	}
	return 0
}

func (g *glassImages) prepare(r *Renderer, p *gfx.FramePacket) error {
	g.jobs = g.jobs[:0]
	if !r.builtins || !r.cfg.DeepTransparency || !r.cfg.TransparentShadows || r.cfg.ShadowSize < 64 {
		return nil
	}
	for _, in := range p.Instances {
		m, ok := r.material(in.Material)
		if !ok || m.glass == nil || m.rayMaps.BaseColor == 0 || m.virtualBase || m.noCast {
			continue
		}
		tex := m.rayMaps.BaseColor
		mesh, ok := r.meshes.Get(meshHandle(in.Mesh))
		if !ok || mesh.sheet == nil || g.offset(tex) != 0 {
			continue
		}
		if g.first == 0 {
			align := max(16, uint64(r.dev.Caps().Limits.MinStorageBufferOffsetAlignment))
			if rayTileBytes%align != 0 {
				return nil
			}
			at, err := r.extendTable(glassTiles*rayTileBytes + align)
			if errors.Is(err, gfx.ErrUnsupported) {
				return nil
			}
			if err != nil {
				return err
			}
			g.first = (at + align - 1) / align * align
		}
		g.jobs = append(g.jobs, rayTile{source: raySource{texture: tex}, offset: g.first + uint64(len(g.jobs))*rayTileBytes})
		if len(g.jobs) == glassTiles {
			break
		}
	}
	return nil
}

// The fitted lamp projection has constant w on the sheet. Directional
// projections are orthographic. Both therefore need just two affine rows.
func (r *Renderer) projectGlass(i int, m *material, mesh *mesh, in *gfx.Instance) {
	rows := r.frame.GlassUv[2*i : 2*i+2]
	clear(rows)
	if m.rayMaps.BaseColor == 0 || mesh.sheet == nil {
		return
	}
	projection := r.frame.GlassProj[i].Mul4(in.Transform)
	var clip mgl32.Mat3
	for j, p := range mesh.sheet.p {
		q := projection.Mul4x1(p.Vec4(1))
		if q[3] <= 0 {
			return
		}
		clip.SetCol(j, mgl32.Vec3{q[0] / q[3], q[1] / q[3], 1})
	}
	if math.Abs(float64(clip.Det())) < 1e-10 {
		return
	}
	uv := mesh.sheet.uv.Mul3(clip.Inv())
	rows[0] = uv.Row(0).Vec4(float32(r.glassMaps.offset(m.rayMaps.BaseColor) / 16))
	rows[1] = uv.Row(1).Vec4(min(1, max(0, m.base[3]*in.Color[3])))
}
