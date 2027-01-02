package render

import (
	"fmt"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// liquidMesh is the surface of a pool as a closed mesh. Its triangles never
// change, so rays refit one tree while waves move: those of a dry cell
// shrink to a point.
type liquidMesh struct {
	mesh    gfx.MeshID
	mat     gfx.MaterialID
	query   liquidQuery
	live    liveGeometry
	points  []mgl32.Vec2
	samples []LiquidSurface
	side    int    // points along each edge
	steps   uint64 // of the request
	resets  uint64
	shown   uint64 // resets of the mesh
	visible bool
}

func (s *liquidMesh) free(r *Renderer) {
	if s.mesh != 0 {
		_ = r.DestroyMesh(s.mesh)
	}
	if s.mat != 0 {
		_ = r.DestroyMaterial(s.mat)
	}
	s.mesh, s.mat, s.visible = 0, 0, false
}

// AppendTraced draws the liquid in this frame as solid glass that rays and
// photon caustics can hit, in place of Append. Call it once for each packet,
// between frames. Until the GPU has answered for the first time it does the
// same as Append and returns false.
//
// The mesh has up to 16 by 16 points, one height at each and a flat bottom.
// That suits a pool: it shows no drops, foam or overhangs, and it lags a few
// frames behind the particles. It needs what RequestSurface needs, and mesh
// trees (no Config.DisableRayTracing).
func (l *Liquid) AppendTraced(p *gfx.FramePacket) (bool, error) {
	r := l.r
	if r == nil || r.closed {
		return false, gfx.ErrClosed
	}
	if r.inFrame {
		return false, fmt.Errorf("render: append a traced liquid between frames")
	}
	if r.cfg.DisableRayTracing || l.async.dev != nil {
		return false, fmt.Errorf("render: traced liquids need mesh trees and steps on the graphics queue: %w", gfx.ErrUnsupported)
	}
	if l.used == 0 {
		return false, nil
	}
	s := &l.surface
	if s.side == 0 {
		s.side = min(16, int(math.Sqrt(float64(min(l.cfg.Particles, maxLiquidQuery)))))
		lo, hi := l.cfg.Min, l.cfg.Max
		for z := range s.side {
			for x := range s.side {
				tx, tz := float32(x)/float32(s.side-1), float32(z)/float32(s.side-1)
				s.points = append(s.points, mgl32.Vec2{lo[0] + tx*(hi[0]-lo[0]), lo[2] + tz*(hi[2]-lo[2])})
			}
		}
		s.samples = make([]LiquidSurface, len(s.points))
	}
	if s.query.pending != 0 {
		ready, err := l.pollSurface(&s.query, s.samples)
		if err != nil {
			s.steps = 0
			return false, err
		}
		if ready && s.resets == l.resets {
			if err := s.upload(l); err != nil {
				s.steps = 0
				return false, err
			}
			s.shown = s.resets
		}
	}
	if s.query.pending == 0 && s.steps != l.steps {
		if _, err := l.requestSurface(&s.query, s.points); err != nil {
			return false, err
		}
		s.steps, s.resets = l.steps, l.resets
	}
	if !s.visible || s.shown != l.resets {
		l.Append(p)
		return false, nil
	}
	p.Instances = append(p.Instances, gfx.Instance{Mesh: s.mesh, Material: s.mat, Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Ident4()})
	return true, nil
}

// upload makes the mesh of the samples.
func (s *liquidMesh) upload(l *Liquid) error {
	r := l.r
	data, lo, hi := s.geometry(l.cfg.Min[1])
	if s.visible = lo[0] < hi[0]; !s.visible {
		return nil
	}
	if s.mat == 0 {
		m, err := r.CreateMaterial(&gfx.MaterialDesc{Label: "liquid.surface", DoubleSided: true, Alpha: gfx.AlphaBlend, Params: gfx.MaterialParams{
			BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: l.cfg.Look.Roughness, GlassIOR: 1.333, Absorption: l.cfg.Look.Absorption,
			Optics: gfx.MaterialOptics{SolidGlass: true}}})
		if err != nil {
			return err
		}
		s.mat = m
	}
	packed := slices.Clone(floatBytes(data.Vertices))
	if s.mesh == 0 {
		id, err := r.createMesh(&data, false)
		if err != nil {
			return err
		}
		r.rt.registerStream(id, &data, &s.live, r)
		s.mesh = id
	}
	mesh, ok := r.meshes.Get(meshHandle(s.mesh))
	if !ok {
		return gfx.ErrInvalidHandle
	}
	if err := r.dev.WriteBuffer(mesh.vbuf, 0, packed); err != nil {
		return err
	}
	mesh.center, mesh.half = lo.Add(hi).Mul(.5), hi.Sub(lo).Mul(.5)
	mesh.radius = mesh.half.Len()
	s.live.data = packed
	s.live.publish(r, s.mesh, mesh.vbuf, false)
	return nil
}

// geometry makes a top and a bottom for each cell, and a wall for each edge
// between two of them that closes the liquid only where one is dry: a ray
// meets no wall inside. The box holds the wet cells.
func (s *liquidMesh) geometry(bottom float32) (m gfx.MeshData, lo, hi mgl32.Vec3) {
	m = gfx.MeshData{Label: "liquid.surface", Format: gfx.MeshPosNormalUVTangent}
	n := s.side
	inf := float32(math.Inf(1))
	lo, hi = mgl32.Vec3{inf, inf, inf}, mgl32.Vec3{-inf, -inf, -inf}
	top, normal := make([]mgl32.Vec3, n*n), make([]mgl32.Vec3, n*n)
	for i, q := range s.samples {
		top[i] = mgl32.Vec3{s.points[i][0], bottom, s.points[i][1]}
		if q.Wet {
			top[i][1] = max(bottom+.0005, q.Height)
		}
	}
	wet := func(x, z int) bool {
		i := z*n + x
		return min(x, z) >= 0 && max(x, z) < n-1 && s.samples[i].Wet && s.samples[i+1].Wet && s.samples[i+n].Wet && s.samples[i+n+1].Wet
	}
	for z := range n - 1 {
		for x := range n - 1 {
			if i := z*n + x; wet(x, z) {
				up := top[i+n+1].Sub(top[i]).Cross(top[i+1].Sub(top[i+n]))
				for _, k := range [...]int{i, i + 1, i + n, i + n + 1} {
					normal[k] = normal[k].Add(up)
				}
			}
		}
	}
	quad := func(shown bool, pts, ns [4]mgl32.Vec3) {
		start := uint32(len(m.Vertices) / 12)
		for i, v := range pts {
			w := mgl32.Vec3{0, 1, 0}
			if shown {
				w = ns[i].Normalize()
				for a := range v {
					lo[a], hi[a] = min(lo[a], v[a]), max(hi[a], v[a])
				}
			} else {
				v = pts[0]
			}
			tangent := mgl32.Vec3{1, 0, 0}
			if mgl32.Abs(w[0]) > .95 {
				tangent = mgl32.Vec3{0, 0, 1}
			}
			tangent = tangent.Sub(w.Mul(w.Dot(tangent))).Normalize()
			m.Vertices = append(m.Vertices, v[0], v[1], v[2], w[0], w[1], w[2], v[0], v[2], tangent[0], tangent[1], tangent[2], 1)
		}
		m.Indices = append(m.Indices, start, start+1, start+2, start, start+2, start+3)
	}
	flat := func(shown bool, a, b, c, d mgl32.Vec3) {
		w := b.Sub(a).Cross(c.Sub(a))
		quad(shown, [4]mgl32.Vec3{a, b, c, d}, [4]mgl32.Vec3{w, w, w, w})
	}
	floor := func(i int) mgl32.Vec3 { return mgl32.Vec3{top[i][0], bottom, top[i][2]} }
	// The liquid lies to the left of the way from i to j, or to its right.
	wall := func(left, right bool, i, j int) {
		if right {
			i, j = j, i
		}
		flat(left != right, top[i], top[j], floor(j), floor(i))
	}
	for z := range n {
		for x := range n {
			i := z*n + x
			if x < n-1 && z < n-1 {
				here := wet(x, z)
				quad(here, [4]mgl32.Vec3{top[i], top[i+n], top[i+n+1], top[i+1]}, [4]mgl32.Vec3{normal[i], normal[i+n], normal[i+n+1], normal[i+1]})
				flat(here, floor(i+1), floor(i+n+1), floor(i+n), floor(i))
			}
			if x < n-1 {
				wall(wet(x, z), wet(x, z-1), i, i+1)
			}
			if z < n-1 {
				wall(wet(x-1, z), wet(x, z), i, i+n)
			}
		}
	}
	return m, lo, hi
}
