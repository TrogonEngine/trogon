// Package gameplay runs per-entity event, condition and action graphs on
// fixed simulation ticks. The same graph data drives Studio Play and games.
package gameplay

import (
	"fmt"
	"math"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

//go:generate go run github.com/trogonengine/trogon/foundation/core/tools/schemagen -lock ../schema.lock

// Graph stores the program in the scene, and its local state in saves,
// snapshots and rollback. Edit the program with Encode and Decode. Raise
// Pulse before a tick to send an interaction to this entity. Pending holds
// the signal channels delivered to this graph for the next tick.
//
//god3:component name=gameplay.graph id=19 version=1
type Graph struct {
	Nodes   core.Array `god3:"id=1,name=rules,class=authored,element=text,items=32"`
	Started bool       `god3:"id=2,name=started,class=runtime"`
	Flag    bool       `god3:"id=3,name=flag,class=runtime"`
	Pulse   bool       `god3:"id=4,name=pulse,class=runtime"`
	Pending uint32     `god3:"id=5,name=pending,class=runtime"`
}

// Script links an entity to a project .tmod file. Each play world owns
// the running instances and their private state.
//
//god3:component name=gameplay.script id=52 version=1
type Script struct {
	File core.Text `god3:"id=1,name=file,class=authored"`
}

// Animation links an object to animations/<clip>.clip in the project.
// Play starts at frame zero on the first world tick.
//
//god3:component name=gameplay.animation id=54 version=1
type Animation struct {
	Clip     core.Text `god3:"id=1,name=clip,class=authored"`
	Loop     bool      `god3:"id=2,name=loop,class=authored"`
	Elapsed  uint64    `god3:"id=3,name=elapsed,class=runtime"`
	PingPong bool      `god3:"id=4,name=ping_pong,class=authored"`
	Target   core.Text `god3:"id=5,name=target,class=authored"`
}

// Register adds the authored gameplay components for tools and games.
// Games can instead include Plugin in their app.
func Register(a *core.App) error {
	return world.Register(a, GraphType(), world.Define[Script](Script{}),
		world.Define[MaterialResponse](DefaultMaterialResponse()),
		world.Define[Animation](Animation{}))
}

// GraphType provides the same defaults to standalone simulation stores.
func GraphType() world.ComponentType {
	empty, _ := core.NewArray(core.KindText, nil)
	return world.Define[Graph](Graph{Nodes: empty})
}

const (
	MaxNodes    = 32
	MaxChannels = 32
	Start       = "start"
	Every       = "every"
	Interact    = "interact"
	Receive     = "receive"
	Send        = "send"
	Below       = "below"
	Flag        = "flag"
	Toggle      = "toggle"
	Move        = "move"
	Approach    = "approach"
	Set         = "set"
	Turn        = "turn"
	Scale       = "scale"
	Light       = "light"
)

// A Node routes to Next on success and Else on a failed condition. Node
// numbers start at 1. Zero ends the tick. All links point forward so even
// an untrusted graph terminates within MaxNodes instructions. Send and
// Receive use channels 1 to MaxChannels. Approach moves toward Value by
// at most Speed metres per tick on the selected local axis.
type Node struct {
	Op      string  `json:"op"`
	Axis    int     `json:"axis,omitzero"`
	Value   float32 `json:"value,omitzero"`
	Speed   float32 `json:"speed,omitzero"`
	Channel int     `json:"channel,omitzero"`
	Next    int     `json:"next,omitzero"`
	Else    int     `json:"else,omitzero"`
}

func (n Node) Branch() bool {
	return n.Op == Start || n.Op == Every || n.Op == Interact || n.Op == Receive || n.Op == Below || n.Op == Flag
}

func (n Node) HasChannel() bool { return n.Op == Send || n.Op == Receive }

// Signal returns the bit for a one-based channel, or zero if out of range.
func Signal(channel int) uint32 {
	if channel < 1 || channel > MaxChannels {
		return 0
	}
	return 1 << (channel - 1)
}

// Channels describes the send and receive operations declared by a program.
// Each channel appears at most once per direction, regardless of branching.
// Runner.Sent reports which channels actually fired on a particular tick.
type Channels struct {
	Sends, Listens uint32
}

func SignalChannels(nodes []Node) Channels {
	var c Channels
	for _, n := range nodes {
		switch n.Op {
		case Send:
			c.Sends |= Signal(n.Channel)
		case Receive:
			c.Listens |= Signal(n.Channel)
		}
	}
	return c
}

func (n Node) HasAxis() bool {
	return n.Op == Below || n.Op == Move || n.Op == Approach || n.Op == Set || n.Op == Turn || n.Op == Scale
}

func (n Node) HasValue() bool {
	return n.HasAxis() || n.Op == Every || n.Op == Light
}

// Validate checks all nodes including currently disconnected ones.
func Validate(nodes []Node) error {
	if len(nodes) > MaxNodes {
		return fmt.Errorf("graph exceeds %d nodes", MaxNodes)
	}
	for i, n := range nodes {
		id := i + 1
		for _, dst := range [...]int{n.Next, n.Else} {
			if dst != 0 && (dst <= id || dst > len(nodes)) {
				return fmt.Errorf("node %d has invalid link %d", id, dst)
			}
		}
		if !n.Branch() && n.Else != 0 {
			return fmt.Errorf("node %d has no false output", id)
		}
		if n.Axis < 0 || n.Axis > 2 || n.Axis != 0 && !n.HasAxis() {
			return fmt.Errorf("node %d has invalid axis", id)
		}
		if math.IsNaN(float64(n.Value)) || math.Abs(float64(n.Value)) > 1e6 || n.Value != 0 && !n.HasValue() {
			return fmt.Errorf("node %d has invalid value", id)
		}
		if n.Channel != 0 && !n.HasChannel() || n.HasChannel() && Signal(n.Channel) == 0 {
			return fmt.Errorf("node %d has invalid signal channel", id)
		}
		if n.Op != Approach && n.Speed != 0 {
			return fmt.Errorf("node %d has no speed", id)
		}
		switch n.Op {
		case Approach:
			if !(n.Speed > 0 && n.Speed <= 1e6) {
				return fmt.Errorf("node %d requires a positive speed up to 1000000", id)
			}
		case Every:
			if n.Value < 1 || n.Value != float32(int(n.Value)) {
				return fmt.Errorf("node %d requires a positive whole tick interval", id)
			}
		case Scale:
			if n.Value <= 0 {
				return fmt.Errorf("node %d requires positive scale", id)
			}
		case Light:
			if n.Value < 0 {
				return fmt.Errorf("node %d requires nonnegative intensity", id)
			}
		case Start, Interact, Send, Receive, Below, Flag, Toggle, Move, Set, Turn:
		default:
			return fmt.Errorf("node %d has unknown operation %q", id, n.Op)
		}
	}
	return nil
}
