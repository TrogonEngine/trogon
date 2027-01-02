package browser

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// imported puts a picture, a second one and a model into assets/.
func imported(t *testing.T) (root *os.Root, checker, second, tri Item) {
	t.Helper()
	root = newProject(t)
	for _, dir := range []string{"assets/a", "assets/b"} {
		linkOK(t, root.Mkdir(dir, 0o755))
	}
	var err error
	for _, x := range []struct {
		to   *Item
		file string
	}{{&checker, "checker.png"}, {&second, "checker.png"}, {&tri, "tri.gltf"}} {
		*x.to, err = ImportFile(t.Context(), root, "assets/a", filepath.Join("testdata", "import", x.file))
		linkOK(t, err)
	}
	return root, checker, second, tri
}

func TestMoveAll(t *testing.T) {
	root, checker, second, tri := imported(t)
	before := linksSnapshot(t, root)
	all := []Moved{{checker.Path, "assets/b/checker.png"}, {second.Path, "assets/b/checker 2.png"}, {tri.Path, "assets/b/tri.gltf"}}
	steps := 0
	linkOK(t, MoveAll(t.Context(), root, all, nil, func(int) { steps++ }))
	list, err := List(root)
	linkOK(t, err)
	for _, want := range []Item{checker, second, tri} {
		to := strings.Replace(want.Path, "/a/", "/b/", 1)
		i := slices.IndexFunc(list, func(it Item) bool { return it.Path == to })
		if i < 0 || list[i].ID != want.ID {
			t.Fatal(to, "lost its GUID", list)
		}
	}
	if steps != 3 {
		t.Fatal(steps)
	}
	linkOK(t, MoveAll(t.Context(), root, Back(all), nil, nil))
	after := linksSnapshot(t, root)
	for name, sum := range before {
		if after[name] != sum {
			t.Fatal(name, "is not as it was")
		}
	}
}

// Each step of a batch reads only what the last one changed, and still sees
// the project as it is.
func TestInspectAgain(t *testing.T) {
	root, tex, users := linkedProject(t)
	cube := glbtest.Cube()
	model, err := Import(t.Context(), root, "cube.glb", cube)
	linkOK(t, err)
	inside, _, err := new(inspector).parts(t.Context(), root, model.Path)
	linkOK(t, err)
	room := fmt.Sprintf(`{"schema_version":1,"entities":[{"id":"%s","components":{"gfx.mesh_instance":{"mesh":"%s"}}}]}`, assets.NewGUID(), inside[0])
	linkOK(t, root.WriteFile("room.scene", []byte(room), 0o600))
	var c inspector
	same := func(parsed int) {
		t.Helper()
		was := c.parsed
		got, err := c.inspect(t.Context(), root)
		linkOK(t, err)
		want, err := Inspect(t.Context(), root)
		linkOK(t, err)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v\nwant %+v", got, want)
		}
		if n := c.parsed - was; n != parsed {
			t.Fatalf("parsed %d documents, want %d", n, parsed)
		}
	}
	old := time.Now().Add(-time.Hour)
	for name := range linksSnapshot(t, root) {
		linkOK(t, root.Chtimes(name, old, old))
	}
	first, err := c.inspect(t.Context(), root)
	linkOK(t, err)
	if len(first.Consumers[model.Path]) != 1 || c.parsed == 0 {
		t.Fatal(first.Broken, c.parsed)
	}
	same(0)
	for _, m := range []struct {
		Moved
		parsed int // the file itself if it is a document, and those with its path
	}{
		{Moved{tex.Path, "assets/maps/warm.png"}, 0},
		{Moved{users[0].Path, "assets/maps/coat.material"}, 1},
		{Moved{"parts/hair_a.gltf", "parts/styles/curly.gltf"}, 3},
		{Moved{model.Path, "parts/block.glb"}, 2}, // it is also imported
	} {
		linkOK(t, c.moveOne(t.Context(), root, m.Moved, nil))
		same(m.parsed)
	}
	// Somebody else can write a file of the same size at the same time.
	info, err := root.Lstat("room.scene")
	linkOK(t, err)
	now := time.Now()
	linkOK(t, root.Chtimes("room.scene", now, now))
	same(0)
	linkOK(t, root.WriteFile("room.scene", []byte(strings.Replace(room, inside[0].String(), tex.ID.String(), 1)), 0o600))
	linkOK(t, root.Chtimes("room.scene", now, now))
	if after, err := root.Lstat("room.scene"); err != nil || after.Size() != info.Size() {
		t.Fatal(err)
	}
	same(1)
}

func TestMoveAllOrNothing(t *testing.T) {
	root, checker, second, tri := imported(t)
	linkOK(t, root.WriteFile("assets/b/tri.gltf", contents(t, root, "assets/a/tri.gltf"), 0o644))
	linkOK(t, root.Mkdir("elsewhere", 0o755))
	before := linksSnapshot(t, root)
	first := Moved{checker.Path, "assets/b/checker.png"}
	for _, c := range []struct {
		moves []Moved
		keep  string
		want  string
	}{
		{[]Moved{first, {tri.Path, "assets/b/tri.gltf"}}, "", "assets/b/ has a file named tri.gltf"},
		{[]Moved{first, {second.Path, "assets/b/checker.png"}}, "", "two of the files"},
		{[]Moved{first, {second.Path, "elsewhere/x.png"}}, "", "stay in assets/"},
		{[]Moved{first, {second.Path, "../x.png"}}, "", "cannot move there"},
		{[]Moved{first, {second.Path, "assets/b/c2.png"}}, second.Path, "close " + second.Path}, // after the first has moved
	} {
		err := MoveAll(t.Context(), root, c.moves, func(name string) bool { return name == c.keep }, nil)
		if err == nil || !strings.Contains(err.Error(), c.want) || errors.Is(err, ErrPartly) {
			t.Fatal(c.want, "/", err)
		}
		after := linksSnapshot(t, root)
		if len(after) != len(before) {
			t.Fatal(c.want, len(before), len(after))
		}
		for name, sum := range before {
			if after[name] != sum {
				t.Fatal(c.want, name)
			}
		}
	}
}

// A link could lead out of the project.
func TestMoveAllRefusesLinks(t *testing.T) {
	root, checker, second, _ := imported(t)
	out := t.TempDir()
	linkOK(t, root.Symlink(out, "assets/out"))
	linkOK(t, root.Symlink("checker.png", "assets/a/link.png"))
	first := Moved{checker.Path, "assets/b/checker.png"}
	for _, m := range []Moved{{second.Path, "assets/out/x.png"}, {"assets/a/link.png", "assets/b/link.png"}} {
		if err := MoveAll(t.Context(), root, []Moved{first, m}, nil, nil); err == nil || !strings.Contains(err.Error(), "link") {
			t.Fatal(m, err)
		}
	}
	list, err := os.ReadDir(out)
	if _, gone := root.Lstat(first.From); gone != nil || err != nil || len(list) != 0 {
		t.Fatal(gone, err, list)
	}
}

func TestTrashAll(t *testing.T) {
	root, checker, second, _ := imported(t)
	gone, err := TrashAll(t.Context(), root, []Item{checker, second}, nil)
	if err != nil || len(gone) != 2 {
		t.Fatal(gone, err)
	}
	if _, err := root.Lstat(checker.Path + ".meta"); err == nil {
		t.Fatal("the sidecar stayed")
	}
	// A name that is taken by now keeps both in the trash.
	linkOK(t, root.WriteFile(second.Path, nil, 0o644))
	if left, err := RestoreAll(root, gone); err == nil || len(left) != 2 {
		t.Fatal(left, err)
	}
	linkOK(t, root.Remove(second.Path))
	if left, err := RestoreAll(root, gone); err != nil || len(left) != 0 {
		t.Fatal(left, err)
	}
	for _, it := range []Item{checker, second} {
		if _, err := root.Lstat(it.Path + ".meta"); err != nil {
			t.Fatal(err)
		}
	}
}

// Files that use each other go together, but not one that others need.
func TestTrashAllUsed(t *testing.T) {
	root, target, users := linkedProject(t)
	before := linksSnapshot(t, root)
	var used *UsedError
	if _, err := TrashAll(t.Context(), root, append([]Item{target}, users[1:]...), nil); !errors.As(err, &used) || used.By != users[0].Path {
		t.Fatal(err, users)
	}
	if after := linksSnapshot(t, root); len(after) != len(before) {
		t.Fatal("something is gone")
	}
	gone, err := TrashAll(t.Context(), root, append([]Item{target}, users...), nil)
	if err != nil || len(gone) != len(users)+1 {
		t.Fatal(gone, err)
	}
	if _, err := RestoreAll(root, gone); err != nil {
		t.Fatal(err)
	}
	after := linksSnapshot(t, root)
	for name, sum := range before {
		if after[name] != sum {
			t.Fatal(name)
		}
	}
}

func TestReimport(t *testing.T) {
	root, checker, _, _ := imported(t)
	old, err := ReadImportSettings(root, checker)
	linkOK(t, err)
	side := contents(t, root, checker.Path+".meta")
	if _, _, err := Reimport(t.Context(), root, checker, old, map[string]jsontext.Value{"max_size": jsontext.Value("-1")}); err == nil {
		t.Fatal("took a size below nothing")
	}
	if !bytes.Equal(side, contents(t, root, checker.Path+".meta")) {
		t.Fatal("a refused import changed the sidecar")
	}
	now, _, err := Reimport(t.Context(), root, checker, old, map[string]jsontext.Value{"color_space": jsontext.Value(`"linear"`), "no_mips": jsontext.Value("true")})
	linkOK(t, err)
	read, err := ReadImportSettings(root, checker)
	if err != nil || string(read.Values["color_space"]) != `"linear"` || read.Changed(now.Values) || !read.Changed(old.Values) {
		t.Fatal(read, err)
	}
	if list, err := List(root); err != nil || !slices.Contains(list, checker) {
		t.Fatal("another GUID", list, err)
	}
	// Somebody else wrote the sidecar since old was read.
	if _, _, err := Reimport(t.Context(), root, checker, old, nil); err == nil {
		t.Fatal("overwrote the settings of somebody else")
	}
	_, _, err = Reimport(t.Context(), root, checker, now, old.Values)
	linkOK(t, err)
	if back, err := ReadImportSettings(root, checker); err != nil || back.Changed(old.Values) {
		t.Fatal(back, err)
	}
}

func TestTurntable(t *testing.T) {
	root, checker, _, tri := imported(t)
	table, err := OpenTurntable(t.Context(), root, tri)
	linkOK(t, err)
	if table.Triangles < 1 || table.Size[0] != 1 {
		t.Fatal(table.Triangles, table.Size)
	}
	size := image.Pt(200, 120)
	front, err := table.Picture(t.Context(), size, 0, 0, 1)
	linkOK(t, err)
	edge, err := table.Picture(t.Context(), size, 1.4, 0, 1)
	linkOK(t, err)
	near, err := table.Picture(t.Context(), size, 0, 0, 2)
	linkOK(t, err)
	if front.Rect.Size() != size || opaque(front) == 0 || opaque(edge) >= opaque(front) || opaque(near) <= opaque(front) {
		t.Fatal(front.Rect, opaque(front), opaque(edge), opaque(near))
	}
	if _, err := OpenTurntable(t.Context(), root, checker); !errors.Is(err, ErrNoPreview) {
		t.Fatal(err)
	}
	if _, err := table.Picture(t.Context(), size, 0, 0, 0); err == nil {
		t.Fatal("no zoom at all")
	}
}

func TestReadFileStaysInside(t *testing.T) {
	root := newProject(t)
	linkOK(t, root.Symlink("/etc/hostname", "assets/out.wav"))
	for _, name := range []string{"assets/out.wav", "../x.wav", "/etc/hostname"} {
		if _, err := ReadFile(root, name, assets.DefaultLimits().MaxFileBytes); err == nil {
			t.Fatal(name)
		}
	}
}
