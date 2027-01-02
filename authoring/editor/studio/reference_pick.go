package studio

import (
	"context"
	"errors"
	"image"
	"os"
	"slices"
	"strings"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// pointing waits for a click that says what a value of the inspector becomes:
// an object, or for a colour a spot of the view.
type pointing struct {
	scene *project.Scene
	play  *project.Preview
	ids   []uuid.UUID // whose value it is
	key   partKey
	f     core.FieldSchema
	name  string

	// Of a colour: the pixel that was clicked, and how often it was drawn.
	colour bool
	pixel  image.Point
	asked  bool
	read   bool // the answer is on its way
	tries  int
}

// points returns what waits for a click, unless something else happened to
// its objects.
func (e *studio) points() *pointing {
	t := e.asking
	if t != nil && (t.scene != e.scene || t.play != e.play || !slices.Equal(t.ids, e.subjects()) || e.partsBlocked() != nil || e.logicCanvas()) {
		e.asking, t = nil, nil
	}
	return t
}

func (e *studio) beginPointing(name string, key partKey, f *core.FieldSchema) {
	if t := e.points(); t != nil && t.key == key {
		e.stopPointing("")
		return
	}
	if _, err := e.newPartEdit(key); err != nil {
		e.fail(err)
		e.painted = image.Point{}
		return
	}
	e.leaveControls()
	e.asking = &pointing{scene: e.scene, play: e.play, ids: e.subjects(), key: key, f: *f, name: name, colour: f.Colour}
	switch {
	case f.Colour:
		e.status = "Click a colour in the view    /    Esc cancels"
	case f.Reference == "entity":
		e.status = "Click an object for " + strings.ToLower(name) + ", in the view or in the hierarchy    /    Esc cancels"
	default:
		e.status = "Click an object to take its " + strings.ToLower(name) + "    /    Esc cancels"
	}
	e.painted = image.Point{}
}

func (e *studio) stopPointing(status string) {
	e.asking, e.status = nil, status
	e.painted = image.Point{}
}

func (e *studio) pointKey(key platform.Key) bool {
	if e.points() == nil || key != platform.KeyEscape {
		return false
	}
	e.stopPointing("Cancelled")
	return true
}

// pointNode takes the clicked object, or -1 for a click beside all of them,
// and reports whether something waited for it.
func (e *studio) pointNode(i int) bool {
	t := e.points()
	if t == nil || t.colour {
		return false
	}
	var err error
	var id uuid.UUID
	if i < 0 {
		err = errors.New("nothing is there: click an object, or press Esc")
	} else {
		switch n := e.nodes[i]; {
		case t.f.Reference == "entity" && n.key != "":
			err = errors.New("the graph places this object: choose one of the scene")
		case t.f.Reference == "entity" && slices.Contains(t.ids, n.id):
			err = errors.New("an object cannot point to itself: click another one")
		case t.f.Reference == "entity":
			id = n.id
		case n.mesh.Mesh == (uuid.UUID{}):
			err = errors.New("this object draws nothing: click one with a mesh")
		case t.f.Reference == "asset:mesh":
			id = n.mesh.Mesh
		default: // none is the material of the model
			id = n.mesh.Material
		}
	}
	if err != nil {
		e.fail(err) // and go on waiting
		e.painted = image.Point{}
		return true
	}
	e.stopPointing("")
	e.setPart(t.key, "", func(core.Value) (core.Value, error) { return core.UUIDValue(id), nil })
	return true
}

// pointColour takes a click in the view for a colour.
func (e *studio) pointColour(pixel image.Point) bool {
	t := e.points()
	if t == nil || !t.colour {
		return false
	}
	if !t.asked {
		t.pixel, t.asked, t.tries = pixel, true, 0
	}
	return true
}

// colourDue asks for frames until the colour that was clicked is read.
func (e *studio) colourDue() bool { return e.asking != nil && e.asking.asked && !e.asking.read }

// readColour draws the view once more without the grid and reads the pixel
// that was clicked. It runs before the view itself is drawn.
func (e *studio) readColour(a *core.App, r *render.Renderer, pk *gfx.Packets, out image.Point) {
	t := e.asking
	if t == nil || !t.asked || t.read {
		return
	}
	// The scene changes at a safe point, not while a frame is drawn.
	done := func(fn func()) {
		t.read = true
		if err := a.Post(func() {
			if e.asking == t {
				fn()
			}
		}); err != nil {
			e.log.Warn("studio: a colour was lost", "err", err)
		}
	}
	src, ok := pk.Front()
	if r == nil || !ok || src == nil || len(src.Views) != 1 {
		done(func() { e.stopPointing("Cancelled") })
		return
	}
	panel := e.panel(out.X, out.Y)
	at := t.pixel.Sub(panel.Min)
	p, v := *src, src.Views[0]
	size := image.Pt(int(v.Width), int(v.Height))
	if !at.In(image.Rectangle{Max: size}) {
		done(func() { e.stopPointing("Cancelled") })
		return
	}
	v.Target, v.X, v.Y = gfx.TargetOffscreen, 0, 0
	p.Views = []gfx.View{v}
	p.Instances = slices.DeleteFunc(slices.Clone(src.Instances), func(it gfx.Instance) bool { return e.view.gridIDs[it.Entity] })
	img := image.NewRGBA(image.Rectangle{Max: size})
	err := r.Render(&p)
	if err == nil {
		s := r.Settled(0)
		if t.tries++; (s.Incomplete || s.PendingPipelines > 0) && t.tries < shotTries {
			return // the next frame tries again, see colourDue
		}
		err = r.ReadView(0, img.Pix)
	}
	if err != nil {
		done(func() {
			e.stopPointing("")
			e.fail(err)
		})
		return
	}
	o := img.PixOffset(at.X, at.Y)
	done(func() { e.takeColour([3]uint8(img.Pix[o : o+3])) })
}

// takeColour gives the colour on the screen to the value that waits for it.
func (e *studio) takeColour(c [3]uint8) {
	t := e.points()
	if t == nil {
		return
	}
	e.stopPointing("")
	rgb := [3]float32{toLinear(float64(c[0]) / 255), toLinear(float64(c[1]) / 255), toLinear(float64(c[2]) / 255)}
	e.setPart(t.key, "", func(old core.Value) (core.Value, error) { return withRGB(&t.f, old, rgb), nil })
	e.usedColour(rgb, false)
}

// referenceButtons draws the small buttons after a reference and returns the
// room that is left for its name.
func (e *studio) referenceButtons(p painter, r image.Rectangle, name, field string, f *core.FieldSchema, key partKey, now uuid.UUID, change bool) image.Rectangle {
	const w = 22
	button1 := func(icon string, on bool, b button) {
		at := image.Rect(r.Max.X-w, r.Min.Y+3, r.Max.X, r.Max.Y-3)
		if on {
			p.box(at, 4, theme.Selected, theme.Selected)
		}
		p.iconButton(at, icon, 12, b)
		r.Max.X -= w
	}
	if f.Reference == "entity" {
		if n, ok := e.find(now); ok {
			label := strings.TrimLeft(n.name, "~*! ")
			button1("chevron-right", false, button{name: "Go to " + label, field: field + "/open", tip: "Go to " + label + "\nSelects the object that this points to.", do: func() { e.openObject(now) }})
		}
	}
	if !change || f.Reference != "entity" && f.Reference != "asset:mesh" && f.Reference != "asset:material" {
		return r
	}
	t := e.points()
	on := t != nil && t.key == key
	tip := "Then click an object in the view or in the hierarchy."
	if f.Reference != "entity" {
		tip = "Takes it from the object that you click next, in the view or in the hierarchy."
	}
	button1("select-tool", on, button{name: "Point at " + strings.ToLower(name), field: field + "/point", selected: on, tip: "Point at it\n" + tip, do: func() { e.beginPointing(name, key, f) }})
	r.Max.X -= 2
	return r
}

// openObject selects the object that a reference points to.
func (e *studio) openObject(id uuid.UUID) {
	at := e.at(id)
	if at < 0 {
		e.fail(errors.New("this object is gone"))
		return
	}
	e.parts.lock = inspectorLock{}
	e.pick(at, false)
	e.tree.reveal = true
	e.status = "Selected " + strings.TrimLeft(e.nodes[at].name, "~*! ")
	e.remember()
	e.redraw()
}

// listThumbs are the pictures of the files in a list of meshes or materials,
// while no assets panel is there to draw them.
func (e *studio) listThumbs() *assetPanel {
	if e.assetsShown() && e.assetPanel.index != nil {
		return e.assetPanel
	}
	return e.parts.pictures
}

// readPictures looks at the files again, since a texture may have changed
// since the last list.
func (e *studio) readPictures() {
	if e.library == nil || e.library.group == nil {
		return
	}
	if e.parts.pictures == nil {
		e.parts.pictures = &assetPanel{thumbs: map[string]*assetThumb{}}
	}
	ui := e.parts.pictures
	if ui.done != nil {
		return
	}
	done := make(chan assetResult, 1)
	dir, lib := e.root, e.library
	if err := lib.group.Go("pictures", func(ctx context.Context) error {
		var res assetResult
		defer func() { done <- res }()
		lib.importMu.Lock()
		defer lib.importMu.Unlock()
		root, err := os.OpenRoot(dir)
		if err != nil {
			res.err = err
			return nil
		}
		defer root.Close()
		res.index, res.err = browser.Inspect(ctx, root)
		return nil
	}); err == nil {
		ui.done = done
	}
}

func (e *studio) pollPictures() {
	ui := e.parts.pictures
	if ui == nil {
		return
	}
	select {
	case res := <-ui.done:
		ui.done = nil
		if res.err != nil {
			e.note(res.err)
			break
		}
		ui.index = res.index
		ui.gen++
		for _, t := range ui.thumbs {
			t.stale, t.none = true, false
		}
		e.painted = image.Point{}
	default:
	}
	e.pollThumbs(ui)
}

// shapePicture draws one of the built-in meshes the first time it shows.
func (e *studio) shapePicture(mesh uuid.UUID) *image.RGBA {
	if img, ok := e.parts.shapes[mesh]; ok {
		return img
	}
	var img *image.RGBA
	for _, data := range shapes.Assets() {
		id, m, err := assets.DecodeMesh(data, assets.DefaultLimits())
		if err == nil && id.UUID() == mesh {
			img, _ = browser.MeshPicture(context.Background(), m, mgl32.Vec3{.6, .6, .6})
		}
	}
	if e.parts.shapes == nil {
		e.parts.shapes = map[uuid.UUID]*image.RGBA{}
	}
	e.parts.shapes[mesh] = img
	return img
}

// paintListPicture draws the picture of a row and reports whether it has one.
func (e *studio) paintListPicture(p painter, r image.Rectangle, it listItem) bool {
	if it.shape != (uuid.UUID{}) {
		if img := e.shapePicture(it.shape); img != nil {
			p.box(r, 3, theme.Edge, theme.Edge)
			p.picture(r, scaleImage(img, p.px(r).Size()))
			return true
		}
	}
	ui := e.listThumbs()
	if it.file == "" || ui == nil {
		return false
	}
	e.paintThumbOf(p, r, ui, it.file)
	return true
}

// usedColour puts a colour first among the last ones. again replaces the
// first, for a colour that is still being chosen.
func (e *studio) usedColour(rgb [3]float32, again bool) {
	l := e.parts.colours
	if again && len(l) > 0 {
		l = l[1:]
	}
	l = slices.DeleteFunc(slices.Clone(l), func(c [3]float32) bool { return hexOf(c[0], c[1], c[2]) == hexOf(rgb[0], rgb[1], rgb[2]) })
	l = slices.Insert(l, 0, rgb)
	e.parts.colours = l[:min(len(l), recentColours)]
}

const recentColours = 8

// paintRecent draws the last colours and the button that takes one from the
// view.
func (c *colourBox) paintRecent(e *studio, p painter, r image.Rectangle) {
	const w = 22
	at := image.Rect(r.Max.X-w, r.Min.Y, r.Max.X, r.Min.Y+w)
	var off error
	switch {
	case e.flat:
		off = errors.New("the 2D view shows no lit colours: go to the 3D view first")
	case e.gpu == nil:
		off = errors.New("this needs the graphics card")
	}
	p.iconButton(at, "select-tool", 13, button{name: "Take a colour from the view", field: "menu/colour/view", tip: "Take a colour from the view\nThen click the spot that has it.", disabled: off != nil, unavailable: off,
		do: func() {
			e.closeMenu()
			e.beginPointing("Colour", c.of, &c.f)
		}})
	if len(e.parts.colours) == 0 {
		p.text(image.Rect(r.Min.X, r.Min.Y, at.Min.X-4, r.Min.Y+w), "Your last colours show here", theme.Caption, theme.Quiet, false)
		return
	}
	for i, rgb := range e.parts.colours {
		cell := image.Rect(r.Min.X+i*(w+3), r.Min.Y, r.Min.X+i*(w+3)+w, r.Min.Y+w)
		text := hexOf(rgb[0], rgb[1], rgb[2])
		p.box(cell, 4, shownRGB(rgb[0], rgb[1], rgb[2]), theme.Bevel)
		p.register(cell, button{name: "Use " + text, field: "menu/colour/recent/" + text, do: func() {
			c.typed = false
			e.setPart(c.of, "", func(old core.Value) (core.Value, error) { return withRGB(&c.f, old, rgb), nil })
		}})
	}
}

// remember keeps the colour that shows among the last ones once it is not
// the one the picker opened with.
func (c *colourBox) remember(e *studio, v core.Value) {
	if e.drag != nil || c.typed {
		return
	}
	col := colourOf(v)
	s := strength(col[0], col[1], col[2])
	rgb := [3]float32{col[0] / s, col[1] / s, col[2] / s}
	hex := hexOf(rgb[0], rgb[1], rgb[2])
	if c.first == "" {
		c.first, c.kept = hex, hex
	}
	if hex != c.kept {
		e.usedColour(rgb, c.kept != c.first)
		c.kept = hex
	}
}

// noteOf is the note of an object, for the people who build the scene.
func (e *studio) noteOf(id uuid.UUID) string {
	st := e.store()
	if obj, ok := st.Lookup(id); ok {
		if n, ok := st.Get(obj, noteComponentID).(*Note); ok {
			return n.Text.String()
		}
	}
	return ""
}

// noteRow shows the note at the end of the inspector.
func (e *studio) noteRows(dock image.Rectangle) []partRow {
	ids := e.subjects()
	if _, ok := e.store().Types().ByID(noteComponentID); !ok || len(ids) != 1 {
		return nil
	}
	text := e.noteOf(ids[0])
	g := e.componentGesture()
	typing := g != nil && g.field == noteField
	fixed := e.partsFixed()
	if fixed != nil && text == "" {
		return nil // nothing to read, and nobody can write here now
	}
	lines := 1
	return []partRow{
		{30, func(p painter, r image.Rectangle) {
			p.hline(r.Min.X, r.Max.X, r.Min.Y+3, theme.Seam)
			at := image.Rect(r.Min.X+pad, r.Min.Y+7, r.Max.X-pad, r.Max.Y)
			p.text(at, "Note", theme.Body, theme.Bright, true)
			p.tip(at, "Note\nFor the people who build the scene. It is saved with the scene, and the game never loads it.")
		}},
		{noteHeight(text, typing), func(p painter, r image.Rectangle) {
			box := image.Rect(r.Min.X+pad, r.Min.Y+2, r.Max.X-pad, r.Max.Y-4)
			in := p.well(box, typing)
			b := button{name: "Note", role: "textbox", field: "object/note", value: text, editing: typing, tip: "Click to write a note about this object.", disabled: fixed != nil, unavailable: fixed, do: e.beginNote}
			switch {
			case typing:
				b.value = g.line.shown()
				p.line(in, &g.line)
			case text == "":
				p.text(in, "Write a note", theme.Small, theme.Quiet, false)
			default:
				y := box.Min.Y + 6
				all := p.wrap(text, in.Dx())
				lines = (box.Dy() - 10) / noteLine
				for i, l := range all[:min(len(all), lines)] {
					if i == lines-1 && len(all) > lines {
						l += "…"
					}
					p.text(image.Rect(in.Min.X, y, in.Max.X, y+noteLine), l, theme.Small, theme.Bright, false)
					y += noteLine
				}
				b.tip = "Note\n" + text
			}
			p.register(box, b)
		}},
	}
}

const (
	noteLine = 17
	noteMax  = 500
)

// noteHeight leaves room for the lines of a note, up to six. The panel is at
// least 30 letters wide.
func noteHeight(text string, typing bool) int {
	if typing || len(text) == 0 {
		return ctlH + 6
	}
	lines := min(6, (len([]rune(text))+29)/30)
	return max(ctlH, 10+lines*noteLine) + 6
}

func (e *studio) beginNote() {
	if e.drag != nil {
		return
	}
	if err := e.partsFixed(); err != nil {
		e.fail(err)
		e.painted = image.Point{}
		return
	}
	g := &fieldGesture{scene: e.scene, play: e.play, ids: e.subjects(), revision: e.scene.Document.Revision(), field: noteField, size: e.size, out: e.lastOutput}
	e.leaveControls()
	e.drag = &drag{id: g.ids[0], field: g}
	e.startTyping(g)
}

// setNote stores a note, or takes an empty one away, as one undo step.
func (e *studio) setNote(text string) {
	text = strings.TrimSpace(text)
	if text == e.noteOf(e.subject().id) {
		e.partsDone("Note", nil)
		return
	}
	v, err := core.NewText(text)
	if err != nil {
		e.partsDone("Note", err)
		return
	}
	label := "Write note"
	if text == "" {
		label = "Remove note"
	}
	e.changeParts(label, func(w entityEdit) error {
		if text == "" {
			w.drop(noteName)
			return nil
		}
		w.put(world.SceneComponent{Name: noteName, Fields: []world.SceneField{{ID: 1, Value: core.TextValue(v)}}})
		return nil
	})
}
