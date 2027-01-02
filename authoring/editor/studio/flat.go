package studio

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"strconv"
	"strings"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/authoring/editor/design/tilemap"
	"github.com/trogonengine/trogon/authoring/editor/layout"
	"github.com/trogonengine/trogon/authoring/editor/panels/inspector"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/graphics/render/scene/scene2d"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// The 2D view shows the scene's XY plane from the side, through a
// scene2d camera, with X right and Y up. Colliders are tiles,
// triggers goals and a character body the player; see package map2d.
// The GPU pass and UI fallback share the same silhouettes and hit tests.
const keyFlat = platform.KeyV

// flatDirections are the arrow keys of the 2D view: X and Y.
var flatDirections = [2][2]platform.Key{{platform.KeyLeft, platform.KeyRight}, {platform.KeyDown, platform.KeyUp}}

// camera2D maps the plane to the overlay's points in vp. The view's
// distance is the height it shows, in metres, around its focus.
func (e *studio) camera2D(vp image.Rectangle) scene2d.Camera {
	s := float32(vp.Dy()) / e.view.distance
	return scene2d.Camera{Scale: s,
		OffsetX: float32(vp.Min.X+vp.Max.X)/2 - float32(e.view.focus[0]*s),
		OffsetY: float32(vp.Min.Y+vp.Max.Y)/2 + float32(e.view.focus[1]*s)}
}

// plane returns the point of the plane under pt.
func (e *studio) plane(vp image.Rectangle, pt image.Point) vec {
	c := e.camera2D(vp)
	return vec{(float32(pt.X) - c.OffsetX) / c.Scale, -(float32(pt.Y) - c.OffsetY) / c.Scale, 0}
}

// sprite returns the scene2d sprite of a node: scene2d's Y grows down.
func sprite(n node) scene2d.Sprite {
	b := n.box
	layer := [...]int32{map2d.Marker: 2, map2d.Solid: 0, map2d.Goal: 1, map2d.Player: 3, map2d.Unsupported: 2}[n.role]
	c := [...]uint32{map2d.Marker: 0x7f95b3, map2d.Solid: 0x656d75, map2d.Goal: theme.Good, map2d.Player: theme.Orange, map2d.Unsupported: theme.Danger}[n.role]
	if n.role == map2d.Marker && n.kind != authored {
		c = []uint32{theme.Bright, theme.Good, theme.Warn, theme.Danger}[n.kind]
	}
	if n.oneWay {
		c = 0x247f79
	}
	if n.dynamic {
		c = bodyColor
	}
	if n.tint != 0 {
		c = n.tint
	}
	if n.role == map2d.Marker && n.badge() != "" {
		c = 0x3d4752 // its icon stands out on it
	}
	if n.piece != nil && n.piece.Role == layout.Room {
		layer = -1 // a room's checkpoint lies under its walls and items
	}
	return scene2d.Sprite{Name: n.name, Rect: scene2d.Rect{X: b.MinX, Y: -b.MaxY, W: b.MaxX - b.MinX, H: b.MaxY - b.MinY},
		Layer: layer, Color: color.NRGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: 255}}
}

// flatScene has one sprite per node, in node order.
func (e *studio) flatScene(vp image.Rectangle) *scene2d.Scene {
	s := &scene2d.Scene{Camera: e.camera2D(vp)}
	for _, n := range e.nodes {
		s.Sprites = append(s.Sprites, sprite(n))
	}
	return s
}

// pickFlat returns the topmost node drawn under pt, or -1.
func (e *studio) pickFlat(vp image.Rectangle, pt image.Point) int {
	if !pt.In(vp) {
		return -1
	}
	s := e.flatScene(vp)
	order := s.Order()
	for k := len(order) - 1; k >= 0; k-- {
		i := order[k]
		rect := s.Sprites[i].Rect
		if e.nodes[i].guarded() || !pt.In(s.Camera.Pixels(rect)) {
			continue
		}
		shape := e.nodes[i].shape
		if shape == (map2d.Silhouette{}) {
			return i
		}
		projected := projectTile(s.Camera, rect, shape)
		x0, x1 := projected.span(pt.Y)
		if pt.X >= x0 && pt.X < x1 {
			return i
		}
	}
	return e.pickTileMap(e.plane(vp, pt))
}

func (e *studio) paintFlat(p painter) {
	vp := e.viewRect(p.size)
	if l := &e.mapLayer; l.pass != nil {
		l.panel, l.target, l.quads = p.px(vp), p.dst, l.quads[:0]
		p.dst = l
		defer func() { l.pass.Set(l.quads); l.target = nil }()
	}
	p.fill(vp, 0x1f2225)
	c := e.camera2D(vp)
	if e.options().Grid2D && !e.bare() {
		lo, hi := e.plane(vp, vp.Min), e.plane(vp, vp.Max)
		// Metre lines, every fifth one stronger, then the axes on top. Far out,
		// where metre lines would crowd, only the strong ones stay.
		shade := func(at float64) (uint32, bool) {
			if math.Mod(at, 5) == 0 {
				return 0x33383d, true
			}
			return 0x272b2f, c.Scale >= 9
		}
		for x := math.Ceil(float64(lo[0])); x <= float64(hi[0]); x++ {
			if col, ok := shade(x); ok {
				p.vline(c.Pixels(scene2d.Rect{X: float32(x)}).Min.X, vp.Min.Y, vp.Max.Y, col)
			}
		}
		for y := math.Ceil(float64(hi[1])); y <= float64(lo[1]); y++ {
			if col, ok := shade(y); ok {
				p.hline(vp.Min.X, vp.Max.X, c.Pixels(scene2d.Rect{Y: -float32(y)}).Min.Y, col)
			}
		}
	}
	if e.options().Axes2D && !e.bare() {
		origin := c.Pixels(scene2d.Rect{}).Min
		if origin.X >= vp.Min.X && origin.X < vp.Max.X {
			p.vline(origin.X, vp.Min.Y, vp.Max.Y, 0x4f7a4a)
		}
		if origin.Y >= vp.Min.Y && origin.Y < vp.Max.Y {
			p.hline(vp.Min.X, vp.Max.X, origin.Y, 0x8f4742)
		}
	}
	s := e.drawFlatScene(p, vp)
	e.paintFlatGuides(p, vp, c, s)
}

// drawFlatScene is shared by the editor and the game-only Play picture.
func (e *studio) drawFlatScene(p painter, vp image.Rectangle) *scene2d.Scene {
	e.paintTileMaps(p, vp)
	s := e.flatScene(vp)
	c := s.Camera
	for _, i := range s.Order() {
		if e.nodes[i].hidden {
			continue
		}
		q := s.Sprites[i]
		bounds := c.Pixels(q.Rect)
		r := bounds.Intersect(vp)
		if r.Empty() {
			continue
		}
		col := uint32(q.Color.R)<<16 | uint32(q.Color.G)<<8 | uint32(q.Color.B)
		if shape := e.nodes[i].shape; shape != (map2d.Silhouette{}) {
			projectTile(c, q.Rect, shape).paint(p, r, col)
			continue
		}
		p.fill(r, col)
		// A lit top edge separates tiles that touch.
		if r.Min.Y == bounds.Min.Y && r.Dy() > 6 {
			up := func(v uint8) uint32 { return uint32(v) + (255-uint32(v))/4 }
			p.hline(r.Min.X, r.Max.X, r.Min.Y, up(q.Color.R)<<16|up(q.Color.G)<<8|up(q.Color.B))
		}
	}
	return s
}

func (e *studio) paintFlatGuides(p painter, vp image.Rectangle, c scene2d.Camera, s *scene2d.Scene) {
	e.paintTileCursor(p, vp)
	if r := e.compare.run; r != nil && r.Done() {
		f := r.Frames[e.compare.at]
		marker := func(s map2d.Sample, radius int, col uint32) {
			if s.Ended {
				return
			}
			pos := s.Player.Position
			if s.Body.ID != (uuid.UUID{}) {
				pos = s.Body.Position
			}
			pt := c.Pixels(scene2d.Rect{X: pos[0], Y: -pos[1]}).Min
			outline(func(rect image.Rectangle, col uint32) { p.fill(rect.Intersect(vp), col) }, image.Rect(-radius, -radius, radius, radius).Add(pt), col, 2)
		}
		marker(f.Base, 8, theme.Jade)
		marker(f.Edited, 5, theme.Orange)
		return
	}
	if !e.options().Highlight {
		return
	}
	clipped := func(r image.Rectangle, col uint32) { p.fill(r.Intersect(vp), col) }
	for i, n := range e.nodes {
		if i != e.selected && e.marked(n.id) && !n.hidden {
			outline(clipped, c.Pixels(s.Sprites[i].Rect), 0x2f8f7a, 2)
		}
	}
	if !e.none() && !e.current().hidden {
		// A dark line inside the jade one keeps it visible on any colour.
		r := c.Pixels(s.Sprites[e.selected].Rect)
		outline(clipped, r.Inset(1), theme.Edge, 2)
		outline(clipped, r.Inset(-1), theme.Jade, 2)
		if n := e.current(); n.shape.Count >= 3 && e.play == nil {
			t := projectTile(c, s.Sprites[e.selected].Rect, n.shape)
			at := e.vertex.at(n.id, t.count)
			if d := e.drag; d != nil && d.vertex != nil && d.vertex.err != nil {
				d.vertex.paintError(t, at, vp, clipped)
			}
			for i := range t.count {
				pt := t.handle(i)
				x, y := pt.X, pt.Y
				radius, ink := 3, uint32(theme.Bright)
				if i == at {
					radius, ink = 5, theme.Orange
				}
				dot := image.Rect(x-radius, y-radius, x+radius+1, y+radius+1)
				clipped(dot.Inset(-1), theme.Edge)
				clipped(dot, ink)
			}
		}
	}
}

// frameMap fits every shown node in the 2D view of a viewport of size.
func (e *studio) frameMap(size image.Point) {
	found := false
	var b map2d.Box
	for i := range e.nodes {
		n := &e.nodes[i]
		if n.hidden {
			continue
		}
		box := n.box
		if n.tiles {
			if m, err := e.tileMap(n.id); err == nil {
				box = mapBox(*n, m)
			}
		}
		if !found {
			b, found = box, true
			continue
		}
		b.MinX, b.MinY = min(b.MinX, box.MinX), min(b.MinY, box.MinY)
		b.MaxX, b.MaxY = max(b.MaxX, box.MaxX), max(b.MaxY, box.MaxY)
	}
	if !found {
		e.view.focus, e.view.distance = vec{}, 8
		return
	}
	e.framePlane(b, size)
}

// framePlane fits a box of the plane in the 2D view of a viewport of size.
func (e *studio) framePlane(b map2d.Box, size image.Point) {
	vp := e.viewRect(size)
	e.view.focus = vec{(b.MinX + b.MaxX) / 2, (b.MinY + b.MaxY) / 2, 0}
	e.view.distance = min(1000, max(4, b.MaxY-b.MinY+2, (b.MaxX-b.MinX+2)*float32(vp.Dy())/float32(max(1, vp.Dx()))))
}

// mapBox is the room of n's map on the plane, whose Y points up.
func mapBox(n node, m *tilemap.Map) map2d.Box {
	o := origin(n)
	w, h := m.Bounds()
	return map2d.Box{MinX: o[0], MinY: o[1], MaxX: o[0] + w, MaxY: o[1] + h}
}

// layerSize is the overlay's size, or the default window's before the
// first paint.
func (e *studio) layerSize() image.Point {
	if e.size.X > 0 {
		return e.size
	}
	s := e.options()
	return e.displaySize(s.WindowWidth, s.WindowHeight, 1)
}

// addPiece spawns a tile, a goal or the player at the 2D view's focus, as
// one undo step. A map has one player.
func (e *studio) addPiece(role map2d.Role) (uuid.UUID, error) {
	occupied := map[mgl32.Vec2]bool{}
	for _, n := range e.nodes {
		if n.role == map2d.Player && role == map2d.Player {
			return n.id, errors.New("the map already has a player")
		}
		occupied[mgl32.Vec2{n.pose.Position[0], n.pose.Position[1]}] = true
	}
	p := vec{e.snap(e.view.focus[0]), e.snap(e.view.focus[1]), 0}
	for occupied[mgl32.Vec2{p[0], p[1]}] {
		p[0]++
	}
	name := e.freeName("Tile")
	var c world.SceneComponent
	switch role {
	case map2d.Player:
		name = "Player"
		c = world.SceneComponent{Name: "physics.character"}
	default:
		c = world.SceneComponent{Name: "physics.collider", Fields: []world.SceneField{
			{ID: 1, Value: core.UintValue(uint64(physics.ShapeBox))},
			{ID: 3, Value: core.Vec3Value([3]float32{.5, .5, .5})},
			{ID: 7, Value: core.BoolValue(role == map2d.Goal)},
		}}
		if role == map2d.Goal {
			name = "Goal"
		}
	}
	return e.scene.Document.Spawn("Add "+strings.ToLower(strings.Fields(name)[0]), []world.SceneComponent{
		{Name: "world.name", Fields: []world.SceneField{{ID: 1, Value: core.TextValue(core.MustText(name))}}},
		{Name: "world.transform", Fields: []world.SceneField{{ID: 1, Value: core.Vec3Value(p)}}},
		c,
	})
}

// fieldRow is one line of the 2D inspector: a component heading, or a
// lane of a field with its component's name.
type fieldRow struct {
	heading   string
	component string
	f         inspector.Field
}

// rows lists the selected entity's authored fields that the XY plane
// uses, from the inspector's own field list: X and Y lanes, scalars,
// flags and switches. Rotations, Z lanes, names and references stay in
// the 3D inspector.
func (e *studio) rows() []fieldRow {
	if e.none() {
		return nil
	}
	st := e.store()
	n := e.current()
	var bodyRows, out []fieldRow
	last := core.ComponentID(0)
	for _, f := range inspector.Common(st, []uuid.UUID{n.id}) {
		// The 3D view has steppers for a terrain only. Its layer is flags,
		// which a step up or down means nothing to.
		if !e.flat && (f.Component != terrain.TerrainComponentID || f.Schema.Flags != "") {
			continue
		}
		switch f.Schema.Kind {
		case core.KindQuat, core.KindText, core.KindUUID, core.KindArray:
			continue
		}
		if f.Lane < 0 || f.Lane > 1 {
			continue
		}
		ct, _ := st.Types().ByID(f.Component)
		if f.Component == map2d.MovementComponentID || f.Component == map2d.PlatformComponentID || f.Component == map2d.PolygonComponentID || f.Component == map2d.ProjectionComponentID {
			continue // These have dedicated controls above the field list.
		}
		if n.shape.Count >= 3 && f.Component == physics.ColliderComponentID {
			switch f.Schema.Name {
			case "shape", "half_extents", "radius", "height":
				continue // The vertex list owns the shape while enabled.
			}
		}
		if f.Component == map2d.BodyComponentID {
			// Initial conditions belong to the authored body. Promote them
			// above Transform and Collider as soon as it is switched on.
			if n.dynamic && e.play == nil && f.Schema.Name != "dynamic" {
				if len(bodyRows) == 0 {
					bodyRows = append(bodyRows, fieldRow{heading: ct.Name()})
				}
				bodyRows = append(bodyRows, fieldRow{component: ct.Name(), f: f})
			}
			continue
		}
		if n.dynamic && f.Component == physics.ColliderComponentID && (f.Schema.Name == "motion" || f.Schema.Name == "trigger") {
			continue // A dynamic body must remain solid and non-kinematic.
		}
		if !e.counts(ct, &f.Schema) {
			continue
		}
		if f.Component != last {
			out = append(out, fieldRow{heading: ct.Name()})
			last = f.Component
		}
		out = append(out, fieldRow{component: ct.Name(), f: f})
	}
	if len(bodyRows) > 0 {
		return append(bodyRows, out...)
	}
	return out
}

// name is the row's field and lane, such as half_extents.x.
func (r fieldRow) name() string {
	if r.f.Schema.Kind == core.KindVec2 || r.f.Schema.Kind == core.KindVec3 || r.f.Schema.Kind == core.KindVec4 {
		return r.f.Schema.Name + "." + string("xyzw"[r.f.Lane])
	}
	return r.f.Schema.Name
}

// value is the row's value as the inspector shows it, with enum names.
func (r fieldRow) value() string {
	f := r.f
	switch {
	case f.Schema.Kind == core.KindBool && f.Value == "true":
		return "on"
	case f.Schema.Kind == core.KindBool:
		return "off"
	case f.Schema.Enum != "":
		names := strings.Split(f.Schema.Enum, "|")
		var i int
		if _, err := fmt.Sscan(f.Value, &i); err == nil && i < len(names) {
			return names[i]
		}
	}
	return f.Value
}

// step is a row's -/+ increment: the grid for lengths.
func (e *studio) step(f inspector.Field) float64 {
	if f.Component == map2d.BodyComponentID {
		switch f.Schema.Name {
		case "mass":
			return 1
		case "velocity_x", "velocity_y", "angular_velocity":
			return .25
		}
	}
	switch {
	case f.Schema.Kind == core.KindInt || f.Schema.Kind == core.KindUint:
		return 1
	case f.Schema.Unit == "m":
		return float64(e.stepSize())
	}
	return .05
}

// nudge changes one field lane of entity id by one step in direction
// dir, through the inspector's own parser and bounds. It is one undo
// step, or during Play a change to the running copy only.
func (e *studio) nudge(id uuid.UUID, r fieldRow, dir int) error {
	f := r.f
	st := e.store()
	obj, ok := st.Lookup(id)
	if !ok {
		return errors.New("missing entity")
	}
	ct, _ := st.Types().ByID(f.Component)
	c := st.Get(obj, f.Component)
	old, _ := ct.GetField(c, f.Schema.ID)
	v, own, err := old, false, error(nil)
	if t, ok := c.(*terrain.Terrain); ok {
		v, own, err = landStep(t, f, old, dir)
	}
	switch {
	case own:
	case f.Schema.Kind == core.KindBool:
		v, err = f.Replace(old, fmt.Sprint(dir > 0))
	default:
		v, err = f.Offset(old, float64(dir)*e.step(f))
	}
	if err != nil || v == old {
		return err
	}
	return e.setRow(id, r, v)
}

// setRow stores a value of the 2D inspector, stepped or typed.
func (e *studio) setRow(id uuid.UUID, r fieldRow, v core.Value) error {
	f := r.f
	if n, _ := e.find(id); n.locked && f.Component == world.TransformComponentID {
		return fmt.Errorf("%s is locked", n.name)
	}
	st := e.store()
	obj, ok := st.Lookup(id)
	if !ok {
		return errors.New("missing entity")
	}
	ct, _ := st.Types().ByID(f.Component)
	c := st.Get(obj, f.Component)
	if f.Component == map2d.BodyComponentID {
		if e.play != nil || e.conflict != nil || e.layout != nil {
			return errors.New("stop Play and select an authored tile to edit its body")
		}
		body := map2d.GetBody(st, obj)
		if err := ct.SetField(&body, f.Schema.ID, v); err != nil {
			return err
		}
		return map2d.SetBody(e.scene.Document, id, body)
	}
	if f.Component == physics.ColliderComponentID && f.Schema.Name == "shape" && v.Uint() == uint64(physics.ShapeMesh) && map2d.GetBody(st, obj).Dynamic {
		return errors.New("turn off Dynamic body before choosing a mesh collider")
	}
	if e.play != nil {
		if err := ct.SetField(c, f.Schema.ID, v); err != nil {
			return err
		}
		e.notePlay(id, f.Component, f.Schema.ID)
		st.Touch()
		return nil
	}
	return e.scene.Document.Edit("Set "+r.name(), core.SetField(id, f.Component, f.Schema.ID, v))
}

// paintFields draws the 2D inspector from y down to bottom, a page at a
// time: PgUp and PgDn scroll it.
func (e *studio) paintFields(p painter, dock image.Rectangle, y, bottom int) {
	if e.flat && e.play != nil && e.route != nil && e.current().dynamic {
		e.paintLiveBody(p, dock, y, e.current())
		return
	}
	if n := e.current(); e.flat && e.play == nil && e.layout == nil && e.conflict == nil && (n.role == map2d.Solid || n.role == map2d.Goal || n.role == map2d.Unsupported) {
		// A malformed polygon can still be reset from its box.
		y = e.paintPolygon(p, dock, y, n)
	}
	rows := e.rows()
	const step = ctlH + 6
	fits := max(1, (bottom-y)/step)
	e.fieldPage = fits
	e.fieldTop = max(0, min(e.fieldTop, len(rows)-fits))
	x0, x1 := dock.Min.X+pad, dock.Max.X-pad
	split := x0 + (x1-x0)*42/100
	top := y
	id := e.current().id
	for _, r := range rows[e.fieldTop:min(len(rows), e.fieldTop+fits)] {
		if r.heading != "" {
			p.hline(dock.Min.X, dock.Max.X, y, theme.Seam)
			p.heading(dock, y+6, partName(r.heading), partOwner(r.heading))
			y += step
			continue
		}
		p.text(image.Rect(x0, y, split-6, y+ctlH), r.label(), theme.Small, theme.Quiet, false)
		var pair [2]button
		for i, dir := range []int{-1, 1} {
			pair[i] = button{field: r.component + "/" + r.name(), step: dir, do: func() {
				err := e.nudge(id, r, dir)
				e.status = fmt.Sprintf("Set %s    /    %s", r.name(), r.component)
				if err != nil {
					e.fail(err)
				}
				e.refresh(id)
				e.remember()
			}}
		}
		e.paintRow(p, image.Rect(split, y, x1, y+ctlH), id, r, &pair)
		y += step
	}
	p.scroll(dock.Max.X, top, bottom, e.fieldTop, fits, len(rows))
}

// tidy shortens a long fraction for display. The stored value is exact.
func tidy(s string) string {
	if _, frac, ok := strings.Cut(s, "."); !ok || len(frac) <= 3 {
		return s
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return s
	}
	return strconv.FormatFloat(math.Round(v*1000)/1000, 'f', -1, 64)
}

func (e *studio) paintPlatform(p painter, dock image.Rectangle, y int, n node) int {
	r := image.Rect(dock.Min.X+pad, y, dock.Max.X-pad, y+34)
	const label = "One-way platform"
	p.text(image.Rect(r.Min.X, y, r.Max.X-48, r.Max.Y), label, theme.Small, theme.Bright, true)
	p.switchControl(r, button{name: label, selected: n.oneWay, disabled: n.dynamic, field: "platform/one_way", do: func() {
		if e.play != nil || e.conflict != nil || !e.flat || e.layout != nil || e.current().id != n.id {
			return
		}
		if err := map2d.SetOneWay(e.scene.Document, n.id, !n.oneWay); err != nil {
			e.fail(err)
			return
		}
		e.status = "Solid tile"
		if !n.oneWay {
			e.status = "One-way platform    /    Down to drop while recording"
		}
		e.refresh(n.id)
		e.remember()
	}})
	return r.Max.Y + 4
}
