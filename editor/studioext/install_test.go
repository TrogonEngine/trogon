package studioext

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestInstallations(t *testing.T) {
	cache := t.TempDir()
	data := []byte(`[{"module":"github.com/example/draw","version":"v1.2.3"}]`)
	write := func(path string, b []byte) {
		t.Helper()
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	tmp := filepath.Join(cache, "binary")
	write(tmp, []byte("first"))
	id, err := digest(tmp, data)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(cache, id)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, executable())
	write(path, []byte("first"))
	write(filepath.Join(dir, manifest), data)
	if err := os.Mkdir(filepath.Join(cache, ".building-1"), 0700); err != nil {
		t.Fatal(err)
	}
	all, err := Installed(cache)
	if err != nil || len(all) != 1 || all[0].ID != id {
		t.Fatal(all, err)
	}
	build := all[0]
	if got, err := build.Executable(cache); err != nil || got != path {
		t.Fatal(got, err)
	}
	if _, err := (Installation{ID: "../other"}).Executable(cache); err == nil {
		t.Fatal("bad ID")
	}
	write(filepath.Join(dir, manifest), []byte("[]"))
	if _, err := build.Executable(cache); err == nil {
		t.Fatal("changed sources")
	}
	write(filepath.Join(dir, manifest), data)
	write(path, []byte("changed"))
	if _, err := build.Executable(cache); err == nil {
		t.Fatal("changed binary")
	}
	if err := build.Remove(cache); err == nil {
		t.Fatal("deleted a changed build")
	}
	write(path, []byte("first"))
	extra := filepath.Join(dir, "keep")
	write(extra, []byte("mine"))
	if err := build.Remove(cache); err == nil {
		t.Fatal("unexpected files")
	}
	if err := os.Remove(extra); err != nil {
		t.Fatal(err)
	}
	if err := build.Remove(cache); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("deleted build folder still present")
	}
	if _, err := os.Stat(tmp); err != nil {
		t.Fatal("unrelated file removed")
	}
}

func TestFailedInstallLeavesNoEntry(t *testing.T) {
	cache := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Install(ctx, cache, nil, io.Discard); err == nil {
		t.Fatal("cancelled install")
	}
	if _, err := Install(t.Context(), cache, []Source{{Module: "invalid"}}, io.Discard); err == nil {
		t.Fatal("invalid install")
	}
	if files, err := os.ReadDir(cache); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}

func TestInstallReloadAndRollback(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs two Studio executables")
	}
	t.Setenv("GOPROXY", "off")
	cache := t.TempDir()
	dir := filepath.Join(t.TempDir(), "brush")
	if err := Scaffold(dir, "github.com/example/brush"); err != nil {
		t.Fatal(err)
	}
	source, err := Local(dir)
	if err != nil {
		t.Fatal(err)
	}
	check := func(b Installation, want bool) {
		t.Helper()
		path, err := b.Executable(cache)
		if err != nil {
			t.Fatal(err)
		}
		out, err := exec.CommandContext(t.Context(), path, "-extension-report").Output()
		if err != nil || bytes.Contains(out, []byte(source.Module)) != want {
			t.Fatal(err, string(out))
		}
	}
	var log bytes.Buffer
	first, err := Install(t.Context(), cache, []Source{source}, &log)
	if err != nil {
		t.Fatal(err, log.String())
	}
	check(first, true)
	if err := os.WriteFile(filepath.Join(dir, "plugin.go"), []byte("package broken\nthis is not valid Go"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(t.Context(), cache, []Source{source}, &log); err == nil {
		t.Fatal("installed invalid plugin")
	}
	check(first, true)
	clean, err := Install(t.Context(), cache, nil, &log)
	if err != nil {
		t.Fatal(err, log.String())
	}
	check(clean, false)
	list, err := Installed(cache)
	if err != nil || len(list) != 2 || list[0].ID != clean.ID || list[1].ID != first.ID {
		t.Fatal(list, err)
	}
	check(list[1], true)
}
