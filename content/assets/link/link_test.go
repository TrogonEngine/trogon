package link_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/content/assets/link"
)

var quiet = slog.New(slog.DiscardHandler)

// copier is a tool that copies .src to .out and reads side.dep.
type copier struct {
	ran    []string
	dep    string
	fail   error
	during func()
	closed bool
}

func (*copier) Name() string         { return "copier" }
func (*copier) Extensions() []string { return []string{".src"} }
func (*copier) Output() string       { return ".out" }
func (c *copier) Close() error       { c.closed = true; return nil }
func (c *copier) Convert(_ context.Context, in, out string) (link.Report, error) {
	c.ran = append(c.ran, filepath.Base(in))
	if c.during != nil {
		c.during()
	}
	if c.fail != nil {
		return link.Report{}, c.fail
	}
	data, err := os.ReadFile(in)
	if err != nil {
		return link.Report{}, err
	}
	r := link.Report{Warnings: []string{"a warning"}}
	if c.dep != "" {
		r.Deps = []string{c.dep}
	}
	return r, os.WriteFile(out, data, 0o644)
}

func write(t *testing.T, dir, name, text string) string {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func open(t *testing.T, cfg link.Config) *link.Link {
	t.Helper()
	cfg.Log = quiet
	l, err := link.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := l.Close(); err != nil {
			t.Error(err)
		}
	})
	return l
}

func sync(t *testing.T, l *link.Link) []link.Result {
	t.Helper()
	r, err := l.Sync(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSync(t *testing.T) {
	dir, to := t.TempDir(), t.TempDir()
	write(t, dir, "b.SRC", "b")
	write(t, dir, "props/a.src", "a")
	write(t, dir, ".hidden/c.src", "c")
	write(t, dir, ".d.src", "d")
	write(t, dir, "notes.txt", "n")
	c := &copier{}
	l := open(t, link.Config{From: dir, To: to, Tools: []link.Tool{c}})

	r := sync(t, l)
	if len(r) != 2 || r[0].Output != "b.SRC.out" || r[1].Output != "props/a.src.out" || r[0].Err != nil || !slices.Equal(r[0].Warnings, []string{"a warning"}) {
		t.Fatalf("first sync: %+v", r)
	}
	if got, _ := os.ReadFile(filepath.Join(to, "props", "a.src.out")); string(got) != "a" {
		t.Fatalf("output %q", got)
	}
	if r := sync(t, l); len(r) != 0 {
		t.Fatalf("nothing changed, but converted %+v", r)
	}
	// A second link reads the first one's records.
	write(t, dir, "b.SRC", "b2")
	again := open(t, link.Config{From: dir, To: to, Tools: []link.Tool{c}})
	if r := sync(t, again); len(r) != 1 || r[0].Source != "b.SRC" {
		t.Fatalf("after a change: %+v", r)
	}
	if err := os.Remove(filepath.Join(to, "b.SRC.out")); err != nil {
		t.Fatal(err)
	}
	if r := sync(t, again); len(r) != 1 {
		t.Fatalf("after the output went: %+v", r)
	}
	if r, err := again.Rebuild(t.Context()); err != nil || len(r) != 2 {
		t.Fatalf("rebuild: %+v, %v", r, err)
	}
}

// A fresh checkout has results but no records, and perhaps no programs.
func TestSyncTrustsCheckout(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.src", "a")
	write(t, dir, "a.src.out", "committed")
	c := &copier{}
	l := open(t, link.Config{From: dir, Tools: []link.Tool{c}})
	if r := sync(t, l); len(r) != 0 || len(c.ran) != 0 {
		t.Fatalf("converted %+v", r)
	}
	write(t, dir, "a.src", "edited")
	if r := sync(t, l); len(r) != 1 {
		t.Fatalf("the edit was missed: %+v", r)
	}
}

// The first edit after a fresh checkout finds out what the originals read. A
// committed result stays until one of those files changes.
func TestCheckoutLearnsDependencies(t *testing.T) {
	checkout := func(t *testing.T) (string, *copier, *link.Link) {
		dir := t.TempDir()
		write(t, dir, "a.src", "a")
		write(t, dir, "a.src.out", "committed")
		c := &copier{dep: write(t, dir, "tex/wood.png", "1")}
		l := open(t, link.Config{From: dir, Tools: []link.Tool{c}})
		sync(t, l)
		return dir, c, l
	}
	edit := func(t *testing.T, dir, name string) {
		t.Helper()
		later := time.Now().Add(time.Second) // file times are coarse
		if err := os.Chtimes(write(t, dir, name, "2"), later, later); err != nil {
			t.Fatal(err)
		}
	}
	changed := func(t *testing.T, l *link.Link, name string) []link.Result {
		t.Helper()
		r, err := l.Changed(t.Context(), []string{name})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	result := func(t *testing.T, dir string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, "a.src.out"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	t.Run("watched", func(t *testing.T) {
		dir, _, l := checkout(t)
		edit(t, dir, "tex/wood.png")
		if r := changed(t, l, "tex/wood.png"); len(r) != 1 || r[0].Err != nil || result(t, dir) != "a" {
			t.Fatalf("%+v, result %q", r, result(t, dir))
		}
	})
	t.Run("not watched", func(t *testing.T) {
		dir, c, l := checkout(t)
		edit(t, dir, "tex/wood.png")
		again := open(t, link.Config{From: dir, Tools: []link.Tool{c}})
		if r := sync(t, again); len(r) != 1 || r[0].Err != nil || result(t, dir) != "a" {
			t.Fatalf("%+v, result %q", r, result(t, dir))
		}
		if r := sync(t, l); len(r) != 0 {
			t.Fatalf("converted again: %+v", r)
		}
	})
	t.Run("another file", func(t *testing.T) {
		dir, c, l := checkout(t)
		for _, name := range []string{"level.scene", "a.src.out.meta"} {
			edit(t, dir, name)
			if r := changed(t, l, name); len(r) != 0 || len(c.ran) != 0 {
				t.Fatalf("%s: ran %v, %+v", name, c.ran, r)
			}
		}
		for range 2 {
			edit(t, dir, "notes.txt")
			if r := changed(t, l, "notes.txt"); len(r) != 0 || len(c.ran) != 1 || result(t, dir) != "committed" {
				t.Fatalf("ran %v, %+v, result %q", c.ran, r, result(t, dir))
			}
		}
		edit(t, dir, "tex/wood.png")
		if r := changed(t, l, "tex/wood.png"); len(r) != 1 || result(t, dir) != "a" {
			t.Fatalf("%+v, result %q", r, result(t, dir))
		}
	})
	t.Run("without the program", func(t *testing.T) {
		dir, c, l := checkout(t)
		c.fail = errors.New("not installed")
		for range 2 {
			edit(t, dir, "tex/wood.png")
			if r := changed(t, l, "tex/wood.png"); len(r) != 0 || len(c.ran) != 1 || result(t, dir) != "committed" {
				t.Fatalf("ran %v, %+v, result %q", c.ran, r, result(t, dir))
			}
		}
	})
}

// A tool may name what it read through links or past them, and the project may
// lie behind one.
func TestChangedThroughLinks(t *testing.T) {
	for _, resolved := range []bool{false, true} {
		disk, project := t.TempDir(), filepath.Join(t.TempDir(), "project")
		if err := os.Symlink(disk, project); err != nil {
			t.Skip(err)
		}
		write(t, disk, "assets/a.src", "a")
		write(t, disk, "assets/wood.png", "1")
		dir := filepath.Join(project, "assets")
		c := &copier{dep: filepath.Join(dir, "wood.png")}
		if resolved {
			var err error
			if c.dep, err = filepath.EvalSymlinks(c.dep); err != nil {
				t.Fatal(err)
			}
		}
		l := open(t, link.Config{From: dir, Tools: []link.Tool{c}})
		sync(t, l)
		write(t, dir, "wood.png", "2")
		if r, err := l.Changed(t.Context(), []string{"wood.png"}); err != nil || len(r) != 1 {
			t.Errorf("resolved %v: converted %+v, %v", resolved, r, err)
		}
	}
}

func TestChanged(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.src", "a")
	write(t, dir, "b.src", "b")
	c := &copier{dep: write(t, dir, "tex/wood.png", "1")}
	l := open(t, link.Config{From: dir, Tools: []link.Tool{c}})
	changed := func(paths ...string) []string {
		t.Helper()
		c.ran = nil
		if _, err := l.Changed(t.Context(), paths); err != nil {
			t.Fatal(err)
		}
		return c.ran
	}
	// The first pass discovers wood.png. The second verifies it did not change.
	if got := changed("a.src", "a.src.out", ".a.src", "gone.src"); !slices.Equal(got, []string{"a.src", "a.src"}) {
		t.Fatalf("converted %v", got)
	}
	sync(t, l)
	write(t, dir, "tex/wood.png", "2")
	if got := changed("tex/wood.png"); !slices.Equal(got, []string{"a.src", "b.src"}) {
		t.Fatalf("a dependency changed, converted %v", got)
	}
	if got := changed("tex/wood.png", "a.src"); len(got) != 0 {
		t.Fatalf("nothing changed, converted %v", got)
	}
	// A dependency no longer read is forgotten.
	c.dep = ""
	write(t, dir, "a.src", "a2")
	changed("a.src")
	write(t, dir, "tex/wood.png", "3")
	if got := changed("tex/wood.png"); !slices.Equal(got, []string{"b.src"}) {
		t.Fatalf("converted %v", got)
	}
}

// A file saved again while it converts is converted again.
func TestSaveDuringConversion(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.src", "1")
	c := &copier{}
	c.during = func() { c.during = nil; write(t, dir, "a.src", "2") }
	l := open(t, link.Config{From: dir, Tools: []link.Tool{c}})
	sync(t, l)
	if r := sync(t, l); len(r) != 1 {
		t.Fatalf("the second save was lost: %+v", r)
	}
}

func TestFailureIsRetriedAndContained(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.src", "a")
	write(t, dir, "b.src", "b")
	c := &copier{fail: errors.New("broken")}
	l := open(t, link.Config{From: dir, Tools: []link.Tool{c}})
	if r := sync(t, l); len(r) != 2 || r[0].Err == nil || r[1].Err == nil {
		t.Fatalf("%+v", r)
	}
	c.fail = nil
	if r := sync(t, l); len(r) != 2 || r[0].Err != nil {
		t.Fatalf("%+v", r)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := l.Rebuild(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled: %v", err)
	}
}

func TestNewRefuses(t *testing.T) {
	dir := t.TempDir()
	for name, cfg := range map[string]link.Config{
		"missing": {From: filepath.Join(dir, "none")},
		"a file":  {From: write(t, dir, "file", "")},
		"to":      {From: dir, To: filepath.Join(dir, "none")},
	} {
		if _, err := link.New(cfg); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestReadTools(t *testing.T) {
	dir := t.TempDir()
	good := `{"tools": [{"name": "cp", "from": [".hip"], "to": ".glb", "command": ["cp", "{in}", "{out}"]}]}`
	tools, err := link.ReadTools(write(t, dir, "good.json", good))
	if err != nil || len(tools) != 1 || tools[0].Name() != "cp" || tools[0].Output() != ".glb" {
		t.Fatalf("%v, %v", tools, err)
	}
	for text, want := range map[string]string{
		`{`:                "unexpected",
		`{"tool": []}`:     "tool",
		`{"tools":[null]}`: "null",
		strings.Replace(good, `"cp", "from"`, `"", "from"`, 1): "no name",
		strings.Replace(good, `[".hip"]`, `["hip"]`, 1):        "from",
		strings.Replace(good, `[".hip"]`, `[]`, 1):             "from",
		strings.Replace(good, `".glb"`, `"/../x"`, 1):          "to needs",
		strings.Replace(good, `".glb"`, `".hip"`, 1):           "to needs",
		strings.Replace(good, `"{out}"`, `"out"`, 1):           "{out}",
	} {
		if _, err := link.ReadTools(write(t, dir, "bad.json", text)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want an error about %q", text, err, want)
		}
	}
	if _, err := link.ReadTools(filepath.Join(dir, "none.json")); err == nil {
		t.Error("no error for a missing file")
	}
}

// TestMain lets the test binary stand in for a converter program.
func TestMain(m *testing.M) {
	if mode := os.Getenv("LINK_TEST_PROGRAM"); mode != "" {
		in, out := os.Args[1], os.Args[2]
		data, err := os.ReadFile(in)
		switch {
		case err != nil || mode == "fail":
			fmt.Fprintln(os.Stderr, "cannot read that")
			os.Exit(3)
		case mode == "copy":
			if os.WriteFile(out, data, 0o644) != nil {
				os.Exit(4)
			}
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestCommand(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write(t, dir, "my model.hip", "data")
	l := open(t, link.Config{From: dir, Tools: []link.Tool{&link.Command{Tool: "test", From: []string{".hip"}, To: ".glb", Args: []string{self, "{in}", "{out}"}}}})
	for _, c := range []struct{ mode, want string }{{"fail", "cannot read that"}, {"silent", "wrote no file"}, {"copy", ""}} {
		t.Setenv("LINK_TEST_PROGRAM", c.mode)
		r := sync(t, l)
		if len(r) != 1 {
			t.Fatalf("%s: %+v", c.mode, r)
		}
		if err := r[0].Err; c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Fatalf("%s: got %v, want %q", c.mode, err, c.want)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if want := []string{".engine", "my model.hip", "my model.hip.glb"}; !slices.Equal(names, want) {
		t.Fatalf("files %v, want %v", names, want)
	}
}

func TestBlenderMissing(t *testing.T) {
	b := &link.Blender{Path: filepath.Join(t.TempDir(), "blender")}
	if _, err := b.Convert(t.Context(), "a.blend", "a.glb"); err == nil || !strings.Contains(err.Error(), "blender") {
		t.Fatalf("got %v", err)
	}
	if err := link.InstallBlenderAddon(t.Context(), b.Path); err == nil {
		t.Fatal("installed into nothing")
	}
}

func TestBlenderAddon(t *testing.T) {
	data, err := link.BlenderAddon()
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range z.File {
		names = append(names, f.Name)
	}
	if !slices.Contains(names, "trogon_link/__init__.py") || !slices.Contains(names, "trogon_link/export.py") {
		t.Fatalf("add-on holds %v", names)
	}
}

func TestDependencySavedDuringConversion(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "x.src", "input")
	c := &copier{dep: write(t, dir, "x.dep", "v1")}
	l := open(t, link.Config{From: dir, Tools: []link.Tool{c}})
	sync(t, l)
	c.ran = nil
	write(t, dir, "x.dep", "v2")
	c.during = func() { c.during = nil; write(t, dir, "x.dep", "v3") }
	if r := sync(t, l); len(r) != 1 || r[0].Err != nil || len(c.ran) != 2 {
		t.Fatalf("want one retry, got %v: %+v", c.ran, r)
	}
	if r := sync(t, l); len(r) != 0 {
		t.Fatal("stable result not cached")
	}
}
