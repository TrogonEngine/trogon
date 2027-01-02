package studio

import (
	"fmt"
	"image"
	"math"
	"slices"
	"strings"

	anim "github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// The draft can be incomplete. Only Apply commits it to the journal.
type machineView struct {
	*character.Machine
	ed                        *character.Editor
	preview                   *character.Playback
	state, edge, guard, input int
	running                   bool
	problem, marker           string
}

func starterMachine() *character.Machine {
	return &character.Machine{
		Entry: "idle",
		States: []character.MotionState{
			{Name: "idle", Loop: true}, {Name: "run", Loop: true}, {Name: "jump"}, {Name: "land", Events: []anim.Marker{{ID: 1}}},
		},
		Parameters: []anim.Parameter{{Name: "speed", Kind: anim.FloatParam}, {Name: "jump", Kind: anim.TriggerParam}, {Name: "grounded", Kind: anim.BoolParam, Value: 1}},
		Transitions: []anim.Transition{
			{To: "jump", When: []anim.Condition{{Param: "jump", Op: anim.Set}}, Fade: 6, Interrupt: anim.InterruptNever},
			{From: "idle", To: "run", When: []anim.Condition{{Param: "speed", Op: anim.Above, Value: .1}}, Fade: 6},
			{From: "run", To: "idle", When: []anim.Condition{{Param: "speed", Op: anim.Below, Value: .1}}, Fade: 6},
			{From: "jump", To: "land", Exit: 30, When: []anim.Condition{{Param: "grounded", Op: anim.Set}}, Fade: 4},
			{From: "land", To: "idle", Exit: 8, Fade: 4},
		},
	}
}

func (e *studio) openMachine() {
	c := &e.char
	if c.ed.Assembly() == nil || e.play != nil || c.clips != nil {
		return
	}
	m := c.ed.Preset().Clone().Machine
	if m == nil {
		m = starterMachine()
	}
	c.machine = &machineView{Machine: m, ed: c.ed}
	c.machine.load()
	e.buttons = nil
	e.access.order = nil
	e.status = ""
}

func (v *machineView) changed() {
	v.Saved = nil
	v.load()
}

func (v *machineView) load() {
	v.running = false
	v.problem, v.marker = "", ""
	var err error
	v.preview, err = v.Preview(v.ed.Preset(), v.ed.Assembly())
	if err != nil {
		v.problem = err.Error()
	}
}

func (v *machineView) step() {
	if v.preview == nil {
		return
	}
	v.preview.Step(func(id uint16) { v.marker = fmt.Sprintf("Marker %d at tick %d", id, v.preview.Tick+1) })
}

func (v *machineView) winner() string {
	p := v.preview
	if p == nil || p.State.Playing == 0 {
		return "Entry  /  " + v.Entry
	}
	h := p.State.Heads[p.State.Playing-1]
	if int(h.Via) >= len(v.Transitions) {
		return "Entry  /  " + v.Entry
	}
	tr := v.Transitions[h.Via]
	var terms []string
	if tr.Exit > 0 {
		terms = append(terms, fmt.Sprintf("elapsed >= %d", tr.Exit))
	}
	for _, c := range tr.When {
		term := c.Param
		switch c.Op {
		case anim.Set:
			term += " set"
		case anim.Unset:
			term += " unset"
		case anim.Above:
			term += fmt.Sprintf(" > %g", c.Value)
		case anim.Below:
			term += fmt.Sprintf(" < %g", c.Value)
		}
		terms = append(terms, term)
	}
	from := tr.From
	if from == "" {
		from = "Any"
	}
	return fmt.Sprintf("#%d  %s to %s  /  %s", int(h.Via)+1, from, tr.To, strings.Join(terms, " and "))
}

func (v *machineView) clock() string {
	p := v.preview
	if p == nil {
		return "Check the graph"
	}
	if p.State.Playing == 0 {
		return "Ready  /  " + v.Entry
	}
	h := p.State.Heads[p.State.Playing-1]
	label := fmt.Sprintf("%s   /   %d ticks", p.Graph.Current(&p.State), h.Elapsed/uint32(anim.One))
	if p.State.Playing > 1 {
		label += fmt.Sprintf("   /   fade %d of %d", h.Blended, v.Transitions[h.Via].Fade)
	}
	return label
}

func (v *machineView) status() string {
	if v.problem != "" {
		return v.problem
	}
	return strings.TrimSpace(v.clock() + "    " + v.winner() + "    " + v.marker)
}

func (e *studio) machineKey(k platform.Key, ctrl bool) {
	c := &e.char
	v := c.machine
	if ctrl {
		return
	}
	switch k {
	case platform.KeySpace:
		v.running = v.preview != nil && !v.running
	case platform.KeyRight:
		v.running = false
		v.step()
	case platform.KeyHome:
		saved := v.Saved
		v.Saved = nil
		v.load()
		v.Saved = saved
	case platform.KeyEscape:
		c.machine = nil
		e.status = "Graph draft discarded"
	case platform.KeyEnter:
		if v.preview == nil {
			return
		}
		if err := v.ed.Edit("Animation graph", func(p *character.Preset) error { p.Machine = v.Machine; return nil }); err != nil {
			v.problem = err.Error()
			v.running = false
			return
		}
		c.machine = nil
		e.status = "Animation graph applied    /    Ctrl+S to save"
	}
	if c.machine == nil {
		e.buttons = nil
		e.access.order = nil
	}
}

func (v *machineView) names(input bool) []string {
	var names []string
	if input {
		for _, p := range v.Parameters {
			names = append(names, p.Name)
		}
	} else {
		for _, s := range v.States {
			names = append(names, s.Name)
		}
	}
	return names
}

func (e *studio) machineName(input bool) {
	v := e.char.machine
	v.running = false
	label, index := "state", v.state
	if input {
		label, index = "parameter", v.input
	}
	names := v.names(input)
	old := names[index]
	d := &dialogueDraft{label: label}
	d.values[0] = old
	d.focus(0)
	d.rename = func(name string) error {
		if name == "" || name != old && slices.Contains(names, name) {
			return fmt.Errorf("Enter a unique name.")
		}
		if name == old {
			return nil
		}
		if input {
			v.Parameters[index].Name = name
		} else {
			v.States[index].Name = name
			if v.Entry == old {
				v.Entry = name
			}
		}
		for i := range v.Transitions {
			tr := &v.Transitions[i]
			if input {
				for j, c := range tr.When {
					if c.Param == old {
						tr.When[j].Param = name
					}
				}
			} else {
				if tr.From == old {
					tr.From = name
				}
				if tr.To == old {
					tr.To = name
				}
			}
		}
		v.changed()
		return nil
	}
	e.char.draft = d
	e.buttons = nil
	e.access.order = nil
	e.painted = image.Point{}
}

func (v *machineView) unique(input bool) string {
	names := v.names(input)
	base := "state"
	if input {
		base = "input"
	}
	for i := len(names) + 1; ; i++ {
		name := fmt.Sprintf("%s%d", base, i)
		if !slices.Contains(names, name) {
			return name
		}
	}
}

func (v *machineView) removeState() {
	name := v.States[v.state].Name
	v.States = slices.Delete(v.States, v.state, v.state+1)
	v.state = 0
	if name == v.Entry {
		v.Entry = v.States[0].Name
	}
	v.Transitions = slices.DeleteFunc(v.Transitions, func(t anim.Transition) bool { return t.From == name || t.To == name })
	v.edge, v.guard = 0, 0
	v.changed()
}

func (v *machineView) liveInput(p anim.Parameter, delta int) string {
	r := v.preview
	if r == nil {
		return "Unavailable"
	}
	g, s := r.Graph, &r.State
	var on bool
	switch p.Kind {
	case anim.FloatParam:
		f, _ := g.Float(p.Name)
		if delta != 0 {
			s.SetFloat(f, graphFloat(s.Floats[f], delta))
		}
		return fmt.Sprintf("%g", s.Floats[f])
	case anim.BoolParam:
		b, _ := g.Bool(p.Name)
		on = s.Flags&(1<<b) != 0
		if delta != 0 {
			s.SetBool(b, delta > 0)
		}
	case anim.TriggerParam:
		t, _ := g.Trigger(p.Name)
		on = s.Flags&(1<<t) != 0
		if delta > 0 {
			s.Fire(t)
		} else if delta < 0 {
			s.Clear(t)
		}
	}
	if on {
		return "Set"
	}
	return "Unset"
}

func graphFloat(f float32, d int) float32 {
	return float32((math.Round(float64(f)*10) + float64(d)) / 10)
}
