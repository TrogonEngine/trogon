package render

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
)

const (
	// MaxSurfaceDecals is the number of visible boxes that can share the
	// pre-lighting pass, and of boxes that ray hits can show.
	MaxSurfaceDecals = len(gpuSurfaceDecals{}.Boxes)

	surfaceEnabled           = litFeatureEnd // immediately after litFeatures
	surfaceExcludeRestricted = surfaceEnabled << 1
)

// rayProjection is a box as ray hits see it: with the original region of
// its maps, which are in the order of coverageKey.maps.
type rayProjection struct {
	box  gpuSurfaceBox
	maps [5]gfx.TextureID
}

type surfaceState struct {
	rays              []rayProjection
	sheet             decalSheet
	unready           bool // the frame's sheet waits for a pipeline
	selectBox         func(gfx.Decal) bool
	layout            gfx.BindGroupLayoutID
	buffer            gfx.BufferID
	groups            map[gfx.BufferID]gfx.BindGroupID
	graphs            map[string]string
	atlas             surfaceDecalsBindings
	material          gfx.MaterialID
	count, restricted int
	data              [gpuSurfaceDecalsSize]byte
	resident          []byte
}

// SetSurfaceDecals routes selected packet decals to the PBR shader.
// Each selected channel blends into the receiving material before lighting.
// Projectors may use separate textures and PBR factors. They apply in stable decal order before
// all conventional decals. The first MaxSurfaceDecals boxes in a view or a
// probe's box are kept, and DecalStats.Overflow counts the others. A nil
// selector restores the conventional pass. Call between frames.
//
// Both SetDecalChannels and SetDecalFilter apply. Animated PBR and surface
// graphs receive projections. Unlit and third-party shaders are excluded.
func (r *Renderer) SetSurfaceDecals(selectBox func(gfx.Decal) bool) error {
	if r.closed {
		return gfx.ErrClosed
	}
	if r.inFrame {
		return errors.New("render: SetSurfaceDecals inside a frame")
	}
	s := &r.decals.surface
	if selectBox == nil {
		s.release(r)
	} else if s.layout == 0 {
		if !r.builtins {
			return fmt.Errorf("render: %w: surface decals require the opaque pass", gfx.ErrUnsupported)
		}
		desc := layoutSurfaceDecals()
		for i := range desc.Entries {
			// The vertex stage has no use for them, and needs the place.
			desc.Entries[i].Visibility = gfx.StageFragment
		}
		desc.Entries = append(layoutMaterial().Entries, desc.Entries...)
		layout, err := r.dev.CreateBindGroupLayout(&desc)
		if err != nil {
			return err
		}
		s.layout = layout
	}
	if selectBox != nil {
		src, _ := builtinFile("lit.wgsl")
		if err := s.register(r, LitShader, strings.Replace(src, "#include \"lit_vertex.wgsl\"", "", 1)); err != nil {
			return err
		}
		for name, fragment := range s.graphs {
			if err := s.register(r, name, fragment); err != nil {
				return err
			}
		}
	}
	r.invalidateResident()
	s.selectBox = selectBox
	return nil
}

func (s *surfaceState) release(r *Renderer) {
	s.sheet.free(r)
	s.rays = nil
	s.clearGroups(r)
	if s.buffer != 0 {
		r.Defer(s.buffer.Resource())
	}
	s.atlas = surfaceDecalsBindings{}
	s.material, s.buffer, s.count, s.restricted = 0, 0, 0, 0
}

// Partition the sorted indices and select a tile per distinct set of maps.
func (s *surfaceState) prepare(r *Renderer, p *gfx.FramePacket) error {
	d := &r.decals
	var u gpuSurfaceDecals
	var id gfx.MaterialID
	// Turning a camera must not rebuild the sheet. It holds the maps of all
	// selected boxes when they fit, and else those of the visible ones.
	var every, sets decalSets
	var maps [MaxSurfaceDecals]materialBindings
	var bounds [MaxSurfaceDecals]projectionBounds
	fits, traced := true, r.wantsFrameRays(p)
	s.count, s.restricted = 0, 0
	keep := d.order[:0]
	for _, i := range d.order {
		g := p.Decals[i]
		// The sheet copies ordinary texels. Compressed models need the
		// projector pass, which decodes them directly with explicit gradients.
		m, ok := r.material(g.Material)
		if !ok {
			return gfx.ErrInvalidHandle
		}
		if !s.selectBox(g) || m.lit.Shader == neuralShader {
			keep = append(keep, i)
			continue
		}
		bits := d.channelBits(g)
		if bits == 0 {
			continue
		}
		region := g.Region
		if region == (mgl32.Vec4{}) {
			region = mgl32.Vec4{0, 0, 1, 1}
		}
		if !(region[0] >= 0 && region[1] >= 0 && region[2] > 0 && region[3] > 0 && region[0]+region[2] <= 1 && region[1]+region[3] <= 1) {
			return errors.New("invalid decal atlas region")
		}
		id = g.Material
		inv := g.Transform.Inv()
		if !finite(inv[:]...) {
			return errors.New("surface decal has no finite inverse")
		}
		least, scale := decalFade(g.MaxAngle)
		box := gpuSurfaceBox{Region: region, Factors: m.coatingFactors, Glow: m.coatingGlow, Inv0: inv.Row(0), Inv1: inv.Row(1), Inv2: inv.Row(2), Tint: mgl32.Vec4{g.Color[0] * m.base[0], g.Color[1] * m.base[1], g.Color[2] * m.base[2], g.Color[3] * m.base[3]}, Params: mgl32.Vec4{least, scale, 0, float32(bits)}}
		if d.filter.Receiver != nil && (d.filter.Projector == nil || d.filter.Projector(g)) {
			box.Params[2] = 1
		}
		if traced && len(s.rays) < MaxSurfaceDecals {
			t := &m.rayMaps
			s.rays = append(s.rays, rayProjection{box, [5]gfx.TextureID{t.BaseColor, t.Emissive, t.MetallicRoughness, t.Normal, t.Occlusion}})
		}
		if fits {
			fits = every.add(m.maps) >= 0
		}
		bound := projectionBox(g.Transform)
		if !bound.visible(p) {
			continue
		}
		if int(u.Count) == MaxSurfaceDecals {
			r.stats.Decals.Overflow++
			continue
		}
		if box.Params[2] != 0 {
			s.restricted++
		}
		bounds[u.Count], maps[u.Count] = bound, m.maps
		sets.add(m.maps)
		u.Boxes[u.Count] = box
		u.Count++
	}
	d.order = keep
	if u.Count == 0 {
		return nil
	}
	if s.buffer == 0 {
		buf, err := r.dev.CreateBuffer(&gfx.BufferDesc{Label: "decals.surface", Size: gpuSurfaceDecalsSize, Usage: gfx.BufferUniform | gfx.BufferCopyDst, Tag: gfx.MemUniform})
		if err != nil {
			return err
		}
		s.buffer = buf
		s.resident = s.resident[:0]
	}
	if fits {
		sets = every
	}
	sheet, err := s.sheet.assign(r, sets)
	if err != nil {
		return err
	}
	if sets.n > 1 {
		for i := range u.Count {
			u.Boxes[i].Region = sets.region(sets.add(maps[i]), u.Boxes[i].Region)
		}
	}
	m, _ := r.material(id)
	b := surfaceDecalsBindings{Projections: s.buffer, Coating: m.uniform, CoatingBase: sheet[0], CoatingMr: sheet[1], CoatingNormal: sheet[2], CoatingAo: sheet[3], CoatingGlow: sheet[4]}
	if s.atlas != b {
		s.clearGroups(r)
		s.atlas = b
	}
	s.material = id
	indexProjections(&u, bounds[:u.Count])
	u.Encode(s.data[:])
	s.count = int(u.Count)
	// The uniform consists of vec4 rows plus a final row for the count.
	return writeResidentRecords(r.dev, s.buffer, &s.resident, s.data[:], 16)
}

// projectionBounds is a box in the world around a projector, whatever its
// rotation and shear.
type projectionBounds struct{ lo, hi mgl32.Vec3 }

func projectionBox(m mgl32.Mat4) projectionBounds {
	center := m.Col(3).Vec3()
	var half mgl32.Vec3
	for k := range half {
		half[k] = .5 * (mgl32.Abs(m[k]) + mgl32.Abs(m[k+4]) + mgl32.Abs(m[k+8]))
	}
	return projectionBounds{center.Sub(half), center.Add(half)}
}

// visible reports whether a view of the packet or the capture of one of its
// probes can show the box.
func (b projectionBounds) visible(p *gfx.FramePacket) bool {
	if len(p.Views) == 0 {
		return true
	}
	sphere := b.lo.Add(b.hi).Mul(.5).Vec4(b.hi.Sub(b.lo).Len() * .5)
	for i := range p.Views {
		v := &p.Views[i]
		// Skin diffusion draws a border around the view.
		if v.Lens.SkinDiffusion {
			return true
		}
		if frustum := cameraFrustum(v.Proj.Mul4(v.View), false); frustum.contains(sphere) {
			return true
		}
	}
	for i := range p.Probes {
		lo, hi := p.Probes[i].BoxMin, p.Probes[i].BoxMax
		if b.hi[0] >= lo[0] && b.hi[1] >= lo[1] && b.hi[2] >= lo[2] && b.lo[0] <= hi[0] && b.lo[1] <= hi[1] && b.lo[2] <= hi[2] {
			return true
		}
	}
	return false
}

// indexProjections lists the boxes that touch each cell of a grid around all
// of them, so that a fragment tests only those near it. All views share it.
func indexProjections(u *gpuSurfaceDecals, boxes []projectionBounds) {
	lo, hi := boxes[0].lo, boxes[0].hi
	for _, b := range boxes[1:] {
		for k := range lo {
			lo[k], hi[k] = min(lo[k], b.lo[k]), max(hi[k], b.hi[k])
		}
	}
	u.GridMin = lo.Vec4(0)
	size := [3]int{8, 4, 8} // as in lit.wgsl
	for k, n := range size {
		u.GridScale[k] = float32(n) / max(hi[k]-lo[k], 1e-5)
	}
	for i, b := range boxes {
		var from, to [3]int
		for k, n := range size {
			from[k] = max(0, min(n-1, int((b.lo[k]-lo[k])*u.GridScale[k]-1e-4)))
			to[k] = max(0, min(n-1, int((b.hi[k]-lo[k])*u.GridScale[k]+1e-4)))
		}
		for z := from[2]; z <= to[2]; z++ {
			for y := from[1]; y <= to[1]; y++ {
				for x := from[0]; x <= to[0]; x++ {
					u.Cells[x+8*y+32*z][i/32] |= 1 << (i % 32)
				}
			}
		}
	}
}

// receives reports whether m's shader blends the boxes into the material.
func (s *surfaceState) receives(m *material) bool {
	return (m.lit.Shader == LitShader || s.graphs[m.lit.Shader] != "") && m.lit.Features&LitUnlit == 0
}

// restrictsRays reports whether ray hits have to ask the decal filter.
func (s *surfaceState) restrictsRays() bool {
	return slices.ContainsFunc(s.rays, func(b rayProjection) bool { return b.box.Params[2] != 0 })
}

// probeDraw is a batch of a probe capture with its shader and material.
type probeDraw struct {
	batch
	key   gfx.PipelineKey
	group gfx.BindGroupID
}

// probeDraws appends the draws of b to dst: one, or several where the decal
// filter splits it. A room is captured once for all views, so the filter is
// asked about the first.
func (r *Renderer) probeDraws(p *gfx.FramePacket, b batch, m *material, dst []probeDraw) ([]probeDraw, error) {
	s := &r.decals.surface
	if s.count == 0 || !s.receives(m) {
		return append(dst, probeDraw{b, m.capture, m.group}), nil
	}
	receives := func(i uint32) bool {
		return s.restricted == 0 || r.decals.filter.Receiver(0, p.Instances[r.order[i]])
	}
	for b.count > 0 {
		run, selected := b, receives(b.first)
		if s.restricted != 0 {
			run.count = 1
			for run.count < b.count && receives(b.first+run.count) == selected {
				run.count++
			}
		}
		d := probeDraw{run, m.capture, m.group}
		if selected || s.restricted < s.count {
			d.key.Shader += ".surface"
			d.key.Features |= surfaceEnabled
			if !selected {
				d.key.Features |= surfaceExcludeRestricted
			}
			var err error
			if d.group, err = s.receiver(r, m); err != nil {
				return nil, err
			}
		}
		dst = append(dst, d)
		b.skip(run.count)
	}
	return dst, nil
}

// skip removes the first n instances from the batch.
func (b *batch) skip(n uint32) {
	b.first += n
	b.count -= n
	if b.cameraSlot&cameraLODFlag != 0 {
		b.cameraSlot += n
	}
	if b.job >= 0 {
		b.job += int32(n)
	}
}

// Split only batches containing a boundary between eligible and excluded
// receivers. Shift both the instance and the indirect cull-job ranges.
func (r *Renderer) drawSurface(ctx *gfx.PassContext, b batch, m *material, msh *mesh, lit gfx.PipelineKey, buffers *cameraBindings) error {
	s := &r.decals.surface
	receives := func(i uint32) bool {
		return s.restricted == 0 || r.decals.filter.Receiver(ctx.ViewIndex, ctx.Packet.Instances[r.order[i]])
	}
	for b.count > 0 {
		selected := receives(b.first)
		run := b
		if s.restricted != 0 {
			run.count = 1
			for run.count < b.count && receives(b.first+run.count) == selected {
				run.count++
			}
			// A complete run can use the GPU's compacted draw. Splitting it
			// invalidates the compacted slot for both this prefix and all
			// remaining runs. LOD commands address original slots individually.
			if run.count < b.count && b.cameraSlot&cameraLODFlag == 0 {
				run.cameraSlot, b.cameraSlot = 0, 0
			}
		}
		// draws returns the key of the run's pipeline with a variant of lit.
		draws := func(k gfx.PipelineKey) gfx.PipelineKey {
			return r.hair.shaded(r, r.sceneKey(r.materialShape(msh, k, b), true), m, b.mirrored)
		}
		k := lit
		project := selected || s.restricted < s.count
		if project {
			k.Shader += ".surface"
			k.Features |= surfaceEnabled
			if !selected {
				k.Features |= surfaceExcludeRestricted
			}
		}
		k = draws(k)
		if b.mirrored {
			k = mirrorKey(k)
		}
		get := r.optional
		if k.ShadingRate {
			get = r.rated
		}
		pipe, ok, failed := get(k)
		if failed {
			return errBuiltinFailed
		}
		if !ok && project {
			// Only the decals wait for their variant, not what they lie on.
			project = false
			if pipe, ok, failed = r.readyFor(draws(lit), b.mirrored); failed {
				return errBuiltinFailed
			}
		}
		if ok {
			ctx.Cmds.SetPipeline(pipe)
			group := m.group
			if project {
				var err error
				group, err = s.receiver(r, m)
				if err != nil {
					return err
				}
			}
			ctx.Cmds.SetBindGroup(2, group)
			r.setRate(ctx.Cmds, &run, m)
			r.drawCameraBatch(run, msh, drawCulled, m.customVertex, buffers)
		} else {
			r.stats.SkippedDraws++
		}
		b.skip(run.count)
	}
	return nil
}

func (s *surfaceState) register(r *Renderer, name, fragment string) error {
	name += ".surface"
	if r.cache.has(name) {
		return nil
	}
	return r.registerShapeProgram(name, fragment, s.layout, append(litFeatures(), "SURFACE_DECALS", "EXCLUDE_RESTRICTED")...)
}

func (s *surfaceState) drop(r *Renderer, id gfx.BufferID) {
	if group := s.groups[id]; group != 0 {
		r.Defer(group.Resource())
		delete(s.groups, id)
	}
}
func (s *surfaceState) clearGroups(r *Renderer) {
	for id := range s.groups {
		s.drop(r, id)
	}
}

// Keep the bind group count at four even for combined skin and morph poses.
func (s *surfaceState) receiver(r *Renderer, m *material) (gfx.BindGroupID, error) {
	if id := s.groups[m.uniform]; id != 0 {
		return id, nil
	}
	maps := r.neural.bindings(m.maps, r.neural.atlas)
	entries := append(maps.entries(), s.atlas.entries()...)
	id, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "decals.receiver", Layout: s.layout, Entries: entries})
	if err != nil {
		return 0, err
	}
	if s.groups == nil {
		s.groups = make(map[gfx.BufferID]gfx.BindGroupID)
	}
	s.groups[m.uniform] = id
	return id, nil
}
