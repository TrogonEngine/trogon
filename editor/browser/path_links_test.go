package browser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The names in a glTF are percent-encoded: they lead to the file, and a move
// writes them encoded again.
func TestEncodedModelLinks(t *testing.T) {
	r, png := setup(t)
	linkOK(t, r.MkdirAll("models", 0700))
	linkOK(t, r.WriteFile("old wood.png", png, 0600))
	linkOK(t, r.WriteFile("tábua.png", png, 0600))
	linkOK(t, r.WriteFile("kit.gltf", []byte(`{"asset":{"version":"2.0"},"images":[{"uri":"old%20wood.png"},{"uri":"t%C3%A1bua.png"},{"uri":"tábua.png"}]}`), 0600))
	g, err := Inspect(t.Context(), r)
	linkOK(t, err)
	if len(g.Broken) != 0 || len(g.Consumers["old wood.png"]) != 1 || len(g.Consumers["tábua.png"]) != 2 {
		t.Fatal(g.Broken, g.Consumers)
	}
	p, err := ReviewMove(t.Context(), r, "old wood.png", "models/100% new.png")
	linkOK(t, err)
	linkOK(t, ConfirmMove(t.Context(), r, p.From, p.To, p.Token))
	if data := string(contents(t, r, "kit.gltf")); !strings.Contains(data, `{"uri":"models/100%25%20new.png"},{"uri":"t%C3%A1bua.png"}`) {
		t.Fatal(data)
	}
	if g, err = Inspect(t.Context(), r); err != nil || len(g.Broken) != 0 || len(g.Consumers["models/100% new.png"]) != 1 {
		t.Fatal(g.Broken, g.Consumers, err)
	}
}

// A model from outside the project brings the files it names.
func TestImportEncodedModel(t *testing.T) {
	r, png := setup(t)
	dir := t.TempDir()
	linkOK(t, os.WriteFile(filepath.Join(dir, "old wood.png"), png, 0600))
	linkOK(t, os.WriteFile(filepath.Join(dir, "kit.gltf"), []byte(`{"asset":{"version":"2.0"},"images":[{"uri":"old%20wood.png"}]}`), 0600))
	_, err := ImportFile(t.Context(), r, ".", filepath.Join(dir, "kit.gltf"))
	linkOK(t, err)
	contents(t, r, "old wood.png")
}
