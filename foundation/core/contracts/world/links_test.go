package world_test

import (
	"bytes"
	"maps"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

func linkTypes(t *testing.T) *world.Types {
	t.Helper()
	types := worldtest.NewTypes()
	if err := types.Add(world.Define(worldtest.NewArrays())); err != nil {
		t.Fatal(err)
	}
	return types
}

// targetsScene holds entity holder (n) whose targets array names refs.
func targetsScene(holder int, refs ...int) string {
	var items []string
	for _, r := range refs {
		items = append(items, `"`+id(r).String()+`"`)
	}
	return `{"schema_version":1,"entities":[{"id":"` + id(holder).String() + `","components":{"worldtest.arrays":{"targets":[` + strings.Join(items, ",") + `]}}}]LINKS}`
}

func parseWith(t *testing.T, types *world.Types, s string) (*world.Scene, error) {
	t.Helper()
	return world.ParseScene([]byte(s), types, nil)
}

// TestSceneLinks: the links table round-trips canonically, and links that
// cannot qualify a reference are refused.
func TestSceneLinks(t *testing.T) {
	types := linkTypes(t)
	sceneB, sceneC := id(900), id(901)
	in := strings.Replace(targetsScene(1, 2, 3), "LINKS", `,"links":{"`+id(3).String()+`":"`+sceneC.String()+`","`+id(2).String()+`":"`+sceneB.String()+`"}`, 1)
	sc, err := parseWith(t, types, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.Links) != 2 || sc.Links[id(2)] != sceneB || sc.Links[id(3)] != sceneC {
		t.Fatalf("links %v", sc.Links)
	}
	out, err := world.MarshalScene(sc, types)
	if err != nil {
		t.Fatal(err)
	}
	want := "  \"links\": {\n    \"" + id(2).String() + "\": \"" + sceneB.String() + "\",\n    \"" + id(3).String() + "\": \"" + sceneC.String() + "\"\n  }\n}\n"
	if !strings.HasSuffix(string(out), want) || !strings.Contains(string(out), `"schema_version": 1`) {
		t.Fatalf("canonical links:\n%s", out)
	}
	again, err := parseWith(t, types, string(out))
	if err != nil {
		t.Fatal(err)
	}
	if out2, _ := world.MarshalScene(again, types); !bytes.Equal(out, out2) {
		t.Fatal("links did not round-trip byte for byte")
	}

	for name, s := range map[string]string{
		"link to own entity": strings.Replace(targetsScene(1, 1), "LINKS", `,"links":{"`+id(1).String()+`":"`+sceneB.String()+`"}`, 1),
		"nil scene":          strings.Replace(targetsScene(1, 2), "LINKS", `,"links":{"`+id(2).String()+`":"00000000-0000-0000-0000-000000000000"}`, 1),
		"bad entity":         strings.Replace(targetsScene(1, 2), "LINKS", `,"links":{"two":"`+sceneB.String()+`"}`, 1),
		"duplicate key":      strings.Replace(targetsScene(1, 2), "LINKS", `,"links":{"`+id(2).String()+`":"`+sceneB.String()+`","`+id(2).String()+`":"`+sceneC.String()+`"}`, 1),
	} {
		if _, err := parseWith(t, types, s); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// No links: every reference is bare, and none is written.
	bare, err := parseWith(t, types, strings.Replace(targetsScene(1, 2), "LINKS", "", 1))
	if err != nil || bare.Links != nil {
		t.Fatal("bare references", err, bare.Links)
	}
}

// TestRefIndexLinks follows one cross-scene reference through a move:
// the index resolves it, reports the referring scene's links as stale
// until its file is relinked, and RelinkScene writes exactly the change.
func TestRefIndexLinks(t *testing.T) {
	types := linkTypes(t)
	sceneA, sceneB, sceneC := id(900), id(901), id(902)
	index := world.NewRefIndex()
	set := func(scene uuid.UUID, data string) {
		t.Helper()
		if err := index.IndexFile(scene, []byte(data), types, world.SceneMigrations(), nil); err != nil {
			t.Fatal(err)
		}
	}
	// A's holder names 2 (in B) and 7 (indexed nowhere, linked to C).
	fileA := strings.Replace(targetsScene(1, 2, 7), "LINKS", `,"links":{"`+id(7).String()+`":"`+sceneC.String()+`"}`, 1)
	set(sceneA, fileA)
	set(sceneB, `{"schema_version":1,"entities":[{"id":"`+id(2).String()+`","components":{}}]}`)
	if r, ok := index.Resolve(sceneA, id(2)); !ok || r.Scene != sceneB {
		t.Fatal("resolve through the index", r, ok)
	}
	if r, ok := index.Resolve(sceneA, id(7)); !ok || r.Scene != sceneC {
		t.Fatal("resolve through the link", r, ok)
	}
	if _, ok := index.Resolve(sceneA, id(8)); ok {
		t.Fatal("resolved an unknown entity")
	}
	if got := index.StaleLinks(); !slices.Equal(got, []uuid.UUID{sceneA}) {
		t.Fatalf("stale %v", got)
	}
	resolve := func(scene uuid.UUID) func(uuid.UUID) (uuid.UUID, bool) {
		return func(e uuid.UUID) (uuid.UUID, bool) {
			r, ok := index.Resolve(scene, e)
			return r.Scene, ok
		}
	}
	relinked, err := world.RelinkScene([]byte(fileA), sceneA, types, resolve(sceneA))
	if err != nil {
		t.Fatal(err)
	}
	set(sceneA, string(relinked))
	if got := index.StaleLinks(); len(got) != 0 {
		t.Fatalf("stale after relink %v", got)
	}
	want := map[uuid.UUID]uuid.UUID{id(2): sceneB, id(7): sceneC}
	if got := index.Links(sceneA); !maps.Equal(got, want) {
		t.Fatalf("links %v", got)
	}

	// Move entity 2 from B to C: A's file is stale until relinked.
	set(sceneB, `{"schema_version":1,"entities":[]}`)
	set(sceneC, `{"schema_version":1,"entities":[{"id":"`+id(2).String()+`","components":{}}]}`)
	if got := index.StaleLinks(); !slices.Equal(got, []uuid.UUID{sceneA}) {
		t.Fatalf("stale after move %v", got)
	}
	moved, err := world.RelinkScene(relinked, sceneA, types, resolve(sceneA))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(moved, []byte(`"`+id(2).String()+`": "`+sceneC.String()+`"`)) ||
		!bytes.Equal(bytes.Replace(moved, []byte(sceneC.String()+`",`), []byte(sceneB.String()+`",`), 1), relinked) {
		t.Fatalf("relink changed more than the link:\n%s\nfrom\n%s", moved, relinked)
	}
	// Moving 2 into A itself drops the link: the reference is local.
	set(sceneC, `{"schema_version":1,"entities":[]}`)
	set(sceneA, strings.Replace(strings.Replace(fileA, `"entities":[`, `"entities":[{"id":"`+id(2).String()+`","components":{}},`, 1), "LINKS", "", 1))
	if got := index.Links(sceneA); len(got) != 1 || got[id(7)] != sceneC {
		t.Fatalf("local target still linked %v", got)
	}
}

// TestRelinkOwnPrefabPart: a reference to a part of the scene's own prefab
// instance is local. A link to it would make the file impossible to open.
func TestRelinkOwnPrefabPart(t *testing.T) {
	types := linkTypes(t)
	sceneA, sceneB, prefab, instance, other := id(900), id(901), id(100), id(10), id(2)
	part := world.SubID(instance, id(1))
	lib := library{prefab: {Entities: []world.SceneEntity{ent(id(1), 0, uuid.UUID{})}}}
	file := `{"schema_version":1,"entities":[{"id":"` + id(5).String() + `","components":{"worldtest.arrays":{"targets":["` + part.String() + `","` + other.String() + `"]}}}],"instances":[{"id":"` + instance.String() + `","prefab":"` + prefab.String() + `"}]}`
	index := world.NewRefIndex()
	set := func(scene uuid.UUID, data string) {
		t.Helper()
		if err := index.IndexFile(scene, []byte(data), types, nil, lib.source); err != nil {
			t.Fatal(err)
		}
	}
	set(sceneA, file)
	set(sceneB, `{"schema_version":1,"entities":[{"id":"`+other.String()+`","components":{}}]}`)
	out, err := world.RelinkScene([]byte(file), sceneA, types, func(e uuid.UUID) (uuid.UUID, bool) {
		r, ok := index.Resolve(sceneA, e)
		return r.Scene, ok
	})
	if err != nil {
		t.Fatal(err)
	}
	set(sceneA, string(out))
	if got := index.StaleLinks(); len(got) != 0 {
		t.Errorf("stale after relink %v", got)
	}
	if sc, err := parseWith(t, types, string(out)); err != nil || !maps.Equal(sc.Links, map[uuid.UUID]uuid.UUID{other: sceneB}) {
		t.Errorf("links %v, %v", sc.Links, err)
	}
}
