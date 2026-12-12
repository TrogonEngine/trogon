package merge

import (
	"bytes"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/contracts/world"
	"github.com/trogonengine/trogon/contracts/world/worldtest"
)

func TestStructuralMerge(t *testing.T) {
	types := worldtest.NewTypes()
	a, b := worldtest.ID(1).String(), worldtest.ID(2).String()
	entity := func(id, fields string) string { return `{"id":"` + id + `","components":{` + fields + `}}` }
	link := func(id string) string { return `"world.parent":{"entity":"` + id + `"}` }
	scene := func(items ...string) string {
		return `{"schema_version":1,"entities":[` + strings.Join(items, ",") + `]}`
	}
	orig := entity(a, `"opaque":{"x":1,"y":2}`)
	x := strings.Replace(orig, `"x":1`, `"x":3`, 1)
	y := strings.Replace(orig, `"y":2`, `"y":4`, 1)
	z := strings.Replace(orig, `"x":1`, `"x":5`, 1)
	both := strings.Replace(x, `"y":2`, `"y":4`, 1)
	root := entity(b, "")
	other := entity(b, `"opaque":{"k":true}`)
	move := entity(a, link(b))
	empty := entity(a, "")
	canonical := func(raw string) []byte {
		t.Helper()
		sc, err := world.ParseScene([]byte(raw), types, world.SceneMigrations())
		if err != nil {
			t.Fatal(err)
		}
		data, err := world.MarshalScene(sc, types)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	for _, tc := range []struct {
		name, base, left, right, want string
		n                             int
	}{
		{"entities", scene(orig, root), scene(x, root), scene(orig, other), scene(x, other), 0},
		{"fields", scene(orig), scene(x), scene(y), scene(both), 0},
		{"same", scene(orig), scene(x), scene(x), scene(x), 0},
		{"overlap", scene(orig), scene(x), scene(z), "", 1},
		{"delete", scene(orig), scene(), scene(x), "", 1},
		{"move-delete", scene(empty, root), scene(move, root), scene(root), "", 1},
		{"cycle", scene(empty, root), scene(move, root), scene(empty, entity(b, link(a))), scene(empty, root), 2},
		{"uuid", scene(), scene(x), scene(y), "", 1},
		{"new-version", scene(), scene(x), `{"schema_version":2}`, "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, pair := range [][2]string{{tc.left, tc.right}, {tc.right, tc.left}} {
				run := func(choices map[string]Side) Result {
					t.Helper()
					r, err := Scene(types, []byte(tc.base), []byte(pair[0]), []byte(pair[1]), choices)
					if err != nil {
						t.Fatal(err)
					}
					return r
				}
				r := run(nil)
				if len(r.Conflicts) != tc.n {
					t.Fatalf("%+v %s", r.Conflicts, r.Data)
				}
				if tc.want != "" && !bytes.Equal(canonical(tc.want), r.Data) {
					t.Fatalf("unexpected merge %s", r.Data)
				}
				if tc.name == "new-version" {
					if r.Data != nil || r.Conflicts[0].Path != "/" {
						t.Fatal("wrote newer file")
					}
					continue
				}
				if tc.n == 0 {
					continue
				}
				for i, side := range []Side{Ours, Theirs} {
					choices := map[string]Side{}
					for _, c := range r.Conflicts {
						choices[c.Path] = side
					}
					got := run(choices)
					if len(got.Conflicts) != 0 || !bytes.Equal(got.Data, canonical(pair[i])) {
						t.Fatalf("%v %s", got.Conflicts, got.Data)
					}
				}
			}
		})
	}
}

func TestPrefabMerge(t *testing.T) {
	types := worldtest.NewTypes()
	base, err := os.ReadFile("../../contracts/world/testdata/scenes/v1.json")
	if err != nil {
		t.Fatal(err)
	}
	ours := bytes.Replace(base, []byte(`"value": 2.5`), []byte(`"value": 3.5`), 1)
	theirs := bytes.Replace(base, []byte("21584c2e"), []byte("31584c2e"), 1)
	for _, pair := range [][2][]byte{{ours, theirs}, {theirs, ours}} {
		r, err := Scene(types, base, pair[0], pair[1], nil)
		if err != nil || len(r.Conflicts) != 0 || !bytes.Contains(r.Data, []byte("31584c2e")) || !bytes.Contains(r.Data, []byte(`"value": 3.5`)) {
			t.Fatalf("%v %v %s", err, r.Conflicts, r.Data)
		}
		sc, err := world.ParseScene(r.Data, types, world.SceneMigrations())
		if err != nil {
			t.Fatal(err)
		}
		override := sc.Instances[0].Overrides[0]
		for _, removed := range []bool{false, true} {
			prefab := world.Scene{Entities: []world.SceneEntity{{ID: override.Entity}}}
			if !removed {
				prefab.Entities[0].Components = []world.SceneComponent{{Name: override.Component}}
			}
			flat, diags, err := world.Expand(sc, func(id uuid.UUID) (*world.Scene, bool) { return &prefab, id == sc.Instances[0].Prefab }, types)
			if err != nil {
				t.Fatal(err)
			}
			orphan := slices.ContainsFunc(diags, func(d world.Diagnostic) bool { return d.Kind == "orphan_override" && d.Entity == override.Entity })
			if orphan != removed || len(sc.Instances[0].Overrides) != 1 {
				t.Fatal("override retention", diags)
			}
			if !removed {
				id := world.SubID(sc.Instances[0].ID, override.Entity)
				if !slices.ContainsFunc(flat.Entities, func(e world.SceneEntity) bool {
					if e.ID != id {
						return false
					}
					for _, c := range e.Components {
						if c.Name == override.Component && len(c.Fields) == 1 && c.Fields[0].Value == override.Value {
							return true
						}
					}
					return false
				}) {
					t.Fatal("lost override")
				}
			}
		}
	}
	if !errors.Is(CheckMarkers([]byte("<<<<<<< ours\n")), ErrMarkers) {
		t.Fatal("markers")
	}
}
