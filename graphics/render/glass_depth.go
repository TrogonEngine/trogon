package render

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/lighting/dynamicgi/photometry"
)

// Give each thin sheet a tile of its own. The receiver compares against
// every depth, so crossing or overlapping instances need no depth sort.
// One extra atlas layer holds both lights, independent of cascade count.
// Lamps share the tiles that the sun and the moon leave.
const (
	glassPerLight = 8
	glassTiles    = 2 * glassPerLight
)

func (r *Renderer) glassBudget() int {
	if r.cfg.DeepTransparency {
		return glassPerLight
	}
	return 4
}

type glassTargets struct {
	shadowUniforms
	draws [glassTiles]batch
	lamps []glassLamp // this frame's shadowed point and spot lights, brightest first
	panes []glassPane
}

type glassLamp struct {
	light int32
	slot  int
}

type glassPane struct {
	batch       batch
	slot, index uint32
	mesh        *mesh
	material    *material
}

// Only sheets with a known colour or a projected texture can use a tile.
func (r *Renderer) glassCaster(b batch, m *material, mesh *mesh) bool {
	return m.glass != nil && !m.glass.packed && m.glass.words[2] >= 0 &&
		(m.rayMaps.BaseColor == 0 || mesh.sheet != nil && r.glassMaps.offset(m.rayMaps.BaseColor) != 0) && !m.virtualBase && !m.customVertex && m.lit.Shader == LitShader &&
		!mesh.extra && !mesh.dynamic && mesh.joints == 0 && !b.morphed && !b.fading &&
		(mesh.half[0] == 0 || mesh.half[1] == 0 || mesh.half[2] == 0)
}

// sheetNormal is the direction across a flat sheet, of any length.
func sheetNormal(mesh *mesh, in *gfx.Instance) mgl32.Vec3 {
	a := 0
	for mesh.half[a] != 0 {
		a++
	}
	u, v := in.Transform.Col((a+1)%3).Vec3(), in.Transform.Col((a+2)%3).Vec3()
	return u.Cross(v)
}

// sheetBias is how much the depth of a sheet that fills a tile changes over
// one texel. A receiver on the sheet itself is that far from the depth it
// reads at most. radius is the tile's half width in metres.
func sheetBias(vp mgl32.Mat4, normal, direction mgl32.Vec3, radius, tile float32) float32 {
	across := mgl32.Abs(normal.Dot(vp.Row(0).Vec3())) + mgl32.Abs(normal.Dot(vp.Row(1).Vec3()))
	slope := across * radius / max(1e-12, mgl32.Abs(normal.Dot(direction)))
	// An edge-on sheet still lies within its own sphere.
	return 2 * radius / (2*radius + shadowBackoff) * min(1, slope/tile)
}

// A parallel slab has two boundaries. Include repeated internal reflections
// and Beer absorption along the refracted path through the sheet.
func sheetTransmission(m *material, normal mgl32.Vec3, in *gfx.Instance, direction mgl32.Vec3) mgl32.Vec3 {
	cosine := min(1., math.Abs(float64(normal.Dot(direction)))/max(1e-12, float64(normal.Len())))
	g := m.glass.words
	ior := max(1., float64(g[0]))
	inside := math.Sqrt(max(0., 1-(1-cosine*cosine)/(ior*ior)))
	reflectance := 0.
	if ior > 1 {
		rs := (cosine - ior*inside) / (cosine + ior*inside)
		rp := (ior*cosine - inside) / (ior*cosine + inside)
		reflectance = .5 * (rs*rs + rp*rp)
	}
	path := float64(g[2]) / max(inside, 1e-6)
	coverage := min(1, max(0, m.base[3]*in.Color[3]))
	var rgb mgl32.Vec3
	for k := range rgb {
		beer := math.Exp(-max(0., float64(g[4+k])) * path)
		through := beer * (1 - reflectance) * (1 - reflectance) / max(1e-12, 1-beer*beer*reflectance*reflectance)
		rgb[k] = 1 - coverage + coverage*min(1, max(0, float32(through)*g[3]*m.base[k]*in.Color[k]))
	}
	return rgb
}

func (r *Renderer) fitGlass(t *viewTargets, p *gfx.FramePacket) error {
	f := &r.frame
	if !r.cfg.TransparentShadows || r.cfg.ShadowSize < 64 || t.cascades+t.moon.cascades == 0 {
		return nil
	}
	total := 0
lights:
	for light, dir := range [2]mgl32.Vec4{f.SunDir, f.MoonDir} {
		if dir[3] == 0 {
			continue
		}
		skip := uint8(f.LightExtra[light+1])
		first := total
		for _, b := range r.depthBatches {
			m, mesh, ok := r.batchObjects(b)
			if !ok || m.noCast || !r.glassCaster(b, m, mesh) {
				continue
			}
			for j := range b.count {
				slot := b.first + j
				index := r.order[slot]
				in := &p.Instances[index]
				if skip|unshared(in.Channels) == 255 {
					continue
				}
				// Overflow uses the original coverage pass for the whole
				// light, independent of the order in which panes arrived.
				if total-first == r.glassBudget() {
					total = first
					continue lights
				}
				sphere := r.spheres[index]
				radius, tile := max(.01, sphere[3]*1.04), float32(r.cfg.ShadowSize/4)
				vp := sunMatrix(sphere.Vec3(), dir.Vec3(), radius, tile)
				normal := sheetNormal(mesh, in)
				f.GlassProj[total] = vp
				// The smallest tile has the largest texels.
				f.GlassTint[total] = sheetTransmission(m, normal, in, dir.Vec3()).Vec4(sheetBias(vp, normal, dir.Vec3(), radius, tile))
				r.projectGlass(total, m, mesh, in)
				draw := b
				draw.first, draw.count = slot, 1
				t.glass.draws[total] = draw
				total++
			}
		}
		f.GlassInfo[light] = uint32(total - first)
	}
	if total == 0 {
		return nil
	}
	if err := t.glass.ensure(r, "glass", total); err != nil {
		f.GlassInfo = [4]uint32{}
		return err
	}
	f.GlassInfo[2] = r.shadowLayers() - 1
	f.GlassInfo[3] = 2
	if total > 4 {
		f.GlassInfo[3] = 4
	}
	return nil
}

// lampSheet fits a lamp's view to a flat sheet. It looks along the sheet's
// normal, so the sheet has the same depth of a half everywhere and any
// receiver behind it has less. ok is false for a sheet seen edge-on, which
// shades nothing. The bias is what rounding of a world position moves.
func lampSheet(lamp mgl32.Vec3, mesh *mesh, model *mgl32.Mat4, tile float32) (vp mgl32.Mat4, toward mgl32.Vec3, bias float32, ok bool) {
	a := 0
	for mesh.half[a] != 0 {
		a++
	}
	b, c := (a+1)%3, (a+2)%3
	u, v := model.Col(b).Vec3().Mul(mesh.half[b]), model.Col(c).Vec3().Mul(mesh.half[c])
	n := u.Cross(v)
	center := model.Mul4x1(mesh.center.Vec4(1)).Vec3()
	toward = center.Sub(lamp)
	size := u.Len() + v.Len()
	area := n.Len()
	if !(area > 1e-6*size*size) {
		return vp, toward, 0, false
	}
	n = n.Mul(1 / area)
	h := toward.Dot(n)
	if h < 0 {
		n, h = n.Mul(-1), -h
	}
	if !(h > 1e-4*(size+toward.Len())) {
		return vp, toward, 0, false
	}
	x := u.Normalize()
	y := x.Cross(n)
	border := 1 + 4/tile
	ex, ey := (mgl32.Abs(u.Dot(x))+mgl32.Abs(v.Dot(x)))*border, (mgl32.Abs(u.Dot(y))+mgl32.Abs(v.Dot(y)))*border
	cx, cy := toward.Dot(x), toward.Dot(y)
	row := func(v mgl32.Vec3) mgl32.Vec4 { return v.Vec4(-v.Dot(lamp)) }
	vp = mgl32.Mat4FromRows(row(x.Mul(h/ex).Sub(n.Mul(cx/ex))), row(y.Mul(h/ey).Sub(n.Mul(cy/ey))), mgl32.Vec4{0, 0, 0, h / 2}, row(n))
	return vp, toward, 1e-5 + 2.4e-7*(center.Len()+lamp.Len())/h, true
}

// fitLampGlass gives lamps the tiles that fitGlass left, all of a lamp's
// sheets or none. The brightest lamps come first. The maps of a lamp with
// tiles leave its sheets out.
func (r *Renderer) fitLampGlass(t *viewTargets, p *gfx.FramePacket) error {
	f, g := &r.frame, &t.glass
	first := int(f.GlassInfo[0] + f.GlassInfo[1])
	if len(g.lamps) == 0 || first == 2*r.glassBudget() {
		return nil
	}
	g.panes = g.panes[:0]
	for _, b := range r.depthBatches {
		m, mesh, ok := r.batchObjects(b)
		if !ok || m.noCast || !r.glassCaster(b, m, mesh) {
			continue
		}
		for j := range b.count {
			g.panes = append(g.panes, glassPane{b, b.first + j, uint32(r.order[b.first+j]), mesh, m})
		}
	}
	defer clear(g.panes) // no material outlives its frame here
	if len(g.panes) == 0 {
		return nil
	}
	if err := g.ensure(r, "glass", 2*r.glassBudget()); err != nil {
		return err
	}
	total := first
lamps:
	for _, q := range g.lamps {
		l := &p.Lights[q.light]
		skip, reach, start := unshared(l.Channels), l.Position.Vec4(lightReach(l)), total
		for i := range g.panes {
			pane := &g.panes[i]
			in := &p.Instances[pane.index]
			if skip|unshared(in.Channels) == 255 || !reaches(r.spheres[pane.index], reach) || !inCone(l, r.spheres[pane.index]) {
				continue
			}
			vp, toward, bias, ok := lampSheet(l.Position, pane.mesh, &in.Transform, float32(r.cfg.ShadowSize/4))
			if !ok {
				continue
			}
			if total == 2*r.glassBudget() || total-start == r.glassBudget() {
				total = start
				continue lamps
			}
			f.GlassProj[total] = vp
			f.GlassTint[total] = sheetTransmission(pane.material, sheetNormal(pane.mesh, in), in, toward.Normalize()).Vec4(bias)
			r.projectGlass(total, pane.material, pane.mesh, in)
			g.draws[total] = pane.batch
			g.draws[total].first, g.draws[total].count = pane.slot, 1
			total++
		}
		if total == start {
			continue
		}
		for i := start; i < total; i++ {
			f.GlassLamps[i/4][i%4] = uint32(q.slot) + 1
		}
		for i := q.slot; i < q.slot+slotsOf(l); i++ {
			if r.cfg.VirtualShadows {
				r.virtual.glass[i] = true
			} else {
				t.shadowGlass[r.cascades()+i] = true
			}
		}
	}
	if total > first {
		f.GlassInfo[2], f.GlassInfo[3] = r.shadowLayers()-1, 4
	}
	return nil
}

// inCone reports whether a sphere can block light of a spot. It is true for
// any other light.
func inCone(l *gfx.Light, s mgl32.Vec4) bool {
	if l.Type != gfx.LightSpot {
		return true
	}
	_, outer := photometry.SpotCone(l)
	sin, cos := math.Sincos(float64(outer))
	d := s.Vec3().Sub(l.Position)
	along := d.Dot(lightAxis(l))
	across := float32(math.Sqrt(float64(max(0, d.LenSqr()-along*along))))
	// The distance from the cone's side, or less.
	return float32(cos)*across-float32(sin)*along <= s[3]
}

func (r *Renderer) drawGlassDepths(ctx *gfx.PassContext, t *viewTargets) error {
	f, g := &r.frame, &t.glass
	count := f.GlassInfo[0] + f.GlassInfo[1]
	for count < glassTiles && f.GlassLamps[count/4][count%4] != 0 {
		count++
	}
	if count == 0 {
		return nil
	}
	grid := f.GlassInfo[3]
	tile := r.cfg.ShadowSize / grid
	for j := range count {
		sp := gpuShadowPass{ViewProj: f.GlassProj[j], Tile: mgl32.Vec4{float32((j % grid) * tile), float32((j / grid) * tile), float32(tile), float32(r.cfg.ShadowSize)}}
		sp.Encode(r.smallData[:gpuShadowPassSize])
		if err := r.dev.WriteBuffer(g.uniform[j], 0, r.smallData[:gpuShadowPassSize]); err != nil {
			return err
		}
	}
	c := ctx.Cmds
	c.BeginPass(gfx.RenderPassDesc{Label: "glass.depth", HasDepth: true, Depth: gfx.DepthAttachment{Target: r.shared.shadowMap, Layer: f.GlassInfo[2], Clear: gfx.DepthClearReverseZ}})
	c.SetBindGroup(0, ctx.FrameGroup)
	for j := range count {
		b := g.draws[j]
		m, mesh, _ := r.batchObjects(b)
		// The full silhouette fits inside the tile. No alpha dithering,
		// since the receiver applies transmission after the depth test.
		pipe, ok, _ := r.ready(r.meshKey(mesh, shadowKey(false), b))
		if !ok {
			r.stats.SkippedDraws++
			continue
		}
		c.SetPipeline(pipe)
		c.SetBindGroup(1, g.group[j])
		c.SetBindGroup(2, m.group)
		r.bindShape(b, mesh)
		c.SetVertexBuffer(0, mesh.vbuf, 0)
		r.drawRange(b, mesh, r.instBuf)
	}
	c.EndPass()
	return nil
}
