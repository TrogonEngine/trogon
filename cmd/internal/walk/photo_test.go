package walk_test

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/media/photo"
)

// TestPhotoMode visits the photo mode of a whole game, with its physics. With
// GOD3_CAPTURE_DIR it draws on Vulkan and keeps the pictures there.
func TestPhotoMode(t *testing.T) {
	dir, device, settle := t.TempDir(), core.Plugin(null.NewPlugin(null.Config{})), time.Duration(0)
	if keep := os.Getenv("GOD3_CAPTURE_DIR"); keep != "" {
		dir, device, settle = keep, wgpu.NewPlugin(wgpu.Config{Backend: gfx.BackendVulkan}), 5*time.Second
	}
	var got []photo.Result
	pics := photo.NewPlugin(photo.Config{Name: "Walk", Dir: dir, Saved: func(r photo.Result) { got = append(got, r) }})
	g := startWalk(t, device, 640, 360, pics)
	g.key(platform.KeyW, true)
	g.tick(30)

	frame := func() {
		t.Helper()
		if err := g.app.Frame(time.Second / 60); err != nil {
			t.Fatal(err)
		}
	}
	shoot := func() {
		t.Helper()
		for end := time.Now().Add(settle); time.Now().Before(end); { // pipelines
			frame()
		}
		if err := pics.Screenshot(); err != nil {
			t.Fatal(err)
		}
		n := len(got)
		for end := time.Now().Add(20 * time.Second); len(got) == n && time.Now().Before(end); time.Sleep(time.Millisecond) {
			frame()
		}
		if len(got) == n || got[n].Err != nil {
			t.Fatalf("no picture: %+v", got)
		}
	}
	view := func() gfx.View {
		pk, _ := g.app.MustResource[*gfx.Packets]().Front()
		return pk.Views[0]
	}
	shoot()
	hash, tick, before := g.w.StateHash(), g.app.Clock().Tick(), view()

	subject := g.pos()
	subject[1]++
	if err := pics.Enter(photo.Options{Subject: &subject, MaxDistance: 7, Space: g.sp, Layers: physics.AllLayers &^ 2}); err != nil {
		t.Fatal(err)
	}
	fly := func(n int, c photo.Controls) {
		t.Helper()
		for range n {
			pics.Move(c, time.Second/60)
			frame()
			at := view().View.Inv().Col(3).Vec3()
			if at[1] < .19 {
				t.Fatalf("the camera is at %v, in the floor", at)
			}
			if d := at.Sub(subject).Len(); d > 7.01 {
				t.Fatalf("the camera is %g m away", d)
			}
		}
	}
	fly(60, photo.Controls{Forward: 1}) // away from the edge of the floor
	fly(240, photo.Controls{Up: -1})
	if y := view().View.Inv().At(1, 3); y > .25 {
		t.Errorf("the camera stopped %g m above the floor", y)
	}
	fly(30, photo.Controls{Up: 1, Forward: -.5})
	fly(100, photo.Controls{Right: 1, Yaw: -.013, Pitch: .001})
	pics.Set(photo.Settings{Speed: 3, FOV: .7, Roll: .1, FStop: .3, FocusDistance: 4})
	shoot()
	fly(300, photo.Controls{Forward: 1, Right: -1, Yaw: .01, Roll: .001})
	if view().View == before.View {
		t.Error("the camera did not move")
	}
	pics.Leave()
	if h := g.w.StateHash(); h != hash || g.app.Clock().Tick() != tick {
		t.Errorf("the state is %x at tick %d, was %x at %d", h, g.app.Clock().Tick(), hash, tick)
	}
	frame()
	frame()
	if view() != before {
		t.Errorf("the view is\n%+v, was\n%+v", view(), before)
	}
	for _, r := range got {
		f, err := os.Open(r.Path)
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := png.DecodeConfig(f)
		if err = errors.Join(err, f.Close()); err != nil || cfg.Width != 640 || cfg.Height != 360 || filepath.Dir(r.Path) != dir {
			t.Errorf("%s is %d by %d: %v", r.Path, cfg.Width, cfg.Height, err)
		}
	}
}
