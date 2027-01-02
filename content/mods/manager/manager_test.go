package manager_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/content/mods/manager"
	"github.com/trogonengine/trogon/content/mods/scripting"
	contract "github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

var api = scripting.API{"tick": {"speed": {Min: 0, Max: 10}, "lit": {ReadOnly: true}}}

func write(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
}

func folder(t *testing.T, path, manifest, script string) {
	t.Helper()
	write(t, filepath.Join(path, "mod.json"), []byte(manifest))
	if script != "" {
		write(t, filepath.Join(path, "game.tmod"), []byte(script))
	}
}

// One baked blob per fixture. The real archive format is tested by assets.
type fixture []byte

func (f fixture) Len() int               { return 1 }
func (f fixture) GUIDs() []contract.GUID { return []contract.GUID{{1}} }
func (f fixture) EntrySize(g contract.GUID) (int64, bool) {
	return int64(len(f)), g == (contract.GUID{1})
}
func (f fixture) Read(g contract.GUID) ([]byte, error) { return f, nil }
func openFixture(r io.ReaderAt, size int64, remaining int, limit int64) (manager.Pack, error) {
	b := make(fixture, size)
	_, err := r.ReadAt(b, 0)
	return b, err
}
func pack(t *testing.T, path, value string) {
	t.Helper()
	write(t, path, contract.EncodeBlob(contract.GUID{1}, []byte(value)))
}

func open(t *testing.T, o manager.Options) *manager.Manager {
	t.Helper()
	m, err := manager.Open(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := m.Close(); err != nil {
			t.Error(err)
		}
	})
	return m
}

func run(t *testing.T, o manager.Options, args ...string) string {
	t.Helper()
	var buf bytes.Buffer
	if err := o.Command(&buf, args...); err != nil {
		t.Fatalf("%v: %v", args, err)
	}
	return buf.String()
}

func TestLoadout(t *testing.T) {
	o := manager.Options{OpenPack: openFixture, Dir: t.TempDir(), API: api}
	folder(t, filepath.Join(o.Dir, "a"), `{"id":"a","requires":["base"]}`, `func tick(){ speed = speed * 2 }`)
	folder(t, filepath.Join(o.Dir, "z"), `{"id":"base"}`, `func tick(){ speed = speed + 2 }`)
	folder(t, filepath.Join(o.Dir, "b"), `{"id":"b"}`, `func tick(){ speed = speed + 1 }`)
	pack(t, filepath.Join(o.Dir, "a", "assets.pak"), "a")
	pack(t, filepath.Join(o.Dir, "b", "assets.pak"), "b")
	check := func(want float64, asset string) {
		t.Helper()
		m := open(t, o)
		v := scripting.Values{"speed": 1, "lit": 1}
		if err := m.Emit("tick", v); err != nil || v["speed"] != want {
			t.Fatalf("got %v, %v, want %v. %+v", v, err, want, m.List())
		}
		got, found, err := m.Read(contract.GUID{1})
		if err != nil || !found || !bytes.Equal(got, contract.EncodeBlob(contract.GUID{1}, []byte(asset))) {
			t.Fatalf("expected %s override: %v", asset, err)
		}
	}
	check(8, "a")
	run(t, o, "order", "base", "a", "b")
	check(7, "b")
	run(t, o, "disable", "base")
	check(2, "b")
	if err := o.Command(io.Discard, "verify"); err == nil || !strings.Contains(err.Error(), "requires") {
		t.Fatalf("dependent verified: %v", err)
	}
	run(t, o, "enable", "base")
	check(7, "b")
	for _, args := range [][]string{{"order", "b", "b"}, {"disable", "base", "missing"}, {"enable"}, {"unknown"}} {
		if o.Command(io.Discard, args...) == nil {
			t.Fatal(args)
		}
	}
	check(7, "b")
	run(t, o, "reset")
	check(8, "a")
	run(t, o, "verify")
}

func TestFailuresAreLocal(t *testing.T) {
	o := manager.Options{OpenPack: openFixture, Dir: t.TempDir(), API: api}
	for name, manifest := range map[string]string{
		"a": `{"id":"a","conflicts":["b"]}`,
		"b": `{"id":"b"}`,
		"c": `{"id":"c","requires":["d"]}`,
		"d": `{"id":"d","requires":["c"]}`,
		"e": `{"id":"e","requires":["nothing"]}`,
		"f": `{"id":"twice"}`,
		"g": `{"id":"twice"}`,
		"h": `{"id":"h","typo":true}`,
		"i": `{"id":"../bad"}`,
	} {
		folder(t, filepath.Join(o.Dir, name), manifest, `func tick(){speed=1}`)
	}
	m := open(t, o)
	for _, c := range m.List() {
		if c.ID == "a" && c.Order == 1 {
			continue
		}
		if c.Problem == "" || c.Order != 0 {
			t.Fatalf("expected rejection: %+v", c)
		}
	}
	for _, reason := range []string{"conflicts", "cycle", "unavailable", "duplicate", "unknown field", "invalid manifest"} {
		if !strings.Contains(run(t, o, "list"), reason) {
			t.Fatal(reason)
		}
	}
	run(t, o, "disable", "a")
	if got := open(t, o).List()[1]; got.ID != "b" || got.Order != 1 {
		t.Fatal(got)
	}
}

func TestInstall(t *testing.T) {
	o := manager.Options{OpenPack: openFixture, Dir: filepath.Join(t.TempDir(), "mods"), API: api}
	src := filepath.Join(t.TempDir(), "example")
	folder(t, src, `{"id":"example"}`, `func tick(){speed=2}`)
	pack(t, filepath.Join(src, "assets.pak"), "v1")
	write(t, filepath.Join(src, "extra.txt"), []byte("ignored"))
	run(t, o, "install", src)
	if _, err := os.Stat(filepath.Join(o.Dir, "example", "extra.txt")); !os.IsNotExist(err) {
		t.Fatal("copied unrelated file")
	}
	if err := o.Install(src); err == nil {
		t.Fatal("duplicate install")
	}
	f := filepath.Join(t.TempDir(), "art.pak")
	pack(t, f, "art")
	run(t, o, "install", f)
	run(t, o, "verify")
	run(t, o, "disable", "art")
	if !open(t, o).List()[0].Disabled {
		t.Fatal("pack toggle did not persist")
	}
	bad := filepath.Join(t.TempDir(), "bad")
	folder(t, bad, `{"id":"bad"}`, "func tick(){ for {} }")
	if o.Install(bad) == nil {
		t.Fatal("installed bad script")
	}
	if _, err := os.Stat(filepath.Join(o.Dir, "bad")); !os.IsNotExist(err) {
		t.Fatal("failed install left a partial mod")
	}
}

func TestNoEscapesAndBadSettings(t *testing.T) {
	o := manager.Options{OpenPack: openFixture, Dir: t.TempDir(), API: api}
	path := filepath.Join(t.TempDir(), "external.pak")
	pack(t, path, "outside")
	folder(t, filepath.Join(o.Dir, "test"), `{"id":"test"}`, "")
	if err := os.Symlink(path, filepath.Join(o.Dir, "test", "assets.pak")); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink(path, filepath.Join(o.Dir, "link.pak")); err != nil {
		t.Fatal(err)
	}
	if list := open(t, o).List(); len(list) != 1 || list[0].Order != 0 {
		t.Fatal(list)
	}
	write(t, filepath.Join(o.Dir, "loadout.json"), []byte(`{"disabled":"bad"}`))
	if _, err := manager.Open(o); err == nil {
		t.Fatal("invalid settings silently enabled mods")
	}
}

// Two mods that require each other do not change the order of the others.
func TestRequirementCycleKeepsHints(t *testing.T) {
	o := manager.Options{OpenPack: openFixture, Dir: t.TempDir(), API: api}
	for id, manifest := range map[string]string{
		"a-patch": `{"id":"a-patch","load_after":["weather"]}`, "weather": `{"id":"weather","load_after":["x","user"]}`,
		"x": `{"id":"x","requires":["y"]}`, "y": `{"id":"y","requires":["x"]}`, "user": `{"id":"user","requires":["x"]}`,
	} {
		folder(t, filepath.Join(o.Dir, id), manifest, "func tick(){}")
	}
	order := map[string]int{"weather": 1, "a-patch": 2}
	for _, i := range open(t, o).List() {
		if i.Order != order[i.ID] || (i.Problem == "") != (i.Order > 0) {
			t.Errorf("%s: order %d, problem %q", i.ID, i.Order, i.Problem)
		}
	}
}

// An install that ends in the middle, here while it checks the pack, does not
// show the mod or keep it from being installed again.
func TestInterruptedInstall(t *testing.T) {
	src := t.TempDir()
	folder(t, filepath.Join(src, "snow"), `{"id":"snow"}`, "func tick(){}")
	pack(t, filepath.Join(src, "snow", "assets.pak"), "snow")
	pack(t, filepath.Join(src, "winter.pak"), "winter")
	for _, name := range []string{"snow", "winter.pak"} {
		t.Run(name, func(t *testing.T) {
			o := manager.Options{OpenPack: openFixture, Dir: t.TempDir(), API: api}
			cut := o
			cut.OpenPack = func(r io.ReaderAt, size int64, remaining int, limit int64) (manager.Pack, error) {
				if got := open(t, o).List(); len(got) != 0 {
					t.Errorf("half installed: %+v", got)
				}
				if err := o.Install(filepath.Join(src, name)); err != nil {
					t.Errorf("installing again: %v", err)
				}
				return openFixture(r, size, remaining, limit)
			}
			if err := cut.Install(filepath.Join(src, name)); !errors.Is(err, os.ErrExist) {
				t.Errorf("replaced an installed mod: %v", err)
			}
			if got := open(t, o).List(); len(got) != 1 || got[0].Order != 1 {
				t.Errorf("installed: %+v", got)
			}
			if left, err := os.ReadDir(o.Dir); err != nil || len(left) != 1 || left[0].Name() != name {
				t.Errorf("the folder holds %v, %v", left, err)
			}
		})
	}
}
