package studio

import (
	"fmt"
	"image"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/effects"
	"github.com/trogonengine/render"
)

func (e *studio) openEffects() {
	d, err := e.previewFile("effects.json", "GPU effects")
	if err != nil {
		e.status = err.Error()
		return
	}
	g := effects.Showcase()
	if d.original != nil {
		g, err = effects.LoadGraph(d.original)
		if err != nil {
			e.status = err.Error()
			return
		}
	}
	tick, clip, channel := 20, 0, 0
	d.encode = func() ([]byte, error) { return g.Save() }
	d.step = func(n int) { tick = max(0, min(tick+n, 1<<24)); d.redraw = true }
	d.draw = func(r *render.Renderer, p *gfx.FramePacket, panel image.Rectangle) error {
		if r.Caps().Backend != gfx.BackendVulkan {
			return fmt.Errorf("GPU effects require Vulkan")
		}
		aspect := float32(panel.Dx()) / float32(panel.Dy())
		p.Views = append(p.Views, gfx.View{Target: gfx.TargetPanel, X: uint32(panel.Min.X), Y: uint32(panel.Min.Y), Width: uint32(panel.Dx()), Height: uint32(panel.Dy()), View: mgl32.Translate3D(0, 0, -3.3/min(1, aspect)), Proj: gfx.PerspectiveReverseZ(.94, aspect, .1)})
		p.Sun = gfx.DirectionalLight{Direction: vec{-.4, -.6, -1}.Normalize(), Color: vec{1, .94, .83}}
		p.Environment = gfx.Environment{Exposure: 1, NoAO: true}
		p.Tick = uint64(tick)
		p.Alpha = 0
		return g.Append(p, []effects.Event{{Name: g.Clips[clip].Event}})
	}
	d.paint = func(p *previewPanel) {
		c := &g.Clips[clip]
		t := &g.Emitters[c.Template]
		p.heading(false, "Event links")
		p.stepper(false, "clip", fmt.Sprintf("Clip %d / %d", clip+1, len(g.Clips)), false, func(n int) { clip = (clip + n + len(g.Clips)) % len(g.Clips) })
		p.act(p.row(false), "event", "On "+c.Event, true, func() {
			for i, x := range g.Emitters {
				if x.Name == c.Event {
					c.Event = g.Emitters[(i+1)%len(g.Emitters)].Name
					return
				}
			}
			c.Event = g.Emitters[0].Name
		})
		p.act(p.row(false), "source", "Emit "+t.Name, true, func() { c.Template = (c.Template + 1) % len(g.Emitters) })
		p.stepper(false, "delay", fmt.Sprintf("Delay %d", c.Delay), true, func(n int) { c.Delay = uint32(max(0, min(1<<24, int(c.Delay)+5*n))) })
		if len(g.Clips) < 256 {
			p.act(p.row(false), "copy", "Add linked emitter", true, func() {
				x := *c
				x.Opacity = slices.Clone(x.Opacity)
				x.Size = slices.Clone(x.Size)
				x.Speed = slices.Clone(x.Speed)
				x.Offset[0] += .25
				clip = len(g.Clips)
				g.Clips = append(g.Clips, x)
			})
		}
		if len(g.Clips) > 1 {
			p.act(p.row(false), "remove", "Remove link", true, func() { g.Clips = slices.Delete(g.Clips, clip, clip+1); clip = min(clip, len(g.Clips)-1) })
		}
		p.heading(false, "Timeline   ·   60 Hz")
		p.stepper(false, "tick", fmt.Sprintf("Tick %d", tick), false, func(n int) { d.step(n * 10) })
		p.act(p.row(false), "rewind", "Rewind", false, func() { tick = 0 })
		p.heading(true, t.Name+" template")
		s := &t.Source
		p.heading(false, "Particle motion")
		p.stepper(false, "lifetime", fmt.Sprintf("Life %.2f s", float32(s.Lifetime)/60), true, func(n int) { s.Lifetime = uint32(max(1, min(1<<24, int(s.Lifetime)+6*n))) })
		p.stepper(false, "lift", fmt.Sprintf("Lift %.1f m/s", s.Velocity[1]), true, func(n int) { s.Velocity[1] += float32(n) * .25 })
		p.stepper(false, "gravity", fmt.Sprintf("Accel Y %.1f", s.Acceleration[1]), true, func(n int) { s.Acceleration[1] += float32(n) * .5 })
		if s.Mesh == 0 {
			p.stepper(false, "trail", fmt.Sprintf("Trail %.0f ms", s.TrailSeconds*1000), true, func(n int) { s.TrailSeconds = max(0, s.TrailSeconds+float32(n)*.01) })
		}
		p.act(p.row(false), "depth", "Depth collision · "+map[bool]string{true: "On", false: "Off"}[s.DepthCollision], true, func() { s.DepthCollision = !s.DepthCollision })
		if s.DepthCollision {
			p.stepper(false, "bounce", fmt.Sprintf("Bounce %.0f%%", 100*s.Restitution), true, func(n int) { s.Restitution = min(1, max(0, s.Restitution+.05*float32(n))) })
		}
		p.stepper(true, "count", fmt.Sprintf("Count %d", s.Count), true, func(n int) { s.Count = uint32(min(256, max(1, int(s.Count)+n*8))) })
		p.stepper(true, "distance", fmt.Sprintf("Range %.0f m", s.Distance), true, func(n int) { s.Distance = max(0, s.Distance+float32(n)*2) })
		p.stepper(true, "weight", fmt.Sprintf("Budget %.0f%%", s.Significance*100), true, func(n int) { s.Significance = max(.05, min(1, s.Significance+.05*float32(n))) })
		p.heading(true, "Clip envelope")
		curve := []*[]effects.Key{&c.Size, &c.Opacity, &c.Speed}[channel]
		p.act(p.row(true), "channel", []string{"Size", "Opacity", "Speed"}[channel], false, func() { channel = (channel + 1) % 3 })
		at := uint32(min(int(c.Duration), max(tick-int(c.Delay), 0)))
		i, found := slices.BinarySearchFunc(*curve, at, func(k effects.Key, a uint32) int { return int(k.Tick) - int(a) })
		value := float32(1)
		if found {
			value = (*curve)[i].Value
		}
		p.stepper(true, "key", fmt.Sprintf("Key %d  ×%.2f", at, value), true, func(n int) {
			k := effects.Key{Tick: at, Value: max(0, min(1024, value+float32(n)*.1))}
			if found {
				(*curve)[i] = k
			} else {
				*curve = slices.Insert(*curve, i, k)
			}
		})
		if found {
			p.act(p.row(true), "delete", "Remove key", true, func() { *curve = slices.Delete(*curve, i, i+1) })
		}
		for j := max(0, i-2); j < min(len(*curve), max(0, i-2)+4); j++ {
			k := (*curve)[j]
			p.act(p.row(true), fmt.Sprint("jump", j), fmt.Sprintf("%d     ×%.2f", k.Tick, k.Value), false, func() { tick = int(k.Tick) + int(c.Delay) })
		}
	}
	e.previewDoc = d
	e.buttons = nil
	e.painted = image.Point{}
}
