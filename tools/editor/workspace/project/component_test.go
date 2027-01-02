package project

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewComponent(t *testing.T) {
	root := filepath.Join(t.TempDir(), "game")
	if err := Create(root, "Game"); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	file, err := NewComponent(root, "health points")
	if err != nil || file != "components/healthpoints/healthpoints.go" {
		t.Fatal(file, err)
	}
	if s := read(file); !strings.Contains(s, "type HealthPoints struct") || !strings.Contains(s, "name=game.health_points id=1000000 ") || strings.Contains(s, "@") {
		t.Fatal(s)
	}
	if !strings.Contains(read("go.mod"), "module mygame") {
		t.Fatal("no module")
	}
	second, err := NewComponent(root, "Spin")
	if err != nil || !strings.Contains(read(second), "id=1000001 ") {
		t.Fatal("the next ID", err)
	}
	for _, bad := range []string{"", " ", "../x", "a/b", "2fast", "naïve", "map", "main", "new", "internal", "Spin", "spin", "health_points", strings.Repeat("a", 60)} {
		if file, err := NewComponent(root, bad); err == nil {
			t.Fatalf("%q made %s", bad, file)
		}
	}

	if testing.Short() || engineCheckout() == "" {
		t.Skip("the rest runs the Go tool on the engine's sources")
	}
	generated := read("components/spin/schema_gen.go")
	for _, args := range [][]string{{"vet", "./..."}, {"generate", "./..."}} {
		cmd := exec.Command("go", args...)
		cmd.Dir, cmd.Env = root, append(os.Environ(), "GOWORK=", "GOFLAGS=", "GOPROXY=off")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go %v: %v\n%s", args, err, out)
		}
	}
	if got := read("components/spin/schema_gen.go"); got != generated {
		t.Fatalf("the engine writes schema_gen.go in another way now; copy it to the template:\n%s", got)
	}
}
