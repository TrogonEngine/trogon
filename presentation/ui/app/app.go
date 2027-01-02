package app

import (
	"time"

	"github.com/gogpu/gpucontext"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/theme"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// App is the main entry point for the UI framework.
//
// App bridges the widget tree with the windowing system through gpucontext
// interfaces. It manages the Window, theme, and scheduler.
//
// Create an App with [New] and functional options.
type App struct {
	window    *Window
	theme     *theme.Theme
	scheduler *state.Scheduler
	pp        gpucontext.PlatformProvider
}

// Option configures an App during creation.
type Option func(*appConfig)

// appConfig holds configuration gathered from Option functions.
type appConfig struct {
	glass      bool
	wp         gpucontext.WindowProvider
	pp         gpucontext.PlatformProvider
	es         gpucontext.EventSource
	theme      *theme.Theme
	renderMode RenderMode
	clock      func() time.Time
	text       primitives.TextSettings

	scale          float32
	ignoreTextSize bool
}

// WithWindowProvider sets the window provider for the App.
//
// The WindowProvider provides window geometry (Size, ScaleFactor) and
// the ability to request redraws. When nil, the App operates in headless
// mode with a default 800x600 window at 1x scale.
func WithWindowProvider(wp gpucontext.WindowProvider) Option {
	return func(c *appConfig) {
		c.wp = wp
	}
}

// WithPlatformProvider sets the platform provider for the App.
//
// The PlatformProvider provides OS integration features such as clipboard,
// cursor management, and accessibility preferences. When nil, these
// features are unavailable. The interface follows the text size it reports;
// see [WithSystemTextSize].
func WithPlatformProvider(pp gpucontext.PlatformProvider) Option {
	return func(c *appConfig) {
		c.pp = pp
	}
}

// WithEventSource sets the event source for the App.
//
// The EventSource delivers input events (keyboard, mouse, scroll, resize,
// focus) from the host application. When nil, no events are delivered.
func WithEventSource(es gpucontext.EventSource) Option {
	return func(c *appConfig) {
		c.es = es
	}
}

// WithTheme sets the theme for the App.
//
// When nil, the default light theme is used.
func WithTheme(t *theme.Theme) Option {
	return func(c *appConfig) {
		c.theme = t
	}
}

// WithTextSettings sets how texts look at first. See [App.SetTextSettings].
func WithTextSettings(s primitives.TextSettings) Option {
	return func(c *appConfig) {
		c.text = s
	}
}

// WithComposedGlass says that the program draws the glass of the window itself,
// as it has the picture behind it. See [primitives.Panes].
func WithComposedGlass() Option {
	return func(c *appConfig) { c.glass = true }
}

// WithRenderMode sets the rendering mode for the App's window.
//
// RenderModeHostManaged (default): the host application draws the background
// before calling DrawTo. DrawTo does not call canvas.Clear and always draws
// the full widget tree.
//
// RenderModeFrameworkManaged: the framework owns the pixmap and draws the
// theme background. Enables frame skip (DrawTo returns false when idle)
// and incremental dirty-region rendering.
//
// See [RenderMode] for detailed documentation of each mode.
func WithRenderMode(mode RenderMode) Option {
	return func(c *appConfig) {
		c.renderMode = mode
	}
}

// New creates a new App with the given options.
//
// When no options are provided, the App operates in headless mode with
// default settings suitable for testing.
func New(opts ...Option) *App {
	cfg := &appConfig{scale: 1}
	for _, opt := range opts {
		opt(cfg)
	}

	t := cfg.theme
	if t == nil {
		t = theme.DefaultLight()
	}

	a := &App{
		theme: t,
		pp:    cfg.pp,
	}

	// Create scheduler that marks dirty widgets for retained-mode rendering
	// and requests a redraw.
	a.scheduler = state.NewScheduler(func(dirty []widget.Widget) {
		// Set persistent needsRedraw flag on each dirty widget.
		// This flag survives until the draw pass clears it,
		// unlike the scheduler's pending set which is cleared on flush.
		for _, w := range dirty {
			if setter, ok := w.(interface{ SetNeedsRedraw(bool) }); ok {
				setter.SetNeedsRedraw(true)
			}
		}
		if a.window != nil {
			a.window.requestRedraw()
		}
	})

	// Create the window.
	a.window = newWindow(cfg.wp, cfg.pp, a.scheduler, t, cfg.renderMode)
	if cfg.clock != nil {
		a.window.SetClock(cfg.clock)
	}
	primitives.SetTextSettings(a.window.ctx, cfg.text)
	if cfg.glass {
		primitives.ComposeGlass(a.window.ctx)
	}
	a.window.ignoreTextSize = cfg.ignoreTextSize
	a.window.scale = limit(cfg.scale, minScale, maxScale)
	a.window.updateScale()
	a.window.updateWindowSize()

	// Attach event bridge if event source is provided.
	if cfg.es != nil {
		attachEventBridge(cfg.es, a.window)
		attachIMEBridge(cfg.es, a.window)
	}
	a.window.SetIMEController(findIMEController(cfg.pp, cfg.wp, cfg.es))

	return a
}

// Window returns the App's Window.
func (a *App) Window() *Window {
	return a.window
}

// Theme returns the App's current theme.
func (a *App) Theme() *theme.Theme {
	return a.theme
}

// PlatformProvider returns the platform provider, or nil if not set.
func (a *App) PlatformProvider() gpucontext.PlatformProvider {
	return a.pp
}

// SetTheme changes the App's theme.
//
// This updates both the App and Window theme and triggers a full redraw.
func (a *App) SetTheme(t *theme.Theme) {
	if t == nil {
		return
	}
	a.theme = t
	a.window.setTheme(t)
}

// TextSettings returns how texts look.
func (a *App) TextSettings() primitives.TextSettings {
	return a.window.TextSettings()
}

// SetTextSettings changes how texts look, such as after a change in the options
// of a game. See [Window.SetTextSettings].
func (a *App) SetTextSettings(s primitives.TextSettings) {
	a.window.SetTextSettings(s)
}

// Scheduler returns the App's state scheduler.
func (a *App) Scheduler() *state.Scheduler {
	return a.scheduler
}

// SetRoot sets the root widget for the App's window.
//
// The root widget forms the top of the widget tree. It receives
// layout constraints matching the window size and is drawn to fill
// the window.
func (a *App) SetRoot(root widget.Widget) {
	a.window.SetRoot(root)
}

// Frame performs one complete frame: layout, draw, and state management.
//
// This method should be called by the host application's render loop
// (e.g., gogpu.App's draw callback).
func (a *App) Frame() {
	a.window.Frame()
}

// HandleEvent dispatches a single event to the widget tree.
//
// This method is an alternative to using an EventSource. It allows
// the host application to push events manually, with positions in units of the
// layout; see [App.Zoom]. It reports whether the UI consumed the event; see
// [Window.HandleEvent].
func (a *App) HandleEvent(e event.Event) bool {
	return a.window.HandleEvent(e)
}
