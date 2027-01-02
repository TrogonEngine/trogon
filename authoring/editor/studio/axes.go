package studio

import (
	"image"
	"math"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// Each face of the view cube looks at the scene from one of these sides.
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
	axesReach = 35 // from the middle to the centre of the hit target
	axesHit   = 11
	axesWidth = 92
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
	mid := image.Pt(left+axesWidth/2, r.Min.Y+7+axesReach+axesHit)
	turn := e.view.rotation().Conjugate()
	type end struct {
		side  int
		at    image.Point
		depth float32
	}
	var ends []end
	var basis [3]axisPoint
	for i, s := range sides {
		var way vec
		way[s.axis] = s.sign
		d := turn.Rotate(way)
		if s.sign > 0 {
			basis[s.axis] = axisPoint{d[0], -d[1]}
		}
		// Spread the auxiliary hit targets around the cube. A side aimed
		// directly at the camera uses the face itself instead.
		offset := axisPoint{d[0], -d[1]}
		if offset.Len() > .12 {
			offset = offset.Normalize().Mul(axesReach)
		} else {
			offset = axisPoint{}
		}
		ends = append(ends, end{i, mid.Add(axisPixel(offset)), d[2]})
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
	hitBox := func(at image.Point) image.Rectangle {
		return image.Rect(at.X-axesHit, at.Y-axesHit, at.X+axesHit, at.Y+axesHit)
	}
	center := axisAt(mid)
	cube := hitBox(mid).Inset(-9)
	centered := false
	bounds := hitBox(mid).Inset(-axesReach - 2)
	area := bounds.Inset(-4)
	area.Max.Y = mid.Y + 74
	reveal := p.over(area)
	l := p.axisLayer(bounds)
	// The end in front takes the press; one behind it keeps what still shows.
	var taken []image.Rectangle
	hot := -1
	for _, n := range slices.Backward(ends) {
		s, b := sides[n.side], hitBox(n.at)
		if n.at == mid {
			if centered {
				continue
			}
			b, centered = cube, true
		} else {
			b = beside(b, cube)
		}
		for _, o := range taken {
			b = beside(b, o)
		}
		if min(b.Dx(), b.Dy()) < axesHit/2 {
			continue
		}
		taken = append(taken, b)
		if p.over(b) {
			hot = n.side
		}
		if reveal && n.at != mid {
			l.viewTick(center, axisAt(n.at), hot == n.side)
		}
		sign := "+"
		if s.sign < 0 {
			sign = "-"
		}
		p.register(b, button{name: s.name + " view", field: "axes/" + s.name, tip: s.name + " view\n" + sign + "XYZ"[s.axis:s.axis+1], do: func() { e.lookFrom(n.side) }})
	}
	// Pick a visible face by intersecting the orthographic camera ray
	// with the three facing planes. The nearest plane bounds the cube.
	faceAt := func(pt image.Point) int {
		q := axisAt(pt).Sub(center)
		best := float32(math.MaxFloat32)
		side := ends[len(ends)-1].side
		for _, n := range ends {
			if n.depth <= 0 {
				continue
			}
			s := sides[n.side]
			z := (cubeHalf - s.sign*basis[s.axis].Dot(q)) / n.depth
			if z < best {
				best, side = z, n.side
			}
		}
		return side
	}
	if hot < 0 && p.over(cube) {
		hot = faceAt(e.mouse)
	}
	if !centered {
		p.register(cube, button{name: "View cube", field: "view/cube", tip: sides[faceAt(e.mouse)].name + " view",
			begin: func(pt image.Point) { e.lookFrom(faceAt(pt)); e.redraw() },
			do:    func() { e.lookFrom(faceAt(mid)) }})
	}
	for _, n := range ends {
		if n.depth > 0 {
			l.cubeFace(center, basis, n.side, hot == n.side)
		}
	}
	l.draw(&e.cubeImage)

	state, tip := "on", "Perspective is on\nFar things look smaller. Click to turn it off."
	if e.view.ortho {
		state, tip = "off", "Perspective is off\nThings keep their size at any distance. Click to turn it on."
	}
	b := image.Rect(mid.X-29, mid.Y+49, mid.X+29, mid.Y+71)
	ink, face, label := uint32(theme.Soft), uint32(theme.Rail), "Persp"
	if e.view.ortho {
		label = "Ortho"
	}
	if p.over(b) {
		ink, face = theme.Edge, theme.Bright
	}
	if reveal {
		p.box(b, 5, face, theme.Bevel)
		p.put(b, label, theme.Small, ink, true, alignMid)
	}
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
		e.fitView(lo, hi, .55)
	case land:
		v.frameLand()
	default:
		v.focus, v.distance = vec{}, float32(e.options().CameraDistance)
	}
}
