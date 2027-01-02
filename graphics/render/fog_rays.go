package render

import (
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
)

// Local fog needs visibility even outside the camera depth buffer. Keep a
// stackless hierarchy of opaque shadow casters, shared by the sun and sky.
type fogRayField struct {
	buffer        gfx.BufferID
	capacity      int
	flags         uint32
	changed       bool
	last, current []fogCaster
	tree          bvhBuilder
	primitives    [][3]mgl32.Vec3
	data          []byte
}
type fogCaster struct {
	model mgl32.Mat4
	box   shadowBox
	mesh  *rtMesh
	part  int
}

func (g *fogTargets) prepareRays(r *Renderer, t *viewTargets, p *gfx.FramePacket) error {
	s := &g.rays
	var flags uint32
	if p.Environment.FogVolumes.SkyOcclusion {
		flags = 1
	}
	if r.rt.on && t.role != roleScene && r.sunShadows(p) {
		flags |= 2
	}
	s.changed = s.flags != flags
	if flags == 0 {
		s.flags = 0
		return nil
	}
	s.collect(r, p)
	if !s.changed && slices.Equal(s.last, s.current) {
		return nil
	}
	s.changed = true
	s.build()
	if len(s.data) > s.capacity {
		n := max(4096, len(s.data)+len(s.data)/4)
		n = (n + 15) &^ 15
		buf, err := r.dev.CreateBuffer(&gfx.BufferDesc{Label: "fog.visibility", Size: uint64(n), Usage: gfx.BufferStorage | gfx.BufferCopyDst, Tag: gfx.MemRenderTarget})
		if err != nil {
			return err
		}
		var groups [2]gfx.BindGroupID
		for i := range groups {
			// The fog lighting entry does not sample smoke. Reuse this storage
			// slot to avoid extending the post layout on small devices.
			b := r.postBindings(t, r.shared.white)
			b.Hdr, b.Bloom, b.FogAtlas, b.SmokeVolume = g.media, g.lit[i], r.shared.white, buf
			groups[i], err = r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "fog.occlusion", Layout: r.lay.postPass, Entries: b.entries()})
			if err != nil {
				for _, id := range groups[:i] {
					r.Defer(id.Resource())
				}
				r.Defer(buf.Resource())
				return err
			}
		}
		for _, id := range g.lights {
			r.Defer(id.Resource())
		}
		r.Defer(s.buffer.Resource())
		g.lights = groups
		s.buffer, s.capacity = buf, n
	}
	if err := r.dev.WriteBuffer(s.buffer, 0, s.data); err != nil {
		return err
	}
	s.flags = flags
	s.last, s.current = s.current, s.last
	return nil
}

func (s *fogRayField) collect(r *Renderer, p *gfx.FramePacket) {
	s.current = s.current[:0]
	for _, in := range p.Instances {
		if mat, ok := r.material(in.Material); ok && (mat.blend || mat.noCast || waterShader(mat.lit.Shader)) {
			continue
		}
		m, ok := r.meshes.Get(meshHandle(in.Mesh))
		if !ok {
			continue
		}
		box := casterBox(&in.Transform, m)
		if !box.valid() {
			continue
		}
		caster := fogCaster{model: in.Transform, box: box}
		if rt := r.rt.meshes[in.Mesh]; rt != nil && !m.dynamic && m.joints == 0 && m.morphs == nil && !m.cut && int(in.Submesh) < len(rt.parts) {
			caster.mesh, caster.part = rt, int(in.Submesh)
		}
		s.current = append(s.current, caster)
	}
}

// Both sky passes sample the same casters. A single empty header keeps
// their layouts stable on dry frames or with rain shadowing disabled.
func (r *Renderer) prepareRainShadows(p *gfx.FramePacket) error {
	e := &p.Environment
	if !r.builtins || e.CloudCover.Map == nil && e.Optics == (weather.Optics{}) {
		return nil
	}
	c := &r.clouds
	s := &c.rainRays
	s.current = s.current[:0]
	if e.RainShadows {
		s.collect(r, p)
	}
	if s.buffer != 0 && slices.Equal(s.current, s.last) {
		return nil
	}
	s.build()
	if len(s.data) > s.capacity {
		n := (len(s.data)*5/4 + 15) &^ 15
		buf, err := r.dev.CreateBuffer(&gfx.BufferDesc{Label: "rain.visibility", Size: uint64(n), Usage: gfx.BufferStorage | gfx.BufferCopyDst, Tag: gfx.MemRenderTarget})
		if err != nil {
			return err
		}
		if err = r.dev.WriteBuffer(buf, 0, s.data); err != nil {
			r.Defer(buf.Resource())
			return err
		}
		r.Defer(c.g.Resource())
		c.g = 0
		r.Defer(s.buffer.Resource())
		s.buffer, s.capacity = buf, n
	} else if err := r.dev.WriteBuffer(s.buffer, 0, s.data); err != nil {
		return err
	}
	s.last, s.current = s.current, s.last
	c.rainVersion++
	return nil
}

func (s *fogRayField) build() {
	b := &s.tree
	b.lo, b.hi = b.lo[:0], b.hi[:0]
	s.primitives = s.primitives[:0]
	const triangleBudget = 65536
	for _, c := range s.current {
		if m := c.mesh; m != nil {
			first, end := m.parts[c.part].triOff, m.nTris
			if c.part+1 < len(m.parts) {
				end = m.parts[c.part+1].triOff
			}
			if end > first && int(end)*rayTriangleSize <= len(m.tris) && len(b.lo)+int(end-first) <= triangleBudget {
				for i := first; i < end; i++ {
					var tri [3]mgl32.Vec3
					for j := range tri {
						point := readStreamVec(m.tris[int(i)*rayTriangleSize+j*16:])
						tri[j] = c.model.Mul4x1(point.Vec4(1)).Vec3()
					}
					lo, hi := tri[0], tri[0]
					for k := range 3 {
						lo[k] = min(lo[k], tri[1][k], tri[2][k])
						hi[k] = max(hi[k], tri[1][k], tri[2][k])
					}
					b.lo, b.hi = append(b.lo, lo), append(b.hi, hi)
					s.primitives = append(s.primitives, [3]mgl32.Vec3{tri[0], tri[1].Sub(tri[0]), tri[2].Sub(tri[0])})
				}
				continue
			}
		}
		lo, hi := c.box.center.Sub(c.box.half), c.box.center.Add(c.box.half)
		b.lo, b.hi = append(b.lo, lo), append(b.hi, hi)
		s.primitives = append(s.primitives, [3]mgl32.Vec3{lo, hi, {}})
	}
	s.data = append(s.data[:0], make([]byte, 16)...)
	if len(b.lo) > 0 {
		b.build(4)
		s.encode(0)
	}
	putF32(s.data, float32(len(s.data)/16))
}

func (s *fogRayField) word(v mgl32.Vec3, w float32) {
	at := len(s.data)
	s.data = append(s.data, make([]byte, 16)...)
	putFloats(s.data[at:], v[:])
	putF32(s.data[at+12:], w)
}

// Preorder with a forward skip link after each subtree.
func (s *fogRayField) encode(i uint32) {
	b := &s.tree
	n := b.nodes[i]
	at := len(s.data)
	s.word(n.lo, 0)
	s.word(n.hi, float32(n.count))
	if n.count == 0 {
		s.encode(n.leftOrFirst)
		s.encode(n.leftOrFirst + 1)
	} else {
		for _, index := range b.order[n.leftOrFirst : n.leftOrFirst+n.count] {
			p := s.primitives[index]
			flag := float32(1)
			if p[2] == (mgl32.Vec3{}) {
				flag = 0
			}
			s.word(p[0], flag)
			s.word(p[1], 0)
			s.word(p[2], 0)
		}
	}
	putF32(s.data[at+12:], float32(len(s.data)/16))
}
