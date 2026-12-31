//go:build !js || scene3d_webgpu

package scene3d

import (
	"context"
	"errors"
	"math"
	"runtime"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/trogon/render/wgpu"
	"github.com/trogonengine/trogon/render/window"
)

// Renderer adapts a scene to a Trogon device, including offscreen views.
// Use one per scene. The owner closes the underlying renderer.
type Renderer struct {
	r         gfx.Renderer
	meshes    cache[*Geometry, gfx.MeshID]
	materials cache[materialKey, gfx.MaterialID]
	textures  cache[textureKey, gfx.TextureID]
}

func NewRenderer(r gfx.Renderer) *Renderer {
	return &Renderer{r: r, meshes: make(cache[*Geometry, gfx.MeshID]), materials: make(cache[materialKey, gfx.MaterialID]), textures: make(cache[textureKey, gfx.TextureID])}
}

func (r *Renderer) mesh(g *Geometry) (gfx.MeshID, error) {
	vertices, n := g.interleaved()
	format := gfx.MeshPosNormalUVTangent
	if n == gfx.MeshExtraVertexFloats {
		format = gfx.MeshPosNormalUVTangentUV1Color
	}
	return r.r.CreateMesh(&gfx.MeshData{Format: format, Vertices: vertices, Indices: g.indices})
}
func (r *Renderer) texture(k textureKey) (gfx.TextureID, error) {
	format := gfx.FormatRGBA8Unorm
	if k.srgb {
		format = gfx.FormatRGBA8UnormSRGB
	}
	return r.r.UploadTexture(&gfx.TextureData{Width: uint32(k.pixels.Rect.Dx()), Height: uint32(k.pixels.Rect.Dy()), Format: format, Mips: [][]byte{k.bytes()}})
}
func (r *Renderer) material(k materialKey) (gfx.MaterialID, error) {
	m := k.Material
	d := gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: m.Base, Metallic: m.Metallic, Roughness: m.Roughness,
		Emissive: m.Emissive, AlphaCutoff: m.AlphaCutoff}, DoubleSided: m.DoubleSided, NoCastShadows: !k.cast}
	if m.Blend {
		d.Alpha = gfx.AlphaBlend
	} else if m.AlphaCutoff > 0 {
		d.Alpha = gfx.AlphaMask
	}
	t := &d.Textures
	for i, flag := range []gfx.TextureSet{gfx.TexBaseColor, gfx.TexMetallicRoughness, gfx.TexNormal, gfx.TexEmissive} {
		if m.secondary&(1<<i) != 0 {
			t.UV1 |= flag
		}
	}
	ids := [4]*gfx.TextureID{&t.BaseColor, &t.MetallicRoughness, &t.Normal, &t.Emissive}
	for i, key := range m.maps() {
		if key.pixels != nil {
			*ids[i] = r.textures[key].value
		}
	}
	return r.r.CreateMaterial(&d)
}

func (r *Renderer) sweep() error {
	return errors.Join(r.materials.sweep(r.r.DestroyMaterial), r.meshes.sweep(r.r.DestroyMesh), r.textures.sweep(r.r.DestroyTexture))
}

// Close releases this adapter's uploads before a host reuses the device.
func (r *Renderer) Close() error { return errors.Join(r.sweep(), r.sweep()) }

// Append adds the scene to an empty frame packet. Call once per frame.
func (r *Renderer) Append(s *Scene, p *gfx.FramePacket, width, height int, target gfx.ViewTarget) error {
	if width < 1 || height < 1 {
		return errors.New("scene3d: invalid view size")
	}
	c := &s.Camera
	bg := s.Background
	p.Views = append(p.Views, gfx.View{Width: uint32(width), Height: uint32(height), View: c.view(), Target: target,
		Proj:  gfx.PerspectiveReverseZ(c.fov(), float32(width)/float32(height), max(.000001, c.Near)),
		Clear: gfx.Color{R: float64(bg[0]), G: float64(bg[1]), B: float64(bg[2]), A: float64(bg[3])}})
	p.Environment.IBL = s.lighting
	p.Sun = gfx.DirectionalLight{Direction: unit(s.Sun.Direction, Vec3{0, -1, 0}), Color: s.Sun.Color, Ambient: s.Sun.Ambient, Shadows: s.Sun.Shadows}
	var err error
	s.walk(mgl32.Ident4(), true, func(d drawItem) {
		if err != nil {
			return
		}
		var i gfx.Instance
		i.Color = Color{1, 1, 1, 1}
		i.Transform = d.transform
		i.Mesh, err = r.meshes.get(d.object.Geometry, r.mesh)
		if err != nil {
			return
		}
		for _, key := range d.mat.maps() {
			if key.pixels != nil {
				if _, err = r.textures.get(key, r.texture); err != nil {
					return
				}
			}
		}
		i.Material, err = r.materials.get(materialKey{d.mat, d.shadows}, r.material)
		if err == nil {
			p.Instances = append(p.Instances, i)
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
	if err := app.AddSystem(core.FixedUpdate, core.System{Name: "scene3d.input", ReadsRes: core.Types(core.T[*core.InputSnapshot]()), Run: d.input}); err != nil {
		return err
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
	browser := runtime.GOOS == "js"
	win := window.NewPlugin(window.Config{Title: a.Title, Width: a.Width, Height: a.Height, PreferCanvasFormat: browser})
	renderer := render.NewPlugin(render.Config{DisableRayTracing: true, AntiAliasing: render.AAFXAA, ShadowSize: 1024, Cascades: 2, FramesInFlight: 1})
	d := &driver{App: a, plugin: renderer, win: win, update: update}
	app := core.NewApp(win, wgpu.NewPlugin(wgpu.Config{}), renderer, d)
	err := win.Drive(context.Background(), app)
	return errors.Join(err, d.err, renderer.Err())
}
