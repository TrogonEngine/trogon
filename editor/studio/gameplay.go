package studio

import (
	"fmt"
	"image"
	"math"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/core/gameplay"
	"github.com/trogonengine/trogon/editor/document"
	theme "github.com/trogonengine/ui/style/studio"
)

type logicPanel struct {
	doc       *document.Document
	id        uuid.UUID
	selected  int
	source    core.Array
	nodes     []gameplay.Node
	rules     []string
	line      []int
	editing   bool
	sceneView bool
	mapView   bool
	route     signalMap
	problem   error
	wire      int // +/- one-based source. A negative number means the false output.
	paused    bool
	signals   signalLinks
	review    *ruleReview
	checks    *graphChecks
}

func (ui *logicPanel) loadRules(data core.Array) {
	if ui.source != data || ui.nodes == nil {
		ui.wire = 0
		ui.source = data
		ui.rules, ui.problem = gameplay.Rules(data)
		ui.nodes, ui.line = nil, nil
		if ui.problem == nil {
			ui.nodes, ui.line, ui.problem = gameplay.CompileMapped(ui.rules)
		}
	}
	ui.selected = max(0, min(ui.selected, len(ui.nodes)-1))
}

func (e *studio) logicOpen() bool {
	return e.logicAvailable() && e.logic.id == e.current().id && e.logic.doc == e.scene.Document
}

func (e *studio) logicAvailable() bool {
	if e.scene == nil || e.scene.Document == nil || e.none() || e.current().key != "" || len(e.group) > 1 || e.layout != nil || e.conflict != nil || e.recording != nil || e.game.host != nil {
		return false
	}
	_, ok := e.store().Types().ByID(gameplay.GraphComponentID)
	return ok
}

// Always read from the active store. Never hold a component pointer across
// redraws, structural changes, undo, or a transition into or out of Play.
func (e *studio) logicGraph() (gameplay.Graph, bool) {
	st := e.store()
	obj, ok := st.Lookup(e.current().id)
	if ok {
		if g, ok := st.Get(obj, gameplay.GraphComponentID).(*gameplay.Graph); ok {
			return *g, true
		}
	}
	return gameplay.Graph{}, false
}

// setLogic uses ordinary field writes for graph edits, so an inherited
// program can be overridden on one instance and reverted later. A component
// attach or detach replaces the same entity, preserving unknown components.
func (e *studio) setLogic(nodes []gameplay.Node, remove bool) error {
	d, id := e.scene.Document, e.current().id
	st := e.store()
	obj, ok := st.Lookup(id)
	if !ok {
		return fmt.Errorf("missing graph owner")
	}
	if info, ok := st.Get(obj, world.EditorInfoComponentID).(*world.EditorInfo); ok && info.Locked {
		return fmt.Errorf("unlock the entity first")
	}
	current, present := e.logicGraph()
	data, err := gameplay.Encode(nodes)
	if err != nil {
		return err
	}
	if e.play != nil {
		if !present || remove {
			return fmt.Errorf("stop Play to attach or detach a graph")
		}
		g := st.Get(obj, gameplay.GraphComponentID).(*gameplay.Graph)
		g.Nodes = data
		if e.play.Graphs != nil {
			e.play.Graphs.Visited, e.play.Graphs.Passed = 0, 0
			delete(e.play.Graphs.Traces, id)
		}
		st.Touch()
		return nil
	}
	if present && !remove {
		if current.Nodes == data {
			return nil
		}
		return d.Edit("Edit gameplay graph", core.SetField(id, gameplay.GraphComponentID, 1, core.ArrayValue(data)))
	}
	ids := []uuid.UUID{id}
	entities, err := d.Capture(ids)
	if err != nil {
		return err
	}
	ct, _ := st.Types().ByID(gameplay.GraphComponentID)
	comps := entities[0].Components
	label := "Add gameplay graph"
	if remove {
		label = "Remove gameplay graph"
		comps = slices.DeleteFunc(comps, func(c world.SceneComponent) bool { return c.Name == ct.Name() })
	} else {
		if !st.Has(obj, gfx.SceneLightComponentID) && slices.ContainsFunc(nodes, func(n gameplay.Node) bool { return n.Op == gameplay.Light }) {
			light, ok := st.Types().ByID(gfx.SceneLightComponentID)
			if !ok {
				return fmt.Errorf("the current host does not register scene lights")
			}
			// The light and its program are created as one undo step.
			comps = append(comps, world.SceneComponent{Name: light.Name(), Fields: []world.SceneField{}})
			label = "Add interactive light"
		}
		comps = append(comps, world.SceneComponent{Name: ct.Name(), Fields: []world.SceneField{{ID: 1, Value: core.ArrayValue(data)}}})
	}
	entities[0].Components = comps
	return d.Replace(label, ids, entities)
}

var logicOps = []string{gameplay.Start, gameplay.Every, gameplay.Interact, gameplay.Receive, gameplay.Send, gameplay.Below, gameplay.Flag, gameplay.Toggle, gameplay.Move, gameplay.Set, gameplay.Turn, gameplay.Scale, gameplay.Light, gameplay.Approach}
var logicTitles = map[string]string{
	gameplay.Start: "On start", gameplay.Every: "On timer", gameplay.Interact: "On interaction", gameplay.Below: "Position below", gameplay.Flag: "Flag on", gameplay.Toggle: "Flip flag",
	gameplay.Move: "Move", gameplay.Set: "Set position", gameplay.Turn: "Rotate", gameplay.Scale: "Set scale", gameplay.Light: "Set intensity",
	gameplay.Send: "Send signal", gameplay.Receive: "On signal", gameplay.Approach: "Move toward",
}

func newLogicNode(op string) gameplay.Node {
	v := float32(0)
	switch op {
	case gameplay.Send, gameplay.Receive:
		return gameplay.Node{Op: op, Channel: 1}
	case gameplay.Approach:
		return gameplay.Node{Op: op, Speed: .05, Value: 1}
	case gameplay.Every:
		v = 60
	case gameplay.Move:
		v = .1
	case gameplay.Scale, gameplay.Turn:
		v = 1
	case gameplay.Light:
		v = 10
	}
	return gameplay.Node{Op: op, Value: v}
}

// Removing a node bypasses it via its success output. Both sides of every
// incoming branch and all following node numbers are updated together.
func removeLogicNode(nodes []gameplay.Node, i int) []gameplay.Node {
	bypass := nodes[i].Next
	adjust := func(dst int) int {
		if dst == i+1 {
			dst = bypass
		}
		if dst > i+1 {
			dst--
		}
		return dst
	}
	nodes = slices.Delete(nodes, i, i+1)
	for j := range nodes {
		nodes[j].Next = adjust(nodes[j].Next)
		nodes[j].Else = adjust(nodes[j].Else)
	}
	return nodes
}

func (e *studio) paintLogic(p painter, dock image.Rectangle) {
	ui := &e.logic
	id, doc, play := ui.id, ui.doc, e.play
	if ui.checks != nil && play == nil {
		e.paintGameplayChecks(p, dock, ui.checks)
		return
	}
	g, present := e.logicGraph()
	live := play != nil
	if r := ui.review; r != nil && !live {
		if present && g.Nodes == r.targets[r.active].Base {
			e.paintRuleReview(p, dock, r)
			return
		}
		ui.review = nil
		e.status = "Rules changed    /    Review closed"
	}
	inherited := doc.IsInstance(id)
	x, z := dock.Min.X+pad, dock.Max.X-pad
	mid := (x + z) / 2
	y := p.panel(dock, "Gameplay graph", "")
	btn := func(r image.Rectangle, key, label string, off bool, fn func()) {
		p.button(r, action{label: label, off: off}, button{field: "gameplay/" + key, do: fn})
	}
	btn(image.Rect(z-64, dock.Min.Y+6, z, y-6), "close", "Back", false, func() { *ui = logicPanel{} })
	y += 6
	name := e.current().name
	tint := uint32(theme.Soft)
	if live {
		name = fmt.Sprintf("Play copy · tick %d", play.Tick)
		tint = theme.Jade
	} else if inherited {
		name = "Prefab · " + name
	}
	nameEnd := z
	if !live && present && (e.program == nil || len(e.program.Tests) > 0) {
		nameEnd = z - 82
		btn(image.Rect(z-77, y-3, z, y+25), "checks", "Checks", false, func() {
			if e.logicOpen() && ui.doc == doc && ui.id == id && e.play == nil {
				e.openGameplayChecks()
			}
		})
	}
	p.text(image.Rect(x, y, nameEnd, y+22), name, theme.Small, tint, true)
	y += 27
	// A callback belongs to this graph revision only. A queued click must
	// never patch a different entity or an authored graph after Stop.
	change := func(fn func() error) error {
		if e.scene.Document != doc || e.current().id != id || e.play != play {
			return nil
		}
		old, ok := e.logicGraph()
		if present != ok || old.Nodes != g.Nodes {
			return nil
		}
		err := fn()
		e.refresh(id)
		if err != nil {
			return err
		}
		e.status = "Gameplay graph updated"
		if live {
			e.status = "Play copy only    /    Stop discards graph changes"
		}
		return nil
	}
	apply := func(fn func() error) {
		if err := change(fn); err != nil {
			e.fail(err)
		}
	}
	edit := func(nodes []gameplay.Node) { apply(func() error { return e.setLogic(nodes, false) }) }
	if !present && e.program != nil {
		p.paragraph(x, z, y, "This entity has no behaviour. Add steps with Entity.Do in the Go source.", theme.Soft, 4)
		return
	}
	if !present {
		msg := "Choose a graph for this entity. Pair a signal switch with a lift or light on the same channel."
		if live {
			msg = "Stop Play to add a graph."
		} else if inherited {
			msg = "Add the graph to the prefab source first."
		}
		y = p.paragraph(x, z, y, msg, theme.Soft, 5) + 12
		if live || inherited {
			return
		}
		add := func(key, label string, nodes ...gameplay.Node) {
			btn(image.Rect(x, y, z, y+ctlH), key, label, false, func() {
				ui.selected = 0
				if key == "sender" {
					ui.selected = 1
				}
				edit(nodes)
			})
			y += ctlH + 6
		}
		add("spin", "Rotate each tick", gameplay.Node{Op: gameplay.Every, Value: 1, Next: 2}, gameplay.Node{Op: gameplay.Turn, Axis: 1, Value: 1})
		add("switch", "Interactive lift", gameplay.Node{Op: gameplay.Interact, Next: 2}, gameplay.Node{Op: gameplay.Toggle, Next: 3}, gameplay.Node{Op: gameplay.Flag, Next: 4, Else: 5}, gameplay.Node{Op: gameplay.Set, Axis: 1, Value: 1}, gameplay.Node{Op: gameplay.Set, Axis: 1, Value: 0})
		if _, ok := e.store().Types().ByID(gfx.SceneLightComponentID); ok {
			add("lamp", "Interactive light", lightNodes(gameplay.Node{Op: gameplay.Interact, Next: 2})...)
		}
		add("sender", "Signal switch", gameplay.Node{Op: gameplay.Interact, Next: 2}, gameplay.Node{Op: gameplay.Send, Channel: 1})
		add("receiver", "Signal lift", liftNodes(e.current().local[1])...)
		if _, ok := e.store().Types().ByID(gfx.SceneLightComponentID); ok {
			add("signal-light", "Signal light", lightNodes(gameplay.Node{Op: gameplay.Receive, Channel: 1, Next: 2})...)
		}
		add("timer", "Move on a timer", gameplay.Node{Op: gameplay.Every, Value: 60, Next: 2}, gameplay.Node{Op: gameplay.Move, Value: .25})
		add("start", "Start from one node", gameplay.Node{Op: gameplay.Start})
		return
	}
	ui.loadRules(g.Nodes)
	ref := core.FieldRef{Entity: id, Component: gameplay.GraphComponentID, Field: 1}
	if live {
		input := image.Rect(x, y, mid+13, y+ctlH)
		if ui.selected < len(ui.nodes) && ui.nodes[ui.selected].Op == gameplay.Receive {
			channel := ui.nodes[ui.selected].Channel
			btn(input, "signal", "Test signal", false, func() {
				apply(func() error { return gameplay.TriggerSignal(play.Store(), id, channel) })
			})
		} else {
			interactive := slices.ContainsFunc(ui.nodes, func(n gameplay.Node) bool { return n.Op == gameplay.Interact })
			btn(input, "pulse", "Interact", !interactive, func() {
				apply(func() error { return gameplay.Trigger(play.Store(), id) })
			})
		}
		label := "Flag off"
		if g.Flag {
			label = "Flag on"
		}
		p.put(image.Rect(mid+15, y, z, y+ctlH), label, theme.Small, theme.Jade, false, alignRight)
	} else if e.program == nil && inherited {
		field, ok := doc.PrefabField(ref)
		btn(image.Rect(x, y, z, y+ctlH), "revert", "Revert to prefab", !ok || !field.Overridden, func() { apply(func() error { return doc.Revert(ref) }) })
	} else if e.program == nil {
		btn(image.Rect(x, y, z, y+ctlH), "remove", "Remove graph", false, func() { apply(func() error { return e.setLogic(nil, true) }) })
	}
	if live || e.program == nil {
		y += ctlH + 6
	}
	if !live && ui.problem == nil {
		end := mid - 2
		if e.program != nil {
			end = z
		}
		btn(image.Rect(x, y, end, y+ctlH), "test", "Test graph", false, func() {
			if e.play != nil || e.scene.Document != doc || e.current().id != id {
				return
			}
			if e.options().SaveBeforePlay && !e.savePending("Play paused") {
				return
			}
			e.route, e.walk = nil, nil
			if err := e.toggle(); err != nil {
				e.fail(err)
				return
			}
			ui.paused, e.held = true, true
			e.refresh(id)
			e.status = "Play paused    /    Step once or resume"
		})
		if e.program == nil {
			btn(image.Rect(mid+2, y, z, y+ctlH), "review", "Review", false, func() {
				if e.logicOpen() && ui.doc == doc && ui.id == id && e.play == nil {
					if err := e.openRuleReview(); err != nil {
						e.fail(err)
					}
				}
			})
		}
		y += ctlH + 6
	}
	if ui.problem != nil {
		p.fill(e.viewRect(p.size), theme.Coal)
		y = p.paragraph(x, z, y, ui.problem.Error(), theme.Danger, 5) + 8
		btn(image.Rect(x, y, z, y+ctlH), "reset", "Reset graph", false, func() { edit([]gameplay.Node{{Op: gameplay.Start}}) })
		return
	}
	nodes := ui.nodes
	i := ui.selected
	e.paintLogicCanvas(p, e.viewRect(p.size), edit)
	edge := func(dst int) string {
		if dst == 0 {
			return "end"
		}
		return fmt.Sprint(dst)
	}
	if live {
		label := "Pause"
		if ui.paused {
			label = "Resume"
		}
		btn(image.Rect(x, y, mid-2, y+ctlH), "pause", label, false, func() { ui.paused = !ui.paused; e.held = ui.paused })
		btn(image.Rect(mid+2, y, z, y+ctlH), "step", "Step", !ui.paused, func() {
			if e.play == play && ui.paused {
				ui.paused, e.held = false, false
				e.advance(1)
				ui.paused = e.play != nil
				e.held = ui.paused
			}
		})
		y += ctlH + 6
	}
	if e.program != nil {
		y = p.section(dock, y+4, e.goLocation(ui.selected), "Go")
		e.paintRules(p, dock, y+4, g)
		return
	}
	toggle := func() { ui.editing = !ui.editing; ui.wire = 0 }
	if !ui.editing {
		y = p.section(dock, y+4, "Scene rules", "")
		btn(image.Rect(z-91, y-32, z, y-4), "mode", "Edit steps", false, toggle)
		e.paintRules(p, dock, y+4, g)
		return
	}
	y = p.section(dock, y+4, fmt.Sprintf("Step %d / %d", i+1, len(nodes)), "")
	btn(image.Rect(z-78, y-32, z, y-4), "mode", "Rules", false, toggle)
	btn(image.Rect(x, y, x+31, y+ctlH), "prev", "‹", i == 0, func() { ui.selected-- })
	btn(image.Rect(z-31, y, z, y+ctlH), "next", "›", i+1 >= len(nodes), func() { ui.selected++ })
	btn(image.Rect(x+35, y, mid-2, y+ctlH), "add", "Add", len(nodes) >= gameplay.MaxNodes, func() {
		next := slices.Clone(nodes)
		if len(next) > 0 && next[i].Next == 0 {
			next[i].Next = len(next) + 1
		}
		edit(append(next, newLogicNode(gameplay.Move)))
		ui.selected = len(nodes)
	})
	btn(image.Rect(mid+2, y, z-35, y+ctlH), "delete", "Delete", len(nodes) < 2, func() { edit(removeLogicNode(slices.Clone(nodes), i)) })
	y += ctlH + 6
	if len(nodes) == 0 {
		return
	}
	node := nodes[i]
	param := func(key, label string, fn func(*gameplay.Node, int), typed ...number) {
		var pair [2]button
		for k, dir := range []int{-1, 1} {
			pair[k] = button{field: "gameplay/" + key, step: dir, do: func() {
				next := slices.Clone(nodes)
				fn(&next[i], dir)
				edit(next)
			}}
		}
		if at := image.Rect(x, y, z, y+ctlH); len(typed) > 0 {
			p.stepNumber(at, "", label, theme.Soft, &pair, typed[0])
		} else {
			p.stepper(at, "", label, theme.Soft, &pair)
		}
		y += ctlH + 3
	}
	set := func(put func(*gameplay.Node, float64)) func(float64) error {
		return func(v float64) error {
			next := slices.Clone(nodes)
			put(&next[i], v)
			return change(func() error { return e.setLogic(next, false) })
		}
	}
	obj, _ := e.store().Lookup(id)
	hasLight := e.store().Has(obj, gfx.SceneLightComponentID)
	param("op", logicTitles[node.Op], func(n *gameplay.Node, dir int) {
		at := slices.Index(logicOps, n.Op)
		for {
			at = (at + dir + len(logicOps)) % len(logicOps)
			if logicOps[at] != gameplay.Light || hasLight {
				break
			}
		}
		next := newLogicNode(logicOps[at])
		next.Next = n.Next
		if next.Branch() {
			next.Else = n.Else
		}
		*n = next
	})
	if node.HasAxis() {
		param("axis", "Axis   "+string("XYZ"[node.Axis]), func(n *gameplay.Node, dir int) { n.Axis = (n.Axis + dir + 3) % 3 })
	}
	if node.HasChannel() {
		param("channel", fmt.Sprintf("Channel  %d", node.Channel), func(n *gameplay.Node, dir int) {
			n.Channel = (n.Channel-1+dir+gameplay.MaxChannels)%gameplay.MaxChannels + 1
		}, number{label: "Channel", now: float64(node.Channel), lo: 1, hi: gameplay.MaxChannels, whole: true, set: set(func(n *gameplay.Node, v float64) { n.Channel = int(v) })})
	}
	if node.HasValue() {
		label, unit, step := "Value", " m", float32(.05)
		switch node.Op {
		case gameplay.Approach:
			label = "Target"
		case gameplay.Every:
			unit, step = " ticks", 1
		case gameplay.Turn:
			unit, step = "°", 1
		case gameplay.Scale:
			unit = ""
		case gameplay.Light:
			unit, step = "", 1
		}
		typed := number{label: label, unit: strings.TrimSpace(unit), now: float64(node.Value), lo: -endless, hi: endless, whole: node.Op == gameplay.Every,
			set: set(func(n *gameplay.Node, v float64) { n.Value = float32(v) })}
		switch node.Op {
		case gameplay.Every:
			typed.lo = 1
		case gameplay.Scale:
			typed.lo = .05
		case gameplay.Light:
			typed.lo = 0
		}
		param("value", fmt.Sprintf("%s  %g%s", label, node.Value, unit), func(n *gameplay.Node, dir int) {
			n.Value = float32(math.Round(float64(n.Value+step*float32(dir))*1000) / 1000)
			if n.Op == gameplay.Every {
				n.Value = max(1, n.Value)
			}
			if n.Op == gameplay.Scale {
				n.Value = max(.05, n.Value)
			}
			if n.Op == gameplay.Light {
				n.Value = max(0, n.Value)
			}
		}, typed)
	}
	if node.Op == gameplay.Approach {
		param("speed", fmt.Sprintf("Speed  %g m/tick", node.Speed), func(n *gameplay.Node, dir int) {
			n.Speed = max(.01, float32(math.Round(float64(n.Speed)*100+float64(dir))/100))
		}, number{label: "Speed", unit: "m/tick", now: float64(node.Speed), lo: .01, hi: endless, set: set(func(n *gameplay.Node, v float64) { n.Speed = float32(v) })})
	}
	link := func(old, dir int) int {
		if i == len(nodes)-1 {
			return 0
		}
		if old == 0 {
			if dir < 0 {
				return len(nodes)
			}
			return i + 2
		}
		if old+dir <= i+1 || old+dir > len(nodes) {
			return 0
		}
		return old + dir
	}
	if i+1 < len(nodes) {
		label := "Next"
		if node.Branch() {
			label = "True"
		}
		param("then", label+"  → "+edge(node.Next), func(n *gameplay.Node, dir int) { n.Next = link(n.Next, dir) })
		if node.Branch() {
			param("else", "False  → "+edge(node.Else), func(n *gameplay.Node, dir int) { n.Else = link(n.Else, dir) })
		}
	}
	if node.HasChannel() {
		e.paintSignalLinks(p, dock, y, node, i, g)
	} else if y+60 <= dock.Max.Y {
		y = p.section(dock, y+5, "Local position", "m")
		v := e.current().local
		p.text(image.Rect(x, y, z, y+20), fmt.Sprintf("X %.2f   Y %.2f   Z %.2f", v[0], v[1], v[2]), theme.Small, theme.Soft, false)
		if hasLight && y+44 <= dock.Max.Y {
			lamp := e.store().Get(obj, gfx.SceneLightComponentID).(*gfx.SceneLight)
			p.pair(x, z, y+21, "Light intensity", fmt.Sprintf("%g", lamp.Intensity), theme.Jade)
		}
	}
}
