package procgraph

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/procedural/graphfile"
)

func grove(t *testing.T) *File {
	t.Helper()
	data, err := os.ReadFile("../../examples/minimal/graphs/grove.procgraph")
	if err != nil {
		t.Fatal(err)
	}
	f, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestParseRejectsUnknownMembers(t *testing.T) {
	for _, src := range []string{
		`{"schema_version":1,"cell":4,"nodes":[],"outputs":[],"colour":1}`,
		`{"schema_version":2,"cell":4,"nodes":[],"outputs":[]}`,
		`{"schema_version":1,"unit":-1,"cell":4,"nodes":[],"outputs":[]}`,
		`{"schema_version":1,"cell":4,"nodes":[],"outputs":[]} {}`,
	} {
		if _, err := Parse([]byte(src)); err == nil {
			t.Fatal("accepted", src)
		}
	}
}

// TestCheckFirstInvalidEdge breaks the grove in several places at once and
// expects the first invalid edge in file order, with both node IDs and pin
// types, every time.
func TestCheckFirstInvalidEdge(t *testing.T) {
	if issue := Check(grove(t)); issue != nil {
		t.Fatal("grove is valid:", issue)
	}
	cases := []struct {
		name  string
		edit  func(f *File)
		want  Issue
		agree string // what the procedural compiler names for the same graph
	}{{
		name: "type",
		edit: func(f *File) {
			f.node("trees").Inputs[3] = "spacing" // scalar into the bounds pin
			f.node("rocks").Inputs[0] = "nowhere" // a later, second problem
		},
		want:  Issue{From: "spacing", To: "trees", Pin: "clear", Want: procedural.Bounds, Got: procedural.Scalar, Reason: "pin wants bounds, node gives scalar"},
		agree: `node "trees" pin "clear" wants bounds, but node "spacing" gives scalar`,
	}, {
		name: "subgraph first",
		edit: func(f *File) {
			f.node("trees").Inputs[3] = "spacing"
			f.Subgraphs[0].Nodes[1].Inputs[1] = "clear" // bounds into thin's keep
		},
		want:  Issue{From: "spread/clear", To: "spread/thin", Pin: "keep", Want: procedural.Scalar, Got: procedural.Bounds, Reason: "pin wants scalar, node gives bounds"},
		agree: `node "spread/thin" pin "keep" wants scalar, but node "spread/clear" gives bounds`,
	}, {
		name: "through a subgraph",
		edit: func(f *File) {
			f.node("rocks").Inputs[0] = "forest" // instances into points
		},
		want:  Issue{From: "forest", To: "rocks", Pin: "points", Want: procedural.Points, Got: procedural.Instances, Reason: "pin wants points, node gives instances"},
		agree: `node "rocks" pin "points" wants points, but node "forest" gives instances`,
	}, {
		name: "missing",
		edit: func(f *File) {
			f.node("scree").Inputs[1] = "pebbles"
		},
		want:  Issue{From: "pebbles", To: "scree", Pin: "spacing", Want: procedural.Scalar, Reason: "no such node"},
		agree: `node "scree": missing input "pebbles"`,
	}, {
		name: "cycle",
		edit: func(f *File) {
			f.Nodes = append(f.Nodes,
				graphfile.Node{ID: "loop", Op: "thin", Inputs: []string{"back", "keep"}},
				graphfile.Node{ID: "back", Op: "thin", Inputs: []string{"loop", "keep"}})
		},
		want:  Issue{From: "back", To: "loop", Pin: "points", Want: procedural.Points, Got: procedural.Points, Reason: "closes a cycle"},
		agree: "cycle: loop -> back -> loop",
	}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := grove(t)
			c.edit(f)
			for range 3 {
				issue := Check(f)
				if issue == nil || *issue != c.want {
					t.Fatalf("got %+v, want %+v", issue, c.want)
				}
			}
			if _, err := procedural.CompileLayout(f.layout(f.Outputs)); err == nil || !strings.Contains(err.Error(), c.agree) {
				t.Fatalf("compiler says %v, want %q", err, c.agree)
			}
		})
	}
	f := grove(t)
	f.node("forest").Op = "pines"
	if issue := Check(f); issue == nil || issue.Edge() || issue.To != "forest" {
		t.Fatal("unknown op", issue)
	}
	f = grove(t)
	f.Outputs = []string{"stones"}
	if issue := Check(f); issue == nil || issue.To != "stones" || !strings.Contains(issue.Reason, "gives scalar") {
		t.Fatal("scalar output", issue)
	}
}

func TestDownstream(t *testing.T) {
	f := grove(t)
	for id, want := range map[string][]string{
		"clearing": {"forest"}, "stones": {"rocks"}, "area": {"forest", "rocks"}, "rocks": {"rocks"},
	} {
		if got, err := f.Downstream(id); err != nil || !slices.Equal(got, want) {
			t.Fatal(id, got, err)
		}
	}
	if _, err := f.Downstream("spread/thin"); err == nil {
		t.Fatal("subgraph member as a branch root")
	}
}

func cellsOf(f *File, b graphfile.Box) map[procedural.Cell]bool {
	out := map[procedural.Cell]bool{}
	for x := floorDiv(b.Min[0], f.Cell); x <= floorDiv(b.Max[0]-1, f.Cell); x++ {
		for z := floorDiv(b.Min[2], f.Cell); z <= floorDiv(b.Max[2]-1, f.Cell); z++ {
			out[procedural.Cell{X: x, Z: z}] = true
		}
	}
	return out
}

func byOutput(in []Instance, output string) []Instance {
	return slices.DeleteFunc(slices.Clone(in), func(i Instance) bool { return i.Output != output })
}

// TestRerunBranch moves the clearing, which only the forest uses, and
// counts what each re-run evaluates and changes.
func TestRerunBranch(t *testing.T) {
	ctx := context.Background()
	f := grove(t)
	g, r, err := New(ctx, f, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Changes) != 2 || len(r.Changes[0].Cells) != 16 || len(r.Changes[1].Cells) != 16 || r.Changes[0].Added == 0 || r.Changes[1].Added == 0 {
		t.Fatalf("first run %+v", r)
	}
	before := g.Instances()
	again, _, _ := New(ctx, f, 7)
	if !reflect.DeepEqual(again.Instances(), before) {
		t.Fatal("generation is not repeatable")
	}

	old := *f.node("clearing").Bounds
	moved := grove(t)
	*moved.node("clearing").Bounds = graphfile.Box{Min: [3]int32{1, 0, 1}, Max: [3]int32{7, 1, 7}}
	*moved.node("stones").Scalar = 4 // edited too, but in another branch
	r, err = g.Rerun(ctx, moved, "clearing")
	if err != nil {
		t.Fatal(err)
	}
	want := cellsOf(f, old)
	for c := range cellsOf(f, *moved.node("clearing").Bounds) {
		want[c] = true
	}
	if len(r.Changes) != 1 || r.Changes[0].Output != "forest" || r.Changes[0].Rebuilt || r.Changes[0].Total != 16 || len(r.Changes[0].Cells) != len(want) || len(want) != 7 {
		t.Fatalf("re-run %+v, want forest over %d cells", r, len(want))
	}
	for _, c := range r.Changes[0].Cells {
		if !want[c] {
			t.Fatal("evaluated a cell the clearing does not reach", c)
		}
	}
	after := g.Instances()
	if !reflect.DeepEqual(byOutput(after, "rocks"), byOutput(before, "rocks")) {
		t.Fatal("rocks changed without being re-run")
	}
	ch := r.Changes[0]
	if ch.Added == 0 || ch.Removed == 0 || ch.Moved != 0 {
		t.Fatalf("moving the clearing should open one area and fill another: %+v", ch)
	}
	// Outside the evaluated cells the forest is exactly as it was.
	outside := func(in []Instance) []Instance {
		return slices.DeleteFunc(byOutput(in, "forest"), func(i Instance) bool { return want[i.Cell] })
	}
	if !reflect.DeepEqual(outside(after), outside(before)) || len(outside(before)) == 0 {
		t.Fatal("forest changed outside the reached cells")
	}

	// Re-running the same branch again evaluates nothing; the rocks
	// branch picks up its own edit, over every cell since spacing is a
	// scalar.
	if r, err = g.Rerun(ctx, moved, "forest"); err != nil || len(r.Changes) != 1 || len(r.Changes[0].Cells) != 0 {
		t.Fatalf("idle re-run %+v %v", r, err)
	}
	if r, err = g.Rerun(ctx, moved, "stones"); err != nil || len(r.Changes) != 1 || r.Changes[0].Output != "rocks" || len(r.Changes[0].Cells) != 16 {
		t.Fatalf("rocks re-run %+v %v", r, err)
	}
	fresh, _, _ := New(ctx, moved, 7)
	if !reflect.DeepEqual(g.Instances(), fresh.Instances()) {
		t.Fatal("incremental result differs from a fresh run")
	}

	// A new op changes the branch's shape: it runs whole.
	oak := grove(t)
	*oak.node("clearing").Bounds = *moved.node("clearing").Bounds
	*oak.node("stones").Scalar = 4
	oak.node("forest").Op = "place:oak"
	if r, err = g.Rerun(ctx, oak, "forest"); err != nil || !r.Changes[0].Rebuilt || len(r.Changes[0].Cells) != 16 || r.Changes[0].Moved != len(byOutput(g.Instances(), "forest")) {
		t.Fatalf("rebuild %+v %v", r, err)
	}

	// An invalid graph changes nothing.
	keep := g.Instances()
	bad := grove(t)
	bad.node("trees").Inputs[3] = "spacing"
	if _, err := g.Rerun(ctx, bad, "clearing"); err == nil || !reflect.DeepEqual(g.Instances(), keep) {
		t.Fatal("invalid graph re-ran", err)
	}
	var issue *Issue
	if _, err := g.Rerun(ctx, bad, "clearing"); !asIssue(err, &issue) || issue.To != "trees" {
		t.Fatal(err)
	}
}

func asIssue(err error, out **Issue) bool {
	i, ok := err.(*Issue)
	*out = i
	return ok
}

func TestComposeKeepsHandEdits(t *testing.T) {
	run := []Instance{
		{Key: "forest/1,1", Output: "forest", Asset: "pine", Position: [3]float32{.5, 0, .5}, Yaw: 10},
		{Key: "forest/4,1", Output: "forest", Asset: "pine", Position: [3]float32{2, 0, .5}, Yaw: 20},
		{Key: "forest/7,1", Output: "forest", Asset: "pine", Position: [3]float32{3.5, 0, .5}, Yaw: 30},
	}
	a := Attachment{Source: "graphs/grove.procgraph", Seed: 7, Overrides: map[string]Override{
		"forest/4,1": {Asset: "oak", Position: [3]float32{9, 0, 9}, Yaw: 99},
		"forest/9,9": {Asset: "pine", Position: [3]float32{-1, 0, -1}, Yaw: 45},
	}}
	got := Compose(run, a, map[string]bool{"forest/7,1": true})
	want := []Placed{
		{Instance: run[0]},
		{Instance: Instance{Key: "forest/4,1", Output: "forest", Asset: "pine", Position: [3]float32{9, 0, 9}, Yaw: 20}, Overridden: true},
		{Instance: Instance{Key: "forest/9,9", Asset: "pine", Position: [3]float32{-1, 0, -1}, Yaw: 45}, Overridden: true, Orphan: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	data, err := a.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	back, err := ParseAttachment(data)
	if err != nil || !reflect.DeepEqual(back, a) {
		t.Fatal(back, err)
	}
	for _, src := range []string{`{"source":"../grove.procgraph"}`, `{"source":"graphs/grove.json"}`, `{"source":"graphs/grove.procgraph","colour":1}`} {
		if _, err := ParseAttachment([]byte(src)); err == nil {
			t.Fatal("accepted", src)
		}
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil || raw["seed"] != float64(7) {
		t.Fatal(string(data))
	}
}

func TestTraceAndAtomicRerun(t *testing.T) {
	f := grove(t)
	g, _, err := New(t.Context(), f, 42)
	if err != nil {
		t.Fatal(err)
	}
	before := g.Instances()
	for _, item := range before {
		tr, err := g.Trace(t.Context(), item.Key, 256)
		if err != nil || tr.Seed != 42 || tr.Output != item.Output || *tr.Cell != item.Cell {
			t.Fatal(item, tr, err)
		}
		last := tr.Nodes[len(tr.Nodes)-1]
		p := last.Point
		if p == nil || [3]float32{float32(p.X) * f.Unit, float32(p.Y) * f.Unit, float32(p.Z) * f.Unit} != item.Position || p.Yaw != item.Yaw || last.Asset != item.Asset {
			t.Fatal(item, last)
		}
	}
	if _, err := g.Trace(t.Context(), "orphan", 256); err == nil {
		t.Fatal("traced missing item")
	}
	bad := grove(t)
	*bad.node("keep").Scalar = 0   // successful first branch drops every tree
	*bad.node("stones").Scalar = 0 // second branch fails during evaluation
	r, err := g.Rerun(t.Context(), bad, "area")
	if err == nil || !strings.Contains(err.Error(), "spacing") || len(r.Changes) != 0 || !slices.Equal(g.Instances(), before) {
		t.Fatalf("partial rerun: %v %v", r, err)
	}
	// Reverting the edit must not leave any pending constant on either branch.
	r, err = g.Rerun(t.Context(), f, "area")
	if err != nil || len(r.Changes) != 2 || !slices.Equal(g.Instances(), before) {
		t.Fatal(r, err)
	}
	for _, change := range r.Changes {
		if len(change.Cells) != 0 {
			t.Fatal("abandoned constants survived", change)
		}
	}
	*bad.node("stones").Scalar = 3
	if _, err := g.Rerun(t.Context(), bad, "area"); err != nil {
		t.Fatal(err)
	}
	want, _, err := New(t.Context(), bad, 42)
	if err != nil || !slices.Equal(g.Instances(), want.Instances()) {
		t.Fatal("retry differs", err)
	}
}
