package merge

import (
	"bytes"
	"encoding/json/v2"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

// TestMergeParents: one side hangs an object from what the other side deletes,
// or both sides hang objects from each other by way of a prefab instance. The
// merge asks, and either answer for all conflicts gives that side's scene.
func TestMergeParents(t *testing.T) {
	types := worldtest.NewTypes()
	id := func(n int) string { return worldtest.ID(n).String() }
	entity := func(n int, parent string) string {
		if parent != "" {
			parent = `"world.parent":{"entity":"` + parent + `"}`
		}
		return `{"id":"` + id(n) + `","components":{` + parent + `}}`
	}
	instance := func(n int, extra string) string {
		return `{"id":"` + id(n) + `","prefab":"` + id(50) + `"` + extra + `}`
	}
	list := func(s ...string) string { return strings.Join(s, ",") }
	scene := func(entities, instances string) []byte {
		return []byte(`{"schema_version":1,"entities":[` + entities + `],"instances":[` + instances + `]}`)
	}
	member := func(n int) string { return world.SubID(worldtest.ID(n), worldtest.ID(5)).String() }
	removed := `,"removed":["` + id(5) + `"]`
	added := `,"added":[` + entity(6, id(5)) + `]`
	under := func(n int) string { return `,"parent":"` + id(n) + `"` }
	canonical := func(data []byte) []byte {
		t.Helper()
		var doc world.Document
		if err := normalizeInput(world.CurrentSceneCodec(types), data, &doc); err != nil {
			t.Fatal(err)
		}
		sc, err := world.ParseScene(encoded(doc), types, nil)
		if err != nil {
			t.Fatal(err)
		}
		out, err := world.MarshalScene(sc, types)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	for _, tc := range []struct {
		name              string
		base, left, right []byte
		paths             []string
	}{
		{"parent deleted, child added", scene(entity(1, ""), ""), scene("", ""), scene(list(entity(1, ""), entity(2, id(1))), ""),
			[]string{"/entities/" + id(1)}},
		{"parent deleted, child moved", scene(list(entity(1, ""), entity(2, "")), ""), scene(entity(2, ""), ""), scene(list(entity(1, ""), entity(2, id(1))), ""),
			[]string{"/entities/" + id(1)}},
		{"tree deleted, tree added", scene(list(entity(1, ""), entity(2, id(1))), ""), scene("", ""),
			scene(list(entity(1, ""), entity(2, id(1)), entity(3, id(2)), entity(4, id(3))), ""), []string{"/entities/" + id(1), "/entities/" + id(2)}},
		{"parent deleted, instance added", scene(entity(1, ""), ""), scene("", ""), scene(entity(1, ""), instance(10, under(1))),
			[]string{"/entities/" + id(1)}},
		{"instance deleted, child added", scene("", instance(10, "")), scene("", ""), scene(entity(2, member(10)), instance(10, "")),
			[]string{"/instances/" + id(10)}},
		{"instance deleted, child of added", scene("", instance(10, added)), scene("", ""), scene(entity(2, id(6)), instance(10, added)),
			[]string{"/instances/" + id(10)}},
		{"added deleted, child added", scene("", instance(10, added)), scene("", instance(10, "")), scene(entity(2, id(6)), instance(10, added)),
			[]string{"/instances/" + id(10) + "/added/" + id(6)}},
		{"member removed, child added", scene("", instance(10, "")), scene("", instance(10, removed)), scene(entity(2, member(10)), instance(10, "")),
			[]string{"/instances/" + id(10) + "/removed/" + id(5)}},
		// Nothing here says which instance the member belongs to.
		{"unknown member", scene("", list(instance(10, ""), instance(11, ""))), scene("", instance(11, "")), scene(entity(2, member(10)), list(instance(10, ""), instance(11, ""))),
			nil},
		{"instance cycle", scene(entity(1, ""), instance(10, "")), scene(entity(1, member(10)), instance(10, "")), scene(entity(1, ""), instance(10, under(1))),
			[]string{"/entities/" + id(1) + "/cycle", "/instances/" + id(10) + "/cycle"}},
		{"longer cycle", scene(list(entity(1, ""), entity(2, "")), list(instance(10, under(2)), instance(11, ""))),
			scene(list(entity(1, member(10)), entity(2, "")), list(instance(10, under(2)), instance(11, ""))),
			scene(list(entity(1, ""), entity(2, id(1))), list(instance(10, under(2)), instance(11, ""))),
			[]string{"/entities/" + id(1) + "/cycle", "/entities/" + id(2) + "/cycle"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, pair := range [][2][]byte{{tc.left, tc.right}, {tc.right, tc.left}} {
				r, err := Scene(types, tc.base, pair[0], pair[1], nil)
				if err != nil {
					t.Fatal(err)
				}
				if tc.name == "unknown member" {
					// The instance can go without the child: another may hold it.
					if len(r.Conflicts) != 1 || r.Conflicts[0].Path != "/instances/"+id(10) {
						t.Fatalf("%+v", r.Conflicts)
					}
					for side, data := range map[Side][]byte{Ours: pair[0], Theirs: pair[1]} {
						r, err := Scene(types, tc.base, pair[0], pair[1], map[string]Side{r.Conflicts[0].Path: side})
						if err != nil || len(r.Conflicts) != 0 || !bytes.Contains(r.Data, []byte(id(2))) || bytes.Contains(r.Data, []byte(id(10))) != bytes.Contains(data, []byte(id(10))) {
							t.Fatalf("%s: %v %+v\n%s", side, err, r.Conflicts, r.Data)
						}
					}
					continue
				}
				choices := map[Side]map[string]Side{Ours: {}, Theirs: {}}
				var paths []string
				for _, c := range r.Conflicts {
					paths = append(paths, c.Path)
					choices[Ours][c.Path], choices[Theirs][c.Path] = Ours, Theirs
				}
				slices.Sort(paths)
				slices.Sort(tc.paths)
				if !slices.Equal(paths, tc.paths) {
					t.Fatalf("conflicts %+v", r.Conflicts)
				}
				for i, side := range []Side{Ours, Theirs} {
					r, err := Scene(types, tc.base, pair[0], pair[1], choices[side])
					if err != nil || len(r.Conflicts) != 0 || !bytes.Equal(r.Data, canonical(pair[i])) {
						t.Fatalf("%s: %v %+v\n%s", side, err, r.Conflicts, r.Data)
					}
				}
			}
		})
	}

	// Independent edits stay independent.
	base := scene(list(entity(1, ""), entity(2, ""), entity(3, "")), list(instance(10, removed), instance(11, "")))
	for _, tc := range [][2][]byte{
		{scene(list(entity(1, ""), entity(2, "")), list(instance(10, removed), instance(11, ""))), // 3 deleted
			scene(list(entity(1, member(11)), entity(2, ""), entity(3, "")), list(instance(10, removed), instance(11, "")))},
		{scene(list(entity(1, ""), entity(2, ""), entity(3, "")), instance(11, "")), // 10 deleted, 11's member is named
			scene(list(entity(1, member(11)), entity(2, ""), entity(3, "")), list(instance(10, removed), instance(11, "")))},
		{scene(list(entity(1, member(11)), entity(2, ""), entity(3, "")), list(instance(10, removed), instance(11, ""))),
			scene(list(entity(1, ""), entity(2, ""), entity(3, "")), list(instance(10, removed), instance(11, under(2))))},
	} {
		r, err := Scene(types, base, tc[0], tc[1], nil)
		if err != nil || len(r.Conflicts) != 0 {
			t.Fatalf("%v %+v", err, r.Conflicts)
		}
	}

	// Contradicting choices leave the cycle, so it is asked again.
	left, right := scene(entity(1, member(10)), instance(10, "")), scene(entity(1, ""), instance(10, under(1)))
	r, err := Scene(types, scene(entity(1, ""), instance(10, "")), left, right,
		map[string]Side{"/entities/" + id(1) + "/cycle": Ours, "/instances/" + id(10) + "/cycle": Theirs})
	var doc world.Document
	if err != nil || len(r.Conflicts) != 2 || json.Unmarshal(r.Data, &doc) != nil || doc.Instances[0].Parent != "" {
		t.Fatalf("%v %+v\n%s", err, r.Conflicts, r.Data)
	}
}
