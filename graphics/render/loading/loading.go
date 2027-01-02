// Package loading holds a game still behind a loading screen until its scene
// can be drawn whole: the files are read, the shaders built and the light
// probes captured.
package loading

import (
	"errors"
	"image"
	"image/color"
	"image/draw"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

const (
	// SystemUpdate counts what is left. SystemShow runs after the scene is
	// drawn and calls [Config.Show].
	SystemUpdate = "loading.update"
	SystemShow   = "loading.show"

	systemDraw = "render.draw"
	quiet      = 3 // frames in a row with nothing left: one load can start another
)

// Config configures the plugin.
type Config struct {
	// Show draws the loading screen over a frame. It runs in the draw half of
	// each frame while something loads, such as with the window's DrawOverlay.
	Show func(Status) error
	// Work, if not nil, says how many steps of the game's own are left, such
	// as rooms to generate. It runs in the update half of a frame.
	Work func() int
	// Done, if not nil, runs in the update half when the game goes on.
	Done func(Status)
	// Shortest keeps the screen that long, so that it does not flash by.
	Shortest time.Duration
	// Longest ends the wait, with [Status.Late] set. 0 means a minute.
	Longest time.Duration
	// Manual does not load at the start of the app. Call [Plugin.Start].
	Manual bool
	// Logger is told about a wait that ended late and a failed Show. Nil means
	// slog.Default().
	Logger *slog.Logger
}

// Status is how far the loading is.
type Status struct {
	// Fraction goes from 0 to 1 and never back.
	Fraction float32
	// Files, Shaders, Probes and Work are what is left of each. Probes are the
	// light probes and the steps of the global illumination.
	Files, Shaders, Probes, Work int
	// Elapsed is the time since the start.
	Elapsed time.Duration
	// Late is set when the wait ended with something left.
	Late bool
}

func (s Status) left() int { return s.Files + s.Shaders + s.Probes + s.Work }

// Plugin pauses the simulation while something loads. Add it after the render
// and asset plugins.
type Plugin struct {
	core.BasePlugin
	cfg Config
	app *core.App

	mu         sync.Mutex // the draw half may run on a goroutine of its own
	on         bool
	started    time.Time
	status     Status
	done, last int  // steps that ended, and those left at the last frame
	still      int  // frames in a row with nothing left
	drawn      bool // since the start, with nothing missing
	wasPaused  bool
	failed     bool // Show, once in the log
}

// NewPlugin returns the plugin.
func NewPlugin(cfg Config) *Plugin {
	if cfg.Longest <= 0 {
		cfg.Longest = time.Minute
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	return &Plugin{cfg: cfg}
}

// ID implements [core.Plugin].
func (*Plugin) ID() string { return "loading" }

// Requires implements [core.Plugin].
func (*Plugin) Requires() []core.Capability { return []core.Capability{gfx.CapRenderer} }

// Build implements [core.Plugin].
func (p *Plugin) Build(app *core.App) error {
	p.app = app
	return errors.Join(
		app.AddSystem(core.PostUpdate, core.System{Name: SystemUpdate, Run: func(*core.SystemCtx) { p.update() }}),
		app.AddSystem(core.Render, core.System{Name: SystemShow, After: []string{systemDraw}, Run: func(*core.SystemCtx) { p.show() }}),
	)
}

// Init implements [core.Plugin].
func (p *Plugin) Init(*core.App) error {
	if !p.cfg.Manual {
		p.Start()
	}
	return nil
}

// Start pauses the simulation and shows the loading screen until the scene is
// ready. Call it from the update half of a frame, right after a change of
// level or after what the next scene needs was requested.
func (p *Plugin) Start() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.on {
		p.wasPaused = p.app.Clock().Paused()
	}
	p.app.Clock().SetPaused(true)
	p.on, p.started, p.status = true, time.Now(), Status{}
	p.done, p.last, p.still, p.drawn, p.failed = 0, 0, 0, false, false
}

// Status returns how far the loading is, and whether it is still going on.
func (p *Plugin) Status() (Status, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.status, p.on
}

func (p *Plugin) update() {
	p.mu.Lock()
	on := p.on
	p.mu.Unlock()
	if !on {
		return
	}
	files, work := 0, 0
	if reg, ok := p.app.Resource[assets.Registry](); ok {
		files = reg.Pending()
	}
	if p.cfg.Work != nil {
		work = max(p.cfg.Work(), 0)
	}
	if packets, ok := p.app.Resource[*gfx.Packets](); ok {
		packets.Invalidate() // a window that draws on change must draw
	}

	p.mu.Lock()
	s := &p.status
	s.Files, s.Work, s.Elapsed = files, work, time.Since(p.started)
	left := s.left()
	p.done += max(p.last-left, 0)
	p.last = left
	if p.done > 0 {
		// A completed load can request another during the quiet frames.
		// Only the transition to Done may report 100 percent.
		s.Fraction = max(s.Fraction, min(.99, float32(p.done)/float32(p.done+left)))
	}
	if left == 0 && p.drawn {
		p.still++
	} else {
		p.still = 0
	}
	s.Late = s.Elapsed >= p.cfg.Longest && p.still < quiet
	if !s.Late && (p.still < quiet || s.Elapsed < p.cfg.Shortest) {
		p.mu.Unlock()
		return
	}
	s.Fraction, p.on = 1, false
	p.app.Clock().SetPaused(p.wasPaused)
	end := *s
	p.mu.Unlock()
	if end.Late {
		p.cfg.Logger.Warn("loading: the game starts with something left", "after", end.Elapsed.Round(time.Millisecond),
			"files", end.Files, "shaders", end.Shaders, "probes", end.Probes, "work", end.Work)
	}
	if p.cfg.Done != nil {
		p.cfg.Done(end)
	}
}

// show asks the renderer what the frame that it just drew still missed.
func (p *Plugin) show() {
	p.mu.Lock()
	if !p.on {
		p.mu.Unlock()
		return
	}
	if r, ok := p.app.Resource[gfx.Renderer](); ok {
		st := r.Settled(0)
		p.status.Shaders, p.status.Probes = st.PendingPipelines, st.PendingProbes
		p.drawn = !st.Incomplete
	}
	s := p.status
	p.mu.Unlock()
	if p.cfg.Show == nil {
		return
	}
	if err := p.cfg.Show(s); err != nil {
		p.mu.Lock()
		told := p.failed
		p.failed = true
		p.mu.Unlock()
		if told {
			return
		}
		p.cfg.Logger.Warn("loading: the screen was not drawn", "err", err)
	}
}

// Bar is a plain loading screen: a bar on a background. Its zero value is
// white on black.
type Bar struct {
	Background, Track, Fill color.RGBA

	img    *image.RGBA
	filled int
}

// Image returns the screen for a window of width by height pixels. It returns
// the same image until the bar grows by a pixel, so that nothing is uploaded
// twice.
func (b *Bar) Image(width, height int, fraction float32) *image.RGBA {
	width, height = max(width, 1), max(height, 1)
	area := image.Rect(width/4, height*4/5, width*3/4, height*4/5+max(height/90, 2))
	filled := int(float32(area.Dx()) * min(max(fraction, 0), 1))
	if b.img != nil && b.img.Rect.Dx() == width && b.img.Rect.Dy() == height && b.filled == filled {
		return b.img
	}
	or := func(c, other color.RGBA) *image.Uniform {
		if c == (color.RGBA{}) {
			c = other
		}
		c.A = math.MaxUint8 // or the scene shows through
		return image.NewUniform(c)
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Rect, or(b.Background, color.RGBA{}), image.Point{}, draw.Src)
	draw.Draw(img, area, or(b.Track, color.RGBA{R: 60, G: 60, B: 60}), image.Point{}, draw.Src)
	area.Max.X = area.Min.X + filled
	draw.Draw(img, area, or(b.Fill, color.RGBA{R: 255, G: 255, B: 255}), image.Point{}, draw.Src)
	b.img, b.filled = img, filled
	return img
}
