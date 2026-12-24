package studio

import (
	"errors"
	"fmt"
	"image"
	"io/fs"
	"os"
	"path/filepath"
	"testing/fstest"
	"time"

	"github.com/gogpu/gpucontext"
	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/platform"
	"github.com/trogonengine/editor/document"
	"github.com/trogonengine/editor/uiscreen"
	"github.com/trogonengine/editor/uiscreen/desk"
	"github.com/trogonengine/ui/app"
	"github.com/trogonengine/ui/event"
	"github.com/trogonengine/ui/geometry"
	"github.com/trogonengine/ui/offscreen"
	"github.com/trogonengine/ui/screen"
	"github.com/trogonengine/ui/screen/game"
	theme "github.com/trogonengine/ui/style/studio"
	"github.com/trogonengine/ui/theme/material3"
	"github.com/trogonengine/ui/widget"
)

// ScreenPlay connects one running screen to a game. All callbacks run on
// Studio's UI thread. Use isolated game state and expose only actions that
// are safe for the project's screen files to invoke.
type ScreenPlay struct {
	// Data uses the same bindings as ui/screen/game. Missing names fail
	// validation. Text defaults to the currently selected Studio locale.
	Data screen.Data
	// Update optionally steps the game and publishes new signal values.
	// Studio calls it while the screen is active. Errors end the session.
	Update func(now time.Time) error
	// Close optionally releases the game's resources. Studio calls it once
	// per returned session, including on startup failure and shutdown.
	Close func() error
}

func (p *ScreenPlay) close() error {
	if p != nil && p.Close != nil {
		return p.Close()
	}
	return nil
}

// The screen view (U) of a screen of package ui/screen: the layout of any
// program. Package ui/screen/designer has the whole editor as a widget, and
// this file gives it a place in Studio's window, its input and the project
// journal. F5 shows the screen itself, with working controls.
type design struct {
	s      *uiscreen.Session
	files  []string
	names  map[string]int
	on     bool
	editor *surface
	live   *surface // the running screen, during Play
	start  func(string) (*ScreenPlay, error)
	game   *ScreenPlay

	button bool // the left button is down
	mods   event.Modifiers
	held   platform.Key // repeats after a while
	repeat time.Time
	edited time.Time // when the last input came, for the journal
	dirty  bool      // whether the title shows unsaved changes

	locales []uiscreen.Locale
	locale  int // the one that shows

	desk *desk.Desk // the widgets of editor
	clip []string   // copied widgets, for every screen
}

// surface is a window of widgets in a part of Studio's window.
type surface struct {
	*offscreen.Window
	at      image.Rectangle // where it is in Studio, in its points
	scale   float64         // size of its points in those
	version int             // counts the pictures drawn
}

func newSurface(root widget.Widget, pp gpucontext.PlatformProvider, look *material3.Theme) *surface {
	s := &surface{Window: offscreen.NewWindow(root, app.WithPlatformProvider(pp), app.WithTheme(look.AsTheme()))}
	s.Background = s.App.Window().ThemeBackground()
	return s
}

// place puts a window of the given size into a part of Studio, where a point
// has the given number of pixels.
func (s *surface) place(size image.Point, at image.Rectangle, pixels float64) {
	s.at, s.scale = at, float64(at.Dx())/float64(max(1, size.X))
	s.Resize(size.X, size.Y, s.scale*pixels)
}

// draw paints the widgets into Studio's overlay and returns where.
func (s *surface) draw(p painter) image.Rectangle {
	img, changed := s.Draw()
	if changed {
		s.version++
	}
	at := p.px(s.at)
	p.dst.image(at, img, s.version)
	return at
}

// point converts a point of Studio to one of the widgets.
func (s *surface) point(pt image.Point) geometry.Point {
	k := float32(s.scale)
	return geometry.Pt(float32(pt.X-s.at.Min.X)/k, float32(pt.Y-s.at.Min.Y)/k)
}

// host gives widgets the clipboard and the cursor of Studio's window.
type host struct {
	gpucontext.NullPlatformProvider
	e *studio
}

func (h host) ClipboardRead() (string, error) {
	if h.e.win == nil {
		return "", nil
	}
	return h.e.win.ClipboardRead()
}

func (h host) ClipboardWrite(text string) error {
	if h.e.win == nil {
		return nil
	}
	return h.e.win.ClipboardWrite(text)
}

func (h host) SetCursor(c gpucontext.CursorShape) {
	if h.e.win == nil {
		return
	}
	if w, ok := h.e.win.Host().(interface{ SetCursor(gpucontext.CursorShape) }); ok {
		w.SetCursor(c)
	}
}

// studioTheme has Studio's colors.
func studioTheme() *material3.Theme {
	t := material3.NewDark(widget.Hex(theme.Jade))
	c := &t.Colors
	c.Primary, c.OnPrimary = widget.Hex(theme.Jade), widget.Hex(theme.Coal)
	c.Background, c.Surface, c.SurfaceVariant = widget.Hex(theme.Edge), widget.Hex(theme.Rail), widget.Hex(theme.Steel)
	c.SurfaceContainer, c.SurfaceContainerHigh, c.SurfaceContainerHighest = widget.Hex(theme.Coal), widget.Hex(theme.Steel), widget.Hex(theme.Raised)
	c.OnBackground, c.OnSurface, c.OnSurfaceVariant = widget.Hex(theme.Bright), widget.Hex(theme.Bright), widget.Hex(theme.Quiet)
	c.Outline, c.OutlineVariant = widget.Hex(theme.Bevel), widget.Hex(theme.Seam)
	return t
}

// openScreen opens -screen.
func (e *studio) openScreen(a *core.App) error {
	if e.screenPath == "" {
		return nil
	}
	d := &e.design
	var err error
	if d.locales, err = uiscreen.Locales(os.DirFS(filepath.Join(e.root, uiscreen.LocaleDir))); err != nil {
		return err
	}
	if e.shared != nil {
		for i, l := range d.locales {
			if l.Name == e.shared.Values.Startup.Locale {
				d.locale = i
			}
		}
	}
	d.s, err = e.loadScreen(a, e.screenPath)
	return err
}

func (e *studio) loadScreen(a *core.App, name string) (*uiscreen.Session, error) {
	d := &e.design
	options := screen.Options{Look: game.Look(), Files: game.Files(os.DirFS(filepath.Join(e.root, filepath.Dir(name))))}
	if len(d.locales) > 0 {
		options.Data.Text = func(key string) (string, bool) { return d.locales[d.locale].Text(key) }
	}
	return uiscreen.Open(a, e.root, name, options, document.Recovery{Replay: e.recover})
}

// shown is the part of the view that takes input.
func (d *design) shown() *surface {
	if d.live != nil {
		return d.live
	}
	return d.editor
}

// openDesigner enters the view.
func (e *studio) openDesigner() {
	e.enterScreen()
	e.refreshScreens()
}

func (e *studio) enterScreen() {
	d := &e.design
	d.on, e.drag = true, nil
	if d.editor == nil {
		t := studioTheme()
		w := e.newDesk(t)
		w.Watch(500 * time.Millisecond)
		d.editor = newSurface(w, host{e: e}, t)
	}
	e.status = "Screen    /    " + d.s.Path()
}

// playFiles keeps the live screen on the current draft while allowing forms
// and images to resolve from their usual project directories.
type playFiles struct {
	fs.FS
	draft fstest.MapFS
}

func (p playFiles) Open(name string) (fs.File, error) {
	if _, ok := p.draft[name]; ok {
		return p.draft.Open(name)
	}
	return p.FS.Open(name)
}

func (d *design) stopPlay() error {
	if d.live == nil {
		return nil
	}
	d.live.Close()
	p := d.game
	d.live, d.game = nil, nil
	d.held, d.button = 0, false
	d.editor.RequestRedraw()
	return p.close()
}

// playDesign shows the screen with working controls, or stops it.
func (e *studio) playDesign() error {
	d := &e.design
	if d.live != nil {
		e.status = "Stopped"
		return d.stopPlay()
	}
	o := d.s.Options()
	if err := d.s.Err(); err != nil {
		return fmt.Errorf("fix the screen before Play: %w", err)
	}
	// A view of its own: what happens in it does not change the editor's.
	o.Files = playFiles{o.Files, fstest.MapFS{d.s.Name(): {Data: []byte(d.s.Text())}}}
	var play *ScreenPlay
	if d.start != nil {
		var err error
		play, err = d.start(filepath.ToSlash(d.s.Path()))
		if err != nil {
			return errors.Join(err, play.close())
		}
	}
	status := "Playing the screen    /    Its controls work, without the program behind it"
	if play != nil {
		data := play.Data
		data.Preview = false
		if data.Text == nil {
			data.Text = o.Data.Text
		}
		o.Data = data
		status = "Playing with game data    /    Controls run game actions"
	} else {
		var count int
		data, typed, err := d.s.PlayData(func(action string) {
			count++
			e.status = fmt.Sprintf("Preview %d    /    %s", count, action)
			e.painted = image.Point{}
		})
		if err != nil {
			return err
		}
		o.Data = data
		if typed {
			status = "Playing with sample data    /    Actions stay in this preview"
		}
	}
	v := screen.Open(d.s.Name(), o)
	if err := v.Err(); err != nil {
		return errors.Join(err, play.close())
	}
	d.live = newSurface(v, host{e: e}, material3.NewDark(widget.Hex(0x6750A4)))
	d.game, e.status = play, status
	d.held, d.button = 0, false
	return nil
}

// checkDesign tries the saved file in every language and at every window shape.
func (e *studio) checkDesign() {
	d := &e.design
	e.status = "Saved    /    " + d.s.Path()
	if all := d.s.Check(d.locales); len(all) > 0 {
		e.status = "Saved    /    " + all[0]
		if len(all) > 1 {
			e.status += fmt.Sprintf("    /    and %d more", len(all)-1)
		}
	}
}

// designKey runs Studio's own keys and reports whether key is one.
func (e *studio) designKey(key platform.Key, ctrl bool) bool {
	d := &e.design
	if e.deskKey(key, ctrl) {
		return false
	}
	var err error
	switch {
	case ctrl && key == platform.KeyPeriod:
		e.openProjectPanel()
		return true
	case ctrl && key == platform.KeyComma:
		e.toggleSettings()
		return true
	case key == keyPlay, key == platform.KeyEscape && d.live != nil:
		err = e.playDesign()
	case key == keyCanvas && !ctrl && !d.shown().App.Window().TextInputFocused():
		if d.live != nil {
			err = errors.New("stop Play before leaving the screen")
			break
		}
		err = d.s.Record()
		d.on, d.held = false, 0
		e.status = "3D view"
	case d.live != nil:
		return false
	case ctrl && key == platform.KeyS:
		e.save()
		e.redraw()
		return true
	case ctrl && key == platform.KeyTab:
		dir := 1
		if d.mods&event.ModShift != 0 {
			dir = -1
		}
		e.nextScreen(dir)
		return true
	case ctrl && key == platform.KeyL:
		if len(d.locales) == 0 {
			err = errors.New("no languages: add " + uiscreen.LocaleDir + "/en.json to the project")
			break
		}
		d.locale = (d.locale + 1) % len(d.locales)
		d.s.Refresh()
		e.status = "Language    /    " + d.locales[d.locale].Name
	case ctrl && key == platform.KeyZ:
		d.desk.Undo()
	case ctrl && key == platform.KeyY:
		d.desk.Redo()
	default:
		return false
	}
	if err != nil {
		e.fail(err)
	}
	e.redraw()
	return true
}

// designInput gives input to the view. The pointer is at x, y in physical
// pixels.
func (e *studio) designInput(ev core.InputEvent, x, y float32) {
	if pt, _, ok := e.logicalAt(x, y); ok {
		e.designEvent(ev, pt)
	}
}

func (e *studio) designEvent(ev core.InputEvent, pt image.Point) {
	if e.panelOpen || !e.design.on || e.deskInput(ev, pt) {
		return
	}
	d := &e.design
	s := d.shown()
	d.edited = time.Now()
	if ev.Kind == core.InputPointer {
		e.hover(pt)
	}
	p := s.point(pt)
	mouse := func(kind event.MouseEventType, button event.Button, buttons event.ButtonState) {
		s.HandleEvent(event.NewMouseEvent(kind, button, buttons, p, p, d.mods))
	}
	switch {
	case ev.Kind == core.InputReset || ev.Kind == core.InputFocus && ev.X == 0:
		d.mods, d.held = 0, 0
		if d.button {
			d.button = false
			mouse(event.MouseRelease, event.ButtonLeft, 0)
		}
	case ev.Kind == core.InputPointer && d.button:
		mouse(event.MouseMove, event.ButtonNone, event.ButtonStateLeft)
	case ev.Kind == core.InputPointer:
		mouse(event.MouseMove, event.ButtonNone, 0)
	case ev.Kind == core.InputScroll && pt.In(s.at):
		s.HandleEvent(event.NewWheelEvent(geometry.Pt(ev.X, ev.Y), p, p, d.mods))
	case ev.Kind == core.InputText:
		s.HandleEvent(event.NewKeyEvent(event.KeyPress, event.KeyUnknown, rune(ev.X), event.ModNone))
	case ev.Device == core.DeviceMouse && ev.Code == platform.MouseLeft && ev.Kind == core.InputPress:
		if !pt.In(s.at) {
			e.hit(pt, e.size, d.mods.IsCtrl()) // Studio's own buttons
			return
		}
		d.button = true
		mouse(event.MousePress, event.ButtonLeft, event.ButtonStateLeft)
	case ev.Device == core.DeviceMouse && ev.Code == platform.MouseLeft && ev.Kind == core.InputRelease && d.button:
		d.button = false
		mouse(event.MouseRelease, event.ButtonLeft, 0)
	case ev.Device == core.DeviceKeyboard && ev.Kind == core.InputPress:
		if m := modifiers[ev.Code]; m != 0 {
			d.mods |= m
		} else if !e.designKey(ev.Code, d.mods.IsCtrl()) {
			d.press(event.KeyPress, ev.Code)
			// Reordering a grid can rebuild many images. Start the repeat
			// delay after that work so a tap only moves one item.
			d.held, d.repeat = ev.Code, time.Now().Add(400*time.Millisecond)
		}
	case ev.Device == core.DeviceKeyboard && ev.Kind == core.InputRelease:
		d.mods &^= modifiers[ev.Code]
		if ev.Code == d.held {
			d.held = 0
		}
		d.press(event.KeyRelease, ev.Code)
	}
	if s == d.shown() {
		s.RequestRedraw()
	}
}

func (d *design) press(kind event.KeyEventType, key platform.Key) {
	if k := designKeys[key]; k != event.KeyUnknown {
		d.shown().HandleEvent(event.NewKeyEvent(kind, k, 0, d.mods))
	}
}

// journalAfter is how long the input has to rest before its changes are one
// record in the journal.
const journalAfter = 300 * time.Millisecond

// stepDesign runs between frames: it repeats a held key, journals changes
// and draws what has changed.
func (e *studio) stepDesign(now time.Time) {
	d := &e.design
	if !d.on || e.panelOpen || e.closing != nil || e.sheet != nil {
		return
	}
	if p := d.game; p != nil && p.Update != nil {
		if err := p.Update(now); err != nil {
			e.fail(errors.Join(err, d.stopPlay()))
			e.redraw()
			return
		}
	}
	if d.held != 0 && now.After(d.repeat) {
		d.repeat, d.edited = now.Add(35*time.Millisecond), now
		d.press(event.KeyRepeat, d.held)
	}
	if !d.button && now.Sub(d.edited) > journalAfter {
		if err := d.s.Record(); err != nil {
			e.fail(err)
			e.redraw()
		}
	}
	if dirty := d.s.Dirty(); dirty != d.dirty {
		e.painted = image.Point{} // a dot marks changes that are not saved
	}
	if s := d.shown(); e.painted != (image.Point{}) && e.menu == nil && s.Changed() {
		at := s.draw(painter{e: e, dst: e.target(), size: e.size, out: e.painted})
		e.changed, e.upload = e.changed.Union(at), true
		if e.access.publish != nil {
			e.controlOrder()
			e.publishAccess(e.size)
		}
	}
}

// paintDesign draws the view between Studio's bars.
func (e *studio) paintDesign(p painter) {
	d := &e.design
	d.dirty = d.s.Dirty()
	// A simulated display uses the host DPI independently of Studio's
	// personal interface size and the zoom chosen for the canvas.
	scale := e.displayScale
	if scale == 0 {
		scale = p.scale()
	}
	d.s.SetDisplayScale(float32(scale))
	area := image.Rect(0, topH, p.size.X, p.size.Y-footH-e.assetsHeight(p.size))
	p.fill(area, theme.Edge)
	s := d.shown()
	if d.live == nil {
		e.paintScreenTabs(p)
		area.Min.Y += screenTabsHeight
	}
	window, at := area.Size(), area
	if d.live != nil {
		want := d.s.Size()
		k := min(d.s.PixelRatio(), float32(area.Dx())/want.Width, float32(area.Dy())/want.Height)
		window = image.Pt(int(want.Width), int(want.Height))
		fit := image.Pt(int(want.Width*k), int(want.Height*k))
		at = image.Rectangle{Max: fit}.Add(area.Min).Add(area.Size().Sub(fit).Div(2))
	}
	s.place(window, at, p.scale())
	s.draw(p)
}

var modifiers = map[platform.Key]event.Modifiers{
	platform.KeyLeftControl: event.ModCtrl, platform.KeyRightControl: event.ModCtrl, platform.KeyLeftShift: event.ModShift, platform.KeyRightShift: event.ModShift,
	platform.KeyLeftAlt: event.ModAlt, platform.KeyRightAlt: event.ModAlt, platform.KeyLeftSuper: event.ModSuper, platform.KeyRightSuper: event.ModSuper,
}

// designKeys are the keys that mean something to widgets. Characters come as
// text.
var designKeys = func() map[platform.Key]event.Key {
	m := map[platform.Key]event.Key{
		platform.KeyEnter: event.KeyEnter, platform.KeyNumpadEnter: event.KeyNumpadEnter, platform.KeyEscape: event.KeyEscape,
		platform.KeyBackspace: event.KeyBackspace, platform.KeyDelete: event.KeyDelete, platform.KeyTab: event.KeyTab, platform.KeySpace: event.KeySpace,
		platform.KeyLeft: event.KeyLeft, platform.KeyRight: event.KeyRight, platform.KeyUp: event.KeyUp, platform.KeyDown: event.KeyDown,
		platform.KeyHome: event.KeyHome, platform.KeyEnd: event.KeyEnd, platform.KeyPageUp: event.KeyPageUp, platform.KeyPageDown: event.KeyPageDown,
	}
	for i := range platform.KeyZ - platform.KeyA + 1 {
		m[platform.KeyA+i] = event.KeyA + event.Key(i)
	}
	return m
}()
