package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The test program also plays the tool: it copies its input in upper case.
func TestMain(m *testing.M) {
	if os.Getenv("ASSETLINK_TEST_TOOL") == "" {
		os.Exit(m.Run())
	}
	b, err := os.ReadFile(os.Args[1])
	if err != nil || bytes.Contains(b, []byte("bad")) {
		os.Exit(1)
	}
	if os.WriteFile(os.Args[2], bytes.ToUpper(b), 0o644) != nil {
		os.Exit(1)
	}
}

// project is a folder with a tools file for .low files and one of them.
func project(t *testing.T) (dir, tools string) {
	t.Helper()
	t.Setenv("ASSETLINK_TEST_TOOL", "1")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(map[string]any{"tools": []any{
		map[string]any{"name": "upper", "from": []string{".low"}, "to": ".txt", "command": []string{self, "{in}", "{out}"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	dir, tools = t.TempDir(), filepath.Join(t.TempDir(), "tools.json")
	write(t, tools, string(b))
	write(t, filepath.Join(dir, "a.low"), "one")
	return dir, tools
}

func write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestOnce(t *testing.T) {
	dir, tools := project(t)
	to := t.TempDir()
	if err := run(t.Context(), []string{"-once", "-tools", tools, "-to", to, dir}, io.Discard); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(to, "a.low.txt")
	if b, err := os.ReadFile(out); string(b) != "ONE" {
		t.Fatalf("got %q, %v", b, err)
	}
	write(t, out, "edited")
	if err := run(t.Context(), []string{"-once", "-force", "-tools", tools, "-to", to, dir}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(out); string(b) != "ONE" {
		t.Errorf("-force left %q", b)
	}
	write(t, filepath.Join(dir, "b.low"), "bad")
	if err := run(t.Context(), []string{"-once", "-tools", tools, "-to", to, dir}, io.Discard); err == nil || !strings.Contains(err.Error(), "1 of 1 files failed") {
		t.Errorf("got %v for a file that fails", err)
	}
}

func TestWatch(t *testing.T) {
	for _, mode := range []string{"-poll=false", "-poll"} {
		dir, tools := project(t)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- run(ctx, []string{mode, "-tools", tools, dir}, io.Discard) }()
		wait := func(want string) {
			t.Helper()
			for end := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
				b, _ := os.ReadFile(filepath.Join(dir, "a.low.txt"))
				if string(b) == want {
					return
				}
				if time.Now().After(end) {
					t.Fatalf("%s: got %q, want %q", mode, b, want)
				}
			}
		}
		wait("ONE")
		write(t, filepath.Join(dir, "a.low"), "second")
		wait("SECOND")
		cancel()
		if err := <-done; err != nil {
			t.Errorf("%s: stopped with %v", mode, err)
		}
	}
}

func TestBadArguments(t *testing.T) {
	for _, c := range []struct {
		want string
		args []string
	}{
		{"one folder", []string{"a", "b"}},
		{"not defined", []string{"-nope"}},
		{"none.json", []string{"-tools", "none.json"}},
		{"none", []string{"-once", filepath.Join(t.TempDir(), "none")}},
		{"none", []string{filepath.Join(t.TempDir(), "none")}},
		{"none", []string{"-install-blender", "-blender", filepath.Join(t.TempDir(), "none")}},
	} {
		if err := run(t.Context(), c.args, io.Discard); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: got %v, want %q", c.args, err, c.want)
		}
	}
}
