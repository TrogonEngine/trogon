package render

import (
	"cmp"
	"errors"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
)

// Stackless scene traversal shared by liquids and fire. Store it with the
// lighting tables so fragment shaders still fit the eight-buffer limit.
// Per face, allow two two-row nodes, three geometry rows, three UV
// rows and one three-row material. Shared materials use a single header.
const (
	worldFaces = 16384
	worldRows  = 1 + 13*worldFaces
	worldMaps  = 64
	fireRows   = 32 * 32 * 2 // four packed radial profiles per cell
)

type worldTrace struct {
	tubes        bool
	base, active uint32
	mapBase      uint64
	maps         []rayTile
	tiles        map[raySource]uint32
	headers      map[int]uint32
	bvh          bvhBuilder
	faces        []worldFace
	pose         rtPoses
	rows         []mgl32.Vec4
	upload       []float32
}

// Adaptive tube visibility needs every blocker, unlike reflection maps
// which can retain only nearby faces. Keep cube filtering for scenes the
// small shared traversal cannot represent.
func (r *Renderer) tubeBlockers(p *gfx.FramePacket) bool {
	if !r.wantsFrameRays(p) {
		return false
	}
	long := false
	for i := range p.Lights {
		l := &p.Lights[i]
		if l.Shadows && splitTube(l, 12) {
			if unshared(l.Channels) != 0 {
				return false
			}
			long = true
		}
	}
	if !long {
		return false
	}
	var total uint64
	for i := range p.Instances {
		in := &p.Instances[i]
		m, ok := r.meshes.Get(meshHandle(in.Mesh))
		if !ok || int(in.Submesh) >= len(m.submeshes) || m.cut || m.cloth != nil {
			return false
		}
		total += uint64(m.submeshes[in.Submesh].Count / 3)
		if total > worldFaces {
			return false
		}
	}
	return total > 0
}

// Water and participating media use a CPU-built traversal. Unlike the
// optional tube refinement, they cannot fall back to the shadow maps.
func (r *Renderer) needsWorldGeometry(p *gfx.FramePacket) bool {
	if len(p.Liquids) > 0 || len(p.Volumes) > 0 && r.cfg.VolumeMultipleScattering && len(p.Lights) > 0 {
		return true
	}
	for i := range p.Volumes {
		v := &p.Volumes[i]
		if v.Glow > 0 || v.Emission != (mgl32.Vec3{}) {
			return true
		}
	}
	return false
}

// Table growth invalidates view bindings. Do this before preparing views.
func (s *worldTrace) reserve(r *Renderer, p *gfx.FramePacket) error {
	s.active = 0
	s.tubes = r.tubeBlockers(p)
	s.maps = s.maps[:0]
	if !r.builtins || !s.tubes && !r.needsWorldGeometry(p) {
		return nil
	}
	if s.base != 0 {
		return s.reserveMaps(r, p)
	}
	first, err := r.extendTable(16 * (worldRows + 2*fireRows*gfx.MaxVolumes))
	if errors.Is(err, gfx.ErrUnsupported) {
		return nil
	}
	if err != nil {
		return err
	}
	s.base = uint32(first / 16)
	return s.reserveMaps(r, p)
}

// Allocate texture space only for scenes that actually use it. The
// compute tile pass needs aligned storage offsets in the shared table.
func (s *worldTrace) reserveMaps(r *Renderer, p *gfx.FramePacket) error {
	if s.mapBase != 0 {
		return nil
	}
	for i := range p.Instances {
		mat, ok := r.material(p.Instances[i].Material)
		if !ok || mat.blend || mat.rayMaps.BaseColor == 0 && mat.rayMaps.Emissive == 0 {
			continue
		}
		align := max(16, uint64(r.dev.Caps().Limits.MinStorageBufferOffsetAlignment))
		first, err := r.extendTable(worldMaps*rayTileBytes + align)
		if errors.Is(err, gfx.ErrUnsupported) {
			return nil
		}
		if err != nil {
			return err
		}
		s.mapBase = (first + align - 1) / align * align
		break
	}
	return nil
}

type worldFace struct {
	points   [3]mgl32.Vec4
	instance int
	tri      uint32
	distance float32
	material gfx.MaterialID
}

// Keep the nearest faces in a bounded max heap. A mesh can span several
// spatial regions, including both sides of the triangle budget. Tie break
// on world coordinates so reversing instance submission keeps the same set.
func compareWorld(a, b worldFace) int {
	if d := cmp.Compare(a.distance, b.distance); d != 0 {
		return d
	}
	for k := range a.points {
		if d := slices.Compare(a.points[k][:3], b.points[k][:3]); d != 0 {
			return d
		}
	}
	if d := cmp.Compare(a.material, b.material); d != 0 {
		return d
	}
	return cmp.Compare(a.tri, b.tri)
}

func (s *worldTrace) sink(index int) {
	for {
		child := 2*index + 1
		if child >= len(s.faces) {
			return
		}
		if child+1 < len(s.faces) && compareWorld(s.faces[child+1], s.faces[child]) > 0 {
			child++
		}
		if compareWorld(s.faces[child], s.faces[index]) <= 0 {
			return
		}
		s.faces[index], s.faces[child] = s.faces[child], s.faces[index]
		index = child
	}
}

func (s *worldTrace) choose(f worldFace) {
	if len(s.faces) < worldFaces {
		s.faces = append(s.faces, f)
		if len(s.faces) == worldFaces {
			for i := worldFaces/2 - 1; i >= 0; i-- {
				s.sink(i)
			}
		}
	} else if compareWorld(f, s.faces[0]) < 0 {
		s.faces[0] = f
		s.sink(0)
	}
}

func (f *worldFace) bounds() (lo, hi mgl32.Vec3) {
	for k := range lo {
		lo[k] = min(f.points[0][k], f.points[1][k], f.points[2][k])
		hi[k] = max(f.points[0][k], f.points[1][k], f.points[2][k])
	}
	return
}

func worldDistance(lo, hi, p mgl32.Vec3) float32 {
	var d float32
	for k := range p {
		gap := max(lo[k]-p[k], p[k]-hi[k], 0)
		d += gap * gap
	}
	return d
}

func (s *worldTrace) collect(r *Renderer, p *gfx.FramePacket, i int) error {
	in := &p.Instances[i]
	m := r.rt.meshes[in.Mesh]
	mat, ok := r.material(in.Material)
	if !ok || mat.blend || m == nil || int(in.Submesh) >= len(m.parts) || waterShader(mat.lit.Shader) {
		return nil
	}
	part := &m.parts[in.Submesh]
	first, last := part.triOff, m.nTris
	if k := int(in.Submesh) + 1; k < len(m.parts) {
		last = m.parts[k].triOff
	}
	state := r.morphs.state(int32(i))
	stream := r.rt.streams[in.Mesh]
	wind := r.rayWind(p, i)
	source := m.poseSource(in.Submesh, wind)
	posed := source != nil && (wind != nil || stream != nil || len(source.skin) != 0 || state != 0)
	if posed {
		input := rayPoseInput{wind: wind, active: rayActive(state, r.morphs.data)}
		if len(source.skin) > 0 {
			mesh, ok := r.meshes.Get(meshHandle(in.Mesh))
			if !ok {
				return nil
			}
			joints, err := jointsOf(p, in, mesh)
			if err != nil || len(joints) == 0 {
				return err
			}
			input.joints = joints
		}
		if _, err := stream.pose(r, source, false); err != nil {
			return err
		}
		if len(part.corners) != int(last-first)*3 || !s.pose.deformVertices(source, input) {
			return nil
		}
	} else if uint64(last)*rayTriangleSize > uint64(len(m.tris)) {
		return nil
	}
	for j := first; j < last; j++ {
		f := worldFace{instance: i, tri: j - first, material: in.Material, distance: math.MaxFloat32}
		for k := range f.points {
			var pos mgl32.Vec3
			if posed {
				pos = s.pose.vertices[part.corners[int(j-first)*3+k]].Vec3()
			} else {
				pos = readStreamVec(m.tris[int(j)*rayTriangleSize+16*k:])
			}
			f.points[k] = in.Transform.Mul4x1(pos.Vec4(1))
		}
		lo, hi := f.bounds()
		if !finite(lo[0], lo[1], lo[2], hi[0], hi[1], hi[2]) {
			continue
		}
		for _, l := range r.liquids.drawn {
			f.distance = min(f.distance, worldDistance(lo, hi, l.center))
		}
		for k := range p.Volumes {
			f.distance = min(f.distance, worldDistance(lo, hi, p.Volumes[k].Transform.Col(3).Vec3()))
		}
		s.choose(f)
	}
	return nil
}

func (s *worldTrace) prepare(r *Renderer, p *gfx.FramePacket) error {
	scatter := len(r.plumes.drawn) > 0 && r.plumes.uniforms.Count[3] != 0
	if s.base == 0 || len(p.Liquids) == 0 && !r.plumes.radiant && !scatter && !s.tubes {
		return nil
	}
	if r.animation.gpu {
		r.animation.sampleRayPalettes(p, nil)
		pose := *p
		pose.Joints = r.animation.scratch
		p = &pose
	}
	b := &s.bvh
	b.lo, b.hi, s.faces = b.lo[:0], b.hi[:0], s.faces[:0]
	for i := range p.Instances {
		if err := s.collect(r, p, i); err != nil {
			return err
		}
	}
	if len(s.faces) == worldFaces {
		slices.SortFunc(s.faces, compareWorld)
	}
	s.rows = append(s.rows[:0], mgl32.Vec4{})
	if s.headers == nil {
		s.headers = make(map[int]uint32)
		s.tiles = make(map[raySource]uint32)
	}
	clear(s.headers)
	clear(s.tiles)
	for j := range s.faces {
		f := &s.faces[j]
		lo, hi := f.bounds()
		b.lo, b.hi = append(b.lo, lo), append(b.hi, hi)
		s.surface(r, p, f)
	}
	start := len(s.rows)
	if len(s.faces) > 0 {
		b.build(4)
		s.emit(0)
	}
	s.rows[0] = mgl32.Vec4{float32(len(s.rows)), worldRows, float32(start)}
	if s.tubes && len(s.faces) > 0 {
		s.rows[0][3] = 1
	}
	s.active = s.base
	s.upload = s.upload[:0]
	for _, v := range s.rows {
		s.upload = append(s.upload, v[:]...)
	}
	return r.dev.WriteBuffer(r.shared.ltc, uint64(s.base)*16, floatBytes(s.upload))
}

func (s *worldTrace) tile(r *Renderer, id gfx.TextureID, root gfx.BufferID) float32 {
	if id == 0 || s.mapBase == 0 {
		return 0
	}
	if _, neural := r.neural.resident[id]; neural {
		return 0
	}
	key := raySource{texture: id, root: root}
	if off, ok := s.tiles[key]; ok {
		return float32(off)
	}
	if len(s.maps) >= worldMaps {
		return 0
	}
	off := s.mapBase + uint64(len(s.maps))*rayTileBytes
	s.maps = append(s.maps, rayTile{source: key, offset: off})
	s.tiles[key] = uint32(off / 16)
	return float32(off / 16)
}

func (s *worldTrace) surface(r *Renderer, p *gfx.FramePacket, f *worldFace) {
	in := &p.Instances[f.instance]
	mat, _ := r.material(in.Material)
	face := &f.points
	edge := face[1].Vec3().Sub(face[0].Vec3())
	side := face[2].Vec3().Sub(face[0].Vec3())
	if !mat.mask && mat.rayMaps.BaseColor == 0 && mat.rayMaps.Emissive == 0 {
		// Constant material. Carry its radiance directly in the three
		// spare components so the traversal needs no dependent fetch.
		sun := float32(0)
		if n := edge.Cross(side); n.LenSqr() > 1e-16 {
			sun = max(0, -n.Normalize().Dot(p.Sun.Direction)) / math.Pi
		}
		for k := range face {
			c := in.Color[k] * mat.base[k]
			if mat.lit.Features&LitUnlit == 0 {
				c = c*(orOne(p.Environment.Intensity)+sun*p.Sun.Color[k]) + mat.emission[k]
			}
			face[k][3] = max(0, c)
		}
		if mat.noCast {
			face[0][3] = -1 - face[0][3]
		}
		face[1] = edge.Vec4(face[1][3])
		face[2] = side.Vec4(face[2][3])
		return
	}
	slot := s.headers[f.instance]
	if slot == 0 {
		slot = uint32(len(s.rows))
		s.headers[f.instance] = slot
		tint := mat.base
		for k := range tint {
			tint[k] *= in.Color[k]
		}
		cut := -float32(1)
		if mat.mask {
			cut = max(0, mat.cutoff)
		}
		var root gfx.BufferID
		if mat.virtualBase {
			root = mat.uniform
		}
		maps := mgl32.Vec4{s.tile(r, mat.rayMaps.BaseColor, root), s.tile(r, mat.rayMaps.Emissive, 0), tint[3]}
		if mat.clampBase {
			maps[3] = 1
		}
		glow := mat.emission.Vec3().Vec4(orOne(p.Environment.Intensity))
		if mat.lit.Features&LitUnlit != 0 {
			glow = mgl32.Vec4{0, 0, 0, -1}
		}
		s.rows = append(s.rows, tint.Vec3().Vec4(cut), glow, maps)
	}
	maps := s.rows[slot+2]
	uv := float32(0)
	if maps[0] != 0 || maps[1] != 0 {
		part := &r.rt.meshes[in.Mesh].parts[in.Submesh]
		if len(part.uv) > 0 {
			uv = float32(len(s.rows))
			for k := range 3 {
				idx := int(f.tri)*3 + k
				read := func(set gfx.TextureSet) mgl32.Vec2 {
					buf := part.uv[idx*8:]
					if len(part.extra) > 0 && mat.rayMaps.UV1&set != 0 {
						buf = part.extra[idx*24:]
					}
					return mgl32.Vec2{readStreamFloat(buf), readStreamFloat(buf[4:])}
				}
				a, b := read(gfx.TexBaseColor), read(gfx.TexEmissive)
				s.rows = append(s.rows, mgl32.Vec4{a[0], a[1], b[0], b[1]})
			}
		}
	}
	face[0][3] = float32(slot)
	if mat.noCast {
		face[0][3] *= -1
	}
	face[1] = edge.Vec4(uv)
	face[2] = side.Vec4(-1)
	if mat.mask {
		face[2][3] = -2
	}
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
			s.rows = append(s.rows, s.faces[j].points[:]...)
		}
	}
	s.rows[at][3] = float32(len(s.rows))
}
