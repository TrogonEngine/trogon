package main

import (
	"image"
	"image/color"
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/examples/lantern/rules"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/scene/scene2d"
	"github.com/trogonengine/trogon/graphics/render/window"
)

// rowsShown is how much of a level is in view from top to bottom, in cells.
const rowsShown = 11

// The layers, from back to front.
const (
	layerFloor = iota
	layerThing
	layerBody
	layerWall
	layerGlow
)

// view draws the game: the level through scene2d, and the menus and the
// lantern's oil as a picture over it.
type view struct {
	core.BasePlugin
	game   *game
	win    *window.Plugin
	target gfx.ViewTarget

	pass     *scene2d.Pass
	owner    *render.Renderer // that pass and art belong to
	art      gfx.TextureID
	scene    scene2d.Scene
	light    scene2d.Lighting
	camera   scene2d.Follow
	followed *rules.Game
	lamp     float32
	panel    panel
}

func (*view) ID() string { return "example.lantern.view" }
func (*view) Requires() []core.Capability {
	return []core.Capability{gfx.CapRenderer}
}

func (v *view) Build(app *core.App) error {
	v.target = gfx.TargetSurface
	if err := app.AddSystem(core.PostUpdate, core.System{
		Name: "lantern.view", Before: []string{render.SystemPublish}, WritesRes: core.Types(core.T[*gfx.Packets]()),
		Run: func(ctx *core.SystemCtx) {
			r, _ := app.Resource[gfx.Renderer]()
			if w, h := v.win.FramebufferSize(); r == nil || w <= 0 || h <= 0 || v.owner != r && v.open(app) != nil {
				return // the next frame tries again
			}
			w, h := v.win.FramebufferSize()
			p := ctx.MustResource[*gfx.Packets]().Back()
			v.draw(p, uint32(w), uint32(h), ctx.Time())
		},
	}); err != nil {
		return err
	}
	return app.AddSystem(core.Render, core.System{Name: "lantern.panel", After: []string{render.SystemDraw}, Run: func(*core.SystemCtx) {
		if w, h := v.win.FramebufferSize(); w > 0 && h > 0 {
			// Without the panel the game goes on; the next frame tries again.
			_ = v.win.DrawOverlay(v.panel.image(v.game, w, h))
		}
	}})
}

func (v *view) Init(app *core.App) error {
	if err := v.panel.open(); err != nil {
		return err
	}
	if p, ok := app.Resource[*agent.Playable](); ok {
		p.Overlay = func() *image.RGBA {
			if w, h := v.win.FramebufferSize(); w > 0 && h > 0 {
				return v.panel.image(v.game, w, h)
			}
			return nil
		}
	}
	return v.open(app)
}

// open builds what the GPU needs: at the start, and again when the graphics
// device was lost and there is a new renderer.
func (v *view) open(app *core.App) error {
	r := app.MustResource[gfx.Renderer]().(*render.Renderer)
	format := app.MustResource[gfx.Device]().(gfx.SurfaceDevice).SurfaceFormat()
	if err := r.PrewarmBuiltins(format); err != nil {
		return err
	}
	if err := v.load(r); err != nil {
		return err
	}
	return v.pass.Prewarm(format)
}

func (v *view) load(r *render.Renderer) (err error) {
	if v.pass, err = scene2d.Register(r); err != nil {
		return err
	}
	if v.art, err = upload(r, sheet()); err != nil {
		return err
	}
	v.owner = r
	return nil
}

func (v *view) sprite(art uint16, x, y, w, h float32, layer int32, c color.NRGBA) *scene2d.Sprite {
	v.scene.Sprites = append(v.scene.Sprites, scene2d.Sprite{
		Art:  scene2d.Art{Texture: v.art, Columns: artCount, Rows: 1, Frame: art},
		Rect: scene2d.Rect{X: x - w/2, Y: y - h/2, W: w, H: h}, Layer: layer, Color: c, Light: 1,
	})
	return &v.scene.Sprites[len(v.scene.Sprites)-1]
}

func between(a, b rules.Point, along float32) (x, y float32) {
	x = float32(a.X) + float32(b.X-a.X)*along
	y = float32(a.Y) + float32(b.Y-a.Y)*along
	return x / rules.Unit, y / rules.Unit
}

func wave(t, speed, shift float64) float32 { return float32(math.Sin(t*speed + shift)) }

// draw fills the packet with one view of the game.
func (v *view) draw(p *gfx.FramePacket, w, h uint32, t core.FrameTime) {
	p.Views = append(p.Views, gfx.View{Width: w, Height: h, Target: v.target, View: mgl32.Ident4(), Proj: gfx.PerspectiveReverseZ(1, float32(w)/float32(h), .1),
		Clear: gfx.Color{R: .004, G: .005, B: .01, A: 1}})
	v.scene.Sprites = v.scene.Sprites[:0]
	v.light = scene2d.Lighting{Ambient: mgl32.Vec3{.03, .038, .075}, Lights: v.light.Lights[:0], Occluders: v.light.Occluders[:0]}
	g, now := v.game.play, seconds(t)
	if g == nil {
		v.followed = nil
		v.pass.Show(&v.scene, &v.light)
		return
	}
	along := t.Alpha
	if v.game.screen != playing || g.Down > 0 {
		along = 1
	}
	x, y := between(v.game.before.keeper, g.Keeper, along)
	if v.followed != g {
		v.followed = g
		v.camera = scene2d.Follow{FreeW: 1, FreeH: 1, Lag: .15, Bounds: scene2d.Rect{W: float32(g.Width), H: float32(g.Height)}}
		v.lamp = 0
	}
	v.scene.Camera = v.camera.Update(x, y, float32(t.Delta.Seconds()), w, h, float32(h)/rowsShown)

	white := color.NRGBA{255, 255, 255, 255}
	open := len(g.Flies) == 0
	for cy := range g.Height {
		for cx := range g.Width {
			mx, my := float32(cx)+.5, float32(cy)+.5
			isGate := g.Gate.X/rules.Unit == cx && g.Gate.Y/rules.Unit == cy
			if g.Wall(cx, cy) && !isGate {
				v.sprite(artWall, mx, my, 1, 1, layerWall, white)
				v.block(g, cx, cy)
				continue
			}
			v.sprite(artFloor, mx, my, 1, 1, layerFloor, white)
			if isGate && !open {
				v.sprite(artGate, mx, my, 1, 1, layerThing, white)
			}
		}
	}
	for _, f := range g.Flasks {
		fx, fy := between(f, f, 0)
		v.sprite(artFlask, fx, fy, .6, .6, layerThing, white)
	}
	for i, f := range g.Flies {
		fx, fy := between(f, f, 0)
		shift := float64(f.X*7+f.Y*13) / rules.Unit
		fx, fy = fx+.12*wave(now, 1.7, shift), fy+.1*wave(now, 2.3, shift+1)
		glow := .8 + .2*wave(now, 3, shift)
		fly := v.sprite(artFly, fx, fy, .7*glow+.2, .7*glow+.2, layerGlow, white)
		fly.Light, fly.Glow = 0, glow
		if i < 12 {
			v.light.Lights = append(v.light.Lights, gfx.Light{Shadows: true, Position: mgl32.Vec3{fx, fy, .5}, Color: mgl32.Vec3{.7, 1, .3}, Intensity: .12 * glow, Range: 3})
		}
	}
	if open {
		gx, gy := between(g.Gate, g.Gate, 0)
		v.light.Lights = append(v.light.Lights, gfx.Light{Shadows: true, Position: mgl32.Vec3{gx - .3, gy - .3, .6}, Color: mgl32.Vec3{.5, .75, 1}, Intensity: .7, Range: 6})
	}
	for i, s := range g.Shades {
		if i >= len(v.game.before.shades) {
			break
		}
		sx, sy := between(v.game.before.shades[i], s.At, along)
		sy += .05 * wave(now, 2.6, float64(i))
		v.sprite(artShade, sx, sy, .95, .95, layerBody, white)
		// The eyes give a shade away in the dark, but not through a wall.
		if g.Clear(s.At, g.Keeper) {
			c := color.NRGBA{190, 170, 255, 200}
			if s.Mood == rules.Hunting {
				c = color.NRGBA{255, 70, 50, 255}
			}
			v.sprite(artEyes, sx, sy, .95, .95, layerGlow, c).Light = 0
		}
	}
	body := v.sprite(artKeeper, x, y, .95, .95, layerBody, white)
	bright := float32(1)
	switch {
	case g.Down > 0:
		body.Art.Angle, bright = math.Pi/2, .25
	case !g.Lit():
		bright = .1
	case g.Oil < 10*rules.TickRate:
		bright = .55 + .25*wave(now, 23, 0)*wave(now, 7, 1) // it sputters
	}
	v.lamp += (bright - v.lamp) * min(1, float32(t.Delta.Seconds())*10)
	if g.Down == 0 && g.Lit() {
		flame := v.sprite(artFly, x+.3, y+.1, .4, .4, layerGlow, color.NRGBA{255, 190, 90, 255})
		flame.Light, flame.Glow = 0, 1.5*v.lamp
	}
	flicker := 1 + .04*wave(now, 11, 0) + .03*wave(now, 17.3, 2)
	v.light.Lights = append(v.light.Lights, gfx.Light{Shadows: true, Position: mgl32.Vec3{x + .25, y, .7}, Color: mgl32.Vec3{1, .72, .4},
		Intensity: 2.6 * v.lamp * flicker, Range: 3 + 6*v.lamp, Radius: .12})
	v.pass.Show(&v.scene, &v.light)
}

// block lets a wall stop the light, a little behind its face, so that the face
// is lit. Walls with no floor beside them have nothing to hide.
func (v *view) block(g *rules.Game, cx, cy int) {
	const face = .3
	bare := false
	for y := cy - 1; y <= cy+1; y++ {
		for x := cx - 1; x <= cx+1; x++ {
			bare = bare || !g.Wall(x, y)
		}
	}
	if !bare {
		return
	}
	in := func(x, y int) float32 {
		if g.Wall(x, y) {
			return 0
		}
		return face
	}
	x0, x1 := float32(cx)+in(cx-1, cy), float32(cx+1)-in(cx+1, cy)
	y0, y1 := float32(cy)+in(cx, cy-1), float32(cy+1)-in(cx, cy+1)
	v.light.Occluders = append(v.light.Occluders, scene2d.Polygon{Height: 1, Points: []mgl32.Vec2{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}})
}

// Shutdown gives back what load made, unless its renderer is gone already.
func (v *view) Shutdown(app *core.App) error {
	v.panel.close()
	if r, ok := app.Resource[gfx.Renderer](); !ok || v.owner == nil || r != gfx.Renderer(v.owner) {
		return nil
	}
	v.pass.Close()
	return v.owner.DestroyTexture(v.art)
}
