package browser

import (
	"context"
	"errors"
	"image"
	"image/color"
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/authoring/editor/panels/material"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// modelPart is one mesh of a model where the model puts it. tints are the
// linear colours of its submeshes.
type modelPart struct {
	mesh  *assets.Mesh
	at    mgl32.Mat4
	tints []mgl32.Vec3
}

var errNoMesh = errors.New("the model has no mesh to draw")

// modelParts gathers what a glTF draws from the outputs of its importer:
// every mesh of every node, with the plain colour of each material. Pictures
// inside the file are not read; their materials keep their factor.
func modelParts(outputs []bake.Output) ([]modelPart, error) {
	lim := assets.DefaultLimits()
	byID := map[assets.GUID]bake.Output{}
	var model *assets.Model
	for _, o := range outputs {
		byID[o.GUID] = o
		if o.Kind == assets.KindModel && model == nil {
			_, m, err := assets.DecodeModel(o.Data, lim)
			if err != nil {
				return nil, err
			}
			model = m
		}
	}
	meshes := map[assets.GUID]*assets.Mesh{}
	mesh := func(id assets.GUID) (*assets.Mesh, error) {
		if m := meshes[id]; m != nil {
			return m, nil
		}
		o, ok := byID[id]
		if !ok || o.Kind != assets.KindMesh {
			return nil, nil
		}
		_, m, err := assets.DecodeMesh(o.Data, lim)
		meshes[id] = m
		return m, err
	}
	tint := func(id assets.GUID) mgl32.Vec3 {
		if o, ok := byID[id]; ok && o.Kind == assets.KindMaterial {
			if _, m, err := assets.DecodeMaterial(o.Data, lim); err == nil {
				return mgl32.Vec3{m.BaseColor[0], m.BaseColor[1], m.BaseColor[2]}
			}
		}
		return mgl32.Vec3{1, 1, 1}
	}
	var parts []modelPart
	add := func(id assets.GUID, own []assets.GUID, at mgl32.Mat4) error {
		m, err := mesh(id)
		if err != nil || m == nil || m.VertexCount == 0 {
			return err
		}
		part := modelPart{mesh: m, at: at}
		for i, s := range m.Submeshes {
			var id assets.GUID
			if int(s.Material) < len(m.Materials) {
				id = m.Materials[s.Material]
			}
			if i < len(own) && !own[i].IsZero() {
				id = own[i]
			}
			part.tints = append(part.tints, tint(id))
		}
		parts = append(parts, part)
		return nil
	}
	if model != nil {
		world := make([]mgl32.Mat4, len(model.Nodes))
		for i, n := range model.Nodes {
			q := mgl32.Quat{W: n.Rotation[3], V: mgl32.Vec3{n.Rotation[0], n.Rotation[1], n.Rotation[2]}}
			world[i] = mgl32.Translate3D(n.Translation[0], n.Translation[1], n.Translation[2]).Mul4(q.Mat4()).Mul4(mgl32.Scale3D(n.Scale[0], n.Scale[1], n.Scale[2]))
			if n.Parent >= 0 {
				world[i] = world[n.Parent].Mul4(world[i])
			}
			if n.Mesh.IsZero() {
				continue
			}
			if err := add(n.Mesh, n.Materials, world[i]); err != nil {
				return nil, err
			}
		}
	}
	if len(parts) == 0 { // a file without a scene still holds its meshes
		for _, o := range outputs {
			if o.Kind == assets.KindMesh {
				if err := add(o.GUID, nil, mgl32.Ident4()); err != nil {
					return nil, err
				}
			}
		}
	}
	if len(parts) == 0 {
		return nil, errNoMesh
	}
	return parts, nil
}

// threeQuarter is the side that a picture of a model shows.
var threeQuarter = mgl32.HomogRotate3DX(.34).Mul4(mgl32.HomogRotate3DY(-.55))

// drawParts shades the parts from a three-quarter view that shows all of
// them, without perspective.
func drawParts(ctx context.Context, dst *image.RGBA, parts []modelPart) error {
	return drawView(ctx, dst, parts, threeQuarter, nil)
}

// A framing keeps the size and the middle of a model while it turns.
type framing struct {
	middle mgl32.Vec3 // of the model, before it turns
	scale  float32    // pixels for a metre
}

// drawView shades the parts as they look after turn. Without a framing they
// fill the picture.
func drawView(ctx context.Context, dst *image.RGBA, parts []modelPart, turn mgl32.Mat4, frame *framing) error {
	points := make([][]mgl32.Vec3, len(parts))
	lo := mgl32.Vec3{math.MaxFloat32, math.MaxFloat32, math.MaxFloat32}
	hi := lo.Mul(-1)
	for i, part := range parts {
		if err := ctx.Err(); err != nil {
			return err
		}
		m := turn.Mul4(part.at)
		points[i] = make([]mgl32.Vec3, part.mesh.VertexCount)
		for j := range points[i] {
			v := m.Mul4x1(mgl32.Vec3(part.mesh.Position(j)).Vec4(1)).Vec3()
			v[1] = -v[1]
			points[i][j] = v
			for k := range 2 {
				lo[k], hi[k] = min(lo[k], v[k]), max(hi[k], v[k])
			}
		}
	}
	w, h := dst.Rect.Dx(), dst.Rect.Dy()
	center := lo.Add(hi).Mul(.5)
	scale := float32(min(w, h)-4) / max(hi[0]-lo[0], hi[1]-lo[1], 1e-8)
	if frame != nil {
		center, scale = turn.Mul4x1(frame.middle.Vec4(1)).Vec3(), frame.scale
		center[1] = -center[1]
	}
	center[2] = 0
	depth := make([]float32, w*h)
	for i := range depth {
		depth[i] = -math.MaxFloat32
	}
	half := mgl32.Vec3{float32(w) / 2, float32(h) / 2, 0}
	for i, part := range parts {
		for j := range points[i] {
			points[i][j] = points[i][j].Sub(center).Mul(scale).Add(half)
		}
		for s, sub := range part.mesh.Submeshes {
			if err := drawTriangles(ctx, dst, depth, part.mesh, points[i], int(sub.FirstIndex), int(sub.IndexCount), part.tints[s]); err != nil {
				return err
			}
		}
	}
	return nil
}

func drawTriangles(ctx context.Context, dst *image.RGBA, depth []float32, m *assets.Mesh, points []mgl32.Vec3, first, count int, tint mgl32.Vec3) error {
	w, h := dst.Rect.Dx(), dst.Rect.Dy()
	edge := func(a, b, p mgl32.Vec3) float32 { return (b[0]-a[0])*(p[1]-a[1]) - (b[1]-a[1])*(p[0]-a[0]) }
	for i := first; i+2 < first+count; i += 3 {
		if (i-first)%768 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		a, b, c := points[m.Index(i)], points[m.Index(i+1)], points[m.Index(i+2)]
		area := edge(a, b, c)
		if mgl32.Abs(area) < 1e-6 {
			continue
		}
		n := b.Sub(a).Cross(c.Sub(a)).Normalize()
		if n[2] < 0 {
			n = n.Mul(-1)
		}
		// The dark side stays light enough to read on the dark panel.
		light := .16 + .74*max(float32(0), n.Dot(mgl32.Vec3{-.4, -.7, .55}))
		col := color.RGBA{material.SRGB(tint[0] * light), material.SRGB(tint[1] * light), material.SRGB(tint[2] * light), 255}
		for y := max(0, int(min(a[1], b[1], c[1]))); y <= min(h-1, int(max(a[1], b[1], c[1]))); y++ {
			for x := max(0, int(min(a[0], b[0], c[0]))); x <= min(w-1, int(max(a[0], b[0], c[0]))); x++ {
				p := mgl32.Vec3{float32(x) + .5, float32(y) + .5, 0}
				u, v := edge(b, c, p)/area, edge(c, a, p)/area
				t := 1 - u - v
				if min(u, v, t) < -1e-5 {
					continue
				}
				if z := u*a[2] + v*b[2] + t*c[2]; z > depth[y*w+x] {
					depth[y*w+x] = z
					dst.SetRGBA(x, y, col)
				}
			}
		}
	}
	return nil
}
