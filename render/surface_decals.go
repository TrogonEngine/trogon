package render

import (
	"errors"
	"fmt"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
)

const (
	// MaxSurfaceDecals is the number of boxes that can share the pre-lighting pass.
	MaxSurfaceDecals = len(gpuSurfaceDecals{}.Boxes)

	surfaceEnabled           = litFeatureEnd // immediately after litFeatures
	surfaceExcludeRestricted = surfaceEnabled << 1
)

type rayProjection struct {
	box  gpuSurfaceBox
	maps [5]gfx.TextureID
}
type surfaceState struct {
	rays              []rayProjection
	sheet             decalSheet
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
// all conventional decals. The first MaxSurfaceDecals visible in the union
// of packet views are retained. DecalStats.Overflow counts omissions. A nil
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
	var sets decalSets
	var tiles [MaxSurfaceDecals]int
	var bounds [MaxSurfaceDecals]projectionBounds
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
		bound := projectionBox(g.Transform)
		visible := bound.visible(p.Views)
		if !visible {
			for _, pr := range p.Probes {
				if bound.hi[0] >= pr.BoxMin[0] && bound.hi[1] >= pr.BoxMin[1] && bound.hi[2] >= pr.BoxMin[2] && bound.lo[0] <= pr.BoxMax[0] && bound.lo[1] <= pr.BoxMax[1] && bound.lo[2] <= pr.BoxMax[2] {
					visible = true
					break
				}
			}
		}
		if !visible && !r.wantsFrameRays(p) {
			continue
		}
		region := g.Region
		if region == (mgl32.Vec4{}) {
			region = mgl32.Vec4{0, 0, 1, 1}
		}
		if !(region[0] >= 0 && region[1] >= 0 && region[2] > 0 && region[3] > 0 && region[0]+region[2] <= 1 && region[1]+region[3] <= 1) {
			return errors.New("invalid decal atlas region")
		}
		inv := g.Transform.Inv()
		if !finite(inv[:]...) {
			return errors.New("surface decal has no finite inverse")
		}
		least, scale := decalFade(g.MaxAngle)
		box := gpuSurfaceBox{Region: region, Factors: m.coatingFactors, Glow: m.coatingGlow, Inv0: inv.Row(0), Inv1: inv.Row(1), Inv2: inv.Row(2), Tint: mgl32.Vec4{g.Color[0] * m.base[0], g.Color[1] * m.base[1], g.Color[2] * m.base[2], g.Color[3] * m.base[3]}, Params: mgl32.Vec4{least, scale, 0, float32(bits)}}
		if d.filter.Receiver != nil && (d.filter.Projector == nil || d.filter.Projector(g)) {
			box.Params[2] = 1
		}
		// Keep the source region for ray hits. Raster tiles are repacked below.
		if len(s.rays) < MaxSurfaceDecals && r.wantsFrameRays(p) {
			maps := m.rayMaps
			s.rays = append(s.rays, rayProjection{box, [5]gfx.TextureID{maps.BaseColor, maps.Emissive, maps.MetallicRoughness, maps.Normal, maps.Occlusion}})
		}
		if !visible {
			continue
		}
		if int(u.Count) >= MaxSurfaceDecals {
			r.stats.Decals.Overflow++
			continue
		}
		if box.Params[2] != 0 {
			s.restricted++
		}
		id = g.Material
		bounds[u.Count] = bound
		tiles[u.Count] = sets.add(m.maps)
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
	maps, err := s.sheet.assign(r, sets)
	if err != nil {
		return err
	}
	if sets.n > 1 {
		for i := range u.Count {
			u.Boxes[i].Region = sets.region(tiles[i], u.Boxes[i].Region)
		}
	}
	m, _ := r.material(id)
	b := surfaceDecalsBindings{Projections: s.buffer, Coating: m.uniform, CoatingBase: maps[0], CoatingMr: maps[1], CoatingNormal: maps[2], CoatingAo: maps[3], CoatingGlow: maps[4]}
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

// Split only batches containing a boundary between eligible and excluded
// receivers. Shift both the instance and the indirect cull-job ranges.
func (r *Renderer) drawSurface(ctx *gfx.PassContext, b batch, m *material, msh *mesh, lit gfx.PipelineKey) error {
	s := &r.decals.surface
	receives := func(i uint32) bool {
		return s.restricted == 0 || r.decals.filter.Receiver(ctx.ViewIndex, ctx.Packet.Instances[r.order[i]])
	}
	for b.count > 0 {
		selected := receives(b.first)
		run := b
		if s.restricted != 0 {
			// Compacted draws cannot be sliced. Per-instance LOD
			// commands can advance alongside the receiver runs.
			if run.cameraSlot&cameraLODFlag == 0 {
				run.cameraSlot = 0
			}
			run.count = 1
			for run.count < b.count && receives(b.first+run.count) == selected {
				run.count++
			}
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
		k = r.hair.shaded(r, r.sceneKey(r.materialShape(msh, k, b), true), m, b.mirrored)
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
			r.drawBatch(run, msh, drawCulled)
		} else {
			r.stats.SkippedDraws++
		}
		b.first += run.count
		b.count -= run.count
		if b.cameraSlot&cameraLODFlag != 0 {
			b.cameraSlot += run.count
		}
		if b.job >= 0 {
			b.job += int32(run.count)
		}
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
	entries := append(m.maps.entries(), s.atlas.entries()...)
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

// Conservative world bounds cover rotated and sheared unit boxes. Keeping
// one grid per packet lets both eyes and portal views share the same atlas.
type projectionBounds struct{ lo, hi mgl32.Vec3 }

func projectionBox(m mgl32.Mat4) projectionBounds {
	c := m.Col(3).Vec3()
	var e mgl32.Vec3
	for k := range e {
		e[k] = .5 * (mgl32.Abs(m[k]) + mgl32.Abs(m[k+4]) + mgl32.Abs(m[k+8]))
	}
	return projectionBounds{c.Sub(e), c.Add(e)}
}
func (b projectionBounds) visible(views []gfx.View) bool {
	if len(views) == 0 {
		return true
	}
	center := b.lo.Add(b.hi).Mul(.5).Vec4(b.hi.Sub(b.lo).Len() * .5)
	for i := range views {
		v := &views[i]
		if v.Lens.SkinDiffusion {
			return true
		}
		frustum := cameraFrustum(v.Proj.Mul4(v.View), false)
		if frustum.contains(center) {
			return true
		}
	}
	return false
}
func indexProjections(u *gpuSurfaceDecals, boxes []projectionBounds) {
	lo, hi := boxes[0].lo, boxes[0].hi
	for _, b := range boxes[1:] {
		for k := range lo {
			lo[k] = min(lo[k], b.lo[k])
			hi[k] = max(hi[k], b.hi[k])
		}
	}
	u.GridMin = lo.Vec4(0)
	dims := [3]int{8, 4, 8}
	for k, n := range dims {
		u.GridScale[k] = float32(n) / max(hi[k]-lo[k], 1e-5)
	}
	for i, b := range boxes {
		var a, z [3]int
		for k, n := range dims {
			a[k] = max(0, min(n-1, int((b.lo[k]-lo[k])*u.GridScale[k]-1e-4)))
			z[k] = max(0, min(n-1, int((b.hi[k]-lo[k])*u.GridScale[k]+1e-4)))
		}
		for iz := a[2]; iz <= z[2]; iz++ {
			for iy := a[1]; iy <= z[1]; iy++ {
				for ix := a[0]; ix <= z[0]; ix++ {
					u.Cells[ix+8*iy+32*iz][i/32] |= 1 << uint(i%32)
				}
			}
		}
	}
}

// A room capture is shared across views. As for traced surfaces use the
// first view's receiver filter. Split mixed receiver batches once per cube.
type probeSurface struct {
	batch batch
	key   gfx.PipelineKey
	group gfx.BindGroupID
}

func (r *Renderer) probeSurfaces(p *gfx.FramePacket, b batch, m *material, dst []probeSurface) ([]probeSurface, error) {
	s := &r.decals.surface
	if s.count == 0 || m.lit.Features&LitUnlit != 0 || m.lit.Shader != LitShader && s.graphs[m.lit.Shader] == "" {
		return append(dst, probeSurface{b, m.capture, m.group}), nil
	}
	receives := func(i uint32) bool { return s.restricted == 0 || r.decals.filter.Receiver(0, p.Instances[r.order[i]]) }
	for b.count > 0 {
		run := b
		accepts := receives(b.first)
		if s.restricted != 0 {
			run.count = 1
			for run.count < b.count && receives(run.first+run.count) == accepts {
				run.count++
			}
		}
		rec := probeSurface{run, m.capture, m.group}
		if accepts || s.restricted < s.count {
			rec.key.Shader += ".surface"
			rec.key.Features |= surfaceEnabled
			if !accepts {
				rec.key.Features |= surfaceExcludeRestricted
			}
			var err error
			rec.group, err = s.receiver(r, m)
			if err != nil {
				return nil, err
			}
		}
		dst = append(dst, rec)
		b.first += run.count
		b.count -= run.count
		if b.job >= 0 {
			b.job += int32(run.count)
		}
	}
	return dst, nil
}
