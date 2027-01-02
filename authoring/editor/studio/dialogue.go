package studio

import (
	"fmt"
	"image"
	"io/fs"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// Only Apply touches the character journal. Keep the original line's
// performance tracks when the author changes its caption or recording.
type dialogueDraft struct {
	rename       func(string) error
	label, note  string
	heading      string // instead of Rename and the label
	joint        string // nonempty for the rig's single-field rename dialog
	index        int
	values       [5]string
	field, caret int
	all          bool
	problem      string
}

func (d *dialogueDraft) title() string {
	if d.heading != "" {
		return d.heading
	}
	if d.rename != nil {
		return "Rename " + d.label
	}
	if d.joint != "" {
		return "Rename joint"
	}
	if d.index < 0 {
		return "New dialogue"
	}
	return "Edit dialogue"
}

func (d *dialogueDraft) labels() []string {
	if d.rename != nil {
		return []string{"Name"}
	}
	if d.joint != "" {
		return []string{"Joint name"}
	}
	return []string{"Line ID", "Text", "Audio file", "Duration", "Frames per second"}
}

func (e *studio) beginRenameJoint() {
	name := e.char.rig.joint
	d := &dialogueDraft{joint: name}
	d.values[0] = name
	d.focus(0)
	e.char.draft = d
	e.buttons = nil
	e.access.order = nil
	e.painted = image.Point{}
}

func (e *studio) beginDialogue(create bool) {
	c := &e.char
	if !c.on || e.play != nil || c.draft != nil {
		return
	}
	p := c.ed.Preset()
	d := &dialogueDraft{index: -1}
	l := character.Line{FPS: 30, Length: 2 * time.Second}
	if create || len(p.Lines) == 0 {
		for n := len(p.Lines) + 1; ; n++ {
			l.ID = fmt.Sprintf("line-%d", n)
			if _, found := p.Line(l.ID); !found {
				break
			}
		}
	} else {
		d.index = min(c.line, len(p.Lines)-1)
		l = p.Lines[d.index]
	}
	d.values = [5]string{l.ID, l.Text, l.Audio, l.Length.String(), strconv.Itoa(l.FPS)}
	d.focus(1)
	c.draft = d
	e.buttons = nil
	e.access.order = nil
	e.painted = image.Point{}
}

func (d *dialogueDraft) focus(i int) {
	d.field = i
	d.caret = len([]rune(d.values[i]))
	d.all = true
}

func (d *dialogueDraft) insert(s string) {
	v := []rune(d.values[d.field])
	for _, r := range s {
		if !unicode.IsPrint(r) {
			continue
		}
		if d.all {
			v = nil
			d.caret = 0
			d.all = false
		}
		if len(v) >= 2048 {
			d.problem = "Use up to 2048 characters per field."
			break
		}
		v = append(v, 0)
		copy(v[d.caret+1:], v[d.caret:])
		v[d.caret] = r
		d.caret++
	}
	d.values[d.field] = string(v)
}

func (e *studio) dialogueText(r rune) {
	if d := e.char.draft; d != nil {
		d.insert(string(r))
		e.painted = image.Point{}
	}
}

func (e *studio) dialogueKey(k platform.Key, ctrl bool) {
	d := e.char.draft
	defer func() { e.painted = image.Point{} }()
	v := []rune(d.values[d.field])
	switch {
	case k == platform.KeyEscape:
		e.char.draft = nil
		e.buttons = nil
		e.access.order = nil
	case k == platform.KeyEnter:
		e.applyDialogue()
	case k == platform.KeyTab || k == platform.KeyDown:
		d.focus((d.field + 1) % len(d.labels()))
	case k == platform.KeyUp:
		d.focus((d.field + len(d.labels()) - 1) % len(d.labels()))
	case ctrl && k == platform.KeyA:
		d.all = true
	case ctrl && k == platform.KeyV && e.win != nil:
		if text, err := e.win.ClipboardRead(); err == nil {
			d.insert(text)
		}
	case ctrl && k == platform.KeyC && e.win != nil:
		_ = e.win.ClipboardWrite(string(v))
	case k == platform.KeyHome:
		d.all, d.caret = false, 0
	case k == platform.KeyEnd:
		d.all, d.caret = false, len(v)
	case k == platform.KeyLeft:
		d.all, d.caret = false, max(0, d.caret-1)
	case k == platform.KeyRight:
		d.all, d.caret = false, min(len(v), d.caret+1)
	case k == platform.KeyBackspace || k == platform.KeyDelete:
		if d.all {
			d.all, d.caret = false, 0
			v = nil
		} else if k == platform.KeyBackspace && d.caret > 0 {
			v = append(v[:d.caret-1], v[d.caret:]...)
			d.caret--
		} else if k == platform.KeyDelete && d.caret < len(v) {
			v = append(v[:d.caret], v[d.caret+1:]...)
		}
		d.values[d.field] = string(v)
	}
}

func (e *studio) applyDialogue() {
	c := &e.char
	d := c.draft
	if d.rename != nil {
		if err := d.rename(strings.TrimSpace(d.values[0])); err != nil {
			d.problem = err.Error()
			return
		}
		c.draft = nil
		e.buttons = nil
		e.access.order = nil
		return
	}
	if d.joint != "" {
		if err := c.ed.RenameJoint(d.joint, d.values[0]); err != nil {
			d.problem = err.Error()
			return
		}
		c.rig.joint = d.values[0]
		c.draft = nil
		e.buttons = nil
		e.access.order = nil
		e.status = "Renamed joint    /    " + c.rig.joint
		return
	}
	index := d.index
	err := c.ed.Edit("Edit dialogue", func(p *character.Preset) error {
		var l character.Line
		if index < 0 {
			index = len(p.Lines)
			p.Lines = append(p.Lines, l)
		} else {
			l = p.Lines[index]
		}
		l.ID, l.Text, l.Audio = strings.TrimSpace(d.values[0]), d.values[1], strings.TrimSpace(d.values[2])
		if l.Audio != "" && (!fs.ValidPath(l.Audio) || l.Audio == "." || strings.Contains(l.Audio, "\\")) {
			return fmt.Errorf("Use a project-relative audio path.")
		}
		var err error
		if l.Length, err = typedDuration(d.values[3]); err != nil || l.Length <= 0 {
			return fmt.Errorf("Enter a positive duration such as 1.5s.")
		}
		if l.FPS, err = typedWhole(d.values[4]); err != nil {
			return fmt.Errorf("Frames per second must be an integer.")
		}
		if p.Machine != nil && p.Lines[index].ID != "" && p.Lines[index].ID != l.ID {
			for i, s := range p.Machine.States {
				if s.Line == p.Lines[index].ID {
					p.Machine.States[i].Line = l.ID
				}
			}
		}
		p.Lines[index] = l
		return nil
	})
	if err != nil {
		d.problem = err.Error()
		return
	}
	c.line = index
	c.draft = nil
	e.buttons = nil
	e.access.order = nil
	e.status = "Dialogue edited    /    Ctrl+Z to undo"
}

func (e *studio) paintDialogueDraft(p painter) {
	d := e.char.draft
	e.buttons = e.buttons[:0]
	w, h := min(576, p.size.X-24), min(368, p.size.Y-12)
	if d.joint != "" || d.rename != nil {
		h = min(h, 194)
	}
	r := image.Rect(0, 0, w, h).Add(image.Pt((p.size.X-w)/2, (p.size.Y-h)/2))
	p.box(r, 8, theme.Rail, theme.Bevel)
	x, z, y := r.Min.X+18, r.Max.X-18, r.Min.Y+8
	p.text(image.Rect(x, y, z, y+32), d.title(), theme.Title, theme.Bright, true)
	y += 42
	step := min(44, (h-136)/len(d.labels()))
	for i, label := range d.labels() {
		field := image.Rect(x+146, y, z, y+step-6)
		p.text(image.Rect(x, y, field.Min.X-5, field.Max.Y), label, theme.Small, theme.Soft, false)
		bg, border := uint32(theme.Coal), uint32(theme.Bevel)
		value := d.values[i]
		if i == d.field {
			border = theme.Jade
			if d.all && value != "" {
				bg = theme.Selected
			} else {
				v := []rune(value)
				head := v[max(0, d.caret-80):d.caret]
				for len(head) > 0 && p.width(string(head), theme.Small, false) > field.Dx()-40 {
					head = head[1:]
				}
				value = string(head) + "|" + string(v[d.caret:])
			}
		}
		p.box(field, 5, bg, border)
		p.text(field.Inset(7), value, theme.Small, theme.Bright, false)
		p.register(field, button{field: "dialogue/" + label, name: label, role: "textbox", value: d.values[i], editing: d.field == i, do: func() { d.focus(i) }})
		y += step
	}
	if d.problem != "" {
		p.paragraph(x, z, y+2, d.problem, theme.Danger, 2)
	} else if d.rename != nil {
		note := d.note
		if note == "" {
			note = "References in the graph will follow this name."
		}
		p.text(image.Rect(x, y, z, y+26), note, theme.Small, theme.Quiet, false)
	} else if d.joint != "" {
		p.text(image.Rect(x, y, z, y+26), "Updates slots and motion tracks in this character.", theme.Small, theme.Quiet, false)
	} else {
		p.text(image.Rect(x, y, z, y+26), "Tab moves between fields. Audio is an optional project Ogg Vorbis file.", theme.Small, theme.Quiet, false)
	}
	y = r.Max.Y - ctlH - 14
	p.button(image.Rect(z-236, y, z-122, y+ctlH), action{label: "Cancel", key: "Esc"}, button{field: "dialogue/cancel", do: func() { e.dialogueKey(platform.KeyEscape, false) }})
	p.button(image.Rect(z-114, y, z, y+ctlH), action{label: "Apply", primary: true, key: "Enter"}, button{field: "dialogue/apply", do: e.applyDialogue})
}
