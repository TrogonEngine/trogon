package graphedit

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/environment/procedural"
)

var update = flag.Bool("update", false, "rewrite the comparison goldens")

// No test may reach a provider or the network: comparisons are local, and
// every proposal comes from a recorded fixture.
func TestMain(m *testing.M) {
	os.Setenv("PATH", "")
	http.DefaultTransport = noNetwork{}
	os.Exit(m.Run())
}

type noNetwork struct{}

func (noNetwork) RoundTrip(r *http.Request) (*http.Response, error) {
	panic("test attempted a network request to " + r.URL.Host)
}

func TestNoNetworkImports(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			if path == "net" || strings.HasPrefix(path, "net/") || path == "crypto/tls" || path == "os/exec" {
				t.Errorf("%s imports %s", name, path)
			}
		}
	}
}

func read(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func grove(t *testing.T) *Graph {
	t.Helper()
	g, err := ParseGraph(read(t, "grove.json"))
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func propose(t *testing.T, g *Graph, file string) *Proposal {
	t.Helper()
	p, err := ParseProposal(read(t, filepath.Join("proposals", file)), g)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// Recorded proposals against testdata/grove.json. A nil kind means the
// proposal is valid.
var fixtures = []struct {
	file  string
	kind  Kind
	nodes []string
	want  string
}{
	{"valid-params.json", "", nil, ""},
	{"valid-edge.json", "", nil, ""},
	{"cancelled.json", "", nil, ""},
	{"stale.json", Stale, nil, "graph changed"},
	{"out-of-range.json", OutOfRange, []string{"keep", "spacing"}, "spacing = 0 outside 1..1048576 for scatter pin spacing of grid; keep = 1500 outside 0..1000 for thin pin keep of thinned"},
	{"empty-bounds.json", OutOfRange, []string{"clearing"}, "empty"},
	{"unknown-node.json", UnknownNode, []string{"lake"}, "no such node"},
	{"unknown-pin.json", UnknownPin, []string{"forest"}, `place has no pin "area"`},
	{"invalid-edge-type.json", InvalidGraph, []string{"clearing", "thinned"}, `node "thinned" pin "keep" wants scalar, but node "clearing" gives bounds`},
	{"invalid-edge-cycle.json", InvalidGraph, []string{"open", "thinned"}, "cycle: "},
	{"invalid-edge-missing.json", UnknownNode, []string{"lake", "rocks"}, `no node "lake"`},
}

func TestRecordedProposals(t *testing.T) {
	for _, tc := range fixtures {
		t.Run(tc.file, func(t *testing.T) {
			g := grove(t)
			before := g.Digest()
			p, err := ParseProposal(read(t, filepath.Join("proposals", tc.file)), g)
			if g.Digest() != before {
				t.Fatal("validation changed the graph")
			}
			if tc.kind == "" {
				if err != nil {
					t.Fatal(err)
				}
				if p.Preview().Base != before || p.Preview().Graph == before {
					t.Errorf("preview = %+v", p.Preview())
				}
				return
			}
			var r *Rejection
			if !errors.As(err, &r) || p != nil {
				t.Fatalf("got %v, want a %s rejection", err, tc.kind)
			}
			if r.Kind != tc.kind || !slices.Equal(r.Nodes, tc.nodes) || !strings.Contains(r.Detail, tc.want) {
				t.Errorf("got %s %q %q, want %s %q containing %q", r.Kind, r.Nodes, r.Detail, tc.kind, tc.nodes, tc.want)
			}
		})
	}
}

// The bounds Graph enforces are the ones the procedural ops enforce when
// they run, so a proposal that passes validation does not fail on a
// parameter later.
func TestRangesMatchProcedural(t *testing.T) {
	area := procedural.Value{Type: procedural.Bounds, Box: procedural.Box{Max: [3]int32{4, 1, 4}}}
	pts := procedural.Value{Type: procedural.Points}
	for _, tc := range []struct {
		op   procedural.Op
		pin  string
		args func(int64) []procedural.Value
	}{
		{procedural.Scatter, "spacing", func(v int64) []procedural.Value {
			return []procedural.Value{area, {Type: procedural.Scalar, Scalar: v}}
		}},
		{procedural.Thin, "keep", func(v int64) []procedural.Value {
			return []procedural.Value{pts, {Type: procedural.Scalar, Scalar: v}}
		}},
	} {
		r, ok := ParamRange(tc.op.Name, tc.pin)
		if !ok {
			t.Fatalf("no range for %s.%s", tc.op.Name, tc.pin)
		}
		for v, accept := range map[int64]bool{r.Min - 1: false, r.Min: true, r.Max: true, r.Max + 1: false} {
			if _, err := tc.op.Eval(procedural.Context{}, tc.args(v)); (err == nil) != accept {
				t.Errorf("%s %s=%d: procedural says %v, range %v", tc.op.Name, tc.pin, v, err, r)
			}
		}
	}
	for _, o := range []procedural.Op{procedural.Scatter, procedural.Thin, procedural.Exclude, procedural.Place("place:pine", "pine")} {
		for _, p := range o.In {
			if _, ok := ParamRange(o.Name, p.Name); ok != (p.Type == procedural.Scalar) {
				t.Errorf("%s.%s: range declared %t", o.Name, p.Name, ok)
			}
		}
	}
}

func TestRejectMalformedProposal(t *testing.T) {
	g := grove(t)
	base := g.Digest()
	edit := func(rest string) string { return `{"base":"` + base + `","author":"codex",` + rest + `}` }
	keep := `"set":[{"node":"keep","scalar":550}]`
	for _, tc := range []struct{ data, want string }{
		{edit(`"set":[]`), "1 to 64 changes"},
		{edit(`"set":[{"node":"keep","scalar":700}]`), "changes nothing"},
		{edit(`"connect":[{"node":"forest","pin":"points","from":"open"}]`), "changes nothing"},
		{edit(`"set":[{"node":"keep","scalar":550},{"node":"keep","scalar":600}]`), "set twice"},
		{edit(`"set":[{"node":"keep","bounds":{"min":[0,0,0],"max":[1,1,1]}}]`), "value type"},
		{edit(`"set":[{"node":"keep"}]`), "exactly one"},
		{edit(`"set":[{"node":"keep","scalar":null}]`), "exactly one"},
		{edit(`"set":[{"node":"keep","scalar":1.5}]`), "known fields"},
		{edit(`"set":[{"node":"grid","scalar":3}]`), "only constants"},
		{edit(`"connect":[{"node":"keep","pin":"points","from":"grid"}]`), "constant has no pin"},
		{edit(`"connect":[{"node":"forest","pin":"points","from":"open"},{"node":"forest","pin":"points","from":"thinned"}]`), "connected twice"},
		{edit(keep + `,"approval":{"digest":"x"}`), "known fields"},
		{edit(keep + `,"author":"claude"`), "known fields"},
		{strings.Replace(edit(keep), `"codex"`, `""`, 1), "author"},
		{strings.Replace(edit(keep), `"codex"`, `"co\ndex"`, 1), "author"},
		{strings.Replace(edit(keep), base, strings.ToUpper(base), 1), "graph digest"},
		{strings.Replace(edit(keep), base, "", 1), "graph digest"},
		{edit(keep) + edit(keep), "known fields"},
		{strings.Repeat(" ", MaxProposalBytes) + edit(keep), "16 KiB"},
		{"null", "graph digest"},
		{"", "known fields"},
	} {
		p, err := ParseProposal([]byte(tc.data), g)
		var r *Rejection
		if p != nil || !errors.As(err, &r) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%.100s: got %v, want error containing %q", tc.data, err, tc.want)
		}
	}
	if g.Digest() != base {
		t.Error("rejected proposals changed the graph")
	}
}

func TestRejectInvalidGraph(t *testing.T) {
	good := string(read(t, "grove.json"))
	for _, tc := range []struct{ old, new, want string }{
		{`"schema_version": 1`, `"schema_version": 2`, "schema_version"},
		{`"cell": 32`, `"cell": 0`, "cell size"},
		{`"outputs": ["forest", "rocks"]`, `"outputs": []`, "no outputs"},
		{`"outputs": ["forest", "rocks"]`, `"outputs": ["area"]`, "points or instances"},
		{`"outputs": ["forest", "rocks"]`, `"outputs": ["keep"]`, "points or instances"},
		{`"outputs": ["forest", "rocks"]`, `"outputs": ["lake"]`, `missing output "lake"`},
		{`"op": "place:rock"`, `"op": "place:"`, "unknown op"},
		{`"op": "place:rock"`, `"op": "shell"`, "unknown op"},
		{`"scalar": 700`, `"scalar": 7000`, "outside 0..1000"},
		{`"scalar": 8}`, `"scalar": 8, "bounds": {"min":[0,0,0],"max":[1,1,1]}}`, "a constant"},
		{`{"id": "keep"`, `{"id": "spacing"`, "duplicate node ID"},
		{`"id": "keep"`, `"id": "a/b"`, "invalid node ID"},
		{`"region"`, `"subgraphs": [], "region"`, "unknown"},
		{`"inputs": ["stones"]`, `"inputs": ["rocks"]`, "cycle: rocks -> rocks"},
		{`"region": {"min": [-64, 0, -64], "max": [64, 1, 64]}`, `"region": {"min": [0, 0, 0], "max": [0, 1, 0]}`, "empty region"},
	} {
		if !strings.Contains(good, tc.old) {
			t.Fatalf("fixture lacks %q", tc.old)
		}
		bad := strings.Replace(good, tc.old, tc.new, 1)
		if _, err := ParseGraph([]byte(bad)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", tc.new, err, tc.want)
		}
	}
}

// Each valid fixture compares to the same golden on every worker count,
// on a fresh bench and on one that reuses the current graph's runs.
func TestCompareGolden(t *testing.T) {
	g := grove(t)
	shared := &Bench{}
	for _, file := range []string{"valid-params.json", "valid-edge.json"} {
		p := propose(t, g, file)
		var first *Comparison
		for _, b := range []*Bench{{Workers: 1}, {Workers: 3}, {Workers: 16}, {}, shared, shared} {
			c, err := b.Compare(t.Context(), g, p)
			if err != nil {
				t.Fatal(err)
			}
			if !c.Complete() || len(c.Seeds) != len(Seeds) {
				t.Fatalf("incomplete comparison %+v", c)
			}
			if first == nil {
				first = c
			} else if !reflect.DeepEqual(c, first) {
				t.Fatalf("workers %d changed the result:\n%s\nwant\n%s", b.Workers, c, first)
			}
		}
		golden := filepath.Join("testdata", "compare", strings.TrimSuffix(file, ".json")+".golden")
		got := p.Preview().String() + first.String()
		if *update {
			if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if want := string(read(t, filepath.Join("compare", filepath.Base(golden)))); got != want {
			t.Errorf("%s:\n%s\nwant\n%s", file, got, want)
		}
	}
}

func TestCompareCountsChanges(t *testing.T) {
	g := grove(t)
	c, err := new(Bench).Compare(t.Context(), g, propose(t, g, "valid-edge.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range c.Seeds {
		forest, rocks := s.Outputs[0], s.Outputs[1]
		// Dropping the clearing only adds the pines inside it, which
		// lie in the four cells around the origin.
		if forest.Removed != 0 || forest.Added == 0 || forest.After != forest.Before+forest.Added ||
			s.CellsChanged == 0 || s.CellsChanged > 4 || s.Cells != 16 {
			t.Errorf("seed %d: %+v", s.Seed, s)
		}
		if rocks.Added != 0 || rocks.Removed != 0 || rocks.BeforeDigest != rocks.AfterDigest {
			t.Errorf("seed %d: rocks changed %+v", s.Seed, rocks)
		}
	}
	if added, removed := multisetDiff([]string{"a", "a", "b", "d"}, []string{"a", "c", "d", "d"}); added != 2 || removed != 2 {
		t.Errorf("multisetDiff = +%d -%d", added, removed)
	}
}

// state digests everything a comparison must leave alone: the graph, the
// scene's generated content and the bench's cached runs.
type state struct{ graph, scene, cache string }

func snapshot(t *testing.T, g *Graph, scene *procedural.Cells, b *Bench) state {
	t.Helper()
	var buf bytes.Buffer
	encodeValues(&buf, scene.Result())
	var cache []string
	if b.cache != nil {
		cache = append(cache, b.cache.graph)
		for _, seed := range slices.Sorted(func(yield func(uint64) bool) {
			for s := range b.cache.runs {
				if !yield(s) {
					return
				}
			}
		}) {
			r := b.cache.runs[seed]
			line := fmt.Sprint(seed, r.cells, r.sums)
			for _, o := range r.outputs {
				line += fmt.Sprint(o.count, o.digest, o.items)
			}
			cache = append(cache, line)
		}
	}
	return state{graph: g.Digest(), scene: fmt.Sprintf("%x", buf.Bytes()), cache: strings.Join(cache, "\n")}
}

// liveScene generates the current graph as the editor's preview would, at
// the scene's seed.
func liveScene(t *testing.T, g *Graph) *procedural.Cells {
	t.Helper()
	plan, err := procedural.CompileLayout(g.layout())
	if err != nil {
		t.Fatal(err)
	}
	cells, err := plan.Cells(7, g.Cell, g.Region.Bounds())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cells.Update(t.Context(), 0); err != nil {
		t.Fatal(err)
	}
	return cells
}

func TestCancelledComparison(t *testing.T) {
	g := grove(t)
	scene := liveScene(t, g)
	p := propose(t, g, "cancelled.json")
	for _, tc := range []struct {
		name   string
		primed bool
		stop   int // cancel after this many seeds; 0 cancels before the start
	}{
		{"before start", false, 0},
		{"mid comparison", false, 3},
		{"mid comparison with cached runs", true, 5},
		{"after the last seed", true, len(Seeds)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &Bench{Workers: 4}
			if tc.primed {
				if _, err := b.Compare(t.Context(), g, propose(t, g, "valid-params.json")); err != nil {
					t.Fatal(err)
				}
			}
			before := snapshot(t, g, scene, b)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var seen []int
			b.Progress = func(done, total int) {
				seen = append(seen, done)
				if done == tc.stop {
					cancel()
				}
			}
			if tc.stop == 0 {
				cancel()
			}
			c, err := b.Compare(ctx, g, p)
			if !errors.Is(err, context.Canceled) || c == nil || !c.Cancelled || c.Complete() || c.Seeds != nil || c.Digest != "" {
				t.Fatalf("got %+v, %v; want a cancelled comparison with no rows", c, err)
			}
			if len(seen) != tc.stop {
				t.Errorf("progress %v after cancelling at %d", seen, tc.stop)
			}
			if !strings.Contains(c.String(), "cancelled; no result") {
				t.Errorf("report = %q", c.String())
			}
			if after := snapshot(t, g, scene, b); after != before {
				t.Errorf("cancelled comparison changed state:\nbefore %+v\nafter  %+v", before, after)
			}
			// The scene's cells hold nothing new to evaluate.
			if redone, err := scene.Update(t.Context(), 0); err != nil || len(redone) != 0 {
				t.Errorf("scene update = %v, %v", redone, err)
			}
			// The same bench completes the comparison once allowed to.
			b.Progress = nil
			full, err := b.Compare(t.Context(), g, p)
			if err != nil || !full.Complete() {
				t.Fatalf("rerun = %v", err)
			}
			want, _ := new(Bench).Compare(t.Context(), g, p)
			if !reflect.DeepEqual(full, want) {
				t.Error("rerun after a cancel differs from a fresh comparison")
			}
		})
	}
}

// Validation stops a proposal whose base no longer matches, and so do
// Compare and Approve when the graph changed after validation.
func TestStaleAfterGraphChanges(t *testing.T) {
	g := grove(t)
	first, second := propose(t, g, "valid-params.json"), propose(t, g, "valid-edge.json")
	edited, err := first.Approve(Approval{Digest: first.Preview().Digest}, g)
	if err != nil {
		t.Fatal(err)
	}
	next, err := ParseGraph(edited)
	if err != nil {
		t.Fatal(err)
	}
	if next.Digest() != first.Preview().Graph {
		t.Fatal("approved graph differs from the previewed digest")
	}
	var r *Rejection
	if _, err := new(Bench).Compare(t.Context(), next, second); !errors.As(err, &r) || r.Kind != Stale {
		t.Errorf("compare on changed graph = %v", err)
	}
	if _, err := second.Approve(Approval{Digest: second.Preview().Digest}, next); !errors.As(err, &r) || r.Kind != Stale {
		t.Errorf("approve on changed graph = %v", err)
	}
	if _, err := ParseProposal(read(t, "proposals/valid-edge.json"), next); !errors.As(err, &r) || r.Kind != Stale {
		t.Errorf("parse on changed graph = %v", err)
	}
}

// A proposal exposes only its preview and the approval gate. It has no
// exported fields to fill from a reply and nothing that runs, saves or
// applies.
func TestProposalIsInert(t *testing.T) {
	typ := reflect.TypeFor[Proposal]()
	for i := range typ.NumField() {
		if typ.Field(i).IsExported() {
			t.Errorf("exported field %s", typ.Field(i).Name)
		}
	}
	var methods []string
	for m := range reflect.TypeFor[*Proposal]().Methods() {
		methods = append(methods, m.Name)
	}
	if !slices.Equal(methods, []string{"Approve", "Preview"}) {
		t.Errorf("methods = %v", methods)
	}
	g := grove(t)
	p := propose(t, g, "valid-params.json")
	if b, err := json.Marshal(p); err == nil {
		t.Errorf("serialized a proposal: %s", b)
	}
	pv := p.Preview()
	if pv.String() != string(read(t, "compare/valid-params.golden"))[:len(pv.String())] {
		t.Errorf("preview = %s", pv)
	}
	pv.Changes[0] = "edited"
	if p.Preview().Changes[0] == "edited" {
		t.Error("preview shares state with the proposal")
	}
	for _, bad := range []string{"", strings.Repeat("0", 64), strings.ToUpper(pv.Digest), pv.Graph, pv.Base} {
		if _, err := p.Approve(Approval{Digest: bad}, g); err == nil {
			t.Errorf("approved digest %q", bad)
		}
	}
	if _, err := p.Approve(Approval{Digest: pv.Digest}, nil); err == nil {
		t.Error("approved without a current graph")
	}
	data, err := p.Approve(Approval{Digest: pv.Digest}, g)
	if err != nil {
		t.Fatal(err)
	}
	if g.Digest() != pv.Base {
		t.Error("approval changed the current graph")
	}
	data[0] = 'x'
	if again, _ := p.Approve(Approval{Digest: pv.Digest}, g); again[0] != '{' {
		t.Error("approved bytes alias the proposal")
	}
	var zero *Proposal
	if _, err := zero.Approve(Approval{Digest: "x"}, g); err == nil {
		t.Error("approved nil proposal")
	}
	if _, err := new(Proposal).Approve(Approval{}, g); err == nil {
		t.Error("approved empty proposal")
	}
	if _, err := new(Bench).Compare(t.Context(), g, new(Proposal)); err == nil {
		t.Error("compared an empty proposal")
	}
}

// The digest names the edit, not the order its changes were listed in,
// and covers the author.
func TestProposalDigest(t *testing.T) {
	g := grove(t)
	base := g.Digest()
	a := `{"base":"` + base + `","author":"codex","set":[{"node":"keep","scalar":550},{"node":"spacing","scalar":6}]}`
	b := `{"base":"` + base + `","author":"codex","set":[{"node":"spacing","scalar":6},{"node":"keep","scalar":550}]}`
	c := strings.Replace(a, "codex", "claude", 1)
	pa, err := ParseProposal([]byte(a), g)
	if err != nil {
		t.Fatal(err)
	}
	pb, _ := ParseProposal([]byte(b), g)
	pc, _ := ParseProposal([]byte(c), g)
	if pa.Preview().Digest != pb.Preview().Digest || pa.Preview().Digest == pc.Preview().Digest || pa.Preview().Graph != pc.Preview().Graph {
		t.Errorf("digests %s %s %s", pa.Preview().Digest, pb.Preview().Digest, pc.Preview().Digest)
	}
}

func TestBenchSeeds(t *testing.T) {
	g := grove(t)
	p := propose(t, g, "valid-params.json")
	for _, seeds := range [][]uint64{{}, {1, 1}, make([]uint64, MaxSeeds+1)} {
		if _, err := (&Bench{Seeds: seeds}).Compare(t.Context(), g, p); err == nil {
			t.Errorf("compared on seeds %v", seeds)
		}
	}
	c, err := (&Bench{Seeds: []uint64{34, 1}}).Compare(t.Context(), g, p)
	if err != nil || len(c.Seeds) != 2 || c.Seeds[0].Seed != 34 {
		t.Fatalf("custom seeds = %+v %v", c, err)
	}
	full, _ := new(Bench).Compare(t.Context(), g, p)
	if !reflect.DeepEqual(c.Seeds[1], full.Seeds[0]) {
		t.Error("seed 1 differs with other seeds around it")
	}
}
