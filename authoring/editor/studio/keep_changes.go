package studio

import (
	"errors"
	"fmt"
	"image"
	"math"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/panels/inspector"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// playChange is one difference between the scene and its running copy.
type playChange struct {
	group       string
	label, note string
	on          bool
	off         string // why it cannot be kept

	field           *core.Command
	was             core.Value // what the scene had
	spawned         uuid.UUID
	removed         uuid.UUID
	removedRevision uint64      // from the authored world when Play stopped
	needs           []uuid.UUID // new objects that it names, such as a parent
}

// playResult is what the last Play changed. Nothing of it reaches the scene
// before the user says so.
type playResult struct {
	scene *project.Scene
	world *core.World // holds the new objects; nil without any
	list  []playChange
	yours int // how many the user made
}

const (
	groupYours   = "You changed"
	groupGame    = "The game changed"
	groupNew     = "New objects"
	groupRemoved = "Removed objects"

	maxKept = 2000 // that the user did not make
)

// notePlay remembers what the user, and not the game, changed in the copy.
func (s *session) notePlay(id uuid.UUID, c core.ComponentID, f core.FieldID) {
	if s.byHand == nil {
		s.byHand = map[core.FieldRef]bool{}
	}
	s.byHand[core.FieldRef{Entity: id, Component: c, Field: f}] = true
}

// comparePlay lists what is different in the running copy. Call it before
// the copy goes.
func (e *studio) comparePlay() *playResult {
	if e.play == nil || e.char.on || e.program != nil || e.scene == nil {
		return nil
	}
	doc := e.scene.Document
	was, ok := world.StoreOf(doc.World())
	if !ok {
		return nil
	}
	now := e.play.Store()
	res := &playResult{scene: e.scene}
	var yours, games, fresh, gone []playChange
	for i := range was.Len() {
		full := len(games)+len(gone) >= maxKept
		if full && len(yours) == len(e.byHand) {
			break
		}
		obj := was.At(i)
		id := was.ID(obj)
		name := storeName(was, obj)
		copied, ok := now.Lookup(id)
		if !ok {
			if full {
				continue
			}
			c := playChange{group: groupRemoved, label: name, removed: id, removedRevision: was.Revision(obj)}
			switch n, _ := e.find(id); {
			case n.locked:
				c.off = "It is locked"
			case doc.IsInstance(id):
				c.off = "It belongs to a prefab"
			}
			gone = append(gone, c)
			continue
		}
		for k := range was.Types().Len() {
			ct := was.Types().At(k)
			if !was.Has(obj, ct.ID()) || !now.Has(copied, ct.ID()) || ct.ID() == world.EditorInfoComponentID {
				continue
			}
			for _, f := range ct.Schema().Fields {
				if f.Class != core.Authored || f.Kind == core.KindArray {
					continue
				}
				mine := e.byHand[core.FieldRef{Entity: id, Component: ct.ID(), Field: f.ID}]
				if full && !mine {
					continue
				}
				a, ok1 := ct.GetField(was.Get(obj, ct.ID()), f.ID)
				b, ok2 := ct.GetField(now.Get(copied, ct.ID()), f.ID)
				if !ok1 || !ok2 || sameValue(a, b) {
					continue
				}
				cmd := core.SetField(id, ct.ID(), f.ID, b)
				c := playChange{group: groupGame, label: name + "    " + fieldTitle(ct, f), note: shortValue(f, a) + "  →  " + shortValue(f, b), field: &cmd, was: a, needs: document.PlayTargets(was, now, f, b)}
				if err := doc.CanKeep(cmd.Field, b); err != nil {
					c.off = sentence(err)
				}
				if mine {
					c.group, c.on = groupYours, c.off == ""
					yours = append(yours, c)
				} else {
					games = append(games, c)
				}
			}
		}
	}
	for i := range now.Len() {
		if len(fresh) >= maxKept {
			break
		}
		obj := now.At(i)
		id := now.ID(obj)
		if _, ok := was.Lookup(id); ok {
			continue
		}
		c := playChange{group: groupNew, label: storeName(now, obj), spawned: id}
		for k := range now.Types().Len() {
			ct := now.Types().At(k)
			part := now.Get(obj, ct.ID())
			if part == nil {
				continue
			}
			for _, f := range ct.Schema().Fields {
				if v, ok := ct.GetField(part, f.ID); ok && f.Class == core.Authored {
					c.needs = append(c.needs, document.PlayTargets(was, now, f, v)...)
				}
			}
		}
		fresh = append(fresh, c)
	}
	res.yours = len(yours)
	res.list = append(append(append(yours, games...), fresh...), gone...)
	if len(res.list) == 0 {
		return nil
	}
	if len(fresh) > 0 {
		// The copy goes away with Stop, the new objects must not.
		app := doc.World().App()
		w, err := app.CreateWorld(core.WorldConfig{Name: "kept:" + e.scene.GUID.String(), Mode: core.WorldPlay})
		if err == nil {
			dst, _ := world.StoreOf(w)
			if _, err = world.Clone(dst, now, core.SnapshotPersist, nil); err != nil {
				_ = app.DestroyWorld(w)
			} else {
				res.world = w
			}
		}
		for i := range res.list {
			if c := &res.list[i]; err != nil && (c.group == groupNew || len(c.needs) > 0) {
				c.on, c.off = false, sentence(err)
			}
		}
		for i := range res.yours {
			res.choose(i, res.list[i].on)
		}
	}
	return res
}

// dropKept forgets the last Play.
func (e *studio) dropKept() {
	if r := e.kept; r != nil {
		if r.world != nil {
			_ = r.world.App().DestroyWorld(r.world)
		}
		e.kept = nil
	}
}

// paintKeep offers the changes in the status bar after a Play that stopped,
// and returns where the bar goes on. What the user changed waits there for
// an answer; what only the game changed goes with the message about Stop.
func (e *studio) paintKeep(p painter, x, y int) int {
	r := e.kept
	if r == nil || e.canKeepChanges() != nil || e.viewIndex() >= 2 || e.conflict != nil || r.yours == 0 && !strings.HasPrefix(e.status, "Stopped") {
		return x
	}
	label := "Review what Play changed"
	if r.yours > 0 {
		label = "Keep " + plural(r.yours, "change") + " from Play?"
	}
	b := image.Rect(x+12, y+4, x+12+p.width(label, theme.Small, true)+20, y+footH-4)
	tint := uint32(theme.Seam)
	if r.yours > 0 {
		tint = theme.Orange
	}
	p.box(b, 5, theme.Raised, tint)
	p.put(b, label, theme.Small, theme.Bright, true, alignMid)
	p.register(b, button{name: label, field: "play/keep", do: e.changesSheet})
	return b.Max.X
}

// recheck turns off stale rows. If the selection changed, ask the user
// to review it again before committing any of the remaining rows.
func (e *studio) recheck() (changed bool) {
	st, _ := world.StoreOf(e.scene.Document.World())
	for i := range e.kept.list {
		c := &e.kept.list[i]
		if c.off != "" {
			continue
		}
		switch {
		case c.removed != (uuid.UUID{}):
			if obj, ok := st.Lookup(c.removed); ok && st.Revision(obj) == c.removedRevision {
				continue
			}
		case c.field != nil:
			ref := c.field.Field
			ct, _ := st.Types().ByID(ref.Component)
			if obj, ok := st.Lookup(ref.Entity); ok && st.Has(obj, ref.Component) {
				if v, ok := ct.GetField(st.Get(obj, ref.Component), ref.Field); ok && v == c.was {
					continue
				}
			}
		default:
			continue
		}
		changed = changed || c.on
		c.on, c.off = false, "It changed again since"
	}
	return changed
}

func (e *studio) canKeepChanges() error {
	switch r := e.kept; {
	case e.play != nil || e.game.host != nil:
		return errors.New("stop Play first")
	case r == nil:
		return errors.New("the last Play changed nothing")
	case r.scene != e.scene:
		return errors.New("go back to " + r.scene.Path + " first")
	}
	return nil
}

func (e *studio) changesSheet() {
	if err := e.canKeepChanges(); err != nil {
		e.fail(err)
		return
	}
	e.recheck()
	r := e.kept
	s := &sheet{name: "changes", title: "Keep changes from Play", note: "Play worked on a copy. Choose what goes into the scene.", ask: "Find a change"}
	s.rows = func(query string) []sheetRow {
		var rows []sheetRow
		group, chosen, open := "", 0, 0
		for i := range r.list {
			c := &r.list[i]
			if c.on {
				chosen++
			}
			if c.off == "" {
				open++
			}
			if !matches(query, c.label) {
				continue
			}
			if c.group != group {
				group = c.group
				rows = append(rows, sheetRow{label: group, heading: true})
			}
			icon := "minus"
			if c.on {
				icon = "check"
			}
			row := sheetRow{icon: icon, id: strconv.Itoa(i), label: c.label, note: c.note, off: c.off, mark: c.on, do: func() { r.choose(i, !c.on) }}
			rows = append(rows, row)
		}
		all := popupItem{action{label: "Choose all", off: open == 0}, func() { r.chooseAll(query, true) }}
		if chosen > 0 && chosen == open {
			all = popupItem{action{label: "Choose none"}, func() { r.chooseAll(query, false) }}
		}
		s.foot = []popupItem{
			all,
			{action{label: "Discard all"}, func() {
				e.closeSheet()
				e.dropKept()
				e.status = "Play changes discarded"
			}},
			{action{label: "Keep " + plural(chosen, "change"), primary: true, off: chosen == 0}, e.keepChanges},
		}
		return rows
	}
	e.showSheet(s)
}

// choose turns a change on or off, together with the new objects that it
// names, or that name it.
func (r *playResult) choose(i int, on bool) {
	c := &r.list[i]
	if c.off != "" {
		return
	}
	c.on = on
	for k := range r.list {
		o := &r.list[k]
		if on && !o.on && o.spawned != (uuid.UUID{}) && slices.Contains(c.needs, o.spawned) {
			r.choose(k, true)
		}
		if !on && o.on && c.spawned != (uuid.UUID{}) && slices.Contains(o.needs, c.spawned) {
			r.choose(k, false)
		}
	}
}

func (r *playResult) chooseAll(query string, on bool) {
	for i := range r.list {
		if matches(query, r.list[i].label) {
			r.choose(i, on)
		}
	}
}

// keepChanges puts the chosen changes into the scene as one undo step.
func (e *studio) keepChanges() {
	if err := e.canKeepChanges(); err != nil {
		e.closeSheet()
		e.fail(err)
		return
	}
	if e.recheck() {
		const msg = "The scene changed. Review the selection again."
		if e.sheet != nil {
			e.sheet.problem = msg
		} else {
			e.fail(errors.New(msg))
		}
		e.painted = image.Point{}
		return
	}
	r := e.kept
	var c document.PlayChanges
	n := 0
	for _, it := range r.list {
		if !it.on {
			continue
		}
		n++
		switch {
		case it.field != nil:
			c.Fields = append(c.Fields, *it.field)
		case it.spawned != (uuid.UUID{}):
			c.Spawned = append(c.Spawned, it.spawned)
		default:
			c.Removed = append(c.Removed, it.removed)
		}
	}
	if n == 0 {
		return
	}
	var from world.Store
	if r.world != nil {
		from, _ = world.StoreOf(r.world)
	}
	focus := e.current().id
	if _, err := e.scene.Document.KeepPlay(from, c); err != nil {
		if e.sheet != nil {
			e.sheet.problem = sentence(err)
		} else {
			e.fail(err)
		}
		e.painted = image.Point{}
		return
	}
	e.closeSheet()
	e.dropKept()
	e.refresh(focus)
	e.status = "Kept " + plural(n, "change") + " from Play    /    Ctrl+Z to undo"
	e.redraw()
	e.remember()
}

func storeName(st world.Store, obj world.Entity) string {
	if n, ok := st.Get(obj, world.NameComponentID).(*world.Name); ok && n.Text.String() != "" {
		return n.Text.String()
	}
	return st.ID(obj).String()[28:]
}

func fieldTitle(ct *world.ComponentType, f core.FieldSchema) string {
	title := humanize(f.Name)
	if ct.ID() == world.TransformComponentID || ct.ID() == world.NameComponentID {
		return title
	}
	_, part, _ := strings.Cut(ct.Name(), ".")
	return humanize(part) + " " + strings.ToLower(title)
}

// sameValue leaves out what rounding makes of a value that nobody changed.
func sameValue(a, b core.Value) bool {
	if a == b {
		return true
	}
	x, ok1 := lanes(a)
	y, ok2 := lanes(b)
	if !ok1 || !ok2 || len(x) != len(y) {
		return false
	}
	near := func(sign float64) bool {
		for i := range x {
			if d := math.Abs(x[i] - sign*y[i]); !(d <= 1e-5*max(1, math.Abs(x[i]))) {
				return false
			}
		}
		return true
	}
	return near(1) || a.Kind() == core.KindQuat && near(-1) // the same turn
}

func lanes(v core.Value) ([]float64, bool) {
	wide := func(f []float32) (out []float64, ok bool) {
		for _, x := range f {
			out = append(out, float64(x))
		}
		return out, true
	}
	switch v.Kind() {
	case core.KindFloat32:
		return []float64{float64(v.Float32())}, true
	case core.KindFloat64:
		return []float64{v.Float64()}, true
	case core.KindVec2:
		a := v.Vec2()
		return wide(a[:])
	case core.KindVec3:
		a := v.Vec3()
		return wide(a[:])
	case core.KindVec4:
		a := v.Vec4()
		return wide(a[:])
	case core.KindQuat:
		a := v.Quat()
		return wide(a[:])
	}
	return nil, false
}

func shortValue(f core.FieldSchema, v core.Value) string {
	n, ok := lanes(v)
	switch {
	case v.Kind() == core.KindQuat:
		q := v.Quat()
		d := inspector.Degrees(mgl32.Quat{W: q[3], V: mgl32.Vec3{q[0], q[1], q[2]}})
		n = []float64{float64(d[0]), float64(d[1]), float64(d[2])}
	case v.Kind() == core.KindBool:
		if v.Bool() {
			return "on"
		}
		return "off"
	case v.Kind() == core.KindUUID:
		if v.UUID() == (uuid.UUID{}) {
			return "none"
		}
		return "another"
	case !ok:
		if s := v.String(); len(s) <= 24 {
			return s
		}
		return "…"
	}
	parts := make([]string, len(n))
	for i, x := range n {
		x = math.Round(x*100) / 100
		parts[i] = strconv.FormatFloat(x+0, 'f', -1, 64)
	}
	return fmt.Sprint(strings.Join(parts, "  "))
}
