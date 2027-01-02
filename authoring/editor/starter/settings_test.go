package starter

import (
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/gameui"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/module"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/diagnostics"
	"github.com/trogonengine/trogon/graphics/render"
)

// The game draws with the graphics settings of its project.
func TestProjectGraphics(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("set GOD3_GFX_BACKEND=vulkan")
	}
	root := filepath.Join(t.TempDir(), "game")
	if err := project.CreateFrom(root, "Game", "first-person"); err != nil {
		t.Fatal(err)
	}
	guid, err := project.SceneGUID(root, project.FirstScene)
	if err != nil {
		t.Fatal(err)
	}
	src, err := openFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	defer src.close()
	s := project.DefaultSettings()
	s.Rendering.AntiAliasing, s.Rendering.ShadowSize = "fxaa", 1024
	s.Modules = module.Values{"render.gi": json.RawMessage(`{"enabled":true,"bounces":2}`)}
	g, a, err := compose(root, project.FirstScene, guid, s, src, true, withDiagnostics(nil, 60, false, diagnostics.Config{}))
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Shutdown(); err != nil {
			t.Error(err)
		}
	}()
	img := image.NewRGBA(image.Rect(0, 0, 320, 200))
	drawn := func() bool {
		for i := 0; i < len(img.Pix); i += 4 {
			if [3]byte(img.Pix[i:]) != [3]byte(img.Pix) {
				return true
			}
		}
		return false
	}
	for end := time.Now().Add(time.Minute); !drawn(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the picture has one color")
		}
		if err := a.Frame(time.Second / 60); err != nil {
			t.Fatal(err)
		}
		if err := g.picture(a, img); err != nil {
			t.Fatal(err)
		}
	}
	r := a.MustResource[gfx.Renderer]().(*render.Renderer)
	// One update closes the frame that produced the first scene picture.
	if err := a.Frame(time.Second / 60); err != nil {
		t.Fatal(err)
	}
	stats := g.performance.Stats()
	if d := stats.Diagnosis; d.Frames == 0 || d.Scene != g.scene || d.VRAM != stats.Render.Memory.Total {
		t.Fatalf("wrong engine diagnosis: %+v", d)
	}
	if gi := r.DynamicGI(); r.AntiAliasing() != render.AAFXAA || !gi.Enabled || gi.Bounces != 2 {
		t.Fatal(r.AntiAliasing(), gi)
	}
}

func TestStartupScreenNeedsAnOpaqueMenu(t *testing.T) {
	root := filepath.Join(t.TempDir(), "game")
	if err := project.CreateFrom(root, "Game", "menu"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "screens", "partial.screen"), []byte(`Text { text: "Hello" }`), 0o644); err != nil {
		t.Fatal(err)
	}
	u, err := gameui.New(gameui.Config{Files: os.DirFS(root), Folder: "screens"})
	if err != nil {
		t.Fatal(err)
	}
	g := &game{ui: u}
	if err := u.Show("partial"); err != nil {
		t.Fatal(err)
	}
	if g.startupScreen(640, 360) != nil {
		t.Fatal("presented a HUD alone")
	}
	if err := u.Open("partial"); err != nil {
		t.Fatal(err)
	}
	if g.startupScreen(640, 360) != nil || g.over.img == nil || !g.over.stale {
		t.Fatal("a transparent menu must wait for the scene")
	}
	u.CloseAll()
	if err := u.Open("menu"); err != nil {
		t.Fatal(err)
	}
	if g.startupScreen(0, 0) != nil {
		t.Fatal("presented a minimized window")
	}
	img := g.startupScreen(640, 360)
	if img == nil || !img.Opaque() || !g.over.stale || !g.over.damage.Empty() {
		t.Fatal("expected the full menu without consuming the next frame")
	}
	g.over.update(u, 640, 360)
	if g.over.img != img || !g.over.damage.Empty() {
		t.Fatal("unchanged menu needs a second upload", g.over.damage)
	}
	u.Focus("options")
	g.over.update(u, 640, 360)
	if g.over.damage.Empty() {
		t.Fatal("lost the first focus change")
	}
	g.over.update(u, 320, 240)
	if g.over.img.Bounds() != image.Rect(0, 0, 320, 240) {
		t.Fatal("stale startup size")
	}
}

// A window that draws only what changes still shows each change of the
// screens, once.
func TestScreensAskForFrames(t *testing.T) {
	root := filepath.Join(t.TempDir(), "game")
	if err := project.CreateFrom(root, "Game", "menu"); err != nil {
		t.Fatal(err)
	}
	u, err := gameui.New(gameui.Config{Files: os.DirFS(root), Folder: "screens"})
	if err != nil {
		t.Fatal(err)
	}
	var o overlay
	settle := func() {
		for range 10 {
			o.update(u, 640, 360)
		}
		o.stale, o.damage = false, image.Rectangle{}
		if o.update(u, 640, 360); o.stale || !o.damage.Empty() {
			t.Fatal("nothing changed", o.damage)
		}
	}
	if err := u.Open("menu"); err != nil {
		t.Fatal(err)
	}
	if o.update(u, 640, 360); !o.stale || o.img == nil {
		t.Fatal("the menu needs a frame")
	}
	settle()
	u.Input(core.InputEvent{Kind: core.InputPointer, X: 1, Y: 1})
	u.Focus("options")
	o.update(u, 640, 360)
	o.update(u, 640, 360) // a frame that was not drawn keeps what is to do
	if !o.stale || o.damage.Empty() || !o.damage.In(o.img.Rect) {
		t.Fatal("the focus needs a frame", o.stale, o.damage)
	}
	settle()
	u.CloseAll()
	if o.update(u, 640, 360); !o.stale || o.img != nil {
		t.Fatal("the window must take the menu away")
	}
}
