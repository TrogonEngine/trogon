package render

import (
	"cmp"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
)

// Reserve a border for waves that shift the reflected UV beyond the
// main view. The ocean material receives exactly the same projection scale.
const mirrorScale = .87

// Each view samples its reflection before the next view overwrites it.
// Uniform writes, in contrast, are visible to the entire submission.
type oceanMirror struct {
	color, depth gfx.TextureID
	size         uint32
	views        []mirrorCamera
	local        [3]*oceanMirror
	reaches      [3]riverReach
	bends        gfx.TextureID // in the groups of the views
	blended      []transparentDraw
	frameBytes   [gpuFrameSize]byte // WriteBuffer copies before the next capture
}

type mirrorCamera struct {
	frame gfx.BufferID
	group gfx.BindGroupID
}

func (r *Renderer) newOceanMirror(size uint32) (*oceanMirror, error) {
	m := &oceanMirror{size: size}
	var err error
	m.color, err = r.dev.CreateTexture(&gfx.TextureDesc{Label: "ocean.reflection", Width: size, Height: size / 2, Format: hdrFormat, Usage: gfx.TextureRenderTarget | gfx.TextureSampled | gfx.TextureCopySrc, Tag: gfx.MemRenderTarget})
	if err != nil {
		return nil, err
	}
	r.textures[m.color] = hdrFormat
	m.depth, err = r.dev.CreateTexture(&gfx.TextureDesc{Label: "ocean.reflection.depth", Width: size, Height: size / 2, Format: gfx.DepthFormatDefault, Usage: gfx.TextureRenderTarget, Tag: gfx.MemRenderTarget})
	if err != nil {
		m.free(r)
		return nil, err
	}
	return m, nil
}

func (m *oceanMirror) free(r *Renderer) {
	for _, target := range m.local {
		if target != nil {
			target.free(r)
		}
	}
	for _, v := range m.views {
		r.Defer(v.group.Resource())
		r.Defer(v.frame.Resource())
	}
	delete(r.textures, m.color)
	r.Defer(m.color.Resource())
	if m.depth != 0 {
		r.Defer(m.depth.Resource())
	}
}

func (m *oceanMirror) camera(r *Renderer, i int) (mirrorCamera, error) {
	if m.bends != r.grass.texture {
		for _, v := range m.views {
			r.Defer(v.group.Resource())
			r.Defer(v.frame.Resource())
		}
		m.views, m.bends = m.views[:0], r.grass.texture
	}
	for len(m.views) <= i {
		u, err := r.dev.CreateBuffer(&gfx.BufferDesc{Label: "ocean.frame", Size: gpuFrameSize, Usage: gfx.BufferUniform | gfx.BufferCopyDst, Tag: gfx.MemUniform})
		if err != nil {
			return mirrorCamera{}, err
		}
		b := frameBindings{Frame: u, BendField: r.grass.texture}
		g, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "ocean.frame", Layout: r.lay.frame, Entries: b.entries()})
		if err != nil {
			r.Defer(u.Resource())
			return mirrorCamera{}, err
		}
		m.views = append(m.views, mirrorCamera{u, g})
	}
	return m.views[i], nil
}

// Mirror the eye and replace the reverse-Z near plane with the waterline.
// At y=level clip.z equals clip.w. Submerged fragments fail the clip test,
// including the submerged portion of a triangle crossing the plane.
func reflectCamera(f *gpuFrame, level float32, size uint32) {
	reflectSlope(f, level, size, mgl32.Vec3{})
}

func reflectSlope(f *gpuFrame, level float32, size uint32, plane mgl32.Vec3) {
	n := mgl32.Vec3{-plane[0], 1, -plane[1]}
	height := (level + plane[2]) / n.Len()
	n = n.Normalize()
	f.FogPlane = n.Vec4(height)
	eye := n.Dot(f.CameraPos.Vec3())
	// A plane passing exactly through the eye would make the oblique
	// projection singular when diving through the waterline.
	if mgl32.Abs(height-eye) < .001 {
		height = eye - .001
	}
	mirror := mgl32.Ident4()
	for a := range 3 {
		for b := range 3 {
			mirror[a*4+b] -= 2 * n[a] * n[b]
		}
		mirror[12+a] = 2 * height * n[a]
	}
	f.View = f.View.Mul4(mirror)
	f.CameraPos = mirror.Mul4x1(f.CameraPos.Vec3().Vec4(1))
	f.ViewProj = f.Proj.Mul4(f.View)
	for i := range 4 {
		f.ViewProj[4*i] *= mirrorScale
		f.ViewProj[4*i+1] *= mirrorScale
		f.ViewProj[4*i+2] = f.ViewProj[4*i+3]
	}
	for a := range 3 {
		f.ViewProj[4*a+2] -= .125 * n[a]
	}
	f.ViewProj[14] += .125 * height
	f.InvViewProj = f.ViewProj.Inv()
	f.Proj = f.ViewProj.Mul4(f.View.Inv())
	f.InvProj = f.Proj.Inv()
	w, h := float32(size), float32(size/2)
	f.Viewport = mgl32.Vec4{w, h, 1 / w, 1 / h}
	f.TargetSize, f.OutputSize = f.Viewport, f.Viewport
	// Keep direct sunlight and its cascades. Camera-space contacts,
	// local light clusters and AO belong to the main view.
	f.Counts[0], f.Counts[2], f.OpticalBlend = 0, 0, 0
	f.Env[3], f.Soft[1], f.Soft[2], f.Soft[3] = 0, 0, 0, 0
}

// Each reach uses the grade between two adjacent cross sections. Select
// three projected footprints across all cameras. The fourth texture is
// reserved for the surrounding sea and any flat sections at sea level.
type riverReach struct {
	from, to WaterNode
	plane    mgl32.Vec3
}

func visibleReaches(f OceanFrame, views []gfx.View) (selected [3]riverReach) {
	if len(f.Channel) < 2 {
		return
	}
	var scores [255]float32
	for j := 0; j < max(1, len(views)); j++ {
		var frustum instanceCamera
		eye := f.Center
		if len(views) > 0 {
			v := &views[j]
			frustum = cameraFrustum(v.Proj.Mul4(v.View), false)
			eye = v.View.Inv().Col(3).Vec3()
		}
		for i := 1; i < len(f.Channel); i++ {
			a, b := f.Channel[i-1], f.Channel[i]
			if a.Level == f.Center[1] && b.Level == a.Level {
				continue
			}
			start := mgl32.Vec3{a.Center[0], a.Level, a.Center[1]}
			end := mgl32.Vec3{b.Center[0], b.Level, b.Center[1]}
			delta := end.Sub(start)
			length := delta.Len()
			width := max(a.Width, b.Width)
			if len(views) > 0 && !frustum.contains(start.Add(end).Mul(.5).Vec4(length*.5+width)) {
				continue
			}
			pos := min(1, max(0, eye.Sub(start).Dot(delta)/delta.LenSqr()))
			area := length * (a.Width + b.Width)
			score := area / (width*width + eye.Sub(start.Add(delta.Mul(pos))).LenSqr())
			scores[i-1] = max(scores[i-1], score)
		}
	}
	for k := range selected {
		index := -1
		for i, score := range scores[:len(f.Channel)-1] {
			if score > 0 && (index < 0 || score > scores[index]) {
				index = i
			}
		}
		if index < 0 {
			break
		}
		scores[index] = 0
		a, b := f.Channel[index], f.Channel[index+1]
		axis := b.Center.Sub(a.Center)
		slope := axis.Mul((b.Level - a.Level) / axis.LenSqr())
		selected[k] = riverReach{a, b, mgl32.Vec3{slope[0], slope[1], a.Level - f.Center[1] - slope.Dot(a.Center)}}
	}
	return
}

func (m *oceanMirror) levels(r *Renderer, mat *material, f OceanFrame, views []gfx.View) error {
	reaches := visibleReaches(f, views)
	if reaches == m.reaches {
		return nil
	}
	maps := mat.maps
	targets := [3]*gfx.TextureID{&maps.MetalRoughTex, &maps.OcclusionTex, &maps.EmissiveTex}
	var widths [4]float32
	var grades, axes [12]float32
	for i, q := range reaches {
		if q.from.Width == 0 {
			break
		}
		if m.local[i] == nil {
			other, err := r.newOceanMirror(m.size)
			if err != nil {
				return err
			}
			m.local[i] = other
		}
		*targets[i] = m.local[i].color
		widths[i] = q.to.Width
		widths[3]++
		copy(grades[i*4:], q.plane[:])
		grades[i*4+3] = q.from.Width
		copy(axes[i*4:], q.from.Center[:])
		copy(axes[i*4+2:], q.to.Center[:])
	}
	if maps != mat.maps {
		group, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "ocean.channel", Layout: r.lay.material, Entries: maps.entries()})
		if err != nil {
			return err
		}
		r.Defer(mat.group.Resource())
		mat.group, mat.maps = group, maps
	}
	// Reuse the custom material's unused emissive, scatter through
	// surface, and dielectric through coating vectors. Leave UV flags intact.
	var data [48]byte
	for _, block := range []struct {
		at     uint64
		values []float32
	}{{32, widths[:]}, {80, grades[:]}, {160, axes[:]}} {
		putFloats(data[:], block.values)
		if err := r.dev.WriteBuffer(mat.uniform, block.at, data[:4*len(block.values)]); err != nil {
			return err
		}
	}
	m.reaches = reaches
	return nil
}

// Use a single light cluster for every mirror in this view. Screen-space
// culling would discard lamps behind the main camera or beyond its border.
func (r *Renderer) waterLighting(p *gfx.FramePacket) error {
	t := r.cur
	if len(p.Lights) == 0 {
		return nil
	}
	if t.waterLights == nil {
		lb := new(lightBuffers)
		if err := lb.create(r.dev, "ocean", r.cfg.LocalLights); err != nil {
			lb.free(r)
			return err
		}
		t.waterLights = lb
	}
	lb := t.waterLights
	if t.waterGroup == 0 {
		group, err := r.litGroup("ocean", r.shared.whiteLinear, lb, r.shared.whiteLinear)
		if err != nil {
			return err
		}
		t.waterGroup = group
	}
	lb.reset()
	for _, i := range r.selectLights(p.Lights, r.frame.CameraPos.Vec3(), nil, 0) {
		if lb.len() == r.cfg.LocalLights {
			break
		}
		slot, ok := t.waterShadows[i]
		if !ok {
			slot = -1
		}
		lb.add(&p.Lights[i], slot, clusterSpan{})
	}
	lb.fill()
	if r.cfg.VirtualShadows && len(t.lb.shadowData) > 0 {
		if err := writeResidentRecords(r.dev, lb.shadowTable, &lb.shadowData, t.lb.shadowData, gpuShadowFaceSize); err != nil {
			return err
		}
	}
	return lb.upload(r.dev)
}

func (r *Renderer) preparePuddle(t *viewTargets, p *gfx.FramePacket, v *gfx.View, c weather.Climate) error {
	t.puddleOn = false
	if !r.builtins || c.Submerged > 0 || c.PuddleReflections <= 0 || (c.Puddles <= 0 && r.shared.ground.patch[3] <= 0) {
		return nil
	}
	for i := range p.Instances {
		if !p.Instances[i].ReflectInWater {
			continue
		}
		t.puddleLevels = r.shared.ground.planes(p.PuddleRegions, v, c.WaterLevel)
		for j := range int(t.puddleLevels[3]) {
			slot := &t.puddle
			if j > 0 {
				slot = &t.puddle.local[j-1]
			}
			if *slot != nil {
				continue
			}
			m, err := r.newOceanMirror(512)
			if err != nil {
				return err
			}
			// Post groups retain texture IDs until the targets are rebuilt.
			r.freeTargets(t, true)
			*slot = m
		}
		t.puddleOn = true
		break
	}
	return nil
}

func (r *Renderer) captureWater(ctx *gfx.PassContext) error {
	prepared := false
	if t := r.cur; t.puddleOn {
		if err := r.waterLighting(ctx.Packet); err != nil {
			return err
		}
		prepared = true
		for j := range int(t.puddleLevels[3]) {
			m := t.puddle
			if j > 0 {
				m = m.local[j-1]
			}
			if err := m.capture(r, ctx, t.puddleLevels[j], mgl32.Vec3{}, nil); err != nil {
				return err
			}
		}
	}
	tested := false
	for _, water := range r.batches {
		m, ok := r.material(water.material)
		if !ok || m.mirror == nil || water.count == 0 {
			continue
		}
		level := ctx.Packet.Instances[r.order[water.first]].Transform[13]
		if !prepared {
			if err := r.waterLighting(ctx.Packet); err != nil {
				return err
			}
			prepared = true
		}
		mirror := m.mirror
		var visibility *mirrorVisibility
		if !tested {
			visibility = r.testMirror(ctx, water, m)
			tested = visibility != nil
		}
		if err := mirror.capture(r, ctx, level, mgl32.Vec3{}, visibility); err != nil {
			return err
		}
		for i, q := range mirror.reaches {
			if q.from.Width == 0 {
				break
			}
			if err := mirror.local[i].capture(r, ctx, level, q.plane, nil); err != nil {
				return err
			}
		}
	}
	return nil
}

// A long quay or a flat island can cross the reflected camera's bounding
// sphere test while lying entirely outside the oblique clip volume. Project
// the padded world box onto all six planes, including the waterline.
func (f *instanceCamera) seesBox(box shadowBox) bool {
	n := f.near.Vec3()
	radius := abs32(n[0])*box.half[0] + abs32(n[1])*box.half[1] + abs32(n[2])*box.half[2]
	return n.Dot(box.center)+f.near[3] >= -radius && box.intersects(&f.planes)
}

func (m *oceanMirror) capture(r *Renderer, ctx *gfx.PassContext, level float32, plane mgl32.Vec3, visibility *mirrorVisibility) error {
	cam, err := m.camera(r, ctx.ViewIndex)
	if err != nil {
		return err
	}
	f := r.frame
	reflectSlope(&f, level, m.size, plane)
	group := r.cur.litGroup
	if len(ctx.Packet.Lights) > 0 {
		group = r.cur.waterGroup
		f.Cluster = mgl32.Vec4{1, 1, 1, f.Cluster[3]}
		f.Counts[0] = uint32(r.cur.waterLights.len())
	}
	f.Encode(m.frameBytes[:])
	if err := r.dev.WriteBuffer(cam.frame, 0, m.frameBytes[:]); err != nil {
		return err
	}
	c := ctx.Cmds
	depth := gfx.DepthAttachment{Target: m.depth, Clear: gfx.DepthClearReverseZ}
	if visibility != nil {
		visibility.prime(c, m)
		depth.Load = gfx.LoadKeep
	}
	c.BeginPass(gfx.RenderPassDesc{Label: "ocean.reflection", Width: m.size, Height: m.size / 2, Color: gfx.ColorAttachment{Target: m.color}, HasDepth: true, Depth: depth})
	c.SetBindGroup(0, cam.group)
	c.SetBindGroup(1, group)
	m.blended = m.blended[:0]
	// The reflected camera has its own wider projection and oblique near
	// plane. Test against that projection, never the main camera.
	frustum := cameraFrustum(f.ViewProj, false)
	var boundPipe gfx.PipelineID
	var boundGroup gfx.BindGroupID
	var boundInstances gfx.BufferID
	for index, b := range r.batches {
		mat, mesh, ok := r.batchObjects(b)
		if !ok || waterShader(mat.lit.Shader) {
			continue
		}
		_, _, rigid := r.RigidBounds(b.mesh)
		cull := rigid && !r.cfg.NoInstanceCulling && !r.resident.indirect(b) && mat.rigid && mat.margin == 0 && !mat.customVertex
		reflects := func(i int32) bool {
			in := &ctx.Packet.Instances[i]
			if !in.ReflectInWater {
				return false
			}
			if !cull || !affineShadow(&in.Transform) {
				return true
			}
			return frustum.seesBox(casterBox(&in.Transform, mesh))
		}
		if mat.blend {
			for j := range b.count {
				i := r.order[b.first+j]
				if !reflects(i) {
					continue
				}
				z := f.View.Mul4x1(r.spheres[i].Vec3().Vec4(1))[2]
				m.blended = append(m.blended, transparentDraw{depth: z, packet: int(i), group: index, first: b.first + j})
			}
			continue
		}
		// Record the visible runs once, in packet order. Disjoint runs
		// can share a single indexed draw via the shadow packing stream.
		runs := r.casters.runs[:0]
		var count uint32
		for i, end := b.first, b.first+b.count; i < end; i++ {
			if !reflects(r.order[i]) {
				continue
			}
			if len(runs) == 0 || runs[len(runs)-1].first+runs[len(runs)-1].count != i {
				runs = append(runs, casterRun{first: i})
			}
			runs[len(runs)-1].count++
			count++
		}
		r.casters.runs = runs
		if count == 0 {
			continue
		}
		pipe, ready, failed := r.readyFor(r.materialShape(mesh, mat.capture, b), b.mirrored)
		if failed {
			c.EndPass()
			return errBuiltinFailed
		}
		if !ready {
			continue
		}
		if pipe != boundPipe {
			c.SetPipeline(pipe)
			boundPipe, boundGroup = pipe, 0
		}
		if mat.group != boundGroup {
			c.SetBindGroup(2, mat.group)
			boundGroup = mat.group
		}
		// Keep the original instance addressing for user shaders and
		// resident LOD commands that reference the unpacked stream.
		if mat.customVertex || r.resident.indirect(b) {
			for _, run := range runs {
				part := b
				part.first, part.count = run.first, run.count
				r.drawBatch(part, mesh, drawDirect)
			}
			boundInstances = 0
			continue
		}
		r.bindShape(b, mesh)
		c.SetVertexBuffer(0, mesh.vbuf, 0)
		c.SetIndexBuffer(mesh.ibuf, gfx.IndexUint32, 0)
		buf := r.instBuf
		if len(runs) > 1 {
			if first, ok := r.compactCasters(count); ok {
				buf = r.casters.buf
				runs = runs[:1]
				runs[0] = casterRun{first: first, count: count}
			}
		}
		if buf != boundInstances {
			c.SetVertexBuffer(1, buf, 0)
			boundInstances = buf
		}
		span := batchRange(b, mesh)
		for _, run := range runs {
			c.DrawIndexed(span.Count+b.extraIndices, run.count, span.First, 0, run.first)
		}
	}
	// Draw the channel against the reflected depth before glass. Its
	// additive RGB must leave alpha free for the unobstructed sky.
	if r.strikes.count > 0 {
		pipe, ready, failed := r.optional(boltKey())
		if failed {
			c.EndPass()
			return errBuiltinFailed
		}
		if ready {
			c.SetPipeline(pipe)
			c.SetBindGroup(0, cam.group)
			c.SetVertexBuffer(0, r.strikes.buf, 0)
			c.Draw(6, uint32(r.strikes.count), 0, 0)
			c.SetBindGroup(1, group)
		}
	}
	slices.SortFunc(m.blended, func(a, b transparentDraw) int {
		return cmp.Or(cmp.Compare(a.depth, b.depth), cmp.Compare(a.packet, b.packet))
	})
	for _, d := range m.blended {
		b := r.batches[d.group]
		mat, mesh, _ := r.batchObjects(b)
		b.first, b.count = d.first, 1
		key := mat.capture
		key.Blend, key.Depth = gfx.BlendAlpha, gfx.ReverseZDepth(false)
		pipe, ready, failed := r.readyFor(r.materialShape(mesh, key, b), b.mirrored)
		if failed {
			c.EndPass()
			return errBuiltinFailed
		}
		if !ready {
			continue
		}
		c.SetPipeline(pipe)
		c.SetBindGroup(2, mat.group)
		r.drawBatch(b, mesh, drawDirect)
	}
	c.EndPass()
	return nil
}
