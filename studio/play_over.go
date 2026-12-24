package studio

import (
	"errors"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing/fstest"
	"time"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/platform"
	"github.com/trogonengine/editor/gameui"
	"github.com/trogonengine/editor/internal/gamepad"
	"github.com/trogonengine/editor/project"
	"github.com/trogonengine/ui/screen"
	theme "github.com/trogonengine/ui/style/studio"
)

// overScreens are the screens that stand over a scene in Play, as the player
// sees them.
type overScreens struct {
	ui    *gameui.UI
	pads  *gamepad.Reader
	at    image.Rectangle // in pixels of the window
	img   *image.RGBA     // as drawn last
	last  time.Time
	pause bool // Escape opens a screen
	click bool // the button went down in a screen
	then  []func()
}

// asks reports whether a screen needs input. One that does not, such as a
// HUD, leaves it to the player.
func asks(f *screen.File) bool {
	found := false
	f.Root.Walk(func(n *screen.Node) bool {
		switch n.Type {
		case "Button", "Checkbox", "Dropdown", "GridView", "ListView", "Radio", "Slider", "TextField":
			found = true
		}
		return !found
	})
	return found
}

func (e *studio) canPlayOver() error {
	switch {
	case e.scene == nil:
		return errors.New("open a scene first")
	case e.design.s == nil:
		return errors.New("open a screen first")
	case e.design.s.Err() != nil:
		return errors.New("fix the screen first")
	case e.char.on:
		return errors.New("go to the screen or the scene first")
	}
	return nil
}

// playOver starts Play in the scene with the open screen on top. Studio runs
// the scene itself, also if the project has a program, because that one
// chooses its own screens.
func (e *studio) playOver() {
	if err := e.startOver(); err != nil {
		e.closeOver()
		e.fail(err)
	}
	e.redraw()
}

func (e *studio) startOver() error {
	if err := errors.Join(e.canPlayOver(), e.canSwitchScene()); err != nil {
		return err
	}
	d := &e.design
	file := filepath.ToSlash(d.s.Path())
	o := &overScreens{}
	data, _, err := d.s.PlayDataOf(d.s.Path(), func(action string) {
		e.status = "Your program gets    /    " + action
		e.painted = image.Point{}
	})
	if err != nil {
		return err
	}
	for a := range data.Actions {
		if a == gameui.ActionBack || strings.HasPrefix(a, "game.") || strings.HasPrefix(a, gameui.OpenPrefix) || strings.HasPrefix(a, gameui.ScenePrefix) {
			delete(data.Actions, a) // the screens do these themselves
		}
	}
	scenes, _, err := project.SceneFiles(e.root)
	if err != nil {
		return err
	}
	files := playFiles{os.DirFS(e.root), fstest.MapFS{file: {Data: []byte(d.s.Text())}}}
	o.ui, err = gameui.New(gameui.Config{Files: files, Folder: e.screenFolder(), Look: d.s.Options().Look, Data: data, Scenes: scenes,
		StartScene: func(name string) {
			o.then = append(o.then, func() {
				if name == "" {
					var err error
					if name, err = e.actionScene(gameui.ActionPlay); err != nil {
						e.fail(err)
						return
					}
				}
				e.execute(keyPlay, false)
				if e.play == nil {
					e.playScene(name)
				}
			})
		},
		Quit: func() {
			o.then = append(o.then, func() {
				e.execute(keyPlay, false)
				e.status = "Stopped    /    The game quits here"
			})
		}})
	if err != nil {
		return err
	}
	o.pause = slices.Contains(d.files, e.screenFolder()+"/pause"+screen.Ext)
	name := gameui.ScreenName(file)
	if asks(d.s.File()) {
		err = o.ui.Open(name)
	} else {
		err = o.ui.Show(name)
	}
	if err != nil {
		return err
	}
	if e.show(0); e.design.on {
		return errors.New(e.status)
	}
	e.playing.over = o
	e.execute(keyPlay, false)
	if e.play == nil {
		return errors.New(e.status)
	}
	if e.win != nil {
		o.pads = gamepad.Open(gamepad.Config{})
	}
	e.status = "Playing " + filepath.Base(e.scene.Path) + " under " + name + "    /    Changes are temporary"
	return nil
}

func (e *studio) closeOver() {
	o := e.playing.over
	if o == nil {
		return
	}
	e.playing.over = nil
	o.ui.CloseAll()
	if o.pads != nil {
		o.pads.Close()
	}
}

// stepOver runs between frames.
func (e *studio) stepOver(now time.Time) {
	o := e.playing.over
	if o == nil || e.play == nil {
		return
	}
	if o.pads != nil {
		for _, ev := range o.pads.Poll(!e.access.inactive) {
			o.ui.Input(ev)
		}
	}
	if !o.last.IsZero() {
		o.ui.Step(now.Sub(o.last))
	}
	o.last = now
	if !o.at.Empty() {
		o.draw(e)
	}
	for len(o.then) > 0 && e.playing.over == o {
		do := o.then[0]
		o.then = o.then[1:]
		do()
		e.redraw()
	}
}

// draw keeps a copy of the picture: the screens draw into the same one again.
func (o *overScreens) draw(e *studio) {
	o.ui.Resize(o.at.Dx(), o.at.Dy())
	img, changed := o.ui.Image()
	switch {
	case img == nil && o.img != nil:
		o.img = nil
	case img != nil && (changed || o.img == nil):
		o.img = &image.RGBA{Pix: slices.Clone(img.Pix), Stride: img.Stride, Rect: img.Rect}
	default:
		return
	}
	e.painted = image.Point{}
}

// overTakes reports whether an event is for the screens and not for the
// scene or Studio.
func (e *studio) overTakes(ev core.InputEvent) bool {
	o := e.playing.over
	if o == nil || e.play == nil || e.menu != nil || e.sheet != nil || e.panelOpen || e.ctrl {
		return false
	}
	open := o.ui.Top() != ""
	switch {
	case ev.Kind == core.InputPointer, ev.Kind == core.InputText, ev.Kind == core.InputScroll:
		return open
	case ev.Kind != core.InputPress && ev.Kind != core.InputRelease:
		return false
	case ev.Device == core.DeviceKeyboard && (modifiers[ev.Code] == 0 || ev.Code == platform.KeyLeftShift || ev.Code == platform.KeyRightShift):
		return open || o.pause && ev.Code == platform.KeyEscape
	case ev.Device == core.DeviceMouse && ev.Code == platform.MouseLeft:
		return open && image.Pt(int(e.pointerX), int(e.pointerY)).In(o.at) || o.click && ev.Kind == core.InputRelease
	}
	return false
}

func (e *studio) overInput(ev core.InputEvent, x, y float32) {
	o := e.playing.over
	if o == nil {
		return
	}
	if e.sim != nil {
		e.sim.keys = 0 // the player stands while a screen is open
	}
	switch {
	case ev.Kind == core.InputPointer:
		if pt, _, ok := e.logicalAt(x, y); ok {
			e.hover(pt)
		}
		ev.X, ev.Y = ev.X-float32(o.at.Min.X), ev.Y-float32(o.at.Min.Y)
	case ev.Device == core.DeviceMouse:
		if pt, _, ok := e.logicalAt(x, y); ok && ev.Kind == core.InputPress {
			// Studio's own buttons over the view come first.
			for _, b := range e.buttons {
				if pt.In(b.bounds) && b.field != overField && b.field != "" && !b.disabled && b.do != nil {
					b.do()
					e.redraw()
					return
				}
			}
		}
		o.click = ev.Kind == core.InputPress
		o.ui.Pointer(x-float32(o.at.Min.X), y-float32(o.at.Min.Y))
	}
	o.ui.Input(ev)
}

const overField = "play/screens"

func (e *studio) paintOver(p painter) {
	o := e.playing.over
	if o == nil || e.play == nil {
		return
	}
	r := e.viewRect(p.size)
	o.at = p.px(r)
	o.ui.Resize(o.at.Dx(), o.at.Dy())
	if img, changed := o.ui.Image(); img != nil && (changed || o.img == nil || o.img.Rect != img.Rect) {
		o.img = &image.RGBA{Pix: slices.Clone(img.Pix), Stride: img.Stride, Rect: img.Rect}
	}
	if o.img == nil {
		return
	}
	p.picture(r, o.img)
	if name := o.ui.Top(); name != "" {
		p.put(image.Rect(r.Min.X, r.Max.Y-24, r.Max.X-10, r.Max.Y-4), "Esc closes "+name, theme.Caption, theme.Quiet, false, alignRight)
	}
}
