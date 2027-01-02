package studio

import (
	"image"
	"math"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// meshSize is how big the mesh of n is in the world, in metres.
func (e *studio) meshSize(n node) (vec, bool) {
	s := e.view.meshes.loaded[n.mesh.Mesh]
	if n.mesh.Mesh == (uuid.UUID{}) || s == nil || !s.ok {
		return vec{}, false
	}
	size := s.half.Mul(2)
	for i := range size {
		size[i] = float32(math.Abs(float64(size[i] * n.pose.Scale[i])))
	}
	return size, true
}

// sizeRows show the size in metres under the scale. A scale of 0.5 says
// little when the mesh itself is 2 m wide, as the engine's cube is.
func (e *studio) sizeRows() []partRow {
	if len(e.subjects()) != 1 {
		return nil
	}
	n := e.subject()
	size, ok := e.meshSize(n)
	if !ok {
		return nil
	}
	return []partRow{{laneRowH, func(p painter, r image.Rectangle) {
		x0, x1, y := r.Min.X+pad, r.Max.X-pad, r.Min.Y
		p.text(image.Rect(x0, y, x1, y+18), "Size", theme.Small, theme.Soft, true)
		p.put(image.Rect(x0+50, y, x1, y+18), "metres", theme.Caption, theme.Quiet, false, alignRight)
		p.tip(image.Rect(x0, y, x1, y+18), "Size\nHow wide, high and deep the object is. A new size changes the scale.")
		y += 18
		for lane := range 3 {
			box := image.Rect(x0+(x1-x0+4)*lane/3, y, x0+(x1-x0+4)*(lane+1)/3-4, y+ctlH-2)
			name := []string{"Width", "Height", "Depth"}[lane]
			if size[lane] < 1e-6 || e.partsBlocked() != nil {
				p.well(box, false)
				value := "flat"
				if size[lane] >= 1e-6 {
					value = laneNumber(size[lane])
				}
				p.text(image.Rect(box.Min.X+7, box.Min.Y, box.Max.X-4, box.Max.Y), value, theme.Small, theme.Quiet, false)
				continue
			}
			p.numberField(box, laneNumber(size[lane]), number{name: name, field: "lane/size/" + name, unit: "m", now: float64(size[lane]), lo: .001, hi: 1e5,
				set: func(v float64) error { return e.setSize(lane, float32(v)) }})
		}
	}}}
}

// setSize scales the object along one of its axes until it is that long.
func (e *studio) setSize(lane int, metres float32) error {
	if err := e.partsBlocked(); err != nil {
		return err
	}
	n := e.subject()
	size, ok := e.meshSize(n)
	if !ok || size[lane] == 0 {
		return nil
	}
	scale := n.size
	scale[lane] *= metres / size[lane]
	e.setPart(partKey{comp: world.TransformComponentID, field: 3}, "Change size", func(core.Value) (core.Value, error) { return core.Vec3Value(scale), nil })
	return nil
}
