package desk

import (
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
)

// Over reports whether a point of the window is on the canvas.
func (d *Desk) Over(p geometry.Point) bool { return !d.compare.on && d.stage.contains(p) }

// MenuAt opens the menu of the widget at a point of the window. A widget
// that is not selected becomes so first.
func (d *Desk) MenuAt(p geometry.Point) {
	if d.cfg.Menu == nil || d.ed.File() == nil || d.ed.Err() != nil || d.inLook() || d.stage.g != nil {
		return
	}
	d.Commit()
	if d.Over(p) {
		at := d.deepest(d.stage.toScreen(p), nil)
		if at == nil {
			d.Select()
		} else {
			chosen := false
			for _, q := range d.Paths() {
				chosen = chosen || len(d.also) > 0 && within(at, q)
			}
			if !chosen {
				d.Select(at)
			}
		}
	}
	d.ShowMenu(p)
}

// MenuBySelection opens the menu below the selected widget, for the keyboard.
func (d *Desk) MenuBySelection() {
	if d.compare.on || d.ed.File() == nil {
		return
	}
	d.Commit()
	p := d.stage.ScreenOrigin()
	if n := d.ed.Selected(); n != nil {
		r := d.stage.shown(d.ed.Rect(n))
		p = p.Add(geometry.Pt(r.Min.X, r.Max.Y)).Sub(d.stage.Bounds().Min)
	}
	d.ShowMenu(p)
}

// ShowMenu opens the menu of the selected widgets at a point of the window.
func (d *Desk) ShowMenu(p geometry.Point) {
	if d.cfg.Menu == nil || d.ed.File() == nil || d.inLook() {
		return
	}
	do := func(fn func() error) func() { return func() { _ = fn() } } // Message has the error
	paste := Command{Label: "Paste", Key: "Ctrl+V", Off: len(*d.cfg.Clip) == 0, Do: do(d.Paste)}
	n := d.ed.Selected()
	if n == nil {
		d.cfg.Menu("Screen", p, []Command{paste, {Label: "Select all", Icon: "selection", Key: "Ctrl+A", Do: d.selectAll}})
		return
	}
	many, effect := len(d.also) > 0, d.isEffect(n)
	root := len(d.main) == 0
	title := d.caption(n)
	if many {
		title = count(len(d.also) + 1)
	}
	// In a Stack the later widget is in front, and elsewhere it stands after.
	later, sooner := "Move later", "Move earlier"
	if parent, _ := d.ed.File().Parent(n); parent != nil && freeIn(parent.Type) {
		later, sooner = "Bring forward", "Send back"
	}
	locked, hidden := d.ownLock(d.main), d.Hidden(d.main)
	lock, hide, lockIcon, hideIcon := "Lock", "Hide", "lock", "eye-off"
	if locked {
		lock, lockIcon = "Unlock", "lock-open"
	}
	if hidden {
		hide, hideIcon = "Show", "eye"
	}
	var items []Command
	if d.typeable(n) && !many {
		label := d.translated(n)
		if label == "" {
			label = "Edit text"
		}
		items = append(items, Command{Label: label, Icon: "text", Key: "Enter", Do: d.EditText})
		if d.ed.PropertyValue(n, "textKey").Kind != screen.NoValue {
			items = append(items, d.fixText(n, d.textOf(n)))
		}
	}
	items = append(items,
		Command{Label: "Rename", Off: many || effect, Do: d.EditName},
		Command{Label: "Copy", Key: "Ctrl+C", Do: d.Copy},
		paste,
		Command{Label: "Duplicate", Key: "Ctrl+D", Off: root, Do: do(d.Duplicate)},
		Command{Label: "Delete", Icon: "minus", Key: "Del", Off: root, Do: do(d.Delete)},
		Command{Label: "Put in a row", Icon: "group", Off: effect, Do: do(func() error { return d.Wrap("Row") })},
		Command{Label: "Put in a column", Icon: "group", Off: effect, Do: do(func() error { return d.Wrap("Column") })},
		Command{Label: "Make a reusable part", Icon: "group", Off: d.cfg.Part == nil || d.CanPart() != nil, Do: d.cfg.Part},
		Command{Label: lock, Icon: lockIcon, Off: root, Do: do(func() error { return d.SetLocked(d.Paths(), !locked) })},
		Command{Label: hide, Icon: hideIcon, Off: root, Do: do(func() error { return d.SetHidden(d.Paths(), !hidden) })},
		Command{Label: later, Off: !d.canShift(1), Do: do(func() error { return d.ed.Shift(1) })},
		Command{Label: sooner, Off: !d.canShift(-1), Do: do(func() error { return d.ed.Shift(-1) })})
	d.cfg.Menu(title, p, items)
}
