package studio

import (
	"fmt"
	"image"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/gameplay"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// Show one channel at a time. An entity can appear on both sides but
// multiple operations on the same port do not duplicate the entity.
type signalMap struct {
	channel, page, pages int
	channels             []int
	entities             []mapGraph
	sides                [2][]mapGraph
}

type mapGraph struct {
	id      uuid.UUID
	name    string
	nodes   []gameplay.Node
	ports   gameplay.Channels
	target  int
	pending uint32
	trace   gameplay.Trace
}

func (m *signalMap) move(dir int) {
	if m.page+dir >= 0 && m.page+dir < m.pages {
		m.page += dir
		return
	}
	i := slices.Index(m.channels, m.channel) + dir
	if i >= 0 && i < len(m.channels) {
		m.channel, m.page = m.channels[i], 0
		if dir < 0 {
			m.page = len(m.entities)
		}
	}
}

func (e *studio) collectSignals() {
	ui, st := &e.logic, e.store()
	m := &ui.route
	m.entities = m.entities[:0]
	m.channels = m.channels[:0]
	var mask uint32
	for _, entity := range e.nodes {
		if entity.key != "" {
			continue
		}
		obj, ok := st.Lookup(entity.id)
		if !ok {
			continue
		}
		g, ok := st.Get(obj, gameplay.GraphComponentID).(*gameplay.Graph)
		if !ok {
			continue
		}
		source, target := g.Nodes, -1
		if r := ui.review; r != nil && e.play == nil {
			target = r.index(entity.id)
			if target >= 0 && !r.current {
				source = r.targets[target].Proposed
			}
		}
		nodes := ui.signals.program(source, len(e.nodes))
		ports := gameplay.SignalChannels(nodes)
		mask |= ports.Sends | ports.Listens
		entry := mapGraph{id: entity.id, name: entity.name, nodes: nodes, ports: ports, target: target, pending: g.Pending}
		if e.play != nil && e.play.Graphs != nil {
			if trace := e.play.Graphs.Traces[entity.id]; trace.Program == source {
				entry.trace = trace
			}
		}
		m.entities = append(m.entities, entry)
	}
	for ch := 1; ch <= gameplay.MaxChannels; ch++ {
		if mask&gameplay.Signal(ch) != 0 {
			m.channels = append(m.channels, ch)
		}
	}
	if mask&gameplay.Signal(m.channel) == 0 {
		m.channel, m.page = 0, 0
		if ui.selected < len(ui.nodes) && ui.nodes[ui.selected].HasChannel() {
			m.channel = ui.nodes[ui.selected].Channel
		} else if i := slices.IndexFunc(ui.nodes, gameplay.Node.HasChannel); i >= 0 {
			m.channel = ui.nodes[i].Channel
		} else if len(m.channels) > 0 {
			m.channel = m.channels[0]
		}
	}
	bit := gameplay.Signal(m.channel)
	m.sides[0], m.sides[1] = m.sides[0][:0], m.sides[1][:0]
	for _, g := range m.entities {
		if g.ports.Sends&bit != 0 {
			m.sides[0] = append(m.sides[0], g)
		}
		if g.ports.Listens&bit != 0 {
			m.sides[1] = append(m.sides[1], g)
		}
	}
}

func (e *studio) paintSignalMap(p painter, area image.Rectangle, right *int) {
	e.collectSignals()
	m := &e.logic.route
	if len(m.channels) == 0 {
		p.put(area, "No signals here yet. One graph sends, another waits.", theme.Body, theme.Soft, false, alignMid)
		return
	}
	// Shrink long programs into a summary before paginating busy channels.
	limit := max(1, min(5, (area.Dy()/2-88)/21))
	height := 58 + 21*limit
	rows := max(1, (area.Dy()-20)/(height+22))
	count := max(len(m.sides[0]), len(m.sides[1]))
	m.pages = (count + rows - 1) / rows
	m.page = min(m.page, m.pages-1)
	if m.pages > 1 || len(m.channels) > 1 {
		i := slices.Index(m.channels, m.channel)
		label := fmt.Sprintf("Ch %d", m.channel)
		if m.pages > 1 {
			label = fmt.Sprintf("%d / %d", m.page+1, m.pages)
		}
		*right -= 114
		x, y := *right, area.Min.Y-40
		p.button(image.Rect(x, y, x+27, y+32), action{label: "‹", off: i == 0 && m.page == 0}, button{field: "gameplay/map-prev", name: "Previous signal page", do: func() { m.move(-1) }})
		p.put(image.Rect(x+27, y, x+83, y+32), label, theme.Small, theme.Soft, false, alignMid)
		p.button(image.Rect(x+83, y, x+110, y+32), action{label: "›", off: i == len(m.channels)-1 && m.page == m.pages-1}, button{field: "gameplay/map-next", name: "Next signal page", do: func() { m.move(1) }})
	}
	cx, cy := (area.Min.X+area.Max.X)/2, (area.Min.Y+area.Max.Y)/2
	w := min(234, (area.Dx()-204)/2)
	gap := min(104, (area.Dx()-2*w-144)/2)
	hub := image.Rect(cx-52, cy-41, cx+52, cy+41)
	ink, wire, bg := uint32(theme.Violet), uint32(0x777193), uint32(0x2c293c)
	sent := e.play != nil && e.play.Graphs != nil && e.play.Graphs.Sent&gameplay.Signal(m.channel) != 0
	note := "Next tick"
	if len(m.sides[0]) == 0 || len(m.sides[1]) == 0 {
		ink, wire, bg, note = theme.Orange, theme.Orange, 0x382c21, "Unmatched"
	} else if sent {
		ink, wire, bg, note = theme.Jade, theme.Jade, 0x19332f, "Sent"
	}
	for side, all := range m.sides {
		x := hub.Min.X - gap - w
		if side == 1 {
			x = hub.Max.X + gap
		}
		if len(all) == 0 {
			label := "No sender"
			if side == 1 {
				label = "No receiver"
			}
			p.put(image.Rect(x, cy-15, x+w, cy+15), label, theme.Body, theme.Orange, true, alignMid)
			continue
		}
		// A single sender stays visible on every page of receivers.
		start := min(m.page*rows, (len(all)-1)/rows*rows)
		group := all[start:min(start+rows, len(all))]
		total := -22
		for _, g := range group {
			total += 58 + 21*min(limit, len(g.nodes)) + 22
		}
		y := cy - total/2
		for _, g := range group {
			r := image.Rect(x, y, x+w, y+58+21*min(limit, len(g.nodes)))
			my := (r.Min.Y + r.Max.Y) / 2
			left, ly, end, ey := r.Max.X, my, hub.Min.X, cy
			if side == 1 {
				left, ly, end, ey = hub.Max.X, cy, r.Min.X, my
			}
			bend := (left + end) / 2
			stroke := wire
			if side == 0 && sent && g.trace.Sent&gameplay.Signal(m.channel) == 0 {
				stroke = 0x777193
			}
			p.hline(left, bend+1, ly, stroke)
			p.vline(bend, min(ly, ey), max(ly, ey)+1, stroke)
			p.hline(bend, end, ey, stroke)
			for k := range 6 {
				p.vline(end-1-k, ey-k, ey+k+1, stroke)
			}
			e.paintMapGraph(p, r, g, side, limit)
			y = r.Max.Y + 22
		}
	}
	p.box(hub, 12, bg, ink)
	p.icon("git-branch", cx, cy-20, 17, ink)
	p.put(image.Rect(hub.Min.X, cy-8, hub.Max.X, cy+12), fmt.Sprintf("Channel %d", m.channel), theme.Body, theme.Bright, true, alignMid)
	p.put(image.Rect(hub.Min.X, cy+13, hub.Max.X, cy+31), note, theme.Small, ink, false, alignMid)
}

func (e *studio) paintMapGraph(p painter, r image.Rectangle, g mapGraph, side, limit int) {
	ui := &e.logic
	channel, doc, play, review := ui.route.channel, ui.doc, e.play, ui.review
	op, label := gameplay.Send, "Sender"
	bit := gameplay.Signal(channel)
	fired := g.trace.Sent&bit != 0
	if fired {
		label = "Sent"
	}
	if side == 1 {
		op, label = gameplay.Receive, "Receiver"
		fired = g.trace.Received&bit != 0
		if fired {
			label = "Received"
		} else if play != nil && g.pending&bit != 0 {
			label = "Queued"
		}
	}
	step := slices.IndexFunc(g.nodes, func(n gameplay.Node) bool { return n.Op == op && n.Channel == channel })
	selectable := review == nil || g.target >= 0 || play != nil
	active := ui.id == g.id
	bg, edge := uint32(0x22272c), uint32(0x454c55)
	if active {
		edge = theme.Orange
	}
	if selectable && p.over(r) {
		bg = theme.Raised
	}
	p.box(r.Add(image.Pt(0, 3)), 10, theme.Edge, theme.Edge)
	p.box(r, 9, bg, edge)
	x, z, y := r.Min.X+13, r.Max.X-13, r.Min.Y+8
	tint := uint32(theme.Jade)
	if !selectable {
		tint = theme.Quiet
	}
	p.icon("cube", x+8, y+11, 16, tint)
	p.text(image.Rect(x+24, y, z-57, y+22), g.name, theme.Body, theme.Bright, true)
	ink := uint32(theme.Quiet)
	if fired || label == "Queued" {
		ink = theme.Jade
	}
	p.put(image.Rect(z-57, y, z, y+22), label, theme.Caption, ink, true, alignRight)
	p.hline(r.Min.X+1, r.Max.X-1, y+30, theme.Seam)
	y += 37
	start := max(0, min(step-limit/2, len(g.nodes)-limit))
	for j, n := range g.nodes[start:min(start+limit, len(g.nodes))] {
		icon, title, detail, c := stepCaption(n)
		if n.HasValue() || n.HasChannel() && n.Channel != channel {
			title = detail
		}
		bold := n.Op == op && n.Channel == channel
		ink := uint32(theme.Soft)
		if bold {
			ink = theme.Violet
		}
		if g.trace.Passed&(1<<(start+j)) != 0 {
			ink, c = theme.Jade, theme.Jade
		}
		left := x + 24
		if n.Op == gameplay.Approach && p.width(title, theme.Small, bold) > z-left {
			title = fmt.Sprintf("%c→%gm  %g/tick", "XYZ"[n.Axis], n.Value, n.Speed)
		}
		if p.width(title, theme.Small, bold) > z-left {
			left = x
		} else {
			p.icon(icon, x+7, y+10, 14, c)
		}
		p.text(image.Rect(left, y, z, y+20), title, theme.Small, ink, bold)
		y += 21
	}
	if !selectable {
		return
	}
	p.register(r, button{field: fmt.Sprintf("gameplay/map/%d/%s", side, g.id), role: "listitem", name: "Open " + g.name, value: label, selected: active, do: func() {
		if !e.logicOpen() || ui.doc != doc || e.play != play || ui.review != review {
			return
		}
		if review != nil && play == nil {
			e.selectReviewTarget(review, g.target)
			ui.mapView = false
			return
		}
		for i, n := range e.nodes {
			if n.id == g.id && n.key == "" {
				e.pick(i, false)
				*ui = logicPanel{id: g.id, doc: doc, selected: step}
				e.focusPicked()
				e.remember()
				return
			}
		}
	}})
}
