package studio

import (
	"errors"
	"fmt"
	"image"
	"math"
	"slices"

	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

type rigEditor struct {
	hierarchy *hierarchyView
	joint     string
	library   []string
	candidate int
}

func (e *studio) openRig() error {
	c := &e.char
	if err := c.ed.Problem(); err != nil {
		return err
	}
	v := &rigEditor{}
	c.rig = v
	e.status = "Edit rig    /    " + c.ed.Preset().Rig.ID
	return e.refreshRig()
}

// Re-read library metadata after slot changes and history navigation only.
func (e *studio) refreshRig() error {
	c := &e.char
	c.slotID()
	if err := c.ed.Problem(); err != nil {
		c.rig = nil
		return err
	}
	v := c.rig
	if joints := c.ed.Assembly().Joints; !slices.Contains(joints, v.joint) {
		v.joint = ""
		if len(joints) == 0 {
			v.hierarchy = nil
		}
		if len(joints) > 0 {
			v.joint = joints[0]
		}
	}
	var err error
	v.library, err = c.ed.LibrarySlots()
	v.candidate = 0
	return err
}

func (e *studio) rigKey(key platform.Key, ctrl bool) error {
	c := &e.char
	v := c.rig
	if ctrl {
		var err error
		switch key {
		case platform.KeyS:
			e.save()
			return nil
		case platform.KeyZ:
			err = c.ed.Undo()
		case platform.KeyY:
			err = c.ed.Redo()
		default:
			return nil
		}
		if err != nil {
			return err
		}
		e.status = "Edit rig    /    " + c.ed.Path()
		return e.refreshRig()
	}
	if v.hierarchy != nil {
		switch key {
		case platform.KeyEscape, platform.KeyR:
			v.hierarchy = nil
			return nil
		case platform.KeyUp:
			key = platform.KeyLeft
		case platform.KeyTab, platform.KeyDown:
			key = platform.KeyRight
		}
	} else if key == platform.KeyMinus || key == platform.KeyEqual || key == platform.Key0 {
		return e.adjustLength(key)
	}
	n := len(c.ed.Preset().Rig.Slots)
	switch key {
	case platform.KeyR, platform.KeyEscape:
		c.rig = nil
		e.status = "Character    /    " + c.ed.Path()
	case platform.KeyUp:
		c.slot = (c.slot + n - 1) % n
	case platform.KeyDown, platform.KeyTab:
		c.slot = (c.slot + 1) % n
	case platform.KeyLeft, platform.KeyRight:
		joints := c.ed.Assembly().Joints
		if len(joints) > 0 {
			d := 1
			if key == platform.KeyLeft {
				d = -1
			}
			v.joint = joints[(slices.Index(joints, v.joint)+d+len(joints))%len(joints)]
		}
	}
	return nil
}

func (e *studio) adjustLength(key platform.Key) error {
	c := &e.char
	j := c.rig.joint
	value, ok := c.ed.Assembly().BoneLength(j)
	if !ok {
		return fmt.Errorf("select a joint with a nonzero parent offset")
	}
	switch key {
	case platform.KeyMinus:
		value -= 5
	case platform.KeyEqual:
		value += 5
	case platform.Key0:
		value = 100
	}
	return e.setLength(value)
}

func (e *studio) setLength(value float64) error {
	j := e.char.rig.joint
	if err := e.char.ed.SetBoneLength(j, value); err != nil {
		return err
	}
	e.status = fmt.Sprintf("%s length    /    %.1f%%    /    0 resets length", j, value)
	return nil
}

// rigTyped is rigChange for a typed number, whose field shows the error.
func (e *studio) rigTyped(err error) error {
	if err == nil {
		e.rigChange(nil)
	}
	return err
}

func (e *studio) rigChange(err error) bool {
	if err != nil {
		e.fail(err)
		return false
	}
	e.status = "Rig updated    /    " + e.char.ed.Path()
	return true
}

func (e *studio) paintRig(p painter, left, mid, right image.Rectangle) {
	c := &e.char
	v, ed := c.rig, c.ed
	asm := ed.Assembly()
	view := e.viewRect(p.size)
	e.paintFigure(p, view)
	if (c.mesh.img != nil || e.figures.active) && len(c.mesh.sources) > 0 && c.mesh.problem() == nil {
		c.mesh.paintJoints(p, view, v)
	}
	if v.hierarchy != nil {
		e.paintHierarchy(p, left, mid, right)
		return
	}
	slots := ed.Preset().Rig.Slots
	s := slots[c.slot]
	y := p.panel(left, "Rig slots", asm.Rig.ID) + 6
	x, z, end := left.Min.X+pad, left.Max.X-pad, left.Max.Y-pad
	room := max(1, (end-y-115)/rowH)
	first := c.slot / room * room
	for i := first; i < min(first+room, len(slots)); i++ {
		slot := slots[i]
		note := "required"
		if slot.Optional {
			note = "optional"
		}
		p.row(image.Rect(left.Min.X+6, y, left.Max.X-7, y+rowH-2), entryRow{icon: "tile", label: humanize(slot.ID), note: note, selected: i == c.slot}, button{field: "rig/slot/" + slot.ID, do: func() { c.slot = i }})
		y += rowH
	}
	y = p.section(left, y+8, "Library slots", "")
	if n := len(v.library); n > 0 {
		id := v.library[v.candidate]
		var pair [2]button
		for i, d := range []int{-1, 1} {
			pair[i] = button{field: "rig/library", step: d, do: func() { v.candidate = (v.candidate + n + d) % n }}
		}
		p.stepper(image.Rect(x, y, z, y+ctlH), "", id, 0, &pair)
		y += ctlH + 5
		p.button(image.Rect(x, y, z, y+ctlH), action{label: "Add slot", icon: "add"}, button{field: "rig/add", do: func() {
			if e.rigChange(ed.AddSlot(id)) {
				c.slot = len(slots)
				e.rigChange(e.refreshRig())
			}
		}})
	} else {
		p.paragraph(x, z, y, "The parts of this project have no more slots.", theme.Quiet, 3)
	}

	y = p.panel(mid, "Slot", s.ID) + 8
	x, z, end = mid.Min.X+pad, mid.Max.X-pad, mid.Max.Y-pad
	part, filled := asm.Slot(s.ID)
	name := "None"
	if filled {
		_, name, _ = character.SplitPart(part.ID)
	}
	y = p.pair(x, z, y, "Part", name, theme.Bright)
	p.text(image.Rect(x, y, x+120, y+ctlH), "Optional", theme.Body, theme.Soft, false)
	p.switchControl(image.Rect(z-46, y, z, y+ctlH), button{name: "Optional", selected: s.Optional, field: "rig/optional", do: func() { e.rigChange(ed.SetSlot(s.ID, !s.Optional, s.Attach)) }})
	y = p.section(mid, y+ctlH+8, "Attachment", "")
	attach := s.Attach
	if attach == "" {
		attach = "Skin only"
	}
	y = p.pair(x, z, y, "Current", attach, theme.Jade) + 6
	p.button(image.Rect(x, y, z, y+ctlH), action{label: "Use " + v.joint, off: v.joint == "" || v.joint == s.Attach}, button{field: "rig/attach", do: func() { e.rigChange(ed.SetSlot(s.ID, s.Optional, v.joint)) }})
	y += ctlH + 5
	p.button(image.Rect(x, y, z, y+ctlH), action{label: "Require skin only", off: s.Attach == ""}, button{field: "rig/skin", do: func() { e.rigChange(ed.SetSlot(s.ID, s.Optional, "")) }})
	y += ctlH + 8
	y = p.section(mid, y, "Slot order", fmt.Sprintf("%d / %d", c.slot+1, len(slots)))
	for i, d := range []int{-1, 1} {
		dest := c.slot + d
		u := x + i*((z-x)/2+2)
		p.button(image.Rect(u, y, u+(z-x)/2-2, y+ctlH), action{label: []string{"Earlier", "Later"}[i], off: dest < 0 || dest >= len(slots)}, button{field: "rig/move", step: d, do: func() {
			if e.rigChange(ed.MoveSlot(s.ID, dest)) {
				c.slot = dest
			}
		}})
	}
	y += ctlH + 5
	p.button(image.Rect(x, y, z, y+ctlH), action{label: "Remove empty slot", off: filled}, button{field: "rig/remove", do: func() {
		if e.rigChange(ed.RemoveSlot(s.ID)) {
			e.rigChange(e.refreshRig())
		}
	}})
	p.button(image.Rect(x, end-ctlH, z, end), action{label: "Done", primary: true, key: "Esc"}, press(platform.KeyEscape, false))
	e.paintJointPanel(p, right)
}

func (e *studio) paintJointPanel(p painter, r image.Rectangle) {
	c := &e.char
	v, ed := c.rig, c.ed
	joints := ed.Assembly().Joints
	y := p.panel(r, "Skeleton", fmt.Sprint(len(joints))) + 6
	x, z := r.Min.X+pad, r.Max.X-pad
	if len(joints) == 0 {
		p.paragraph(x, z, y, "No named joints. Name the bones of the model and import it again.", theme.Quiet, 2)
		return
	}
	length, adjustable := ed.Assembly().BoneLength(v.joint)
	controls := 369
	if adjustable {
		controls += ctlH + 4
	}
	room := max(1, (r.Max.Y-y-controls)/rowH)
	first := slices.Index(joints, v.joint) / room * room
	for _, j := range joints[first:min(first+room, len(joints))] {
		note := ""
		if _, ok := ed.Preset().Offsets[j]; ok {
			note = "edited"
		}
		p.row(image.Rect(r.Min.X+6, y, r.Max.X-7, y+rowH-2), entryRow{icon: "person", label: j, note: note, selected: j == v.joint}, button{field: "rig/joint/" + j, do: func() { v.joint = j }})
		y += rowH
	}
	j := v.joint
	y = p.section(r, y+8, "Base pose", j)
	o := ed.Preset().Offsets[j]
	if adjustable {
		p.text(image.Rect(x, y, x+50, y+ctlH), "Length", theme.Small, theme.Soft, false)
		var pair [2]button
		for i, k := range []platform.Key{platform.KeyMinus, platform.KeyEqual} {
			pair[i] = button{field: "rig/length", step: 2*i - 1, do: func() {
				if err := e.adjustLength(k); err != nil {
					e.fail(err)
				}
			}}
		}
		p.stepNumber(image.Rect(x+52, y, z, y+ctlH), "", fmt.Sprintf("%.1f%%", length), 0, &pair, number{unit: "%", now: length, lo: -endless, hi: endless, set: func(v float64) error {
			if v <= 0 {
				return errors.New("Type a number above 0")
			}
			return e.setLength(v)
		}})
		y += ctlH + 4
	}
	for i, label := range []string{"Yaw", "Pitch", "Roll", "X", "Y", "Z"} {
		var value string
		typed := number{lo: -endless, hi: endless}
		if i < 3 {
			angle := []float32{o.Yaw, o.Pitch, o.Roll}[i] * 180 / math.Pi
			value = fmt.Sprintf("%+.1f°", angle)
			typed.now, typed.unit = float64(angle), "°"
		} else {
			value = fmt.Sprintf("%+.2f", o.Translation[i-3])
			typed.now = float64(o.Translation[i-3])
		}
		typed.set = func(v float64) error {
			next := o
			if i < 3 {
				*[...]*float32{&next.Yaw, &next.Pitch, &next.Roll}[i] = float32(v * math.Pi / 180)
			} else {
				next.Translation[i-3] = float32(v)
			}
			return e.rigTyped(ed.SetJointOffset(j, next))
		}
		p.text(image.Rect(x, y, x+50, y+ctlH), label, theme.Small, theme.Soft, false)
		var pair [2]button
		for k, d := range []int{-1, 1} {
			pair[k] = button{field: "rig/" + label, step: d, do: func() {
				next := o
				if i < 3 {
					angles := [...]*float32{&next.Yaw, &next.Pitch, &next.Roll}
					*angles[i] += float32(d) * math.Pi / 36
				} else {
					next.Translation[i-3] += float32(d) * .01
				}
				e.rigChange(ed.SetJointOffset(j, next))
			}}
		}
		p.stepNumber(image.Rect(x+52, y, z, y+ctlH), "", value, 0, &pair, typed)
		y += ctlH + 4
	}
	p.button(image.Rect(x, y, z, y+ctlH), action{label: "Reset joint", off: o == (character.JointOffset{})}, button{field: "rig/reset", do: func() { e.rigChange(ed.SetJointOffset(j, character.JointOffset{})) }})
	y += ctlH + 6
	p.button(image.Rect(x, y, z, y+ctlH), action{label: "Edit skeleton"}, button{field: "rig/hierarchy", do: func() { v.hierarchy = &hierarchyView{keep: true} }})
	hint := "Applies to all dialogue lines."
	if len(c.mesh.sources) == 0 {
		hint = "Schematic preview. Joint offsets need a mesh to display."
	}
	p.paragraph(x, z, y+ctlH+8, hint, theme.Quiet, 3)
}

// Project joint origins with the same bind-pose framing used for the mesh.
// Repeated skin copies across part sources share a single pick target.
func (m *characterMesh) paintJoints(p painter, r image.Rectangle, v *rigEditor) {
	w, h := float32(r.Dx()), float32(r.Dy())
	projection := m.projection(w, h)
	seen := map[string]bool{}
	for _, src := range m.sources {
		for _, node := range src.nodes {
			if !node.joint || seen[node.name] || node.name == "" {
				continue
			}
			seen[node.name] = true
			d := projection.project(node.world.Col(3).Vec3())
			pt := r.Min.Add(image.Pt(int(w/2+d[0]), int(h/2-d[1])))
			if !pt.In(r.Inset(8)) {
				continue
			}
			col := uint32(theme.Jade)
			if node.name == v.joint {
				col = theme.Orange
			}
			b := image.Rect(pt.X-7, pt.Y-7, pt.X+7, pt.Y+7)
			p.box(b, 7, theme.Coal, theme.Bright)
			p.box(b.Inset(3), 4, col, col)
			p.register(b, button{name: "Select " + node.name, field: "rig/marker/" + node.name, selected: node.name == v.joint, do: func() { v.joint = node.name }})
		}
	}
}
