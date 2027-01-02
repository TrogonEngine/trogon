package studio

import (
	"fmt"
	"image"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/gameplay"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// The graph occupies the viewport only. Leave the normal hierarchy and
// Inspector available, including when the user swaps the two docks.
func (e *studio) logicCanvas() bool {
	if e.logic.sceneView || e.componentFields || e.compare.run != nil || e.design.on || e.char.on || !e.logicOpen() {
		return false
	}
	_, ok := e.logicGraph()
	return ok
}

func (e *studio) selectLogicStep(dir int) {
	if e.logic.mapView {
		e.logic.route.move(dir)
	} else {
		e.logic.selected = max(0, min(len(e.logic.nodes)-1, e.logic.selected+dir))
	}
	e.painted = image.Point{}
}

type flowLayout struct {
	rect             [gameplay.MaxNodes]image.Rectangle
	level            [gameplay.MaxNodes]int
	top, rows, total int
}

// Place both arms of a branch side by side when neither depends on
// the other. Shared destinations sit below all of their predecessors.
// Rows stay in program order so keyboard navigation and scrolling agree.
func arrangeFlow(nodes []gameplay.Node, selected int, area image.Rectangle) flowLayout {
	const height = 60
	var f flowLayout
	var columns [gameplay.MaxNodes]int
	for i, n := range nodes {
		level := f.level[i]
		if i > 0 {
			prev := f.level[i-1]
			if level == 0 || columns[prev] == 2 && level <= prev {
				level = prev + 1
			}
			level = max(level, prev)
		}
		f.level[i] = level
		columns[level]++
		f.total = level + 1
		for _, dst := range [...]int{n.Next, n.Else} {
			if dst > 0 {
				f.level[dst-1] = max(f.level[dst-1], level+1)
			}
		}
	}
	// Allow four rows above the replay ruler at the minimum window size.
	// Branch labels need 22 pixels of space between cards.
	f.rows = max(1, min(f.total, area.Dy()/(height+28)))
	f.top = max(0, min(f.total-f.rows, f.level[selected]-f.rows/2))
	step := min(136, area.Dy()/f.rows)
	y := (area.Min.Y + area.Max.Y - (f.rows-1)*step - height) / 2
	mid := (area.Min.X + area.Max.X) / 2
	w := min(232, (area.Dx()-72)/2)
	for i := range nodes {
		level := f.level[i]
		if level < f.top || level >= f.top+f.rows {
			continue
		}
		x := mid
		if columns[level] > 1 {
			x -= (w + 26) / 2
			if i > 0 && f.level[i-1] == level {
				x += w + 26
			}
		}
		a := y + (level-f.top)*step
		f.rect[i] = image.Rect(x-w/2, a, x-w/2+w, a+height)
	}
	return f
}

func (e *studio) paintLogicCanvas(p painter, view image.Rectangle, edit func([]gameplay.Node)) {
	ui := &e.logic
	buttonBox := image.Rect(view.Max.X-104, view.Min.Y+8, view.Max.X-12, view.Min.Y+40)
	changeView := func() { ui.sceneView = !ui.sceneView; ui.wire = 0 }
	if ui.sceneView {
		p.button(buttonBox, action{icon: "git-branch", label: "Graph"}, button{field: "gameplay/view", do: changeView})
		return
	}
	p.fill(view, theme.Coal)
	area := view
	area.Min.Y += 48
	mid := (view.Min.X + view.Max.X) / 2
	gap := max(24, max(area.Dx(), area.Dy())/42)
	for x := mid - (mid-area.Min.X-8)/gap*gap; x < area.Max.X-5; x += gap {
		for y := area.Min.Y + gap/2; y < area.Max.Y-5; y += gap {
			p.fill(image.Rect(x, y, x+2, y+2), 0x22272b)
		}
	}
	p.fill(image.Rect(view.Min.X, view.Min.Y, view.Max.X, area.Min.Y), 0x181b1e)
	p.hline(view.Min.X, view.Max.X, area.Min.Y, theme.Seam)
	p.icon("git-branch", view.Min.X+23, view.Min.Y+24, 17, theme.Jade)
	title := e.current().name
	if ui.mapView {
		title = "Signal map"
	}
	if checks := ui.checks; checks != nil {
		if r := checks.replay; r != nil {
			title = fmt.Sprintf("%s  /  Replay  /  Tick %d", e.current().name, r.target)
		} else {
			result := checks.report.Checks[checks.at]
			title = fmt.Sprintf("%s  /  %s  /  Tick %d", result.Entity, checks.version(), result.Tick)
		}
	} else if e.reviewReturn != nil {
		title += "  /  Test copy"
	} else if review := ui.review; review != nil && e.play == nil {
		if review.current {
			title += "  /  Current"
		} else {
			title += "  /  Proposed"
		}
	}
	nodes := ui.nodes
	right := view.Max.X - 12
	if ui.checks == nil {
		p.button(buttonBox, action{icon: "cube", label: "Scene"}, button{field: "gameplay/view", do: changeView})
		right = buttonBox.Min.X
	}
	if ui.checks == nil && (ui.mapView || slices.ContainsFunc(nodes, gameplay.Node.HasChannel)) {
		label := "Signals"
		if ui.mapView {
			label = "Graph"
		}
		right -= 104
		p.button(image.Rect(right, buttonBox.Min.Y, right+100, buttonBox.Max.Y), action{icon: "git-branch", label: label}, button{field: "gameplay/map", do: func() {
			ui.mapView = !ui.mapView
			ui.route.channel, ui.route.page, ui.wire = 0, 0, 0
		}})
	}
	if ui.mapView {
		e.paintSignalMap(p, area, &right)
		p.text(image.Rect(view.Min.X+40, view.Min.Y, right-8, area.Min.Y), title, theme.Body, theme.Bright, true)
		return
	}
	p.text(image.Rect(view.Min.X+40, view.Min.Y, right-110, area.Min.Y), title, theme.Body, theme.Bright, true)
	if len(nodes) == 0 {
		p.put(area, "Add a rule to see its flow", theme.Body, theme.Soft, false, alignMid)
		return
	}
	f := arrangeFlow(nodes, ui.selected, area)
	x, y := right-103, view.Min.Y+8
	p.button(image.Rect(x, y, x+26, y+32), action{label: "‹", off: ui.selected == 0}, button{field: "gameplay/back-step", name: "Previous operation", do: func() { e.selectLogicStep(-1) }})
	p.put(image.Rect(x+26, y, x+73, y+32), fmt.Sprintf("%d/%d", ui.selected+1, len(nodes)), theme.Small, theme.Soft, false, alignMid)
	p.button(image.Rect(x+73, y, x+99, y+32), action{label: "›", off: ui.selected == len(nodes)-1}, button{field: "gameplay/forward-step", name: "Next operation", do: func() { e.selectLogicStep(1) }})
	var trace, passed uint32
	failedStep := -1
	if checks := ui.checks; checks != nil {
		result := checks.report.Checks[checks.at]
		path := result.Trace
		if r := checks.replay; r != nil {
			path = r.paths[ui.id]
		} else if !result.OK {
			failedStep = result.Operation - 1
		}
		trace, passed = path.Visited, path.Passed
	} else if e.play != nil && e.play.Graphs != nil {
		runner := e.play.Graphs
		if t := runner.Traces[ui.id]; t.Program == ui.source {
			trace, passed = t.Visited, t.Passed
		} else if runner.Traces == nil && runner.Watch == ui.id {
			trace, passed = runner.Visited, runner.Passed
		}
	}
	for i, n := range nodes {
		if f.rect[i].Empty() {
			continue
		}
		for side, dst := range [2]int{n.Next, n.Else} {
			if side == 1 && !n.Branch() {
				continue
			}
			active := trace&(1<<i) != 0 && (side == 0) == (passed&(1<<i) != 0)
			e.flowEdge(p, area, &f, i, side, dst, active, edit)
		}
	}
	for i, n := range nodes {
		r := f.rect[i]
		if r.Empty() {
			continue
		}
		active := trace&(1<<i) != 0
		selected := i == ui.selected
		bg, border := uint32(0x22272c), uint32(0x414950)
		if active {
			bg, border = 0x19332f, theme.Jade
		}
		if selected {
			border = theme.Orange
		}
		if i == failedStep {
			border, bg = theme.Danger, 0x3e292a
		}
		if p.over(r) && !active {
			bg = theme.Raised
		}
		p.box(r.Add(image.Pt(0, 3)), 10, theme.Edge, theme.Edge)
		if selected {
			ring := uint32(0x543c28)
			if i == failedStep {
				ring = 0x602e2c
			}
			p.box(r.Inset(-2), 11, ring, ring)
		}
		p.box(r, 9, bg, border)
		icon, title, detail, c := stepCaption(n)
		cx, cy := r.Min.X+28, (r.Min.Y+r.Max.Y)/2
		left := r.Min.X + 55
		if r.Dx() > 166 {
			p.box(image.Rect(cx-17, cy-17, cx+17, cy+17), 8, theme.Coal, theme.Coal)
			p.icon(icon, cx, cy, 18, c)
		} else {
			left = r.Min.X + 10
		}
		p.text(image.Rect(left, r.Min.Y+8, r.Max.X-7, cy+1), title, theme.Body, theme.Bright, true)
		p.text(image.Rect(left, cy, r.Max.X-6, r.Max.Y-7), detail, theme.Small, theme.Soft, false)
		p.register(r, button{name: title, value: detail, role: "listitem", field: fmt.Sprintf("gameplay/node/%d", i+1), selected: selected, do: func() {
			if wire := ui.wire; edit != nil && wire != 0 {
				source := max(wire, -wire)
				if source >= i+1 {
					e.fail(fmt.Errorf("choose a later step"))
					return
				}
				next := slices.Clone(nodes)
				if wire > 0 {
					next[source-1].Next = i + 1
				} else {
					next[source-1].Else = i + 1
				}
				edit(next)
				ui.wire = 0
			}
			ui.selected = i
		}})
	}
	p.scroll(area.Max.X, area.Min.Y+5, area.Max.Y-5, f.top, f.rows, f.total)
}

func stepCaption(n gameplay.Node) (icon, title, detail string, tint uint32) {
	title = logicTitles[n.Op]
	icon, tint = "cube", theme.AxisZ
	switch n.Op {
	case gameplay.Interact:
		return "play", title, "Player input", theme.Violet
	case gameplay.Start:
		return "play", title, "First tick", theme.Violet
	case gameplay.Every:
		return "refresh", title, fmt.Sprintf("Every %g ticks", n.Value), theme.Violet
	case gameplay.Send, gameplay.Receive:
		return "git-branch", title, fmt.Sprintf("Channel %d", n.Channel), theme.Violet
	case gameplay.Flag:
		return "flag", "Flag on?", "Condition", theme.Orange
	case gameplay.Toggle:
		return "refresh", title, "Off ↔ On", theme.Jade
	case gameplay.Light:
		return "settings", title, fmt.Sprintf("Light · %g", n.Value), theme.Orange
	case gameplay.Approach:
		detail = fmt.Sprintf("%c → %g m · %g/tick", "XYZ"[n.Axis], n.Value, n.Speed)
	case gameplay.Turn:
		detail = fmt.Sprintf("%c · %g°", "XYZ"[n.Axis], n.Value)
	case gameplay.Scale:
		detail = fmt.Sprintf("%c · %g×", "XYZ"[n.Axis], n.Value)
	case gameplay.Below:
		icon, tint = "git-branch", theme.Orange
		detail = fmt.Sprintf("%c < %g m", "XYZ"[n.Axis], n.Value)
	default:
		detail = fmt.Sprintf("%c · %g m", "XYZ"[n.Axis], n.Value)
	}
	return
}

// Draw immediate paths into the top of each child. Longer edges travel
// around the widest row and enter the side of the destination.
func (e *studio) flowEdge(p painter, area image.Rectangle, f *flowLayout, i, side, dst int, active bool, edit func([]gameplay.Node)) {
	ui := &e.logic
	r := f.rect[i]
	x, y := (r.Min.X+r.Max.X)/2, r.Max.Y
	mid := (area.Min.X + area.Max.X) / 2
	color := uint32(0x66717b)
	if active {
		color = theme.Jade
	}
	wire := i + 1
	if side == 1 {
		wire = -wire
	}
	if ui.wire == wire {
		color = theme.Orange
	}
	// Both outputs share a baseline, even when one jumps over a row.
	bend := y + 18
	for j := i + 1; j < len(ui.nodes); j++ {
		if f.level[j] > f.level[i] && !f.rect[j].Empty() {
			bend = (f.rect[j].Min.Y + y) / 2
			break
		}
	}
	if dst != 0 {
		target := f.rect[dst-1]
		if target.Empty() {
			p.vline(x, y, area.Max.Y-4, color)
		} else if f.level[dst-1] == f.level[i]+1 {
			tx := (target.Min.X + target.Max.X) / 2
			bend = (target.Min.Y + y) / 2
			if side == 0 || ui.nodes[i].Next == 0 || active {
				p.vline(x, y, bend+1, color)
			}
			p.hline(min(x, tx), max(x, tx)+1, bend, color)
			p.vline(tx, bend, target.Min.Y, color)
			for k := range 5 {
				p.hline(tx-k, tx+k+1, target.Min.Y-1-k, color)
			}
		} else {
			rail, edge, dir := area.Max.X-14, target.Max.X, 1
			if side == 0 && x <= mid {
				rail, edge, dir = area.Min.X+14, target.Min.X, -1
			}
			if x == mid {
				rail = mid + dir*min(160, (area.Dx()-22)/2)
			}
			to := (target.Min.Y + target.Max.Y) / 2
			if side == 0 || ui.nodes[i].Next == 0 || active {
				p.vline(x, y, bend+1, color)
			}
			p.hline(min(x, rail), max(x, rail)+1, bend, color)
			p.vline(rail, bend, to+1, color)
			p.hline(min(rail, edge), max(rail, edge)+1, to, color)
			for k := range 5 {
				p.vline(edge+dir*k, to-k, to+k+1, color)
			}
		}
	}
	if !ui.nodes[i].Branch() && !ui.editing {
		return
	}
	text, offset := "Next", 32
	if ui.nodes[i].Branch() {
		text, offset = "Yes", -34
		if side == 1 {
			text, offset = "No", 34
		}
	}
	if dst == 0 && !ui.editing {
		text += " · end"
	}
	cx := x + offset
	bend = min(bend, area.Max.Y-13)
	cell := image.Rect(cx-27, bend-11, cx+27, bend+11)
	bg, ink := uint32(theme.Coal), uint32(theme.Quiet)
	if active {
		ink = theme.Jade
	}
	if ui.editing && edit != nil {
		bg = theme.Steel
		if p.over(cell) {
			bg = theme.Raised
		}
		if ui.wire == wire {
			bg, ink = theme.Orange, theme.OnOrange
		}
		p.register(cell, button{name: fmt.Sprintf("Step %d %s output", i+1, text), value: fmt.Sprint(dst), selected: ui.wire == wire, field: fmt.Sprintf("gameplay/wire/%d", wire), do: func() {
			if ui.wire != wire {
				ui.wire = wire
				ui.selected = i
				return
			}
			next := slices.Clone(ui.nodes)
			if side == 0 {
				next[i].Next = 0
			} else {
				next[i].Else = 0
			}
			edit(next)
			ui.wire = 0
		}})
	}
	p.box(cell, 5, bg, bg)
	p.put(cell, text, theme.Caption, ink, true, alignMid)
}
