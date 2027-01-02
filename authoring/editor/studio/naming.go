package studio

import (
	"errors"
	"image"
	"math"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/panels/inspector"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// renameObject is one undo step. An object without a name gets one.
func (e *studio) renameObject(doc *document.Document, id uuid.UUID, name string) error {
	if name == "" {
		return errors.New("Type a name.")
	}
	text, err := core.NewText(name)
	if err != nil {
		return err
	}
	if e.scene.Document != doc {
		return errors.New("The scene changed. Close this and try again.")
	}
	st := e.store()
	obj, ok := st.Lookup(id)
	if !ok {
		return errors.New("The object is gone.")
	}
	if st.Has(obj, world.NameComponentID) {
		err = doc.Edit("Rename", core.SetField(id, world.NameComponentID, 1, core.TextValue(text)))
	} else {
		var es []world.SceneEntity
		if es, err = doc.Capture([]uuid.UUID{id}); err == nil {
			es[0].Components = append(es[0].Components, world.SceneComponent{Name: "world.name", Fields: []world.SceneField{{ID: 1, Value: core.TextValue(text)}}})
			err = doc.Replace("Rename", []uuid.UUID{id}, es)
		}
	}
	if err != nil {
		return err
	}
	e.status = "Renamed    /    " + name
	e.refresh(id)
	e.remember()
	e.redraw()
	return nil
}

// canName reports whether a click on the name in the inspector renames.
func (e *studio) canName() bool {
	return e.lockedTo() == nil && len(e.group) < 2 && e.partsBlocked() == nil && e.editObjects(true) == nil
}

// beginName types over the name at the top of the inspector.
func (e *studio) beginName() {
	if e.drag != nil {
		return
	}
	if !e.canName() {
		e.fail(e.editObjects(true))
		return
	}
	g := &fieldGesture{scene: e.scene, ids: e.selection(), revision: e.scene.Document.Revision(), field: nameField, size: e.size, out: e.lastOutput}
	e.leaveControls()
	e.drag = &drag{id: e.current().id, field: g}
	e.startTyping(g)
}

func (e *studio) paintName(p painter, r image.Rectangle, name string) {
	g := e.componentGesture()
	if g != nil && g.field == nameField {
		at := image.Rect(r.Min.X-8, r.Min.Y-4, r.Max.X+8, r.Max.Y-3)
		in := p.well(at, true)
		p.lineAs(image.Rect(in.Min.X-2, in.Min.Y, in.Max.X, in.Max.Y), &g.line, theme.Title, true)
		p.register(at, button{name: "Name", role: "textbox", field: "object/name", value: g.line.shown(), editing: true, do: func() {}})
		return
	}
	if e.canName() {
		at := image.Rect(r.Min.X-8, r.Min.Y-4, r.Max.X+8, r.Max.Y-3)
		if p.over(at) {
			p.box(at, 4, theme.Steel, theme.Steel)
		}
		p.register(at, button{name: "Name", role: "textbox", field: "object/name", value: name, tip: "Click to rename.", do: e.beginName})
	}
	p.own().text(image.Rect(r.Min.X, r.Min.Y-4, r.Max.X, r.Max.Y-3), name, theme.Title, theme.Bright, true)
}

// typedDuration reads 1.5s or 800ms, and a number or a sum as seconds.
func typedDuration(text string) (time.Duration, error) {
	if d, err := time.ParseDuration(text); err == nil {
		return d, nil
	}
	n, err := inspector.Float(text)
	if err == nil && (n <= 0 || n > 86400) {
		err = errors.New("a duration is more than 0 and at most a day")
	}
	return time.Duration(math.Round(n * float64(time.Second))), err
}

func typedWhole(text string) (int, error) {
	n, err := inspector.Float(text)
	if err == nil && (n != math.Trunc(n) || math.Abs(n) > 1e9) {
		err = errors.New("not a whole number")
	}
	return int(n), err
}

// paintViewSlider draws a slider of a view setting, such as the light of a
// character's preview. It changes no file, so there is nothing to undo.
func (e *studio) paintViewSlider(p painter, r image.Rectangle, share float64, b button, set func(float64)) {
	b.begin = func(pt image.Point) {
		slide := func(pt image.Point) { set(sliderShare(r, pt)) }
		e.drag = &drag{slide: slide}
		slide(pt)
		e.redraw()
	}
	p.slider(r, share, b)
}
