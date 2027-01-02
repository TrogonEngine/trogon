package render

import (
	"cmp"
	"encoding/binary"
	"errors"
	"math"
	"slices"
	"sort"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Stackless scene traversal shared by liquids and fire. Store it with the
// lighting tables so fragment shaders still fit the eight-buffer limit.
// Per face, allow two two-row nodes, three geometry rows, three UV
// rows and one three-row material. Shared materials use a single header.
const (
	worldFaces = 65536
	tubeFaces  = 16384 // most that adaptive tube shadows search
	worldRows  = 1 + 13*worldFaces
	worldTree  = 7 // the nodes and the geometry
	worldMaps  = 64
	fireRows   = 32 * 32 * 2 // four packed radial profiles per cell
)

// A part that moves is searched apart for a while, so the rest of the world
// keeps its tree. Both counts are in frames.
const (
	worldMoves = 30  // how long a part that moved stays apart
	worldRests = 120 // when a part at rest is worth a new tree
)

type worldTrace struct {
	tubes         bool
	base, active  uint32
	mapBase       uint64
	maps          []rayTile
	tiles         map[raySource]uint32
	headers       map[int]uint32
	parts         []worldPart // one for each instance of the packet
	still, moving worldSet
	anchors       []mgl32.Vec3 // what the nearest faces are measured from
	light         worldLight
	ready         bool // the table holds rows
	// The tree of the parts at rest has rows start to split, that of the
	// moving ones split to end.
	start, split, end int
	stillMaps         int
	pose              rtPoses
	input             rayPoseInput
	rows              []mgl32.Vec4
	upload            []float32
	stats             WorldTraceStats
}

// differs reports a change that the eye may notice. The sun of a day that
// passes moves in every frame, and by less than a pixel's shade.
func (l worldLight) differs(old worldLight) bool {
	far := func(a, b mgl32.Vec3) bool {
		for k := range a {
			if d := mgl32.Abs(a[k] - b[k]); !(d <= .005*max(mgl32.Abs(a[k]), mgl32.Abs(b[k]))) {
				return true
			}
		}
		return false
	}
	return !(l.direction.Sub(old.direction).Len() <= .003) || far(l.color, old.color) || far(mgl32.Vec3{l.intensity}, mgl32.Vec3{old.intensity})
}

// WorldTraceStats describes the triangles that liquids reflect outside the
// picture and that stop the light of fires and long tubes.
type WorldTraceStats struct {
	Faces, Omitted   int // triangles in the table, and those that did not fit or have no geometry yet
	Animated, Masked int // instances with moving vertices, and alpha-tested ones
	Rebuilt          int // triangles that the last frame sorted anew
}

// WorldTraceStats returns the numbers of the last frame that used the table.
func (r *Renderer) WorldTraceStats() WorldTraceStats { return r.worldTrace.stats }

// worldPart is what the table shows of an instance.
type worldPart struct {
	mesh          *rtMesh       // nil for an instance that the table leaves out
	pose          *rayPoseInput // of vertices that move
	posed         bool
	mask, moving  bool
	rest          uint8 // frames since it moved
	submesh, tris uint32
	revision      uint64 // of a live mesh
	material      gfx.MaterialID
	transform     mgl32.Mat4
	color         mgl32.Vec4
}

// worldSet is one of the two trees and its faces, instance by instance.
type worldSet struct {
	bvh    bvhBuilder // over the runs
	runs   []worldRun
	faces  []worldFace
	packed [][3]mgl32.Vec4
}

// worldRun is the faces of one instance, in the order of its mesh's tree.
type worldRun struct {
	instance, first, last int
}

// worldLight is baked into the colour of faces without textures.
type worldLight struct {
	direction, color mgl32.Vec3
	intensity        float32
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
		if total > tubeFaces {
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

func (f *worldFace) nearer(g *worldFace) bool { return compareWorld(*f, *g) < 0 }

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

func (s *worldSet) sink(index int) {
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

func (s *worldSet) choose(f worldFace, most int) {
	if len(s.faces) < most {
		s.faces = append(s.faces, f)
		if len(s.faces) == most {
			for i := most/2 - 1; i >= 0; i-- {
				s.sink(i)
			}
		}
	} else if most > 0 && compareWorld(f, s.faces[0]) < 0 {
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

// look describes instance i as the table shows it. The pose is s.input.
func (s *worldTrace) look(r *Renderer, p *gfx.FramePacket, i int) (part worldPart, err error) {
	in := &p.Instances[i]
	mat, ok := r.material(in.Material)
	if !ok || mat.blend || waterShader(mat.lit.Shader) || mat.mask && mat.base[3]*in.Color[3] < mat.cutoff {
		return part, nil
	}
	m := r.rt.meshes[in.Mesh]
	if m == nil || int(in.Submesh) >= len(m.parts) {
		if mesh, ok := r.meshes.Get(meshHandle(in.Mesh)); ok && int(in.Submesh) < len(mesh.submeshes) {
			s.stats.Omitted += int(mesh.submeshes[in.Submesh].Count / 3)
		}
		return part, nil
	}
	last := m.nTris
	if k := int(in.Submesh) + 1; k < len(m.parts) {
		last = m.parts[k].triOff
	}
	part = worldPart{mesh: m, submesh: in.Submesh, tris: last - m.parts[in.Submesh].triOff, mask: mat.mask,
		material: in.Material, transform: in.Transform, color: in.Color}
	state := r.morphs.state(int32(i))
	stream := r.rt.streams[in.Mesh]
	wind := r.rayWind(p, i)
	source := m.poseSource(in.Submesh, wind)
	if source == nil || wind == nil && stream == nil && len(source.skin) == 0 && state == 0 {
		return part, nil
	}
	part.posed = true
	s.input.wind, s.input.active, s.input.joints = wind, rayActive(state, r.morphs.data), nil
	if stream != nil {
		part.revision = stream.revision
	}
	if len(source.skin) > 0 {
		mesh, ok := r.meshes.Get(meshHandle(in.Mesh))
		if !ok {
			return worldPart{}, nil
		}
		if s.input.joints, err = jointsOf(p, in, mesh); err != nil || len(s.input.joints) == 0 {
			return worldPart{}, err
		}
	}
	return part, nil
}

// worldChange tells which of the two sets to sort anew and which only to
// write again with other colours.
type worldChange struct{ still, moving, stillColor, movingColor bool }

// survey compares the packet with what the table holds.
func (s *worldTrace) survey(r *Renderer, p *gfx.FramePacket) (c worldChange, err error) {
	n := len(p.Instances)
	c.still = !s.ready || n != len(s.parts)
	for len(s.parts) < n {
		s.parts = append(s.parts, worldPart{rest: math.MaxUint8})
	}
	clear(s.parts[n:])
	s.parts = s.parts[:n]
	rested := false
	for i := range s.parts {
		old := &s.parts[i]
		next, err := s.look(r, p, i)
		if err != nil {
			return c, err
		}
		if next.posed {
			s.stats.Animated++
		}
		if next.mask {
			s.stats.Masked++
		}
		next.pose, next.moving, next.rest = old.pose, old.moving, old.rest
		if next.rest < math.MaxUint8 {
			next.rest++
		}
		same := next.mesh == old.mesh && next.submesh == old.submesh
		if !same {
			next.rest = math.MaxUint8 // another object
		} else if next.transform != old.transform || next.revision != old.revision || next.posed != old.posed || next.posed && !next.pose.equal(s.input) {
			same, next.rest = false, 0
		}
		if next.posed && !same {
			if next.pose == nil {
				next.pose = new(rayPoseInput)
			}
			next.pose.update(s.input)
		}
		switch {
		case !same:
			c.still = c.still || !next.moving
			c.moving = c.moving || next.moving
		case next.color != old.color || next.material != old.material:
			c.stillColor = c.stillColor || !next.moving
			c.movingColor = c.movingColor || next.moving
		}
		rested = rested || next.moving && next.rest > worldRests
		*old = next
	}
	s.input = rayPoseInput{}
	// Do not carry what stopped long ago through every further sort.
	c.still = c.still || c.moving && rested
	return c, nil
}

// collect adds the triangles of instance i, or keeps the nearest.
func (s *worldTrace) collect(r *Renderer, p *gfx.FramePacket, i, most int, set *worldSet) error {
	in, known := &p.Instances[i], &s.parts[i]
	m := known.mesh
	part := &m.parts[in.Submesh]
	first, last := part.triOff, part.triOff+known.tris
	if known.posed {
		source := m.poseSource(in.Submesh, known.pose.wind)
		if _, err := r.rt.streams[in.Mesh].pose(r, source, false); err != nil {
			return err
		}
		if len(part.corners) != int(known.tris)*3 || !s.pose.deformVertices(source, *known.pose) {
			return nil
		}
	} else if uint64(last)*rayTriangleSize > uint64(len(m.tris)) {
		return nil
	}
	for j := first; j < last; j++ {
		f := worldFace{instance: i, tri: j - first, material: in.Material, distance: math.MaxFloat32}
		for k := range f.points {
			var pos mgl32.Vec3
			if known.posed {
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
		for _, at := range s.anchors {
			f.distance = min(f.distance, worldDistance(lo, hi, at))
		}
		set.choose(f, most)
	}
	return nil
}

// gather builds the tree of the parts at rest or of those that move. Every
// mesh brings the tree of its triangles, so only the instances are sorted.
func (s *worldTrace) gather(r *Renderer, p *gfx.FramePacket, set *worldSet, moving bool, most int) error {
	b := &set.bvh
	b.lo, b.hi, set.runs, set.faces = b.lo[:0], b.hi[:0], set.runs[:0], set.faces[:0]
	for i := range s.parts {
		if part := &s.parts[i]; part.mesh != nil && part.moving == moving {
			if err := s.collect(r, p, i, most, set); err != nil {
				return err
			}
		}
	}
	if len(set.faces) == most {
		set.regroup()
	}
	for i := range set.faces {
		f := &set.faces[i]
		lo, hi := f.bounds()
		if n := len(set.runs) - 1; n >= 0 && set.runs[n].instance == f.instance {
			set.runs[n].last++
			for k := range 3 {
				b.lo[n][k], b.hi[n][k] = min(b.lo[n][k], lo[k]), max(b.hi[n][k], hi[k])
			}
			continue
		}
		set.runs = append(set.runs, worldRun{f.instance, i, i + 1})
		b.lo, b.hi = append(b.lo, lo), append(b.hi, hi)
	}
	if len(set.runs) > 0 {
		b.build(1)
	}
	s.stats.Rebuilt += len(set.faces)
	return nil
}

// regroup orders what choose left behind: the instance with the nearest face
// comes first, to get tiles for its pictures, whatever its place in the packet.
func (s *worldSet) regroup() {
	nearest := map[int]*worldFace{}
	for i := range s.faces {
		f := &s.faces[i]
		if old := nearest[f.instance]; old == nil || f.nearer(old) {
			nearest[f.instance] = f
		}
	}
	order := make([]worldFace, 0, len(nearest))
	for _, f := range nearest {
		order = append(order, *f)
	}
	slices.SortFunc(order, compareWorld)
	rank := make(map[int]int, len(order))
	for i := range order {
		rank[order[i].instance] = i
	}
	slices.SortFunc(s.faces, func(a, b worldFace) int {
		if a.instance != b.instance {
			return cmp.Compare(rank[a.instance], rank[b.instance])
		}
		return cmp.Compare(a.tri, b.tri)
	})
}

// wanted counts the triangles that the table would hold without a limit.
func (s *worldTrace) wanted() (n int) {
	for i := range s.parts {
		n += int(s.parts[i].tris)
	}
	return n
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
	err := s.update(r, p)
	s.ready = err == nil
	if err == nil {
		s.active = s.base
	}
	return err
}

// update writes what changed since the last frame that used the table.
func (s *worldTrace) update(r *Renderer, p *gfx.FramePacket) error {
	short := s.stats.Faces < s.wanted()
	s.stats = WorldTraceStats{}
	change, err := s.survey(r, p)
	if err != nil {
		return err
	}
	// The anchors only choose between faces when not all fit.
	known := len(s.anchors)
	for _, l := range r.liquids.drawn {
		s.anchors = append(s.anchors, l.center)
	}
	for k := range p.Volumes {
		s.anchors = append(s.anchors, p.Volumes[k].Transform.Col(3).Vec3())
	}
	if short && !slices.Equal(s.anchors[:known], s.anchors[known:]) {
		change.still = true
	}
	s.anchors = slices.Delete(s.anchors, 0, known)
	if light := (worldLight{p.Sun.Direction, p.Sun.Color, orOne(p.Environment.Intensity)}); light.differs(s.light) {
		s.light, change.stillColor = light, true
	}
	if change.still {
		change.moving = true
		most := s.divide()
		if err := s.gather(r, p, &s.still, false, most); err != nil {
			return err
		}
	}
	if change.moving {
		if err := s.gather(r, p, &s.moving, true, worldFaces-len(s.still.faces)); err != nil {
			return err
		}
	}
	s.stats.Faces = len(s.still.faces) + len(s.moving.faces)
	s.stats.Omitted += s.wanted() - s.stats.Faces
	first := len(s.rows)
	if change.still || change.stillColor {
		first = 1
		s.layoutStill(r, p)
		s.layoutMoving(r, p)
	} else if change.moving || change.movingColor {
		first = s.split
		s.layoutMoving(r, p)
	}
	head := mgl32.Vec4{float32(s.end), worldRows, float32(s.start)}
	if s.tubes && s.stats.Faces > 0 {
		head[3] = 1
	}
	if first == 1 {
		first = 0 // one write
	} else if s.rows[0] != head {
		if err := r.dev.WriteBuffer(r.shared.ltc, uint64(s.base)*16, floatBytes(head[:])); err != nil {
			return err
		}
	}
	s.rows[0] = head
	if first == len(s.rows) {
		return nil
	}
	s.upload = s.upload[:0]
	for _, v := range s.rows[first:] {
		s.upload = append(s.upload, v[:]...)
	}
	return r.dev.WriteBuffer(r.shared.ltc, uint64(s.base+uint32(first))*16, floatBytes(s.upload))
}

// divide sets apart what moved lately and returns how many faces at rest
// fit. In a table that is too small, moving parts may take a quarter and
// what the others leave.
func (s *worldTrace) divide() int {
	var rest, move int
	for i := range s.parts {
		part := &s.parts[i]
		part.moving = part.mesh != nil && part.rest < worldMoves
		if part.moving {
			move += int(part.tris)
		} else {
			rest += int(part.tris)
		}
	}
	return worldFaces - min(move, max(worldFaces/4, worldFaces-rest))
}

// layoutStill writes the materials and the tree of the parts at rest. The
// other tree must follow at once: a ray passes from one to the next.
func (s *worldTrace) layoutStill(r *Renderer, p *gfx.FramePacket) {
	if s.tiles == nil {
		s.headers, s.tiles = make(map[int]uint32), make(map[raySource]uint32)
	}
	clear(s.tiles)
	s.maps, s.rows = s.maps[:0], append(s.rows[:0], mgl32.Vec4{})
	s.pack(r, p, &s.still)
	s.start = len(s.rows)
	s.rows = slices.Grow(s.rows, worldTree*len(s.still.faces))[:s.start+worldTree*len(s.still.faces)]
	s.split = s.emit(&s.still, s.start)
	s.stillMaps = len(s.maps)
}

// layoutMoving writes the tree of the moving parts, then their materials.
func (s *worldTrace) layoutMoving(r *Renderer, p *gfx.FramePacket) {
	for _, tile := range s.maps[s.stillMaps:] {
		delete(s.tiles, tile.source)
	}
	s.maps = s.maps[:s.stillMaps]
	size := worldTree * len(s.moving.faces)
	s.rows = slices.Grow(s.rows[:s.split], size)[:s.split+size]
	s.pack(r, p, &s.moving)
	s.end = s.emit(&s.moving, s.split)
}

func (s *worldTrace) pack(r *Renderer, p *gfx.FramePacket, set *worldSet) {
	clear(s.headers)
	set.packed = set.packed[:0]
	for i := range set.faces {
		set.packed = append(set.packed, s.surface(r, p, &set.faces[i]))
	}
}

// jobs lists the tiles to draw again: the picture of a film may have changed.
func (s *worldTrace) jobs() []rayTile {
	if s.active == 0 {
		return nil
	}
	return s.maps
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

// surface returns the rows of a face and adds those of its material.
func (s *worldTrace) surface(r *Renderer, p *gfx.FramePacket, f *worldFace) [3]mgl32.Vec4 {
	in := &p.Instances[f.instance]
	mat, _ := r.material(in.Material)
	face := f.points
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
		return face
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
		if mat.mask && maps[0] == 0 && len(r.rt.alpha[mat.rayMaps.BaseColor].pixels) > 0 {
			maps[0] = -1 // no tile was left: each triangle has a coarse mask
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
			var corners [3]mgl32.Vec2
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
				corners[k] = a
				s.rows = append(s.rows, mgl32.Vec4{a[0], a[1], b[0], b[1]})
			}
			if maps[0] < 0 {
				bits := worldMask(r.rt.alpha[mat.rayMaps.BaseColor], corners, mat.clampBase, mat.cutoff, maps[2])
				row := &s.rows[int(uv)]
				row[0], row[1] = math.Float32frombits(uint32(bits)), math.Float32frombits(uint32(bits>>32))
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
	return face
}

// emit writes the tree of a set from a row on and returns the row after it.
func (s *worldTrace) emit(set *worldSet, at int) int {
	if len(set.runs) == 0 {
		return at
	}
	at, _, _ = s.top(set, 0, at)
	return at
}

// top writes a node over instances. Preorder places the next child directly
// after its parent. On a miss jump over its entire subtree using the escape
// offset in lo.w.
func (s *worldTrace) top(set *worldSet, i uint32, at int) (next int, lo, hi mgl32.Vec3) {
	n := set.bvh.nodes[i]
	if n.count != 0 {
		run := set.runs[set.bvh.order[n.leftOrFirst]]
		part := &s.parts[run.instance]
		return s.branch(set, part.mesh, &part.mesh.parts[part.submesh], 0, run.first, run.last, at)
	}
	next, _, _ = s.top(set, n.leftOrFirst, at+2)
	next, _, _ = s.top(set, n.leftOrFirst+1, next)
	s.rows[at], s.rows[at+1] = n.lo.Vec4(float32(next)), n.hi.Vec4(0)
	return next, n.lo, n.hi
}

// branch writes the part of a mesh's own tree that leads to the faces from
// first to last, with boxes around where they are now.
func (s *worldTrace) branch(set *worldSet, m *rtMesh, part *rtPart, i uint32, first, last, at int) (next int, lo, hi mgl32.Vec3) {
	n := part.node(m, i)
	next = at + 2
	if n.count == 0 {
		// The triangles of the left child come before those of the right.
		right := part.node(m, n.leftOrFirst+1)
		for right.count == 0 {
			right = part.node(m, right.leftOrFirst)
		}
		split := first + sort.Search(last-first, func(k int) bool { return set.faces[first+k].tri >= right.leftOrFirst })
		switch split {
		case first:
			return s.branch(set, m, part, n.leftOrFirst+1, first, last, at)
		case last:
			return s.branch(set, m, part, n.leftOrFirst, first, last, at)
		}
		var a, b mgl32.Vec3
		next, lo, hi = s.branch(set, m, part, n.leftOrFirst, first, split, next)
		next, a, b = s.branch(set, m, part, n.leftOrFirst+1, split, last, next)
		for k := range 3 {
			lo[k], hi[k] = min(lo[k], a[k]), max(hi[k], b[k])
		}
		s.rows[at], s.rows[at+1] = lo.Vec4(float32(next)), hi.Vec4(0)
		return next, lo, hi
	}
	lo, hi = set.faces[first].bounds()
	for j := first; j < last; j++ {
		a, b := set.faces[j].bounds()
		for k := range 3 {
			lo[k], hi[k] = min(lo[k], a[k]), max(hi[k], b[k])
		}
		next += copy(s.rows[next:], set.packed[j][:])
	}
	s.rows[at], s.rows[at+1] = lo.Vec4(float32(next)), hi.Vec4(float32(last-first))
	return next, lo, hi
}

// node reads the links of a node of the part's tree.
func (p *rtPart) node(m *rtMesh, i uint32) bvhNode {
	if p.tree != nil {
		return p.tree[i]
	}
	b := m.nodes[(p.nodeOff+i)*gpuBvhNodeSize:]
	return bvhNode{leftOrFirst: binary.LittleEndian.Uint32(b[12:]), count: binary.LittleEndian.Uint32(b[28:])}
}

// worldMask samples the opacity of a triangle on 8 by 8 points between its
// first corner and the two others, one bit each.
func worldMask(tex rayAlpha, uv [3]mgl32.Vec2, clamped bool, cutoff, alpha float32) (bits uint64) {
	place := func(q float32, n uint32) uint32 {
		if clamped {
			q = min(max(q, 0), 1)
		} else {
			q -= float32(math.Floor(float64(q)))
		}
		return min(n-1, uint32(q*float32(n)))
	}
	for i := range 64 {
		x, y := (float32(i%8)+.5)/8, (float32(i/8)+.5)/8
		st := uv[0].Mul(1 - x - y).Add(uv[1].Mul(x)).Add(uv[2].Mul(y))
		if alpha*float32(tex.pixels[place(st[1], tex.height)*tex.width+place(st[0], tex.width)]) >= 255*cutoff {
			bits |= 1 << i
		}
	}
	return bits
}
