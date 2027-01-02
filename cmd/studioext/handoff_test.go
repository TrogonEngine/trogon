package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/studioext"
)

func TestBrokenPluginSignalsRecovery(t *testing.T) {
	if testing.Short() {
		t.Skip("links a custom Studio host")
	}
	t.Setenv("GOPROXY", "off")
	root := t.TempDir()
	src := filepath.Join(root, "broken")
	if err := studioext.Scaffold(src, "github.com/example/broken"); err != nil {
		t.Fatal(err)
	}
	const code = `package workspace
import "github.com/trogonengine/trogon/foundation/core"
func New() core.Plugin { panic("constructor failed") }`
	if err := os.WriteFile(filepath.Join(src, "plugin.go"), []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	exe := filepath.Join(root, "studio")
	if err := run(t.Context(), []string{"install", exe, src}, &log); err != nil {
		t.Fatal(err, log.String())
	}
	// A report can inspect linked sources even when the constructor fails.
	if out, err := exec.CommandContext(t.Context(), exe, "-extension-report").CombinedOutput(); err != nil || !bytes.Contains(out, []byte("github.com/example/broken")) {
		t.Fatal(err, string(out))
	}
	cmd := exec.CommandContext(t.Context(), exe, "--studio-handoff", "-project", root)
	cmd.Stdin = bytes.NewBufferString("{}")
	out, err := cmd.CombinedOutput()
	var failure *exec.ExitError
	if !errors.As(err, &failure) || failure.ExitCode() != 75 || !bytes.Contains(out, []byte("constructor failed")) || !bytes.Contains(out, []byte("github.com/example/broken")) {
		t.Fatal("expected a pre-open failure for the original host", err, string(out))
	}
}
