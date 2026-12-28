package render

import (
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
)

// A bounded height field for pools. The fixed grid keeps the ray mesh
// refittable while waves move. Wet/dry changes rebuild its topology.
type liquidMesh struct {
	mesh                    gfx.MeshID
	mat                     gfx.MaterialID
	query                   liquidQuery
	live                    liveGeometry
	points                  []mgl32.Vec2
	samples                 []LiquidSurface
	cells                   []bool
	side                    int
	requested, epoch, shown uint64
	visible                 bool
}

// AppendTraced appends one closed refractive mesh in place of the ordinary
// screen-space liquid. Call once per packet, between frames. Until the first
// GPU query completes it appends the ordinary liquid and returns false.
// Designed for pools with one free surface and a flat bottom. Droplets,
// foam and overhangs are not represented. The mesh supports ray tracing and
// photon caustics with the same settings as solid glass.
func (l *Liquid) AppendTraced(p *gfx.FramePacket) (bool, error) {
	r := l.r
	if r == nil || r.closed {
		return false, gfx.ErrClosed
	}
	if r.cfg.DisableRayTracing || l.async.dev != nil || r.inFrame {
		return false, gfx.ErrUnsupported
	}
	if l.used == 0 {
		return false, nil
	}
	s := &l.surface
	if s.side == 0 {
		s.side = min(16, int(math.Sqrt(float64(l.cfg.Particles))))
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
			s.requested = 0
			return false, err
		}
		if ready && s.epoch == l.epoch {
			if err := s.upload(l); err != nil {
				s.requested = 0
				return false, err
			}
			s.shown = s.epoch
		}
	}
	if s.query.pending == 0 && s.requested != l.revision {
		if _, err := l.requestSurface(&s.query, s.points); err != nil {
			return false, err
		}
		s.requested, s.epoch = l.revision, l.epoch
	}
	if !s.visible || s.shown != l.epoch {
		l.Append(p)
		return false, nil
	}
	p.Instances = append(p.Instances, gfx.Instance{Mesh: s.mesh, Material: s.mat, Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Ident4()})
	return true, nil
}

func (s *liquidMesh) upload(l *Liquid) error {
	r := l.r
	data, cells := s.geometry(l.cfg.Min[1])
	if len(data.Indices) == 0 {
		s.visible = false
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
	if s.mesh == 0 || !slices.Equal(s.cells, cells) {
		id, err := r.createMesh(&data, false)
		if err != nil {
			return err
		}
		r.rt.registerStream(id, &data, &s.live, r)
		if s.mesh != 0 {
			_ = r.DestroyMesh(s.mesh)
		}
		s.mesh, s.cells = id, cells
	} else {
		m, ok := r.meshes.Get(meshHandle(s.mesh))
		if !ok {
			return gfx.ErrInvalidHandle
		}
		if err := r.dev.WriteBuffer(m.vbuf, 0, packed); err != nil {
			return err
		}
	}
	mesh, _ := r.meshes.Get(meshHandle(s.mesh))
	mesh.center, mesh.half, mesh.radius = meshBounds(&data)
	s.live.data = packed
	s.live.publish(r, s.mesh, mesh.vbuf, false)
	s.visible = true
	return nil
}

// Emit a top and bottom per wet quad. Only edges adjoining a dry cell or
// the grid boundary get a skirt, so rays inside never hit an internal wall.
func (s *liquidMesh) geometry(bottom float32) (gfx.MeshData, []bool) {
	m := gfx.MeshData{Label: "liquid.surface", Format: gfx.MeshPosNormalUVTangent}
	n := s.side
	cells := make([]bool, n*n)
	top := make([]mgl32.Vec3, n*n)
	normal := make([]mgl32.Vec3, n*n)
	for i, q := range s.samples {
		top[i] = mgl32.Vec3{s.points[i][0], max(bottom+.0005, q.Height), s.points[i][1]}
	}
	for z := range n - 1 {
		for x := range n - 1 {
			i := z*n + x
			if !s.samples[i].Wet || !s.samples[i+1].Wet || !s.samples[i+n].Wet || !s.samples[i+n+1].Wet {
				continue
			}
			cells[i] = true
			up := top[i+n+1].Sub(top[i]).Cross(top[i+1].Sub(top[i+n]))
			for _, k := range [...]int{i, i + 1, i + n, i + n + 1} {
				normal[k] = normal[k].Add(up)
			}
		}
	}
	quad := func(pts [4]mgl32.Vec3, ns [4]mgl32.Vec3) {
		start := uint32(len(m.Vertices) / 12)
		for i, v := range pts {
			w := ns[i].Normalize()
			tangent := mgl32.Vec3{1, 0, 0}
			if mgl32.Abs(w[0]) > .95 {
				tangent = mgl32.Vec3{0, 0, 1}
			}
			tangent = tangent.Sub(w.Mul(w.Dot(tangent))).Normalize()
			m.Vertices = append(m.Vertices, v[0], v[1], v[2], w[0], w[1], w[2], v[0], v[2], tangent[0], tangent[1], tangent[2], 1)
		}
		m.Indices = append(m.Indices, start, start+1, start+2, start, start+2, start+3)
	}
	flat := func(a, b, c, d mgl32.Vec3) {
		w := b.Sub(a).Cross(c.Sub(a))
		quad([4]mgl32.Vec3{a, b, c, d}, [4]mgl32.Vec3{w, w, w, w})
	}
	for i, wet := range cells {
		if !wet {
			continue
		}
		corners := [4]int{i, i + n, i + n + 1, i + 1}
		var a, b, ns [4]mgl32.Vec3
		for k, j := range corners {
			a[k], ns[k] = top[j], normal[j]
			b[k] = a[k]
			b[k][1] = bottom
		}
		quad(a, ns)
		flat(b[3], b[2], b[1], b[0])
		for k, other := range [...]int{i - 1, i + n, i + 1, i - n} {
			if other >= 0 && cells[other] {
				continue
			}
			j := (k + 1) % 4
			flat(a[k], b[k], b[j], a[j])
		}
	}
	return m, cells
}
