package ui

import (
	"image"
	"image/draw"
	"math"
	"slices"

	"github.com/trogonengine/trogon/contracts/ui"
)

// Outlined strokes remain readable against bright and dark geometry.
func (d chrome) axisLine(from, to image.Point, radius int, tint uint32) {
	dx, dy := to.X-from.X, to.Y-from.Y
	steps := max(1, absInt(dx), absInt(dy))
	if steps > 256 {
		return
	}
	line := solid(tint)
	for k := 0; k <= steps; k++ {
		x, y := from.X+dx*k/steps, from.Y+dy*k/steps
		draw.Draw(d.RGBA, image.Rect(x-radius, y-radius, x+1+radius, y+1+radius), line, image.Point{}, draw.Src)
	}
}
func absInt(i int) int {
	if i < 0 {
		return -i
	}
	return i
}

func (d chrome) gizmo(p ui.Editor) {
	axes := [3]uint32{0xff786b, 0x6fe899, 0x76baff}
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
	center := image.Pt(view.Max.X-62, view.Min.Y+62)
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
		x := int(math.Round(float64(v[0] * 34)))
		y := int(math.Round(float64(-v[1] * 34)))
		d.axisLine(center, center.Sub(image.Pt(x/2, y/2)), 0, mixRGB(axes[i], coal))
		to := center.Add(image.Pt(x, y))
		d.axisLine(center, to, 1, coal)
		d.axisLine(center, to, 0, axes[i])
		d.mount(image.Rect(-10, -10, 10, 10).Add(to), axes[i], axes[i], coal)
		d.label(to.X-4, to.Y-8, 10, string("XYZ"[i]), 11, coal, axes[i], true)
	}
	d.fill(image.Rect(-3, -3, 4, 4).Add(center), typeBright)
}
