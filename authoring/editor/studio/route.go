package studio

import (
	"fmt"
	"image"
	"slices"
	"strconv"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// Hold selection is UI state. Only changing an input, duration or list
// records a document edit. Always read the latest route before a change.
func (e *studio) editRoute(field string, dir int) {
	if err := e.changeRoute(field, dir, nil); err != nil {
		e.fail(err)
	}
}

// changeRoute takes a step, or sets the ticks of a hold to a typed value.
func (e *studio) changeRoute(field string, dir int, to *float64) error {
	if !e.flat || e.play != nil || e.conflict != nil || e.current().role != map2d.Player {
		return nil
	}
	d := e.scene.Document
	r, err := map2d.ReadRoute(d)
	if err != nil {
		return err
	}
	at := min(e.holdIndex, len(r)-1)
	next := at
	switch field {
	case "hold":
		e.holdIndex = (at + dir + len(r)) % len(r)
		return nil
	case "ticks":
		r[at].Ticks += dir
		if to != nil {
			r[at].Ticks = int(*to)
		}
	case "input":
		i := slices.Index(routeInputs, r[at].Input)
		r[at].Input = routeInputs[(i+dir+len(routeInputs))%len(routeInputs)]
	case "insert":
		if len(r) >= map2d.MaxHolds {
			return nil
		}
		next++
		r = slices.Insert(r, next, map2d.Hold{Ticks: 60})
	case "remove":
		if len(r) == 1 {
			return nil
		}
		r = slices.Delete(r, at, at+1)
		next = min(at, len(r)-1)
	default:
		return nil
	}
	if err := map2d.SetRoute(d, r); err != nil {
		return err
	}
	e.holdIndex = next
	e.status = fmt.Sprintf("Edited route    /    %d ticks", r.Len())
	e.remember()
	return nil
}

var routeInputs = []map2d.Input{
	0, map2d.Left, map2d.Right,
	map2d.Jump, map2d.Left | map2d.Jump, map2d.Right | map2d.Jump,
	map2d.Drop, map2d.Left | map2d.Drop, map2d.Right | map2d.Drop,
}

var routeNames = [...]string{
	0: "Wait", map2d.Left: "Left", map2d.Right: "Right",
	map2d.Jump: "Jump", map2d.Left | map2d.Jump: "Left + jump", map2d.Right | map2d.Jump: "Right + jump",
	map2d.Drop: "Drop", map2d.Left | map2d.Drop: "Left + drop", map2d.Right | map2d.Drop: "Right + drop",
}

func (e *studio) paintRoute(p painter, dock image.Rectangle, y int) int {
	r, err := map2d.ReadRoute(e.scene.Document)
	if err != nil {
		p.paragraph(dock.Min.X+pad, dock.Max.X-pad, y, err.Error(), theme.Danger, 3)
		return y + 60
	}
	e.holdIndex = min(e.holdIndex, len(r)-1)
	h := r[e.holdIndex]
	y = p.section(dock, y, "Play route", fmt.Sprintf("%d ticks at 60 Hz", r.Len()))
	x0, x1 := dock.Min.X+pad, dock.Max.X-pad
	makeButton := func(field string, dir int) button {
		return button{field: "route/" + field, step: dir, do: func() { e.editRoute(field, dir) }}
	}
	row := func(field, label, value string, typed ...number) {
		x := x0 + (x1-x0)/3
		p.text(image.Rect(x0, y, x, y+ctlH), label, theme.Small, theme.Quiet, false)
		pair := [2]button{makeButton(field, -1), makeButton(field, 1)}
		if at := image.Rect(x, y, x1, y+ctlH); len(typed) > 0 {
			p.stepNumber(at, "", value, 0, &pair, typed[0])
		} else {
			p.stepper(at, "", value, 0, &pair)
		}
		y += ctlH + 3
	}
	row("hold", "Hold", fmt.Sprintf("%d of %d", e.holdIndex+1, len(r)))
	row("input", "Input", routeNames[h.Input])
	row("ticks", "Ticks", strconv.Itoa(h.Ticks), number{now: float64(h.Ticks), lo: 1, hi: float64(map2d.MaxTicks - int(r.Len()) + h.Ticks), whole: true,
		set: func(v float64) error { return e.changeRoute("ticks", 0, &v) }})
	mid := (x0 + x1) / 2
	p.button(image.Rect(x0, y, mid-2, y+ctlH), action{label: "Insert hold", off: len(r) == map2d.MaxHolds}, makeButton("insert", 1))
	p.button(image.Rect(mid+2, y, x1, y+ctlH), action{label: "Remove", off: len(r) == 1}, makeButton("remove", -1))
	y += ctlH + 4
	p.button(image.Rect(x0, y, x1, y+ctlH), action{icon: "play", label: "Record route"}, button{field: "route/record", do: e.recordRoute})
	y += ctlH + 4
	pinned := e.compare.scene == e.scene && e.compare.base != nil
	label := "Pin route"
	if pinned {
		label = "Replace base"
	}
	p.button(image.Rect(x0, y, mid-2, y+ctlH), action{label: label}, button{field: "route/base", do: e.pinRoute})
	p.button(image.Rect(mid+2, y, x1, y+ctlH), action{label: "Compare", off: !pinned}, button{field: "route/compare", do: e.compareRoute})
	return y + ctlH + 8
}
