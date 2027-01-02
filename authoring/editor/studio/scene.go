package studio

import (
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/authoring/editor/design/tilemap"
	"github.com/trogonengine/trogon/authoring/editor/layout"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
)

// Only values cross from a document or play world to the window. A store
// component pointer may become invalid on the very next structural edit.
type node struct {
	id       uuid.UUID
	parent   uuid.UUID // zero for a root
	name     string
	local    mgl32.Vec3
	turn     mgl32.Quat // local rotation and scale, of scene entities only
	size     mgl32.Vec3
	pose     world.GlobalTransform
	key      string // a preview instance's key; empty for scene entities
	kind     kind
	box      map2d.Box        // its rectangle on the XY plane, for the 2D view
	shape    map2d.Silhouette // collider geometry relative to box centre
	oneWay   bool
	dynamic  bool
	role     map2d.Role    // what it is in a 2D map
	piece    *layout.Piece // what it is in the scene's layout, if anything
	tint     uint32        // a layout piece's colour; 0 for the default
	mesh     gfx.MeshInstance
	light    *gfx.SceneLight // detached copy, including intensity changes during Play
	sun      *gfx.Sun
	impostor float32          // the distance of its gfx.impostor, or 0
	holds    bool             // it has no mesh, but an entity under it has
	land     *terrain.Terrain // the generated ground it stands for
	camera   bool
	// Marks of the hierarchy: of the object itself, and with those of what
	// it is under. See guard.
	ownHide, ownLock, hidden, locked bool
	parenting                        bool  // something is under it
	walker                           bool  // somebody to walk with in 3D
	prefab                           bool  // it comes from a prefab
	label                            uint8 // its colour mark, 0 for none
	tiles                            bool  // it holds a tile map
}

// kind tells scene entities from the graph preview's instances.
type kind uint8

const (
	authored   kind = iota
	generated       // as the graph places it
	handEdited      // moved by hand: an override in the scene
	orphan          // hand-edited, but the graph no longer generates it
)

// While Play runs, every document command (save, undo, redo, add, switch
// scene) is refused. Moves and drags change the running copy only, and
// Stop or a failure discards it, so nothing played reaches the authored
// scene, its journal or the recovery session.
type session struct {
	performance    perf.Source
	diagnosedScene *project.Scene
	diagnosedPlay  *project.Preview
	movementFor    uuid.UUID // player whose movement inspector is open
	scene          *project.Scene
	play           *project.Preview
	nodes          []node
	// places are the indices of the nodes by ID, for find and at.
	places   map[uuid.UUID]int
	selected int
	vertex   vertexSelection
	// group holds a multiple selection in the order it was picked. It is
	// empty while only the current node is selected. Set it as a whole: marks
	// notices another slice, not another ID in the same one.
	group      []uuid.UUID
	marks      groupMarks
	logic      logicPanel
	held       bool // Play is paused
	playFlat   bool // the projection in which Play began
	runtimeMCP *runtimeLink
	tape       []previewInput
	nextInput  previewInput
	restoring  *previewInput
	editedRun  bool
	// alone holds the objects that are shown without the rest.
	alone map[uuid.UUID]bool
	// byHand holds the fields that the user changed in the running copy.
	byHand map[core.FieldRef]bool
	// Keep the comparison while the test copy follows other signal links.
	reviewReturn *logicPanel
	// script optionally runs before the scene's gameplay graphs.
	script project.Step
	// simulate returns the step of a 3D scene with bodies, or nil.
	simulate func() project.Step
	// route walks the 2D map's route on the running copy when Play starts
	// in the 2D view and the map has a player. It stays after Stop with
	// the result of the last run.
	route *map2d.Run
	// walk is the layout route of the projection in front, when Play
	// starts in a scene with a layout. It stays after Stop like route.
	walk *layout.Run
	// layout is the scene's layout, if any. The 2D view shows its 2D
	// projection and the 3D view its 3D one.
	layout *layoutState
	flat   bool               // the 2D view
	veiled map[uuid.UUID]bool // hidden without a mark in the scene, see hideObjects
	// graph is the procedural graph attached to the scene, if any. Its
	// preview instances follow the scene's entities in nodes, outside Play.
	graph *graphPanel
	// refreshes counts the calls of refresh, and objects holds the entities of
	// nodes for refreshMoved, which are found when it needs them.
	refreshes uint64
	objects   []world.Entity
}

func (s *session) store() world.Store {
	if s.play != nil {
		return s.play.Store()
	}
	st, _ := world.StoreOf(s.scene.Document.World())
	return st
}

func (s *session) refresh(focus uuid.UUID) {
	if s.performance != nil && s.scene != nil && (s.scene != s.diagnosedScene || s.play != s.diagnosedPlay) {
		s.beginDiagnosis()
	}
	s.refreshes++
	s.objects = s.objects[:0]
	if s.play == nil && s.reviewReturn != nil {
		if s.reviewReturn.doc == s.scene.Document {
			s.logic, focus, s.group = *s.reviewReturn, s.reviewReturn.id, nil
		}
		s.reviewReturn = nil
	}
	s.loadLayout()
	st := s.store()
	st.Propagate()
	s.nodes = s.nodes[:0]
	clear(s.places)
	holds := map[uuid.UUID]bool{}
	view := s.front().View()
	maps := tilemap.IDs(s.scene.Document)
	for i := range st.Len() {
		e := st.At(i)
		tr, ok := st.Get(e, world.TransformComponentID).(*world.Transform)
		if !ok || !view.Includes(st, e) {
			continue
		}
		id := st.ID(e)
		piece := s.layout.piece(id)
		name := id.String()[28:]
		if n, ok := st.Get(e, world.NameComponentID).(*world.Name); ok && n.Text.String() != "" {
			name = n.Text.String()
		}
		if id == focus {
			s.selected = len(s.nodes)
		}
		// Propagate above has just computed every global transform.
		g, ok := st.Get(e, world.GlobalTransformComponentID).(*world.GlobalTransform)
		var global world.GlobalTransform
		if ok {
			global = *g
		} else {
			global, _ = world.WorldTransform(st, e)
		}
		s.nodes = append(s.nodes, node{id: id, name: name,
			piece: piece, tint: s.layout.tint(piece), mesh: authoredMesh(st, e), land: landOf(st, e),
			tiles: slices.Contains(maps, id)})
		s.nodes[len(s.nodes)-1].stand(st, e, tr, global)
		s.nodes[len(s.nodes)-1].marks(st, e, s.play != nil)
		s.nodes[len(s.nodes)-1].walker = st.Has(e, physics.CharacterBodyComponentID)
		s.nodes[len(s.nodes)-1].prefab = s.scene.Document.IsInstance(id)
		if p, ok := st.Get(e, world.ParentComponentID).(*world.Parent); ok {
			s.nodes[len(s.nodes)-1].parent = p.Entity
		}
		if lamp, ok := st.Get(e, gfx.SceneLightComponentID).(*gfx.SceneLight); ok {
			value := *lamp
			s.nodes[len(s.nodes)-1].light = &value
		}
		if far, ok := st.Get(e, gfx.SceneImpostorComponentID).(*gfx.SceneImpostor); ok {
			s.nodes[len(s.nodes)-1].impostor = far.Distance
		}
		if sun, ok := st.Get(e, gfx.SunComponentID).(*gfx.Sun); ok {
			value := *sun
			s.nodes[len(s.nodes)-1].sun = &value
		}
		leaf := &s.nodes[len(s.nodes)-1]
		if leaf.mesh.Mesh == (uuid.UUID{}) && leaf.light == nil && leaf.sun == nil {
			continue
		}
		for range st.Len() { // not more, should the parents form a loop
			p, ok := st.Get(e, world.ParentComponentID).(*world.Parent)
			if !ok || holds[p.Entity] {
				break
			}
			holds[p.Entity] = true
			if e, ok = st.Lookup(p.Entity); !ok {
				break
			}
		}
	}
	for i := range s.nodes {
		n := &s.nodes[i]
		n.holds = holds[n.id] && n.mesh.Mesh == (uuid.UUID{})
	}
	if s.play == nil && s.graph != nil {
		s.graph.compose(s.scene.Document)
		for _, p := range s.graph.placed {
			n := previewNode(s.graph.host, p)
			if n.id == focus {
				s.selected = len(s.nodes)
			}
			s.nodes = append(s.nodes, n)
		}
	}
	s.index(0)
	s.guard()
	if s.selected >= 0 { // or nothing is selected
		s.selected = max(0, min(s.selected, len(s.nodes)-1))
	}
	// An undo, a play copy or a scene switch can remove a grouped entity,
	// and a command can move the current node out of the group.
	if len(s.group) > 0 {
		s.group = slices.DeleteFunc(slices.Clone(s.group), func(id uuid.UUID) bool { return s.at(id) < 0 })
	}
	if len(s.group) < 2 || !s.marked(s.current().id) {
		s.group = nil
	}
}

// stand sets what depends on the place of n.
func (n *node) stand(st world.Store, e world.Entity, tr *world.Transform, global world.GlobalTransform) {
	n.local, n.turn, n.size, n.pose = tr.Position, tr.Rotation, tr.Scale, global
	n.box, n.role, n.shape = map2d.ProjectAt(st, e, global)
	n.oneWay = n.role == map2d.Solid && map2d.OneWay(st, e)
	n.dynamic = n.role == map2d.Solid && map2d.GetBody(st, e).Dynamic
}

// refreshMoved is refresh when nothing but places changed since the last one.
// It returns the nodes that moved, or false if a refresh is needed.
func (s *session) refreshMoved(moved []int) ([]int, bool) {
	st := s.store()
	if len(s.objects) == 0 {
		for i := range s.nodes {
			e, ok := st.Lookup(s.nodes[i].id)
			if !ok {
				s.objects = s.objects[:0]
				return moved, false
			}
			s.objects = append(s.objects, e)
		}
	}
	if len(s.objects) != len(s.nodes) {
		return moved, false
	}
	st.Propagate()
	for i, e := range s.objects {
		n := &s.nodes[i]
		g, ok := st.Get(e, world.GlobalTransformComponentID).(*world.GlobalTransform)
		if !ok {
			return moved, false
		}
		// Under a parent that moved, an object can stay and still have another
		// place in it.
		if *g == n.pose && n.parent == (uuid.UUID{}) {
			continue
		}
		tr, ok := st.Get(e, world.TransformComponentID).(*world.Transform)
		if !ok || g.Scale != n.pose.Scale || tr.Scale != n.size {
			return moved, false
		}
		if *g == n.pose && tr.Position == n.local && tr.Rotation == n.turn {
			continue
		}
		n.stand(st, e, tr, *g)
		moved = append(moved, i)
	}
	return moved, true
}

// pick selects node i alone, or with add toggles it in the selection.
func (s *session) pick(i int, add bool) {
	id := s.nodes[i].id
	if !add {
		s.selected, s.group = i, nil
		return
	}
	ids := s.selection()
	if at := slices.Index(ids, id); at < 0 {
		ids = append(ids, id)
	} else if len(ids) > 1 {
		ids = slices.Delete(ids, at, at+1)
		id = ids[len(ids)-1]
	}
	s.group = ids
	s.refresh(id)
}

// selection lists the selected entities in the order they were picked.
func (s *session) selection() []uuid.UUID {
	if len(s.group) > 0 {
		return slices.Clone(s.group)
	}
	if s.none() {
		return nil
	}
	return []uuid.UUID{s.current().id}
}

// groupMarks is the group as a set. A scene is asked about each of its nodes,
// and the group can hold thousands.
type groupMarks struct {
	group []uuid.UUID // what the set was made from
	ids   map[uuid.UUID]bool
}

func (s *session) marked(id uuid.UUID) bool {
	g, m := s.group, &s.marks
	if len(g) < 8 {
		return slices.Contains(g, id)
	}
	if len(m.group) != len(g) || &m.group[0] != &g[0] {
		m.group, m.ids = g, idSet(g)
	}
	return m.ids[id]
}

func idSet(ids []uuid.UUID) map[uuid.UUID]bool {
	set := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set
}

func (s *session) current() node {
	if s.none() {
		return node{}
	}
	return s.nodes[s.selected]
}

func (s *session) toggle() error {
	s.held = false
	s.logic.wire = 0
	if s.play == nil {
		s.playFlat = s.flat
		step := s.script
		if step == nil && s.route != nil {
			run := s.route
			step = func(st world.Store, tick uint64) error {
				if f := s.restoring; f != nil && f.Agent {
					return run.StepInput(st, tick, f.Buttons)
				}
				if l := s.runtimeMCP; l != nil && l.driving {
					s.nextInput = previewInput{Agent: true, Buttons: l.buttons}
					return run.StepInput(st, tick, l.buttons)
				}
				return run.Step(st, tick)
			}
		}
		if step == nil && s.walk != nil {
			step = s.walk.Step
		}
		if step == nil && s.simulate != nil {
			step = s.simulate()
		}
		s.tape, s.editedRun = nil, false
		p, err := s.scene.StartPreview(step)
		if err != nil {
			return err
		}
		s.play, s.byHand = p, nil
		if _, ok := p.Store().Types().ByID(gameplay.GraphComponentID); ok {
			p.Graphs = new(gameplay.Runner)
		}
		return nil
	}
	p := s.play
	s.play = nil
	return errors.Join(s.stopRuntimeMCP(), p.Stop())
}

func (s *session) move(axis int, delta float32) error {
	if s.none() {
		return errors.New("select an object first")
	}
	n := s.current()
	if n.land != nil {
		return errLandMove
	}
	n.local[axis] += delta
	return s.place(n.id, n.local)
}

// place sets a marker's local position as one undo step, or only in the
// running copy during Play, which starts from any unsaved edits.
func (s *session) place(id uuid.UUID, local mgl32.Vec3) error {
	if s.play != nil {
		st := s.store()
		obj, ok := st.Lookup(id)
		if !ok {
			return errors.New("missing play entity")
		}
		st.Get(obj, world.TransformComponentID).(*world.Transform).Position = local
		s.notePlay(id, world.TransformComponentID, 1)
		st.Touch()
		return nil
	}
	n, ok := s.find(id)
	if ok && n.locked {
		return fmt.Errorf("%s is locked", n.name)
	}
	if ok && n.key != "" {
		return s.graph.handEdit(s.scene.Document, n.key, local)
	}
	return s.scene.Document.Edit("Move object", core.SetField(id, world.TransformComponentID, 1, core.Vec3Value(local)))
}

// localAt is the local position that puts a node at a place in the world.
func (s *session) localAt(id uuid.UUID, at mgl32.Vec3) (mgl32.Vec3, error) {
	st := s.store()
	obj, _ := st.Lookup(id) // none for a preview instance of the graph, which has no parent
	link, ok := st.Get(obj, world.ParentComponentID).(*world.Parent)
	if !ok {
		return at, nil
	}
	up, _ := st.Lookup(link.Entity)
	parent, ok := world.WorldTransform(st, up)
	if !ok {
		return at, nil
	}
	local, _, err := world.KeepWorld(parent, world.GlobalTransform{Position: at, Rotation: parent.Rotation, Scale: parent.Scale})
	return local.Position, err
}

// index notes where the nodes from i on are.
func (s *session) index(i int) {
	if s.places == nil {
		s.places = make(map[uuid.UUID]int, len(s.nodes))
	}
	for ; i < len(s.nodes); i++ {
		s.places[s.nodes[i].id] = i
	}
}

// at is the index of a node, or -1.
func (s *session) at(id uuid.UUID) int {
	if i, ok := s.places[id]; ok {
		return i
	}
	return -1
}

func (s *session) find(id uuid.UUID) (node, bool) {
	if i := s.at(id); i >= 0 {
		return s.nodes[i], true
	}
	return node{}, false
}

// add spawns an empty object at the first free place along X, put on the ground by
// rest.
func (s *session) add(rest func(mgl32.Vec3) mgl32.Vec3) (uuid.UUID, error) {
	occupied := make(map[mgl32.Vec3]bool, len(s.nodes))
	for _, n := range s.nodes {
		occupied[n.pose.Position] = true
	}
	p := rest(mgl32.Vec3{})
	for i := 1; occupied[p]; i++ {
		p = rest(mgl32.Vec3{float32(i) * 1.5})
	}
	name := fmt.Sprintf("Empty %d", len(s.nodes)+1)
	return s.scene.Document.Spawn("Add empty", []world.SceneComponent{
		{Name: "world.name", Fields: []world.SceneField{{ID: 1, Value: core.TextValue(core.MustText(name))}}},
		{Name: "world.transform", Fields: []world.SceneField{{ID: 1, Value: core.Vec3Value(p)}}},
	})
}
