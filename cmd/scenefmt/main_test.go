package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func scenefmt(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(args, &out, &errb)
	return code, out.String() + errb.String()
}

// copyDir copies the files of testdata/dir into a temporary directory.
func copyDir(t *testing.T, dir string) string {
	t.Helper()
	dst := t.TempDir()
	ents, err := os.ReadDir(filepath.Join("testdata", dir))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		b, err := os.ReadFile(filepath.Join("testdata", dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, e.Name()), b, 0o640); err != nil {
			t.Fatal(err)
		}
	}
	return dst
}

func TestCheckGood(t *testing.T) {
	// room.scene and copy.scene hold the same entities under different
	// scene GUIDs, and nometa.prefab under its path: no identity repeats.
	if code, out := scenefmt(t, "-check", "testdata/good"); code != 0 || out != "" {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

// A file named twice, by different spellings, is one file: its identities
// do not repeat in "another" file with the same scene key.
func TestCheckSameFileTwice(t *testing.T) {
	abs, err := filepath.Abs("testdata/good/room.scene")
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"testdata/good/room.scene", "./testdata/good/room.scene"},
		{"testdata/good/room.scene", abs},
		{"testdata/good/nometa.prefab", "testdata/good/../good/nometa.prefab"},
		{"testdata/good", "./testdata/good/room.scene"},
	} {
		if code, out := scenefmt(t, append([]string{"-check"}, args...)...); code != 0 || out != "" {
			t.Errorf("%v: exit %d:\n%s", args, code, out)
		}
	}
}

func TestCheckFails(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"testdata/messy/room.scene"}, []string{"testdata/messy/room.scene: not canonical from line 1"}},
		{[]string{"testdata/dup"}, []string{"testdata/dup/b.scene: 2 identities (entity 1faee284-1ae1-86cb-b362-d299c4288579, ...) are also in testdata/dup/a.scene, which has the same scene GUID"}},
		{[]string{"testdata/invalid"}, []string{
			`testdata/invalid/dupkey.scene: world: bad scene: jsontext: duplicate object member name "schema_version"`,
			"testdata/invalid/newer.scene: world: bad scene: schema_version 2 is newer",
		}},
		// The duplicate check spans every file given, not one directory:
		// a.scene is in dup/, its copy is given on its own.
		{[]string{"testdata/dup/a.scene", "testdata/dup/b.scene"}, []string{"testdata/dup/b.scene: 2 identities"}},
	} {
		code, out := scenefmt(t, append([]string{"-check"}, tc.args...)...)
		if code != 1 {
			t.Errorf("%v: exit %d, want 1:\n%s", tc.args, code, out)
		}
		for _, w := range tc.want {
			if !strings.Contains(out, w) {
				t.Errorf("%v: output lacks %q:\n%s", tc.args, w, out)
			}
		}
		if n, m := strings.Count(out, "\n"), len(tc.want); n != m {
			t.Errorf("%v: %d lines, want %d:\n%s", tc.args, n, m, out)
		}
	}
}

// TestWrite: -w rewrites a messy file into the canonical form, keeps its
// mode, leaves no temporary file, and then passes -check.
func TestWrite(t *testing.T) {
	dir := copyDir(t, "messy")
	room := filepath.Join(dir, "room.scene")
	if code, out := scenefmt(t, "-w", dir); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	got, _ := os.ReadFile(room)
	want, _ := os.ReadFile("testdata/good/room.scene")
	if !bytes.Equal(got, want) {
		t.Errorf("rewritten:\n%s\nwant:\n%s", got, want)
	}
	if fi, _ := os.Stat(room); fi.Mode().Perm() != 0o640 && os.PathSeparator == '/' {
		t.Errorf("mode %v, want 0640", fi.Mode().Perm())
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 2 {
		t.Errorf("files after -w: %v", ents)
	}
	if code, out := scenefmt(t, "-check", dir); code != 0 {
		t.Errorf("exit %d after -w:\n%s", code, out)
	}
	// A canonical file is not rewritten.
	before, _ := os.Stat(room)
	if code, _ := scenefmt(t, "-w", room); code != 0 {
		t.Errorf("exit %d", code)
	}
	if after, _ := os.Stat(room); !after.ModTime().Equal(before.ModTime()) {
		t.Error("-w rewrote a canonical file")
	}
}

// TestWriteKeepsBadFiles: -w does not touch a file that does not parse,
// and fails on duplicates it cannot resolve.
func TestWriteKeepsBadFiles(t *testing.T) {
	dir := copyDir(t, "invalid")
	before, _ := os.ReadFile(filepath.Join(dir, "dupkey.scene"))
	if code, _ := scenefmt(t, "-w", dir); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if after, _ := os.ReadFile(filepath.Join(dir, "dupkey.scene")); !bytes.Equal(before, after) {
		t.Error("-w changed a file that does not parse")
	}
	if code, _ := scenefmt(t, "-w", "testdata/dup"); code != 1 {
		t.Errorf("exit %d on duplicates, want 1", code)
	}
}

func TestStdout(t *testing.T) {
	code, out := scenefmt(t, "testdata/messy/room.scene")
	want, _ := os.ReadFile("testdata/good/room.scene")
	if code != 0 || out != string(want) {
		t.Errorf("exit %d, output:\n%s", code, out)
	}
}

func TestUsage(t *testing.T) {
	for _, args := range [][]string{{}, {"-check", "-w", "x"}, {"testdata/none"}} {
		if code, _ := scenefmt(t, args...); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
}

// TestLinks: a link must name the scene that holds the entity when that
// scene is among the files; a link to a scene outside them is not checked.
func TestLinks(t *testing.T) {
	const (
		roomA = "0b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e0a"
		roomB = "0b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e0b"
		roomC = "0b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e0c"
		far   = "0b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7eff"
		child = "605d5733-5305-8f06-ac0d-941349190e01"
		door  = "605d5733-5305-8f06-ac0d-941349190e02"
		lamp  = "605d5733-5305-8f06-ac0d-941349190e03"
	)
	entity := func(id, parent string) string {
		c := `"world.transform": {"position": [0, 0, 0], "rotation": [0, 0, 0, 1], "scale": [1, 1, 1]}`
		if parent != "" {
			c = `"world.parent": {"entity": "` + parent + `"}, ` + c
		}
		return `{"id": "` + id + `", "components": {` + c + `}}`
	}
	write := func(dir, name, guid, body string) {
		t.Helper()
		must := func(err error) {
			if err != nil {
				t.Fatal(err)
			}
		}
		must(os.WriteFile(filepath.Join(dir, name), []byte(body), 0o640))
		must(os.WriteFile(filepath.Join(dir, name+".meta"), []byte(`{"schema_version": 1, "guid": "`+guid+`", "importer": "raw"}`), 0o640))
	}
	setup := func(link string) string {
		dir := t.TempDir()
		write(dir, "a.scene", roomA, `{"schema_version": 1, "entities": [`+entity(child, door)+`], "links": {"`+door+`": "`+link+`"}}`)
		write(dir, "b.scene", roomB, `{"schema_version": 1, "entities": [`+entity(door, "")+`]}`)
		write(dir, "c.scene", roomC, `{"schema_version": 1, "entities": [`+entity(lamp, "")+`]}`)
		return dir
	}
	for _, link := range []string{roomB, far} {
		if code, out := scenefmt(t, setup(link)); code != 0 {
			t.Errorf("link to %s: exit %d:\n%s", link, code, out)
		}
	}
	dir := setup(roomC)
	code, out := scenefmt(t, "-check", dir)
	want := "link " + door + " names scene " + roomC + " (" + filepath.Join(dir, "c.scene") + "), which does not hold it; it is in " + filepath.Join(dir, "b.scene")
	if code != 1 || !strings.Contains(out, want) {
		t.Errorf("exit %d, want 1 and %q:\n%s", code, want, out)
	}
}
