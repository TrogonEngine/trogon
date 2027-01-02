package records

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The lists stay in the order of the IDs as mods add records before, between
// and after the ones that are there, and an older snapshot stays as it was.
func TestOrder(t *testing.T) {
	d := Definition{Schema: Schema{"a": {"n": {Type: Number, Max: 100}}, "b": {"n": {Type: Number, Max: 100}}}}
	for _, id := range []string{"m", "c", "x"} {
		d.Base = append(d.Base, Record{ID: Game + ":" + id, Kind: "a", Fields: map[string]any{"n": 1.0}})
	}
	c, err := New(d)
	if err != nil {
		t.Fatal(err)
	}
	catalogs := []*Catalog{c}
	for _, mod := range []string{"zoo", "ant", "man"} {
		data := fmt.Appendf(nil, `{"records":[{"id":"%[1]s:z","kind":"b","fields":{"n":2}},{"id":"%[1]s:b","kind":"a","fields":{"n":2}},{"id":"@game:m","kind":"a","fields":{"n":3}}]}`, mod)
		next, _, err := catalogs[len(catalogs)-1].Apply(mod, nil, data, false)
		if err != nil {
			t.Fatal(err)
		}
		catalogs = append(catalogs, next)
	}
	for i, c := range catalogs {
		for kind, want := range map[string]int{"": 3 + 2*i, "a": 3 + i, "b": i, "nothing": 0} {
			list := c.List(kind)
			if len(list) != want {
				t.Errorf("catalog %d holds %d of kind %q, want %d", i, len(list), kind, want)
			}
			if !slices.IsSortedFunc(list, func(a, b Entry) int { return strings.Compare(a.ID, b.ID) }) {
				t.Errorf("catalog %d, kind %q: out of order", i, kind)
			}
			if walked := slices.Collect(c.Walk(kind)); len(walked) != len(list) || len(list) > 0 && !reflect.DeepEqual(walked, list) {
				t.Errorf("catalog %d, kind %q: Walk and List differ", i, kind)
			}
		}
	}
}

func TestWalkAllocs(t *testing.T) {
	c := walked(t)
	if n := testing.AllocsPerRun(10, func() {
		for e := range c.Walk("") {
			if e.ID == "" {
				t.Error("no ID")
			}
		}
	}); n != 0 {
		t.Errorf("a walk allocates %v times", n)
	}
}

func BenchmarkWalk(b *testing.B) {
	c := walked(b)
	b.ReportAllocs()
	for b.Loop() {
		n := 0
		for range c.Walk("a") {
			n++
		}
		if n != 1000 {
			b.Fatal(n)
		}
	}
}

// walked is a catalog of 1000 records.
func walked(tb testing.TB) *Catalog {
	tb.Helper()
	d := Definition{Schema: Schema{"a": {"n": {Type: Number, Max: 100}}}}
	for i := range 1000 {
		d.Base = append(d.Base, Record{ID: fmt.Sprintf("%s:r%d", Game, i), Kind: "a", Fields: map[string]any{"n": 1.0}})
	}
	c, err := New(d)
	if err != nil {
		tb.Fatal(err)
	}
	return c
}
