package studio

import (
	"fmt"
	"image"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/panels/inspector"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

type prefabPanel struct {
	doc        *document.Document
	id         uuid.UUID
	index, top int
	plan       *document.Promotion
}

type prefabProperty struct {
	ref   core.FieldRef
	name  string
	value document.PrefabField
	lanes []inspector.Field
}

func (e *studio) prefabProperties(id uuid.UUID) []prefabProperty {
	var rows []prefabProperty
	st := e.store()
	for _, f := range inspector.Common(st, []uuid.UUID{id}) {
		if f.Lane == inspector.ColourLane {
			continue
		}
		ref := core.FieldRef{Entity: id, Component: f.Component, Field: f.Schema.ID}
		if len(rows) == 0 || rows[len(rows)-1].ref != ref {
			v, ok := e.scene.Document.PrefabField(ref)
			if !ok {
				continue
			}
			ct, _ := st.Types().ByID(f.Component)
			rows = append(rows, prefabProperty{ref: ref, name: ct.Name() + " / " + f.Schema.Name, value: v})
		}
		row := &rows[len(rows)-1]
		row.lanes = append(row.lanes, f)
	}
	// Keep navigation stable when a local change is reverted.
	slices.SortStableFunc(rows, func(a, b prefabProperty) int {
		if a.lanes[0].Schema.Colour == b.lanes[0].Schema.Colour {
			return 0
		}
		if a.lanes[0].Schema.Colour {
			return -1
		}
		return 1
	})
	return rows
}

func prefabValue(v core.Value) string {
	if v.Kind() == 0 {
		return "Inherited"
	}
	return string(world.AppendJSONValue(nil, v))
}

// The inspector follows one whole property. Vector channels edit one
// value, so Revert and Promote always operate on that same property.
func (e *studio) paintPrefab(p painter, dock image.Rectangle, y int) (int, bool) {
	if e.scene == nil || e.scene.Document == nil {
		return y, false
	}
	doc, id := e.scene.Document, e.current().id
	ui := &e.prefab
	if ui.doc != doc || ui.id != id || e.play != nil || len(e.group) > 1 || e.conflict != nil {
		*ui = prefabPanel{}
	}
	if !doc.IsInstance(id) || e.play != nil || len(e.group) > 1 || e.conflict != nil {
		return y, false
	}
	x0, x1 := dock.Min.X+pad, dock.Max.X-pad
	buttonAt := func(x, end, y int, field, label string, off, primary bool, fn func()) {
		p.button(image.Rect(x, y, end, y+ctlH), action{label: label, off: off, primary: primary}, button{field: "prefab/" + field, do: fn})
	}
	if ui.doc == nil {
		buttonAt(x0, x1, y, "open", "Prefab properties", false, false, func() { *ui = prefabPanel{doc: doc, id: id} })
		return y + ctlH + 8, false
	}
	if ui.plan != nil {
		plan := ui.plan
		y = p.heading(dock, y, "Update source", fmt.Sprintf("%d uses", len(plan.Instances)))
		y = p.paragraph(x0, x1, y, plan.Path, theme.Bright, 2)
		y = p.pair(x0, x1, y, "Base", prefabValue(plan.Field.Base), theme.Soft)
		y = p.pair(x0, x1, y, "New", prefabValue(plan.Field.Resolved), theme.Jade) + 8
		steps := max(1, (dock.Max.Y-y-2*ctlH-pad-24)/43)
		ui.top = min(ui.top, max(0, len(plan.Instances)-1))
		end := min(ui.top+steps, len(plan.Instances))
		for _, v := range plan.Instances[ui.top:end] {
			label, color := "Inherits", uint32(theme.Jade)
			if v.Selected {
				label, color = "Source edit", theme.Bright
			} else if v.Before == v.After {
				label, color = "Unchanged", theme.Quiet
			}
			p.hline(x0, x1, y, theme.Seam)
			p.text(image.Rect(x0, y+1, x1, y+21), v.Scene, theme.Small, theme.Soft, false)
			name := v.Entity.String()[:12]
			if v.Name != "" {
				name = v.Name + " · " + v.Entity.String()[:4]
			}
			p.text(image.Rect(x0, y+20, x1-86, y+40), name, theme.Small, theme.Quiet, false)
			p.put(image.Rect(x1-84, y+20, x1, y+40), label, theme.Small, color, false, alignRight)
			y += 43
		}
		y += 4
		buttonAt(x0, x0+36, y, "back", "‹", ui.top == 0, false, func() { ui.top = max(0, ui.top-steps) })
		buttonAt(x1-36, x1, y, "more", "›", end == len(plan.Instances), false, func() { ui.top = end })
		p.put(image.Rect(x0+38, y, x1-38, y+ctlH), fmt.Sprintf("%d–%d of %d", ui.top+1, end, len(plan.Instances)), theme.Small, theme.Soft, false, alignMid)
		y += ctlH + 8
		mid := (x0 + x1) / 2
		buttonAt(x0, mid-3, y, "cancel", "Cancel", false, false, func() { ui.plan = nil })
		buttonAt(mid+3, x1, y, "apply", "Promote", false, true, func() {
			ui.plan = nil
			if err := doc.Promote(*plan); err != nil {
				e.fail(err)
				return
			}
			e.status = "Source updated    /    " + plan.Path + "    /    Save to write"
			e.refresh(id)
			e.remember()
		})
		return y, true
	}
	rows := e.prefabProperties(id)
	buttonAt(x0, x1, y, "close", "Back to inspector", false, false, func() { *ui = prefabPanel{} })
	y += ctlH + 8
	if len(rows) == 0 {
		p.paragraph(x0, x1, y, "This member has no inherited properties.", theme.Quiet, 3)
		return y, true
	}
	ui.index = min(ui.index, len(rows)-1)
	row := rows[ui.index]
	buttonAt(x0, x0+36, y, "prev", "‹", ui.index == 0, false, func() { ui.index-- })
	buttonAt(x1-36, x1, y, "next", "›", ui.index+1 == len(rows), false, func() { ui.index++ })
	p.put(image.Rect(x0+38, y, x1-38, y+ctlH), fmt.Sprintf("Property %d of %d", ui.index+1, len(rows)), theme.Small, theme.Soft, false, alignMid)
	y = p.heading(dock, y+ctlH+5, row.name, "")
	y = p.pair(x0, x1, y, "Base", prefabValue(row.value.Base), theme.Soft)
	y = p.pair(x0, x1, y, "Local", prefabValue(row.value.Local), theme.Jade)
	y = p.pair(x0, x1, y, "Resolved", prefabValue(row.value.Resolved), theme.Bright) + 10
	if !row.value.Editable {
		p.paragraph(x0, x1, y, "Reference values use prefab-local IDs and are read-only.", theme.Quiet, 3)
		return y, true
	}
	if k := row.value.Base.Kind(); k != core.KindText && k != core.KindArray {
		for i, f := range row.lanes {
			axis := ""
			if len(row.lanes) > 1 {
				axis = "XYZW"[i : i+1]
			}
			if f.Schema.Colour {
				axis = "RGBA"[i : i+1]
			}
			var pair [2]button
			for j, dir := range []int{-1, 1} {
				pair[j] = button{field: "prefab/" + row.name + "/" + axis, step: dir, do: func() {
					if err := e.nudge(id, fieldRow{component: row.name, f: f}, dir); err != nil {
						e.fail(err)
						return
					}
					e.refresh(id)
					e.remember()
				}}
			}
			at := image.Rect(x0, y, x1, y+ctlH)
			if n, ok := e.rowNumber(id, fieldRow{component: row.name, f: f}); ok {
				p.stepNumber(at, axis, tidy(f.Value), theme.Jade, &pair, n)
			} else {
				p.stepper(at, axis, tidy(f.Value), theme.Jade, &pair)
			}
			y += ctlH + 4
		}
	}
	y += 4
	mid := (x0 + x1) / 2
	buttonAt(x0, mid-3, y, "revert", "Revert", !row.value.Overridden, false, func() {
		if err := doc.Revert(row.ref); err != nil {
			e.fail(err)
			return
		}
		e.refresh(id)
		e.remember()
		e.status = "Reverted    /    " + row.name
	})
	buttonAt(mid+3, x1, y, "review", "Review", !row.value.Overridden || row.value.Base == row.value.Resolved, true, func() {
		plan, err := doc.ReviewPromotion(row.ref)
		if err != nil {
			e.fail(err)
			return
		}
		ui.plan, ui.top = &plan, 0
	})
	return y, true
}
