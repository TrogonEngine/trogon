package world_test

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

// project writes a small project: two scene files that are not canonical
// (so migrating rewrites them), one canonical prefab, a file that is not a
// scene, and a scene in a hidden directory. It returns the directory and
// the opened root.
func project(t *testing.T) (string, *os.Root) {
	t.Helper()
	dir := t.TempDir()
	canon := mustMarshal(t, &world.Scene{Entities: []world.SceneEntity{ent(id(3), 3, id(1))}})
	files := map[string]string{
		"a.scene":         `{"schema_version":1,"entities":[{"id":"` + id(1).String() + `","components":{"worldtest.body":{"count":1}}}]}`,
		"levels/b.prefab": string(canon),
		"levels/c.scene":  `{"entities":[],"schema_version":1}`,
		"notes.txt":       "not a scene",
		".git/x.scene":    "{}",
	}
	for name, data := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return dir, root
}

// tree returns every file under dir and its content.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		rel, _ := filepath.Rel(dir, p)
		out[filepath.ToSlash(rel)] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sameTree(t *testing.T, got, want map[string]string) {
	t.Helper()
	if !maps.Equal(got, want) {
		t.Fatalf("the project changed:\ngot  %v\nwant %v", slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)))
	}
}

// TestMigrateProject: every scene file is migrated in memory and the
// changed ones written; unchanged files are not written; no temporary or
// backup file is left behind.
func TestMigrateProject(t *testing.T) {
	dir, root := project(t)
	types := worldtest.NewTypes()
	paths, err := world.SceneFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a.scene", "levels/b.prefab", "levels/c.scene"}; !slices.Equal(paths, want) {
		t.Fatalf("SceneFiles = %v, want %v", paths, want)
	}
	before := tree(t, dir)
	written, err := world.MigrateProject(root, paths, types, world.SceneMigrations())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a.scene", "levels/c.scene"}; !slices.Equal(written, want) {
		t.Fatalf("wrote %v, want %v", written, want)
	}
	after := tree(t, dir)
	if len(after) != len(before) {
		t.Fatalf("files left behind: %v", slices.Sorted(maps.Keys(after)))
	}
	for _, p := range paths {
		got := []byte(after[p])
		if canon := mustMarshal(t, mustParse(t, got, nil)); string(canon) != string(got) {
			t.Errorf("%s is not canonical after migrating:\n%s", p, got)
		}
	}
	if after["levels/b.prefab"] != before["levels/b.prefab"] {
		t.Error("an already current file was rewritten")
	}
	// A second run has nothing to do.
	if written, err := world.MigrateProject(root, paths, types, world.SceneMigrations()); err != nil || len(written) != 0 {
		t.Fatalf("second run wrote %v, %v", written, err)
	}
}

// faultyFS fails chosen calls of the file steps of RewriteFiles.
type faultyFS struct {
	world.ProjectFS
	failWrite, failRename map[int]bool
	writes, renames       int
	beforeRename          func(n int)
}

var errInjected = errors.New("injected failure")

func (f *faultyFS) WriteNew(name string, data []byte, perm fs.FileMode) error {
	f.writes++
	if f.failWrite[f.writes] {
		return errInjected
	}
	return f.ProjectFS.WriteNew(name, data, perm)
}

func (f *faultyFS) Rename(oldname, newname string) error {
	f.renames++
	if f.beforeRename != nil {
		f.beforeRename(f.renames)
	}
	if f.failRename[f.renames] {
		return errInjected
	}
	return f.ProjectFS.Rename(oldname, newname)
}

// TestMigrateProjectAllOrNothing: a failure anywhere, in memory or while
// writing, leaves every file of the project as it was.
func TestMigrateProjectAllOrNothing(t *testing.T) {
	types := worldtest.NewTypes()
	paths := []string{"a.scene", "levels/b.prefab", "levels/c.scene"}
	migrate := world.SceneRewrite(types, world.SceneMigrations())

	t.Run("files that do not migrate", func(t *testing.T) {
		dir, root := project(t)
		for _, bad := range []string{"levels/newer.scene", "z.scene"} {
			if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(bad)), []byte(`{"schema_version":99,"entities":[]}`), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		before := tree(t, dir)
		all, _ := world.SceneFiles(root)
		_, err := world.MigrateProject(root, all, types, world.SceneMigrations())
		if !errors.Is(err, world.ErrScene) {
			t.Fatalf("got %v, want ErrScene", err)
		}
		for _, want := range []string{"levels/newer.scene: ", "z.scene: ", "nothing was written"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q does not mention %q", err, want)
			}
		}
		sameTree(t, tree(t, dir), before)
	})

	t.Run("writing a copy fails", func(t *testing.T) {
		dir, root := project(t)
		before := tree(t, dir)
		// Writes go backup, copy, backup, copy: fail the second file's
		// backup.
		fsys := &faultyFS{ProjectFS: world.RootFS(root), failWrite: map[int]bool{3: true}}
		if _, err := world.RewriteFilesWith(fsys, paths, migrate); !errors.Is(err, errInjected) {
			t.Fatalf("got %v, want the injected failure", err)
		}
		sameTree(t, tree(t, dir), before)
	})

	t.Run("a rename fails midway", func(t *testing.T) {
		dir, root := project(t)
		before := tree(t, dir)
		// a.scene is replaced, then replacing levels/c.scene fails: a.scene
		// must be restored.
		fsys := &faultyFS{ProjectFS: world.RootFS(root), failRename: map[int]bool{2: true}}
		_, err := world.RewriteFilesWith(fsys, paths, migrate)
		if !errors.Is(err, errInjected) || !strings.Contains(err.Error(), "rolled back") {
			t.Fatalf("got %v, want the injected failure, rolled back", err)
		}
		if fsys.renames != 3 {
			t.Fatalf("%d renames, want 3 (replace, failed replace, restore)", fsys.renames)
		}
		sameTree(t, tree(t, dir), before)
	})

	t.Run("a file changed meanwhile", func(t *testing.T) {
		dir, root := project(t)
		before := tree(t, dir)
		external := `{"schema_version":1,"entities":[]}` + "\n"
		fsys := &faultyFS{ProjectFS: world.RootFS(root), beforeRename: func(n int) {
			if n == 1 { // someone saves levels/c.scene after it was read
				if err := os.WriteFile(filepath.Join(dir, "levels", "c.scene"), []byte(external), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}}
		_, err := world.RewriteFilesWith(fsys, paths, migrate)
		if core.CodeOf(err) != core.CodeConflict {
			t.Fatalf("got %v, want a conflict", err)
		}
		before["levels/c.scene"] = external // the other writer's save is kept
		sameTree(t, tree(t, dir), before)
	})

	t.Run("rolling back fails", func(t *testing.T) {
		dir, root := project(t)
		before := tree(t, dir)
		fsys := &faultyFS{ProjectFS: world.RootFS(root), failRename: map[int]bool{2: true, 3: true}}
		_, err := world.RewriteFilesWith(fsys, paths, migrate)
		if err == nil || !strings.Contains(err.Error(), "a.scene could not be restored; its old content is in .a.scene.bak~") {
			t.Fatalf("got %v, want the file that could not be restored named with its backup", err)
		}
		// The backup is kept, and holds the old content.
		if got := tree(t, dir)[".a.scene.bak~"]; got != before["a.scene"] {
			t.Fatalf("backup holds %q", got)
		}
	})
}
