package merge

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

// The archive is the original version 1 conformance fixture. Version 2 is
// a test schema only. It renames field 7 without changing its storage or ID.
type metricBody struct{ worldtest.Body }

func (metricBody) Schema() core.ComponentSchema {
	s := worldtest.Body{}.Schema()
	s.Version = 2
	for i := range s.Fields {
		if s.Fields[i].ID == 7 {
			s.Fields[i].Name = "mass_kg"
		}
	}
	return s
}

func metricCodec(t *testing.T) world.SceneCodec {
	t.Helper()
	types := world.NewTypes()
	for _, ct := range append(world.EngineTypes(), world.Define(metricBody{}), worldtest.MarkerType()) {
		if err := types.Add(ct); err != nil {
			t.Fatal(err)
		}
	}
	steps := new(world.Migrations)
	if err := steps.Add(world.Migration{From: 1, Name: "explicit mass units", Apply: func(d *world.Document) error {
		world.RenameOverrideField(d, "worldtest.body", "mass", "mass_kg")
		return world.EditComponent(d, "worldtest.body", func(fields map[string]jsontext.Value) error {
			if mass, ok := fields["mass"]; ok {
				if _, exists := fields["mass_kg"]; exists {
					return errors.New("ambiguous mass fields")
				}
				fields["mass_kg"] = mass
				delete(fields, "mass")
			}
			return nil
		})
	}}); err != nil {
		t.Fatal(err)
	}
	return world.SceneCodec{Types: types, Version: 2, Migrations: steps}
}

func archivedScene(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/v1.json")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Build the expected bytes independently of the migration and the writer.
func metricScene(b []byte) []byte {
	b = bytes.Replace(b, []byte(`"schema_version": 1`), []byte(`"schema_version": 2`), 1)
	return bytes.ReplaceAll(b, []byte(`"mass"`), []byte(`"mass_kg"`))
}

func TestSceneVersionMerge(t *testing.T) {
	c := metricCodec(t)
	archive := archivedScene(t)
	current := metricScene(archive)
	oldEdit := bytes.Replace(archive, []byte(`"mass": 0.1`), []byte(`"mass": 0.2`), 1)
	oldEdit = bytes.Replace(oldEdit, []byte(`"value": 2.5`), []byte(`"value": 3.5`), 1)
	// The v1 side also introduces a typed body on an instance-local entity.
	const link = `"entity": "253d7042-a695-8890-9b37-14f20afa6f0f"
            }`
	added := bytes.Replace(archive, []byte(link), []byte(link+`,
            "worldtest.body": {
              "mass": 2
            }`), 1)
	if bytes.Equal(archive, added) {
		t.Fatal("missing added entity in fixture")
	}
	other := func(b []byte) []byte {
		b = bytes.Replace(b, []byte(`"folder": 7`), []byte(`"folder": 8`), 1)
		return bytes.Replace(b, []byte("21584c2e"), []byte("31584c2e"), 1)
	}
	for _, tc := range []struct {
		name                    string
		base, left, right, want []byte
	}{
		{"archive", archive, archive, current, current},
		{"old base", archive, oldEdit, other(current), other(metricScene(oldEdit))},
		{"new base", current, oldEdit, other(current), other(metricScene(oldEdit))},
		{"same edit", archive, oldEdit, metricScene(oldEdit), metricScene(oldEdit)},
		{"added entity", archive, added, other(current), other(metricScene(added))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, pair := range [][2][]byte{{tc.left, tc.right}, {tc.right, tc.left}} {
				result, err := SceneWithCodec(c, tc.base, pair[0], pair[1], nil)
				if err != nil || len(result.Conflicts) != 0 || !bytes.Equal(result.Data, tc.want) {
					t.Fatalf("merge: %v %+v\n%s", err, result.Conflicts, result.Data)
				}
				scene, err := c.Parse(result.Data)
				if err != nil {
					t.Fatal(err)
				}
				again, err := c.Marshal(scene)
				if err != nil || !bytes.Equal(again, result.Data) {
					t.Fatal("not canonical", err)
				}
			}
		})
	}
	if !bytes.Equal(archive, archivedScene(t)) {
		t.Fatal("edited archived bytes in place")
	}
}

func TestMigratedConflictChoices(t *testing.T) {
	c := metricCodec(t)
	base := archivedScene(t)
	edit := func(mass, override string) []byte {
		b := bytes.Replace(base, []byte(`"mass": 0.1`), []byte(`"mass": `+mass), 1)
		return bytes.Replace(b, []byte(`"value": 2.5`), []byte(`"value": `+override), 1)
	}
	old, latest := edit("0.2", "3.5"), metricScene(edit("0.3", "4.5"))
	for _, pair := range [][2][]byte{{old, latest}, {latest, old}} {
		result, err := SceneWithCodec(c, base, pair[0], pair[1], nil)
		if err != nil || len(result.Conflicts) != 2 {
			t.Fatalf("%v %+v", err, result.Conflicts)
		}
		if !bytes.Equal(result.Data, metricScene(pair[0])) {
			t.Fatal("invalid ours preview")
		}
		for i, side := range []Side{Ours, Theirs} {
			choices := map[string]Side{}
			for _, conflict := range result.Conflicts {
				if !strings.HasSuffix(conflict.Path, "mass_kg") || len(conflict.Base) == 0 || len(conflict.Ours) == 0 || len(conflict.Theirs) == 0 {
					t.Fatalf("stale conflict %+v", conflict)
				}
				choices[conflict.Path] = side
			}
			resolved, err := SceneWithCodec(c, base, pair[0], pair[1], choices)
			if err != nil || len(resolved.Conflicts) != 0 || !bytes.Equal(resolved.Data, metricScene(pair[i])) {
				t.Fatalf("%v %s", err, resolved.Data)
			}
		}
	}
}

func TestMigrationFailure(t *testing.T) {
	c := metricCodec(t)
	old := archivedScene(t)
	current := metricScene(old)
	noSteps := c
	noSteps.Migrations = nil
	broken := func(apply func(*world.Document) error) world.SceneCodec {
		b := c
		b.Migrations = new(world.Migrations)
		if err := b.Migrations.Add(world.Migration{From: 1, Name: "bad conversion", Apply: apply}); err != nil {
			t.Fatal(err)
		}
		return b
	}
	fails := broken(func(d *world.Document) error { d.Entities = nil; return errors.New("conversion failed") })
	skips := broken(func(d *world.Document) error { d.SchemaVersion++; return nil })
	replace := func(before, after string) []byte {
		b := bytes.Replace(old, []byte(before), []byte(after), 1)
		if bytes.Equal(old, b) {
			t.Fatalf("missing fixture token %q", before)
		}
		return b
	}
	duplicate := replace(`"value": 2.5}`, `"value": 2.5},
 {"entity":"253d7042-a695-8890-9b37-14f20afa6f0f","component":"worldtest.body","field":"mass_kg","value":3}`)
	for _, tc := range []struct {
		name  string
		codec world.SceneCodec
		data  []byte
		why   string
	}{
		{"missing step", noSteps, old, "no migration"},
		{"failed step", fails, old, "conversion failed"},
		{"version skip", skips, old, "changed schema_version"},
		{"wrong type", c, replace(`"mass": 0.1`, `"mass": "invalid"`), "mass_kg"},
		{"field collision", c, replace(`"mass": 0.1`, `"mass": 0.1,"mass_kg": 4`), "ambiguous mass"},
		{"override collision", c, duplicate, "repeats override"},
		{"missing version", c, replace(`"schema_version": 1,`, ""), "schema_version"},
		{"invalid version", c, replace(`"schema_version": 1`, `"schema_version": 0`), "schema_version"},
		{"stale schema", c, metricScene(replace(`"mass": 0.1`, `"old_mass": 0.1`)), "old_mass"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for i := range 3 {
				triple := [3][]byte{current, current, current}
				triple[i] = tc.data
				got, err := SceneWithCodec(tc.codec, triple[0], triple[1], triple[2], nil)
				if !errors.Is(err, world.ErrScene) || !strings.Contains(err.Error(), tc.why) || got.Data != nil || len(got.Conflicts) != 0 {
					t.Fatalf("input %d: expected %q with no output, got %v %+v", i, tc.why, err, got)
				}
			}
		})
	}
	if !bytes.Equal(old, archivedScene(t)) {
		t.Fatal("failed migration mutated input")
	}
}

func TestFutureSceneVersionConflict(t *testing.T) {
	old := archivedScene(t)
	c := metricCodec(t)
	c.Migrations = nil // A future document must stop even an incomplete chain.
	future := []byte(`{"schema_version":3,"new_feature":true}`)
	check := func(r Result, err error) {
		t.Helper()
		if err != nil || r.Data != nil || len(r.Conflicts) != 1 || r.Conflicts[0].Path != "/" {
			t.Fatalf("expected whole-file conflict without a preview, got %v %+v", err, r)
		}
	}
	for i := range 3 {
		triple := [3][]byte{old, old, old}
		triple[i] = future
		check(SceneWithCodec(c, triple[0], triple[1], triple[2], map[string]Side{"/": Theirs}))
		triple[i] = bytes.Replace(old, []byte(`"schema_version": 1`), []byte(`"schema_version": `+strconv.Itoa(world.SceneVersion+1)), 1)
		check(Scene(worldtest.NewTypes(), triple[0], triple[1], triple[2], map[string]Side{"/": Ours}))
	}
}
