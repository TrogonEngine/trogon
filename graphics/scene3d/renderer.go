//go:build !js || scene3d_webgpu

package scene3d

import (
	"context"
	"errors"
	"image"
	"math"
	"runtime"

	"github.com/trogonengine/trogon/content/assets/bake/meshopt"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/window"
)

// Renderer adapts a scene to a Trogon device, including offscreen views.
// Use one per scene. The owner closes the underlying renderer.
type Renderer struct {
	views     cache[*RenderTexture, gfx.TextureID]
	GPUDriven bool
	r         gfx.Renderer
	meshes    cache[*Geometry, gfx.MeshID]
	materials cache[materialKey, nativeMaterial]
	textures  cache[textureKey, gfx.TextureID]
	atlases   cache[atlasKey, textureKey]
}

func NewRenderer(r gfx.Renderer) *Renderer {
	return &Renderer{r: r, views: make(cache[*RenderTexture, gfx.TextureID]), meshes: make(cache[*Geometry, gfx.MeshID]), materials: make(cache[materialKey, nativeMaterial]), textures: make(cache[textureKey, gfx.TextureID]), atlases: make(cache[atlasKey, textureKey])}
}

func (r *Renderer) mesh(g *Geometry) (gfx.MeshID, error) {
	vertices, indices, n := g.drawBuffers()
	format := gfx.MeshPosNormalUVTangent
	if n == gfx.MeshExtraVertexFloats {
		format = gfx.MeshPosNormalUVTangentUV1Color
	}
	targets, attrs := g.uploadTargets()
	mesh := &gfx.MeshData{Format: format, Vertices: vertices, Indices: indices, Skin: g.uploadSkin(false), SkinLinePairs: g.pairedSkin(), Morphs: targets}
	if len(attrs) > 0 {
		mesh.MorphAttributes = make([]gfx.MorphAttributes, len(attrs))
		for i, a := range attrs {
			mesh.MorphAttributes[i] = gfx.MorphAttributes{UV: a.uv, Color: a.color}
		}
	}
	if r.GPUDriven && g.program == nil && !g.posedMesh && len(g.influences) == 0 && len(g.morphs) == 0 && g.Triangles() >= 256 {
		indices, clusters := meshopt.BuildMeshlets(g.vertices, stride, g.indices, 64, 124)
		mesh.Indices = indices
		for _, c := range clusters {
			mesh.Meshlets = append(mesh.Meshlets, gfx.Meshlet{FirstIndex: c.FirstIndex, IndexCount: c.IndexCount, Center: c.Center, Radius: c.Radius, ConeAxis: c.ConeAxis, ConeCutoff: c.ConeCutoff, ConeApex: c.ConeApex})
		}
	}
	return r.r.CreateMesh(mesh)
}
func (r *Renderer) texture(k textureKey) (gfx.TextureID, error) {
	if !k.validImage() {
		return 0, errors.New("scene3d: invalid texture storage")
	}
	format := gfx.FormatRGBA8Unorm
	if k.srgb {
		format = gfx.FormatRGBA8UnormSRGB
	}
	return r.r.UploadTexture(&gfx.TextureData{Width: uint32(k.pixels.Rect.Dx()), Height: uint32(k.pixels.Rect.Dy()), Format: format, Mips: k.mipmaps()})
}

type vertexRenderer interface {
	VertexMaterial(code string, margin float32) (string, error)
}

func (r *Renderer) supportsVertex(d drawItem) bool {
	if _, ok := r.r.(vertexRenderer); !ok || d.geometry.program.wgsl == "" || d.mat.Graph != nil {
		return false
	}
	// The vertex stage can read a linear data image from the unused
	// emission binding when the fragment's emission factor is zero.
	if d.geometry.program.graph.Texture != nil && (d.mat.EmissiveMap != nil || d.mat.Emissive != (Vec3{})) {
		return false
	}
	// Vertex materials use the standard PBR layout, not the layer atlas.
	for i, k := range d.mat.maps() {
		if k.pixels != nil && (i > MapOcclusion || k.sampler.mode() != 0 || d.mat.Transforms[i] != nil) {
			return false
		}
	}
	return true
}

func (r *Renderer) material(k materialKey) (nativeMaterial, error) {
	m := k.Material
	out, d, err := r.nativeSurface(m)
	if err != nil {
		return out, err
	}
	if p := k.vertex; p != nil {
		if t := p.graph.Texture; t != nil {
			out.maps[MapEmissive] = textureKey{pixels: &image.NRGBA{Pix: t.RGBA, Stride: 4 * t.Width, Rect: image.Rect(0, 0, t.Width, t.Height)}}
		}
		d.Shader, err = r.r.(vertexRenderer).VertexMaterial(p.wgsl, p.graph.Margin)
		if err != nil {
			return out, err
		}
	}
	d.NoCastShadows = !k.cast
	if m.transparent() {
		d.Alpha = gfx.AlphaBlend
	} else if m.AlphaCutoff > 0 {
		d.Alpha = gfx.AlphaMask
	}
	t := &d.Textures
	ids := [5]*gfx.TextureID{&t.BaseColor, &t.MetallicRoughness, &t.Normal, &t.Emissive, &t.Occlusion}
	for i, key := range out.maps {
		if key.pixels != nil {
			*ids[i], err = r.textures.get(key, r.texture)
			if err != nil {
				return out, err
			}
		}
	}
	if m.View != nil {
		t.BaseColor = r.views[m.View].value
	}
	out.handle, err = r.r.CreateMaterial(&d)
	return out, err
}

func (r *Renderer) sweep() error {
	err := errors.Join(r.materials.sweep(func(m nativeMaterial) error { return r.r.DestroyMaterial(m.handle) }), r.views.sweep(r.r.DestroyTexture), r.meshes.sweep(r.r.DestroyMesh), r.textures.sweep(r.r.DestroyTexture))
	for k, atlas := range r.atlases {
		if r.textures[atlas.value] == nil {
			delete(r.atlases, k)
		}
	}
	return err
}

// Close releases this adapter's uploads before a host reuses the device.
func (r *Renderer) Close() error { return errors.Join(r.sweep(), r.sweep()) }

// Append adds the scene to an empty frame packet. Call once per frame.
func (r *Renderer) Append(s *Scene, p *gfx.FramePacket, width, height int, target gfx.ViewTarget) error {
	if width < 1 || height < 1 {
		return errors.New("scene3d: invalid view size")
	}
	s.syncCamera()
	s.resolveLights()
	c := &s.Camera
	bg := s.Background
	p.Views = append(p.Views, gfx.View{Width: uint32(width), Height: uint32(height), View: c.view(), Target: target,
		Proj:  c.projection(float32(width)/float32(height), true),
		Clear: gfx.Color{R: float64(bg[0]), G: float64(bg[1]), B: float64(bg[2]), A: float64(bg[3])}})
	if err := s.Shaders.Validate(); err != nil {
		return err
	}
	p.Environment.ShaderTime = s.Shaders.Time
	p.Environment.ShaderUniforms = s.Shaders.Uniforms
	p.Environment.IBL = s.lighting
	p.Environment.GlassDispersion = false
	p.Views[len(p.Views)-1].Lens = s.Effects.Lens
	if s.cameraCut {
		p.Views[len(p.Views)-1].Lens.Cut = true
		s.cameraCut = false
	}
	p.Environment.Bloom = s.Effects.Bloom
	p.Environment.AO.Strength = s.Effects.Occlusion
	p.Environment.Fog = s.Effects.Fog
	p.Lights = append(p.Lights, s.frameLights.local...)
	sun := s.frameLights.sun
	p.Sun = gfx.DirectionalLight{Direction: unit(sun.Direction, Vec3{0, -1, 0}), Color: sun.Color, Ambient: sun.Ambient, Shadows: sun.Shadows}
	// Native frames have one shadowed sun. Approximate secondary suns by
	// distant emitters over the camera's working range.
	for _, fill := range s.frameLights.extra {
		distance := max(1, c.Target.Sub(c.Position).Len()) * 10000
		p.Lights = append(p.Lights, Light{Position: c.Position.Sub(fill.Direction.Mul(distance)), Color: fill.Color, Intensity: distance * distance, Range: distance * 100})
	}
	var err error
	s.viewportHeight = height
	s.stats = Stats{Frames: s.stats.Frames + 1}
	palettes := map[*skin]uint32{}
	s.renderVertexItems(r.supportsVertex, func(d drawItem, cpuPose *Geometry) {
		if err != nil {
			return
		}
		if d.mat.Dispersion > 0 {
			p.Environment.GlassDispersion = true
		}
		var i gfx.Instance
		i.Color = Color{1, 1, 1, 1}
		i.Transform = d.transform
		if cpuPose != nil {
			d.geometry = cpuPose
		} else {
			if sk := d.object.skin; sk != nil && palettes[sk] != 0 {
				i.Palette = palettes[sk]
			} else if sk != nil {
				if len(p.Joints)+sk.size() > gfx.MaxFrameJoints {
					err = errors.New("scene3d: joint budget exceeded")
					return
				}
				var joints []Mat4
				i.Palette, joints = p.AddPalette(sk.size())
				palettes[sk] = i.Palette
				sk.fill(joints)
			}
			var scratch vertexWeights
			i.Morphs = p.AddMorphs(d.object.poseWeights(&scratch))
		}
		i.Mesh, err = r.meshes.get(d.geometry, r.mesh)
		if err != nil {
			return
		}
		if view := d.mat.View; view != nil {
			if item := r.views[view]; item == nil || !item.used {
				id, e := r.views.get(view, func(t *RenderTexture) (gfx.TextureID, error) {
					device, ok := r.r.(gfx.ViewTextures)
					if !ok {
						return 0, errors.New("scene3d: renderer does not support camera textures")
					}
					return device.CreateViewTexture("scene3d", uint32(t.width), uint32(t.height))
				})
				if e != nil {
					err = e
					return
				}
				p.Views = append(p.Views, gfx.View{Target: gfx.TargetTexture, Texture: id, Width: uint32(view.width), Height: uint32(view.height), Clear: p.Views[0].Clear, View: view.Camera.view(), Proj: view.Camera.projection(float32(view.width)/float32(view.height), true)})
			}
		}
		var material nativeMaterial
		key := materialKey{Material: d.mat, cast: d.shadows}
		if program := d.geometry.program; program != nil && program.direct {
			key.vertex = program
		}
		material, err = r.materials.get(key, r.material)
		i.Material = material.handle
		if err == nil {
			for _, key := range material.maps {
				if key.pixels != nil {
					r.textures[key].used = true
				}
			}
			p.Instances = append(p.Instances, i)
			s.stats.addGeometry(d.geometry, 1)
		}
	})
	return errors.Join(err, r.sweep())
}

type driver struct {
	core.BasePlugin
	*App
	win         *window.Plugin
	render      *Renderer
	plugin      *render.Plugin
	update      func(float32)
	err         error
	start, prev Vec2
	moved       bool
	pending     []pointerSample
}

func (*driver) ID() string { return "scene3d" }
func (*driver) Requires() []core.Capability {
	return []core.Capability{gfx.CapRenderer, gfx.CapSurface}
}

type pointerSample struct {
	pos                            Vec2
	scroll                         float32
	pressed, released, left, right bool
}

// Preserve clicks and scroll across catch-up ticks. Window state and all
// presentation callbacks belong to the frame, outside simulation.
func (d *driver) input(ctx *core.SystemCtx) {
	in := ctx.MustResource[*core.InputSnapshot]()
	x, y := in.Pointer()
	_, dy := in.Scroll()
	left, right := platform.MouseLeft, platform.MouseRight
	d.pending = append(d.pending, pointerSample{
		pos: Vec2{x, y}, scroll: dy,
		pressed:  in.Pressed(core.DeviceMouse, left) || in.Pressed(core.DeviceMouse, right),
		released: in.Released(core.DeviceMouse, left),
		left:     in.Down(core.DeviceMouse, left), right: in.Down(core.DeviceMouse, right),
	})
}

func (d *driver) applyPointer(in pointerSample) {
	pos := in.pos
	if in.pressed {
		d.start, d.prev, d.moved = pos, pos, false
	}
	delta := pos.Sub(d.prev)
	d.prev = pos
	d.moved = d.moved || pos.Sub(d.start).LenSqr() > 16
	w, h := d.win.Size()
	if w > 0 && h > 0 && d.gizmo != nil {
		x, y, aspect := 2*pos[0]/float32(w)-1, 1-2*pos[1]/float32(h), float32(w)/float32(h)
		if in.pressed && in.left && d.beginTransform(x, y, aspect) {
			return
		}
		if in.released && d.endTransform(false) {
			return
		}
		if in.left && d.moveTransform(x, y, aspect) {
			return
		}
	}
	if in.released && !d.moved {
		d.click(pos[0], pos[1], float32(w), float32(h))
	}
	if c := d.orbit; c != nil && h > 0 {
		if in.left {
			c.Orbit(-delta[0]*.008, delta[1]*.008)
		}
		if in.right {
			c.Pan(delta[0]/float32(h), delta[1]/float32(h))
		}
		if in.scroll != 0 {
			c.Zoom(float32(math.Exp(-.12 * float64(in.scroll))))
		}
	}
}

func (d *driver) Build(app *core.App) error {
	if runtime.GOOS != "js" {
		if err := app.AddSystem(core.FixedUpdate, core.System{Name: "scene3d.input", ReadsRes: core.Types(core.T[*core.InputSnapshot]()), Run: d.input}); err != nil {
			return err
		}
	}
	return app.AddSystem(core.PostUpdate, core.System{Name: "scene3d.draw", Before: []string{render.SystemPublish},
		WritesRes: core.Types(core.T[*gfx.Packets](), core.T[gfx.Renderer]()),
		Run: func(ctx *core.SystemCtx) {
			if runtime.GOOS == "js" && d.plugin.Err() != nil {
				app.RequestQuit()
				return
			}
			for _, in := range d.pending {
				d.applyPointer(in)
			}
			d.pending = d.pending[:0]
			dt := float32(ctx.Time().Delta.Seconds())
			if d.update != nil {
				d.update(dt)
			}
			d.Scene().syncCamera()
			d.updateHandles()
			if d.closed {
				app.RequestQuit()
				return
			}
			w, h := d.win.FramebufferSize()
			r, ok := ctx.Resource[gfx.Renderer]()
			if !ok || r == nil || w <= 0 || h <= 0 {
				return
			}
			if d.render == nil || d.render.r != r {
				d.render = NewRenderer(r)
				d.render.GPUDriven = d.GPUDriven
			}
			p := ctx.MustResource[*gfx.Packets]().Back()
			p.Elapsed = dt
			if err := d.render.Append(d.Scene(), p, w, h, gfx.TargetSurface); err != nil {
				d.err = err
				app.RequestQuit()
			}
		}})
}

func (a *App) run(update func(float32)) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	unbind, err := a.bindBrowser()
	if err != nil {
		return err
	}
	defer unbind()
	browser := runtime.GOOS == "js"
	win := window.NewPlugin(window.Config{Title: a.Title, Width: a.Width, Height: a.Height, PreferCanvasFormat: browser, RedrawOnChange: a.OnDemand})
	renderer := render.NewPlugin(render.Config{DisableRayTracing: true, AntiAliasing: render.AAFXAA, ShadowSize: 1024, Cascades: 2, FramesInFlight: 1, GPUInstances: a.GPUDriven, GPUShadowCulling: a.GPUDriven, VRAMBudget: a.VRAMBudget, RedrawOnChange: a.OnDemand})
	d := &driver{App: a, plugin: renderer, win: win, update: update}
	app := core.NewApp(win, wgpu.NewPlugin(wgpu.Config{}), renderer, d)
	err = win.Drive(context.Background(), app)
	return errors.Join(err, d.err, renderer.Err())
}
