package browser

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestImportPaths(t *testing.T) {
	sep := string(filepath.ListSeparator)
	got := ImportPaths("file:///tmp/a%20b.png\n /tmp/c.gltf" + sep + "/tmp/d.png \n\n")
	want := []string{filepath.FromSlash("/tmp/a b.png"), "/tmp/c.gltf", "/tmp/d.png"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatal(got)
	}
}

func TestMoveTarget(t *testing.T) {
	for _, item := range []struct{ input, want string }{
		{" trees/oak ", "trees/oak.png"}, {"trees/oak.PNG", "trees/oak.PNG"},
		{"../oak.png", ""}, {"oak.wav", ""}, {"oak.png", ""}, {"dir/oak#1.png", ""},
	} {
		got, err := MoveTarget("oak.png", item.input)
		if (err == nil) != (item.want != "") || err == nil && got != item.want {
			t.Errorf("%q: got %q, %v", item.input, got, err)
		}
	}
}
