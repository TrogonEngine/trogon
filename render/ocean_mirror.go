package render

import (
	"cmp"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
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
	upper        *oceanMirror
	heights      mgl32.Vec2
	planes       [2]mgl32.Vec3 // slope X, slope Z and intercept relative to ocean level
	bends        gfx.TextureID // in the groups of the views
	blended      []transparentDraw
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
	if m.upper != nil {
		m.upper.free(r)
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

// At the highest and lowest sections take the tangent along the adjacent
// reach. Straight grades share a plane, bends interpolate between captures.
func channelPlanes(f OceanFrame) (h mgl32.Vec2, planes [2]mgl32.Vec3) {
	if len(f.Channel) < 2 {
		return
	}
	ends := [2]int{len(f.Channel) - 1, len(f.Channel) - 1}
	for i, node := range f.Channel {
		y := node.Level - f.Center[1]
		if y < h[0] {
			h[0], ends[0] = y, i
		}
		if y > h[1] {
			h[1], ends[1] = y, i
		}
	}
	if h[0] == h[1] {
		return
	}
	for k, i := range ends {
		j := i + 1
		if j == len(f.Channel) {
			j = i - 1
		}
		a, b := f.Channel[i], f.Channel[j]
		dir := b.Center.Sub(a.Center)
		slope := dir.Mul((b.Level - a.Level) / dir.LenSqr())
		planes[k] = mgl32.Vec3{slope[0], slope[1], h[k] - slope.Dot(a.Center)}
	}
	return
}

// Use one capture for flat water and bracket a channel with two planes.
// The extra target and material binding are retained if the channel dries.
func (m *oceanMirror) levels(r *Renderer, mat *material, f OceanFrame) error {
	h, planes := channelPlanes(f)
	if h == m.heights && m.planes == planes {
		return nil
	}
	if h[0] != h[1] && m.upper == nil {
		other, err := r.newOceanMirror(m.size)
		if err != nil {
			return err
		}
		maps := mat.maps
		maps.MetalRoughTex = other.color
		group, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "ocean.channel", Layout: r.lay.material, Entries: maps.entries()})
		if err != nil {
			other.free(r)
			return err
		}
		r.Defer(mat.group.Resource())
		mat.group, mat.maps, m.upper = group, maps, other
	}
	// Emissive.xy of the custom ocean material holds relative plane heights.
	var data [8]byte
	putFloats(data[:], h[:])
	if err := r.dev.WriteBuffer(mat.uniform, 32, data[:]); err != nil {
		return err
	}
	// Ocean shaders use the scatter and transmission vectors for the planes.
	var slopes [32]byte
	for i := range planes {
		putFloats(slopes[i*16:], planes[i][:])
	}
	if err := r.dev.WriteBuffer(mat.uniform, 80, slopes[:]); err != nil {
		return err
	}
	m.heights, m.planes = h, planes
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

func (r *Renderer) preparePuddle(t *viewTargets, p *gfx.FramePacket) error {
	t.puddleOn = false
	c := p.Environment.Climate
	if !r.builtins || c.Submerged > 0 || c.PuddleReflections <= 0 || (c.Puddles <= 0 && r.shared.ground.patch[3] <= 0) {
		return nil
	}
	for i := range p.Instances {
		if !p.Instances[i].ReflectInWater {
			continue
		}
		if t.puddle == nil {
			m, err := r.newOceanMirror(512)
			if err != nil {
				return err
			}
			// Rebuild the post groups once to bind the new reflection.
			r.freeTargets(t, true)
			t.puddle = m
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
		if err := t.puddle.capture(r, ctx, ctx.Packet.Environment.Climate.WaterLevel, mgl32.Vec3{}); err != nil {
			return err
		}
	}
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
		if err := mirror.capture(r, ctx, level, mirror.planes[0]); err != nil {
			return err
		}
		if mirror.heights[0] != mirror.heights[1] {
			if err := mirror.upper.capture(r, ctx, level, mirror.planes[1]); err != nil {
				return err
			}
		}
	}
	return nil
}

func (m *oceanMirror) capture(r *Renderer, ctx *gfx.PassContext, level float32, plane mgl32.Vec3) error {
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
	var data [gpuFrameSize]byte
	f.Encode(data[:])
	if err := r.dev.WriteBuffer(cam.frame, 0, data[:]); err != nil {
		return err
	}
	c := ctx.Cmds
	c.BeginPass(gfx.RenderPassDesc{Label: "ocean.reflection", Width: m.size, Height: m.size / 2, Color: gfx.ColorAttachment{Target: m.color}, HasDepth: true, Depth: gfx.DepthAttachment{Target: m.depth, Clear: gfx.DepthClearReverseZ}})
	c.SetBindGroup(0, cam.group)
	c.SetBindGroup(1, group)
	m.blended = m.blended[:0]
	for index, b := range r.batches {
		mat, mesh, ok := r.batchObjects(b)
		if !ok || waterShader(mat.lit.Shader) {
			continue
		}
		if mat.blend {
			for j := range b.count {
				i := r.order[b.first+j]
				if !ctx.Packet.Instances[i].ReflectInWater {
					continue
				}
				z := f.View.Mul4x1(r.spheres[i].Vec3().Vec4(1))[2]
				m.blended = append(m.blended, transparentDraw{depth: z, packet: int(i), group: index, first: b.first + j})
			}
			continue
		}
		// Retain contiguous draws within a batch, even if only a few of
		// its instances have been selected for reflection.
		bound := false
		for i, end := b.first, b.first+b.count; i < end; {
			if !ctx.Packet.Instances[r.order[i]].ReflectInWater {
				i++
				continue
			}
			if !bound {
				pipe, ready, failed := r.readyFor(r.materialShape(mesh, mat.capture, b), b.mirrored)
				if failed {
					c.EndPass()
					return errBuiltinFailed
				}
				if !ready {
					break
				}
				c.SetPipeline(pipe)
				c.SetBindGroup(2, mat.group)
				bound = true
			}
			run := b
			run.first = i
			for i < end && ctx.Packet.Instances[r.order[i]].ReflectInWater {
				i++
			}
			run.count = i - run.first
			r.drawBatch(run, mesh, drawDirect)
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
