package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func TestBuildChecksStagedScriptsBeforeGo(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Lift")
	if err := CreateFrom(root, "Lift", "lift"); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	writeFiles(t, out, map[string]string{"earlier/save": "keep"})
	b := Build{Root: root, Name: "Lift", Program: filepath.Join(root, "game"), Out: out, Target: Targets[HostTarget()]}
	t.Setenv("PATH", "")
	const file = "scripts/lift.tmod"
	writeFiles(t, root, map[string]string{file: "func update(){\n x=missing\n}"})
	// Fix the original after staging. The build should still reject the
	// copy that would have been shipped.
	b.Step = func(step string, _, _ int) {
		if step == "Checking entity scripts" {
			writeFiles(t, root, map[string]string{file: "func update(){}"})
		}
	}
	_, err := b.Run(t.Context())
	for _, want := range []string{FirstScene, "Lift", file, "line 2, column 4", "missing"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("expected %q in %v", want, err)
		}
	}
	b.Step = nil
	if err := os.Rename(filepath.Join(root, file), filepath.Join(root, "scripts/draft.tmod")); err != nil {
		t.Fatal(err)
	}
	if _, err = b.Run(t.Context()); err == nil || !strings.Contains(filepath.ToSlash(err.Error()), file) {
		t.Fatal(err)
	}
	list, err := os.ReadDir(out)
	if err != nil || len(list) != 1 || list[0].Name() != "earlier" {
		t.Fatal(list, err)
	}
	if data, err := os.ReadFile(filepath.Join(out, "earlier/save")); err != nil || string(data) != "keep" {
		t.Fatal(string(data), err)
	}
}

func TestBuildResolvesPrefabScripts(t *testing.T) {
	root := t.TempDir()
	prefab, marker := assets.NewGUID(), uuid.New()
	meta, err := (&bake.Meta{SchemaVersion: bake.MetaSchemaVersion, GUID: prefab, Importer: "prefab"}).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	const base = "scripts/base.tmod"
	const other = "scripts/other.tmod"
	instance := `{"schema_version":1,"entities":[],"instances":[{"id":"` + uuid.New().String() + `","prefab":"` + prefab.String() + `"`
	part := `{"schema_version":1,"entities":[{"id":"` + marker.String() + `","components":{"world.transform":{},"gameplay.script":{"file":"` + base + `"}}}]}`
	writeFiles(t, root, map[string]string{
		"p.prefab.meta": string(meta), "p.prefab": part,
		"level.scene.meta": "{}", "level.scene": instance + `}]}`,
		base: "func update(){x=bad}", other: "func init(){x=1/0};func update(){}",
		"scripts/draft.tmod": "unfinished!",
	})
	check := func() error {
		files, err := gameFiles(os.DirFS(root))
		if err != nil {
			t.Fatal(err)
		}
		return checkGameScripts(t.Context(), root, files)
	}
	if err := check(); err == nil || !strings.Contains(err.Error(), base) {
		t.Fatalf("inherited script: %v", err)
	}
	override := instance + `,"overrides":[{"entity":"` + marker.String() + `","component":"gameplay.script","field":"file","value":"` + other + `"}]}]}`
	writeFiles(t, root, map[string]string{"level.scene": override})
	if err := check(); err != nil {
		t.Fatalf("should not compile unused files or run init: %v", err)
	}
	writeFiles(t, root, map[string]string{other: "func update(){dt=0}"})
	if err := check(); err == nil || !strings.Contains(err.Error(), other) {
		t.Fatalf("override: %v", err)
	}
	writeFiles(t, root, map[string]string{"p.prefab": strings.Replace(part, `"world.transform":{},`, "", 1)})
	if err := check(); err == nil || !strings.Contains(err.Error(), "needs a transform") {
		t.Fatal(err)
	}
}
