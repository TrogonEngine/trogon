package studio

import (
	"os"
	"path/filepath"
	"testing"
)

// TestPreviewSaveMode: a new project file is as readable as any other.
func TestPreviewSaveMode(t *testing.T) {
	root := t.TempDir()
	plain := filepath.Join(root, "plain")
	if err := os.WriteFile(plain, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	d := &previewDocument{name: "new.json", encode: func() ([]byte, error) { return []byte("{}"), nil }}
	if err := d.save(root); err != nil {
		t.Fatal(err)
	}
	want, err := os.Stat(plain)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.Stat(filepath.Join(root, d.name))
	if err != nil || got.Mode() != want.Mode() {
		t.Fatalf("mode %v, want %v (%v)", got.Mode(), want.Mode(), err)
	}
}
