package scene2d

import (
	"cmp"
	_ "embed"
	"encoding/binary"
	"image"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/map2d"
)

// TileShaderName is the program that draws tile maps.
const TileShaderName = "trogon.scene2d.tiles"

//go:embed tile2d.wgsl
var tileWGSL string

// tileStride is one tile: its clip-space rectangle and its part of the
// tileset, and how it takes light: how much, its height in pixels, its shine
// and whether it has a normal map.
const tileStride = 48

// tileChunk is the side, in cells, of the squares a map is culled by.
const tileChunk = 16

// TileMap is a [map2d.Tilemap] drawn in the scene from its tileset
// texture. Each shown layer of the map is one draw, of the tiles the view
// shows. The pass keeps the map's tiles and builds them again only when
// the map's revision, its texture size or its tileset changes.
//
// A map of diamonds or hexagons is drawn from the back to the front. A tile's
// picture is as wide as its cell and stands on the cell's lowest point, so a
// picture that is taller than its cell rises over the row behind it.
//
// Tiles are not hit by [Scene.Hit].
type TileMap struct {
	Map *map2d.Tilemap
	// X and Y are where the map's bottom left corner is, in world units
	// with Y down: row 0 lies just above Y and later rows higher up, as
	// the map's Y is up. Unit is how many world units a metre of the
	// map's cells is; zero means 1.
	X, Y, Unit float32
	// Layer is the scene layer the map draws on: over the sprites of lower
	// layers and under those of its own and higher ones. Layers, when it
	// has an entry for a map layer, puts that one on another scene layer,
	// as a foreground over the player.
	Layer  int32
	Layers []int32
	// Light is how much of the tiles' colour takes the scene's [Lighting],
	// from 0 (drawn as they are) to 1. Shine is how strong the highlights are.
	Light, Shine float32
	// Height is how far the cells of solid layers stand out of the scene, in
	// world units: they cast shadows on whatever is lower and takes light.
	Height float32
	// Normal is an optional linear normal map with the tileset's layout.
	Normal gfx.TextureID
	// Texture is the tileset, Size its width and height in pixels. A
	// texture the renderer does not have draws nothing.
	Texture gfx.TextureID
	Size    image.Point
}

// tileCell is a tile of a map layer: its cell and its part of the tileset.
type tileCell struct {
	x, y   uint16
	raised bool // on a solid cell
	uv     [4]float32
}

type tileKey struct {
	m    *map2d.Tilemap
	size image.Point
}

// tileCache is what a map's tiles are, for one texture size.
type tileCache struct {
	built  bool
	rev    uint64
	shape  map2d.Tilemap // the map's size, cell, grid and sheet at the last Show, without cells
	cols   int           // chunks across
	solid  []bool
	blocks []map2d.Rect // what casts shadows
	layers []tileLayer
	uv     [][4]float32 // of each tile of the sheet
	used   bool         // by the last Show
}

// tileLayer is a map layer's tiles, chunk by chunk, row by row in a chunk. For
// a grid that is not square a chunk is a row across the screen, from the back.
type tileLayer struct {
	cells []tileCell
	start []int32 // the first cell of each chunk, and the end
}

// tileDraw is a shown layer of a map: one draw.
type tileDraw struct {
	row, bottom int // row is one-based, zero draws the whole layer
	cache       *tileCache
	layer       int   // the map's
	scene       int32 // the scene's
	texture     gfx.TextureID
	group       gfx.BindGroupID
	cam         Camera
	x, y        float32 // the map's corner, world units
	cell        float32 // a cell's side, world units
	normal      gfx.TextureID
	relief      [4]float32 // the light, height, shine and normal map of an instance
	// The instances in the view being drawn.
	first, count int
}

func tileKeyOf(out gfx.TextureFormat) gfx.PipelineKey {
	k := Key(out)
	k.Shader = TileShaderName
	return k
}

func (p *Pass) registerTiles() error {
	return p.r.RegisterShader(&gfx.ShaderProgram{
		Name: TileShaderName, WGSL: lightWGSL + tileWGSL, Features: []string{"LINEAR_OUT", "GLOW"},
		VertexEntry: "vs_main", FragmentEntry: "fs_main", BindGroupLayouts: []gfx.BindGroupLayoutID{p.layout, p.looks, p.looks},
		VertexLayouts: [][]gfx.VertexBufferLayout{{{Stride: tileStride, Instance: true, Attributes: []gfx.VertexAttribute{
			{Format: gfx.VertexFloat32x4, Location: 0},
			{Format: gfx.VertexFloat32x4, Offset: 16, Location: 1},
			{Format: gfx.VertexFloat32x4, Offset: 32, Location: 2},
		}}}},
	})
}

// placeTiles lists the draws of the scene's maps, by scene layer, and lets
// go of the tiles and textures of maps no longer shown.
func (p *Pass) placeTiles(s *Scene) {
	p.draws = p.draws[:0]
	for i := range s.TileMaps {
		tm := &s.TileMaps[i]
		m := tm.Map
		if m == nil || tm.Texture == 0 || m.Check() != nil {
			continue
		}
		group := p.groupIn(&p.tileGroups, p.nearest, tm.Texture)
		if group == 0 {
			continue
		}
		relief := [4]float32{tm.Light, tm.Height * s.Camera.Scale, tm.Shine}
		if tm.Light > 0 && p.groupIn(&p.tileGroups, p.nearest, tm.Normal) != 0 {
			relief[3] = 1
		}
		c := p.tileCache(tm)
		cell := m.Cell * orOne(tm.Unit)
		for l := range m.Layers {
			if m.Layers[l].Hidden || len(c.layers[l].cells) == 0 {
				continue
			}
			scene := tm.Layer
			if l < len(tm.Layers) {
				scene = tm.Layers[l]
			}
			d := tileDraw{cache: c, layer: l, scene: scene, texture: tm.Texture, group: group,
				cam: s.Camera, x: tm.X, y: tm.Y, cell: cell, normal: tm.Normal, relief: relief}
			if !s.SortY || m.Grid == map2d.Square {
				p.draws = append(p.draws, d)
				continue
			}
			_, ch := m.CellSize()
			tl := &c.layers[l]
			for row := range len(tl.start) - 1 {
				if tl.start[row] == tl.start[row+1] {
					continue
				}
				t := tl.cells[tl.start[row]]
				y := m.Centre(map2d.Point{X: int(t.x), Y: int(t.y)})[1] - ch/2
				d.row = row + 1
				d.bottom = d.cam.snap(d.cam.OffsetY + d.y*d.cam.Scale - y*(d.cam.Scale*cell/m.Cell))
				p.draws = append(p.draws, d)
			}
		}
	}
	slices.SortStableFunc(p.draws, func(a, b tileDraw) int {
		return cmp.Or(cmp.Compare(a.scene, b.scene), cmp.Compare(min(a.row, 1), min(b.row, 1)), cmp.Compare(a.bottom, b.bottom))
	})
	for k, c := range p.tileCaches {
		if !c.used {
			delete(p.tileCaches, k)
			continue
		}
		c.used = false
	}
	p.dropIn(p.tileGroups)
}

// tileCache returns the tiles of a map, built again if it changed.
func (p *Pass) tileCache(tm *TileMap) *tileCache {
	m, key := tm.Map, tileKey{tm.Map, tm.Size}
	c := p.tileCaches[key]
	if c == nil {
		c = &tileCache{}
		if p.tileCaches == nil {
			p.tileCaches = make(map[tileKey]*tileCache)
		}
		p.tileCaches[key] = c
	}
	c.used = true
	was := &c.shape
	changed := was.Sheet != m.Sheet || was.Grid != m.Grid || was.Width != m.Width || was.Height != m.Height
	// The map can change before the frame is drawn.
	c.shape = map2d.Tilemap{Width: m.Width, Height: m.Height, Cell: m.Cell, Grid: m.Grid, Sheet: m.Sheet}
	if !c.built || c.rev != m.Rev() || changed || len(c.layers) != len(m.Layers) {
		c.build(m, tm.Size)
		p.tileBuilds++
	}
	return c
}

func (c *tileCache) build(m *map2d.Tilemap, size image.Point) {
	c.built, c.rev = true, m.Rev()
	c.blocks, c.solid = m.Blocks(c.blocks[:0], c.solid)
	c.solid = m.Solid(c.solid) // Blocks used it up
	c.cols = (m.Width + tileChunk - 1) / tileChunk
	rows := (m.Height + tileChunk - 1) / tileChunk
	cols, sheetRows := m.Sheet.Grid(size)
	c.uv = c.uv[:0]
	sx, sy := 1/float32(size.X), 1/float32(size.Y)
	for t := range cols * sheetRows {
		r, _ := m.Sheet.Rect(map2d.Tile(t), size)
		c.uv = append(c.uv, [4]float32{float32(r.Min.X) * sx, float32(r.Min.Y) * sy, float32(r.Max.X) * sx, float32(r.Max.Y) * sy})
	}
	if n := len(m.Layers); cap(c.layers) >= n {
		c.layers = c.layers[:n]
	} else {
		c.layers = append(c.layers[:cap(c.layers)], make([]tileLayer, n-cap(c.layers))...)
	}
	for l := range c.layers {
		tl := &c.layers[l]
		tl.cells, tl.start = tl.cells[:0], tl.start[:0]
		add := func(x, y int, t map2d.Tile) {
			if t >= 0 && int(t) < len(c.uv) {
				tl.cells = append(tl.cells, tileCell{uint16(x), uint16(y), c.solid[y*m.Width+x], c.uv[t]})
			}
		}
		if m.Grid != map2d.Square {
			for back := range backRows(m) {
				tl.start = append(tl.start, int32(len(tl.cells)))
				if m.Grid == map2d.Hexagonal {
					y := m.Height - 1 - back
					for x, t := range m.Row(l, y) {
						add(x, y, t)
					}
					continue
				}
				sum := m.Width + m.Height - 2 - back
				for y := max(0, sum-m.Width+1); y <= min(sum, m.Height-1); y++ {
					add(sum-y, y, m.Row(l, y)[sum-y])
				}
			}
			tl.start = append(tl.start, int32(len(tl.cells)))
			continue
		}
		for cy := range rows {
			for cx := range c.cols {
				tl.start = append(tl.start, int32(len(tl.cells)))
				for y := cy * tileChunk; y < min((cy+1)*tileChunk, m.Height); y++ {
					row := m.Row(l, y)
					for x := cx * tileChunk; x < min((cx+1)*tileChunk, m.Width); x++ {
						add(x, y, row[x])
					}
				}
			}
		}
		tl.start = append(tl.start, int32(len(tl.cells)))
	}
}

// tileInstances writes to p.data the tiles of every draw that a w by h
// view shows, and sets each draw's first and count.
func (p *Pass) tileInstances(w, h float32) {
	p.data = p.data[:0]
	n := 0
	for k := range p.draws {
		d := &p.draws[k]
		d.first, d.count = n, 0
		c, cam := d.cache, d.cam
		step := cam.Scale * d.cell
		if !(step > 0) || !finite(step) {
			continue
		}
		// Columns and rows the view sees, and one more each side that
		// rounding may bring in.
		ox, oy := cam.OffsetX+d.x*cam.Scale, cam.OffsetY+d.y*cam.Scale
		if !finite(ox) || !finite(oy) {
			continue
		}
		if c.shape.Grid != map2d.Square {
			n = p.rowInstances(d, ox, oy, w, h, n)
			d.count = n - d.first
			continue
		}
		i0, i1 := span(-ox/step, (w-ox)/step, c.shape.Width)
		j0, j1 := span((oy-h)/step, oy/step, c.shape.Height)
		if i0 >= i1 || j0 >= j1 {
			continue
		}
		// The edges in clip space, rounded to pixels as sprites are.
		p.edgeX, p.edgeY = p.edgeX[:0], p.edgeY[:0]
		for i := i0; i <= i1; i++ {
			px := cam.snap(cam.OffsetX + (d.x+float32(i)*d.cell)*cam.Scale)
			p.edgeX = append(p.edgeX, 2*float32(px)/w-1)
		}
		for j := j0; j <= j1; j++ {
			py := cam.snap(cam.OffsetY + (d.y-float32(j)*d.cell)*cam.Scale)
			p.edgeY = append(p.edgeY, 1-2*float32(py)/h)
		}
		ex, ey := p.edgeX, p.edgeY
		tl := &c.layers[d.layer]
		for cy := j0 / tileChunk; cy <= (j1-1)/tileChunk; cy++ {
			for cx := i0 / tileChunk; cx <= (i1-1)/tileChunk; cx++ {
				ci := cy*c.cols + cx
				cells := tl.cells[tl.start[ci]:tl.start[ci+1]]
				inside := cx*tileChunk >= i0 && (cx+1)*tileChunk <= i1 && cy*tileChunk >= j0 && (cy+1)*tileChunk <= j1
				p.data = slices.Grow(p.data, len(cells)*tileStride)
				for _, t := range cells {
					x, y := int(t.x)-i0, int(t.y)-j0
					if !inside && (x < 0 || x >= i1-i0 || y < 0 || y >= j1-j0) {
						continue
					}
					l, r, b, top := ex[x], ex[x+1], ey[y], ey[y+1]
					if l == r || b == top {
						continue // under a pixel: nothing shows
					}
					p.tile(d, t, l, top, r, b)
					n++
				}
			}
		}
		d.count = n - d.first
	}
}

// tile adds an instance, for which p.data has room.
func (p *Pass) tile(d *tileDraw, t tileCell, l, top, r, b float32) {
	z := float32(0)
	if t.raised {
		z = d.relief[1]
	}
	o := len(p.data)
	p.data = p.data[:o+tileStride]
	q := p.data[o : o+tileStride]
	for k, v := range [tileStride / 4]float32{l, top, r, b, t.uv[0], t.uv[1], t.uv[2], t.uv[3], d.relief[0], z, d.relief[2], d.relief[3]} {
		binary.LittleEndian.PutUint32(q[4*k:], math.Float32bits(v))
	}
}

// backRows is how many rows of cells a map has across the screen.
func backRows(m *map2d.Tilemap) int {
	if m.Grid == map2d.Isometric {
		return m.Width + m.Height - 1
	}
	return m.Height
}

// rowInstances is tileInstances for a layer of diamonds or hexagons, whose
// corner is on the pixel (ox, oy). The last rows are nearest and cover the
// ones before.
func (p *Pass) rowInstances(d *tileDraw, ox, oy, w, h float32, n int) int {
	tl, cam, m := &d.cache.layers[d.layer], d.cam, &d.cache.shape
	metre := cam.Scale * d.cell / m.Cell
	cw, ch := m.CellSize()
	tw := cw * metre
	th := tw
	if s := m.Sheet.Tile; s[0] > 0 {
		th = tw * float32(s[1]) / float32(s[0])
	}
	tall := float32(cam.snap(th))
	lo, hi := 0, len(tl.start)-1
	if d.row > 0 {
		lo, hi = d.row-1, d.row
	}
	for back := lo; back < hi; back++ {
		cells := tl.cells[tl.start[back]:tl.start[back+1]]
		if len(cells) == 0 {
			continue
		}
		at := m.Centre(map2d.Point{X: int(cells[0].x), Y: int(cells[0].y)})
		bottom := float32(cam.snap(oy - (at[1]-ch/2)*metre))
		top := bottom - tall
		if bottom <= 0 || top >= h || tall <= 0 {
			continue
		}
		p.data = slices.Grow(p.data, len(cells)*tileStride)
		for _, t := range cells {
			x := m.Centre(map2d.Point{X: int(t.x), Y: int(t.y)})[0]
			l := float32(cam.snap(ox + (x-cw/2)*metre))
			r := float32(cam.snap(ox + (x+cw/2)*metre))
			if r <= 0 || l >= w || l == r {
				continue
			}
			p.tile(d, t, 2*l/w-1, 1-2*top/h, 2*r/w-1, 1-2*bottom/h)
			n++
		}
	}
	return n
}

// casters appends what a scene's maps cast shadows with, in pixels: boxes for
// square cells and edges for others.
func (p *Pass) casters(boxes, edges []lightItem, s *Scene) ([]lightItem, []lightItem) {
	cam := s.Camera
	for i := range s.TileMaps {
		tm := &s.TileMaps[i]
		if tm.Map == nil || tm.Height <= 0 {
			continue
		}
		c := p.tileCaches[tileKey{tm.Map, tm.Size}]
		if c == nil {
			continue
		}
		m, unit, high := tm.Map, orOne(tm.Unit), tm.Height*cam.Scale
		at := func(v mgl32.Vec2) mgl32.Vec2 {
			return mgl32.Vec2{float32(cam.snap(cam.OffsetX + (tm.X+v[0]*unit)*cam.Scale)), float32(cam.snap(cam.OffsetY + (tm.Y-v[1]*unit)*cam.Scale))}
		}
		var room [6]mgl32.Vec2
		for _, r := range c.blocks {
			corners := room[:0]
			if m.Grid == map2d.Hexagonal {
				corners = m.Corners(corners, map2d.Point{X: r.X, Y: r.Y})
			} else {
				corners = m.Block(corners, r)
			}
			if m.Grid == map2d.Square {
				a, b := at(corners[0]), at(corners[2])
				boxes = append(boxes, boxItem(mgl32.Vec2{a[0], b[1]}, mgl32.Vec2{b[0], a[1]}, high))
				continue
			}
			for k, v := range corners {
				edges = append(edges, edgeItem(at(v), at(corners[(k+1)%len(corners)]), high))
			}
		}
	}
	return boxes, edges
}

// span returns the cells from lo to hi, one more each side, within 0 to n.
func span(lo, hi float32, n int) (int, int) {
	a := math.Floor(float64(lo)) - 1
	b := math.Ceil(float64(hi)) + 1
	return int(max(0, min(a, float64(n)))), int(max(0, min(b, float64(n))))
}

func finite(v float32) bool { return !math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0) }
