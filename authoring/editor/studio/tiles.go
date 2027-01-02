package studio

import (
	"errors"
	"fmt"
	"image"
	"image/draw"
	"math"
	"os"
	"path"
	"slices"
	"strings"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/design/tilemap"
	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/map2d"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/graphics/render/scene/scene2d"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// Tile painting in the 2D view. Selecting an entity with a tile map
// turns the viewport over the map into a canvas for the tool in the
// inspector: a press starts a stroke, moves extend it and the release
// writes it as one undo step. Outside the map a click selects as usual.

type tileTool uint8

const (
	tilePaint tileTool = iota
	tileErase
	tileRect
	tileFill
	tilePick
)

var tileTools = [...]struct {
	name, icon, label, keycap string // label is the undo step's
	key                       platform.Key
}{
	tilePaint: {"Paint", "tile", "Paint tiles", "B", platform.KeyB},
	tileErase: {"Erase", "close", "Erase tiles", "E", platform.KeyE},
	tileRect:  {"Rectangle", "selection", "Fill rectangle", "T", platform.KeyT},
	tileFill:  {"Fill", "grid", "Flood fill", "G", platform.KeyG},
	tilePick:  {"Pick", "select-tool", "", "I", platform.KeyI},
}

// tileColors draw the tiles of a map without a tileset image, which then
// has as many tiles as colours.
var tileColors = [...]uint32{0x6f8f4e, 0x8a6a4a, 0x5f7ea8, 0xb59a52, 0x9a5a7a, 0x4f9a95, 0xb5704a, 0x7d8590}

const (
	missingTile = theme.Danger // a tile the tileset does not have
	maxTileset  = 4096         // pixels on a side of a tileset image
	paletteCell = 34           // a palette swatch and its gap, in points
)

// tileSizes are the tile widths and heights the -/+ buttons step through.
var tileSizes = []int{4, 8, 12, 16, 20, 24, 32, 40, 48, 64, 96, 128, 256}

type tilePanel struct {
	tool  tileTool
	tile  tilemap.Tile // the brush
	layer int
	terrainPanel
	settings uuid.UUID // the map whose tileset and size are being edited
	hover    tilemap.Point
	hovered  bool
	textures []browser.Item // tileset images of the project, by path
	listed   bool
	sheets   map[assets.GUID]*tileSheet
	maps     map[uuid.UUID]*tileView
}

type tileSheet struct {
	img   *image.RGBA // nil when the image could not be read
	err   error
	sized map[tileSwatch]*image.RGBA
}

type tileSwatch struct {
	sheet tilemap.Sheet
	tile  tilemap.Tile
	size  image.Point
}

// tileView is a map as last read from its document, and its drawing.
type tileView struct {
	doc *document.Document
	rev uint64
	m   *tilemap.Map
	err error
	img *image.RGBA
	key tileDrawing
}

type tileDrawing struct {
	m      *tilemap.Map
	stroke int
	cam    scene2d.Camera
	px     image.Rectangle
	scale  float64
	origin [2]float32
	sheet  *image.RGBA
}

// tileStroke is a press of a tile tool until its release: the map at the
// press and the map with the stroke so far.
type tileStroke struct {
	id         uuid.UUID
	tool       tileTool
	layer      int
	tile       tilemap.Tile
	terrain    bool // the neighbours follow
	base, work *tilemap.Map
	from, last tilemap.Point
	version    int
}

// tileMap returns the map of entity id: the stroke in progress if it is
// on that map, otherwise the document's.
func (e *studio) tileMap(id uuid.UUID) (*tilemap.Map, error) {
	if d := e.drag; d != nil && d.tiles != nil && d.tiles.id == id {
		return d.tiles.work, nil
	}
	t := &e.tiles
	if t.maps == nil {
		t.maps = map[uuid.UUID]*tileView{}
	}
	v := t.maps[id]
	doc := e.scene.Document
	if v == nil || v.doc != doc || v.rev != doc.Revision() {
		m, err := tilemap.Read(doc, id)
		v = &tileView{doc: doc, rev: doc.Revision(), m: m, err: err}
		t.maps[id] = v
	}
	return v.m, v.err
}

// tileTarget is the map the tile tools paint on: the selected entity's,
// in the 2D view, outside Play.
func (e *studio) tileTarget() (node, *tilemap.Map, bool) {
	n := e.current()
	if !e.flat || !n.tiles || n.key != "" || e.play != nil || e.conflict != nil || e.compare.run != nil || e.game.host != nil {
		return n, nil, false
	}
	m, err := e.tileMap(n.id)
	if err != nil {
		return n, nil, false
	}
	e.tiles.layer = max(0, min(e.tiles.layer, len(m.Layers)-1))
	return n, m, true
}

func origin(n node) [2]float32 { return [2]float32{n.pose.Position[0], n.pose.Position[1]} }

// cellUnder returns the cell of m under pt, and whether pt is over the map.
func (e *studio) cellUnder(n node, m *tilemap.Map, pt, size image.Point) (tilemap.Point, bool) {
	vp := e.viewRect(size)
	at := e.plane(vp, pt)
	c, in := m.CellAt(origin(n), at[0], at[1])
	return c, in && pt.In(vp)
}

// pickTileMap returns the topmost node whose tile map covers the point at
// of the plane, or -1.
func (e *studio) pickTileMap(at vec) int {
	for i := len(e.nodes) - 1; i >= 0; i-- {
		if n := e.nodes[i]; n.tiles && !n.guarded() {
			if m, err := e.tileMap(n.id); err == nil {
				if _, in := m.CellAt(origin(n), at[0], at[1]); in {
					return i
				}
			}
		}
	}
	return -1
}

// addTileMap spawns an empty 32 by 18 map centred in the 2D view, on the
// grid, with the project's first tileset image.
func (e *studio) addTileMap() (uuid.UUID, error) {
	sheet := tilemap.Sheet{Tile: [2]int{16, 16}}
	e.tiles.forget()
	if items := e.tilesets(); len(items) > 0 {
		sheet.Texture = items[0].ID
	}
	m, err := tilemap.New(32, 18, 1, sheet)
	if err != nil {
		return uuid.UUID{}, err
	}
	at := mgl32.Vec3{e.snap(e.view.focus[0] - 16), e.snap(e.view.focus[1] - 9), 0}
	name := "Tile map"
	if n := len(tilemap.IDs(e.scene.Document)); n > 0 {
		name = fmt.Sprintf("Tile map %d", n+1)
	}
	return tilemap.Spawn(e.scene.Document, name, at, m)
}

// forget has the next paint list the tileset images and read them again.
// Nothing watches the files outside assets, so a new map and the tileset's
// settings forget too.
func (t *tilePanel) forget() { t.listed, t.textures, t.sheets = false, nil, nil }

// tilesets lists the images that the project imports as textures, the files of
// paint programs too. The list stays until the project's files change.
func (e *studio) tilesets() []browser.Item {
	t := &e.tiles
	if t.listed {
		return t.textures
	}
	t.listed = true
	root, err := os.OpenRoot(e.root)
	if err != nil {
		return nil
	}
	defer root.Close()
	items, err := browser.List(root)
	if err != nil {
		return nil
	}
	t.textures = slices.DeleteFunc(items, func(it browser.Item) bool {
		return it.Importer != (bake.TextureImporter{}).Name() || it.ID.IsZero()
	})
	return t.textures
}

// tileset reads the tileset image id, and keeps it as long as the list. A
// missing or unreadable image draws the map in colours and says why in the
// inspector.
func (e *studio) tileset(id assets.GUID) *tileSheet {
	if id.IsZero() {
		return nil
	}
	t := &e.tiles
	if s := t.sheets[id]; s != nil {
		return s
	}
	if t.sheets == nil {
		t.sheets = map[assets.GUID]*tileSheet{}
	}
	s := &tileSheet{}
	t.sheets[id] = s
	i := slices.IndexFunc(e.tilesets(), func(it browser.Item) bool { return it.ID == id })
	if i < 0 {
		s.err = fmt.Errorf("no tileset image %s in the project", id)
		return s
	}
	s.img, s.err = readTileset(e.root, t.textures[i].Path)
	return s
}

func readTileset(dir, name string) (*image.RGBA, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	data, err := root.ReadFile(name)
	if err != nil {
		return nil, err
	}
	// The reader takes twice the limit, and checks it before the pixels.
	lim := assets.DefaultLimits()
	lim.MaxTextureSize = maxTileset / 2
	pix, w, h, err := bake.DecodeImage(data, lim)
	if errors.Is(err, assets.ErrLimit) {
		return nil, fmt.Errorf("%s is larger than %d pixels on a side", name, maxTileset)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	src := &image.NRGBA{Pix: pix, Stride: 4 * w, Rect: image.Rect(0, 0, w, h)}
	img := image.NewRGBA(src.Rect)
	draw.Draw(img, img.Rect, src, image.Point{}, draw.Src)
	return img, nil
}

// palette returns the tiles a map can paint: the cells of its tileset
// image, or the plain colours without one.
func (e *studio) palette(m *tilemap.Map) (*tileSheet, []image.Rectangle) {
	s := e.tileset(m.Sheet.Texture)
	if s == nil || s.img == nil {
		return s, nil
	}
	return s, m.Sheet.Slice(s.img.Rect)
}

func paletteSize(s *tileSheet, rects []image.Rectangle) int {
	if s == nil || s.img == nil {
		return len(tileColors)
	}
	return len(rects)
}

// swatch returns tile t of m scaled to size pixels.
func (e *studio) swatch(m *tilemap.Map, t tilemap.Tile, size image.Point) *image.RGBA {
	s, rects := e.palette(m)
	key := tileSwatch{m.Sheet, t, size}
	if s != nil {
		if img := s.sized[key]; img != nil {
			return img
		}
	}
	var img *image.RGBA
	switch {
	case s != nil && s.img != nil && int(t) < len(rects):
		img = scaleImage(s.img.SubImage(rects[t]).(*image.RGBA), size)
	default:
		img = image.NewRGBA(image.Rectangle{Max: size})
		draw.Draw(img, img.Rect, image.NewUniform(rgba(tileColor(t, s))), image.Point{}, draw.Src)
	}
	if s != nil {
		if s.sized == nil || len(s.sized) > 512 {
			s.sized = map[tileSwatch]*image.RGBA{}
		}
		s.sized[key] = img
	}
	return img
}

// tileColor is the colour of tile t of a map without a tileset image s.
func tileColor(t tilemap.Tile, s *tileSheet) uint32 {
	if s != nil && s.img != nil || t < 0 || int(t) >= len(tileColors) {
		return missingTile
	}
	return tileColors[t]
}

// beginTiles starts a stroke at pt when it is over the selected map. With
// ctrl, or the Pick tool, it picks the tile under pt instead. A hidden or
// locked map takes no stroke, and lets go of a press on another object.
func (e *studio) beginTiles(pt, size image.Point, ctrl bool) bool {
	n, m, ok := e.tileTarget()
	if !ok {
		return false
	}
	at, in := e.cellUnder(n, m, pt, size)
	if !in {
		return false
	}
	if n.guarded() {
		if e.pickFlat(e.viewRect(size), pt) >= 0 {
			return false
		}
		state := "locked"
		if n.hidden {
			state = "hidden"
		}
		e.fail(fmt.Errorf("%s is %s", n.name, state))
		return true
	}
	t := &e.tiles
	if ctrl || t.tool == tilePick {
		layer, tile := m.Pick(t.layer, at)
		if tile == tilemap.Empty {
			e.status = fmt.Sprintf("No tile at %d, %d", at.X, at.Y)
			return true
		}
		t.layer, t.tile, t.terrain = layer, tile, m.TerrainOf(tile)+1
		if t.tool == tilePick || t.tool == tileErase {
			t.tool = tilePaint
		}
		e.status = fmt.Sprintf("Picked tile %d    /    Layer %s", tile, m.Layers[layer].Name)
		return true
	}
	if m.Layers[t.layer].Hidden {
		e.fail(fmt.Errorf("layer %s is hidden: show it to paint on it", m.Layers[t.layer].Name))
		return true
	}
	s := &tileStroke{id: n.id, tool: t.tool, layer: t.layer, tile: t.tile, base: m, work: m.Clone(), from: at, last: at}
	if i, ok := t.brush(m); ok {
		if s.terrain, s.tile = true, m.Terrains[i].Brush(); s.tile == tilemap.Empty && s.tool != tileErase {
			e.fail(fmt.Errorf("terrain %s has no tiles yet: press Edit", m.Terrains[i].Name))
			return true
		}
	}
	if s.tool == tileErase {
		s.tile = tilemap.Empty
	}
	switch s.tool {
	case tilePaint, tileErase:
		s.work.Set(s.layer, at, s.tile)
	case tileRect:
		s.work.Rect(s.layer, at, at, s.tile)
	case tileFill:
		s.work.Flood(s.layer, at, s.tile)
	}
	s.fit()
	e.drag = &drag{id: n.id, tiles: s}
	e.status = fmt.Sprintf("%s    /    %d, %d    /    Esc cancels", tileTools[s.tool].name, at.X, at.Y)
	return true
}

// strokeTo extends the stroke to the cell under pt. A paint or erase
// stroke follows the pointer cell by cell; a rectangle spans the press
// and pt. Cells off the map are left out.
func (e *studio) strokeTo(s *tileStroke, pt, size image.Point) {
	n, ok := e.find(s.id)
	if !ok {
		return
	}
	at, _ := e.cellUnder(n, s.work, pt, size)
	if at == s.last {
		return
	}
	switch s.tool {
	case tilePaint, tileErase:
		s.work.Line(s.layer, s.last, at, s.tile)
	case tileRect:
		s.work = s.base.Clone()
		s.work.Rect(s.layer, s.from, at, s.tile)
	default:
		return
	}
	s.fit()
	s.last = at
	s.version++
	e.status = fmt.Sprintf("%s    /    %d, %d    /    Esc cancels", tileTools[s.tool].name, at.X, at.Y)
	e.redraw()
}

// endStroke writes the stroke as one undo step, or nothing if it left
// the map as it was.
func (e *studio) endStroke(s *tileStroke) error {
	if s.work.Equal(s.base) {
		e.status = tileTools[s.tool].name + "    /    No cells changed"
		return nil
	}
	label := tileTools[s.tool].label
	e.status = label + "    /    Ctrl+Z undoes the stroke"
	return tilemap.Write(e.scene.Document, label, s.id, s.work)
}

// editTiles changes the selected map's settings or layers as one undo
// step.
func (e *studio) editTiles(label string, change func(*tilemap.Map) error) {
	n, m, ok := e.tileTarget()
	if !ok {
		return
	}
	next := m.Clone()
	err := change(next)
	if err == nil {
		err = tilemap.Write(e.scene.Document, label, n.id, next)
	}
	e.status = label
	if err != nil {
		e.fail(err)
	}
	e.refresh(n.id)
	e.remember()
}

// tileKey takes the tool keys while a map is selected in the 2D view.
// F frames the whole map.
func (e *studio) tileKey(key platform.Key) bool {
	n, m, ok := e.tileTarget()
	if !ok {
		return false
	}
	if key == platform.KeyF {
		e.framePlane(mapBox(n, m), e.layerSize())
		e.status = "Framed " + n.name
		return true
	}
	for tool, t := range tileTools {
		if t.key == key {
			e.tiles.tool = tileTool(tool)
			e.status = t.name + "    /    " + n.name
			return true
		}
	}
	return false
}

// tileHover repaints when the pointer moves to another cell of the map.
func (e *studio) tileHover(pt image.Point) {
	t := &e.tiles
	at, in := tilemap.Point{}, false
	if n, m, ok := e.tileTarget(); ok && e.size.X > 0 {
		at, in = e.cellUnder(n, m, pt, e.size)
	}
	if in != t.hovered || at != t.hover {
		t.hover, t.hovered = at, in
		e.painted = image.Point{}
	}
}

// windowLayer returns p drawing in the window layer: over the GPU map
// pass, which has no textures, when the 2D view draws with it.
func windowLayer(p painter) painter {
	if l, ok := p.dst.(*mapLayer); ok {
		p.dst = l.target
	}
	return p
}

// paintTileMaps draws every tile map of the scene in the 2D view.
func (e *studio) paintTileMaps(p painter, vp image.Rectangle) {
	ids := tilemap.IDs(e.scene.Document)
	if len(ids) == 0 {
		return
	}
	p = windowLayer(p)
	c := e.camera2D(vp)
	for _, id := range ids {
		n, ok := e.find(id)
		if !ok || n.hidden {
			continue
		}
		if m, err := e.tileMap(id); err == nil {
			e.drawMap(p, vp, c, n, m)
		}
	}
}

// paintTileCursor outlines the selected map and the cells under the
// pointer, with the brush's tile where it would paint.
func (e *studio) paintTileCursor(p painter, vp image.Rectangle) {
	n, m, ok := e.tileTarget()
	if !ok || n.hidden || !e.options().Highlight {
		return
	}
	p = windowLayer(p)
	c := e.camera2D(vp)
	clip := func(r image.Rectangle, col uint32) { p.fill(r.Intersect(vp), col) }
	o := origin(n)
	outline(clip, c.Pixels(mapRect(o, m)), theme.Jade, 1)
	if n.locked {
		return
	}
	if m.Grid != map2d.Square {
		e.paintGridCursor(p, vp, c, n, m)
		return
	}
	cell := func(a, b tilemap.Point) image.Rectangle {
		x0, x1 := min(a.X, b.X), max(a.X, b.X)+1
		y0, y1 := min(a.Y, b.Y), max(a.Y, b.Y)+1
		return c.Pixels(scene2d.Rect{X: o[0] + float32(x0)*m.Cell, Y: -o[1] - float32(y1)*m.Cell, W: float32(x1-x0) * m.Cell, H: float32(y1-y0) * m.Cell})
	}
	if d := e.drag; d != nil && d.tiles != nil && d.tiles.tool == tileRect {
		outline(clip, cell(d.tiles.from, d.tiles.last), theme.Bright, 1)
		return
	}
	at, in := e.cellUnder(n, m, e.mouse, p.size)
	if !in || e.drag != nil {
		return
	}
	r := cell(at, at)
	t := &e.tiles
	switch t.tool {
	case tileErase:
		outline(clip, r, theme.Danger, 2)
		return
	case tilePick:
		outline(clip, r, theme.Bright, 2)
		return
	}
	if px := p.px(r); px == px.Intersect(p.px(vp)) && px.Dx() > 2 && px.Dy() > 2 {
		p.dst.picture(px.Min, e.swatch(m, t.tile, px.Size()))
	}
	outline(clip, r, theme.Jade, 2)
}

// mapRect is where a map is on the 2D view's plane, whose Y points down.
func mapRect(origin [2]float32, m *tilemap.Map) scene2d.Rect {
	w, h := m.Bounds()
	return scene2d.Rect{X: origin[0], Y: -origin[1] - h, W: w, H: h}
}

// drawMap shows the map of n, drawn again only when it or the view changed.
func (e *studio) drawMap(p painter, vp image.Rectangle, c scene2d.Camera, n node, m *tilemap.Map) {
	o := origin(n)
	world := c.Pixels(mapRect(o, m))
	px := p.px(world.Intersect(vp))
	if px.Empty() {
		return
	}
	s, rects := e.palette(m)
	key := tileDrawing{m: m, cam: c, px: px, scale: p.scale(), origin: o}
	if s != nil {
		key.sheet = s.img
	}
	if d := e.drag; d != nil && d.tiles != nil && d.tiles.id == n.id {
		key.stroke = d.tiles.version + 1
	}
	v := e.tiles.maps[n.id]
	if v == nil {
		v = &tileView{}
		e.tiles.maps[n.id] = v
	}
	if v.img == nil || v.key != key {
		v.img, v.key = drawTiles(m, o, c, px, p.scale(), key.sheet, rects), key
	}
	p.dst.picture(px.Min, v.img)
}

// drawTiles draws the shown layers of m, whose bottom left corner is at
// origin on the plane, into a new image of the overlay pixels px. Pixel
// centres sample the tileset, so tiles keep hard edges at any zoom.
func drawTiles(m *tilemap.Map, origin [2]float32, c scene2d.Camera, px image.Rectangle, scale float64, sheet *image.RGBA, rects []image.Rectangle) *image.RGBA {
	if m.Grid != map2d.Square {
		return drawCells(tileLens{m, origin, c, px, scale}, sheet, rects)
	}
	dst := image.NewRGBA(image.Rectangle{Max: px.Size()})
	// The cell of every column and row, -1 off the map, and the pixel
	// inside the tile that its centre samples. Image rows run down.
	cell := func(at, o float64, n, tile int, down bool) (int, int) {
		f := (at - o) / float64(m.Cell)
		i, frac := int(math.Floor(f)), f-math.Floor(f)
		if down {
			frac = 1 - frac
		}
		if i < 0 || i >= n {
			i = -1
		}
		return i, min(tile-1, int(frac*float64(tile)))
	}
	cols, us := make([]int, px.Dx()), make([]int, px.Dx())
	for x := range cols {
		at := ((float64(px.Min.X+x)+.5)/scale - float64(c.OffsetX)) / float64(c.Scale)
		cols[x], us[x] = cell(at, float64(origin[0]), m.Width, max(1, m.Sheet.Tile[0]), false)
	}
	rows, vs := make([]int, px.Dy()), make([]int, px.Dy())
	for y := range rows {
		at := -((float64(px.Min.Y+y)+.5)/scale - float64(c.OffsetY)) / float64(c.Scale)
		rows[y], vs[y] = cell(at, float64(origin[1]), m.Height, max(1, m.Sheet.Tile[1]), true)
	}
	// Without an image every tile is a colour, and so is one it lacks.
	var colors [len(tileColors) + 1][4]uint8
	for i := range colors {
		k := rgba(missingTile)
		if sheet == nil && i < len(tileColors) {
			k = rgba(tileColors[i])
		}
		colors[i] = [4]uint8{k.R, k.G, k.B, k.A}
	}
	edges := float64(c.Scale*m.Cell)*scale >= 12 // cells large enough to tell apart
	edge := []uint8{20, 22, 24, 40}
	for y, row := range rows {
		if row < 0 {
			continue
		}
		line := dst.Pix[y*dst.Stride : y*dst.Stride+4*px.Dx()]
		for l := range m.Layers {
			if m.Layers[l].Hidden {
				continue
			}
			cells := m.Row(l, row)
			for x, col := range cols {
				if col < 0 || cells[col] == tilemap.Empty {
					continue
				}
				t := cells[col]
				var src []uint8
				switch {
				case sheet != nil && int(t) < len(rects):
					o := sheet.PixOffset(rects[t].Min.X+us[x], rects[t].Min.Y+vs[y])
					src = sheet.Pix[o : o+4]
				case sheet == nil && int(t) < len(tileColors):
					src = colors[t][:]
				default:
					src = colors[len(tileColors)][:]
				}
				over(line[4*x:4*x+4], src)
			}
		}
		if !edges {
			continue
		}
		for x, col := range cols {
			if col >= 0 && (x > 0 && cols[x-1] >= 0 && cols[x-1] != col || y > 0 && rows[y-1] >= 0 && rows[y-1] != row) {
				over(line[4*x:4*x+4], edge)
			}
		}
	}
	return dst
}

// over composes the premultiplied pixel src over dst.
func over(dst, src []uint8) {
	switch a := uint32(src[3]); a {
	case 0:
	case 255:
		copy(dst, src)
	default:
		for k := range 4 {
			dst[k] = uint8(uint32(src[k]) + uint32(dst[k])*(255-a)/255)
		}
	}
}

// paintTilePanel is the inspector of a selected tile map: the tools,
// the layer, the palette, and the tileset and size behind a button.
func (e *studio) paintTilePanel(p painter, dock image.Rectangle, y int) {
	n, m, ok := e.tileTarget()
	x0, x1 := dock.Min.X+pad, dock.Max.X-pad
	if !ok {
		why := "Stop Play to paint tiles."
		if _, err := e.tileMap(n.id); err != nil {
			why = err.Error()
		}
		p.icon("warning", x0+7, y+9, 14, theme.Danger)
		p.paragraph(x0+22, x1, y, why, theme.Danger, 4)
		return
	}
	t := &e.tiles
	if t.settings == n.id {
		e.paintTileSettings(p, dock, y, m)
		return
	}
	if !t.shaping { // the tiles of a terrain need the room
		y = e.paintTileLayers(p, dock, y, n, m)
	}
	s, rects := e.palette(m)
	count := paletteSize(s, rects)
	y = e.paintTerrains(p, dock, y, m, count)
	note := "Colours"
	if s != nil && s.err != nil {
		note = "Image missing"
	} else if s != nil {
		note = fmt.Sprintf("%d tiles", count)
	}
	bottom := dock.Max.Y - ctlH - 2*pad
	y = p.section(dock, y, "Palette", note)
	if s != nil && s.err != nil {
		p.paragraph(x0, x1, y, s.err.Error(), theme.Danger, 2)
		y += 40
	}
	cols := max(1, (x1-x0)/paletteCell)
	rows := max(1, (bottom-y)/paletteCell)
	total := (count + cols - 1) / cols
	e.fieldPage = rows
	e.fieldTop = max(0, min(e.fieldTop, total-rows))
	if int(t.tile) >= count {
		t.tile = 0
	}
	for i := e.fieldTop * cols; i < min(count, (e.fieldTop+rows)*cols); i++ {
		k := i - e.fieldTop*cols
		r := image.Rect(x0+k%cols*paletteCell, y+k/cols*paletteCell, x0+k%cols*paletteCell+paletteCell-4, y+k/cols*paletteCell+paletteCell-4)
		tile := tilemap.Tile(i)
		_, terrain := t.brush(m)
		chosen := tile == t.tile && (!terrain || t.shaping)
		p.box(r, 3, theme.Edge, theme.Edge)
		if px := p.px(r.Inset(2)); px.Dx() > 0 && px.Dy() > 0 {
			p.dst.picture(px.Min, e.swatch(m, tile, px.Size()))
		}
		if chosen {
			outline(p.fill, r.Inset(-1), theme.Jade, 2)
		}
		p.register(r, button{name: fmt.Sprintf("Tile %d", i), role: "listitem", field: fmt.Sprintf("tiles/tile/%d", i), selected: chosen, do: func() {
			t.tile = tile
			if t.shaping {
				e.setShape(tile)
				return
			}
			t.terrain = 0
			if t.tool == tileErase || t.tool == tilePick {
				t.tool = tilePaint
			}
			e.status = fmt.Sprintf("Tile %d    /    %s", tile, tileTools[t.tool].name)
		}})
	}
	p.scroll(dock.Max.X, y, bottom, e.fieldTop, rows, total)
	p.button(image.Rect(x0, dock.Max.Y-ctlH-pad, x1, dock.Max.Y-pad), action{icon: "settings", label: "Tileset and size"}, button{field: "tiles/settings", do: func() {
		t.settings = n.id
		t.forget()
	}})
}

// paintTileLayers is the part of the inspector with the tools and layers.
func (e *studio) paintTileLayers(p painter, dock image.Rectangle, y int, n node, m *tilemap.Map) int {
	t := &e.tiles
	x0, x1 := dock.Min.X+pad, dock.Max.X-pad
	y = p.section(dock, y, "Tools", tileTools[t.tool].name)
	w := (x1 - x0 + 4) / len(tileTools)
	for i, tool := range tileTools {
		r := image.Rect(x0+i*w, y, x0+(i+1)*w-4, y+ctlH)
		p.button(r, action{icon: tool.icon, key: tool.keycap, primary: t.tool == tileTool(i)}, button{name: tool.name, field: "tiles/tool/" + strings.ToLower(tool.name), selected: t.tool == tileTool(i), do: func() {
			t.tool = tileTool(i)
			e.status = tool.name + "    /    " + n.name
		}})
	}
	y += ctlH + 10
	l := &m.Layers[t.layer]
	shown := ""
	if l.Hidden {
		shown = "  (hidden)"
	}
	var pair [2]button
	for i, dir := range []int{-1, 1} {
		pair[i] = button{field: "tiles/layer", step: dir, do: func() {
			t.layer = (t.layer + dir + len(m.Layers)) % len(m.Layers)
			e.status = "Layer " + m.Layers[t.layer].Name
		}}
	}
	p.stepper(image.Rect(x0, y, x1, y+ctlH), "", fmt.Sprintf("%d/%d  %s%s", t.layer+1, len(m.Layers), l.Name, shown), 0, &pair)
	y += ctlH + 6
	half := (x1 - x0 + 4) / 2
	layerButton := func(i int, label string, off bool, do func(*tilemap.Map) error) {
		p.button(image.Rect(x0+i*half, y, x0+(i+1)*half-4, y+ctlH), action{label: label, off: off, primary: label == "Solid" && l.Solid}, button{selected: label == "Solid" && l.Solid, field: "tiles/layer/" + strings.ToLower(label), do: func() {
			e.editTiles(label+" layer", do)
		}})
	}
	layerButton(0, "Add", len(m.Layers) >= tilemap.MaxLayers, func(m *tilemap.Map) error {
		t.layer = m.AddLayer(fmt.Sprintf("Layer %d", len(m.Layers)+1))
		return nil
	})
	layerButton(1, "Remove", len(m.Layers) < 2, func(m *tilemap.Map) error {
		m.RemoveLayer(t.layer)
		return nil
	})
	y += ctlH + 4
	layerButton(0, map[bool]string{true: "Show", false: "Hide"}[l.Hidden], false, func(m *tilemap.Map) error {
		m.Layers[t.layer].Hidden = !m.Layers[t.layer].Hidden
		return nil
	})
	layerButton(1, "Solid", false, func(m *tilemap.Map) error {
		m.Layers[t.layer].Solid = !m.Layers[t.layer].Solid
		return nil
	})
	y += ctlH + 10
	return y
}

// paintTileSettings edits the tileset slicing and the map's size, each
// change one undo step.
func (e *studio) paintTileSettings(p painter, dock image.Rectangle, y int, m *tilemap.Map) {
	t := &e.tiles
	x0, x1 := dock.Min.X+pad, dock.Max.X-pad
	items := e.tilesets()
	at := slices.IndexFunc(items, func(it browser.Item) bool { return it.ID == m.Sheet.Texture })
	name := "Colours"
	if at >= 0 {
		name = path.Base(items[at].Path)
	} else if !m.Sheet.Texture.IsZero() {
		name = "Missing image"
	}
	y = p.section(dock, y, "Tileset", fmt.Sprintf("%d images", len(items)))
	var pair [2]button
	for i, dir := range []int{-1, 1} {
		pair[i] = button{field: "tiles/image", step: dir, do: func() {
			e.editTiles("Set tileset", func(m *tilemap.Map) error {
				// -1 is the plain colours.
				next := (at+1+dir+len(items)+1)%(len(items)+1) - 1
				m.Sheet.Texture = assets.GUID{}
				if next >= 0 {
					m.Sheet.Texture = items[next].ID
				}
				return nil
			})
		}}
	}
	p.stepper(image.Rect(x0, y, x1, y+ctlH), "", name, 0, &pair)
	y += ctlH + 6
	half := (x1 - x0 - 6) / 2
	stepper := func(x int, axis, field, label, value string, change func(m *tilemap.Map, dir int) error) {
		var pair [2]button
		for i, dir := range []int{-1, 1} {
			pair[i] = button{field: "tiles/" + field, step: dir, do: func() {
				e.editTiles(label, func(m *tilemap.Map) error { return change(m, dir) })
			}}
		}
		p.stepper(image.Rect(x, y, x+half, y+ctlH), axis, value, theme.Quiet, &pair)
	}
	size := func(i int) func(*tilemap.Map, int) error {
		return func(m *tilemap.Map, dir int) error {
			m.Sheet.Tile[i] = nextSize(m.Sheet.Tile[i], dir)
			return nil
		}
	}
	stepper(x0, "W", "tile_width", "Set tile width", fmt.Sprint(m.Sheet.Tile[0]), size(0))
	stepper(x1-half, "H", "tile_height", "Set tile height", fmt.Sprint(m.Sheet.Tile[1]), size(1))
	y += ctlH + 6
	stepper(x0, "M", "margin", "Set tileset margin", fmt.Sprint(m.Sheet.Margin), func(m *tilemap.Map, dir int) error {
		m.Sheet.Margin = max(0, m.Sheet.Margin+dir)
		return nil
	})
	stepper(x1-half, "S", "spacing", "Set tile spacing", fmt.Sprint(m.Sheet.Spacing), func(m *tilemap.Map, dir int) error {
		m.Sheet.Spacing = max(0, m.Sheet.Spacing+dir)
		return nil
	})
	y += ctlH + 10
	y = p.section(dock, y, "Map", fmt.Sprintf("%d × %d cells", m.Width, m.Height))
	stepper(x0, "X", "width", "Resize tile map", fmt.Sprint(m.Width), func(m *tilemap.Map, dir int) error { return m.Resize(m.Width+dir, m.Height) })
	stepper(x1-half, "Y", "height", "Resize tile map", fmt.Sprint(m.Height), func(m *tilemap.Map, dir int) error { return m.Resize(m.Width, m.Height+dir) })
	y += ctlH + 6
	for i, dir := range []int{-1, 1} {
		pair[i] = button{field: "tiles/cell", step: dir, do: func() {
			e.editTiles("Set cell size", func(m *tilemap.Map) error {
				m.Cell = max(.25, min(64, m.Cell+float32(dir)*.25))
				return nil
			})
		}}
	}
	p.stepper(image.Rect(x0, y, x1, y+ctlH), "", fmt.Sprintf("Cell %.2f m", m.Cell), 0, &pair)
	y += ctlH + 6
	for i, dir := range []int{-1, 1} {
		pair[i] = button{field: "tiles/grid", step: dir, do: func() {
			e.editTiles("Set grid", func(m *tilemap.Map) error {
				m.Grid = map2d.Grid((int(m.Grid) + dir + len(gridLabels)) % len(gridLabels))
				return nil
			})
		}}
	}
	p.stepper(image.Rect(x0, y, x1, y+ctlH), "", gridLabels[m.Grid], 0, &pair)
	p.button(image.Rect(x0, dock.Max.Y-ctlH-pad, x1, dock.Max.Y-pad), action{label: "Back to palette"}, button{field: "tiles/palette", do: func() { t.settings = uuid.UUID{} }})
}

// nextSize steps a tile size through tileSizes.
func nextSize(v, dir int) int {
	i, found := slices.BinarySearch(tileSizes, v)
	switch {
	case dir > 0 && found:
		i++
	case dir < 0:
		i--
	}
	return tileSizes[max(0, min(len(tileSizes)-1, i))]
}
