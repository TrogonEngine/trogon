// Package photo takes screenshots and gives any game a photo mode: a frozen
// simulation, a free camera and pictures without the interface.
//
//	pics := photo.NewPlugin(photo.Config{Name: "Harbor"})
//	app := core.NewApp(win, renderer, game, pics)
//
//	pics.Screenshot()                              // at any time
//	pics.Enter(photo.Options{Subject: playerPos})  // opens the photo mode
//	pics.Move(photo.Controls{Forward: 1}, delta)   // in every frame
//	pics.Leave()
//
// The camera changes only the view of the published frame packet. The world,
// its camera entity and the simulation are never written, so their state hash
// is the same before and after.
package photo

import (
	"context"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// The systems. The camera is put in place before the frame is drawn, and the
// picture is read after it.
const (
	SystemCamera  = "photo.camera"
	SystemCapture = "photo.capture"
	SystemUpdate  = "photo.update"

	systemDraw = "render.draw"
)

const (
	maxWriting = 4   // pictures on their way to the disk
	maxTries   = 120 // frames without a picture, as in a minimized window
)

// Errors of [Plugin.Enter] and [Plugin.Screenshot].
var (
	ErrNoView = errors.New("photo: no perspective view has been drawn")
	ErrBusy   = errors.New("photo: still saving the pictures before")
)

// Config configures the plugin.
type Config struct {
	// HDR10 saves a tagged PQ PNG. An SDR view reports gfx.ErrUnsupported.
	HDR10 bool
	// Name is the game's name. It begins the file names, and names the
	// folder inside the player's pictures folder.
	Name string
	// Dir is where pictures go instead. It is made when it is missing.
	Dir string
	// View is the index of the game's view in the frame packet.
	View int
	// Saved, if not nil, gets every result, on the frame's goroutine.
	Saved func(Result)
	// Logger receives failures when Saved is nil. Nil means slog.Default().
	Logger *slog.Logger
}

// Result is a finished screenshot.
type Result struct {
	Path string // of the PNG file
	Err  error
}

// Plugin is the photo mode. Call its methods from the update half of a frame.
type Plugin struct {
	core.BasePlugin
	cfg     Config
	app     *core.App
	tasks   *core.TaskGroup
	packets *gfx.Packets

	mu      sync.Mutex // the draw half may run on a goroutine of its own
	cam     *camera    // nil outside the photo mode
	showUI  bool
	given   gfx.View // the game's view in the packet numbered packet
	packet  uint64   // 0 when no packet is changed
	cut     bool     // the next picture is from another place
	want    *shot
	writing int
	done    []Result

	wasPaused bool
	accepted  core.SourceMask
	draining  bool // the first tick after the photo mode has yet to run
}

type shot struct {
	hideUI bool
	tries  int
}

// NewPlugin returns the plugin.
func NewPlugin(cfg Config) *Plugin {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	return &Plugin{cfg: cfg}
}

// ID implements [core.Plugin].
func (*Plugin) ID() string { return "photo" }

// Requires implements [core.Plugin].
func (*Plugin) Requires() []core.Capability { return []core.Capability{gfx.CapRenderer} }

// Build implements [core.Plugin].
func (p *Plugin) Build(app *core.App) error {
	p.app = app
	if p.cfg.View < 0 {
		return errors.New("photo: Config.View is negative")
	}
	// No system declares what it touches, so each runs alone, and the game
	// need not order its own systems around them.
	return errors.Join(
		app.AddSystem(core.PostUpdate, core.System{Name: SystemUpdate, Run: p.update}),
		app.AddSystem(core.Render, core.System{Name: SystemCamera, Before: []string{systemDraw}, Run: func(*core.SystemCtx) { p.place() }}),
		app.AddSystem(core.Render, core.System{Name: SystemCapture, After: []string{systemDraw}, Run: func(*core.SystemCtx) { p.capture() }}),
	)
}

// Init implements [core.Plugin].
func (p *Plugin) Init(app *core.App) error {
	var ok bool
	if p.packets, ok = app.Resource[*gfx.Packets](); !ok {
		return errors.New("photo: no *gfx.Packets resource; add the render plugin")
	}
	var err error
	p.tasks, err = app.NewTaskGroup("photo", nil)
	return err
}

// Active reports whether the photo mode is on.
func (p *Plugin) Active() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cam != nil
}

// Enter pauses the simulation and gives the view to the player. The view
// starts as the game's. The interface is hidden; see [Plugin.ShowUI].
//
// What the player presses in the photo mode does not reach the simulation,
// not even after it. Read the controls from the window, not from the input
// snapshot, which stands still like the rest.
func (p *Plugin) Enter(o Options) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cam != nil {
		return nil
	}
	front, ok := p.packets.Front()
	if !ok || p.cfg.View >= len(front.Views) {
		return ErrNoView
	}
	view := front.Views[p.cfg.View]
	if p.packet == p.packets.Published() {
		view = p.given
	}
	cam, err := newCamera(&view, o)
	if err != nil {
		return err
	}
	clock, in := p.app.Clock(), p.app.Input()
	p.wasPaused = clock.Paused()
	clock.SetPaused(true)
	if !p.draining {
		p.accepted = in.Accepted()
	}
	in.SetAccepted(0)
	p.cam, p.showUI, p.draining = cam, false, false
	p.packets.Invalidate()
	return nil
}

// Leave gives the view back to the game, and resumes the simulation unless
// it was paused before.
func (p *Plugin) Leave() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cam == nil {
		return
	}
	p.cam, p.draining, p.cut = nil, true, true
	p.app.Clock().SetPaused(p.wasPaused)
	p.packets.Invalidate()
}

// ShowUI shows the interface in the photo mode, such as a panel with its
// controls. Pictures are always without it.
func (p *Plugin) ShowUI(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.showUI = on
	p.packets.Invalidate()
}

// Screenshot saves the next frame as a PNG file: what the player sees, and in
// the photo mode without the interface. [Config.Saved] gets the result some
// frames later. The colours are the game's own when the window shows them
// through a colour vision filter.
func (p *Plugin) Screenshot() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.want != nil || p.writing >= maxWriting {
		return ErrBusy
	}
	p.want = &shot{hideUI: p.cam != nil}
	p.packets.Invalidate()
	return nil
}

func (p *Plugin) update(ctx *core.SystemCtx) {
	p.mu.Lock()
	if p.draining && ctx.Time().Ticks > 0 {
		// That tick threw away what was pressed in the photo mode.
		p.draining = false
		p.app.Input().SetAccepted(p.accepted)
	}
	done := p.done
	p.done = nil
	if p.want != nil {
		p.packets.Invalidate() // a window that draws on change must draw
	}
	p.mu.Unlock()
	for _, r := range done {
		if p.cfg.Saved != nil {
			p.cfg.Saved(r)
		} else if r.Err != nil {
			p.cfg.Logger.Warn("photo: the picture was not saved", "err", r.Err)
		}
	}
}

// place changes the view of the packet that is about to be drawn, or gives it
// back as it was.
func (p *Plugin) place() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if r, ok := p.capturer(); ok {
		r.HideUI(p.cam != nil && !p.showUI || p.want != nil && p.want.hideUI)
		r.KeepViews(p.want != nil)
	}
	front, ok := p.packets.Front()
	if !ok || p.cfg.View >= len(front.Views) {
		return
	}
	view := &front.Views[p.cfg.View]
	if n := p.packets.Published(); p.packet == n {
		*view = p.given
	} else {
		p.given, p.packet = *view, n
	}
	switch {
	case p.cam != nil:
		p.cam.apply(view)
	case p.cut:
		view.Lens.Cut = true // no motion blur from the camera's jump
	default:
		p.packet = 0
	}
	p.cut = false
}

// capture reads the picture that was just drawn.
func (p *Plugin) capture() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.want == nil {
		return
	}
	p.packets.Invalidate() // to try again, or to show the interface again
	img, err := p.read()
	if err != nil {
		if p.want.tries++; p.want.tries < maxTries {
			return
		}
		p.want, p.done = nil, append(p.done, Result{Err: err})
		return
	}
	p.want = nil
	p.writing++
	at := time.Now()
	if err := p.tasks.Go("save", func(context.Context) error {
		path, err := p.save(img, at)
		p.mu.Lock()
		defer p.mu.Unlock()
		p.writing--
		p.done = append(p.done, Result{path, err})
		return nil
	}); err != nil {
		p.writing--
		p.done = append(p.done, Result{Err: err})
	}
}

func (p *Plugin) read() (image.Image, error) {
	r, ok := p.app.Resource[gfx.Renderer]()
	front, drawn := p.packets.Front()
	if !ok || !drawn || p.cfg.View >= len(front.Views) {
		return nil, ErrNoView
	}
	v := &front.Views[p.cfg.View]
	w, h := v.Width, v.Height
	if v.Target == gfx.TargetSurface {
		s, ok := r.(gfx.ViewCapturer)
		if !ok {
			return nil, fmt.Errorf("photo: the renderer cannot read the window: %w", gfx.ErrUnsupported)
		}
		w, h = s.ViewSize(p.cfg.View)
	}
	if p.cfg.HDR10 {
		reader, ok := r.(interface {
			ReadHDR10Image(int) (image.Image, error)
		})
		if !ok {
			return nil, gfx.ErrUnsupported
		}
		return reader.ReadHDR10Image(p.cfg.View)
	}
	img := image.NewNRGBA(image.Rect(0, 0, int(w), int(h)))
	if err := r.ReadView(p.cfg.View, img.Pix); err != nil {
		return nil, err
	}
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	return img, nil
}

func (p *Plugin) capturer() (gfx.ViewCapturer, bool) {
	r, _ := p.app.Resource[gfx.Renderer]()
	c, ok := r.(gfx.ViewCapturer)
	return c, ok
}

func (p *Plugin) save(img image.Image, at time.Time) (string, error) {
	dir := p.cfg.Dir
	if dir == "" {
		pictures, err := core.PicturesDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(pictures, safeName(p.cfg.Name))
	}
	return writePicture(dir, p.cfg.Name, at, img)
}
