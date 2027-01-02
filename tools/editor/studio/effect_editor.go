package studio

import (
	"fmt"
	"image"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/effects"
	"github.com/trogonengine/trogon/graphics/render"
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
	muted := map[string]bool{}
	solo := ""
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
		preview := g.Preview(muted, solo)
		if len(preview.Clips) == 0 {
			return nil
		}
		return preview.Append(p, []effects.Event{{Name: g.Clips[clip].Event}})
	}
	d.paint = func(p *previewPanel) {
		c := &g.Clips[clip]
		t := &g.Emitters[c.Template]
		p.heading(false, "Event links")
		p.stepper(false, "clip", fmt.Sprintf("Clip %d / %d", clip+1, len(g.Clips)), false, func(n int) { clip = (clip + n + len(g.Clips)) % len(g.Clips) })
		p.act(p.row(true), "lock", map[bool]string{true: "Unlock track", false: "Lock track"}[c.Locked], true, func() { c.Locked = !c.Locked })
		if c.Folder != "" {
			p.act(p.row(true), "mute", map[bool]string{true: "Unmute ", false: "Mute "}[muted[c.Folder]]+c.Folder, false, func() { muted[c.Folder] = !muted[c.Folder] })
			p.act(p.row(true), "solo", map[bool]string{true: "Clear solo", false: "Solo folder"}[solo == c.Folder], false, func() {
				if solo == c.Folder {
					solo = ""
				} else {
					solo = c.Folder
				}
			})
		}
		if c.Locked {
			return
		}
		p.stepper(true, "folder", "Folder "+c.Folder, true, func(n int) {
			names := []string{"", "Main", "Main/Details", "Weather"}
			c.Folder = names[(max(0, slices.Index(names, c.Folder))+len(names)+n)%len(names)]
		})
		p.act(p.row(true), "nest", "Nest copy of effect", false, func() {
			n := len(g.Clips)
			if err := g.Nest("Copy", g); err != nil {
				d.message = err.Error()
				return
			}
			clip = n
			d.dirty = true
		})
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
		p.number(false, "delay", fmt.Sprintf("Delay %d", c.Delay), true, func(n int) { c.Delay = uint32(max(0, min(1<<24, int(c.Delay)+5*n))) },
			number{name: "Delay", label: "Delay", now: float64(c.Delay), hi: 1 << 24, whole: true, set: func(v float64) error { c.Delay = uint32(v); return nil }})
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
		if n := len(g.Clips); n > 1 {
			p.act(p.row(false), "remove", "Remove link", true, func() {
				if len(g.Clips) != n {
					return // a second click before the next paint
				}
				g.Clips = slices.Delete(g.Clips, clip, clip+1)
				clip = min(clip, len(g.Clips)-1)
			})
		}
		p.heading(false, "Timeline   ·   60 Hz")
		p.number(false, "tick", fmt.Sprintf("Tick %d", tick), false, func(n int) { d.step(n * 10) },
			number{name: "Tick", label: "Tick", now: float64(tick), hi: 1 << 24, whole: true, set: func(v float64) error { tick = int(v); return nil }})
		p.act(p.row(false), "rewind", "Rewind", false, func() { tick = 0 })
		p.heading(true, t.Name+" template")
		s := &t.Source
		p.heading(false, "Particle motion")
		p.number(false, "lifetime", fmt.Sprintf("Life %.2f s", float32(s.Lifetime)/60), true, func(n int) { s.Lifetime = uint32(max(1, min(1<<24, int(s.Lifetime)+6*n))) },
			number{name: "Life", label: "Life", unit: "s", now: float64(s.Lifetime) / 60, lo: 1. / 60, hi: (1 << 24) / 60., set: func(v float64) error { s.Lifetime = uint32(math.Round(v * 60)); return nil }})
		p.number(false, "lift", fmt.Sprintf("Lift %.1f m/s", s.Velocity[1]), true, func(n int) { s.Velocity[1] += float32(n) * .25 },
			number{name: "Lift", label: "Lift", unit: "m/s", now: float64(s.Velocity[1]), lo: -endless, hi: endless, set: storeNumber(&s.Velocity[1])})
		p.number(false, "gravity", fmt.Sprintf("Accel Y %.1f", s.Acceleration[1]), true, func(n int) { s.Acceleration[1] += float32(n) * .5 },
			number{name: "Accel Y", label: "Accel Y", now: float64(s.Acceleration[1]), lo: -endless, hi: endless, set: storeNumber(&s.Acceleration[1])})
		if s.Mesh == 0 {
			p.number(false, "trail", fmt.Sprintf("Trail %.0f ms", s.TrailSeconds*1000), true, func(n int) { s.TrailSeconds = max(0, s.TrailSeconds+float32(n)*.01) },
				number{name: "Trail", label: "Trail", unit: "ms", now: float64(s.TrailSeconds * 1000), hi: endless, set: func(v float64) error { s.TrailSeconds = float32(v / 1000); return nil }})
		}
		p.act(p.row(false), "depth", "Depth collision · "+map[bool]string{true: "On", false: "Off"}[s.DepthCollision], true, func() { s.DepthCollision = !s.DepthCollision })
		if s.DepthCollision {
			p.number(false, "bounce", fmt.Sprintf("Bounce %.0f%%", 100*s.Restitution), true, func(n int) { s.Restitution = min(1, max(0, s.Restitution+.05*float32(n))) },
				number{name: "Bounce", label: "Bounce", unit: "%", now: float64(100 * s.Restitution), hi: 100, set: func(v float64) error { s.Restitution = float32(v / 100); return nil }})
		}
		p.number(true, "count", fmt.Sprintf("Count %d", s.Count), true, func(n int) { s.Count = uint32(min(256, max(1, int(s.Count)+n*8))) },
			number{name: "Count", label: "Count", now: float64(s.Count), lo: 1, hi: 256, whole: true, set: func(v float64) error { s.Count = uint32(v); return nil }})
		p.number(true, "distance", fmt.Sprintf("Range %.0f m", s.Distance), true, func(n int) { s.Distance = max(0, s.Distance+float32(n)*2) },
			number{name: "Range", label: "Range", unit: "m", now: float64(s.Distance), hi: endless, set: storeNumber(&s.Distance)})
		p.number(true, "weight", fmt.Sprintf("Budget %.0f%%", s.Significance*100), true, func(n int) { s.Significance = max(.05, min(1, s.Significance+.05*float32(n))) },
			number{name: "Budget", label: "Budget", unit: "%", now: float64(s.Significance * 100), lo: 5, hi: 100, set: func(v float64) error { s.Significance = float32(v / 100); return nil }})
		p.heading(true, "Clip envelope")
		curve := []*[]effects.Key{&c.Size, &c.Opacity, &c.Speed}[channel]
		p.act(p.row(true), "channel", []string{"Size", "Opacity", "Speed"}[channel], false, func() { channel = (channel + 1) % 3 })
		at := uint32(min(int(c.Duration), max(tick-int(c.Delay), 0)))
		// The buttons look again: the keys can change before the next paint.
		find := func() (int, bool) {
			return slices.BinarySearchFunc(*curve, at, func(k effects.Key, a uint32) int { return int(k.Tick) - int(a) })
		}
		i, found := find()
		value := float32(1)
		if found {
			value = (*curve)[i].Value
		}
		setKey := func(v float32) {
			k := effects.Key{Tick: at, Value: max(0, min(1024, v))}
			if i, found := find(); found {
				(*curve)[i] = k
			} else {
				*curve = slices.Insert(*curve, i, k)
			}
		}
		p.number(true, "key", fmt.Sprintf("Key %d  ×%.2f", at, value), true, func(n int) { setKey(value + float32(n)*.1) },
			number{name: fmt.Sprintf("Key %d", at), label: fmt.Sprintf("Key %d  ×", at), now: float64(value), hi: 1024, set: func(v float64) error { setKey(float32(v)); return nil }})
		if found {
			p.act(p.row(true), "delete", "Remove key", true, func() {
				if i, found := find(); found {
					*curve = slices.Delete(*curve, i, i+1)
				}
			})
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
