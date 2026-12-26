package map2d

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// Grid is the shape of a map's cells.
type Grid uint8

const (
	// Square cells are Cell metres wide and high.
	Square Grid = iota
	// Isometric cells are diamonds, Cell metres wide and half as high. X runs
	// up to the right and Y up to the left, so cell (0, 0) is the lowest.
	Isometric
	// Hexagonal cells stand on a point and are Cell metres wide. Every other
	// row, from the second, is half a cell to the right.
	Hexagonal
	grids
)

// gridName is a grid as a file has it. A square map has none.
func gridName(g Grid) string { return [grids]string{"", "isometric", "hexagonal"}[g] }

func gridOf(name string) (Grid, bool) {
	for g := range grids {
		if gridName(g) == name {
			return g, true
		}
	}
	return 0, false
}

const (
	hexHeight = 1.1547005383792515 // of a cell one wide: 2/√3
	hexRow    = 0.8660254037844386 // from one row to the next: √3/2
)

// Bounds returns the width and height of the whole map in metres. Its bottom
// left corner is the map's origin, whatever the grid.
func (m *Tilemap) Bounds() (w, h float32) {
	mw, mh := float32(m.Width), float32(m.Height)
	switch m.Grid {
	case Isometric:
		return (mw + mh) * m.Cell / 2, (mw + mh) * m.Cell / 4
	case Hexagonal:
		if m.Height > 1 {
			mw += .5
		}
		return mw * m.Cell, (float32((mh-1)*hexRow) + hexHeight) * m.Cell
	}
	return mw * m.Cell, mh * m.Cell
}

// CellSize returns the width and height of one cell in metres.
func (m *Tilemap) CellSize() (w, h float32) {
	switch m.Grid {
	case Isometric:
		return m.Cell, m.Cell / 2
	case Hexagonal:
		return m.Cell, m.Cell * hexHeight
	}
	return m.Cell, m.Cell
}

// Centre returns the middle of cell p in metres from the map's origin, Y up.
// The cell can lie outside the map.
func (m *Tilemap) Centre(p Point) mgl32.Vec2 {
	x, y := float32(p.X), float32(p.Y)
	switch m.Grid {
	case Isometric:
		return mgl32.Vec2{(x - y + float32(m.Height)) * m.Cell / 2, (x + y + 1) * m.Cell / 4}
	case Hexagonal:
		x += float32(float32(p.Y&1) / 2)
		return mgl32.Vec2{(x + .5) * m.Cell, (float32(y*hexRow) + hexHeight/2) * m.Cell}
	}
	return mgl32.Vec2{(x + .5) * m.Cell, (y + .5) * m.Cell}
}

// Corners appends the corners of cell p to dst, counterclockwise with Y up,
// in metres from the map's origin: four, or six of a hexagon.
func (m *Tilemap) Corners(dst []mgl32.Vec2, p Point) []mgl32.Vec2 {
	if m.Grid == Hexagonal {
		c := m.Centre(p)
		x, y := m.Cell/2, m.Cell*hexHeight/2
		for _, d := range [6]mgl32.Vec2{{0, -y}, {x, -y / 2}, {x, y / 2}, {0, y}, {-x, y / 2}, {-x, -y / 2}} {
			dst = append(dst, mgl32.Vec2{c[0] + d[0], c[1] + d[1]})
		}
		return dst
	}
	return m.Block(dst, Rect{p.X, p.Y, 1, 1})
}

// Block appends the four corners of a rectangle of cells, as [Tilemap.Corners]
// does. On an isometric map it is a parallelogram. A hexagonal map has none.
func (m *Tilemap) Block(dst []mgl32.Vec2, r Rect) []mgl32.Vec2 {
	for _, d := range [4][2]int{{0, 0}, {r.W, 0}, {r.W, r.H}, {0, r.H}} {
		x, y := float32(r.X+d[0]), float32(r.Y+d[1])
		if m.Grid == Isometric {
			x, y = (x-y+float32(m.Height))/2, (x+y)/4
		}
		dst = append(dst, mgl32.Vec2{x * m.Cell, y * m.Cell})
	}
	return dst
}

// CellAt returns the cell under the point (x, y) of the plane, for a map
// whose bottom left corner is at origin, and whether it is in the map.
func (m *Tilemap) CellAt(origin [2]float32, x, y float32) (Point, bool) {
	fx, fy := (x-origin[0])/m.Cell, (y-origin[1])/m.Cell
	var p Point
	switch m.Grid {
	case Isometric:
		// The sum and the difference of the cell's coordinates.
		sum, diff := float32(fy*4), float32(fx*2)-float32(m.Height)
		p = Point{floor((sum + diff) / 2), floor((sum - diff) / 2)}
	case Hexagonal:
		// The nearest centre is one of the two rows around the point.
		best := float32(math.Inf(1))
		row := floor((fy - hexHeight/2) / hexRow)
		for j := row; j <= row+1; j++ {
			shift := float32(float32(j&1) / 2)
			i := floor(fx - shift)
			dx := fx - shift - float32(i) - .5
			dy := fy - hexHeight/2 - float32(float32(j)*hexRow)
			if d := float32(dx*dx) + float32(dy*dy); d < best {
				best, p = d, Point{i, j}
			}
		}
	default:
		p = Point{floor(fx), floor(fy)}
	}
	return p, m.Contains(p)
}

// Neighbours appends the cells that share a side with p to dst, those of them
// that the map has: up to four, or six of a hexagon.
func (m *Tilemap) Neighbours(dst []Point, p Point) []Point {
	side := [6][2]int{{1, 0}, {0, 1}, {-1, 0}, {0, -1}}
	n := 4
	if m.Grid == Hexagonal {
		k := p.Y&1 - 1
		side, n = [6][2]int{{1, 0}, {k + 1, 1}, {k, 1}, {-1, 0}, {k, -1}, {k + 1, -1}}, 6
	}
	for _, d := range side[:n] {
		if q := (Point{p.X + d[0], p.Y + d[1]}); m.Contains(q) {
			dst = append(dst, q)
		}
	}
	return dst
}

// Rect is a rectangle of cells: its bottom left cell and its size in cells.
type Rect struct{ X, Y, W, H int }

// Merge appends to dst rectangles that cover exactly the true cells of
// a w by h grid, row by row from the bottom, without overlap. It merges
// greedily: from the lowest, leftmost cell not yet covered, the longest run
// along the row, grown up while the whole run above is free. It takes the
// cells it covers out of solid. The rectangles come in the order of their
// bottom left cells, by row then column.
func Merge(dst []Rect, solid []bool, w, h int) []Rect {
	for y := range h {
		row := solid[y*w : (y+1)*w]
		for x := 0; x < w; x++ {
			if !row[x] {
				continue
			}
			x1 := x + 1
			for x1 < w && row[x1] {
				x1++
			}
			y1 := y + 1
			for y1 < h && filled(solid[y1*w+x:y1*w+x1]) {
				y1++
			}
			for k := y; k < y1; k++ {
				for i := k*w + x; i < k*w+x1; i++ {
					solid[i] = false
				}
			}
			dst = append(dst, Rect{x, y, x1 - x, y1 - y})
			x = x1
		}
	}
	return dst
}

func filled(cells []bool) bool {
	for _, c := range cells {
		if !c {
			return false
		}
	}
	return true
}

// Blocks appends to dst rectangles that cover exactly the solid cells of the
// map ([Tilemap.Solid]). On a hexagonal map each is one cell, as larger ones
// would not be convex. It uses solid as scratch space and returns it.
func (m *Tilemap) Blocks(dst []Rect, solid []bool) ([]Rect, []bool) {
	solid = m.Solid(solid)
	if m.Grid != Hexagonal {
		return Merge(dst, solid, m.Width, m.Height), solid
	}
	for i, s := range solid {
		if s {
			dst = append(dst, Rect{i % m.Width, i / m.Width, 1, 1})
		}
	}
	return dst, solid
}
