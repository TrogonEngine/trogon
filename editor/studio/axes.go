package studio

import (
	"image"
	"math"
	"slices"

	"github.com/trogonengine/trogon/core/contracts/platform"
	theme "github.com/trogonengine/ui/style/studio"
)

// The axes in the corner of the 3D view turn with it. A click on an end
// looks at the scene from there.
var sides = [...]struct {
	name       string
	axis       int
	sign       float32
	yaw, pitch float32
}{
	// A pitch of 0 stands for the project's default, so level is almost 0.
	{"Right", 0, 1, math.Pi / 2, 1e-4},
	{"Left", 0, -1, -math.Pi / 2, 1e-4},
	{"Top", 1, 1, 0, math.Pi / 2},
	{"Bottom", 1, -1, 0, -math.Pi / 2},
	{"Front", 2, 1, 0, 1e-4},
	{"Back", 2, -1, math.Pi, 1e-4},
}

const (
	axesReach = 34 // from the middle to the middle of an end
	axesBall  = 10
	axesWidth = 134
)

// lookFrom turns the view to one side, or to the opposite one if it is
// there already: the end in front covers the one behind it.
func (e *studio) lookFrom(i int) {
	at := func(i int) bool {
		s := sides[i]
		var way vec
		way[s.axis] = -s.sign
		return e.view.forward().Dot(way) > .99999
	}
	if at(i) {
		i ^= 1
	}
	e.view.yaw, e.view.pitch = sides[i].yaw, sides[i].pitch
	e.status = sides[i].name + " view    /    Drag with the right button to turn away"
}

func (e *studio) paintAxes(p painter) {
	r := e.viewRect(p.size)
	if !e.options().Axes3D || e.game.host != nil || r.Dx() < 240 || r.Dy() < 260 {
		return
	}
	left := r.Max.X - 10 - axesWidth
	mid := image.Pt(left+axesWidth/2, r.Min.Y+10+axesReach+axesBall)
	turn := e.view.rotation().Conjugate()
	type end struct {
		side  int
		at    image.Point
		depth float32
	}
	var ends []end
	for i, s := range sides {
		var way vec
		way[s.axis] = s.sign
		d := turn.Rotate(way)
		ends = append(ends, end{i, mid.Add(image.Pt(int(math.Round(float64(d[0]*axesReach))), int(math.Round(float64(-d[1]*axesReach))))), d[2]})
	}
	slices.SortStableFunc(ends, func(a, b end) int {
		switch {
		case a.depth < b.depth:
			return -1
		case a.depth > b.depth:
			return 1
		}
		return 0
	})
	ball := func(at image.Point) image.Rectangle {
		return image.Rect(at.X-axesBall, at.Y-axesBall, at.X+axesBall, at.Y+axesBall)
	}
	for _, n := range ends {
		s := sides[n.side]
		ink := [3]uint32{theme.AxisX, theme.AxisY, theme.AxisZ}[s.axis]
		b := ball(n.at)
		fill, letter := uint32(theme.Edge), ink
		if s.sign > 0 {
			strokeSegment(p.fill, r, mid, n.at, 1, ink)
			fill, letter = ink, theme.Edge
		} else {
			b = b.Inset(2)
		}
		if p.over(b) {
			fill, letter = theme.Bright, theme.Edge
		}
		p.box(b, b.Dx()/2, fill, ink)
		if s.sign > 0 {
			p.put(b, "XYZ"[s.axis:s.axis+1], theme.Small, letter, true, alignMid)
		}
	}
	// The end in front takes the press; one behind it keeps what still shows.
	var taken []image.Rectangle
	for _, n := range slices.Backward(ends) {
		s, b := sides[n.side], ball(n.at)
		for _, o := range taken {
			b = beside(b, o)
		}
		if min(b.Dx(), b.Dy()) < axesBall/2 {
			continue // a second press on the end in front looks from here
		}
		taken = append(taken, b)
		p.register(b, button{name: s.name + " view", field: "axes/" + s.name, do: func() { e.lookFrom(n.side) }})
	}

	state, tip := "on", "Perspective is on\nFar things look smaller. Click to turn it off."
	if e.view.ortho {
		state, tip = "off", "Perspective is off\nThings keep their size at any distance. Click to turn it on."
	}
	// In a corner that no end of an axis reaches, so that it is always free.
	b := ball(mid.Add(image.Pt(46, 46)))
	ink, face, icon := uint32(theme.Soft), uint32(theme.Rail), "cube"
	if e.view.ortho {
		icon = "tile"
	}
	if p.over(b) {
		ink, face = theme.Edge, theme.Bright
	}
	p.box(b, 5, face, theme.Bevel)
	p.icon(icon, b.Min.X+axesBall, b.Min.Y+axesBall, 13, ink)
	p.register(b, button{name: "Perspective", value: state, selected: !e.view.ortho, shortcut: "O", field: "axes/perspective", tip: tip, do: e.toggleOrtho})
}

// beside returns the largest part of b to one side of o.
func beside(b, o image.Rectangle) image.Rectangle {
	if !b.Overlaps(o) {
		return b
	}
	best := image.Rectangle{}
	for _, c := range []image.Rectangle{
		{b.Min, image.Pt(o.Min.X, b.Max.Y)}, {image.Pt(o.Max.X, b.Min.Y), b.Max},
		{b.Min, image.Pt(b.Max.X, o.Min.Y)}, {image.Pt(b.Min.X, o.Max.Y), b.Max},
	} {
		if !c.Empty() && c.Dx()*c.Dy() > best.Dx()*best.Dy() {
			best = c
		}
	}
	return best
}

// viewKey takes the keys that change only what is seen.
func (e *studio) viewKey(key platform.Key) bool {
	switch {
	case key == keyFrameAll, key == platform.KeyF && e.access.shift:
		e.frameAll()
	case key == keyOrtho && !e.flat:
		e.toggleOrtho()
	default:
		return false
	}
	return true
}

// viewItems are the entries about the view in the menu of empty space.
func (e *studio) viewItems(at image.Point) []popupItem {
	return []popupItem{
		{action{icon: "selection", label: "Frame everything", key: "Home"}, e.frameAll},
		{action{icon: "panel", label: "Saved views"}, func() { e.savedViews(at) }},
	}
}

// frameAll shows the whole scene.
func (e *studio) frameAll() {
	e.status = "Everything in view"
	if e.flat {
		e.frameMap(e.layerSize())
		return
	}
	v := &e.view
	lo, hi := vec{math.MaxFloat32, math.MaxFloat32, math.MaxFloat32}, vec{-math.MaxFloat32, -math.MaxFloat32, -math.MaxFloat32}
	found, land := false, false
	for i := range e.nodes {
		if e.nodes[i].hidden {
			continue
		}
		if e.nodes[i].land != nil {
			land = true
			continue
		}
		found = true
		a, b := v.bounds(&e.nodes[i])
		for k := range 3 {
			lo[k], hi[k] = min(lo[k], a[k]), max(hi[k], b[k])
		}
	}
	switch {
	case found:
		// Unlike the zoom, this has no limit: it is for finding what is far.
		size := hi.Sub(lo).Len()
		v.focus = lo.Add(hi).Mul(.5)
		v.distance = max(1, max(1.5, size*.55)/float32(math.Sin(float64(v.angle())/2)))
		if r := e.viewRect(e.layerSize()); r.Dx() > 0 && r.Dx() < r.Dy() {
			v.distance *= float32(r.Dy()) / float32(r.Dx())
		}
	case land:
		v.frameLand()
	default:
		v.focus, v.distance = vec{}, float32(e.options().CameraDistance)
	}
}
