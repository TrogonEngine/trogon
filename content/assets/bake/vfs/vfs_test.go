package vfs

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
)

// caseless is a case-insensitive fs.FS, as Windows and macOS file systems
// are by default: a name opens the entry whose path folds alike, and
// directory listings give the names as stored. It counts ReadDir calls.
type caseless struct {
	m     fstest.MapFS
	lists atomic.Int64
}

// resolve returns the stored path that name folds to, or name.
func (c *caseless) resolve(name string) string {
	if _, err := fs.Stat(c.m, name); err == nil {
		return name
	}
	key := FoldKey(name)
	for p := range c.m {
		for q := p; q != "."; q = path.Dir(q) {
			if FoldKey(q) == key {
				return q
			}
		}
	}
	return name
}

func (c *caseless) Open(name string) (fs.File, error) { return c.m.Open(c.resolve(name)) }

func (c *caseless) ReadDir(name string) ([]fs.DirEntry, error) {
	c.lists.Add(1)
	return c.m.ReadDir(c.resolve(name))
}

func newCaseless() *caseless {
	return &caseless{m: fstest.MapFS{
		"Textures/Rock.png":      {Data: []byte("rock")},
		"Textures/caf\u00e9.png": {Data: []byte("cafe")},
		"shaders/lit.wgsl":       {Data: []byte("fn main() {}")},
	}}
}

// TestCaselessIsCaseInsensitive: the fake opens a name in the wrong case,
// so what the other tests refuse is refused by FS, not by the fake.
func TestCaselessIsCaseInsensitive(t *testing.T) {
	c := newCaseless()
	for _, p := range []string{"textures/rock.png", "TEXTURES/ROCK.PNG", "Shaders/Lit.wgsl"} {
		if _, err := fs.ReadFile(c, p); err != nil {
			t.Errorf("the fake does not open %s: %v", p, err)
		}
	}
}

func TestExactCase(t *testing.T) {
	f := New(newCaseless())
	for _, tc := range []struct{ path, want string }{
		{"Textures/rock.png", "Textures/Rock.png"},
		{"textures/Rock.png", "Textures/Rock.png"},
		{"textures/rock.png", "Textures/rock.png"}, // the first wrong element is reported
		{"Shaders/lit.wgsl", "shaders/lit.wgsl"},
		{"Textures/CAF\u00c9.png", "Textures/caf\u00e9.png"},
	} {
		_, err := f.ReadFile(tc.path)
		var ce *CaseError
		if !errors.As(err, &ce) {
			t.Errorf("ReadFile(%s) = %v, want a CaseError", tc.path, err)
			continue
		}
		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("ReadFile(%s): %v is not fs.ErrNotExist", tc.path, err)
		}
		if ce.Want != tc.want {
			t.Errorf("ReadFile(%s): want %q, got %q", tc.path, tc.want, ce.Want)
		}
		if _, err := f.Stat(tc.path); !errors.As(err, &ce) {
			t.Errorf("Stat(%s) = %v, want a CaseError", tc.path, err)
		}
		if _, err := f.Open(tc.path); !errors.As(err, &ce) {
			t.Errorf("Open(%s) = %v, want a CaseError", tc.path, err)
		}
	}
	for _, p := range []string{"Textures/Rock.png", "shaders/lit.wgsl", "Textures/caf\u00e9.png"} {
		if _, err := f.ReadFile(p); err != nil {
			t.Errorf("ReadFile(%s): %v", p, err)
		}
	}
	if _, err := f.ReadFile("Textures/none.png"); !errors.Is(err, fs.ErrNotExist) || errors.As(err, new(*CaseError)) {
		t.Errorf("a missing file: %v", err)
	}
	if _, err := f.ReadFile("Textures/Rock.png/x"); err == nil {
		t.Error("a path through a file opened")
	}
}

func TestRefusesNonNFC(t *testing.T) {
	c := newCaseless()
	c.m["Textures/cafe\u0301.png"] = &fstest.MapFile{Data: []byte("nfd")} // exists, in NFD
	f := New(c)
	for _, p := range []string{"Textures/cafe\u0301.png", "Textures/\u212bngstrom.png"} {
		_, err := f.ReadFile(p)
		var ne *NFCError
		if !errors.As(err, &ne) || !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("ReadFile(%+q) = %v, want an NFCError", p, err)
		}
	}
	for _, p := range []string{"../x", "/x", "a//b", "", "Textures/\xff.png"} {
		if _, err := f.Open(p); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("Open(%q) = %v, want fs.ErrInvalid", p, err)
		}
	}
}

// TestListingsAreCached: a directory is listed once for any number of
// lookups in it; a file created since is found (the miss lists it again);
// a rename in case only is seen after Forget.
func TestListingsAreCached(t *testing.T) {
	c := newCaseless()
	f := New(c)
	for range 100 {
		if _, err := f.Stat("Textures/Rock.png"); err != nil {
			t.Fatal(err)
		}
	}
	if n := c.lists.Load(); n != 2 { // "." and Textures
		t.Errorf("%d listings for 100 lookups, want 2", n)
	}
	c.m["Textures/new.png"] = &fstest.MapFile{Data: []byte("new")}
	if _, err := f.ReadFile("Textures/new.png"); err != nil {
		t.Errorf("a file created after the listing: %v", err)
	}
	c.m["Textures/ROCK.png"] = c.m["Textures/Rock.png"]
	delete(c.m, "Textures/Rock.png")
	if _, err := f.ReadFile("Textures/Rock.png"); err != nil {
		t.Errorf("before Forget the cached listing still has Rock.png, and the file system opens it: %v", err)
	}
	f.Forget("Textures/ROCK.png")
	var ce *CaseError
	if _, err := f.ReadFile("Textures/Rock.png"); !errors.As(err, &ce) || ce.Want != "Textures/ROCK.png" {
		t.Errorf("after Forget: %v", err)
	}
	f.Forget(".")
	before := c.lists.Load()
	if _, err := f.Stat("shaders/lit.wgsl"); err != nil {
		t.Fatal(err)
	}
	if n := c.lists.Load() - before; n != 2 {
		t.Errorf("Forget(\".\") kept listings: %d listed again, want 2", n)
	}
}

func TestConcurrentLookups(t *testing.T) {
	f := New(newCaseless())
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for j := range 200 {
				if j%50 == i {
					f.Forget("Textures")
				}
				if _, err := f.Stat("Textures/Rock.png"); err != nil {
					t.Error(err)
					return
				}
				if _, err := f.Stat("textures/rock.png"); err == nil {
					t.Error("wrong case opened")
					return
				}
			}
		})
	}
	wg.Wait()
}

// TestFSConformance: FS is a well-behaved fs.FS over a case-sensitive tree.
func TestFSConformance(t *testing.T) {
	if err := fstest.TestFS(New(newCaseless().m), "Textures/Rock.png", "shaders/lit.wgsl"); err != nil {
		t.Fatal(err)
	}
}

// TestRealDirectory: over an os.Root on the host's file system. On Linux
// the wrong case does not exist anyway; on Windows and macOS (case-
// insensitive by default) it would open without FS, and must not.
func TestRealDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "Textures"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Textures", "Rock.png"), []byte("rock"), 0o644); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	_, statErr := os.Stat(filepath.Join(dir, "textures", "rock.png"))
	t.Logf("the host file system is case-insensitive: %v", statErr == nil)

	f := New(root.FS())
	if b, err := f.ReadFile("Textures/Rock.png"); err != nil || string(b) != "rock" {
		t.Fatalf("ReadFile(Textures/Rock.png) = %q, %v", b, err)
	}
	for _, p := range []string{"Textures/rock.png", "textures/Rock.png"} {
		var ce *CaseError
		if _, err := f.ReadFile(p); !errors.As(err, &ce) || ce.Want != "Textures/Rock.png" {
			t.Errorf("ReadFile(%s) = %v, want a CaseError naming Textures/Rock.png", p, err)
		} else if !strings.Contains(err.Error(), "exact-case") {
			t.Errorf("the error does not say why: %v", err)
		}
	}
	if _, err := f.ReadFile("Textures/cafe\u0301.png"); !errors.As(err, new(*NFCError)) {
		t.Errorf("a non-NFC name: %v", err)
	}
}
