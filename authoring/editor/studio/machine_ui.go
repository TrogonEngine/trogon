package studio

import (
	"fmt"
	"image"
	"slices"
	"strings"

	anim "github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

const machineFooter = 154

type machinePanel struct {
	painter
	*machineView
	r     image.Rectangle
	y     int
	pitch int
}

func (m *machinePanel) rowBox() image.Rectangle {
	r := image.Rect(m.r.Min.X+pad, m.y, m.r.Max.X-pad, m.y+m.pitch-4)
	m.y += m.pitch
	return r
}

func (m *machinePanel) adjust(id, value string, change func(int)) {
	var pair [2]button
	for k, d := range []int{-1, 1} {
		pair[k] = button{field: "machine/" + id, step: d, do: func() { change(d) }}
	}
	m.stepper(m.rowBox(), "", value, 0, &pair)
}

// number is adjust with a value that can be typed.
func (m *machinePanel) number(id, value string, change func(int), n number) {
	var pair [2]button
	for k, d := range []int{-1, 1} {
		pair[k] = button{field: "machine/" + id, step: d, do: func() { change(d) }}
	}
	m.stepNumber(m.rowBox(), "", value, 0, &pair, n)
}

func (m *machinePanel) editNumber(id, value string, change func(int), n number) {
	put := n.set
	n.set = func(v float64) error {
		err := put(v)
		m.changed()
		return err
	}
	m.number(id, value, func(d int) { change(d); m.changed() }, n)
}

func (m *machinePanel) edit(id, value string, change func(int)) {
	m.adjust(id, value, func(d int) { change(d); m.changed() })
}

type graphAction struct {
	id, label string
	off       bool
	run       func()
}

func (m *machinePanel) actions(items ...graphAction) {
	r := m.rowBox()
	for i, a := range items {
		x := r.Min.X + (r.Dx()+4)*i/len(items)
		z := r.Min.X + (r.Dx()+4)*(i+1)/len(items) - 4
		m.button(image.Rect(x, r.Min.Y, z, r.Max.Y), action{label: a.label, off: a.off, primary: a.id == "apply"}, button{field: "machine/" + a.id, do: a.run})
	}
}

func graphNext[T comparable](list []T, t T, d int) T {
	return list[(slices.Index(list, t)+len(list)+d)%len(list)]
}

func (e *studio) paintMachine(p painter, left, mid, right image.Rectangle) {
	v := e.char.machine
	panel := func(r image.Rectangle, title, note string) *machinePanel {
		return &machinePanel{p, v, r, p.panel(r, title, note) + 8, ctlH + 4}
	}
	l := panel(left, "States", fmt.Sprint(len(v.States)))
	l.states()
	tr := panel(mid, "Transitions", fmt.Sprint(len(v.Transitions)))
	tr.edges()
	input := panel(right, "Inputs", fmt.Sprint(len(v.Parameters)))
	input.inputs()
	r := e.viewRect(p.size)
	var pose *character.Audition
	if v.preview != nil {
		pose = v.preview.Pose
	}
	bottom := r.Max.Y - machineFooter
	if !e.machineLayer.active {
		e.drawCharacter(p, image.Rect(r.Min.X, r.Min.Y, r.Max.X, bottom), v.ed.Assembly(), pose, &e.char.mesh, e.char.slotID())
	}
	info := panel(image.Rect(r.Min.X, bottom, r.Max.X, r.Max.Y), v.clock(), "")
	z := r.Max.X - pad
	x := r.Min.X + pad
	if v.problem != "" {
		p.paragraph(x, z, info.y, strings.Split(v.problem, "\n")[0], theme.Danger, 4)
	} else {
		p.paragraph(x, z, info.y, v.winner(), theme.Jade, 2)
		p.text(image.Rect(x, info.y+41, z, info.y+61), v.marker, theme.Small, theme.Soft, false)
	}
	info.y = r.Max.Y - ctlH - 9
	play := "Play"
	if v.running {
		play = "Pause"
	}
	info.actions(graphAction{"play", play, v.preview == nil, func() { e.machineKey(platform.KeySpace, false) }}, graphAction{"step", "Step", v.preview == nil, func() { e.machineKey(platform.KeyRight, false) }}, graphAction{"restart", "Restart", v.preview == nil, func() { e.machineKey(platform.KeyHome, false) }})
}

func (m *machinePanel) states() {
	v := m.machineView
	s := &v.States[v.state]
	m.adjust("state", s.Name, func(d int) { v.state = (v.state + len(v.States) + d) % len(v.States) })
	room := max(1, (m.r.Max.Y-m.y-225)/rowH)
	first := v.state / room * room
	for i := first; i < min(len(v.States), first+room); i++ {
		a := v.States[i]
		note := ""
		if a.Name == v.Entry {
			note = "Entry"
		}
		icon := "tile"
		if v.preview != nil && v.preview.Graph.Current(&v.preview.State) == a.Name {
			icon = "play"
			note = "Playing"
		}
		m.row(image.Rect(m.r.Min.X+6, m.y, m.r.Max.X-7, m.y+rowH-2), entryRow{icon: icon, label: a.Name, note: note, selected: i == v.state}, button{field: fmt.Sprintf("machine/state/%d", i), do: func() { v.state = i }})
		m.y += rowH
	}
	m.y += 4
	m.actions(graphAction{"new-state", "Add", false, func() {
		v.state = len(v.States)
		v.States = append(v.States, character.MotionState{Name: v.unique(false)})
		v.changed()
	}}, graphAction{"drop-state", "Remove", len(v.States) == 1, v.removeState})
	m.actions(graphAction{"rename-state", "Rename", false, func() { m.e.machineName(false) }}, graphAction{"entry", "Set entry", s.Name == v.Entry, func() { v.Entry = s.Name; v.changed() }})
	m.y = m.section(m.r, m.y+8, "Body clip", s.Name)
	lines := []string{""}
	source := "Rest pose"
	for _, line := range v.ed.Preset().Lines {
		if line.Clip != nil {
			lines = append(lines, line.ID)
			if line.ID == s.Line {
				source = line.ID + " / " + line.Clip.Name
			}
		}
	}
	m.edit("clip", source, func(d int) { s.Line = graphNext(lines, s.Line, d) })
	loop := "Play once"
	if s.Loop {
		loop = "Loop"
	}
	m.edit("loop", loop, func(int) { s.Loop = !s.Loop })
	if len(lines) == 1 {
		m.paragraph(m.r.Min.X+pad, m.r.Max.X-pad, m.y+3, "Import a clip with I in Character.", theme.Soft, 2)
	}
}

func (m *machinePanel) edges() {
	v := m.machineView
	n := len(v.Transitions)
	// A transition with a floating-point condition uses thirteen controls
	// and the Conditions section. Fit these before paging the list.
	const section = 39
	m.pitch = min(m.pitch, (m.r.Max.Y-m.y-section)/13)
	m.actions(graphAction{"new-edge", "Add", false, func() {
		v.edge, v.guard = n, 0
		v.Transitions = append(v.Transitions, anim.Transition{From: v.States[v.state].Name, To: v.States[(v.state+1)%len(v.States)].Name, Exit: 1})
		v.changed()
	}}, graphAction{"drop-edge", "Remove", n == 0, func() {
		v.Transitions = slices.Delete(v.Transitions, v.edge, v.edge+1)
		v.edge, v.guard = max(0, v.edge-1), 0
		v.changed()
	}})
	if n == 0 {
		return
	}
	// Show the priority list when there is space above the editor.
	room := (m.r.Max.Y - m.y - section - 12*m.pitch) / rowH
	if room > 0 {
		first := v.edge / room * room
		for i := first; i < min(n, first+room); i++ {
			edge := v.Transitions[i]
			source := edge.From
			if source == "" {
				source = "Any"
			}
			icon := "tile"
			if p := v.preview; p != nil && p.State.Playing > 0 && int(p.State.Heads[p.State.Playing-1].Via) == i {
				icon = "play"
			}
			m.row(image.Rect(m.r.Min.X+6, m.y, m.r.Max.X-7, m.y+rowH-2), entryRow{icon: icon, label: source + " to " + edge.To, note: fmt.Sprintf("#%d", i+1), selected: i == v.edge}, button{field: fmt.Sprintf("machine/transition/%d", i), do: func() { v.edge, v.guard = i, 0 }})
			m.y += rowH
		}
	}
	t := &v.Transitions[v.edge]
	from := t.From
	if from == "" {
		from = "Any"
	}
	m.adjust("transition", fmt.Sprintf("#%d  %s to %s", v.edge+1, from, t.To), func(d int) { v.edge, v.guard = (v.edge+n+d)%n, 0 })
	m.editNumber("priority", fmt.Sprintf("Order   %d of %d", v.edge+1, n), func(d int) {
		i := (v.edge + n + d) % n
		v.Transitions[i], v.Transitions[v.edge] = v.Transitions[v.edge], v.Transitions[i]
		v.edge = i
	}, number{name: "Order", label: "Order", now: float64(v.edge + 1), lo: 1, hi: float64(n), whole: true, set: func(x float64) error {
		edge := v.Transitions[v.edge]
		v.Transitions = slices.Delete(v.Transitions, v.edge, v.edge+1)
		v.edge = int(x) - 1
		v.Transitions = slices.Insert(v.Transitions, v.edge, edge)
		return nil
	}})
	names := v.names(false)
	m.edit("from", "From   "+from, func(d int) { t.From = graphNext(append([]string{""}, names...), t.From, d) })
	m.edit("to", "To   "+t.To, func(d int) { t.To = graphNext(names, t.To, d) })
	m.editNumber("exit", fmt.Sprintf("Min ticks   %d", t.Exit), func(d int) { t.Exit = uint16(min(65535, max(0, int(t.Exit)+d))) },
		number{name: "Min ticks", label: "Min ticks", now: float64(t.Exit), hi: 65535, whole: true, set: func(x float64) error { t.Exit = uint16(x); return nil }})
	m.editNumber("fade", fmt.Sprintf("Fade ticks   %d", t.Fade), func(d int) { t.Fade = uint16(min(65535, max(0, int(t.Fade)+d))) },
		number{name: "Fade ticks", label: "Fade ticks", now: float64(t.Fade), hi: 65535, whole: true, set: func(x float64) error { t.Fade = uint16(x); return nil }})
	rule := string(t.Interrupt)
	if rule == "" {
		rule = "target"
	}
	m.edit("interrupt", "Interrupt   "+rule, func(d int) {
		t.Interrupt = graphNext([]anim.Interrupt{anim.InterruptTarget, anim.InterruptSource, anim.InterruptNever}, t.Interrupt, d)
	})
	count := len(t.When)
	m.y = m.section(m.r, m.y+3, "Conditions", fmt.Sprint(count))
	m.actions(graphAction{"new-condition", "Add", len(v.Parameters) == 0, func() {
		v.guard = count
		t.When = append(t.When, graphCondition(v.Parameters[v.input]))
		v.changed()
	}}, graphAction{"drop-condition", "Remove", count == 0, func() {
		t.When = slices.Delete(t.When, v.guard, v.guard+1)
		v.guard = max(0, v.guard-1)
		v.changed()
	}})
	if count == 0 {
		return
	}
	c := &t.When[v.guard]
	m.adjust("condition", fmt.Sprintf("%d   %s %s", v.guard+1, c.Param, c.Op), func(d int) { v.guard = (v.guard + count + d) % count })
	params := v.names(true)
	i := slices.Index(params, c.Param)
	m.edit("guard", "Input   "+c.Param, func(d int) { *c = graphCondition(v.Parameters[(i+len(params)+d)%len(params)]) })
	switch v.Parameters[i].Kind {
	case anim.FloatParam:
		m.edit("operator", "Test   "+string(c.Op), func(d int) { c.Op = graphNext([]anim.Op{anim.Above, anim.Below}, c.Op, d) })
		m.editNumber("threshold", fmt.Sprintf("Value   %g", c.Value), func(d int) { c.Value = graphFloat(c.Value, d) },
			number{name: "Value", label: "Value", now: float64(c.Value), lo: -endless, hi: endless, set: storeNumber(&c.Value)})
	case anim.BoolParam:
		m.edit("operator", "Test   "+string(c.Op), func(d int) { c.Op = graphNext([]anim.Op{anim.Set, anim.Unset}, c.Op, d) })
	}
}

func graphCondition(p anim.Parameter) anim.Condition {
	op := anim.Set
	if p.Kind == anim.FloatParam {
		op = anim.Above
	}
	return anim.Condition{Param: p.Name, Op: op}
}

func (m *machinePanel) inputs() {
	v := m.machineView
	n := len(v.Parameters)
	used := false
	if n > 0 {
		p := &v.Parameters[v.input]
		for _, t := range v.Transitions {
			for _, c := range t.When {
				used = used || c.Param == p.Name
			}
		}
		m.adjust("input", p.Name, func(d int) { v.input = (v.input + n + d) % n })
		m.edit("kind", "Type   "+string(p.Kind), func(d int) {
			p.Kind = graphNext([]anim.ParamKind{anim.FloatParam, anim.BoolParam, anim.TriggerParam}, p.Kind, d)
			p.Value = 0
			for _, t := range v.Transitions {
				for j, c := range t.When {
					if c.Param == p.Name {
						t.When[j] = graphCondition(*p)
					}
				}
			}
		})
		switch p.Kind {
		case anim.BoolParam:
			m.edit("default", fmt.Sprintf("Initial   %g", p.Value), func(d int) { p.Value = float32(max(0, d)) })
		case anim.FloatParam:
			m.editNumber("default", fmt.Sprintf("Initial   %g", p.Value), func(d int) { p.Value = graphFloat(p.Value, d) },
				number{name: "Initial", label: "Initial", now: float64(p.Value), lo: -endless, hi: endless, set: storeNumber(&p.Value)})
		}
		m.actions(graphAction{"rename-input", "Rename input", false, func() { m.e.machineName(true) }})
	}
	m.actions(graphAction{"new-input", "Add", false, func() {
		v.Parameters = append(v.Parameters, anim.Parameter{Name: v.unique(true), Kind: anim.FloatParam})
		v.input = n
		v.changed()
	}}, graphAction{"drop-input", "Remove", n == 0 || used, func() {
		v.Parameters = slices.Delete(v.Parameters, v.input, v.input+1)
		v.input = max(0, v.input-1)
		v.changed()
	}})
	note := ""
	if v.preview != nil {
		note = fmt.Sprintf("Tick %d", v.preview.Tick)
	}
	m.y = m.section(m.r, m.y+6, "Live values", note)
	end := m.r.Max.Y - 10
	if v.preview != nil && n > 0 {
		room := max(1, (end-m.y-148)/(ctlH+4))
		first := v.input / room * room
		for i := first; i < min(first+room, n); i++ {
			p := v.Parameters[i]
			id, value, step := fmt.Sprintf("value/%d", i), p.Name+"   "+v.liveInput(p, 0), func(d int) { v.liveInput(p, d) }
			if p.Kind != anim.FloatParam {
				m.adjust(id, value, step)
				continue
			}
			f, _ := v.preview.Graph.Float(p.Name)
			m.number(id, value, step, number{name: p.Name, label: p.Name, now: float64(v.preview.State.Floats[f]), lo: -endless, hi: endless, set: func(x float64) error {
				if r := v.preview; r != nil {
					r.State.SetFloat(f, float32(x))
				}
				return nil
			}})
		}
	}
	m.y = end - 144
	note = "None"
	if v.Saved != nil {
		note = fmt.Sprintf("Tick %d", v.Saved.Tick)
	}
	m.y = m.section(m.r, m.y, "Checkpoint", note)
	m.actions(graphAction{"capture", "Capture", v.preview == nil, func() {
		c := v.preview.Checkpoint
		v.Saved = &c
		v.running = false
	}}, graphAction{"restore", "Restore", v.Saved == nil, v.load})
	m.actions(graphAction{"clear", "Clear checkpoint", v.Saved == nil, func() { v.Saved = nil }})
	m.y = end - ctlH
	m.actions(graphAction{"cancel", "Cancel", false, func() { m.e.machineKey(platform.KeyEscape, false) }}, graphAction{"apply", "Apply", v.preview == nil, func() { m.e.machineKey(platform.KeyEnter, false) }})
}
