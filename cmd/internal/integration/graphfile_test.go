package integration_test

import (
	"bytes"
	"os"
	"reflect"
	"testing"

	"github.com/trogonengine/trogon/authoring/agents/graphedit"
	"github.com/trogonengine/trogon/authoring/editor/design/procgraph"
	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/procedural/graphfile"
)

func TestGraphProposalMatchesStudio(t *testing.T) {
	src, err := os.ReadFile("../../../authoring/agents/graphedit/testdata/grove.json")
	if err != nil {
		t.Fatal(err)
	}
	g, err := graphedit.ParseGraph(src)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := g.Encode()
	if err != nil {
		t.Fatal(err)
	}
	f, err := procgraph.Parse(canonical)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.Nodes, g.Nodes) || f.Region != g.Region {
		t.Fatal("decoded graphs differ")
	}
	const seed = 7
	gen, _, err := procgraph.New(t.Context(), f, seed)
	if err != nil {
		t.Fatal(err)
	}
	layout := procedural.Layout{Outputs: g.Outputs}
	layout.Nodes = graphfile.Calls(&layout, g.Nodes)
	plan, err := procedural.CompileLayout(layout)
	if err != nil {
		t.Fatal(err)
	}
	cells, err := plan.Cells(seed, g.Cell, g.Region.Bounds())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cells.Update(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	type placement struct {
		output, asset string
		position      [3]float32
		yaw           int32
	}
	want := map[placement]int{}
	for i, result := range cells.Result() {
		for _, p := range result.Instances {
			want[placement{g.Outputs[i], p.Asset, [3]float32{float32(p.X), float32(p.Y), float32(p.Z)}, p.Yaw}]++
		}
	}
	if len(want) == 0 {
		t.Fatal("fixture generated no placements")
	}
	for _, p := range gen.Instances() {
		key := placement{p.Output, p.Asset, p.Position, p.Yaw}
		if want[key] == 0 {
			t.Fatalf("unexpected placement %+v", p)
		}
		want[key]--
		if want[key] == 0 {
			delete(want, key)
		}
	}
	if len(want) > 0 {
		t.Fatalf("Studio missed %d placements", len(want))
	}
	for _, extra := range []string{`"unit":2,`, `"subgraphs":[],`} {
		extended := bytes.Replace(src, []byte("{"), []byte("{"+extra), 1)
		if _, err := procgraph.Parse(extended); err != nil {
			t.Fatal(err)
		}
		if _, err := graphedit.ParseGraph(extended); err == nil {
			t.Errorf("proposal accepted Studio field %s", extra)
		}
	}
}
