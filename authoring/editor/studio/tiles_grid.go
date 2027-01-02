package studio

import (
	"image"
	"math"

	"github.com/trogonengine/trogon/authoring/editor/design/tilemap"
	"github.com/trogonengine/trogon/foundation/core/contracts/map2d"
	"github.com/trogonengine/trogon/graphics/render/scene/scene2d"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

var gridLabels = [...]string{map2d.Square: "Squares", map2d.Isometric: "Isometric", map2d.Hexagonal: "Hexagons"}

// tileLens tells which point of a map is under an overlay pixel.
type tileLens struct {
	m      *tilemap.Map
	origin [2]float32
	cam    scene2d.Camera
	px     image.Rectangle // what the picture shows, in overlay pixels
	scale  float64
}

// cell returns the cell under a pixel of the picture.
func (v tileLens) cell(x, y int) (tilemap.Point, bool) {
	px := (float64(v.px.Min.X+x)+.5)/v.scale - float64(v.cam.OffsetX)
	py := (float64(v.px.Min.Y+y)+.5)/v.scale - float64(v.cam.OffsetY)
	s := float64(v.cam.Scale)
	return v.m.CellAt(v.origin, float32(px/s), float32(-py/s))
}

// picture returns the pixels, from the picture's corner, where a cell's tile
// is drawn: as wide as the cell, standing on its lowest point.
func (v tileLens) picture(p tilemap.Point) (x0, y0, x1, y1 float64) {
	c := v.m.Centre(p)
	w, h := v.m.CellSize()
	s := float64(v.cam.Scale) * v.scale
	tall := float64(h)
	if t := v.m.Sheet.Tile; t[0] > 0 && t[1] > 0 {
		tall = float64(w) * float64(t[1]) / float64(t[0])
	}
	x0 = (float64(v.cam.OffsetX)+float64(v.origin[0]+c[0]-w/2)*float64(v.cam.Scale))*v.scale - float64(v.px.Min.X)
	y1 = (float64(v.cam.OffsetY)-float64(v.origin[1]+c[1]-h/2)*float64(v.cam.Scale))*v.scale - float64(v.px.Min.Y)
	return x0, y1 - tall*s, x0 + float64(w)*s, y1
}

// drawCells is drawTiles for a map of diamonds or hexagons: from the back to
// the front, as the game draws it.
func drawCells(v tileLens, sheet *image.RGBA, rects []image.Rectangle) *image.RGBA {
	m, dst := v.m, image.NewRGBA(image.Rectangle{Max: v.px.Size()})
	one := func(p tilemap.Point, t tilemap.Tile) {
		fx0, fy0, fx1, fy1 := v.picture(p)
		r := image.Rect(int(math.Round(fx0)), int(math.Round(fy0)), int(math.Round(fx1)), int(math.Round(fy1)))
		var col [4]uint8
		img := sheet != nil && int(t) < len(rects)
		if !img {
			k := rgba(missingTile)
			if sheet == nil && int(t) < len(tileColors) {
				k = rgba(tileColors[t])
			}
			col = [4]uint8{k.R, k.G, k.B, k.A}
		}
		in := r.Intersect(dst.Rect)
		for y := in.Min.Y; y < in.Max.Y; y++ {
			for x := in.Min.X; x < in.Max.X; x++ {
				at := dst.PixOffset(x, y)
				if img {
					o := sheet.PixOffset(rects[t].Min.X+(2*(x-r.Min.X)+1)*rects[t].Dx()/(2*r.Dx()), rects[t].Min.Y+(2*(y-r.Min.Y)+1)*rects[t].Dy()/(2*r.Dy()))
					over(dst.Pix[at:at+4], sheet.Pix[o:o+4])
				} else if q, _ := v.cell(x, y); q == p {
					over(dst.Pix[at:at+4], col[:])
				}
			}
		}
	}
	for l := range m.Layers {
		if m.Layers[l].Hidden {
			continue
		}
		// Cells of one sum are side by side on a map of diamonds, and rows on
		// one of hexagons.
		if m.Grid == map2d.Hexagonal {
			for y := m.Height - 1; y >= 0; y-- {
				for x, t := range m.Row(l, y) {
					if t != tilemap.Empty {
						one(tilemap.Point{X: x, Y: y}, t)
					}
				}
			}
			continue
		}
		for sum := m.Width + m.Height - 2; sum >= 0; sum-- {
			for y := max(0, sum-m.Width+1); y <= min(sum, m.Height-1); y++ {
				p := tilemap.Point{X: sum - y, Y: y}
				if t := m.At(l, p); t != tilemap.Empty {
					one(p, t)
				}
			}
		}
	}
	if float64(v.cam.Scale*m.Cell)*v.scale >= 12 {
		v.edges(dst, func(tilemap.Point) bool { return true }, []uint8{20, 22, 24, 40}, 1)
	}
	return dst
}

// edges draws the borders of the chosen cells, width pixels wide.
func (v tileLens) edges(dst *image.RGBA, chosen func(tilemap.Point) bool, col []uint8, width int) {
	w, h := dst.Rect.Dx(), dst.Rect.Dy()
	type spot struct {
		p  tilemap.Point
		in bool
	}
	above, line := make([]spot, w*width), make([]spot, w)
	for y := range h {
		for x := range w {
			p, in := v.cell(x, y)
			line[x] = spot{p, in && chosen(p)}
			// The rows before are kept in turn, the farthest first.
			up := above[y%width*w+x]
			left := spot{}
			if x >= width {
				left = line[x-width]
			}
			if up != line[x] && (up.in || line[x].in) || left != line[x] && (left.in || line[x].in) {
				at := dst.PixOffset(x, y)
				over(dst.Pix[at:at+4], col)
			}
		}
		copy(above[y%width*w:], line)
	}
}

// paintCells outlines the cells from a to b, a corner each, of a map whose
// cells are not square.
func (e *studio) paintCells(p painter, vp image.Rectangle, c scene2d.Camera, n node, m *tilemap.Map, a, b tilemap.Point, col uint32, width int) {
	lo := tilemap.Point{X: min(a.X, b.X), Y: min(a.Y, b.Y)}
	hi := tilemap.Point{X: max(a.X, b.X), Y: max(a.Y, b.Y)}
	v := tileLens{m: m, origin: origin(n), cam: c, scale: p.scale()}
	// The pictures of the outer cells cover the others.
	box := image.Rectangle{}
	for _, q := range []tilemap.Point{lo, hi, {X: lo.X, Y: hi.Y}, {X: hi.X, Y: lo.Y}, {X: lo.X, Y: min(lo.Y+1, hi.Y)}, {X: hi.X, Y: min(lo.Y+1, hi.Y)}} {
		centre := m.Centre(q)
		w, h := m.CellSize()
		o := v.origin
		box = box.Union(c.Pixels(scene2d.Rect{X: o[0] + centre[0] - w/2, Y: -o[1] - centre[1] - h/2, W: w, H: h}))
	}
	v.px = p.px(box.Inset(-width).Intersect(vp))
	if v.px.Empty() {
		return
	}
	k := rgba(col)
	img := image.NewRGBA(image.Rectangle{Max: v.px.Size()})
	v.edges(img, func(q tilemap.Point) bool { return q.X >= lo.X && q.X <= hi.X && q.Y >= lo.Y && q.Y <= hi.Y },
		[]uint8{k.R, k.G, k.B, k.A}, max(1, int(float64(width)*p.scale())))
	p.dst.picture(v.px.Min, img)
}

// paintGridCursor is paintTileCursor over a map whose cells are not square.
func (e *studio) paintGridCursor(p painter, vp image.Rectangle, c scene2d.Camera, n node, m *tilemap.Map) {
	if d := e.drag; d != nil && d.tiles != nil && d.tiles.tool == tileRect {
		e.paintCells(p, vp, c, n, m, d.tiles.from, d.tiles.last, theme.Bright, 1)
		return
	}
	at, in := e.cellUnder(n, m, e.mouse, p.size)
	if !in || e.drag != nil {
		return
	}
	col := uint32(theme.Jade)
	switch e.tiles.tool {
	case tileErase:
		col = theme.Danger
	case tilePick:
		col = theme.Bright
	}
	e.paintCells(p, vp, c, n, m, at, at, col, 2)
}
