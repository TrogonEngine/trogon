package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/design/procgraph"
	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/procedural/graphfile"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

type grove struct {
	t    *testing.T
	root string
	size image.Point
}

// readGrove returns the example graph.
func readGrove(t *testing.T) *procgraph.File {
	t.Helper()
	data, err := os.ReadFile("../examples/minimal/graphs/grove.procgraph")
	if err != nil {
		t.Fatal(err)
	}
	f, err := procgraph.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func nodeOf(f *procgraph.File, id string) *graphfile.Node {
	for i := range f.Nodes {
		if f.Nodes[i].ID == id {
			return &f.Nodes[i]
		}
	}
	panic(id)
}

func (g grove) write(f *procgraph.File) {
	g.t.Helper()
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		g.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(g.root, "graphs", "grove.procgraph"), data, 0600); err != nil {
		g.t.Fatal(err)
	}
}

// open starts Studio without a window on a copy of the grove scene.
func (g grove) open() *studio {
	g.t.Helper()
	a := core.NewApp(store.NewPlugin(), previewTypes{})
	if err := a.Start(); err != nil {
		g.t.Fatal(err)
	}
	g.t.Cleanup(func() { _ = a.Shutdown() })
	s := &studio{root: g.root, path: "grove.scene"}
	if err := s.Init(a); err != nil {
		g.t.Fatal(err)
	}
	s.paint(g.size)
	return s
}

func newGrove(t *testing.T, f *procgraph.File) (grove, *studio) {
	g := grove{t: t, root: t.TempDir(), size: logical(1920, 1200, 1.5)}
	if err := os.Mkdir(filepath.Join(g.root, "graphs"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"", ".meta"} {
		data, err := os.ReadFile("../examples/minimal/scenes/grove.scene" + suffix)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(g.root, "grove.scene"+suffix), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if f == nil {
		f = readGrove(t)
	}
	g.write(f)
	return g, g.open()
}

func center(r image.Rectangle) image.Point { return r.Min.Add(r.Size().Div(2)) }

func snapshotOf(t *testing.T, s *studio) []byte {
	t.Helper()
	data, err := s.scene.Document.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func byKey(nodes []node) map[string]node {
	out := map[string]node{}
	for _, n := range nodes {
		if n.key != "" {
			out[n.key] = n
		}
	}
	return out
}

func selectKey(t *testing.T, s *studio, key string) {
	t.Helper()
	s.refresh(procgraph.PreviewID(s.graph.host, key))
	if s.current().key != key {
		t.Fatal("cannot select", key)
	}
}

// TestGraphFirstInvalidEdge opens a scene whose graph has two invalid
// edges. The panel shows the first in file order, with both node IDs and
// pin types; clicking it selects the node that takes the edge. Once the
// file is fixed, R runs the whole graph.
func TestGraphFirstInvalidEdge(t *testing.T) {
	f := readGrove(t)
	nodeOf(f, "trees").Inputs[3] = "spacing"
	nodeOf(f, "rocks").Inputs[0] = "nowhere"
	g, s := newGrove(t, f)
	p := s.graph
	want := procgraph.Issue{From: "spacing", To: "trees", Pin: "clear", Want: procedural.Bounds, Got: procedural.Scalar, Reason: "pin wants bounds, node gives scalar"}
	if p == nil || p.issue == nil || *p.issue != want || p.gen != nil || len(s.nodes) != 0 {
		t.Fatalf("issue %+v, preview %d", p.issue, len(s.nodes))
	}
	if s.viewRect(g.size).Dx() != viewportRect(g.size).Dx()-graphWidth || p.issueAt.Empty() || len(p.rows) != len(f.Nodes) {
		t.Fatal("graph panel not beside the viewport")
	}
	s.hit(center(p.rows["area"]), g.size, false)
	if p.node != "area" {
		t.Fatal("row click", p.node)
	}
	s.hit(center(p.issueAt), g.size, false)
	if p.node != "trees" || !strings.Contains(s.status, "edge spacing -> trees.clear: pin wants bounds, node gives scalar") {
		t.Fatal("issue click", p.node, s.status)
	}
	s.execute(platform.KeyR, false)
	if !strings.Contains(s.status, "spacing -> trees.clear") || p.gen != nil {
		t.Fatal("re-run of an invalid graph", s.status)
	}

	// The second edge is next once the first is fixed.
	nodeOf(f, "trees").Inputs[3] = "clearing"
	g.write(f)
	s.execute(platform.KeyR, false)
	if p.issue == nil || p.issue.From != "nowhere" || p.issue.To != "rocks" || p.issue.Pin != "points" || p.issue.Want != procedural.Points {
		t.Fatalf("second issue %+v", p.issue)
	}
	g.write(readGrove(t))
	s.execute(platform.KeyR, false)
	if p.issue != nil || p.gen == nil || len(s.nodes) == 0 || len(s.nodes) != len(p.placed) || !strings.HasPrefix(s.status, "Re-ran all outputs") {
		t.Fatal("fixed graph", s.status, len(s.nodes))
	}
	if s.scene.Document.Dirty() {
		t.Fatal("running the graph edited the scene")
	}
}

// moveClearing moves the forest's clearing, which the rocks never use, and
// also changes the rocks' spacing, which only a rocks re-run applies.
func moveClearing(f *procgraph.File) {
	*nodeOf(f, "clearing").Bounds = graphfile.Box{Min: [3]int32{1, 0, 1}, Max: [3]int32{7, 1, 7}}
	*nodeOf(f, "stones").Scalar = 4
}

// reached lists the cells the moved clearing reaches: those of the old
// and the new box.
func reached() map[procedural.Cell]bool {
	out := map[procedural.Cell]bool{}
	for _, c := range [][2]int32{{-1, -1}, {0, -1}, {-1, 0}, {0, 0}, {1, 0}, {0, 1}, {1, 1}} {
		out[procedural.Cell{X: c[0], Z: c[1]}] = true
	}
	return out
}

// TestGraphRerunBranch re-runs only the forest from the clearing node and
// counts the cells and instances that changed.
func TestGraphRerunBranch(t *testing.T) {
	g, s := newGrove(t, nil)
	p, doc := s.graph, s.scene.Document
	before := byKey(s.nodes)
	scene := sha256.Sum256(snapshotOf(t, s))
	records, _, _ := doc.JournalStatus()
	cells := map[string]procedural.Cell{}
	for _, in := range p.gen.Instances() {
		cells[in.Key] = in.Cell
	}

	f := readGrove(t)
	moveClearing(f)
	g.write(f)
	s.execute(platform.KeyRightBracket, false)
	s.execute(platform.KeyLeftBracket, false)
	if p.node != "area" {
		t.Fatal("[ and ] select graph nodes", p.node)
	}
	s.hit(center(p.rows["clearing"]), g.size, false)
	s.execute(platform.KeyR, false)
	r := p.report
	if r.Node != "clearing" || len(r.Changes) != 1 || r.Changes[0].Output != "forest" || len(r.Changes[0].Cells) != 7 || r.Changes[0].Total != 16 {
		t.Fatalf("report %+v", r)
	}
	for _, c := range r.Changes[0].Cells {
		if !reached()[c] {
			t.Fatal("evaluated an unreached cell", c)
		}
	}
	if !strings.Contains(s.status, "Re-ran clearing") || !strings.Contains(s.status, "forest 7/16 cells") {
		t.Fatal(s.status)
	}
	after := byKey(s.nodes)
	var added, removed int
	for key, n := range after {
		old, ok := before[key]
		switch {
		case !ok:
			added++
			if !reached()[p.placedCell(key)] {
				t.Fatal("new instance outside the reached cells", key)
			}
		case old.local != n.local || old.pose != n.pose:
			t.Fatal("an instance moved", key)
		}
	}
	for key := range before {
		if _, ok := after[key]; !ok {
			removed++
			if strings.HasPrefix(key, "rocks/") || !reached()[cells[key]] {
				t.Fatal("removed an instance outside the branch", key)
			}
		}
	}
	if added != r.Changes[0].Added || removed != r.Changes[0].Removed || added == 0 || removed == 0 {
		t.Fatal("counted", added, removed, r.Changes[0])
	}
	// The rocks kept their result even though their spacing changed.
	if n, _, _ := doc.JournalStatus(); n != records || sha256.Sum256(snapshotOf(t, s)) != scene || doc.Dirty() {
		t.Fatal("a re-run edited the scene")
	}
	s.hit(center(p.rows["stones"]), g.size, false)
	s.execute(platform.KeyR, false)
	if r := p.report; len(r.Changes) != 1 || r.Changes[0].Output != "rocks" || len(r.Changes[0].Cells) != 16 {
		t.Fatalf("rocks report %+v", r)
	}
}

func (g *graphPanel) placedCell(key string) procedural.Cell {
	for _, in := range g.gen.Instances() {
		if in.Key == key {
			return in.Cell
		}
	}
	panic(key)
}

func inClearing(p [3]float32) bool { return p[0] >= .5 && p[0] < 3.5 && p[2] >= .5 && p[2] < 3.5 }

// TestGraphHandEditsSurviveRerun moves two generated pines by hand, then
// re-runs the branch over their cells. One is still generated and keeps
// its edit; the moved clearing removes the other, which stays as an
// orphan. Edits are scene edits: undoable, saved and reopened.
func TestGraphHandEditsSurviveRerun(t *testing.T) {
	g, s := newGrove(t, nil)
	p, doc := s.graph, s.scene.Document
	var kept, lost procgraph.Instance
	for _, in := range p.gen.Instances() {
		switch {
		case in.Output != "forest" || !reached()[in.Cell]:
		case inClearing(in.Position) && lost.Key == "":
			lost = in
		case !inClearing(in.Position) && kept.Key == "":
			kept = in
		}
	}
	if kept.Key == "" || lost.Key == "" {
		t.Fatal("grove has no pine to edit")
	}
	at := func(key string) node {
		t.Helper()
		n, ok := byKey(s.nodes)[key]
		if !ok {
			t.Fatal("no preview instance", key)
		}
		return n
	}
	records, _, _ := doc.JournalStatus()
	selectKey(t, s, kept.Key)
	s.execute(platform.KeyRight, false)
	const gridStep = .25
	keptAt := vec(kept.Position).Add(vec{gridStep, 0, 0})
	if n := at(kept.Key); n.kind != handEdited || n.local != keptAt || !doc.Dirty() {
		t.Fatal("hand edit", n, s.status)
	}
	if n, _, _ := doc.JournalStatus(); n != records+1 {
		t.Fatal("a hand edit is one journal step", n-records)
	}
	s.execute(platform.KeyZ, true)
	if n := at(kept.Key); n.kind != generated || n.local != vec(kept.Position) {
		t.Fatal("undo hand edit", n)
	}
	s.execute(platform.KeyY, true)
	selectKey(t, s, lost.Key)
	s.execute(platform.KeyDown, false)
	lostAt := vec(lost.Position).Add(vec{0, 0, gridStep})
	if at(kept.Key).local != keptAt || at(lost.Key).local != lostAt || at(lost.Key).kind != handEdited {
		t.Fatal("redo or second edit")
	}

	f := readGrove(t)
	moveClearing(f)
	g.write(f)
	s.hit(center(p.rows["clearing"]), g.size, false)
	s.execute(platform.KeyR, false)
	if c := p.report.Changes[0]; !slices.Contains(c.Cells, kept.Cell) || !slices.Contains(c.Cells, lost.Cell) {
		t.Fatal("the re-run did not reach the edited pines", c)
	}
	if n := at(kept.Key); n.kind != handEdited || n.local != keptAt || n.pose.Rotation != procgraph.Rotation(kept.Yaw) {
		t.Fatal("re-run lost a hand edit", n)
	}
	if n := at(lost.Key); n.kind != orphan || n.local != lostAt {
		t.Fatal("an edited pine the graph no longer makes must stay as an orphan", n)
	}

	// Saved with the scene, the edits survive a restart.
	s.execute(platform.KeyS, true)
	r := g.open()
	if n := byKey(r.nodes)[kept.Key]; n.kind != handEdited || n.local != keptAt {
		t.Fatal("reopened hand edit", n)
	}
	if n := byKey(r.nodes)[lost.Key]; n.kind != orphan || n.local != lostAt {
		t.Fatal("reopened orphan", n)
	}

	// Releasing the orphan removes it; undo brings it back. When the graph
	// makes the pine again, the edit applies to it again.
	selectKey(t, s, lost.Key)
	s.execute(platform.KeyDelete, false)
	if _, ok := byKey(s.nodes)[lost.Key]; ok {
		t.Fatal("released orphan still shown", s.status)
	}
	s.execute(platform.KeyZ, true)
	if at(lost.Key).kind != orphan {
		t.Fatal("undo release")
	}
	g.write(readGrove(t))
	s.hit(center(p.rows["clearing"]), g.size, false)
	s.execute(platform.KeyR, false)
	if n := at(lost.Key); n.kind != handEdited || n.local != lostAt {
		t.Fatal("regenerated pine lost its edit", n)
	}
	selectKey(t, s, lost.Key)
	s.execute(platform.KeyDelete, false)
	if n := at(lost.Key); n.kind != generated || n.local != vec(lost.Position) {
		t.Fatal("release returns the pine to the graph", n)
	}
}

// TestGraphBakeOneUndo bakes the preview, with a hand edit, into the
// scene. One undo restores the exact scene digest and the preview; redo
// bakes the same entities again. Play refuses the bake.
func TestGraphBakeOneUndo(t *testing.T) {
	_, s := newGrove(t, nil)
	p, doc := s.graph, s.scene.Document
	edited := p.gen.Instances()[0].Key
	selectKey(t, s, edited)
	s.execute(platform.KeyRight, false)
	prior := snapshotOf(t, s)
	records, _, _ := doc.JournalStatus()
	preview := slices.Clone(s.nodes)
	if len(preview) < 10 || preview[0].kind != handEdited {
		t.Fatal("preview", len(preview))
	}

	s.execute(platform.KeyB, true)
	baked := snapshotOf(t, s)
	if n, _, _ := doc.JournalStatus(); n != records+1 || bytes.Equal(baked, prior) {
		t.Fatal("bake must be one journal step", n-records, s.status)
	}
	if len(s.nodes) != len(preview) || len(doc.OpaqueEntities(procgraph.BakedComponent)) != len(preview) {
		t.Fatal("baked", len(s.nodes), "of", len(preview))
	}
	var want, got []string
	for _, n := range preview {
		want = append(want, fmt.Sprint(n.local, n.pose.Rotation, n.name[2:strings.LastIndex(n.name, "  ")]))
	}
	for _, n := range s.nodes {
		if n.kind != authored {
			t.Fatal("preview left after the bake", n.name)
		}
		got = append(got, fmt.Sprint(n.local, n.pose.Rotation, n.name))
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) || s.current().local != preview[0].local {
		t.Fatal("baked entities differ from the preview")
	}

	s.execute(platform.KeyZ, true)
	if !bytes.Equal(snapshotOf(t, s), prior) || !slices.Equal(ids(s.nodes), ids(preview)) {
		t.Fatal("one undo must remove the whole bake", s.status)
	}
	s.execute(platform.KeyY, true)
	if !bytes.Equal(snapshotOf(t, s), baked) {
		t.Fatal("redo must bake the same entities")
	}
	s.execute(platform.KeyZ, true)

	// Play runs on a copy; baking is refused, by key or directly.
	s.execute(keyPlay, false)
	if s.play == nil {
		t.Fatal("Play", s.status)
	}
	s.execute(platform.KeyB, true)
	if !strings.Contains(s.status, "stop Play") {
		t.Fatal("bake during Play", s.status)
	}
	if _, err := s.bake(); err == nil {
		t.Fatal("bake during Play")
	}
	s.execute(platform.KeyR, false)
	if !strings.Contains(s.status, "stop Play") {
		t.Fatal("re-run during Play", s.status)
	}
	s.execute(keyPlay, false)
	if !bytes.Equal(snapshotOf(t, s), prior) || !slices.Equal(ids(s.nodes), ids(preview)) {
		t.Fatal("Play changed the scene or the preview")
	}
}

func ids(nodes []node) []uuid.UUID {
	out := make([]uuid.UUID, len(nodes))
	for i, n := range nodes {
		out[i] = n.id
	}
	return out
}

func TestGraphTraceSelection(t *testing.T) {
	g, s := newGrove(t, nil)
	before := sha256.Sum256(snapshotOf(t, s))
	var key string
	for _, it := range s.graph.placed {
		if it.Output == "forest" && slices.ContainsFunc(s.graph.placed, func(p procgraph.Placed) bool {
			return p.Key != it.Key && p.Cell == it.Cell
		}) {
			key = it.Key
			break
		}
	}
	if key == "" {
		t.Fatal("no forest placements")
	}
	selectKey(t, s, key)
	for _, step := range []string{"forest", "trees/open", "trees/thin", "trees/grid", "forest"} {
		s.paint(g.size)
		found := false
		for _, b := range s.buttons {
			if b.field == "graph/trace" {
				found = true
				s.hit(center(b.bounds), g.size, false)
				break
			}
		}
		if !found || !strings.Contains(s.status, "/  "+step+"  ") || !strings.Contains(s.status, "cell ") || !strings.Contains(s.status, "seed ") {
			t.Fatal(step, found, s.status)
		}
		if step == "trees/grid" && (s.graph.node != "trees" || !strings.Contains(s.status, "spacing=spacing")) {
			t.Fatal(s.graph.node, s.status)
		}
		t.Log(s.status)
	}
	target, _ := s.graph.find(key)
	visible, outside := 0, 0
	for _, p := range s.graph.placed {
		if marked := s.graph.traceKeys[p.Key]; marked != (target.Cell == p.Cell && !p.Orphan) {
			t.Fatal("wrong cell highlight", p)
		} else if marked {
			visible++
		} else {
			outside++
		}
	}
	if visible < 2 || outside == 0 {
		t.Fatal(visible, outside)
	}
	st, _ := world.StoreOf(s.view.w)
	for _, hide := range []bool{false, true} {
		s.view.hideHighlight = hide
		if err := s.view.sync(&s.session); err != nil {
			t.Fatal(err)
		}
		for i, n := range s.nodes {
			if n.key == "" {
				continue
			}
			color := st.Get(s.view.cubes[i], gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Color
			blue := color == [4]float32{.08, .35, .74, 1}
			if blue != (!hide && i != s.selected && s.graph.traceKeys[n.key]) {
				t.Fatal("viewport", hide, n.key, color)
			}
		}
	}
	s.view.hideHighlight = false
	if before != sha256.Sum256(snapshotOf(t, s)) || s.scene.Document.Dirty() {
		t.Fatal("trace edited document")
	}
	s.execute(platform.KeyR, false)
	if s.graph.traceKey != "" || len(s.graph.trace.Nodes) != 0 || len(s.graph.traceKeys) != 0 {
		t.Fatal("stale trace after rerun")
	}
}
