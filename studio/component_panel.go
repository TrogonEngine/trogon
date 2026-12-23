package studio

import (
	"fmt"
	"image"
	"path"
	"strconv"
	"uuid"

	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/core/contracts/platform"
	"github.com/trogonengine/editor/browser"
	"github.com/trogonengine/editor/material"
	theme "github.com/trogonengine/ui/style/studio"
)

func slotID(f componentField) string { return "component/" + fieldNames[f] }

func (e *studio) paintComponents(p painter, sources, dock image.Rectangle) {
	n := e.current()
	g := e.componentGesture()
	ids := e.selection()
	st := e.store()
	hasMesh := true
	var mixed [len(fieldNames)]bool
	for _, id := range ids {
		obj, ok := st.Lookup(id)
		other, found := e.find(id)
		if !ok || !found || !st.Has(obj, gfx.MeshInstanceComponentID) {
			hasMesh = false
		}
		for i := range 3 {
			if n.local[i] != other.local[i] {
				mixed[i] = true
			}
		}
		for i := range 4 {
			if n.mesh.Color[i] != other.mesh.Color[i] {
				mixed[int(redChannel)+i] = true
				if i < 3 {
					mixed[swatch] = true
				}
			}
		}
		if n.mesh.Mesh != other.mesh.Mesh {
			mixed[meshSlot] = true
		}
		if n.mesh.Material != other.mesh.Material {
			mixed[materialSlot] = true
		}
	}
	var items []browser.Item
	if l := e.library; l != nil && l.group != nil && l.baker != nil {
		items = l.items
	}
	e.paintFieldSources(p, sources, items, hasMesh)
	y := p.panel(dock, "Fields", "")
	p.button(image.Rect(dock.Max.X-80, dock.Min.Y+5, dock.Max.X-8, dock.Min.Y+headH-5), action{label: "Back"}, button{field: "component/back", key: platform.KeyI, ctrl: true})
	x0, x1 := dock.Min.X+pad, dock.Max.X-pad
	title := n.name
	if len(ids) > 1 {
		title = fmt.Sprintf("%d objects", len(ids))
	}
	p.text(image.Rect(x0, y+4, x1, y+32), title, theme.Body, theme.Bright, true)
	y = p.section(dock, y+36, "Position", "Local · m")
	draw := func(f componentField, r image.Rectangle, label, value string, tint uint32) {
		active := g != nil && g.field == f
		if mixed[f] {
			value = "Mixed"
		}
		if active && g.typing {
			value = g.text + "|"
		}
		in := p.well(r, active)
		if f == swatch {
			p.box(image.Rect(in.Min.X, r.Min.Y+4, in.Min.X+34, r.Max.Y-4), 3, tint, theme.Bevel)
			in.Min.X += 44
		} else {
			p.text(image.Rect(in.Min.X, r.Min.Y, in.Min.X+18, r.Max.Y), label, theme.Small, tint, true)
			in.Min.X += 22
		}
		if active && g.typing {
			for len(value) > 1 && p.width(value, theme.Small, false) > in.Dx() {
				value = value[1:]
			}
		}
		p.text(in, value, theme.Small, theme.Bright, false)
		p.register(r, button{name: fieldNames[f], field: slotID(f), value: value, editing: active && g.typing,
			begin: func(pt image.Point) { e.beginField(f, pt, browser.Item{}, false) },
			do:    func() { e.beginField(f, image.Point{}, browser.Item{}, true) }})
	}
	number := func(v float32) string { return strconv.FormatFloat(float64(v), 'g', 6, 32) }
	for i, tint := range []uint32{theme.AxisX, theme.AxisY, theme.AxisZ} {
		draw(componentField(i), image.Rect(x0, y, x1, y+ctlH), "XYZ"[i:i+1], number(n.local[i]), tint)
		y += ctlH + 4
	}
	if !hasMesh {
		p.paragraph(x0, x1, y+14, "Select a mesh to edit its colour and asset references.", theme.Quiet, 4)
		return
	}
	c := n.mesh.Color
	strength := max(1, c[0], c[1], c[2])
	tint := uint32(material.SRGB(c[0]/strength))<<16 | uint32(material.SRGB(c[1]/strength))<<8 | uint32(material.SRGB(c[2]/strength))
	note := "Linear RGBA"
	if strength > 1 {
		note = "HDR ×" + number(strength)
	}
	y = p.section(dock, y+4, "Colour", note)
	draw(swatch, image.Rect(x0, y, x1, y+ctlH), "", fmt.Sprintf("#%06X", tint), tint)
	y += ctlH + 4
	for i, fg := range []uint32{theme.AxisX, theme.AxisY, theme.AxisZ, theme.Soft} {
		split := (x0 + x1) / 2
		a, b := x0, split-2
		if i%2 != 0 {
			a, b = split+2, x1
		}
		draw(redChannel+componentField(i), image.Rect(a, y, b, y+ctlH), "RGBA"[i:i+1], number(c[i]), fg)
		if i%2 != 0 {
			y += ctlH + 4
		}
	}
	y = p.section(dock, y+4, "References", "Drop here")
	for f, id := range meshReferences(n.mesh) {
		field := meshSlot + componentField(f)
		value := id.String()[:8]
		if id == (uuid.UUID{}) {
			value = "Default"
		}
		if e.library != nil {
			if name, ok := e.library.sourceNames[id]; ok {
				value = name
			}
		}
		if mixed[field] {
			value = "Mixed"
		}
		hover := g != nil && g.field == field && g.hover
		if hover {
			value = path.Base(g.item.Path)
		}
		r := image.Rect(x0, y, x1, y+ctlH)
		in := p.well(r, hover)
		p.text(image.Rect(in.Min.X, y, in.Min.X+68, r.Max.Y), fieldNames[field], theme.Small, theme.Quiet, false)
		in.Min.X += 72
		p.text(in, value, theme.Small, theme.Bright, false)
		p.register(r, button{name: fieldNames[field], field: slotID(field), value: value, do: func() { e.status = "Drag a matching source from the left or activate its row" }})
		y += ctlH + 4
	}
	if !mixed[materialSlot] && n.mesh.Material != (uuid.UUID{}) && y+ctlH <= dock.Max.Y {
		id := n.mesh.Material
		p.button(image.Rect(x0, y, x1, y+ctlH), action{label: "Material graph"}, button{field: "component/graph", do: func() { e.openSurface(id) }})
		y += ctlH + 4
	}
	if len(ids) == 1 && n.mesh.Mesh != (uuid.UUID{}) && y+ctlH <= dock.Max.Y {
		active := e.propBrush == n.id
		p.button(image.Rect(x0, y, x1-72, y+ctlH), action{label: map[bool]string{true: "Stop painting", false: "Paint props"}[active], primary: active}, button{field: "component/brush", do: func() {
			e.propBrush = n.id
			e.status = "Click the ground to paint a patch · Ctrl+Z undoes a stamp"
			if active {
				e.propBrush = uuid.UUID{}
				e.status = "Prop brush off"
			}
		}})
		p.button(image.Rect(x1-68, y, x1, y+ctlH), action{label: []string{"1.5 m", "3 m", "6 m"}[e.brushSize]}, button{field: "component/brush-radius", do: func() { e.brushSize = (e.brushSize + 1) % 3 }})
		y += ctlH + 4
		if active && y+ctlH <= dock.Max.Y {
			mode := brushModes[e.brushMode]
			p.button(image.Rect(x0, y, x1, y+ctlH), action{label: fmt.Sprintf("%s · %.2f m gap", mode.name, mode.spacing)}, button{field: "component/brush-mode", do: func() { e.brushMode = (e.brushMode + 1) % len(brushModes) }})
			y += ctlH + 4
		}
	}
	if y+44 <= dock.Max.Y {
		p.paragraph(x0, x1, y+8, "Drag a value to adjust it. Click to type, then press Enter.", theme.Quiet, 3)
	}
}

func meshReferences(m gfx.MeshInstance) [2]uuid.UUID { return [2]uuid.UUID{m.Mesh, m.Material} }

func (e *studio) paintFieldSources(p painter, dock image.Rectangle, items []browser.Item, enabled bool) {
	y := p.panel(dock, "Asset sources", fmt.Sprint(len(items)))
	x0, x1 := dock.Min.X+pad, dock.Max.X-pad
	if !enabled || len(items) == 0 {
		text := "Add glTF or material files to the project assets folder."
		if !enabled {
			text = "Go back to the hierarchy and select a mesh."
		}
		p.paragraph(x0, x1, y+12, text, theme.Quiet, 5)
		return
	}
	y = p.paragraph(x0, x1, y+10, "Drag a source onto a reference in Fields.", theme.Quiet, 3) + 10
	count := max(1, (dock.Max.Y-y-ctlH-2*pad)/rowH)
	start := min(e.sourceTop, max(0, len(items)-count))
	end := min(len(items), start+count)
	for _, it := range items[start:end] {
		f := meshSlot
		if it.Importer == "material" {
			f = materialSlot
		}
		p.row(image.Rect(dock.Min.X+6, y, dock.Max.X-6, y+rowH-2), entryRow{label: it.Path, note: fieldNames[f]}, button{field: "source/" + it.ID.String(),
			begin: func(pt image.Point) { e.beginField(f, pt, it, false) },
			do:    func() { e.beginField(f, image.Point{}, it, true) }})
		y += rowH
	}
	if len(items) > count {
		y = dock.Max.Y - pad - ctlH
		mid := (x0 + x1) / 2
		p.button(image.Rect(x0, y, mid-2, y+ctlH), action{label: "Previous", off: start == 0}, button{field: "source/prev", do: func() { e.sourceTop = max(0, start-count) }})
		p.button(image.Rect(mid+2, y, x1, y+ctlH), action{label: "Next", off: end == len(items)}, button{field: "source/next", do: func() { e.sourceTop = end }})
	}
}
