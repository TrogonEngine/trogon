package standalone

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
)

func TestAssetCommand(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../panels/character/testdata")); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	run := func(from, to, token string) error {
		buf.Reset()
		return assetCommand(t.Context(), &buf, dir, from, to, token)
	}
	if err := run("", "", ""); err != nil {
		t.Fatal(err)
	}
	var graph browser.Dependencies
	const from = "parts/hair_a.gltf"
	const to = "parts/curly.gltf"
	if err := json.Unmarshal(buf.Bytes(), &graph); err != nil || len(graph.Consumers[from]) != 1 {
		t.Fatal(err)
	}
	if err := run(from, to, ""); err != nil {
		t.Fatal(err)
	}
	var plan browser.MovePlan
	if err := json.Unmarshal(buf.Bytes(), &plan); err != nil || len(plan.Token) != 64 || len(plan.Rewrites) != 1 {
		t.Fatal(err, plan)
	}
	if err := assetCommand(t.Context(), io.Discard, dir, from, to, "invalid"); !errors.Is(err, document.ErrExternal) {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, to)); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := run(from, to, plan.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, to)); err != nil {
		t.Fatal(err)
	}
}
