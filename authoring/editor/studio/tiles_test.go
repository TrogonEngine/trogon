package studio

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/authoring/editor/design/tilemap"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	grid "github.com/trogonengine/trogon/foundation/core/contracts/map2d"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// tiles drives the tile tools the way a person does: tool keys, palette
// clicks and strokes dragged across cells of the selected map.
type tiles struct{ author }

func openTiles(t *testing.T, root string) tiles {
	t.Helper()
	a := core.NewApp(store.NewPlugin(), previewTypes{})
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Shutdown() })
	s := &studio{root: root, path: "level.scene"}
	if err := s.Init(a); err != nil {
		t.Fatal(err)
	}
	k := tiles{author{t: t, s: s, size: logical(1280, 800, 1)}}
	k.key(keyFlat, false, 1)
	return k
}

func tileProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(name, data string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("level.scene", `{"schema_version": 1, "entities": []}`+"\n")
	write("level.scene.meta", `{"schema_version": 1, "guid": "5d6e2f40-6a0b-4c1e-9f3a-2b7c8d9e0f11", "importer": "world.scene"}`+"\n")
	return root
}

// sheetColors are the tiles of the test tileset, left to right and top
// to bottom: 2 by 2 tiles of 8 pixels, a 1 pixel margin and 2 between.
var sheetColors = []color.RGBA{{200, 30, 30, 255}, {30, 200, 30, 255}, {30, 30, 200, 255}, {220, 220, 40, 255}}

// writeTileset adds the test tileset image to the project, imported as a
// texture.
func writeTileset(t *testing.T, root string) assets.GUID {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1+8+2+8+1, 1+8+2+8+1))
	for i, c := range sheetColors {
		x, y := 1+i%2*10, 1+i/2*10
		for py := y; py < y+8; py++ {
			for px := x; px < x+8; px++ {
				img.SetRGBA(px, py, c)
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	id := assets.NewGUID()
	meta, err := (&bake.Meta{SchemaVersion: 1, GUID: id, Importer: "texture"}).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"tiles.png": buf.Bytes(), "tiles.png.meta": meta} {
		if err := os.WriteFile(filepath.Join(root, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

// tileMap returns the selected map as the document holds it.
func (k tiles) tileMap() *tilemap.Map {
	k.t.Helper()
	m, err := tilemap.Read(k.s.scene.Document, k.s.current().id)
	if err != nil {
		k.t.Fatal(err)
	}
	return m
}

// cell returns the overlay point at the centre of cell p of the selected
// map.
func (k tiles) cell(p tilemap.Point) image.Point {
	n := k.s.current()
	m, _ := k.s.tileMap(n.id)
	o := origin(n)
	c := m.Centre(p)
	return k.at(o[0]+c[0], o[1]+c[1])
}

// stroke presses on the first cell, moves through the others and
// releases, as one gesture.
func (k tiles) stroke(ctrl bool, cells ...tilemap.Point) {
	k.t.Helper()
	k.s.paint(k.size)
	k.s.hit(k.cell(cells[0]), k.size, ctrl)
	for _, c := range cells[1:] {
		if k.s.drag == nil || k.s.drag.tiles == nil {
			k.t.Fatal("no stroke", k.s.status)
		}
		k.s.dragTo(k.cell(c), k.size)
		k.s.paint(k.size)
	}
	k.s.release()
	k.s.paint(k.size)
}

// press clicks the inspector control field, in direction dir for a
// stepper.
func (k tiles) press(field string, dir int) {
	k.t.Helper()
	k.s.paint(k.size)
	for _, b := range k.s.buttons {
		if b.field == field && b.step == dir {
			k.s.hit(center(b.bounds), k.size, false)
			k.s.paint(k.size)
			return
		}
	}
	k.t.Fatal("no control", field, dir)
}

func painted(m *tilemap.Map, l int) map[tilemap.Point]tilemap.Tile {
	out := map[tilemap.Point]tilemap.Tile{}
	for y := range m.Height {
		for x, t := range m.Row(l, y) {
			if t != tilemap.Empty {
				out[tilemap.Point{X: x, Y: y}] = t
			}
		}
	}
	return out
}

// TestTilePainting adds a tile map in the 2D view and paints it with
// every tool. Each stroke is one undo step, Esc cancels a stroke, a
// click off the map still selects, and the map survives a save and a
// fresh Studio.
func TestTilePainting(t *testing.T) {
	root := tileProject(t)
	k := openTiles(t, root)
	s := k.s
	k.key(platform.KeyP, true, 1) // a player below the map, to select off it
	k.drag([2]float32{0, .4}, [2]float32{0, -12})
	k.key(platform.KeyM, true, 1)
	if !s.current().tiles || !strings.HasPrefix(s.status, "Added tile map") {
		t.Fatal("add", s.status)
	}
	if m := k.tileMap(); m.Width != 32 || m.Height != 18 || len(m.Layers) != 1 || m.Count(0) != 0 {
		t.Fatal("new map", m.Width, m.Height)
	}
	if n := s.current(); n.local != (vec{s.snap(s.view.focus[0] - 16), s.snap(s.view.focus[1] - 9), 0}) {
		t.Fatal("origin", n.local, s.view.focus)
	}
	k.key(platform.KeyF, false, 1) // frame the whole map
	doc := s.scene.Document

	// A stroke paints every cell it crosses, and is one undo step.
	k.press("tiles/tile/2", 0)
	revision := doc.Revision()
	k.stroke(false, tilemap.Point{X: 0, Y: 0}, tilemap.Point{X: 5, Y: 0}, tilemap.Point{X: 5, Y: 3})
	want := map[tilemap.Point]tilemap.Tile{}
	for x := range 6 {
		want[tilemap.Point{X: x}] = 2
	}
	for y := 1; y <= 3; y++ {
		want[tilemap.Point{X: 5, Y: y}] = 2
	}
	if got := painted(k.tileMap(), 0); !equalCells(got, want) || doc.Revision() != revision+1 {
		t.Fatal("stroke", got, s.status)
	}
	k.key(platform.KeyZ, true, 1)
	if n := k.tileMap().Count(0); n != 0 || doc.Revision() != revision+2 {
		t.Fatal("undo stroke", n)
	}
	k.key(platform.KeyY, true, 1)
	if got := painted(k.tileMap(), 0); !equalCells(got, want) {
		t.Fatal("redo stroke", got)
	}

	// Erase with E.
	k.key(platform.KeyE, false, 1)
	k.stroke(false, tilemap.Point{X: 0, Y: 0}, tilemap.Point{X: 2, Y: 0})
	if m := k.tileMap(); m.Count(0) != 6 || m.At(0, tilemap.Point{X: 2}) != tilemap.Empty || m.At(0, tilemap.Point{X: 3}) != 2 {
		t.Fatal("erase", painted(m, 0))
	}

	// A rectangle follows the pointer, then fills the last span only.
	k.key(platform.KeyT, false, 1)
	k.press("tiles/tile/1", 0) // a palette click while a tool other than erase stays on it
	if s.tiles.tool != tileRect {
		t.Fatal("tool", s.tiles.tool)
	}
	k.stroke(false, tilemap.Point{X: 10, Y: 10}, tilemap.Point{X: 20, Y: 15}, tilemap.Point{X: 12, Y: 8})
	m := k.tileMap()
	if m.Count(0) != 6+9 || m.At(0, tilemap.Point{X: 11, Y: 9}) != 1 || m.At(0, tilemap.Point{X: 15, Y: 12}) != tilemap.Empty {
		t.Fatal("rectangle", painted(m, 0))
	}

	// Esc during a stroke leaves the map as it was.
	revision = doc.Revision()
	k.s.paint(k.size)
	s.hit(k.cell(tilemap.Point{X: 30, Y: 17}), k.size, false)
	s.dragTo(k.cell(tilemap.Point{X: 25, Y: 12}), k.size)
	k.key(platform.KeyEscape, false, 1)
	s.release()
	if doc.Revision() != revision || k.tileMap().Count(0) != 15 {
		t.Fatal("Esc committed the stroke", s.status)
	}

	// Flood fill with G stops at painted cells.
	k.key(platform.KeyG, false, 1)
	k.press("tiles/tile/3", 0)
	k.stroke(false, tilemap.Point{X: 11, Y: 9})
	if m := k.tileMap(); m.Count(0) != 15 || m.At(0, tilemap.Point{X: 11, Y: 9}) != 3 || m.At(0, tilemap.Point{X: 10, Y: 10}) != 3 {
		t.Fatal("fill inside", painted(m, 0))
	}
	k.stroke(false, tilemap.Point{X: 31, Y: 17})
	if m := k.tileMap(); m.Count(0) != 32*18 || m.At(0, tilemap.Point{X: 3, Y: 0}) != 2 {
		t.Fatal("fill around", m.Count(0))
	}
	k.key(platform.KeyZ, true, 1)
	if n := k.tileMap().Count(0); n != 15 {
		t.Fatal("undo fill", n)
	}

	// Ctrl+click picks the tile under the pointer; I is the Pick tool.
	k.stroke(true, tilemap.Point{X: 4, Y: 0})
	if s.tiles.tile != 2 || s.tiles.tool != tileFill {
		t.Fatal("ctrl pick", s.tiles.tile, s.tiles.tool)
	}
	k.key(platform.KeyI, false, 1)
	k.stroke(false, tilemap.Point{X: 12, Y: 8})
	if s.tiles.tile != 3 || s.tiles.tool != tilePaint {
		t.Fatal("pick tool", s.tiles.tile, s.tiles.tool)
	}
	k.stroke(true, tilemap.Point{X: 30, Y: 0}) // an empty cell picks nothing
	if s.tiles.tile != 3 || k.tileMap().Count(0) != 15 {
		t.Fatal("picked an empty cell")
	}

	// A second layer, painted over the first, hidden and picked through.
	k.press("tiles/layer/add", 0)
	if m := k.tileMap(); len(m.Layers) != 2 || s.tiles.layer != 1 {
		t.Fatal("add layer", len(m.Layers), s.tiles.layer)
	}
	k.press("tiles/tile/0", 0)
	k.stroke(false, tilemap.Point{X: 1, Y: 1}, tilemap.Point{X: 2, Y: 1})
	if m := k.tileMap(); m.Count(1) != 2 || m.Count(0) != 15 {
		t.Fatal("paint layer 2", m.Count(1))
	}
	k.press("tiles/layer/hide", 0)
	revision = doc.Revision()
	k.stroke(false, tilemap.Point{X: 3, Y: 1})
	if doc.Revision() != revision || !strings.Contains(s.status, "hidden") {
		t.Fatal("painted a hidden layer", s.status)
	}
	k.press("tiles/layer", -1)
	if s.tiles.layer != 0 {
		t.Fatal("layer stepper", s.tiles.layer)
	}

	// The drawing shows the tiles in the CPU layer.
	k.s.paint(k.size)
	if got := s.layer.RGBAAt(k.cell(tilemap.Point{X: 4}).X, k.cell(tilemap.Point{X: 4}).Y); got != rgba(tileColors[2]) {
		t.Fatal("drawn tile", got)
	}

	// Off the map a click selects as before.
	player := s.nodes[slices.IndexFunc(s.nodes, func(n node) bool { return n.role == map2d.Player })]
	map0 := s.current().id
	k.pick(player.pose.Position[0], player.pose.Position[1]+.4)
	if s.current().id != player.id {
		t.Fatal("selected", s.current().name)
	}
	// A click on the map, anywhere, selects it again.
	n, ok := s.find(map0)
	if !ok {
		t.Fatal("lost the map")
	}
	k.pick(n.pose.Position[0]+20.5, n.pose.Position[1]+14.5)
	if s.current().id != map0 || k.tileMap().Count(0) != 15 {
		t.Fatal("select the map", s.current().name, s.current().id == map0, k.tileMap().Count(0), s.status)
	}

	k.key(platform.KeyS, true, 1)
	if doc.Dirty() {
		t.Fatal("save", s.status)
	}
	wantMap, err := tilemap.Read(doc, map0)
	if err != nil {
		t.Fatal(err)
	}
	again := openTiles(t, root)
	got, err := tilemap.Read(again.s.scene.Document, map0)
	if err != nil || !got.Equal(wantMap) {
		t.Fatal("reopened", err)
	}
}

func equalCells(a, b map[tilemap.Point]tilemap.Tile) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// TestTileset slices a project image into the palette in the settings
// view and paints one of its tiles. Each setting is one undo step.
func TestTileset(t *testing.T) {
	root := tileProject(t)
	id := writeTileset(t, root)
	k := openTiles(t, root)
	s := k.s
	k.key(platform.KeyM, true, 1)
	if m := k.tileMap(); m.Sheet.Texture != id || m.Sheet.Tile != [2]int{16, 16} {
		t.Fatal("first image", m.Sheet)
	}
	k.key(platform.KeyF, false, 1)
	k.press("tiles/settings", 0)
	if s.tiles.settings != s.current().id {
		t.Fatal("settings")
	}
	// 16 pixel tiles cut one tile out of the 20 pixel image.
	if sh, rects := s.palette(k.tileMap()); sh == nil || sh.err != nil || len(rects) != 1 {
		t.Fatal("unsliced palette", sh, len(rects))
	}
	revision := s.scene.Document.Revision()
	k.press("tiles/tile_width", -1)
	k.press("tiles/tile_width", -1)
	k.press("tiles/tile_height", -1)
	k.press("tiles/tile_height", -1)
	k.press("tiles/margin", 1)
	k.press("tiles/spacing", 1)
	k.press("tiles/spacing", 1)
	m := k.tileMap()
	if m.Sheet != (tilemap.Sheet{Texture: id, Tile: [2]int{8, 8}, Margin: 1, Spacing: 2}) || s.scene.Document.Revision() != revision+7 {
		t.Fatal("sheet", m.Sheet)
	}
	if _, rects := s.palette(m); len(rects) != 4 {
		t.Fatal("palette", len(rects))
	}
	k.press("tiles/width", 1)
	k.press("tiles/height", -1)
	k.press("tiles/cell", -1)
	if m := k.tileMap(); m.Width != 33 || m.Height != 17 || m.Cell != .75 {
		t.Fatal("size", m.Width, m.Height, m.Cell)
	}
	k.key(platform.KeyZ, true, 1)
	if m := k.tileMap(); m.Cell != 1 {
		t.Fatal("undo cell", m.Cell)
	}
	k.press("tiles/palette", 0)

	k.press("tiles/tile/3", 0)
	k.stroke(false, tilemap.Point{X: 2, Y: 2})
	if got := k.tileMap().At(0, tilemap.Point{X: 2, Y: 2}); got != 3 {
		t.Fatal("painted", got)
	}
	k.s.paint(k.size)
	at := k.cell(tilemap.Point{X: 2, Y: 2})
	if got := s.layer.RGBAAt(at.X, at.Y); got != sheetColors[3] {
		t.Fatal("drawn tile", got)
	}
	// The colours have no image; cycling past the last image gets there.
	k.press("tiles/settings", 0)
	k.press("tiles/image", 1)
	if m := k.tileMap(); !m.Sheet.Texture.IsZero() {
		t.Fatal("colours", m.Sheet)
	}
	k.press("tiles/image", 1)
	if m := k.tileMap(); m.Sheet.Texture != id {
		t.Fatal("image again", m.Sheet)
	}
}

// TestTileHover shows the brush's tile under the pointer and repaints
// only when the pointer reaches another cell.
func TestTileHover(t *testing.T) {
	k := openTiles(t, tileProject(t))
	s := k.s
	k.key(platform.KeyM, true, 1)
	k.key(platform.KeyF, false, 1)
	k.press("tiles/tile/4", 0)
	at := k.cell(tilemap.Point{X: 7, Y: 7})
	s.paint(k.size)
	s.tileHover(at)
	if !s.tiles.hovered || s.tiles.hover != (tilemap.Point{X: 7, Y: 7}) || s.painted != (image.Point{}) {
		t.Fatal("hover", s.tiles.hover)
	}
	s.mouse = at
	s.paint(k.size)
	s.tileHover(at.Add(image.Pt(1, 0)))
	if s.painted == (image.Point{}) {
		t.Fatal("repainted within a cell")
	}
	if got := s.layer.RGBAAt(at.X, at.Y); got != rgba(tileColors[4]) {
		t.Fatal("brush preview", got)
	}
	if n := k.tileMap().Count(0); n != 0 {
		t.Fatal("hover painted", n)
	}
}

// BenchmarkTileStroke paints a 400 cell stroke across a 512 by 512 map
// the way Studio does: a pointer move per cell, a repaint of the 2D view
// after each, and the release writing one undo step.
func BenchmarkTileStroke(b *testing.B) {
	root := b.TempDir()
	for name, data := range map[string]string{
		"level.scene":      `{"schema_version": 1, "entities": []}`,
		"level.scene.meta": `{"schema_version": 1, "guid": "5d6e2f40-6a0b-4c1e-9f3a-2b7c8d9e0f11", "importer": "world.scene"}`,
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0600); err != nil {
			b.Fatal(err)
		}
	}
	a := core.NewApp(store.NewPlugin(), previewTypes{})
	if err := a.Start(); err != nil {
		b.Fatal(err)
	}
	defer a.Shutdown()
	s := &studio{root: root, path: "level.scene"}
	if err := s.Init(a); err != nil {
		b.Fatal(err)
	}
	size := logical(1280, 800, 1)
	s.execute(keyFlat, false)
	s.execute(platform.KeyM, true)
	s.editTiles("Resize", func(m *tilemap.Map) error { return m.Resize(512, 512) })
	s.view.focus, s.view.distance = vec{s.current().pose.Position[0] + 16, s.current().pose.Position[1] + 14, 0}, 30
	k := tiles{author{s: s, size: size}}
	b.ResetTimer()
	for i := range b.N {
		s.tiles.tile = tilemap.Tile(i % 2)
		s.paint(size)
		s.hit(k.cell(tilemap.Point{X: 0, Y: 0}), size, false)
		for c := range 400 {
			s.dragTo(k.cell(tilemap.Point{X: c % 30, Y: c / 30 * 2}), size)
			s.paint(size)
		}
		s.release()
	}
}

// A tileset can be a file of a paint program, as the game's textures can.
func TestPaintedTileset(t *testing.T) {
	root := tileProject(t)
	writeTileset(t, root)
	for _, ext := range []string{"", bake.MetaExt} {
		if err := os.Rename(filepath.Join(root, "tiles.png"+ext), filepath.Join(root, "tiles.kra"+ext)); err != nil {
			t.Fatal(err)
		}
	}
	name := filepath.Join(root, "tiles.kra")
	picture, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	var file bytes.Buffer
	z := zip.NewWriter(&file)
	f, err := z.Create("mergedimage.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(picture); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, file.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	k := openTiles(t, root)
	k.key(platform.KeyM, true, 1)
	sheet, rects := k.s.palette(k.tileMap())
	if sheet == nil || sheet.err != nil || len(rects) == 0 || sheet.img.RGBAAt(1, 1) != sheetColors[0] {
		t.Fatal("the new map has no tiles of tiles.kra", sheet, rects)
	}
}

// TestTileEdges covers what a person rarely meets: unreadable tilesets,
// a map whose image left the project, Play, and the GPU map layer.
func TestTileEdges(t *testing.T) {
	for _, c := range [][3]int{{16, 1, 20}, {16, -1, 12}, {10, 1, 12}, {10, -1, 8}, {4, -1, 4}, {256, 1, 256}} {
		if got := nextSize(c[0], c[1]); got != c[2] {
			t.Fatal("next size", c, got)
		}
	}
	root := tileProject(t)
	var wide bytes.Buffer
	if err := png.Encode(&wide, image.NewRGBA(image.Rect(0, 0, maxTileset+1, 1))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "wide.png"), wide.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "broken.png"), []byte("not a png"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"wide.png", "broken.png", "missing.png"} {
		if img, err := readTileset(root, name); err == nil || img != nil {
			t.Fatal("read", name)
		}
	}

	k := openTiles(t, root)
	s := k.s
	k.key(platform.KeyM, true, 1)
	k.key(platform.KeyF, false, 1)
	gone := assets.NewGUID()
	s.editTiles("Set tileset", func(m *tilemap.Map) error {
		m.Sheet.Texture = gone
		return nil
	})
	m := k.tileMap()
	if sh, rects := s.palette(m); sh == nil || sh.err == nil || rects != nil || paletteSize(sh, rects) != len(tileColors) {
		t.Fatal("missing image palette", sh)
	}
	k.press("tiles/tile/1", 0)
	k.stroke(false, tilemap.Point{X: 1, Y: 1})
	s.paint(k.size)
	if at := k.cell(tilemap.Point{X: 1, Y: 1}); s.layer.RGBAAt(at.X, at.Y) != rgba(tileColors[1]) {
		t.Fatal("colours without the image", s.layer.RGBAAt(at.X, at.Y))
	}
	if !drew(s, "Image missing") {
		t.Fatal("no note for the missing image")
	}
	k.press("tiles/settings", 0)
	if !drew(s, "Missing image") {
		t.Fatal("settings name the missing image")
	}

	k.key(keyPlay, false, 1)
	if s.play == nil {
		t.Fatal("play", s.status)
	}
	if _, _, ok := s.tileTarget(); ok || s.beginTiles(k.cell(tilemap.Point{X: 2, Y: 2}), k.size, false) || s.tileKey(platform.KeyB) {
		t.Fatal("tile tools during Play")
	}
	s.paint(k.size)
	if !drew(s, "Stop Play") {
		t.Fatal("no Play notice")
	}
	k.key(keyPlay, false, 1)

	p := windowLayer(painter{dst: &mapLayer{target: raster{}}})
	if _, ok := p.dst.(raster); !ok {
		t.Fatal("window layer", p.dst)
	}
}

// drew reports whether the last paint drew a line with text in it.
func drew(s *studio, text string) bool {
	for l := range s.labels.live {
		if strings.Contains(l.text, text) {
			return true
		}
	}
	return false
}

// writeTerrainSheet adds a 5 by 3 tileset of 16 pixels: a block of 3 by 3
// tiles of grass with a dark edge, then the four inner corners.
func writeTerrainSheet(t *testing.T, root string) {
	t.Helper()
	writeTileset(t, root)
	img := image.NewRGBA(image.Rect(0, 0, 80, 48))
	grass, edge := color.RGBA{90, 170, 70, 255}, color.RGBA{40, 80, 40, 255}
	for y := range 48 {
		for x := range 80 {
			col, row, u, v := x/16, y/16, x%16, y%16
			c := grass
			if col < 3 && (col == 0 && u < 4 || col == 2 && u > 11 || row == 0 && v < 4 || row == 2 && v > 11) {
				c = edge
			}
			if col > 2 && row < 2 && (u > 11) == (col == 3) && (u > 11 || u < 4) && (v > 11) == (row == 0) && (v > 11 || v < 4) {
				c = edge
			}
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	names, err := filepath.Glob(filepath.Join(root, "*.png"))
	if err != nil || len(names) != 1 {
		t.Fatal(names, err)
	}
	if err := os.WriteFile(names[0], buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestTerrainBrush(t *testing.T) {
	root := tileProject(t)
	writeTerrainSheet(t, root)
	k := openTiles(t, root)
	k.key(platform.KeyM, true, 1)
	k.key(platform.KeyF, false, 1)
	k.press("tiles/terrain/new", 0)
	k.press("tiles/tile/0", 0) // for the first shape; the block replaces it later
	if m := k.tileMap(); len(m.Terrains) != 1 || m.Terrains[0].Tiles[0] != 0 || k.s.tiles.shape != 1 {
		t.Fatalf("%+v", m.Terrains)
	}
	k.press("tiles/shape/0", 0)
	k.press("tiles/tile/0", 0)
	k.press("tiles/terrain/block", 0)
	for shape, tile := range map[int]int{16: 8, 17: 3, 18: 4, 19: 9} { // the dark corner is on that side
		k.press(fmt.Sprintf("tiles/shape/%d", shape), 0)
		k.press(fmt.Sprintf("tiles/tile/%d", tile), 0)
	}
	picture(t, k.s, "terrain-edit")
	k.press("tiles/terrain/edit", 0)
	before := k.s.scene.Document.Revision()

	k.key(platform.KeyT, false, 1)
	p := func(x, y int) tilemap.Point { return tilemap.Point{X: x, Y: y} }
	k.stroke(false, p(4, 4), p(9, 9))
	m := k.tileMap()
	if k.s.scene.Document.Revision() != before+1 {
		t.Error("more than one undo step")
	}
	for at, want := range map[tilemap.Point]tilemap.Tile{p(4, 9): 0, p(6, 9): 1, p(9, 9): 2, p(4, 6): 5, p(6, 6): 6, p(9, 6): 7, p(4, 4): 10, p(6, 4): 11, p(9, 4): 12} {
		if got := m.At(0, at); got != want {
			t.Errorf("%v: tile %d, want %d", at, got, want)
		}
	}
	// An arm to the right turns the corner beside it into inner corners.
	k.key(platform.KeyB, false, 1)
	k.stroke(false, p(10, 6), p(12, 6))
	if m = k.tileMap(); m.At(0, p(9, 9)) != 2 || m.At(0, p(9, 7)) != 7 || m.At(0, p(9, 6)) == 7 {
		t.Error("the arm does not join")
	}
	// Erasing one cell gives the cells around it an edge.
	k.key(platform.KeyE, false, 1)
	k.stroke(false, p(6, 6))
	if m = k.tileMap(); m.At(0, p(6, 6)) != tilemap.Empty || m.At(0, p(6, 7)) != 11 || m.At(0, p(5, 7)) != 3 || m.At(0, p(7, 5)) != 9 {
		t.Error("erased:", m.At(0, p(6, 7)), m.At(0, p(5, 7)), m.At(0, p(7, 5)))
	}
	picture(t, k.s, "terrain")
	k.key(platform.KeyZ, true, 1)
	if m = k.tileMap(); m.At(0, p(6, 6)) != 6 {
		t.Error("not undone")
	}
	// The picker takes the terrain, and another brush leaves it alone.
	k.press("tiles/terrain", -1)
	k.key(platform.KeyI, false, 1)
	k.stroke(false, p(6, 6))
	if i, ok := k.s.tiles.brush(m); !ok || i != 0 {
		t.Error("picked no terrain")
	}
	k.press("tiles/layer/solid", 0)
	if m = k.tileMap(); !m.Layers[0].Solid {
		t.Error("not solid")
	}
	k.press("tiles/terrain/edit", 0)
	k.press("tiles/terrain/remove", 0)
	if m = k.tileMap(); len(m.Terrains) != 0 || k.s.tiles.terrain != 0 || m.At(0, p(6, 6)) != 6 {
		t.Error("removing the terrain changed the map")
	}
}

// TestTileGrids paints maps of diamonds and hexagons, from the inspector's
// switch to the picture.
func TestTileGrids(t *testing.T) {
	k := openTiles(t, tileProject(t))
	s := k.s
	k.key(platform.KeyM, true, 1)
	for _, g := range []grid.Grid{grid.Isometric, grid.Hexagonal} {
		k.press("tiles/settings", 0)
		k.press("tiles/grid", 1)
		k.press("tiles/palette", 0)
		if m := k.tileMap(); m.Grid != g {
			t.Fatalf("grid %d, want %d", m.Grid, g)
		}
		k.key(platform.KeyF, false, 1)
		k.press("tiles/tile/3", 0)
		p := tilemap.Point{X: 16, Y: 9}
		k.stroke(false, p)
		m := k.tileMap()
		if m.At(0, p) != 3 || m.Count(0) != 1 {
			t.Fatalf("grid %d: painted %d cells", g, m.Count(0))
		}
		s.mouse = image.Point{}
		s.paint(k.size)
		at, want := k.cell(p), rgba(tileColors[3])
		if got := s.layer.RGBAAt(at.X, at.Y); got != want {
			t.Errorf("grid %d: drawn %v, want %v", g, got, want)
		}
		for _, q := range m.Neighbours(nil, p) {
			if at := k.cell(q); s.layer.RGBAAt(at.X, at.Y) == want {
				t.Errorf("grid %d: the tile spills into %v", g, q)
			}
		}
		// The cursor follows the cell's sides.
		before := s.layer.RGBAAt(at.X, at.Y)
		s.tileHover(at)
		s.mouse = at
		s.paint(k.size)
		if s.layer.RGBAAt(at.X, at.Y) != before {
			t.Errorf("grid %d: the cursor fills the cell", g)
		}
		k.key(platform.KeyZ, true, 1)
	}
}

// A tileset that is added or painted while Studio runs shows without a
// restart, on the maps that are there and on new ones.
func TestTilesetsFollowTheProject(t *testing.T) {
	root := tileProject(t)
	k := openTiles(t, root)
	s := k.s
	k.key(platform.KeyM, true, 1)
	if m := k.tileMap(); !m.Sheet.Texture.IsZero() {
		t.Fatal("a project without images", m.Sheet)
	}
	// Outside assets nothing tells Studio; the next map looks for itself.
	id := writeTileset(t, root)
	k.key(platform.KeyM, true, 1)
	if m := k.tileMap(); m.Sheet.Texture != id {
		t.Fatal("the new image is not offered", m.Sheet)
	}
	k.key(platform.KeyF, false, 1)
	k.press("tiles/tile/0", 0)
	s.paint(k.size)
	if img := s.tileset(id).img; img.RGBAAt(2, 2) != sheetColors[0] {
		t.Fatal(img.RGBAAt(2, 2))
	}
	name := filepath.Join(root, "tiles.png")
	picture := func(c color.RGBA) {
		t.Helper()
		img := image.NewRGBA(image.Rect(0, 0, 20, 20))
		draw.Draw(img, img.Rect, image.NewUniform(c), image.Point{}, draw.Src)
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for i, c := range []color.RGBA{{5, 250, 30, 255}, {7, 8, 200, 255}} {
		picture(c)
		if i == 0 {
			s.assetsChanged() // the library saw it
		} else {
			k.press("tiles/settings", 0)
		}
		s.paint(k.size)
		if img := s.tileset(id).img; img.RGBAAt(2, 2) != c {
			t.Fatal("old pixels", i, img.RGBAAt(2, 2))
		}
	}
}

func TestEraseWithUnassignedTerrain(t *testing.T) {
	k := openTiles(t, tileProject(t))
	k.key(platform.KeyM, true, 1)
	k.key(platform.KeyF, false, 1)
	p := tilemap.Point{X: 4, Y: 4}
	k.press("tiles/tile/2", 0)
	k.stroke(false, p)
	k.press("tiles/terrain/new", 0)
	k.press("tiles/terrain/edit", 0) // Done without assigning any tiles.
	k.key(platform.KeyE, false, 1)
	k.stroke(false, p)
	if got := k.tileMap().At(0, p); got != tilemap.Empty {
		t.Fatalf("erase left tile %d (%s)", got, k.s.status)
	}
	k.key(platform.KeyZ, true, 1)
	if got := k.tileMap().At(0, p); got != 2 {
		t.Fatalf("undo restored tile %d, want 2", got)
	}
}

// The eye and the lock of the hierarchy hold for tile maps in the 2D view.
func TestTilesHiddenAndLocked(t *testing.T) {
	k := openTiles(t, tileProject(t))
	s := k.s
	k.key(platform.KeyM, true, 1)
	id := s.current().id
	k.key(platform.KeyF, false, 1)
	k.stroke(false, tilemap.Point{X: 5, Y: 5})
	at := k.cell(tilemap.Point{X: 5, Y: 5})
	tile := func() color.RGBA {
		s.paint(k.size)
		return s.layer.RGBAAt(at.X+3, at.Y+3)
	}
	shown := tile()
	pick := func() int { return s.pickFlat(s.viewRect(k.size), at) }

	s.lockObjects(id, true)
	k.stroke(false, tilemap.Point{X: 7, Y: 5})
	if n := k.tileMap().Count(0); n != 1 || !strings.Contains(s.status, "is locked") {
		t.Fatalf("a locked map took a stroke: %d tiles, %s", n, s.status)
	}
	if tile() != shown || pick() != -1 {
		t.Fatal("a locked map is not only out of reach of clicks")
	}
	s.lockObjects(id, false)
	if pick() == -1 {
		t.Fatal("an unlocked map cannot be picked")
	}

	s.hideObjects(id, true)
	k.stroke(false, tilemap.Point{X: 9, Y: 5})
	if n := k.tileMap().Count(0); n != 1 || !strings.Contains(s.status, "is hidden") {
		t.Fatalf("a hidden map took a stroke: %d tiles, %s", n, s.status)
	}
	if tile() == shown || pick() != -1 {
		t.Fatal("a hidden map is still there")
	}

	// A press on another object over the map reaches it.
	s.view.focus = vec{0, 0, 0}
	k.key(platform.KeyN, true, 1)
	piece := s.current().id
	s.refresh(id)
	n, _ := s.find(piece)
	s.paint(k.size)
	s.hit(k.at(origin(n)[0], origin(n)[1]), k.size, false)
	s.release()
	if s.current().id != piece {
		t.Fatal("the hidden map caught a press on an object", s.status)
	}
}

// Home shows a tile map whole, as F does.
func TestTilesFrameAll(t *testing.T) {
	k := openTiles(t, tileProject(t))
	s := k.s
	k.key(platform.KeyM, true, 1)
	k.key(platform.KeyF, false, 1)
	focus, distance := s.view.focus, s.view.distance
	s.view.focus, s.view.distance = vec{50, 50, 0}, 5
	k.key(platform.KeyHome, false, 1)
	if s.view.focus != focus || s.view.distance != distance {
		t.Fatalf("Home shows %v at %v, F %v at %v", s.view.distance, s.view.focus, distance, focus)
	}
	n := s.current().id
	k.key(platform.KeyN, true, 1)
	s.hideObjects(n, true)
	k.key(platform.KeyHome, false, 1)
	if s.view.distance != 4 {
		t.Fatal("Home makes room for a hidden map", s.view.distance)
	}
}

// Erasing needs no tile of the brush's terrain.
func TestTilesEraseWithAnEmptyTerrain(t *testing.T) {
	k := openTiles(t, tileProject(t))
	k.key(platform.KeyM, true, 1)
	k.key(platform.KeyF, false, 1)
	k.stroke(false, tilemap.Point{X: 5, Y: 5})
	k.press("tiles/terrain/new", 0)
	k.press("tiles/terrain/edit", 0)
	k.key(platform.KeyB, false, 1)
	k.stroke(false, tilemap.Point{X: 6, Y: 5})
	if n := k.tileMap().Count(0); n != 1 || !strings.Contains(k.s.status, "has no tiles yet") {
		t.Fatal("painted with a terrain without tiles", n, k.s.status)
	}
	k.key(platform.KeyE, false, 1)
	k.stroke(false, tilemap.Point{X: 5, Y: 5})
	if n := k.tileMap().Count(0); n != 0 {
		t.Fatal("the eraser left the tile", k.s.status)
	}
}
