package studio

import (
	"fmt"
	"image"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

func lightNodes(trigger gameplay.Node) []gameplay.Node {
	return []gameplay.Node{
		trigger,
		{Op: gameplay.Toggle, Next: 3},
		{Op: gameplay.Flag, Next: 4, Else: 5},
		{Op: gameplay.Light, Value: 0},
		{Op: gameplay.Light, Value: 1},
	}
}

// Check the flag even on quiet ticks so the lift continues moving after
// the signal expires. A second signal reverses travel at its current height.
func liftNodes(base float32) []gameplay.Node {
	return []gameplay.Node{
		{Op: gameplay.Receive, Channel: 1, Next: 2, Else: 3},
		{Op: gameplay.Toggle, Next: 3},
		{Op: gameplay.Flag, Next: 4, Else: 5},
		{Op: gameplay.Approach, Axis: 1, Speed: .05, Value: base + 1},
		{Op: gameplay.Approach, Axis: 1, Speed: .05, Value: base},
	}
}

type signalPeer struct {
	id     uuid.UUID
	name   string
	source core.Array
	index  int
}

type signalLinks struct {
	programs map[core.Array][]gameplay.Node
	matches  []signalPeer
	selected int
}

// Cache by immutable program identity so moving an entity does not force a
// recompile in either the inspector or the scene-wide signal map.
func (links *signalLinks) program(source core.Array, size int) []gameplay.Node {
	if links.programs == nil || len(links.programs) > size*2+32 {
		links.programs = make(map[core.Array][]gameplay.Node)
	}
	nodes, ok := links.programs[source]
	if !ok {
		if parsed, err := gameplay.Decode(source); err == nil {
			nodes = parsed
		}
		links.programs[source] = nodes
	}
	return nodes
}

func (e *studio) signalPeers(n gameplay.Node) []signalPeer {
	links := &e.logic.signals
	links.matches = links.matches[:0]
	st := e.store()
	for i := range e.nodes {
		entity := &e.nodes[i]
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
		nodes := links.program(g.Nodes, len(e.nodes))
		for j, peer := range nodes {
			if peer.HasChannel() && peer.Channel == n.Channel && peer.Op != n.Op {
				links.matches = append(links.matches, signalPeer{entity.id, entity.name, g.Nodes, j})
			}
		}
	}
	return links.matches
}

func (e *studio) paintSignalLinks(p painter, dock image.Rectangle, y int, node gameplay.Node, op int, g gameplay.Graph) {
	ui := &e.logic
	x, z := dock.Min.X+pad, dock.Max.X-pad
	peers := e.signalPeers(node)
	kind, hint := "Receivers", "Add a signal lift or light on this channel."
	if node.Op == gameplay.Receive {
		kind, hint = "Senders", "Add a signal switch on this channel."
	}
	ui.signals.selected = max(0, min(ui.signals.selected, len(peers)-1))
	at := ui.signals.selected
	count := fmt.Sprint(len(peers))
	if len(peers) > 1 {
		count = fmt.Sprintf("%d / %d", at+1, len(peers))
	}
	y = p.section(dock, y+4, kind, count)
	if len(peers) == 0 {
		if e.play == nil {
			p.paragraph(x, z, y, "No visible match. "+hint, theme.Soft, 3)
			return
		}
		p.text(image.Rect(x, y, z, y+ctlH), "No visible match", theme.Small, theme.Soft, false)
	} else {
		e.paintPeer(p, x, z, y, peers, at, node, g)
	}

	play, id := e.play, ui.id
	y += ctlH + 5
	if play != nil && play.Graphs != nil {
		r := play.Graphs
		status, tint := "Idle", uint32(theme.Quiet)
		if g.Pending&gameplay.Signal(node.Channel) != 0 && node.Op == gameplay.Receive {
			status, tint = "Queued", theme.Orange
		} else if r.Watch == id && r.Passed&(1<<op) != 0 {
			status, tint = "Sent", theme.Jade
			if node.Op == gameplay.Receive {
				status = "Received"
			}
		}
		y = p.pair(x, z, y, fmt.Sprintf("Channel %d", node.Channel), status, tint)
	}
	if lamp := e.current().light; lamp != nil && y+20 <= dock.Max.Y {
		p.pair(x, z, y, "Light intensity", fmt.Sprintf("%g", lamp.Intensity), theme.Jade)
	} else if y+20 <= dock.Max.Y {
		v := e.current().local
		p.text(image.Rect(x, y, z, y+20), fmt.Sprintf("X %.2f   Y %.2f   Z %.2f", v[0], v[1], v[2]), theme.Small, theme.Soft, false)
	}
}

func (e *studio) paintPeer(p painter, x, z, y int, peers []signalPeer, at int, node gameplay.Node, g gameplay.Graph) {
	ui := &e.logic
	left, right := x, z
	if len(peers) > 1 {
		left, right = x+35, z-35
		for _, dir := range []int{-1, 1} {
			l, label := x, "‹"
			if dir > 0 {
				l, label = z-31, "›"
			}
			p.button(image.Rect(l, y, l+31, y+ctlH), action{label: label}, button{field: "gameplay/peer", step: dir, do: func() {
				ui.signals.selected = (at + dir + len(peers)) % len(peers)
			}})
		}
	}
	peer, play, doc, id := peers[at], e.play, ui.doc, ui.id
	p.button(image.Rect(left, y, right, y+ctlH), action{label: "Open " + peer.name}, button{
		field: "gameplay/follow", name: fmt.Sprintf("Open %s, node %d on channel %d", peer.name, peer.index+1, node.Channel),
		do: func() {
			if !e.logicOpen() || ui.doc != doc || ui.id != id || e.play != play {
				return
			}
			if current, ok := e.logicGraph(); !ok || current.Nodes != g.Nodes {
				return
			}
			st := e.store()
			obj, ok := st.Lookup(peer.id)
			if !ok {
				return
			}
			if other, ok := st.Get(obj, gameplay.GraphComponentID).(*gameplay.Graph); !ok || other.Nodes != peer.source {
				return
			}
			for j := range e.nodes {
				if e.nodes[j].id == peer.id {
					e.pick(j, false)
					*ui = logicPanel{doc: doc, id: peer.id, selected: peer.index}
					e.focusPicked()
					e.remember()
					return
				}
			}
		},
	})
}
