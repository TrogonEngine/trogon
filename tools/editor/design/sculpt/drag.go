package sculpt

import (
	"image"
	"math"
)

// Paint keeps one edit per gesture. Reopening a document preserves the
// gesture boundaries, including the order of changes to the light ramp.
type Paint struct {
	Edits []PaintEdit
	redo  []PaintEdit
}

type PaintEdit struct {
	Dabs     []Stroke `json:",omitempty"`
	Boundary *float32 `json:",omitempty"`
}

func (p *Paint) Undo() bool {
	i := len(p.Edits) - 1
	if i < 0 {
		return false
	}
	p.redo = append(p.redo, p.Edits[i])
	p.Edits = p.Edits[:i]
	return true
}

func (p *Paint) Redo() bool {
	i := len(p.redo) - 1
	if i < 0 {
		return false
	}
	p.Edits = append(p.Edits, p.redo[i])
	p.redo = p.redo[:i]
	return true
}

func (p Paint) Boundary() float32 {
	for i := len(p.Edits) - 1; i >= 0; i-- {
		if b := p.Edits[i].Boundary; b != nil {
			return *b
		}
	}
	return .6
}

func (p *Paint) SetBoundary(value float32, first bool) {
	value = min(float32(1), max(float32(0), value))
	i := len(p.Edits) - 1
	if first || i < 0 || p.Edits[i].Boundary == nil || len(p.redo) > 0 {
		p.Edits = append(p.Edits, PaintEdit{Boundary: &value})
		p.redo = nil
	} else {
		p.Edits[i].Boundary = &value
	}
}

func (p Paint) Replay(mask *image.Gray) {
	clear(mask.Pix)
	for _, e := range p.Edits {
		for _, s := range e.Dabs {
			s.Apply(mask)
		}
	}
}

// Drag traces across the projected surface in screen space. UV interpolation
// only happens within a single triangle so a seam cannot paint across an atlas.
type Drag struct {
	last    image.Point
	started bool
	drawing bool
}

func (d *Drag) Paint(p *Paint, mask *image.Gray, view Preview, pt image.Point, brush Stroke) (invalidUV bool) {
	if !pt.In(image.Rect(0, 0, view.Width, view.Height)) || !(brush.Radius > 0 && brush.Radius <= 1) {
		return false
	}
	stamp := func(uv [2]float32) {
		if !d.drawing || len(p.Edits) == 0 || len(p.redo) > 0 || p.Edits[len(p.Edits)-1].Boundary != nil {
			p.redo = nil
			p.Edits = append(p.Edits, PaintEdit{})
			d.drawing = true
		}
		e := &p.Edits[len(p.Edits)-1]
		brush.UV = uv
		e.Dabs = append(e.Dabs, brush)
		brush.Apply(mask)
	}
	at := func(pt image.Point) Hit { return view.Pixels[pt.Y*view.Width+pt.X] }
	var prev Hit
	start := pt
	if d.started {
		start = d.last
		prev = at(start)
		if pt == start {
			return false
		}
	}
	d.last = pt
	d.started = true
	delta := pt.Sub(start)
	steps := max(1, delta.X, -delta.X, delta.Y, -delta.Y)
	for i := 1; i <= steps; i++ {
		curr := at(start.Add(delta.Mul(i).Div(steps)))
		if !curr.Covered {
			prev = Hit{}
			continue
		}
		if !curr.validUV() {
			invalidUV = true
			prev = Hit{}
			continue
		}
		if prev.Covered && prev.validUV() && prev.triangle == curr.triangle {
			dx, dy := curr.UV[0]-prev.UV[0], curr.UV[1]-prev.UV[1]
			distance := math.Hypot(float64(dx), float64(dy))
			if distance == 0 {
				continue
			}
			count := int(math.Ceil(distance / max(float64(brush.Radius)*.6, 1/float64(mask.Rect.Dx()))))
			for j := 1; j < count; j++ {
				t := float32(j) / float32(count)
				stamp([2]float32{prev.UV[0] + t*dx, prev.UV[1] + t*dy})
			}
		}
		stamp(curr.UV)
		prev = curr
	}
	return invalidUV
}

func (h Hit) validUV() bool { return h.UV[0] >= 0 && h.UV[0] <= 1 && h.UV[1] >= 0 && h.UV[1] <= 1 }
