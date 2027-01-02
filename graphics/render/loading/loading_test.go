package loading

import (
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

type files struct {
	assets.Registry
	left int
}

func (f *files) Pending() int { return f.left }

type renderer struct {
	gfx.Renderer
	gfx.Settle
}

func (r *renderer) Settled(uint64) gfx.Settle { return r.Settle }

// game counts its ticks while the plugin under test loads.
type game struct {
	core.BasePlugin
	files    files
	renderer renderer
	ticks    int
}

func (*game) ID() string                  { return "game" }
func (*game) Provides() []core.Capability { return []core.Capability{gfx.CapRenderer} }
func (g *game) Build(app *core.App) error {
	app.SetResource[assets.Registry](&g.files)
	app.SetResource[gfx.Renderer](&g.renderer)
	return errors.Join(
		app.AddSystem(core.FixedUpdate, core.System{Name: "game.tick", Run: func(*core.SystemCtx) { g.ticks++ }}),
		app.AddSystem(core.Render, core.System{Name: systemDraw, Run: func(*core.SystemCtx) {}}),
	)
}

func start(t *testing.T, g *game, cfg Config) (*Plugin, func(n int)) {
	t.Helper()
	cfg.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	p := NewPlugin(cfg)
	app := core.NewApp(g, p)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	return p, func(n int) {
		t.Helper()
		for range n {
			if err := errors.Join(app.FrameUpdate(time.Second/60), app.FrameDraw()); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestHoldsGameUntilReady(t *testing.T) {
	g := &game{files: files{left: 4}, renderer: renderer{Settle: gfx.Settle{Incomplete: true}}}
	work, ends, shown := 2, 0, []Status{}
	p, frames := start(t, g, Config{
		Work: func() int { return work },
		Show: func(s Status) error { shown = append(shown, s); return nil },
		Done: func(s Status) {
			if ends++; s.Fraction != 1 || s.Late {
				t.Errorf("it ended with %+v", s)
			}
		},
	})
	frames(2)
	g.files.left = 1
	frames(1)
	g.renderer.PendingPipelines = 9 // the files need shaders: more is left than before
	frames(2)
	g.files.left, work = 0, 0
	frames(5)
	g.renderer.PendingPipelines = 0
	frames(5) // nothing is left, but the last frame was not whole
	if s, on := p.Status(); !on || g.ticks != 0 || ends != 0 || s.Fraction >= 1 {
		t.Fatalf("after %d ticks the status is %+v, %v", g.ticks, s, on)
	}
	g.renderer.Incomplete = false
	frames(10)
	if _, on := p.Status(); on || ends != 1 || g.ticks == 0 {
		t.Fatalf("still loading: %v, %d ends, %d ticks", on, ends, g.ticks)
	}
	if n := len(shown); n < 10 {
		t.Fatalf("the screen was shown %d times", n)
	}
	for i, s := range shown[1:] {
		if s.Fraction < shown[i].Fraction {
			t.Errorf("the bar went back from %g to %g", shown[i].Fraction, s.Fraction)
		}
	}
	if s := shown[2]; s.Files != 4 && s.Files != 1 || s.Work != 2 {
		t.Errorf("a status in the middle is %+v", s)
	}

	ticks := g.ticks
	g.files.left = 1
	p.Start()
	frames(5)
	if g.ticks != ticks {
		t.Error("a second loading did not hold the game")
	}
	g.files.left = 0
	frames(10)
	if g.ticks == ticks || ends != 2 {
		t.Error("the game did not go on after the second loading")
	}
}

func TestKeepsPause(t *testing.T) {
	g := &game{}
	p, frames := start(t, g, Config{Manual: true})
	frames(5)
	if g.ticks == 0 {
		t.Fatal("a manual plugin held the game at the start")
	}
	p.app.Clock().SetPaused(true)
	ticks := g.ticks
	p.Start()
	frames(10)
	if _, on := p.Status(); on || !p.app.Clock().Paused() || g.ticks != ticks {
		t.Error("the game was paused before, and runs after the loading")
	}
}

func TestEndsLate(t *testing.T) {
	g := &game{files: files{left: 1}}
	var end Status
	_, frames := start(t, g, Config{Longest: 20 * time.Millisecond, Done: func(s Status) { end = s }})
	frames(2)
	time.Sleep(25 * time.Millisecond)
	frames(3)
	if !end.Late || end.Files != 1 || g.ticks == 0 {
		t.Errorf("a file that never comes: %+v, %d ticks", end, g.ticks)
	}
}

func TestShortest(t *testing.T) {
	g := &game{}
	p, frames := start(t, g, Config{Shortest: 40 * time.Millisecond})
	frames(8)
	if _, on := p.Status(); !on {
		t.Error("the screen flashed by")
	}
	time.Sleep(45 * time.Millisecond)
	frames(4)
	if _, on := p.Status(); on {
		t.Error("the screen stayed")
	}
}

func TestBar(t *testing.T) {
	var b Bar
	half := b.Image(400, 100, .5)
	if at := half.RGBAAt(150, 80); at.R != 255 {
		t.Errorf("the filled half is %v", at)
	}
	if at := half.RGBAAt(250, 80); at.R != 60 {
		t.Errorf("the empty half is %v", at)
	}
	if at := half.RGBAAt(5, 5); at.R != 0 || at.A != 255 {
		t.Errorf("the background is %v", at)
	}
	if b.Image(400, 100, .501) != half {
		t.Error("the same bar was drawn again")
	}
	if b.Image(400, 100, .6) == half || b.Image(200, 100, .6).Rect.Dx() != 200 {
		t.Error("the bar did not follow its fraction or the window")
	}
}

func TestPipelinesReturnDuringQuietFrames(t *testing.T) {
	g := &game{}
	var last float32
	var done []Status
	_, frames := start(t, g, Config{
		Show: func(s Status) error {
			t.Logf("pending %d, fraction %g", s.Shaders, s.Fraction)
			if s.Fraction >= 1 || s.Fraction < last {
				t.Errorf("still waiting: %g after %g", s.Fraction, last)
			}
			last = s.Fraction
			return nil
		},
		Done: func(s Status) { done = append(done, s) },
	})
	for _, pending := range []int{1, 0, 1, 0} {
		g.renderer.PendingPipelines = pending
		frames(1)
	}
	frames(quiet)
	if len(done) != 1 || done[0].Fraction != 1 || done[0].Late || last <= 0 {
		t.Fatal(last, done)
	}
}
