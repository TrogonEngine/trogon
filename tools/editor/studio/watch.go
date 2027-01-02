package studio

import (
	"errors"
	"image"
	"strings"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// maxWatched keeps the card smaller than the smallest view.
const maxWatched = 8

// watched is a value that stays in sight during Play.
type watched struct {
	scene string
	field core.FieldRef
}

func (e *studio) canWatch() error {
	switch {
	case e.game.host != nil || e.game.dir != "" && e.play == nil:
		return errors.New("your game program runs on its own, so Studio cannot read its values")
	case e.program != nil:
		return errors.New("this scene comes from code")
	case e.none():
		return errors.New("select an object first")
	}
	return nil
}

func (e *studio) watching(ref core.FieldRef) int {
	for i, w := range e.playing.watch {
		if w == (watched{e.scene.Path, ref}) {
			return i
		}
	}
	return -1
}

func (e *studio) watch(ref core.FieldRef, on bool) {
	list := &e.playing.watch
	switch i := e.watching(ref); {
	case on && i < 0 && len(*list) >= maxWatched:
		e.status = "Watch up to 8 values. Take one off the list first."
	case on && i < 0:
		*list = append(*list, watched{e.scene.Path, ref})
		e.status = "Watching    /    Play shows the value in the corner"
	case !on && i >= 0:
		*list = append((*list)[:i:i], (*list)[i+1:]...)
		e.status = "Not watching it any more"
	}
	e.painted = image.Point{}
}

// watchSheet lists the values of the selected object that can be watched.
func (e *studio) watchSheet() {
	if err := e.canWatch(); err != nil {
		e.fail(err)
		return
	}
	id := e.current().id
	e.showSheet(&sheet{name: "watch", title: "Watch values", note: "Play shows them in the corner of the view.", ask: "Find a value", side: true, rows: func(query string) []sheetRow {
		var rows []sheetRow
		st := e.store()
		obj, ok := st.Lookup(id)
		if !ok {
			return nil
		}
		for i := range st.Types().Len() {
			ct := st.Types().At(i)
			if !st.Has(obj, ct.ID()) || strings.HasPrefix(ct.Name(), "world.") && ct.ID() != world.TransformComponentID {
				continue
			}
			for _, f := range ct.Schema().Fields {
				label := fieldTitle(ct, f)
				v, ok := ct.GetField(st.Get(obj, ct.ID()), f.ID)
				if !ok || f.Kind == core.KindArray || f.Kind == core.KindUUID || !matches(query, label) {
					continue
				}
				ref := core.FieldRef{Entity: id, Component: ct.ID(), Field: f.ID}
				on := e.watching(ref) >= 0
				icon := partIcon(ct.Name())
				if on {
					icon = "check"
				}
				rows = append(rows, sheetRow{id: ct.Name() + "/" + f.Name, icon: icon, label: label, note: valueText(f, v), mark: on, do: func() { e.watch(ref, !on) }})
			}
		}
		return rows
	}, foot: []popupItem{{action{label: "Done", primary: true}, e.closeSheet}}})
}

// paintWatch draws the values of this scene that are watched, with the lower
// edge of the card at bottom.
func (e *studio) paintWatch(p painter, bottom int) {
	type line struct {
		what, value string
		ref         core.FieldRef
	}
	var lines []line
	st := e.play.Store()
	for _, w := range e.playing.watch {
		if w.scene != e.scene.Path {
			continue
		}
		l := line{what: "Gone", value: "–", ref: w.field}
		ct, known := st.Types().ByID(w.field.Component)
		if obj, ok := st.Lookup(w.field.Entity); ok && known {
			l.what = storeName(st, obj)
			for _, f := range ct.Schema().Fields {
				if f.ID != w.field.Field {
					continue
				}
				l.what += "  " + strings.ToLower(fieldTitle(ct, f))
				if c := st.Get(obj, ct.ID()); c != nil && st.Has(obj, ct.ID()) {
					if v, ok := ct.GetField(c, f.ID); ok {
						l.value = valueText(f, v)
					}
				}
			}
		}
		lines = append(lines, l)
	}
	if len(lines) == 0 {
		return
	}
	const row = 24
	view := e.viewRect(p.size)
	w, h := min(cardW, view.Dx()-24), 34+row*len(lines)+8
	if w < 200 || bottom-h < view.Min.Y+12 {
		return
	}
	r := image.Rect(view.Max.X-12-w, bottom-h, view.Max.X-12, bottom)
	e.cardBox(p, r)
	x0, x1, y := r.Min.X+14, r.Max.X-10, r.Min.Y+5
	p.text(image.Rect(x0, y, x1, y+24), "Watched values", theme.Small, theme.Quiet, true)
	y += 29
	for _, l := range lines {
		at := image.Rect(x0, y, x1, y+row)
		off := image.Rect(x1-20, y+1, x1, y+row-1)
		// The value keeps its place while the number changes.
		split := x0 + (off.Min.X-x0)*55/100
		p.text(image.Rect(x0, y, split-6, y+row), l.what, theme.Small, theme.Soft, false)
		p.put(image.Rect(split, y, off.Min.X-6, y+row), l.value, theme.Small, theme.Bright, true, alignRight)
		p.iconButton(off, "close", 11, button{name: "Stop watching " + l.what, field: "play/watch/" + watchKey(l.ref) + "/off", do: func() { e.watch(l.ref, false) }})
		p.register(at, button{name: l.what, value: l.value, role: "listitem", field: "play/watch/" + watchKey(l.ref), disabled: true, tip: l.what + "\n" + l.value})
		y += row
	}
	p.register(r, button{name: "Watched values", role: "listitem", field: "play/watch", disabled: true})
}

func watchKey(ref core.FieldRef) string { return ref.String() }
