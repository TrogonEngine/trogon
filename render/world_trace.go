package render

import (
	"cmp"
	"encoding/binary"
	"errors"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"math"
	"slices"
)

// Stackless scene traversal shared by liquids and fire. Store it with the
// lighting tables so fragment shaders still fit the eight-buffer limit.
// A node has two rows, a triangle four. Reserve at most two nodes per face.
const (
	worldFaces = 65536
	worldRows  = 1 + 8*worldFaces
	fireRows   = 32 * 32 * 2 // eight radial transmittance samples per direction
)

type worldTrace struct {
	base, active uint32
	bvh          bvhBuilder
	faces        [][4]mgl32.Vec4
	posed        rtPoses
	order        []worldPart
	glass        uint32
	stats        WorldTraceStats
	rows         []mgl32.Vec4
	upload       []float32
}

// Table growth invalidates view bindings. Do this before preparing views.
func (s *worldTrace) reserve(r *Renderer, p *gfx.FramePacket) error {
	s.active = 0
	s.stats = WorldTraceStats{}
	if !r.builtins || s.base != 0 {
		return nil
	}
	if len(p.Liquids) == 0 {
		radiant := false
		if r.cfg.TransparentShadows {
			for _, in := range p.Instances {
				if m, ok := r.material(in.Material); ok && m.glass != nil && !m.noCast {
					radiant = true
					break
				}
			}
		}
		for i := range p.Volumes {
			v := &p.Volumes[i]
			if v.Glow > 0 || v.Emission != (mgl32.Vec3{}) {
				radiant = true
				break
			}
		}
		if !radiant {
			return nil
		}
	}
	first, err := r.extendTable(16 * (worldRows + fireRows*gfx.MaxVolumes))
	if errors.Is(err, gfx.ErrUnsupported) {
		return nil
	}
	if err != nil {
		return err
	}
	s.base = uint32(first / 16)
	return nil
}

// WorldTraceStats reports the bounded fallback geometry used for liquid
// reflections, fire occlusion and transmissive shadow casters.
type WorldTraceStats struct{ Faces, Omitted, Animated, Masked int }

func (r *Renderer) WorldTraceStats() WorldTraceStats { return r.worldTrace.stats }

type worldPart struct {
	index    int
	glass    bool
	distance float32
}

func (s *worldTrace) prepare(r *Renderer, p *gfx.FramePacket) error {
	previous := s.glass
	s.glass = 0
	defer func() {
		if previous != s.glass {
			r.shadowCache.invalidate()
		}
	}()
	world := len(p.Liquids) > 0 || r.plumes.radiant
	tint := r.cfg.TransparentShadows && !r.rt.on
	if s.base == 0 || !world && !tint {
		return nil
	}
	if r.animation.gpu {
		r.animation.sampleRayPalettes(p, nil)
		original := p.Joints
		p.Joints = r.animation.scratch
		defer func() { p.Joints = original }()
	}
	b := &s.bvh
	b.lo, b.hi, s.faces = b.lo[:0], b.hi[:0], s.faces[:0]
	s.order = s.order[:0]
	var eye mgl32.Vec3
	if len(p.Views) > 0 {
		eye = p.Views[0].View.Inv().Col(3).Vec3()
	}
	complete, panes := true, 0
	for i, in := range p.Instances {
		mat, ok := r.material(in.Material)
		if !ok || waterShader(mat.lit.Shader) {
			continue
		}
		pane := tint && mat.glass != nil && !mat.noCast
		if !pane && (!world || mat.blend) {
			continue
		}
		pos := in.Transform.Col(3).Vec3()
		dist := pos.Sub(eye).LenSqr()
		for _, item := range p.Liquids {
			if l, ok := r.liquids.liquids.Get(liquidHandle(item.Liquid)); ok {
				dist = min(dist, pos.Sub((*l).cfg.Min.Add((*l).cfg.Max).Mul(.5)).LenSqr())
			}
		}
		s.order = append(s.order, worldPart{i, pane, dist})
	}
	// Preserve nearby parts when the table fills. Resolve ties independently
	// of packet order. A partially represented glass set uses dither instead.
	slices.SortFunc(s.order, func(a, b worldPart) int {
		if a.glass != b.glass {
			if a.glass {
				return -1
			}
			return 1
		}
		if d := cmp.Compare(a.distance, b.distance); d != 0 {
			return d
		}
		x, y := &p.Instances[a.index], &p.Instances[b.index]
		if d := cmp.Compare(x.Mesh, y.Mesh); d != 0 {
			return d
		}
		if d := cmp.Compare(x.Submesh, y.Submesh); d != 0 {
			return d
		}
		if d := cmp.Compare(x.Material, y.Material); d != 0 {
			return d
		}
		if d := slices.Compare(x.Transform[:], y.Transform[:]); d != 0 {
			return d
		}
		if d := slices.Compare(x.Color[:], y.Color[:]); d != 0 {
			return d
		}
		return cmp.Compare(x.MotionID, y.MotionID)
	})
	for _, part := range s.order {
		i := part.index
		in := &p.Instances[i]
		m := r.rt.meshes[in.Mesh]
		mat, _ := r.material(in.Material)
		if m == nil || int(in.Submesh) >= len(m.parts) {
			s.stats.Omitted++
			if part.glass {
				complete = false
			}
			continue
		}
		sub := &m.parts[in.Submesh]
		first, last := sub.triOff, m.nTris
		if k := int(in.Submesh) + 1; k < len(m.parts) {
			last = m.parts[k].triOff
		}
		if len(s.faces) == worldFaces {
			s.stats.Omitted++
			if part.glass {
				complete = false
			}
			continue
		}
		var vertices []mgl32.Vec4
		wind := r.rayWind(p, i)
		if source := m.poseSource(in.Submesh, wind); source != nil {
			var input rayPoseInput
			input.wind = wind
			input.active = rayActive(r.morphs.state(int32(i)), r.morphs.data)
			if len(source.skin) > 0 {
				mesh, ok := r.meshes.Get(meshHandle(in.Mesh))
				if !ok {
					return gfx.ErrInvalidHandle
				}
				var err error
				input.joints, err = jointsOf(p, in, mesh)
				if err != nil {
					return err
				}
			}
			stream := r.rt.streams[in.Mesh]
			if _, err := stream.pose(r, source, false); err != nil {
				return err
			}
			if !s.posed.deformVertices(source, input) || len(sub.corners) != int(last-first)*3 {
				s.stats.Omitted++
				if part.glass {
					complete = false
				}
				continue
			}
			vertices = s.posed.vertices
			s.stats.Animated++
		} else if uint64(last)*rayTriangleSize > uint64(len(m.tris)) {
			s.stats.Omitted++
			if part.glass {
				complete = false
			}
			continue
		}
		// A miss has no screen colour. Carry the unlit or diffuse and
		// emissive terms in the otherwise unused triangle components.
		var color mgl32.Vec3
		for k := range color {
			color[k] = mat.base[k] * in.Color[k]
			if mat.lit.Features&LitUnlit == 0 {
				color[k] = color[k]*orOne(p.Environment.Intensity) + mat.emission[k]
			}
		}
		if part.glass {
			panes++
			words := mat.glass.words
			opacity := min(1, max(0, mat.base[3]*in.Color[3]))
			for k := range color {
				energy := mat.base[k] * in.Color[k] * words[3] * float32(math.Exp(-float64(max(0, words[2])*words[k+4])))
				color[k] = 1 - opacity + opacity*min(1, max(0, energy))
			}
		}
		var coverage rayAlpha
		if mat.mask {
			coverage = r.rt.alpha[mat.maps.BaseColorTex]
			if mat.rootAlpha != nil {
				coverage = *mat.rootAlpha
			}
			s.stats.Masked++
		}
		for j := first; j < last; j++ {
			if len(s.faces) == worldFaces {
				s.stats.Omitted++
				if part.glass {
					complete = false
				}
				break
			}
			var face [4]mgl32.Vec4
			if part.glass {
				face[3][2] = 1
				face[3][3] = float32(in.Channels)
			}
			if mat.mask {
				mask := worldMask(coverage, sub.uv, int(j-first), mat.cutoff, mat.base[3]*in.Color[3])
				if mask == 0 {
					continue
				}
				if mask != ^uint64(0) {
					face[3] = mgl32.Vec4{math.Float32frombits(uint32(mask)), math.Float32frombits(uint32(mask >> 32)), -1, 0}
				}
			}
			for v := range 3 {
				var q mgl32.Vec3
				if vertices != nil {
					q = vertices[sub.corners[int(j-first)*3+v]].Vec3()
				} else {
					for k := range q {
						q[k] = math.Float32frombits(binary.LittleEndian.Uint32(m.tris[int(j)*rayTriangleSize+16*v+4*k:]))
					}
				}
				face[v] = in.Transform.Mul4x1(q.Vec4(1)).Vec3().Vec4(color[v])
			}
			var lo, hi mgl32.Vec3
			for k := range lo {
				lo[k] = min(face[0][k], face[1][k], face[2][k])
				hi[k] = max(face[0][k], face[1][k], face[2][k])
			}
			if !finite(lo[0], lo[1], lo[2], hi[0], hi[1], hi[2]) {
				continue
			}
			face[1] = face[1].Vec3().Sub(face[0].Vec3()).Vec4(color[1])
			face[2] = face[2].Vec3().Sub(face[0].Vec3()).Vec4(color[2])
			if mat.noCast {
				face[0][3] = -1 - max(0, face[0][3])
			}
			b.lo, b.hi = append(b.lo, lo), append(b.hi, hi)
			s.faces = append(s.faces, face)
		}
	}
	if complete && panes > 0 {
		s.glass = s.base
	}
	s.stats.Faces = len(s.faces)
	if !world && s.glass == 0 {
		return nil
	}
	s.rows = append(s.rows[:0], mgl32.Vec4{})
	if len(s.faces) > 0 {
		b.build(4)
		s.emit(0)
	}
	s.rows[0] = mgl32.Vec4{float32(len(s.rows)), worldRows}
	s.active = s.base
	s.upload = s.upload[:0]
	for _, v := range s.rows {
		s.upload = append(s.upload, v[:]...)
	}
	return r.dev.WriteBuffer(r.shared.ltc, uint64(s.base)*16, floatBytes(s.upload))
}

// Preorder places the next child directly after its parent. On a miss
// jump over its entire subtree using the escape offset in lo.w.
func (s *worldTrace) emit(i uint32) {
	n := s.bvh.nodes[i]
	at := len(s.rows)
	s.rows = append(s.rows, n.lo.Vec4(0), n.hi.Vec4(float32(n.count)))
	if n.count == 0 {
		s.emit(n.leftOrFirst)
		s.emit(n.leftOrFirst + 1)
	} else {
		for _, j := range s.bvh.order[n.leftOrFirst : n.leftOrFirst+n.count] {
			s.rows = append(s.rows, s.faces[j][:]...)
		}
	}
	s.rows[at][3] = float32(len(s.rows))
}

// A compact coverage mask in barycentric space avoids sampling unbound
// material textures during the secondary traversal.
func worldMask(tex rayAlpha, uv []byte, tri int, cutoff, alpha float32) uint64 {
	if alpha < cutoff {
		return 0
	}
	if len(tex.pixels) == 0 || len(uv) < (tri+1)*24 {
		return ^uint64(0)
	}
	var points [3]mgl32.Vec2
	for i := range points {
		for k := range 2 {
			points[i][k] = math.Float32frombits(binary.LittleEndian.Uint32(uv[tri*24+8*i+4*k:]))
		}
	}
	var bits uint64
	for i := range 64 {
		x, y := (float32(i%8)+.5)/8, (float32(i/8)+.5)/8
		st := points[0].Mul(1 - x - y).Add(points[1].Mul(x)).Add(points[2].Mul(y))
		wrap := func(q float32, n uint32) uint32 {
			return min(n-1, uint32((float64(q)-math.Floor(float64(q)))*float64(n)))
		}
		k := wrap(st[1], tex.height)*tex.width + wrap(st[0], tex.width)
		if alpha*float32(tex.pixels[k]) >= 255*cutoff {
			bits |= 1 << i
		}
	}
	return bits
}
