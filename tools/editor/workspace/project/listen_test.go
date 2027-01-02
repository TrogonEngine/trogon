package project

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestListen(t *testing.T) {
	game := filepath.Join("..", "..", "..", "..", "examples", "platforms")
	names, err := Scenarios(game)
	if err != nil || !slices.Contains(names, "testdata/scenarios/arrivals.json") {
		t.Fatal(names, err)
	}
	rep, err := Listen(t.Context(), game, filepath.Join(game, names[slices.Index(names, "testdata/scenarios/arrivals.json")]), nil)
	if err != nil || len(rep.EventSounds) == 0 || len(rep.Mix.Timeline) == 0 {
		t.Fatalf("%+v, %v", rep, err)
	}
	// A failed scenario still has its report.
	fails := filepath.Join(t.TempDir(), "fails.json")
	if err := os.WriteFile(fails, []byte(`{"ticks": 5, "arrivals": 99, "listener": [0, 1, 9]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if rep, err := Listen(t.Context(), game, fails, nil); rep == nil || err == nil || !strings.Contains(err.Error(), "want 99") {
		t.Errorf("%v, %v", rep, err)
	}
	if rep, err := Listen(t.Context(), game, fails+".missing", nil); rep != nil || err == nil {
		t.Errorf("no scenario: %v, %v", rep, err)
	}
}

// TestListenStopsAProgramThatPrintsTooMuch prints a megabyte more than fits,
// to the output or to the errors.
func TestListenStopsAProgramThatPrintsTooMuch(t *testing.T) {
	game := t.TempDir()
	for name, text := range map[string]string{
		"go.mod": "module loud\n\ngo 1.27\n",
		"main.go": fmt.Sprintf(`package main

import (
	"os"
	"path/filepath"
)

func main() {
	to := map[string]*os.File{"output": os.Stdout, "errors": os.Stderr}[filepath.Base(os.Args[2])]
	for range %d {
		to.Write(make([]byte, 1<<20))
	}
}
`, maxReport>>20+1),
	} {
		if err := os.WriteFile(filepath.Join(game, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, to := range []string{"output", "errors"} {
		if rep, err := Listen(t.Context(), game, to, nil); rep != nil || err == nil || !strings.Contains(err.Error(), "printed too much") {
			t.Errorf("%s: %v, %v", to, rep, err)
		}
	}
}
