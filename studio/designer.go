package studio

import (
	"errors"
	"fmt"
	"image"
	"image/draw"
	"os"
	"path/filepath"
	"time"

	"github.com/gogpu/gpucontext"
	"github.com/gogpu/ui/app"
	"github.com/gogpu/ui/event"
	"github.com/gogpu/ui/geometry"
	"github.com/gogpu/ui/offscreen"
	"github.com/gogpu/ui/primitives"
	"github.com/gogpu/ui/screen"
	"github.com/gogpu/ui/screen/designer"
	"github.com/gogpu/ui/screen/game"
	"github.com/gogpu/ui/theme/material3"
	"github.com/gogpu/ui/widget"
	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/platform"
	"github.com/trogonengine/editor/document"
	"github.com/trogonengine/editor/uiscreen"
	theme "github.com/trogonengine/ui/style/studio"
)

// The screen view (U) of a screen of package ui/screen: the layout of any
// program. Package ui/screen/designer has the whole editor as a widget, and
// this file gives it a place in Studio's window, its input and the project
// journal. F5 shows the screen itself, with working controls.
type design struct {
	s      *uiscreen.Session
	on     bool
	editor *surface
	live   *surface // the running screen, during Play

	button bool // the left button is down
	mods   event.Modifiers
	held   platform.Key // repeats after a while
	repeat time.Time
	edited time.Time // when the last input came, for the journal
	dirty  bool      // whether the title shows unsaved changes

	locales []uiscreen.Locale
	locale  int // the one that shows
}

// surface is a window of widgets in a part of Studio's window.
type surface struct {
	*offscreen.Window
	at    image.Rectangle // where it is in Studio, in its points
	scale float64         // size of its points in those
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

// draw paints the widgets into Studio's layer and returns where.
func (s *surface) draw(p painter) image.Rectangle {
	img, _ := s.Draw()
	at := p.px(s.at)
	draw.Draw(p.dst, at, img, image.Point{}, draw.Src)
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
	options := screen.Options{Files: game.Files(os.DirFS(filepath.Join(e.root, filepath.Dir(e.screenPath))))}
	d := &e.design
	var err error
	if d.locales, err = uiscreen.Locales(os.DirFS(filepath.Join(e.root, uiscreen.LocaleDir))); err != nil {
		return err
	}
	if len(d.locales) > 0 {
		options.Data.Text = func(key string) (string, bool) { return d.locales[d.locale].Text(key) }
	}
	d.s, err = uiscreen.Open(a, e.root, e.screenPath, options, document.Recovery{Replay: e.recover})
	return err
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
	d := &e.design
	d.on, e.drag = true, nil
	if d.editor == nil {
		t := studioTheme()
		w := designer.New(d.s.Editor, designer.Style{Look: screen.MaterialLook(t)}, nil)
		w.Canvas().OnSave = func() { e.saveDesign() }
		w.Watch(500 * time.Millisecond)
		d.editor = newSurface(w, host{e: e}, t)
	}
	e.status = "Screen    /    " + d.s.Path()
}

// playDesign shows the screen with working controls, or stops it.
func (e *studio) playDesign() error {
	d := &e.design
	if d.live != nil {
		d.live.Close()
		d.live = nil
		d.editor.RequestRedraw()
		e.status = "Stopped"
		return nil
	}
	o := d.s.Options()
	if err := d.s.Err(); err != nil {
		return fmt.Errorf("fix the screen before Play: %w", err)
	}
	// A view of its own: what happens in it does not change the editor's.
	v, err := screen.Build(d.s.Name(), d.s.File(), o)
	if err != nil {
		return err
	}
	size := d.s.Size()
	d.live = newSurface(primitives.Stack(v.Root).Width(size.Width).Height(size.Height), host{e: e}, material3.NewDark(widget.Hex(0x6750A4)))
	e.status = "Playing the screen    /    Its controls work, without the program behind it"
	return nil
}

// saveDesign writes the file and tries it in every language and at every
// window shape.
func (e *studio) saveDesign() {
	d := &e.design
	e.status = "Saved    /    " + d.s.Path()
	if err := d.s.Save(); err != nil {
		e.fail(err)
	} else if all := d.s.Check(d.locales); len(all) > 0 {
		e.status = "Saved    /    " + all[0]
		if len(all) > 1 {
			e.status += fmt.Sprintf("    /    and %d more", len(all)-1)
		}
	}
	e.redraw()
}

// designKey runs Studio's own keys and reports whether key is one.
func (e *studio) designKey(key platform.Key, ctrl bool) bool {
	d := &e.design
	var err error
	switch {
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
		e.saveDesign()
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
		d.s.Undo()
	case ctrl && key == platform.KeyY:
		d.s.Redo()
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
	case ev.Kind == core.InputText && (d.mods.IsCtrl() && !d.mods.IsAlt() || d.mods.IsSuper()):
		// The window also sends the letter of a shortcut. Ctrl with Alt is AltGr.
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
			d.held, d.repeat = ev.Code, d.edited.Add(400*time.Millisecond)
			d.press(event.KeyPress, ev.Code)
		}
	case ev.Device == core.DeviceKeyboard && ev.Kind == core.InputRelease:
		d.mods &^= modifiers[ev.Code]
		if ev.Code == d.held {
			d.held = 0
		}
		d.press(event.KeyRelease, ev.Code)
	}
	s.RequestRedraw()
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
	if !d.on {
		return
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
	if dirty := d.s.Dirty(); e.layer != nil && dirty != d.dirty {
		e.layer = nil // a dot marks changes that are not saved
	}
	if s := d.shown(); e.layer != nil && s.Changed() {
		at := s.draw(painter{e: e, dst: e.layer, size: e.size})
		e.changed, e.upload = e.changed.Union(at), true
	}
}

// paintDesign draws the view between Studio's bars.
func (e *studio) paintDesign(p painter) {
	d := &e.design
	d.dirty = d.s.Dirty()
	area := image.Rect(0, topH, p.size.X, p.size.Y-footH)
	p.fill(area, theme.Edge)
	s := d.shown()
	window, at := area.Size(), area
	if d.live != nil {
		want := d.s.Size()
		k := min(1, float32(area.Dx())/want.Width, float32(area.Dy())/want.Height)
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
