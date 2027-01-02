package studio

import (
	"fmt"
	"image"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// The base pins inputs only. Both copies start on the current map.
type routeComparison struct {
	scene    *project.Scene
	base     map2d.Route
	revision uint64
	run      *map2d.Comparison
	at       int
}

func (e *studio) pinRoute() {
	r, err := map2d.ReadRoute(e.scene.Document)
	if err != nil {
		e.fail(err)
		return
	}
	e.compare = routeComparison{scene: e.scene, base: r}
	e.status = fmt.Sprintf("Pinned %d ticks    /    Edit a hold, then choose Compare", r.Len())
}

func (e *studio) compareRoute() {
	c := &e.compare
	if c.scene != e.scene || c.run != nil || e.play != nil || e.game.host != nil {
		return
	}
	d := e.scene.Document
	st, ok := world.StoreOf(d.World())
	if !ok {
		return
	}
	r, err := map2d.ReadRoute(d)
	if err == nil {
		c.run, err = map2d.NewComparison(st, c.base, r, 1)
	}
	if err != nil {
		e.fail(err)
		return
	}
	c.revision, c.at = d.Revision(), 0
	e.leaveControls()
	e.status = "Comparing routes    /    Esc to return"
}

func (e *studio) closeComparison() {
	e.compare.run = nil
	e.leaveControls()
	e.painted = image.Point{}
	e.status = "Back to route editing"
}

// Bound work between frames, including when the two routes are identical.
func (e *studio) pollRouteComparison() {
	c := &e.compare
	if c.scene != e.scene {
		*c = routeComparison{}
		return
	}
	r := c.run
	if r == nil {
		return
	}
	if e.scene.Document.Revision() != c.revision || e.conflict != nil || !e.flat {
		e.closeComparison()
		return
	}
	if r.Done() {
		return
	}
	deadline := time.Now().Add(3 * time.Millisecond)
	for range 120 {
		if err := r.Step(); err != nil {
			e.closeComparison()
			e.fail(err)
			return
		}
		if r.Done() {
			if r.First == 0 {
				e.status = "Routes match    /    Esc to return"
			} else {
				c.at = int(r.First) - 1
				e.status = fmt.Sprintf("First change at tick %d    /    Left and Right to step    /    Esc to return", r.First)
			}
			break
		}
		if time.Now().After(deadline) {
			break
		}
	}
	e.painted = image.Point{}
}

func (c *routeComparison) move(delta int) {
	if c.run != nil && c.run.Done() {
		c.at = max(0, min(len(c.run.Frames)-1, c.at+delta))
	}
}

func (e *studio) comparisonKey(key platform.Key) {
	switch key {
	case platform.KeyEscape:
		e.closeComparison()
	case platform.KeyLeft:
		e.compare.move(-1)
	case platform.KeyRight:
		e.compare.move(1)
	}
	e.painted = image.Point{}
}

func (e *studio) paintComparison(p painter, dock image.Rectangle) {
	c := &e.compare
	r := c.run
	y := p.panel(dock, "Route comparison", "60 Hz") + pad
	x, z := dock.Min.X+pad, dock.Max.X-pad
	mid := (x + z) / 2
	line := func(text string, col uint32) {
		p.text(image.Rect(x, y, z, y+18), text, theme.Small, col, false)
		y += 18
	}
	p.button(image.Rect(x, y, z, y+ctlH), action{label: "Back to route", key: "Esc"}, button{field: "compare/back", do: e.closeComparison})
	y += ctlH + 6
	if !r.Done() {
		line(fmt.Sprintf("Simulated %d ticks", len(r.Frames)), theme.Soft)
		return
	}
	f := r.Frames[c.at]
	step := func(d int) button { return button{field: "compare/tick", step: d, do: func() { c.move(d) }} }
	p.stepNumber(image.Rect(x, y, z, y+ctlH), "", fmt.Sprintf("Tick %d / %d", f.Tick, len(r.Frames)), 0, &[2]button{step(-1), step(1)},
		number{name: "Tick", label: "Tick", now: float64(c.at + 1), lo: 1, hi: float64(len(r.Frames)), whole: true, set: func(v float64) error { c.move(int(v) - 1 - c.at); return nil }})
	y += ctlH + 4
	jump := func(lo, hi int, field, label string, tick uint64) {
		p.button(image.Rect(lo, y, hi, y+ctlH), action{label: label, off: tick == 0}, button{field: "compare/" + field, do: func() {
			if tick > 0 {
				c.at = int(tick) - 1
			}
		}})
	}
	jump(x, mid-2, "first", "First change", r.First)
	jump(mid+2, z, "body", "First body", r.FirstBody)
	y += ctlH + 5
	state := "No state change"
	if r.FirstState > 0 {
		state = fmt.Sprintf("First state change at %d", r.FirstState)
	}
	line(state, theme.Soft)
	id := f.Base.Player.ID
	if f.Base.Ended {
		id = f.Edited.Player.ID
	}
	dynamic := f.Base.Body.ID != (uuid.UUID{})
	if dynamic {
		id = f.Base.Body.ID
	}
	name := "Player"
	for _, n := range e.nodes {
		if n.id == id {
			name = n.name
			break
		}
	}
	line(id.String()[28:]+"    "+name, theme.Bright)
	show := func(title string, s map2d.Sample, col uint32) {
		y += 6
		if s.Ended {
			line(title+"    /    Ended", col)
			return
		}
		line(title+"    /    "+routeNames[s.Input], col)
		m := s.Player
		if dynamic {
			m = s.Body
		}
		line(fmt.Sprintf("Position   %.6f   %.6f", m.Position[0], m.Position[1]), theme.Bright)
		line(fmt.Sprintf("Velocity   %.6f   %.6f", m.Velocity[0], m.Velocity[1]), theme.Bright)
		if dynamic {
			sleep := "Awake"
			if m.Sleeping {
				sleep = "Asleep"
			}
			line(fmt.Sprintf("%s   Rad %.2f   Spin %.2f", sleep, m.Rotation, m.AngularVelocity), theme.Soft)
		} else {
			flags := "Player"
			if s.OnFloor {
				flags += "   Floor"
			}
			if s.OnWall {
				flags += "   Wall"
			}
			if s.OnCeiling {
				flags += "   Ceiling"
			}
			line(flags, theme.Soft)
		}
		contacts := fmt.Sprintf("Contacts %d", s.Contacts)
		if s.Contact.Body != (uuid.UUID{}) {
			contacts += fmt.Sprintf("   %s / %s", s.Contact.Body.String()[:6], s.Contact.Other.String()[:6])
		}
		shade := uint32(theme.Soft)
		if f.ContactsChanged {
			shade = theme.Orange
		}
		line(contacts, shade)
		if s.Contact.Body != (uuid.UUID{}) {
			line(fmt.Sprintf("%s    Impulse %.4f N s", s.Contact.Phase, s.Contact.Impulse), shade)
		}
	}
	show("Base", f.Base, theme.Jade)
	show("Edited", f.Edited, theme.Orange)
}
