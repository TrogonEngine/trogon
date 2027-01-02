package studio

import (
	"image"
	"path"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/design/uiscreen"
	"github.com/trogonengine/trogon/authoring/editor/design/uiscreen/desk"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/theme/material3"
)

// newDesk makes the UI Design view for the open screen. Its menus are those
// of Studio, so that they look and work the same everywhere.
func (e *studio) newDesk(t *material3.Theme) *desk.Desk {
	d := &e.design
	d.desk = desk.New(d.s.Editor, desk.Config{
		Look: screen.MaterialLook(t),
		Say:  e.say,
		Save: func() { e.save(); e.redraw() },
		Clip: &d.clip,
		Menu: func(title string, at geometry.Point, all []desk.Command) {
			items := make([]popupItem, len(all))
			for i, c := range all {
				if c.Icon == "" {
					c.Icon = noIcon // the labels stay in line
				}
				items[i] = popupItem{action{icon: c.Icon, label: c.Label, key: c.Key, off: c.Off}, func() {
					c.Do()
					d.touched()
				}}
			}
			e.showMenu(title, d.editor.fromWidgets(at), items)
		},
		Catalogue: func() string {
			if len(d.locales) == 0 {
				return ""
			}
			name := d.locales[d.locale].Name
			if name == "pseudo" { // made from the English one
				name = "en"
			}
			return path.Join(uiscreen.LocaleDir, name+".json")
		},
		Message:    func(file, key string) (uiscreen.Message, error) { return uiscreen.ReadMessage(e.root, file, key) },
		SetMessage: e.setMessage,
		Pick:       func(k desk.Pick, at geometry.Point) { e.choosePick(k, d.editor.fromWidgets(at)) },
		Theme:      func(geometry.Point) { e.openTheme() },
		Part:       e.askPart,
		Over:       e.playOver,
	})
	return d.desk
}

// touched starts the time after which a change goes to the journal, and draws
// it.
func (d *design) touched() {
	d.edited = time.Now()
	if d.editor != nil {
		d.editor.RequestRedraw()
	}
}

// fromWidgets converts a point of the widgets to one of Studio.
func (s *surface) fromWidgets(p geometry.Point) image.Point {
	return s.at.Min.Add(image.Pt(int(float64(p.X)*s.scale), int(float64(p.Y)*s.scale)))
}

// deskMenu reports whether a menu may be open over the UI Design view.
func (e *studio) deskMenu() bool {
	return e.design.on && e.design.live == nil && !e.panelOpen && e.closing == nil && !e.quitApproved && e.conflict == nil
}

// deskInput takes what the widgets of the view do not know: Studio's menus
// and the right button. It reports whether the event ends here.
func (e *studio) deskInput(ev core.InputEvent, pt image.Point) bool {
	d := &e.design
	if d.live != nil || d.desk == nil {
		return false
	}
	press, mouse := ev.Kind == core.InputPress, ev.Device == core.DeviceMouse
	right := mouse && ev.Code == platform.MouseRight
	if e.menu != nil && !right {
		switch {
		case ev.Kind == core.InputPointer:
			e.hover(pt)
			return true
		case press && mouse:
			e.hitMenu(pt)
			return true
		case press && ev.Device == core.DeviceKeyboard && modifiers[ev.Code] == 0:
			if !e.bodyKey(ev.Code, d.mods.IsCtrl()) {
				e.menuKey(ev.Code)
			}
			return true
		case ev.Kind == core.InputText:
			e.bodyText(rune(ev.X))
			return true
		case ev.Kind == core.InputScroll:
			e.scrollParts(pt, ev.Y)
			return true
		}
		return false // a key or a button that goes up
	}
	at := d.editor.point(pt)
	switch {
	case right:
		if press && !d.button {
			e.closeMenu()
			d.edited = time.Now()
			if pt.In(d.editor.at) {
				if !d.desk.Over(at) && !d.desk.Comparing() {
					// A row of Structure is selected first, as by a click.
					for _, kind := range []event.MouseEventType{event.MousePress, event.MouseRelease} {
						buttons := event.ButtonStateLeft
						if kind == event.MouseRelease {
							buttons = 0
						}
						d.editor.HandleEvent(event.NewMouseEvent(kind, event.ButtonLeft, buttons, at, at, 0))
					}
				}
				d.desk.MenuAt(at)
				d.editor.RequestRedraw()
			}
		}
		return true
	case press && ev.Device == core.DeviceKeyboard && ev.Code == platform.KeyContextMenu:
		d.desk.MenuBySelection()
		return true
	case press && mouse && !pt.In(d.editor.at):
		d.desk.Commit() // Studio's own buttons see what was typed
	}
	return false
}

// deskKey prepares the view for one of Studio's keys. While a text is typed on
// the canvas, undo is that of the field, and the others take the text over
// first. It reports whether the key is for the field.
func (e *studio) deskKey(key platform.Key, ctrl bool) bool {
	d := &e.design
	if d.live != nil || d.desk == nil || !d.desk.Typing() {
		return false
	}
	switch {
	case ctrl && (key == platform.KeyZ || key == platform.KeyY):
		return true
	case key == keyPlay, ctrl && (key == platform.KeyS || key == platform.KeyTab || key == platform.KeyL || key == platform.KeyComma || key == platform.KeyPeriod):
		d.desk.Commit()
	}
	return false
}
