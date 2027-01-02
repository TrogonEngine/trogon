package studio

import (
	"fmt"
	"image"
	"slices"
	"strings"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

type reimportView struct {
	review      *character.ReimportReview
	items       []character.ReimportItem
	changes     map[int]string
	index, line int
	preview     *character.ReimportPreview
	lines       []character.Line
	sample      *character.Audition
	mesh        characterMesh
	note        string
}

func (e *studio) reviewCharacter() {
	c := &e.char
	if !c.on || c.clips != nil || e.play != nil {
		return
	}
	review, err := c.ed.ReviewReimport()
	if err != nil {
		e.fail(err)
		return
	}
	items := review.Items()
	if len(items) == 0 {
		e.status = "No references to review"
		return
	}
	c.reimport = &reimportView{review: review, items: items, changes: map[int]string{}}
	e.status = "Review character references"
	e.redraw()
}

func (v *reimportView) choose(step int) {
	choices := v.items[v.index].Choices
	i := (slices.Index(choices, v.changes[v.index]) + 1 + step + len(choices) + 1) % (len(choices) + 1)
	if i == 0 {
		delete(v.changes, v.index)
	} else {
		v.changes[v.index] = choices[i-1]
	}
	v.preview, v.sample, v.lines, v.note = nil, nil, nil, ""
	v.mesh = characterMesh{}
}

func (v *reimportView) seekLine(i int) {
	a, err := v.preview.Audition(v.lines[i].ID)
	if err != nil {
		v.preview = nil
		v.note = err.Error()
		return
	}
	v.line, v.sample = i, a
}

func (v *reimportView) simulate() {
	result, err := v.review.Simulate(v.changes)
	if err != nil {
		v.note = err.Error()
		v.preview = nil
		return
	}
	v.preview = result
	v.lines = result.Preset().Lines
	v.note = fmt.Sprintf("%d parts and %d lines assembled.", len(result.Assembly().Parts), len(v.lines))
	if len(v.lines) > 0 {
		v.seekLine(0)
	}
}

func (e *studio) reimportKey(k platform.Key, ctrl bool) {
	if ctrl {
		return
	}
	v := e.char.reimport
	switch k {
	case platform.KeyEscape:
		e.char.reimport = nil
		e.status = "Reimport cancelled"
	case platform.KeyUp:
		v.index = (v.index + len(v.items) - 1) % len(v.items)
	case platform.KeyDown:
		v.index = (v.index + 1) % len(v.items)
	case platform.KeyLeft:
		v.choose(-1)
	case platform.KeyRight:
		v.choose(1)
	case platform.KeyEnter:
		v.simulate()
	}
}

func (e *studio) paintReimport(p painter, left, mid, right image.Rectangle) {
	c := &e.char
	v := c.reimport
	y := p.panel(left, "References", fmt.Sprint(len(v.items))) + 6
	x, z, end := left.Min.X+pad, left.Max.X-pad, left.Max.Y-pad
	room := max(1, (end-y-ctlH-8)/rowH)
	first := v.index / room * room
	for i := first; i < min(first+room, len(v.items)); i++ {
		item := v.items[i]
		icon := "check"
		if item.Changed {
			icon = "refresh"
		}
		if item.Missing {
			icon = "warning"
		}
		if v.changes[i] != "" {
			icon = "refresh"
		}
		p.row(image.Rect(left.Min.X+6, y, left.Max.X-7, y+rowH-2), entryRow{icon: icon, label: item.Name, note: item.Kind, selected: i == v.index}, button{field: fmt.Sprintf("reimport/item/%d", i), do: func() { v.index = i }})
		y += rowH
	}
	step := func(x, z, y int, id, value string, change func(int)) {
		var pair [2]button
		for k, d := range []int{-1, 1} {
			pair[k] = button{field: "reimport/" + id, step: d, do: func() { change(d) }}
		}
		p.stepper(image.Rect(x, y, z, y+ctlH), "", value, 0, &pair)
	}
	step(x, z, end-ctlH, "reference", fmt.Sprintf("%d / %d", v.index+1, len(v.items)), func(d int) { v.index = (v.index + len(v.items) + d) % len(v.items) })

	item := v.items[v.index]
	y = p.panel(mid, item.Kind, "") + 10
	x, z = mid.Min.X+pad, mid.Max.X-pad
	label, col := "Available", uint32(theme.Jade)
	if item.Changed {
		label, col = "Differs from file", theme.Warn
	}
	if item.Missing {
		label, col = "Missing", theme.Danger
	}
	if item.Kind == "Clip" && item.Missing {
		label = "Source missing"
	}
	y = p.pair(x, z, y, "Source", label, col)
	y = p.paragraph(x, z, y+6, item.Name, theme.Bright, 4)
	y = p.section(mid, y+12, "Used by", fmt.Sprint(len(item.Uses)))
	y = p.paragraph(x, z, y, strings.Join(item.Uses, "   ·   "), theme.Soft, 6)
	y = p.section(mid, y+12, "Replacement", "")
	value := v.changes[v.index]
	if value == "" {
		value = "Keep current"
		if item.Missing {
			value = "Choose replacement"
		}
		if item.Kind == "Clip" {
			value = "Keep embedded clip"
		}
	}
	if len(item.Choices) > 0 {
		step(x, z, y, "replacement", value, v.choose)
	} else {
		p.paragraph(x, z, y, "Nothing here fits. Import a file that has this part, or keep the reference.", theme.Quiet, 2)
	}
	if len(item.Choices) > 0 && p.width(value, theme.Small, false) > z-x-2*stepW-20 {
		p.paragraph(x, z, y+ctlH+6, value, theme.Soft, 4)
	}

	view := e.viewRect(p.size)
	if v.preview != nil {
		e.drawCharacter(p, view, v.preview.Assembly(), v.sample, &v.mesh, c.slotID())
	} else {
		y = p.panel(view, "Character preview", "") + pad
		p.paragraph(view.Min.X+pad, view.Max.X-pad, y, "Choose replacements, then simulate to check the whole character.", theme.Quiet, 6)
	}

	y = p.panel(right, "Reimport", fmt.Sprintf("%d edits", len(v.changes))) + pad
	x, z = right.Min.X+pad, right.Max.X-pad
	p.button(image.Rect(x, y, z, y+ctlH), action{label: "Simulate", key: "Enter"}, button{field: "reimport/simulate", do: v.simulate})
	y += ctlH + 10
	if v.preview != nil {
		y = p.paragraph(x, z, y, v.note, theme.Jade, 3)
		if a := v.sample; a != nil {
			y = p.section(right, y+10, "Dialogue", "")
			step(x, z, y, "line", a.Line().ID, func(d int) { v.seekLine((v.line + len(v.lines) + d) % len(v.lines)) })
			y += ctlH + 5
			step(x, z, y, "time", clock(a.Cursor()), func(d int) { a.Seek(a.Cursor() + time.Duration(d)*100*time.Millisecond) })
			y = p.pair(x, z, y+ctlH+6, "Viseme", a.Viseme(), theme.Jade)
		}
	} else if v.note != "" {
		y = p.paragraph(x, z, y, v.note, theme.Danger, 7)
	}
	p.paragraph(x, z, y+12, "Apply saves this preset, including pending edits. Model and clip files stay unchanged.", theme.Soft, 5)
	p.button(image.Rect(x, end-2*ctlH-6, z, end-ctlH-6), action{label: "Apply and save", off: v.preview == nil, primary: true}, button{field: "reimport/confirm", do: func() {
		if v.preview == nil {
			return
		}
		if err := v.preview.Confirm(); err != nil {
			v.note = err.Error()
			v.preview = nil
			return
		}
		c.reimport = nil
		c.pick = map[string]int{}
		c.problem = ""
		e.status = "Saved reimport    /    " + c.ed.Path()
	}})
	p.button(image.Rect(x, end-ctlH, z, end), action{label: "Cancel", key: "Esc"}, button{field: "reimport/cancel", do: func() { e.reimportKey(platform.KeyEscape, false) }})
}
