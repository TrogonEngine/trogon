package behave_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/exact/exacttest"
	"github.com/trogonengine/trogon/simulation/ai/behave"
)

// robot is a game object that writes down what its tree does.
type robot struct {
	log     []string
	answers map[string][]behave.Status // of "ask", then Success
}

type tick = behave.Tick[*robot]

func library() *behave.Library[*robot] {
	lib := behave.NewLibrary[*robot]()
	// work runs for ticks and logs its start, end and stop.
	lib.ActionWith("work", func(a *behave.Args) behave.Task[*robot] {
		name, ticks := a.Input[int]("id"), a.Input("ticks", 1)
		return behave.Task[*robot]{
			Run: func(t tick) behave.Status {
				if t.First() {
					t.Game.log = append(t.Game.log, fmt.Sprintf("start %d", t.Read(name)))
				}
				if t.Elapsed()+1 < uint64(t.Read(ticks)) {
					return behave.Running
				}
				t.Game.log = append(t.Game.log, fmt.Sprintf("end %d", t.Read(name)))
				return behave.Success
			},
			Stop: func(t tick) {
				t.Game.log = append(t.Game.log, fmt.Sprintf("stop %d after %d", t.Read(name), t.Elapsed()))
			},
		}
	})
	lib.Action("fail", func(tick) behave.Status { return behave.Failure })
	return lib
}

func work(id, ticks int) behave.Node {
	return behave.Do("work", behave.With{"id": id, "ticks": ticks})
}

var board = []behave.Entry{{Name: "a", Type: "bool"}, {Name: "b", Type: "bool"}, {Name: "n", Type: "int"}}

func compile(t testing.TB, root behave.Node) *behave.Tree[*robot] {
	t.Helper()
	tree, err := behave.Spec{Board: board, Root: root}.Compile(library())
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// play steps a tree and returns each tick's status and what was logged. set
// changes the board before the tick it is called with.
func play(t testing.TB, root behave.Node, ticks int, set func(now int, put func(name string, v bool))) (string, []string) {
	t.Helper()
	tree := compile(t, root)
	s, r := tree.NewState(1, uuid.UUID{1}), &robot{}
	var out strings.Builder
	for now := range ticks {
		if set != nil {
			set(now, func(name string, v bool) {
				k, err := tree.Key[bool](name)
				if err != nil {
					t.Fatal(err)
				}
				s.Set(k, v)
			})
		}
		out.WriteString(tree.Step(uint64(now), &s, r).String()[:1])
	}
	return out.String(), r.log
}

func is(key string) behave.Node { return behave.If("is", behave.With{"key": "$" + key}) }

func TestNodes(t *testing.T) {
	fail := behave.Do("fail")
	on := func(at int, name string) func(int, func(string, bool)) {
		return func(now int, put func(string, bool)) { put(name, now >= at) }
	}
	for _, tt := range []struct {
		name  string
		root  behave.Node
		set   func(int, func(string, bool))
		ticks string // s, f or r for each
		log   string
	}{
		{"sequence", behave.Sequence(work(1, 2), work(2, 1), work(3, 2)), nil, "rrsr",
			"start 1, end 1, start 2, end 2, start 3, end 3, start 1"},
		{"sequence fails", behave.Sequence(work(1, 1), fail, work(2, 1)), nil, "f", "start 1, end 1"},
		{"selector", behave.Selector(fail, work(1, 2), work(2, 1)), nil, "rs", "start 1, end 1"},
		{"selector fails", behave.Selector(fail, fail), nil, "f", ""},
		{"parallel all", behave.Parallel(0, work(1, 1), work(2, 3)), nil, "rrs", "start 1, end 1, start 2, end 2"},
		{"parallel one", behave.Parallel(1, work(1, 2), work(2, 3)), nil, "rs", "start 1, start 2, end 1, stop 2 after 1"},
		{"parallel fails", behave.Parallel(0, work(1, 2), fail), nil, "f", "start 1, stop 1 after 0"},
		{"parallel spares one", behave.Parallel(1, work(1, 2), fail), nil, "rs", "start 1, end 1"},
		{"invert", behave.Invert(work(1, 2)), nil, "rf", "start 1, end 1"},
		{"repeat", behave.Repeat(2, work(1, 1)), nil, "rsr", "start 1, end 1, start 1, end 1, start 1, end 1"},
		{"repeat fails", behave.Repeat(0, behave.Sequence(is("a"), work(1, 1))), func(now int, put func(string, bool)) { put("a", now < 2) }, "rrf",
			"start 1, end 1, start 1, end 1"},
		{"cooldown", behave.Selector(behave.Cooldown(3, work(1, 1)), work(2, 1)), nil, "sssss",
			"start 1, end 1, start 2, end 2, start 2, end 2, start 1, end 1, start 2, end 2"},
		{"limit", behave.Limit(3, work(1, 9)), nil, "rrf", "start 1, stop 1 after 2"},
		{"limit is enough", behave.Limit(3, work(1, 3)), nil, "rrs", "start 1, end 1"},
		{"guard stops its child", behave.Guard(behave.Invert(is("a")), work(1, 9)), on(2, "a"), "rrff", "start 1, stop 1 after 2"},
		{"interrupt", behave.Selector(behave.Interrupt(is("a"), work(1, 2)), work(2, 9)), on(2, "a"), "rrrs",
			"start 2, stop 2 after 2, start 1, end 1"},
		{"no interrupt without the flag", behave.Selector(behave.Guard(is("a"), work(1, 1)), work(2, 4)), on(2, "a"), "rrrs", "start 2, end 2"},
		// The guard holds from tick 1, but its child cools down after tick 1.
		{"cooldown does not interrupt", behave.Selector(behave.Interrupt(is("a"), behave.Cooldown(4, work(1, 1))), work(2, 9)), on(1, "a"), "rsrrrs",
			"start 2, stop 2 after 1, start 1, end 1, start 2, stop 2 after 3, start 1, end 1"},
		{"higher interrupt wins", behave.Selector(behave.Interrupt(is("a"), work(1, 9)), behave.Interrupt(is("b"), work(2, 9)), work(3, 9)),
			func(now int, put func(string, bool)) { put("b", now >= 1); put("a", now >= 2) }, "rrr",
			"start 3, stop 3 after 1, start 2, stop 2 after 1, start 1"},
		{"interrupt below a sequence", behave.Selector(behave.Interrupt(is("a"), behave.Sequence(is("b"), work(1, 9))), work(2, 9)), on(1, "a"), "rrr", "start 2"},
		// None of these gets to its action, so none may stop the one that runs.
		{"second condition", behave.Selector(behave.Interrupt(is("a"), behave.Sequence(is("a"), is("b"), work(1, 1))), work(2, 9)),
			func(now int, put func(string, bool)) { put("a", now >= 1); put("b", now >= 3) }, "rrrs", "start 2, stop 2 after 3, start 1, end 1"},
		{"inverted condition", behave.Selector(behave.Interrupt(is("a"), behave.Sequence(behave.Invert(is("b")), work(1, 1))), work(2, 9)),
			func(now int, put func(string, bool)) { put("a", now >= 1); put("b", now < 3) }, "rrrs", "start 2, stop 2 after 3, start 1, end 1"},
		{"condition after a choice", behave.Selector(behave.Interrupt(is("a"), behave.Sequence(behave.Selector(is("b"), is("a")), is("b"), work(1, 1))), work(2, 9)), on(1, "a"), "rrrr", "start 2"},
		{"inverted choice", behave.Selector(behave.Interrupt(is("a"), behave.Invert(behave.Selector(is("b"), is("a")))), work(2, 9)), on(1, "a"), "rrrr", "start 2"},
		{"conditions side by side", behave.Selector(behave.Interrupt(is("a"), behave.Parallel(0, is("b"), work(1, 3))), work(2, 9)), on(1, "a"), "rrrr", "start 2"},
		{"enough side by side", behave.Selector(behave.Interrupt(is("a"), behave.Parallel(1, is("b"), work(1, 2))), work(2, 9)), on(1, "a"), "rrs", "start 2, stop 2 after 1, start 1, end 1"},
		{"repeated condition", behave.Selector(behave.Interrupt(is("a"), behave.Repeat(1, behave.Sequence(is("a"), is("b")))), work(2, 9)), on(1, "a"), "rrrr", "start 2"},
		{"inverted action", behave.Selector(behave.Interrupt(is("a"), behave.Invert(work(1, 2))), work(2, 9)), on(1, "a"), "rrr", "start 2, stop 2 after 1, start 1, end 1, start 2"},
		{"stop reaches all", behave.Limit(1, behave.Parallel(0, behave.Repeat(0, work(1, 1)), behave.Sequence(behave.Random(work(2, 9))))), nil, "f",
			"start 1, end 1, start 2, stop 2 after 0"},
		{"when joins conditions", behave.Guard(behave.Selector(behave.Sequence(is("a"), is("b")), behave.Invert(is("a"))), work(1, 1)),
			func(now int, put func(string, bool)) { put("a", now >= 1); put("b", now >= 2) }, "sfs", "start 1, end 1, start 1, end 1"},
		{"wait", behave.Do("wait", behave.With{"ticks": 2}), nil, "rrsr", ""},
		{"set and compare", behave.Sequence(behave.Do("set", behave.With{"key": "$n", "value": 3}),
			behave.If("compare", behave.With{"key": "$n", "op": ">=", "value": 3}),
			behave.Invert(behave.If("compare", behave.With{"key": "$n", "op": "!=", "value": 3})),
			behave.Do("wait", behave.With{"ticks": "$n"})), nil, "rrrs", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ticks, log := play(t, tt.root, len(tt.ticks), tt.set)
			if ticks != tt.ticks || strings.Join(log, ", ") != tt.log {
				t.Errorf("got  %s: %s\nwant %s: %s", ticks, strings.Join(log, ", "), tt.ticks, tt.log)
			}
		})
	}
}

func TestStop(t *testing.T) {
	tree := compile(t, behave.Sequence(work(1, 1), work(2, 9)))
	s, r := tree.NewState(1, uuid.UUID{}), &robot{}
	tree.Step(0, &s, r)
	tree.Stop(1, &s, r)
	tree.Stop(2, &s, r) // nothing runs any more
	tree.Step(3, &s, r)
	want := []string{"start 1", "end 1", "start 2", "stop 2 after 1", "start 1", "end 1", "start 2"}
	if !slices.Equal(r.log, want) {
		t.Errorf("got %v, want %v", r.log, want)
	}
}

// Weights decide how often a child of a random node runs, and the seed which.
func TestRandom(t *testing.T) {
	tree := compile(t, behave.Random(work(0, 1).Weighing(3), work(1, 1)))
	count := func(seed uint64, id uuid.UUID) (n int, first string) {
		s, r := tree.NewState(seed, id), &robot{}
		for now := range uint64(4000) {
			tree.Step(now, &s, r)
		}
		for _, l := range r.log {
			if l == "end 0" {
				n++
			}
		}
		return n, strings.Join(r.log[:80], " ")
	}
	n, a := count(7, uuid.UUID{1})
	if n < 2850 || n > 3150 {
		t.Errorf("a child with three quarters of the weight ran %d times in 4000", n)
	}
	if _, again := count(7, uuid.UUID{1}); again != a {
		t.Error("the same seed and agent drew other children")
	}
	if _, b := count(7, uuid.UUID{2}); b == a {
		t.Error("two agents drew the same children")
	}
	if _, b := count(8, uuid.UUID{1}); b == a {
		t.Error("two seeds drew the same children")
	}
}

func TestWaitSpread(t *testing.T) {
	tree := compile(t, behave.Do("wait", behave.With{"ticks": 2, "spread": 3}))
	s := tree.NewState(3, uuid.UUID{})
	seen, last := map[int]bool{}, -1
	for now := range 600 {
		if tree.Step(uint64(now), &s, nil) == behave.Success {
			seen[now-last-1] = true
			last = now
		}
	}
	if len(seen) != 4 || !seen[2] || !seen[5] {
		t.Errorf("waited %v ticks, want each of 2 to 5", seen)
	}
}

const patrolJSON = `{
  "board": [
    {"name": "home", "type": "point", "value": [1, 0, 2.5]},
    {"name": "foe", "type": "entity"},
    {"name": "calm", "type": "float", "value": 0.5}
  ],
  "root": {"type": "selector", "name": "guard", "children": [
    {"type": "guard", "interrupt": true,
     "when": {"type": "condition", "run": "compare", "with": {"key": "$calm", "op": "<", "value": 0.25}},
     "children": [{"type": "action", "run": "work", "with": {"id": 1}}]},
    {"type": "action", "name": "stroll", "run": "work", "with": {"id": 2, "ticks": 5}}
  ]}
}`

// A tree from a file is the tree written in Go.
func TestParse(t *testing.T) {
	spec, err := behave.Parse("guard.json", []byte(patrolJSON))
	if err != nil {
		t.Fatal(err)
	}
	a, err := spec.Compile(library())
	if err != nil {
		t.Fatal(err)
	}
	b, err := behave.Spec{
		Board: []behave.Entry{{Name: "home", Type: "point", Value: mgl32.Vec3{1, 0, 2.5}}, {Name: "foe", Type: "entity"}, {Name: "calm", Type: "float", Value: .5}},
		Root: behave.Selector(
			behave.Interrupt(behave.If("compare", behave.With{"key": "$calm", "op": "<", "value": .25}), behave.Do("work", behave.With{"id": 1})),
			work(2, 5).Named("stroll"),
		).Named("guard"),
	}.Compile(library())
	if err != nil {
		t.Fatal(err)
	}
	if a.ID() != b.ID() {
		t.Error("the same tree has two IDs")
	}
	s := a.NewState(1, uuid.UUID{})
	a.Step(1, &s, &robot{})
	want := "running\n  guard > stroll\n  $home = [1 0 2.5]\n  $foe = 00000000-0000-0000-0000-000000000000\n  $calm = 0.5\n"
	if got := b.Dump(&s); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if _, err := a.Key[int]("calm"); err == nil || !strings.Contains(err.Error(), "$calm is of type float, not int") {
		t.Errorf("wrong key: %v", err)
	}
}

func TestErrors(t *testing.T) {
	for _, tt := range []struct{ name, json, want string }{
		{"syntax", `{"root": [}`, "bad.json: "},
		{"unknown field", `{"root": {"type": "sequence", "childs": []}}`, `"childs"`},
		{"unknown type", `{"root": {"type": "sequense"}}`, `bad.json: root (sequense): unknown type "sequense"; the types are action, condition`},
		{"no children", `{"root": {"type": "selector"}}`, "bad.json: root (selector): a node of type selector needs 1 to 4096 children, not 0"},
		{"no action", `{"root": {"type": "sequence", "children": [{"type": "action", "name": "x", "run": "wrok"}]}}`,
			`bad.json: root.children[0] (x): no action "wrok"; the library has fail, set, wait, work`},
		{"no condition", `{"root": {"type": "condition", "run": "wait"}}`, `no condition "wait"; the library has compare, is`},
		{"missing argument", `{"root": {"type": "action", "run": "work"}}`, `root (work): argument "id" is missing`},
		{"unknown argument", `{"root": {"type": "action", "run": "work", "with": {"id": 1, "tick": 2}}}`, `unknown argument "tick"; it takes id, ticks`},
		{"argument type", `{"root": {"type": "action", "run": "work", "with": {"id": 1.5}}}`, `argument "id": 1.5 is not of type int`},
		{"no entry", `{"board": [{"name": "a", "type": "int"}], "root": {"type": "action", "run": "work", "with": {"id": "$b"}}}`,
			`argument "id": $b is not on the board, which has a`},
		{"entry type", `{"board": [{"name": "a", "type": "bool"}], "root": {"type": "action", "run": "work", "with": {"id": "$a"}}}`,
			`argument "id": $a is of type bool, not int`},
		{"board type", `{"board": [{"name": "a", "type": "vec3"}], "root": {"type": "action", "run": "fail"}}`, `board[0] (a): type "vec3" must be`},
		{"board value", `{"board": [{"name": "a", "type": "point", "value": [1, 2]}], "root": {"type": "action", "run": "fail"}}`, `board[0] (a): [1 2] is not of type point`},
		{"board twice", `{"board": [{"name": "a", "type": "int"}, {"name": "a", "type": "int"}], "root": {"type": "action", "run": "fail"}}`, `board[1] (a): an entry needs a name of its own`},
		{"field of another type", `{"root": {"type": "action", "run": "fail", "ticks": 3}}`, `root (fail): ticks does not apply here`},
		{"interrupt outside a selector", `{"root": {"type": "guard", "interrupt": true, "when": {"type": "condition", "run": "compare"}, "children": [{"type": "action", "run": "fail"}]}}`,
			"only a child of a selector can interrupt"},
		{"action in when", `{"root": {"type": "guard", "when": {"type": "action", "run": "fail"}, "children": [{"type": "action", "run": "fail"}]}}`,
			"root.when (fail): when takes only condition"},
		{"order of a point", `{"board": [{"name": "a", "type": "point"}], "root": {"type": "condition", "run": "compare", "with": {"key": "$a", "op": "<", "value": [0, 0, 0]}}}`,
			"op < needs an int or a float, not a value of type point"},
		{"need", `{"root": {"type": "parallel", "need": 2, "children": [{"type": "action", "run": "fail"}]}}`, "need is 2 of 1 children"},
		{"ticks", `{"root": {"type": "limit", "children": [{"type": "action", "run": "fail"}]}}`, "ticks must be at least 1, not 0"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			spec, err := behave.Parse("bad.json", []byte(tt.json))
			if err == nil {
				_, err = spec.Compile(library())
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v\nwant %s", err, tt.want)
			}
		})
	}
	// All faults come at once, each with its place.
	_, err := behave.Spec{Root: behave.Sequence(behave.Do("x"), behave.Do("y"))}.Compile(library())
	var one *behave.Error
	if err == nil || strings.Count(err.Error(), "\n") != 1 || !errors.As(err, &one) || one.Node != "root.children[0] (x)" {
		t.Errorf("got %v", err)
	}
	deep := behave.Do("fail")
	for range behave.MaxDepth {
		deep = behave.Invert(deep)
	}
	if _, err := (behave.Spec{Root: deep}).Compile(library()); err == nil {
		t.Error("a tree that is too deep compiled")
	}
}

func busy() behave.Node {
	return behave.Selector(
		behave.Interrupt(behave.If("compare", behave.With{"key": "$n", "op": ">", "value": 6}),
			behave.Cooldown(5, behave.Sequence(work(1, 3), behave.Do("set", behave.With{"key": "$n", "value": 0})))),
		behave.Parallel(0,
			behave.Random(work(2, 2).Weighing(2), work(3, 4)),
			behave.Repeat(2, behave.Do("wait", behave.With{"spread": 3})),
			behave.Limit(6, behave.Invert(behave.Do("count"))),
		),
	)
}

func busyLibrary() *behave.Library[*robot] {
	lib := library()
	lib.Action("count", func(t tick) behave.Status {
		n := t.State.Board[2].Int()
		t.State.Board[2] = core.IntValue(n + 1)
		return behave.Running
	})
	return lib
}

func hash(s *behave.State) uint64 {
	h := core.NewStateHasher(0)
	s.Hash(&h)
	return h.Sum64()
}

// Saving and loading at any tick changes nothing that follows.
func TestSaveAnywhere(t *testing.T) {
	tree, err := behave.Spec{Board: board, Root: busy()}.Compile(busyLibrary())
	if err != nil {
		t.Fatal(err)
	}
	run := func(saveAt uint64) (hashes []uint64, log []string) {
		s, r := tree.NewState(5, uuid.UUID{9}), &robot{}
		for now := range uint64(60) {
			if now == saveAt {
				data, err := s.MarshalBinary()
				if err != nil {
					t.Fatal(err)
				}
				if s, err = tree.Load(data); err != nil {
					t.Fatalf("tick %d: %v", now, err)
				}
			}
			tree.Step(now, &s, r)
			hashes = append(hashes, hash(&s))
		}
		return hashes, r.log
	}
	want, log := run(1000)
	if !slices.Contains(log, "end 1") || !slices.Contains(log, "end 3") {
		t.Fatalf("the tree did too little: %v", log)
	}
	for at := range uint64(60) {
		if got, _ := run(at); !slices.Equal(got, want) {
			t.Fatalf("a save and load at tick %d changed the run", at)
		}
	}
}

func TestLoadRefuses(t *testing.T) {
	tree, err := behave.Spec{Board: board, Root: busy()}.Compile(busyLibrary())
	if err != nil {
		t.Fatal(err)
	}
	s := tree.NewState(5, uuid.UUID{9})
	tree.Step(0, &s, &robot{})
	good, _ := s.MarshalBinary()
	other, _ := func() ([]byte, error) { o := compile(t, work(1, 1)).NewState(1, uuid.UUID{}); return o.MarshalBinary() }()
	if _, err := tree.Load(other); !errors.Is(err, behave.ErrTree) {
		t.Errorf("a state of another tree: %v", err)
	}
	if _, err := tree.Load(good[:len(good)-3]); err == nil {
		t.Error("loaded a state that was cut short")
	}
	// No damage gets a state in that makes Step panic.
	for i := range good {
		for _, flip := range []byte{1, 0x80, 0xff} {
			bad := slices.Clone(good)
			bad[i] ^= flip
			if s, err := tree.Load(bad); err == nil {
				for now := range uint64(20) {
					tree.Step(now, &s, &robot{})
				}
			}
		}
	}
}

func TestCopyFrom(t *testing.T) {
	tree := compile(t, work(1, 5))
	a, r := tree.NewState(1, uuid.UUID{}), &robot{}
	tree.Step(0, &a, r)
	var b behave.State
	b.CopyFrom(&a)
	want := hash(&a)
	tree.Step(1, &a, r)
	for now := range uint64(9) {
		tree.Step(now+2, &a, r)
	}
	a.Set(must(tree.Key[int]("n")), 4)
	if hash(&b) != want {
		t.Error("the copy shares memory with the original")
	}
	if n := testing.AllocsPerRun(50, func() { b.CopyFrom(&a) }); n != 0 {
		t.Errorf("CopyFrom allocates %v times", n)
	}
	if hash(&b) != hash(&a) {
		t.Error("the copy differs")
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// quiet has no log to grow.
func quiet(t testing.TB) (*behave.Tree[int], behave.Key[mgl32.Vec3]) {
	lib := behave.NewLibrary[int]()
	lib.ActionWith("go", func(a *behave.Args) behave.Task[int] {
		to := a.Key[mgl32.Vec3]("to")
		return behave.Task[int]{Run: func(t behave.Tick[int]) behave.Status {
			v := t.State.Get(to)
			v[0]++
			t.State.Set(to, v)
			if t.Elapsed() < 7 {
				return behave.Running
			}
			return behave.Success
		}}
	})
	tree, err := behave.Spec{
		Board: []behave.Entry{{Name: "to", Type: "point"}, {Name: "n", Type: "int"}, {Name: "a", Type: "bool"}},
		Root: behave.Selector(
			behave.Interrupt(is("a"), behave.Sequence(behave.Do("set", behave.With{"key": "$a", "value": false}), behave.Do("wait", behave.With{"ticks": 3}))),
			behave.Interrupt(behave.If("compare", behave.With{"key": "$n", "op": ">", "value": 5}), behave.Cooldown(9, behave.Do("go", behave.With{"to": "$to"}))),
			behave.Parallel(1, behave.Do("go", behave.With{"to": "$to"}), behave.Random(behave.Do("wait", behave.With{"ticks": 5, "spread": 5}), behave.Do("wait", behave.With{"ticks": 9}))),
		),
	}.Compile(lib)
	if err != nil {
		t.Fatal(err)
	}
	return tree, must(tree.Key[mgl32.Vec3]("to"))
}

func TestStepAllocatesNothing(t *testing.T) {
	tree, _ := quiet(t)
	s, now := tree.NewState(1, uuid.UUID{}), uint64(0)
	a := must(tree.Key[bool]("a"))
	if n := testing.AllocsPerRun(500, func() {
		s.Set(a, now%31 == 0)
		tree.Step(now, &s, 0)
		now++
	}); n != 0 {
		t.Errorf("a tick allocates %v times", n)
	}
}

func BenchmarkStep1000(b *testing.B) {
	tree, _ := quiet(b)
	states := make([]behave.State, 1000)
	for i := range states {
		states[i] = tree.NewState(1, uuid.UUID{byte(i), byte(i >> 8)})
	}
	b.ReportAllocs()
	now := uint64(0)
	for b.Loop() {
		for i := range states {
			tree.Step(now, &states[i], 0)
		}
		now++
	}
}

func TestSameOnEveryProcessor(t *testing.T) { exacttest.Check(t, []string{"."}) }
