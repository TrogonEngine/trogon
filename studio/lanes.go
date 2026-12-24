package studio

import (
	"errors"
	"image"
	"math"
	"strconv"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/world"
	"github.com/trogonengine/editor/browser"
	"github.com/trogonengine/editor/inspector"
	theme "github.com/trogonengine/ui/style/studio"
)

// Several sets of angles make the same rotation. Show the one the user typed
// for as long as the rotation is still that one.
type typedAngles struct {
	turn    mgl32.Quat
	degrees vec
}

func (e *studio) degrees(id uuid.UUID, turn mgl32.Quat) vec {
	if t, ok := e.angles[id]; ok && t.turn == turn {
		return t.degrees
	}
	return inspector.Degrees(turn)
}

// setLane applies a field's typed number, or its drag by delta metres, to
// one root of the selection.
func (e *studio) setLane(g *fieldGesture, r *transformRoot, number, delta float32) error {
	switch f := g.field; {
	case f < rotationX:
		if !g.typing {
			number = r.from.Position[f] + delta
		}
		r.to.Position[f] = number
	case f < scaleX:
		lane := f - rotationX
		if e.angles == nil {
			e.angles = make(map[uuid.UUID]typedAngles)
		}
		if g.angles == nil {
			g.angles = make(map[uuid.UUID]typedAngles)
		}
		was, ok := g.angles[r.id]
		if !ok {
			was = typedAngles{r.from.Rotation, e.degrees(r.id, r.from.Rotation)}
			g.angles[r.id] = was
		}
		angles := was.degrees
		if !g.typing {
			number = angles[lane] + delta*50
		}
		angles[lane] = number
		r.to.Rotation = inspector.Rotation(angles)
		e.angles[r.id] = typedAngles{r.to.Rotation, angles}
	default:
		lane := f - scaleX
		if g.typing {
			if number == 0 {
				return errors.New("Scale cannot be 0")
			}
		} else if number = r.from.Scale[lane] + delta; r.from.Scale[lane] > 0 {
			number = max(.01, number)
		} else {
			number = min(-.01, number)
		}
		r.to.Scale[lane] = number
	}
	return nil
}

// nextLane moves on from a typed value to the next number of the transform.
func (e *studio) nextLane(g *fieldGesture) {
	if e.drag != nil {
		return // the value was refused
	}
	step := componentField(1)
	if e.access.shift {
		step = swatch - 1
	}
	e.beginField((g.field+step)%swatch, image.Point{}, browser.Item{}, true)
}

func laneNumber(v float32) string {
	r := math.Round(float64(v)*1000) / 1000
	if r == 0 {
		r = 0 // not -0
	}
	return strconv.FormatFloat(r, 'f', -1, 64)
}

// paintLanes draws position, rotation and scale of the selection, three
// numbers a row. Drag a number to change it, or click it to type.
func (e *studio) paintLanes(p painter, dock image.Rectangle, y int) int {
	p.hline(dock.Min.X, dock.Max.X, y, theme.Seam)
	y += 6
	for row := range 3 {
		y = e.paintLane(p, dock, y, row)
	}
	return y + 4
}

const laneRowH = 18 + ctlH + 2

// resetLane puts the position, the rotation or the scale back to none.
func (e *studio) resetLane(row int) {
	v, _ := new(world.IdentityTransform()).GetField(core.FieldID(row + 1))
	e.setPart(partKey{comp: world.TransformComponentID, field: core.FieldID(row + 1)}, "Reset "+[]string{"position", "rotation", "scale"}[row],
		func(core.Value) (core.Value, error) { return v, nil })
}

// laneValues are the numbers of a node's transform.
func (e *studio) laneValues(n node) [swatch]float32 {
	a := e.degrees(n.id, n.turn)
	return [swatch]float32{n.local[0], n.local[1], n.local[2], a[0], a[1], a[2], n.size[0], n.size[1], n.size[2]}
}

// paintLane draws the position, the rotation or the scale.
func (e *studio) paintLane(p painter, dock image.Rectangle, y, row int) int {
	n, g := e.current(), e.componentGesture()
	values := e.laneValues(n)
	var mixed [swatch]bool
	for _, id := range e.group {
		if other, ok := e.find(id); ok {
			for f, v := range e.laneValues(other) {
				mixed[f] = mixed[f] || laneNumber(v) != laneNumber(values[f])
			}
		}
	}
	x0, x1 := dock.Min.X+pad, dock.Max.X-pad
	f0 := componentField(row * 3)
	title := []string{"Position", "Rotation", "Scale"}[row]
	at := p.text(image.Rect(x0, y, x1, y+18), title, theme.Small, theme.Soft, true)
	rest := float32(row / 2) // the scale's is 1
	for lane := range componentField(3) {
		if (laneNumber(values[f0+lane]) != laneNumber(rest) || mixed[f0+lane]) && e.partsBlocked() == nil {
			at += 4
			p.reset(image.Rect(at, y, at+18, y+18), title, button{field: "lane/reset/" + title, do: func() { e.resetLane(row) }})
			at += 18
			break
		}
	}
	p.put(image.Rect(at+8, y, x1, y+18), []string{"metres", "degrees", "times"}[row], theme.Caption, theme.Quiet, false, alignRight)
	tip := fieldTip("world.transform", &world.Transform{}.Schema().Fields[row])
	p.tip(image.Rect(x0, y, x1, y+18), tip)
	y += 18
	for lane, tint := range []uint32{theme.AxisX, theme.AxisY, theme.AxisZ} {
		f := f0 + componentField(lane)
		r := image.Rect(x0+(x1-x0+4)*lane/3, y, x0+(x1-x0+4)*(lane+1)/3-4, y+ctlH-2)
		typing := g != nil && g.field == f && g.typing
		value := laneNumber(values[f])
		if mixed[f] {
			value = "Mixed"
		}
		p.well(r, g != nil && g.field == f)
		p.text(image.Rect(r.Min.X+7, r.Min.Y, r.Min.X+19, r.Max.Y), "XYZ"[lane:lane+1], theme.Small, tint, true)
		in := image.Rect(r.Min.X+20, r.Min.Y, r.Max.X-4, r.Max.Y)
		if typing {
			value = g.line.shown()
			p.line(in, &g.line)
		} else {
			p.text(in, value, theme.Small, theme.Bright, false)
		}
		p.register(r, button{name: fieldNames[f], role: "textbox", field: slotID(f), value: value, editing: typing, tip: tip,
			begin: func(pt image.Point) { e.beginField(f, pt, browser.Item{}, false) },
			do:    func() { e.beginField(f, image.Point{}, browser.Item{}, true) }})
	}
	return y + ctlH + 2
}
