package browser

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"os/exec"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func TestGenerateReferences(t *testing.T) {
	root, _ := setup(t)
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	it, err := Import(ctx, root, "plates.glb", twoPlates(t))
	check(err)
	d, err := ReadMetadata(root, it)
	check(err)
	d.Symbol = "Plates"
	d.Tags = []string{"tableware"}
	check(d.Save(ctx, root))
	old, err := ReadImportSettings(root, it)
	check(err)
	r, err := old.ReviewModel(ctx, root, it)
	check(err)
	r.Incoming[1].Symbol = "Right"
	parts, err := r.Parts()
	check(err)
	raw, err := json.Marshal(parts)
	check(err)
	_, _, err = Reimport(ctx, root, it, old, map[string]jsontext.Value{"parts": raw})
	check(err)
	copy, err := Duplicate(ctx, root, it, nil)
	check(err)
	count, err := GenerateReferences(ctx, root)
	check(err)
	data, err := root.ReadFile(AssetRefsFile)
	check(err)
	if count != 2 || !bytes.Contains(data, []byte(assets.DeriveGUID(it.ID, assets.KindMesh, "mesh/1").String())) || !bytes.Contains(data, []byte(copy.ID.String())) {
		t.Fatal(string(data))
	}
	if !testing.Short() {
		check(project.WriteModule(root.Name()))
		if _, err := root.Stat("go.work"); err == nil {
			check(root.WriteFile("assetrefs/refs_test.go", []byte("package assetrefs\nimport \"testing\"\nfunc TestRefs(t *testing.T) {if Plates()==Right() || len(ByTag(\"tableware\"))!=2 {t.Fatal()}}"), 0600))
			cmd := exec.Command("go", "test", "./assetrefs")
			cmd.Dir = root.Name()
			cmd.Env = append(os.Environ(), "GOWORK="+root.Name()+"/go.work")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatal(err, string(out))
			}
		}
	}
	d, err = ReadMetadata(root, copy)
	check(err)
	d.Symbol = "Right"
	check(d.Save(ctx, root))
	if _, err = GenerateReferences(ctx, root); err == nil {
		t.Fatal("duplicate")
	}
	d, err = ReadMetadata(root, copy)
	check(err)
	d.Symbol = ""
	check(d.Save(ctx, root))
	check(root.WriteFile(AssetRefsFile, []byte("package hand"), 0600))
	if _, err = GenerateReferences(ctx, root); err == nil {
		t.Fatal("overwrote code")
	}
}
