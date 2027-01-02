package walk_test

import (
	"os"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/loading"
)

// TestLoadingScreen loads a whole game behind a loading screen. When it ends,
// the first picture that the player sees misses nothing.
func TestLoadingScreen(t *testing.T) {
	device := core.Plugin(null.NewPlugin(null.Config{}))
	if os.Getenv("GOD3_GFX_BACKEND") == "vulkan" {
		device = wgpu.NewPlugin(wgpu.Config{Backend: gfx.BackendVulkan})
	}
	var most int
	var end loading.Status
	screen := loading.NewPlugin(loading.Config{
		Show: func(s loading.Status) error { most = max(most, s.Shaders+s.Files+s.Probes); return nil },
		Done: func(s loading.Status) { end = s },
	})
	g := startWalk(t, device, 320, 180, screen)
	g.app.Clock().SetPaused(false)
	screen.Start()
	tick := g.app.Clock().Tick()
	for on := true; on; _, on = screen.Status() {
		if g.app.Clock().Tick() != tick {
			t.Fatal("the game ran behind the loading screen")
		}
		if err := g.app.Frame(time.Second / 60); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	r := g.app.MustResource[gfx.Renderer]()
	if s := r.Settled(0); end.Late || s.Incomplete || s.PendingPipelines != 0 || s.PendingProbes != 0 {
		t.Errorf("the loading ended with %+v and the renderer at %+v", end, s)
	}
	t.Logf("%v, at most %d things left at once", end.Elapsed, most)
	for range 3 {
		if err := g.app.Frame(time.Second / 60); err != nil {
			t.Fatal(err)
		}
	}
	if g.app.Clock().Tick() == tick {
		t.Error("the game does not go on")
	}
}
