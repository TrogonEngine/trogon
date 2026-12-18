package workflows

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/trogonengine/playtest"
	"github.com/trogonengine/playtest/example/lamps"
)

func TestLampsCLIAndLab(t *testing.T) {
	dir := filepath.Join(filepath.Dir(os.Getenv("GOWORK")), "playtest", "example", "lamps")
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, "testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	binary := filepath.Join(t.TempDir(), "lamps-playtest")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", binary, "./cmd/lamps-playtest")
	build.Dir = dir
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	saved := read("scene.json")
	scene, err := lamps.DecodeScene(saved)
	if err != nil {
		t.Fatal(err)
	}
	lab := lamps.Lab{Project: lamps.Default(), Scene: scene}
	for _, name := range []string{"porch", "storm"} {
		cmd := exec.CommandContext(t.Context(), binary, "-scenario", name)
		cmd.Dir = filepath.Join(dir, "testdata")
		got, err := cmd.Output()
		if name == "porch" && err != nil || name == "storm" && (cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1) {
			t.Fatalf("CLI %s: %v", name, err)
		}
		c, err := lab.Run(t.Context(), name, read("scenarios/"+name+".json"))
		if err != nil || string(got) != c.Evidence()+"\n" {
			t.Fatalf("CLI %s vs lab %+v, %v", got, c, err)
		}
		if c.Seed != 1 || c.Hash == "" || name == "porch" && (c.Failure != "" || c.Step != 2 || c.Tick != 6) ||
			name == "storm" && (c.Failure == "" || !bytes.Contains([]byte(c.Failure), []byte("cellar")) || c.Step != 5 || c.Tick != 45) {
			t.Fatalf("unexpected %s result: %+v", name, c)
		}
		t.Log("CLI and lab", c.Evidence())
	}
	// Keep a real draft. Cancel only after storm has mutated its own copy.
	scene.Lamps["loft"] = true
	before, err := scene.Encode()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	action := lab.Project.Actions["toggle"]
	apply := action.Apply
	action.Apply = func(st *lamps.State, step lamps.Step) error {
		if err := apply(st, step); err != nil {
			return err
		}
		if !st.Lit("loft") || !st.Lit("hall") {
			t.Fatal("missing draft or simulated change")
		}
		cancel()
		return nil
	}
	lab.Project.Actions["toggle"] = action
	c, err := lab.Run(ctx, "storm", read("scenarios/storm.json"))
	if !errors.Is(err, context.Canceled) || c != (playtest.Case{}) {
		t.Fatal(c, err)
	}
	after, err := scene.Encode()
	if err != nil || !bytes.Equal(before, after) || !bytes.Equal(saved, read("scene.json")) {
		t.Fatal("cancellation modified the scene", err)
	}
}
