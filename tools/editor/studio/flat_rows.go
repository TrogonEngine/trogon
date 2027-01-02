package studio

import (
	"fmt"
	"image"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// The 2D inspector shows its values as the 3D one does: numbers that are
// dragged or typed, switches and lists. Its rows keep rules of their own,
// see setRow, and change the object that was picked last.

// paintRow draws a value of the 2D inspector. The terrain keeps its steps,
// which stand for whole sizes of its ground.
func (e *studio) paintRow(p painter, r image.Rectangle, id uuid.UUID, row fieldRow, pair *[2]button) {
	s := &row.f.Schema
	st := e.store()
	obj, ok := st.Lookup(id)
	ct, known := st.Types().ByID(row.f.Component)
	if !ok || !known {
		return
	}
	if !e.flat || row.f.Component == terrain.TerrainComponentID {
		p.stepper(r, "", tidy(row.value()), 0, pair)
		return
	}
	key := partKey{comp: row.f.Component, field: s.ID, lane: row.f.Lane}
	name, field, tip := row.label(), row.component+"/"+row.name(), fieldTip(row.component, s)
	now, _ := ct.GetField(st.Get(obj, row.f.Component), s.ID)
	set := func(v core.Value) {
		label := "Set " + strings.ToLower(name)
		e.partsDone(label, e.setRow(id, row, v))
	}
	list := func(text string, open func(at image.Point)) {
		in := p.well(r, false)
		p.icon("chevron-down", in.Max.X-5, (r.Min.Y+r.Max.Y)/2, 10, theme.Quiet)
		p.text(image.Rect(in.Min.X, in.Min.Y, in.Max.X-14, in.Max.Y), text, theme.Small, theme.Bright, false)
		p.register(r, button{name: name, role: "combobox", field: field, value: text, tip: tip, do: func() {
			if err := e.partsBlocked(); err != nil {
				e.fail(err)
				return
			}
			open(image.Pt(r.Min.X, r.Max.Y+2))
			e.valuesMenu()
		}})
	}
	switch {
	case s.Kind == core.KindBool:
		p.switchControl(r, button{name: name, selected: now.Bool(), field: field, tip: tip, do: func() { set(core.BoolValue(!now.Bool())) }})
	case s.Enum != "" && s.Kind == core.KindUint:
		names := strings.Split(s.Enum, "|")
		text := fmt.Sprint(now.Uint())
		if now.Uint() < uint64(len(names)) {
			text = choiceLabel(names[now.Uint()])
		}
		list(text, func(at image.Point) {
			var items []popupItem
			for i, n := range names {
				icon := noIcon
				if uint64(i) == now.Uint() {
					icon = "check"
				}
				items = append(items, popupItem{action{icon: icon, label: choiceLabel(n)}, func() { set(core.UintValue(uint64(i))) }})
			}
			e.showMenu(name, at, items)
		})
	case s.Flags != "" && s.Kind == core.KindUint:
		list(flagText(s, now.Uint()), func(at image.Point) { e.flagMenu(name, at, s, key) })
	default:
		e.paintRowNumber(p, r, id, key, row, now)
	}
}

func (e *studio) paintRowNumber(p painter, r image.Rectangle, id uuid.UUID, key partKey, row fieldRow, now core.Value) {
	g := e.componentGesture()
	active := g != nil && g.part != nil && g.part.row != nil && g.part.key == key
	if active {
		now = g.part.now[id]
	}
	value := partText(&row.f, now)
	in := p.well(r, active)
	typing := active && g.typing
	if typing {
		value = g.line.shown()
		p.line(in, &g.line)
	} else {
		p.unitText(in, value, unitSign(&row.f.Schema))
	}
	p.register(r, button{name: row.label(), role: "textbox", field: row.component + "/" + row.name() + "/value", value: value, editing: typing, tip: fieldTip(row.component, &row.f.Schema),
		begin: func(pt image.Point) { e.beginRow(id, key, row, pt, false) },
		do:    func() { e.beginRow(id, key, row, image.Point{}, true) }})
}

// beginRow starts to drag or type a number of the 2D inspector.
func (e *studio) beginRow(id uuid.UUID, key partKey, row fieldRow, pt image.Point, keyboard bool) {
	e.beginPart(key, pt, keyboard, func(t *partEdit) {
		t.ids, t.row, t.f = []uuid.UUID{id}, &row, row.f
		t.old, t.now = map[uuid.UUID]core.Value{id: t.old[id]}, map[uuid.UUID]core.Value{id: t.old[id]}
	})
}

// rowDrag moves a length of a tile by steps of the grid, one every eight
// points, and other numbers as the 3D inspector does.
func (e *studio) rowDrag(t *partEdit, dx int) func(core.Value) (core.Value, error) {
	return func(old core.Value) (core.Value, error) {
		if t.f.Schema.Unit == "m" && e.snapping() {
			if dx/8 == 0 {
				return old, nil
			}
			return partSet(&t.f, old, partLane(old, t.f.Lane)+float64(dx/8)*e.step(t.f))
		}
		return partDrag(&t.f, old, dx)
	}
}
