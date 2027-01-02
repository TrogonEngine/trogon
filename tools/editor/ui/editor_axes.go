package ui

import (
	"image"
	"math"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
	"github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// Outlined strokes remain readable against bright and dark geometry.
func (d chrome) axisLine(from, to image.Point, radius int, tint uint32) {
	dx, dy := to.X-from.X, to.Y-from.Y
	if max(absInt(dx), absInt(dy)) > 256 {
		return
	}
	half := float64(radius) + .5
	length := float64(dx*dx + dy*dy)
	box := image.Rectangle{Min: from, Max: to}.Canon()
	box.Max = box.Max.Add(image.Pt(1, 1))
	box = box.Inset(-radius - 1).Intersect(d.Rect)
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			px, py := float64(x-from.X), float64(y-from.Y)
			t := 0.0
			if length > 0 {
				t = max(0, min(1, (px*float64(dx)+py*float64(dy))/length))
			}
			if a := half + .5 - math.Hypot(px-t*float64(dx), py-t*float64(dy)); a > 0 {
				d.blend(image.Pt(x, y), tint, uint8(255*min(1, a)))
			}
		}
	}
}
func absInt(i int) int {
	if i < 0 {
		return -i
	}
	return i
}

func (d chrome) gizmo(p ui.Editor) {
	axes := [3]uint32{studio.AxisX, studio.AxisY, studio.AxisZ}
	for i, h := range p.Handles {
		if !h.Visible {
			continue
		}
		to := image.Pt(int(h.To[0]), int(h.To[1]))
		from := image.Pt(int(h.From[0]), int(h.From[1]))
		d.axisLine(from, to, 2, coal)
		d.axisLine(from, to, 1, axes[i])
		box := image.Rect(-14, -14, 14, 14).Add(to)
		d.mount(box, coal, axes[i], axes[i])
		d.label(to.X-5, to.Y-10, 12, string("XYZ"[i]), 15, axes[i], coal, true)
	}
	// A compass in the corner shows world axes even in local space.
	// It is never drawn over the running game or a cramped viewport.
	view := p.Dock.Viewport(p.Width, p.Height)
	if p.Playing || view.Dx() < 450 || view.Dy() < 320 || p.Orientation == ([3][3]float32{}) {
		return
	}
	center := ui.CompassCenter(view)
	order := []int{0, 1, 2}
	slices.SortStableFunc(order, func(a, b int) int {
		if p.Orientation[a][2] < p.Orientation[b][2] {
			return -1
		}
		if p.Orientation[a][2] > p.Orientation[b][2] {
			return 1
		}
		return 0
	})
	for _, i := range order {
		v := p.Orientation[i]
		x := int(math.Round(float64(v[0] * ui.CompassReach)))
		y := int(math.Round(float64(-v[1] * ui.CompassReach)))
		d.axisLine(center, center.Sub(image.Pt(x/2, y/2)), 0, mixRGB(axes[i], coal))
		to := center.Add(image.Pt(x, y))
		d.axisLine(center, to, 1, coal)
		d.axisLine(center, to, 0, axes[i])
		d.mount(image.Rect(-10, -10, 10, 10).Add(to), axes[i], axes[i], coal)
		d.label(to.X-4, to.Y-8, 10, string("XYZ"[i]), 11, coal, axes[i], true)
	}
	d.fill(image.Rect(-3, -3, 4, 4).Add(center), typeBright)
	d.viewCube(p)
}

// viewCube paints the faces turned to the camera, shaded by how squarely
// they face it, with an antialiased edge and the face name when legible.
func (d chrome) viewCube(p ui.Editor) {
	faces := p.ViewCube()
	names := [6]string{"RIGHT", "LEFT", "TOP", "BOTTOM", "FRONT", "BACK"}
	shade := func(f ui.CubeFace) uint32 {
		t := min(1, max(0, f.Facing))
		ch := func(lo, hi uint32) uint32 { return lo + uint32(float32(hi-lo)*t) }
		return ch(0x1e, 0x3a)<<16 | ch(0x26, 0x47)<<8 | ch(0x33, 0x5a)
	}
	for _, f := range faces {
		lo, hi := f.Corners[0], f.Corners[0]
		for _, c := range f.Corners {
			lo = [2]float32{min(lo[0], c[0]), min(lo[1], c[1])}
			hi = [2]float32{max(hi[0], c[0]), max(hi[1], c[1])}
		}
		fill := shade(f)
		for y := int(lo[1]); y <= int(hi[1]); y++ {
			for x := int(lo[0]); x <= int(hi[0]); x++ {
				n := 0
				for _, s := range [4][2]float32{{.25, .25}, {.75, .25}, {.25, .75}, {.75, .75}} {
					if f.Contains(float32(x)+s[0], float32(y)+s[1]) {
						n++
					}
				}
				if n > 0 {
					d.blend(image.Pt(x, y), fill, uint8(n*255/4))
				}
			}
		}
		for k := range 4 {
			a, b := f.Corners[k], f.Corners[(k+1)%4]
			d.axisLine(image.Pt(int(a[0]+.5), int(a[1]+.5)), image.Pt(int(b[0]+.5), int(b[1]+.5)), 0, 0x6b737b)
		}
	}
	for _, f := range faces {
		name := names[f.Face]
		w := textWidth(name, 9, true) + 2
		var cx, cy, wide float32
		lo, hi := f.Corners[0][0], f.Corners[0][0]
		for _, c := range f.Corners {
			cx, cy = cx+c[0]/4, cy+c[1]/4
			lo, hi = min(lo, c[0]), max(hi, c[0])
		}
		wide = hi - lo
		if f.Facing < .45 || float32(w) > wide*.95 {
			continue
		}
		fg := uint32(typeSoft)
		if f.Facing > .9 {
			fg = typeBright
		}
		d.label(int(cx)-w/2, int(cy)-7, w, name, 9, fg, shade(f), true)
	}
}
