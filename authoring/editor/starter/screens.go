package starter

import (
	"image"
	"image/draw"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/gameui"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/window"
	"github.com/trogonengine/trogon/presentation/ui/screen"
)

// The screens of the project stand over the scene. The startup screen of the
// project settings opens first, hud.screen beside it is always there, and
// Escape opens pause.screen.

const hudScreen = "hud"

// openScreens finds the screens of the project. One without screens has none.
func (g *game) openScreens(a *core.App, startup string) error {
	files := os.DirFS(g.root)
	folder := "screens"
	if startup != "" {
		folder = path.Dir(startup)
	}
	names, err := fs.Glob(files, path.Join(folder, "*"+screen.Ext))
	if err != nil || len(names) == 0 {
		return err
	}
	scenes, _, err := project.SceneFiles(g.root)
	if err != nil {
		return err
	}
	u, err := gameui.New(gameui.Config{Files: files, Folder: folder, Scenes: scenes, Quit: a.RequestQuit, StartScene: func(name string) {
		if name == "" {
			name = g.first
		}
		generation := g.generation
		a.Post(func() {
			if g.generation != generation {
				return
			}
			if err := g.change(a, name); err != nil {
				slog.Error("the scene does not start", "scene", name, "error", err)
			}
		})
	}})
	if err != nil {
		return err
	}
	g.ui = u
	if _, err := fs.Stat(files, path.Join(folder, hudScreen+screen.Ext)); err == nil {
		if err := u.Show(hudScreen); err != nil {
			return err
		}
	}
	if name := gameui.ScreenName(startup); startup != "" && name != hudScreen && (g.checkpoint == nil || g.checkpoint.resume == nil) {
		return u.Open(name)
	}
	return nil
}

// covered reports whether a screen has the input, and not the player.
func (g *game) covered() bool { return g.ui != nil && g.ui.Top() != "" }

// Only a full, opaque menu can stand on its own before the scene exists.
// Leave stale set so the first normal frame still draws the scene and UI.
func (g *game) startupScreen(w, h int) *image.RGBA {
	if !g.covered() || w <= 0 || h <= 0 {
		return nil
	}
	g.over.update(g.ui, w, h)
	if g.over.img == nil || !g.over.img.Opaque() {
		return nil
	}
	g.over.damage = image.Rectangle{} // the window takes the whole image
	return g.over.img
}

// collect keeps the events of a tick for the screens. A frame can run several
// ticks or none, while the snapshot only has the events of the last one.
func (g *game) collect(ctx *core.SystemCtx) {
	if g.ui != nil {
		g.events = append(g.events, ctx.MustResource[*core.InputSnapshot]().Events()...)
	}
}

func (g *game) input(ctx *core.SystemCtx) {
	if g.monitor != nil || g.diagnose {
		if p := g.probe; g.win != nil && p != nil && (p.status != "first_image" || p.complete || g.generation != 0) {
			packets, _ := ctx.Resource[*gfx.Packets]()
			g.recordStartup(g.win.Stats(), packets)
		}
		now := time.Now()
		if g.monitor != nil && g.monitor.Frame(now) {
			g.refreshDiagnosis()
			g.monitor.Publish(g.liveHost.Sessions())
		} else if g.monitor == nil && now.Sub(g.lastDiagnosis) >= time.Second {
			g.lastDiagnosis = now
			g.refreshDiagnosis()
		}
	}
	if g.ui == nil {
		return
	}
	for _, ev := range g.events {
		g.ui.Input(ev)
	}
	g.events = g.events[:0]
	now := time.Now()
	if !g.last.IsZero() {
		g.ui.Step(now.Sub(g.last))
	}
	g.last = now
	if g.covered() && g.walk.lock && g.lock != nil {
		g.walk.lock = false
		g.lock(false) // the pointer is for the buttons
	}
}

// change goes to another scene, between two frames.
func (g *game) change(a *core.App, name string) error {
	s, err := project.ReadSaved(a, g.root, name)
	if err != nil {
		return err
	}
	digest, err := g.sourceDigest(name, s.AnimationNames())
	if err != nil {
		return err
	}
	if old := g.world; old != nil {
		g.clearTiming()
		g.generation++
		g.world = nil
		if err := a.DestroyWorld(old); err != nil {
			return err
		}
	}
	w, err := s.Play(a)
	if err != nil {
		return err
	}
	g.world, g.scene, g.walk.set, g.sceneDigest = w, name, false, digest
	g.beginDiagnosis()
	if g.view != nil {
		g.view.SetWorld(project.PlayWorld(s.GUID))
	}
	return nil
}

// overlay is the picture of the screens for the window.
type overlay struct {
	img    *image.RGBA     // nil without screens
	damage image.Rectangle // what the window does not have yet
	stale  bool            // the window shows an older picture
}

// update draws the screens at the size of the window.
func (o *overlay) update(u *gameui.UI, w, h int) {
	u.Resize(w, h)
	img, changed := u.Image()
	if img != o.img {
		o.img, o.damage = img, image.Rectangle{} // the window takes all of a new picture
	}
	o.damage = o.damage.Union(u.Damage())
	o.stale = o.stale || changed
}

// screensChanged reports whether the window needs a frame for the screens,
// also while the scene stands still.
func (g *game) screensChanged() bool {
	w, h := g.win.FramebufferSize()
	if g.ui == nil || w < 1 || h < 1 {
		return false
	}
	g.over.update(g.ui, w, h)
	return g.over.stale
}

// addOverlay draws the screens over the scene in the game's own window.
func (g *game) addOverlay(a *core.App, win *window.Plugin) error {
	return a.AddSystem(core.Render, core.System{Name: "starter.screens", After: []string{render.SystemDraw}, WritesRes: core.Types(core.T[gfx.Renderer]()), Run: func(ctx *core.SystemCtx) {
		if p := g.probe; p != nil && g.generation == 0 {
			// Check on the render thread. Pending background work need
			// not prevent this frame from including every requested draw.
			r, _ := ctx.Resource[gfx.Renderer]()
			if renderer, ok := r.(*render.Renderer); ok {
				p.complete = renderer.SurfaceFrameComplete()
			}
		}
		if g.ui == nil {
			return
		}
		w, h := win.FramebufferSize()
		if w < 1 || h < 1 {
			return
		}
		g.over.update(g.ui, w, h)
		img, damage := g.over.img, g.over.damage
		g.over.damage, g.over.stale = image.Rectangle{}, false
		if img == nil {
			return
		}
		if err := win.DrawOverlayRegion(img, damage); err != nil {
			slog.Error("the screens cannot be drawn", "error", err)
		}
	}})
}

// paintScreens puts the screens on a picture for Studio.
func (g *game) paintScreens(img *image.RGBA) {
	if g.ui == nil {
		return
	}
	g.ui.Resize(img.Rect.Dx(), img.Rect.Dy())
	if over, _ := g.ui.Image(); over != nil {
		draw.Draw(img, img.Rect, over, image.Point{}, draw.Over)
	}
}
