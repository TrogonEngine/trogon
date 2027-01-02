package studio

import (
	"fmt"
	"image"

	"github.com/trogonengine/trogon/authoring/editor/design/tilemap"
	"github.com/trogonengine/trogon/foundation/core/contracts/map2d"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// terrainPanel chooses between painting one tile and a terrain, whose edges
// and corners follow the strokes.
type terrainPanel struct {
	terrain int  // of the brush, from 1; 0 paints one tile
	shaping bool // its tiles are being chosen
	shape   int  // the next one to choose
}

// brush returns the terrain that the tools paint.
func (t *terrainPanel) brush(m *tilemap.Map) (int, bool) {
	return t.terrain - 1, t.terrain > 0 && t.terrain <= len(m.Terrains)
}

func (s *tileStroke) fit() {
	if s.terrain {
		s.work.Fit(s.layer, s.base)
	}
}

// block is a terrain drawn as 3 by 3 tiles: its corners, sides and middle,
// left to right and top to bottom.
var block = [9]int{
	map2d.JoinRight | map2d.JoinDown, map2d.JoinRight | map2d.JoinDown | map2d.JoinLeft, map2d.JoinDown | map2d.JoinLeft,
	map2d.JoinUp | map2d.JoinRight | map2d.JoinDown, map2d.JoinUp | map2d.JoinRight | map2d.JoinDown | map2d.JoinLeft, map2d.JoinUp | map2d.JoinDown | map2d.JoinLeft,
	map2d.JoinUp | map2d.JoinRight, map2d.JoinUp | map2d.JoinRight | map2d.JoinLeft, map2d.JoinUp | map2d.JoinLeft,
}

var shapeNames = func() (names [map2d.TerrainTiles]string) {
	for i := range names[:16] {
		names[i] = "Edges:"
		for k, side := range []string{" up", " right", " down", " left"} {
			if i>>k&1 == 0 {
				names[i] += side
			}
		}
	}
	names[15] = "Middle"
	names[map2d.InnerUpRight], names[map2d.InnerDownRight] = "Inner corner: up right", "Inner corner: down right"
	names[map2d.InnerDownLeft], names[map2d.InnerUpLeft] = "Inner corner: down left", "Inner corner: up left"
	return names
}()

// setShape gives the chosen shape a tile and goes on to the next one.
func (e *studio) setShape(tile tilemap.Tile) {
	t := &e.tiles
	e.editTiles("Set terrain tile", func(m *tilemap.Map) error {
		if i, ok := t.brush(m); ok {
			m.Terrains[i].Tiles[t.shape] = tile
		}
		return nil
	})
	t.shape = (t.shape + 1) % map2d.TerrainTiles
}

// setBlock takes the 3 by 3 tiles of the tileset whose first one is chosen.
func (e *studio) setBlock(first tilemap.Tile, cols, count int) {
	e.editTiles("Set terrain tiles", func(m *tilemap.Map) error {
		i, ok := e.tiles.brush(m)
		if !ok {
			return nil
		}
		if int(first)%cols+3 > cols || int(first)+2*cols+2 >= count {
			return fmt.Errorf("choose the top left tile of a block of 3 by 3 tiles first")
		}
		for k, shape := range block {
			m.Terrains[i].Tiles[shape] = first + tilemap.Tile(k/3*cols+k%3)
		}
		return nil
	})
}

// paintTerrains chooses the brush and, while a terrain is edited, its tiles.
func (e *studio) paintTerrains(p painter, dock image.Rectangle, y int, m *tilemap.Map, count int) int {
	t := &e.tiles
	i, on := t.brush(m)
	if !on {
		t.terrain, t.shaping = 0, false
	}
	x0, x1 := dock.Min.X+pad, dock.Max.X-pad
	name := "One tile"
	if on {
		name = m.Terrains[i].Name
	}
	y = p.section(dock, y, "Brush", "")
	var pair [2]button
	for k, dir := range []int{-1, 1} {
		pair[k] = button{field: "tiles/terrain", step: dir, do: func() {
			n := len(m.Terrains) + 1
			t.terrain, t.shaping = (t.terrain+dir+n)%n, false
			if t.terrain > 0 && (t.tool == tilePick || t.tool == tileErase) {
				t.tool = tilePaint
			}
		}}
	}
	p.stepper(image.Rect(x0, y, x1, y+ctlH), "", name, 0, &pair)
	y += ctlH + 4
	half := (x1 - x0 + 4) / 2
	p.button(image.Rect(x0, y, x0+half-4, y+ctlH), action{icon: "add", label: "Terrain", off: len(m.Terrains) >= map2d.MaxTerrains}, button{name: "New terrain", field: "tiles/terrain/new", tip: "A brush that picks the right edge and corner tiles", do: func() {
		e.editTiles("New terrain", func(m *tilemap.Map) error {
			n := len(m.Terrains) + 1
			for ; hasTerrain(m, n); n++ {
			}
			m.Terrains = append(m.Terrains, map2d.NewTerrain(fmt.Sprintf("Terrain %d", n)))
			t.terrain, t.shaping, t.shape = len(m.Terrains), true, 0
			return nil
		})
	}})
	label := "Edit"
	if t.shaping {
		label = "Done"
	}
	p.button(image.Rect(x0+half, y, x0+2*half-4, y+ctlH), action{label: label, off: !on, primary: t.shaping}, button{name: label, field: "tiles/terrain/edit", do: func() { t.shaping, t.shape = !t.shaping, 0 }})
	y += ctlH + 8
	if !t.shaping {
		return y
	}

	p.text(image.Rect(x0, y, x1, y+18), shapeNames[t.shape], theme.Small, theme.Bright, false)
	y += 22
	cols := max(1, (x1-x0)/paletteCell)
	for shape, tile := range m.Terrains[i].Tiles {
		at := image.Pt(x0+shape%cols*paletteCell, y+shape/cols*paletteCell)
		r := image.Rectangle{Min: at, Max: at.Add(image.Pt(paletteCell-4, paletteCell-4))}
		p.box(r, 3, theme.Edge, theme.Edge)
		if px := p.px(r.Inset(2)); tile != tilemap.Empty && px.Dx() > 0 && px.Dy() > 0 {
			p.dst.picture(px.Min, e.swatch(m, tile, px.Size()))
		} else {
			paintShape(p, r.Inset(6), shape)
		}
		if shape == t.shape {
			outline(p.fill, r.Inset(-1), theme.Jade, 2)
		}
		p.register(r, button{name: shapeNames[shape], role: "listitem", field: fmt.Sprintf("tiles/shape/%d", shape), selected: shape == t.shape, do: func() { t.shape = shape }})
	}
	y += (map2d.TerrainTiles+cols-1)/cols*paletteCell + 4
	sheet, wide := 0, len(tileColors)
	if s, _ := e.palette(m); s != nil && s.img != nil {
		wide, sheet = m.Sheet.Grid(s.img.Bounds().Size())
	}
	p.button(image.Rect(x0, y, x0+half-4, y+ctlH), action{label: "3 × 3 block", off: wide < 3 || sheet < 3}, button{field: "tiles/terrain/block", tip: "Take nine tiles at once, from the chosen one to the right and down", do: func() { e.setBlock(t.tile, wide, count) }})
	p.button(image.Rect(x0+half, y, x0+2*half-4, y+ctlH), action{icon: "trash", label: "Remove"}, button{name: "Remove terrain", field: "tiles/terrain/remove", do: func() {
		e.editTiles("Remove terrain", func(m *tilemap.Map) error {
			m.Terrains = append(m.Terrains[:i:i], m.Terrains[i+1:]...)
			t.terrain, t.shaping = 0, false
			return nil
		})
	}})
	return y + ctlH + 10
}

func hasTerrain(m *tilemap.Map, n int) bool {
	for _, t := range m.Terrains {
		if t.Name == fmt.Sprintf("Terrain %d", n) {
			return true
		}
	}
	return false
}

// paintShape draws a shape that has no tile yet: the edges it shows.
func paintShape(p painter, r image.Rectangle, shape int) {
	p.fill(r, theme.Raised)
	corner := func(x, y int) { p.fill(image.Rect(x, y, x+5, y+5), theme.Quiet) }
	switch shape {
	case map2d.InnerUpRight:
		corner(r.Max.X-5, r.Min.Y)
	case map2d.InnerDownRight:
		corner(r.Max.X-5, r.Max.Y-5)
	case map2d.InnerDownLeft:
		corner(r.Min.X, r.Max.Y-5)
	case map2d.InnerUpLeft:
		corner(r.Min.X, r.Min.Y)
	default:
		for k, side := range [4]image.Rectangle{
			{Min: r.Min, Max: image.Pt(r.Max.X, r.Min.Y+2)}, {Min: image.Pt(r.Max.X-2, r.Min.Y), Max: r.Max},
			{Min: image.Pt(r.Min.X, r.Max.Y-2), Max: r.Max}, {Min: r.Min, Max: image.Pt(r.Min.X+2, r.Max.Y)},
		} {
			if shape>>k&1 == 0 {
				p.fill(side, theme.Quiet)
			}
		}
	}
}
