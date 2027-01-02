package studio

import (
	"image"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
)

// Machine previews use the viewport's renderer. Each state has one table
// of exact local graph samples composed with the actual glTF bind frames.
// Keep the graph on the simulation clock so pausing, seeking, interrupts,
// triggers and saved checkpoints keep their authored semantics.
type machineGPU struct {
	owner     *render.Renderer
	preview   *character.Playback
	mesh      characterMesh
	instances []gfx.Instance
	joints    []previewJoint
	clip      *render.PoseClip
	state     uint16
	frames    int
	active    bool
	bound     bool
	failed    bool
	camera    meshCamera
	lighting  meshLighting
	tick      uint64
}

type previewJoint struct {
	source  *meshSource
	node    int
	inverse mgl32.Mat4
}

func (g *machineGPU) release() {
	if g.owner != nil {
		if g.bound {
			_ = g.owner.SetPosePlayback(nil, nil)
		}
		for _, in := range g.instances {
			_ = g.owner.DestroyMesh(in.Mesh)
			_ = g.owner.DestroyMaterial(in.Material)
		}
	}
	*g = machineGPU{}
}

func (g *machineGPU) load(root string, a *character.Assembly) bool {
	if a == nil || g.preview == nil {
		return false
	}
	sources, err := readCharacterMesh(root, a)
	if err != nil || len(sources) == 0 {
		return false
	}
	g.mesh = characterMesh{assembly: a, sources: sources}
	if !g.mesh.pose(nil, nil, true) {
		return false
	}
	weights := map[string]float32{}
	for _, w := range g.preview.Pose.Face.Weights {
		weights[w.Morph] = float32(w.Value)
	}
	indices := make(map[previewJoint]uint16)
	for _, src := range sources {
		for i := range src.parts {
			p := &src.parts[i]
			if p.hidden {
				continue
			}
			// Preserve the inspected material and alpha ordering in the software
			// preview when it needs a texture or layered transparent fragments.
			if p.texture != nil || p.blend {
				return false
			}
			skin := p.skin
			if len(skin) == 0 {
				skin = []meshJoint{{node: p.node, inverse: mgl32.Ident4()}}
			}
			remap := make([]uint16, len(skin))
			for j, b := range skin {
				key := previewJoint{src, b.node, b.inverse}
				k, ok := indices[key]
				if !ok {
					if len(g.joints) >= gfx.MaxPaletteJoints {
						return false
					}
					k = uint16(len(g.joints))
					g.joints = append(g.joints, key)
					indices[key] = k
				}
				remap[j] = k
			}
			data := machinePart(p, weights, remap)
			id, err := g.owner.CreateMesh(&data)
			if err != nil {
				return false
			}
			look := p.look
			desc := gfx.MaterialDesc{DoubleSided: true, Params: gfx.MaterialParams{
				BaseColor: mgl32.Vec4{look.color[0], look.color[1], look.color[2], 1}, Emissive: look.emissive, Metallic: look.metallic, Roughness: look.roughness}}
			if p.unlit {
				desc.Features = []string{"UNLIT"}
			}
			mat, err := g.owner.CreateMaterial(&desc)
			if err != nil {
				_ = g.owner.DestroyMesh(id)
				return false
			}
			g.instances = append(g.instances, gfx.Instance{Mesh: id, Material: mat, Transform: mgl32.Ident4(), Color: mgl32.Vec4{1, 1, 1, 1}, Palette: 1})
		}
		// The GPU owns geometry now. Sample only the retained hierarchy
		// and inverse binds when the graph enters another state.
		src.parts = nil
	}
	return len(g.instances) > 0
}

// Machine body clips have constant facial controls. Apply those offsets once
// in object space, before skinning, and derive normals from that geometry.
func machinePart(p *meshPart, weights map[string]float32, remap []uint16) gfx.MeshData {
	n := len(p.base)
	data := gfx.MeshData{Label: p.source, Indices: p.indices, Vertices: make([]float32, n*6), Skin: make([]gfx.Influence, n)}
	for i, v := range p.base {
		pos := vec(v)
		for _, t := range p.targets {
			pos = pos.Add(vec(t.delta[i]).Mul(weights[t.name]))
		}
		p.posed[i] = pos
		data.Skin[i].Weights[0] = 1
		data.Skin[i].Joints[0] = remap[0]
		if len(p.skin) != 0 {
			data.Skin[i].Weights = p.weights[i]
			for j, w := range p.weights[i] {
				if w != 0 {
					data.Skin[i].Joints[j] = remap[p.joints[i][j]]
				}
			}
		}
	}
	normals := make([]vec, n)
	for i := 0; i < len(p.indices); i += 3 {
		tri := p.indices[i : i+3]
		a, b, c := p.posed[tri[0]], p.posed[tri[1]], p.posed[tri[2]]
		norm := b.Sub(a).Cross(c.Sub(a))
		for _, j := range tri {
			normals[j] = normals[j].Add(norm)
		}
	}
	for i, normal := range normals {
		if normal.LenSqr() > 1e-16 {
			normal = normal.Normalize()
		} else {
			normal = vec{0, 0, 1}
		}
		copy(data.Vertices[i*6:], p.posed[i][:])
		copy(data.Vertices[i*6+3:], normal[:])
	}
	return data
}

func (g *machineGPU) sample(a *character.Audition, dst []mgl32.Mat4) {
	for _, src := range g.mesh.sources {
		for _, i := range src.order {
			n := &src.nodes[i]
			n.world = n.bind
			if n.joint {
				n.world = a.JointTransform(n.name, n.bind)
			}
			if n.parent >= 0 {
				n.world = src.nodes[n.parent].world.Mul4(n.world)
			}
		}
	}
	for i, b := range g.joints {
		dst[i] = b.source.nodes[b.node].world.Mul4(b.inverse)
	}
}

func (g *machineGPU) track() (*render.PoseClip, []render.PoseTrack) {
	v := g.preview
	frame, count, ok := v.MotionFrame()
	n := len(g.joints)
	// Bound synchronous baking and peak memory. Fades, fractional playheads
	// and long clips upload the current pose and still use GPU skinning.
	if !ok || count*n > 32768 {
		return nil, nil
	}
	nodes := 0
	for _, src := range g.mesh.sources {
		nodes += len(src.nodes)
	}
	if nodes > 262144/count {
		return nil, nil
	}
	state := v.State.Heads[0].State
	if state != g.state || count != g.frames {
		g.state, g.frames = state, count
		samples := make([]mgl32.Mat4, n*count)
		v.SampleMotion(func(i int, a *character.Audition) { g.sample(a, samples[i*n:]) })
		g.clip, _ = render.NewPoseClip(n, samples)
	}
	if g.clip == nil {
		return nil, nil
	}
	return g.clip, []render.PoseTrack{{Frame: float32(frame)}}
}

func (g *machineGPU) draw(p *gfx.FramePacket, panel image.Rectangle, cam meshCamera, lamp meshLighting) bool {
	clip, tracks := g.track()
	if clip != nil || g.bound {
		if err := g.owner.SetPosePlayback(clip, tracks); err != nil {
			return false
		}
		g.bound = clip != nil
	}
	_, joints := p.AddPalette(len(g.joints))
	if clip == nil {
		g.sample(g.preview.Pose, joints)
	} else {
		clear(joints)
	}
	p.Instances = append(p.Instances, g.instances...)
	w, h := float32(panel.Dx()), float32(panel.Dy())
	g.mesh.camera = cam
	pr := g.mesh.projection(w, h)
	depth := max(1000, 4*g.mesh.extent.Len())
	view := mgl32.Translate3D(0, 0, -depth).Mul4(pr.rotation.Mat4()).Mul4(mgl32.Translate3D(-g.mesh.center[0], -g.mesh.center[1], -g.mesh.center[2]))
	proj := mgl32.Scale3D(2*pr.scale/w, 2*pr.scale/h, .5/depth)
	proj[14] = 1
	p.Views = append(p.Views, gfx.View{Width: uint32(panel.Dx()), Height: uint32(panel.Dy()), X: uint32(panel.Min.X), Y: uint32(panel.Min.Y), Target: gfx.TargetPanel, View: view, Proj: proj, Clear: gfx.Color{R: .017, G: .02, B: .024, A: 1}})
	l := lamp.light()
	p.Sun = gfx.DirectionalLight{Direction: vec{-l.key[0], l.key[1], -l.key[2]}, Color: vec{1, 1, 1}, Ambient: l.ambient}
	p.Environment = gfx.Environment{NoBloom: true, NoContactShadows: true}
	return true
}

func (e *studio) machineSource() *character.Playback {
	if e.char.on && e.char.machine != nil && !e.panelOpen && !e.design.on && e.closing == nil {
		return e.char.machine.preview
	}
	return nil
}

func (e *studio) machineChanged(core.FrameTime) bool {
	if d := e.previewDoc; d != nil {
		return d.redraw || !e.previewVisible
	}
	if e.previewVisible {
		return true
	}
	if u := e.surfaceEditor; u != nil {
		return e.surfaceLayer.editor != u || e.surfaceLayer.revision != u.revision
	}
	if e.surfaceLayer.editor != nil {
		return true
	}
	v, g := e.machineSource(), &e.machineLayer
	if !g.active && e.figureKey() != e.figures.key {
		return true
	}
	return v != g.preview || v != nil && (v.Tick != g.tick || e.char.mesh.camera != g.camera || e.char.mesh.lighting.settings() != g.lighting || e.painted == (image.Point{}))
}

// overrideViewport runs before each viewport frame. The selection belongs to
// the scene, so an asset preview shows no outlines.
func (e *studio) overrideViewport(r gfx.Renderer, p *gfx.FramePacket, panel image.Rectangle) bool {
	preview := e.machineViewport(r, p, panel)
	e.drawOutlines(r, preview)
	e.view.covered = preview
	return preview
}

func (e *studio) machineViewport(renderer gfx.Renderer, p *gfx.FramePacket, panel image.Rectangle) bool {
	r, _ := renderer.(*render.Renderer)
	if e.surfaceLayer.owner != r {
		e.surfaceLayer = surfaceGPU{}
	}
	if e.cameraLayer.owner != r {
		e.cameraLayer = cameraLayer{}
	}
	if e.cameraLayer.document != nil && e.cameraLayer.document != e.previewDoc {
		e.cameraLayer.release()
	}
	e.previewVisible = e.previewDoc != nil
	if d := e.previewDoc; d != nil && r != nil && !panel.Empty() {
		d.redraw = false
		if len(p.Views)+len(p.Instances) != 0 {
			return false
		}
		if err := d.draw(r, p, panel); err != nil {
			d.message = err.Error()
			e.painted = image.Point{}
			return false
		}
		return true
	}
	if u := e.surfaceEditor; u != nil && r != nil && !panel.Empty() {
		return e.surfaceLayer.draw(r, u, p, panel)
	}
	e.surfaceLayer.release()
	if e.machineSource() != nil && e.win != nil && !panel.Empty() {
		w, h := e.win.FramebufferSize()
		if w < 1 || h < 1 {
			return e.renderMachinePreview(r, p, image.Rectangle{})
		}
		size := e.displaySize(w, h, e.win.ScaleFactor())
		bottom := e.viewRect(size).Max.Y - machineFooter
		panel.Max.Y = min(panel.Max.Y, toPixels(image.Pt(0, bottom), size, image.Pt(w, h)).Y)
	}
	if e.renderMachinePreview(r, p, panel) {
		e.figures.release()
		return true
	}
	return e.renderFigures(r, p, panel)
}

func (e *studio) renderMachinePreview(r *render.Renderer, p *gfx.FramePacket, panel image.Rectangle) bool {
	g := &e.machineLayer
	was := g.active
	v := e.machineSource()
	cam, lamp := e.char.mesh.camera, e.char.mesh.lighting.settings()
	defer func() {
		if g.active != was {
			e.painted = image.Point{}
		}
		if v != nil {
			g.preview, g.camera, g.lighting, g.tick = v, cam, lamp, v.Tick
		}
	}()
	if g.owner != nil && g.owner != r {
		// Device loss already retired the old renderer and its handles.
		*g = machineGPU{}
	}
	if g.preview != v {
		g.release()
	}
	if v == nil || r == nil {
		return false
	}
	if r.Device().Caps().Backend != gfx.BackendVulkan || panel.Empty() || len(p.Views)+len(p.Instances)+len(p.Palettes)+len(p.Joints) != 0 || cam.joint != "" || cam.slot != "" || cam.portrait {
		// An occupied packet or a tracked camera is transient. Restore
		// ordinary rendering now and retry when the viewport is available.
		g.release()
		return false
	}
	if g.failed {
		return false
	}
	if g.owner == nil {
		g.owner, g.preview = r, v
		if !g.load(e.root, e.char.ed.Assembly()) {
			g.release()
			g.failed = true
			return false
		}
	}
	if !g.draw(p, panel, cam, lamp) {
		g.release()
		return false
	}
	g.active = true
	return true
}
