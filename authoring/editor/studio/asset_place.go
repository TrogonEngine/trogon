package studio

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"path"
	"slices"
	"strings"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	contract "github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// A spot is the place under the pointer: where its ray meets the first
// object, the terrain or the floor. It is kept in the world, so that the view
// may turn while a file loads.
type spot struct {
	scene  *project.Scene
	at     vec
	normal vec
	right  vec       // of the view, along the floor: the next models go there
	object uuid.UUID // zero on the floor or the terrain
}

// spotAt finds the spot under pt, or says why nothing can be put there.
func (e *studio) spotAt(pt image.Point) (spot, error) {
	r := e.viewRect(e.size)
	s := spot{scene: e.scene, normal: vec{0, 1, 0}, right: vec{1, 0, 0}}
	switch {
	case !e.canMenu():
		return s, errors.New("stop Play before editing the scene")
	case e.char.on || e.design.on || e.logicCanvas():
		return s, errors.New("open the 3D view to put it into the scene")
	case e.flat:
		return s, errors.New("switch to the 3D view to put it into the scene")
	case !pt.In(r):
		return s, errors.New("drop it inside the view")
	}
	eye, dir := e.view.ray(r, pt)
	near := e.view.clip()
	best := float32(math.MaxFloat32)
	for i := range e.nodes {
		n := &e.nodes[i]
		if n.land != nil || n.hidden || n.mesh.Mesh == (uuid.UUID{}) {
			continue
		}
		if t, normal, ok := e.view.solid(n).strike(eye, dir, near); ok && t < best {
			best, s.at, s.normal, s.object = t, eye.Add(dir.Mul(t)), normal, n.id
		}
	}
	if p, ok := e.floorAt(r, pt); ok {
		if t := p.Sub(eye).Dot(dir) / dir.Dot(dir); t < best {
			best, s.at, s.normal, s.object = t, p, vec{0, 1, 0}, uuid.UUID{}
		}
	}
	if best == math.MaxFloat32 {
		return s, errors.New("point at the floor or at an object")
	}
	if side := e.view.rotation().Rotate(vec{1, 0, 0}); side.Len() > 0 {
		s.right = side
	}
	return s, nil
}

// strike finds where a ray enters the box and the side it enters through. A
// box around the eye, such as a sky, is not hit.
func (b solidBox) strike(eye, dir vec, near float32) (t float32, normal vec, ok bool) {
	t, far := near, float32(math.MaxFloat32)
	from := eye.Sub(b.mid)
	for _, arm := range b.arms {
		size := arm.Dot(arm)
		if size < 1e-12 {
			continue // flat along this axis: the other two bound it
		}
		p, d := from.Dot(arm)/size, dir.Dot(arm)/size
		if d == 0 {
			if p < -1 || p > 1 {
				return 0, normal, false
			}
			continue
		}
		in, out, side := (-1-p)/d, (1-p)/d, arm.Mul(-1)
		if in > out {
			in, out, side = out, in, arm
		}
		if in > t {
			t, normal, ok = in, side.Normalize(), true
		}
		far = min(far, out)
	}
	return t, normal, ok && t <= far
}

// seat is where the origin of a box from lo to hi goes so that the box stands
// on the spot, or touches it from the side.
func (e *studio) seat(s spot, lo, hi vec) vec {
	at, k := s.at, 1
	for i := range 3 {
		if math.Abs(float64(s.normal[i])) > math.Abs(float64(s.normal[k]))+1e-3 {
			k = i
		}
	}
	if k == 1 {
		at[0], at[2] = e.snap(at[0]), e.snap(at[2])
		if m, ok := e.view.terrain(); ok && s.object == (uuid.UUID{}) {
			if h, ok := m.Height(at[0], at[2]); ok {
				at[1] = h
			}
		}
	} else {
		at[1] -= (lo[1] + hi[1]) / 2
		if h, ok := e.floorHeight(at[0], at[2]); ok && s.at[1] >= h {
			at[1] = max(at[1], h-lo[1]) // not into the floor
		}
		if side := 2 - k; side != k { // the other way along the floor
			at[side] = e.snap(at[side])
		}
	}
	if s.normal[k] >= 0 {
		at[k] -= lo[k]
	} else {
		at[k] -= hi[k]
	}
	return at
}

// A loadedModel is a model with its box, as it stands at the origin.
type loadedModel struct {
	name   string
	model  *contract.Model
	prefab *prefabToPlace // instead of a model
	lo, hi vec
}

// inScene turns a project path into one of the assets folder, the only place
// a scene can take models and materials from.
func (e *studio) inScene(file string) (string, error) {
	name, ok := strings.CutPrefix(file, "assets/")
	switch {
	case e.library == nil || e.library.group == nil:
		return "", errors.New("this project has no assets")
	case !ok:
		return "", fmt.Errorf("a scene can only use files in assets/. Move %s there first", path.Base(file))
	case e.library.baker == nil:
		return "", errors.New("the assets folder is new. Open the project again to use it")
	}
	return name, nil
}

// load reads a model of the assets folder with the size of its meshes. It
// runs on a worker.
func (l *library) load(ctx context.Context, name string) (loadedModel, error) {
	if _, ok := l.baker.GUIDOf(name); !ok {
		// It was imported a moment ago, before the folder's watcher saw it.
		var err error
		l.importing(func() { err = l.rebake(ctx, []string{name}) })
		if err != nil {
			return loadedModel{}, err
		}
	}
	m, err := l.model(ctx, name)
	if err != nil {
		return loadedModel{}, err
	}
	out := loadedModel{name: modelName(name), model: m, lo: vec{math.MaxFloat32, math.MaxFloat32, math.MaxFloat32}}
	out.hi = out.lo.Mul(-1)
	alone := len(modelEntities(out.name, m, vec{})) == 1 // then its place in the file does not count
	poses := make([]mgl32.Mat4, len(m.Nodes))
	boxes := map[contract.GUID]contract.AABB{}
	for i, n := range m.Nodes {
		pos := mgl32.Translate3D(n.Translation[0], n.Translation[1], n.Translation[2])
		if alone {
			pos = mgl32.Ident4()
		}
		poses[i] = pos.Mul4(mgl32.Quat{W: n.Rotation[3], V: vec{n.Rotation[0], n.Rotation[1], n.Rotation[2]}}.Mat4()).Mul4(mgl32.Scale3D(n.Scale[0], n.Scale[1], n.Scale[2]))
		if n.Parent >= 0 && !alone {
			poses[i] = poses[n.Parent].Mul4(poses[i])
		}
		if n.Mesh.IsZero() {
			continue
		}
		box, ok := boxes[n.Mesh]
		if !ok {
			data, err := l.baker.Open(ctx, n.Mesh)
			if err != nil {
				return out, err
			}
			_, mesh, err := contract.DecodeMesh(data, contract.DefaultLimits())
			if err != nil {
				return out, err
			}
			box = mesh.Bounds
			boxes[n.Mesh] = box
		}
		for corner := range 8 {
			p := box.Min
			for k := range 3 {
				if corner>>k&1 == 1 {
					p[k] = box.Max[k]
				}
			}
			q := poses[i].Mul4x1(vec(p).Vec4(1)).Vec3()
			for k := range 3 {
				out.lo[k], out.hi[k] = min(out.lo[k], q[k]), max(out.hi[k], q[k])
			}
		}
	}
	if out.lo[0] > out.hi[0] { // lights alone
		out.lo, out.hi = vec{-.25, 0, -.25}, vec{.25, .5, .25}
	}
	return out, nil
}

// placeModels loads the files in the background and puts them at the spot,
// side by side, as one undo step.
func (e *studio) placeModels(files []string, s spot) {
	var names []string
	for _, f := range files {
		name, err := e.inScene(f)
		if err != nil {
			e.fail(err)
			return
		}
		names = append(names, name)
	}
	lib, post := e.library, e.view.w.App().Post
	e.status = "Loading " + path.Base(files[0])
	if err := lib.group.Go("place", func(ctx context.Context) error {
		var models []loadedModel
		var failed error
		for _, name := range names {
			m, err := lib.load(ctx, name)
			if err != nil {
				failed = errors.Join(failed, fmt.Errorf("%s: %w", path.Base(name), err))
				continue
			}
			models = append(models, m)
		}
		return post(func() {
			err := failed
			if len(models) > 0 {
				err = errors.Join(e.addModels(s, models), failed)
			}
			if err != nil {
				e.fail(err)
			}
			e.redraw()
		})
	}); err != nil {
		e.fail(err)
	}
}

// addModels puts the models into the scene as one undo step.
func (e *studio) addModels(s spot, models []loadedModel) error {
	switch {
	case e.play != nil:
		return errors.New("stop Play before editing the document")
	case e.scene != s.scene:
		return errors.New("the scene changed before the model was ready")
	}
	if models[0].prefab != nil {
		return e.addPrefab(s, models[0])
	}
	suns := 0
	if e.hasSun() {
		suns++
	}
	var entities []world.SceneEntity
	var first []uuid.UUID
	step := float32(0)
	for i, m := range models {
		for _, n := range m.model.Nodes {
			if n.Light != nil && n.Light.Kind == contract.ModelLightDirectional {
				suns++
			}
		}
		to := s
		reach := (m.hi.Sub(m.lo)).Len() / 2
		if i > 0 {
			step += reach
			to.at = s.at.Add(s.right.Mul(step))
		}
		step += reach + .25
		parts := modelEntities(m.name, m.model, e.seat(to, m.lo, m.hi))
		if len(parts) == 0 {
			return fmt.Errorf("%s holds no meshes or lights", m.name)
		}
		first = append(first, parts[0].ID)
		entities = append(entities, parts...)
	}
	label := models[0].name
	if len(models) > 1 {
		label = fmt.Sprintf("%d models", len(models))
	}
	if suns > 1 {
		return fmt.Errorf("cannot add %s: a scene has one sun", label)
	}
	if err := s.scene.Document.Replace("Add "+label, nil, entities); err != nil {
		return err
	}
	e.group = nil
	if len(first) > 1 {
		e.group = first
	}
	e.refresh(first[0])
	e.remember()
	e.status = "Added " + label
	return nil
}

// placeImported puts what came in with a drop on the view where it was
// dropped: models stand there, a material goes onto the object there.
func (e *studio) placeImported(items []browser.Item, s spot) {
	var models []string
	var material browser.Item
	for _, it := range items {
		switch kindOf(it.Path) {
		case modelKind:
			models = append(models, it.Path)
		case materialKind:
			material = it
		}
	}
	switch {
	case len(models) > 0:
		e.placeModels(models, s)
	case material.Path != "" && s.object != (uuid.UUID{}) && s.scene == e.scene:
		if err := e.applyMaterial(material, []uuid.UUID{s.object}); err != nil {
			e.fail(err)
		}
	}
}

// materialTargets are the objects among ids that have a mesh. For a group
// they are the parts under it.
func (e *studio) materialTargets(ids []uuid.UUID) ([]uuid.UUID, error) {
	var out []uuid.UUID
	parts := map[uuid.UUID][]uuid.UUID{}
	for _, n := range e.nodes {
		parts[n.parent] = append(parts[n.parent], n.id)
	}
	seen := map[uuid.UUID]bool{}
	var visit func(id uuid.UUID) error
	visit = func(id uuid.UUID) error {
		n, ok := e.find(id)
		if !ok || seen[id] {
			return nil
		}
		seen[id] = true
		if n.mesh.Mesh != (uuid.UUID{}) {
			if _, err := e.ownObject(id); err != nil {
				return err
			}
			out = append(out, id)
			return nil // its parts are objects of their own
		}
		for _, part := range parts[id] {
			if err := visit(part); err != nil {
				return err
			}
		}
		return nil
	}
	for _, id := range ids {
		if err := visit(id); err != nil {
			return nil, err
		}
	}
	if len(out) == 0 {
		return nil, errors.New("only an object with a mesh can wear a material")
	}
	return out, nil
}

const meshMaterialField = 2 // of gfx.MeshInstance

// applyMaterial puts a material on the objects as one undo step.
func (e *studio) applyMaterial(item browser.Item, ids []uuid.UUID) error {
	if !e.canMenu() {
		return errors.New("stop Play before editing the scene")
	}
	if len(ids) == 0 {
		return errors.New("select an object first")
	}
	if _, err := e.inScene(item.Path); err != nil {
		return err
	}
	if item.ID.IsZero() {
		return errors.New("this material was never imported")
	}
	targets, err := e.materialTargets(ids)
	if err != nil {
		return err
	}
	name := strings.TrimSuffix(path.Base(item.Path), path.Ext(item.Path))
	var cmds []core.Command
	for _, id := range targets {
		if n, _ := e.find(id); n.mesh.Material != item.ID.UUID() {
			cmds = append(cmds, core.SetField(id, gfx.MeshInstanceComponentID, meshMaterialField, core.UUIDValue(item.ID.UUID())))
		}
	}
	on := count(len(targets))
	if len(cmds) == 0 {
		e.status = on + " already wears " + name
		if len(targets) > 1 {
			e.status = on + " already wear " + name
		}
		return nil
	}
	if err := e.scene.Document.Edit("Apply "+name, cmds...); err != nil {
		return err
	}
	e.refresh(e.current().id)
	e.remember()
	e.status = "Put " + name + " on " + on
	return nil
}

// applySelected is the Apply button of a material.
func (e *studio) applySelected() {
	item, ok := e.assetPanel.item(e.assetPanel.file)
	if !ok {
		return
	}
	var ids []uuid.UUID
	if !e.none() {
		ids = e.selection()
	}
	if err := e.applyMaterial(item, ids); err != nil {
		e.fail(err)
	}
}

// placeSelected puts the selected model into the middle of the view.
func (e *studio) placeSelected() {
	name, err := e.inScene(e.assetPanel.file)
	switch {
	case err != nil:
	case !e.canMenu():
		err = errors.New("stop Play before editing the scene")
	case e.flat || e.char.on || e.design.on:
		err = errors.New("open the 3D view to put it into the scene")
	default:
		e.placeModel(name)
		return
	}
	e.fail(err)
}

// An assetDrag carries a file from the panel to the view. The box of a model
// shows where it will stand.
type assetDrag struct {
	file   string
	files  []string // all that go along
	folder string   // of the panel, that would take them
	item   browser.Item
	kind   assetKind
	from   image.Point
	moved  bool
	model  *loadedModel // nil until it is read
	broken error
	to     spot
	why    error // it cannot go there
}

func (e *studio) assetDrag() *assetDrag {
	if e.drag == nil {
		return nil
	}
	return e.drag.asset
}

// beginAsset takes a press on a tile. Released at once it only selects it.
func (e *studio) beginAsset(file string, pt image.Point) {
	ui := e.assetPanel
	if !e.pressAsset(file) {
		return
	}
	item, _ := ui.item(file)
	e.drag = &drag{asset: &assetDrag{file: file, files: ui.picks(), item: item, kind: kindOf(file), from: pt}}
	e.painted = image.Point{}
}

func (e *studio) moveAssetDrag(d *assetDrag, pt image.Point) {
	if far := pt.Sub(d.from); !d.moved && far.X*far.X+far.Y*far.Y < 5*5 {
		return
	}
	if e.dragInPanel(d, pt) {
		return
	}
	if d.kind != modelKind && d.kind != materialKind && d.kind != prefabKind {
		return // nothing in a view takes it
	}
	if !d.moved {
		d.moved = true
		e.loadDragged(d)
	}
	name := strings.TrimSuffix(path.Base(d.file), path.Ext(d.file))
	d.why = nil
	if d.kind != prefabKind { // the scene reads a prefab from any folder
		_, d.why = e.inScene(d.file)
	}
	if d.why == nil {
		d.why = d.broken
	}
	if d.why == nil {
		d.to, d.why = e.spotAt(pt)
	}
	if d.why == nil && d.kind == materialKind {
		if d.to.object == (uuid.UUID{}) {
			d.why = errors.New("drop it on an object")
		} else {
			_, d.why = e.materialTargets(e.dropTargets(d.to.object))
		}
	}
	switch {
	case d.why != nil:
		e.status = sentence(d.why) + "    /    Esc cancels"
	case d.kind == materialKind:
		e.status = "Put " + name + " on " + count(len(e.dropTargets(d.to.object))) + "    /    Esc cancels"
	case len(d.models()) > 1:
		e.status = fmt.Sprintf("Place %d models side by side    /    Esc cancels", len(d.models()))
	default:
		at := e.seat(d.to, d.box().lo, d.box().hi)
		e.status = fmt.Sprintf("Place %s    /    X %.2f   Y %.2f   Z %.2f    /    Esc cancels", name, at[0], at[1], at[2])
	}
	e.painted = image.Point{}
}

// box is the size of the model, or that of a small stand-in until it is read.
func (d *assetDrag) box() loadedModel {
	if d.model != nil {
		return *d.model
	}
	return loadedModel{lo: vec{-.25, 0, -.25}, hi: vec{.25, .5, .25}}
}

// dropTargets is what a material dropped on object goes to: the whole
// selection when object is part of it.
func (e *studio) dropTargets(object uuid.UUID) []uuid.UUID {
	if !e.none() && slices.Contains(e.selection(), object) {
		return e.selection()
	}
	return []uuid.UUID{object}
}

func (e *studio) loadDragged(d *assetDrag) {
	if d.kind == prefabKind {
		e.loadPrefab(d.item, func(m loadedModel, err error) {
			if d.broken = err; err == nil {
				d.model = &m
			}
			e.painted = image.Point{}
		})
		return
	}
	name, err := e.inScene(d.file)
	if err != nil || d.kind != modelKind {
		return
	}
	lib, post := e.library, e.view.w.App().Post
	if err := lib.group.Go("drag", func(ctx context.Context) error {
		m, err := lib.load(ctx, name)
		return post(func() {
			if d.broken = err; err == nil {
				d.model = &m
			}
			e.painted = image.Point{}
		})
	}); err != nil {
		d.broken = err
	}
}

func (e *studio) dropAsset(d *assetDrag) {
	e.painted = image.Point{}
	switch {
	case !d.moved:
		if len(d.files) > 1 { // a click on one of several selects it alone
			e.assetPanel.selectFile(d.file)
		}
		return
	case d.folder != "":
		e.status = ""
		e.moveInto(d.files, d.folder)
		return
	case d.why != nil:
		if !e.overAssets(e.mouse) { // back in the panel is a change of mind
			e.fail(d.why)
		} else {
			e.status = ""
		}
		return
	case d.kind == materialKind:
		e.usedAsset(d.file)
		if err := e.applyMaterial(d.item, e.dropTargets(d.to.object)); err != nil {
			e.fail(err)
		}
	case d.kind == modelKind && len(d.models()) > 1:
		e.usedAsset(d.models()...)
		e.placeModels(d.models(), d.to)
	case d.model != nil:
		e.usedAsset(d.file)
		if err := e.addModels(d.to, []loadedModel{*d.model}); err != nil {
			e.fail(err)
		}
	case d.kind == prefabKind:
		e.usedAsset(d.file)
		e.placePrefab(d.item, d.to)
	default:
		e.usedAsset(d.file)
		e.placeModels([]string{d.file}, d.to)
	}
	e.redraw()
}

// paintAssetDrag outlines what the drag would do: the box of the model where
// it will stand, or the objects that get the material.
func (e *studio) paintAssetDrag(p painter) {
	d := e.assetDrag()
	if d == nil || !d.moved || d.why != nil || e.flat {
		return
	}
	if d.kind == materialKind {
		ids, err := e.materialTargets(e.dropTargets(d.to.object))
		if err != nil {
			return
		}
		for _, id := range ids {
			if i := e.at(id); i >= 0 {
				e.strokeBox(p, e.view.solid(&e.nodes[i]), theme.Orange)
			}
		}
		return
	}
	m := d.box()
	at, half := e.seat(d.to, m.lo, m.hi), m.hi.Sub(m.lo).Mul(.5)
	e.strokeBox(p, solidBox{mid: at.Add(m.lo.Add(m.hi).Mul(.5)), arms: [3]vec{{half[0], 0, 0}, {0, half[1], 0}, {0, 0, half[2]}}}, theme.Jade)
}

// strokeBox draws the twelve edges of a box over the 3D view.
func (e *studio) strokeBox(p painter, b solidBox, ink uint32) {
	vp := e.viewRect(p.size)
	angle, _ := e.view.optics()
	g := gizmoFrame{eye: e.view.eye(), inverse: e.view.rotation().Conjugate(), viewport: vp, focal: float32(vp.Dy()) / (2 * float32(math.Tan(float64(angle)/2)))}
	fill := func(r image.Rectangle, c uint32) {
		if r = r.Intersect(vp); !r.Empty() {
			p.fill(r, c)
		}
	}
	const near = .05
	for axis := range 3 {
		for k := range 4 {
			mid := b.mid
			for j, sign := range [2]int{k & 1, k >> 1} {
				mid = mid.Add(b.arms[(axis+1+j)%3].Mul(float32(2*sign - 1)))
			}
			from, to := mid.Sub(b.arms[axis]), mid.Add(b.arms[axis])
			// Cut off what lies behind the eye.
			a, z := -g.inverse.Rotate(from.Sub(g.eye))[2], -g.inverse.Rotate(to.Sub(g.eye))[2]
			if a < near && z < near {
				continue
			}
			if a < near {
				from = from.Add(to.Sub(from).Mul((near - a) / (z - a)))
			} else if z < near {
				to = to.Add(from.Sub(to).Mul((near - z) / (a - z)))
			}
			strokeSegment(fill, vp, g.project(from), g.project(to), 1, ink)
		}
	}
}

// assetDrop is a drop from the desktop that waits for the panel.
type assetDrop struct {
	spot *spot // where in the scene, or nil when it only goes into the project
}

// takeDrops collects the files dropped on the window. The place counts as it
// is now, before the panel opens and the view gets smaller.
func (e *studio) takeDrops() {
	if e.win == nil {
		return
	}
	for _, d := range e.win.TakeFileDrops() {
		pt, _, ok := e.logicalAt(d.X, d.Y)
		e.dropFiles(d.Paths, pt, ok)
	}
}

func (e *studio) dropFiles(paths []string, pt image.Point, ok bool) {
	e.dropped = append(e.dropped, paths...)
	e.drop.spot = nil
	if ok && pt.In(e.viewRect(e.size)) {
		if s, err := e.spotAt(pt); err == nil {
			e.drop.spot = &s
		}
	}
}

// importDropped imports the files dropped on the window: it opens the asset
// panel and waits for it to be idle. Where the panel cannot open the drop is
// refused, not kept for later.
func (e *studio) importDropped() {
	if len(e.dropped) == 0 {
		return
	}
	if e.assetPanel == nil {
		if e.openAssetPanel(); e.assetPanel == nil {
			e.dropped, e.drop = nil, assetDrop{}
			e.fail(errors.New("the files were not imported. Stop Play or finish what is open, then drop them again"))
			e.painted = image.Point{}
			return
		}
	}
	if e.assetPanel.done != nil {
		return // a scan or another operation is running
	}
	paths, at := e.dropped, e.drop.spot
	e.dropped, e.drop = nil, assetDrop{}
	e.importFiles(paths, at)
}
