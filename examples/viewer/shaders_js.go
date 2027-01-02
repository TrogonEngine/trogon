package main

import (
	"fmt"
	"math"
	"strconv"
	"syscall/js"

	"github.com/trogonengine/trogon/graphics/scene3d"
)

// Only update frame data while users edit live parameters. The selected
// mesh, graph, current camera and playback state stay intact.
type shaderPanel struct {
	inputs           *scene3d.ShaderInputs
	el               func(string) js.Value
	ticking, deforms bool
	tintSlots        [16]bool
}

var componentIDs = [4]string{"shaderX", "shaderY", "shaderZ", "shaderW"}

func (p *shaderPanel) show(root *object) {
	var used [16]bool
	p.ticking, p.deforms = false, false
	p.tintSlots = [16]bool{}
	root.Visit(func(o *object) {
		clock, mask := o.Geometry.VertexInputs()
		p.deforms = p.deforms || o.Geometry.HasVertexGraph()
		p.ticking = p.ticking || clock
		for i := range used {
			used[i] = used[i] || mask&(1<<i) != 0
		}
		if o.Material == nil || o.Material.Graph == nil {
			return
		}
		g := o.Material.Graph
		p.ticking = p.ticking || g.Animated()
		for _, node := range g.Nodes {
			if node.Op == "uniform" && node.Value >= 0 && node.Value < float32(len(used)) {
				used[int(node.Value)] = true
				p.tintSlots[int(node.Value)] = true
			}
		}
	})
	slot := p.el("shaderSlot")
	slot.Set("textContent", "")
	for i, active := range used {
		if !active {
			continue
		}
		option := js.Global().Get("Option").New(fmt.Sprintf("Uniform %d", i), strconv.Itoa(i))
		slot.Call("appendChild", option)
	}
	empty := slot.Length() == 0
	p.el("shaderPanel").Set("hidden", empty && !p.ticking)
	p.el("shaderParams").Set("hidden", empty)
	p.el("shaderClock").Set("hidden", !p.ticking)
	if !empty {
		p.values()
	}
	p.clock()
}

func (p *shaderPanel) slot() int {
	i, _ := strconv.Atoi(p.el("shaderSlot").Get("value").String())
	return i
}
func (p *shaderPanel) values() {
	p.el("shaderTint").Set("hidden", !p.tintSlots[p.slot()])
	val := p.inputs.Uniforms[p.slot()]
	for i, id := range componentIDs {
		p.el(id).Set("value", fmt.Sprint(val[i]))
	}
	tint := scene3d.Material{Base: val}
	p.el("shaderTint").Set("value", fmt.Sprintf("#%06x", tint.Hex()))
}
func (p *shaderPanel) clock() {
	if !p.ticking {
		return
	}
	label := "Pause"
	if p.inputs.Paused {
		label = "Play"
	}
	p.el("shaderPlay").Set("textContent", label)
	p.sync()
}
func (p *shaderPanel) sync() {
	if !p.ticking {
		return
	}
	node := p.el("shaderTime")
	if !node.Equal(js.Global().Get("document").Get("activeElement")) {
		node.Set("value", strconv.FormatFloat(float64(p.inputs.Time), 'f', 2, 32))
	}
}

func (p *shaderPanel) bind(listen func(string, string, func(js.Value)), expose func(string, func([]js.Value) any)) {
	listen("shaderPlay", "click", func(js.Value) { p.inputs.Paused = !p.inputs.Paused; p.clock() })
	listen("shaderTime", "change", func(node js.Value) {
		n := node.Get("valueAsNumber").Float()
		if math.Abs(n) <= math.MaxFloat32 {
			p.inputs.Time = float32(n)
			p.inputs.Paused = true
		}
		node.Set("value", fmt.Sprint(p.inputs.Time))
		p.clock()
	})
	listen("shaderSlot", "change", func(js.Value) { p.values() })
	listen("shaderTint", "input", func(node js.Value) {
		n, _ := strconv.ParseUint(node.Get("value").String()[1:], 16, 32)
		color := scene3d.RGB(uint32(n))
		slot := p.slot()
		color[3] = p.inputs.Uniforms[slot][3]
		p.inputs.Uniforms[slot] = color
		p.values()
	})
	for i, id := range componentIDs {
		listen(id, "change", func(node js.Value) {
			if n := node.Get("valueAsNumber").Float(); math.Abs(n) <= math.MaxFloat32 {
				p.inputs.Uniforms[p.slot()][i] = float32(n)
			}
			p.values()
		})
	}
	expose("uniform", func(args []js.Value) any {
		slot := args[0].Int()
		u := &p.inputs.Uniforms[slot]
		if len(args) == 5 {
			for i := range u {
				u[i] = float32(args[i+1].Float())
			}
			if p.slot() == slot {
				p.values()
			}
		}
		return []any{u[0], u[1], u[2], u[3]}
	})
	expose("shaderTime", func(args []js.Value) any {
		if len(args) == 2 {
			p.inputs.Time = float32(args[0].Float())
			p.inputs.Paused = args[1].Bool()
			p.clock()
		}
		return map[string]any{"seconds": p.inputs.Time, "paused": p.inputs.Paused}
	})
}
